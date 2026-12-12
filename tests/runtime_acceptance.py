#!/usr/bin/env python3
"""Opt-in Docker acceptance check. Creates only temporary test resources."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import uuid

KIT = Path(__file__).resolve().parents[1]
CLI = str(KIT / "bin/devkit")
env = dict(os.environ, DEV_DOMAIN="devkit.test")


def run(*args, cwd=None, capture=False):
    return subprocess.run(list(map(str, args)), cwd=cwd, env=env, check=True,
                          text=True, stdout=subprocess.PIPE if capture else None).stdout


def containers(project):
    ids = run("docker", "ps", "-aq", "--filter", "label=devkit.project=" + project, capture=True).split()
    return json.loads(run("docker", "inspect", *ids, capture=True)) if ids else []


def compose_ids(name):
    return set(run("docker", "ps", "-aq", "--no-trunc", "--filter",
                   "label=com.docker.compose.project=" + name, capture=True).split())


def assert_removed(name, original):
    assert not compose_ids(name), "Compose containers remain after cleanup"
    assert original.isdisjoint(run("docker", "ps", "-aq", "--no-trunc", capture=True).split())


def destroy(root, name):
    original = compose_ids(name)
    run(CLI, "destroy", name, cwd=root)
    assert_removed(name, original)
    assert not (root / ".git/devkit/runs" / name).exists()


def web(project, branch=None, mode="live"):
    return next(c for c in containers(project)
                if c["Config"]["Labels"]["devkit.mode"] == mode
                and (branch is None or c["Config"]["Labels"]["devkit.branch"] == branch))


def request(container, method="GET"):
    code = "import urllib.request; print(urllib.request.urlopen('http://127.0.0.1:8000/" + (
        "increment', data=b'')" if method == "POST" else "')"
    ) + ".read().decode())"
    return run("docker", "exec", container["Id"], "python", "-c", code, capture=True)


def log_marker(container, marker):
    code = "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/" + marker + "').read()"
    run("docker", "exec", container["Id"], "python", "-c", code, capture=True)


def exact_logs(root, name):
    return run(CLI, "logs", "--preview", name, "--tail", "100", "--since", "10m", cwd=root, capture=True)


def check_initial_storage(root, project, name, initial, saved, before):
    def snapshot(row):
        return (row["Id"], row["State"]["StartedAt"], row["State"]["Running"],
                sorted(row["Mounts"], key=lambda m: m["Destination"]), row["HostConfig"]["Tmpfs"])

    plan = json.loads(run(CLI, "rebuild", name, "--json", cwd=root, capture=True))
    assert plan["complete"] and not plan["data"]["apply"] and plan["data"]["runtime"] == "running"
    assert saved.read_bytes() == before and snapshot(web(project)) == snapshot(initial)

    # Change only the expected source in both disposable inputs, so compatibility
    # passes and the real running container supplies independent drift evidence.
    recipe = root / "compose.live.yaml"
    original = recipe.read_text()
    changed = json.loads(before)
    changed["secrets"]["fixture"]["file"] = str(root / "alternate.txt")
    try:
        recipe.write_text(original.replace("file: ./fixture.txt", "file: ./alternate.txt"))
        saved.write_text(json.dumps(changed))
        blocked = subprocess.run([CLI, "rebuild", name, "--json"], cwd=root, env=env,
                                 text=True, capture_output=True)
        assert blocked.returncode == 1
        check, = json.loads(blocked.stdout)["checks"]
        assert check["code"] == "rebuild.runtime" and check["status"] == "fail"
        assert all(s in check["message"] for s in ("web", "/run/secrets/fixture", "source"))
        assert all(s not in blocked.stdout + blocked.stderr for s in (str(root), "alternate.txt", "sentinel-key"))
        assert snapshot(web(project)) == snapshot(initial)
        assert not (Path(env["DEVKIT_STATE_DIR"]) / "rebuilds" / name).exists()
    finally:
        saved.write_bytes(before)
        recipe.write_text(original)


def rebuild_checks(tmp, project, preflight_only=False):
    root = Path(tmp) / "rebuild"
    shutil.copytree(KIT / "project-template", root)
    cfg = json.loads((root / "devkit.json").read_text())
    cfg["project"] = project
    cfg["wait_timeout"] = 4
    (root / "devkit.json").write_text(json.dumps(cfg))
    model = (root / "compose.live.yaml").read_text().replace("image: python:3.13-slim", "image: devkit/" + project + ":live\n    build: .")
    (root / "assets/contracts").mkdir(parents=True)
    (root / "fixture.txt").write_text("sentinel-key")
    (root / "alternate.txt").write_text("alternate")
    model = model.replace("      - .:/app:ro\n", """      - ./assets:/assets:ro,z
      - ./assets/contracts:/assets/contracts:ro
      - ./message.txt:/preview/message:ro
""")
    model = model.replace("    healthcheck:", """    secrets:
      - fixture
    tmpfs:
      - /tmp
    healthcheck:""")
    model += "\nsecrets:\n  fixture:\n    file: ./fixture.txt\n"
    # Exercise multiple checks within the four-second failure budget even on
    # busy hosts. Keep the real HTTP probe and the same unhealthy-path assertion.
    model = model.replace("interval: 3s", "interval: 500ms")
    (root / "compose.live.yaml").write_text(model)
    (root / "message.txt").write_text("rebuild-v1")
    app = (root / "app.py").read_text().replace('self.send_response(200)', 'self.send_response(503 if (data_dir / "fail-health").exists() else 200)', 1)
    (root / "app.py").write_text(app)
    run("git", "init", "-b", "main", cwd=root, capture=True)
    run("git", "config", "user.name", "Devkit acceptance", cwd=root)
    run("git", "config", "user.email", "devkit@example.invalid", cwd=root)
    run("git", "config", "commit.gpgsign", "false", cwd=root)
    run("git", "config", "core.hooksPath", "/dev/null", cwd=root)
    run("git", "add", ".", cwd=root)
    run("git", "commit", "-m", "Rebuild fixture", cwd=root, capture=True)
    name = None
    try:
        run(CLI, "live", cwd=root)
        initial = web(project)
        name = initial["Config"]["Labels"]["devkit.preview"]
        saved = root / ".git/devkit/runs" / name / "compose.json"
        before = saved.read_bytes()
        assert "<strong>1</strong>" in request(initial, "POST")
        check_initial_storage(root, project, name, initial, saved, before)
        assert "<strong>1</strong>" in request(initial)
        print("PASS: unchanged storage plans immediately, changed secret source blocks without mutation", flush=True)
        validation = json.loads(run(CLI, "project", "validate", "--json", cwd=root, capture=True))
        assert validation["complete"]
        context = json.loads(run(CLI, "context", "--json", cwd=root, capture=True))
        listing = json.loads(run(CLI, "ls", "--json", cwd=root, capture=True))
        for report in (context, listing):
            saved_row, = [p for p in report["data"]["previews"] if p["id"] == name]
            assert saved_row["saved"] is True and saved_row["saved_known"] is True
        (root / "message.txt").write_text("rebuild-v2")
        with (root / "Dockerfile").open("a") as f:
            f.write("\nLABEL acceptance.version=v2\n")
        plan = json.loads(run(CLI, "rebuild", name, "--json", cwd=root, capture=True))
        assert plan["data"]["build_services"] == ["web"] and not plan["data"]["apply"]
        assert saved.read_bytes() == before and web(project)["Id"] == initial["Id"]
        assert "rebuild-v1" in request(initial)
        print("PASS: validate/context/rebuild preflight leaves running fixture unchanged", flush=True)
        if preflight_only:
            return
        applied = json.loads(run(CLI, "rebuild", name, "--yes", "--json", cwd=root, capture=True))
        assert applied["data"]["apply"]
        updated = web(project)
        assert updated["Id"] != initial["Id"] and updated["Image"] != initial["Image"]
        assert sorted(updated["Mounts"], key=lambda m: m["Destination"]) == sorted(
            initial["Mounts"], key=lambda m: m["Destination"])
        assert updated["Config"]["Labels"]["devkit.url"] == initial["Config"]["Labels"]["devkit.url"]
        assert "rebuild-v2" in request(updated) and "<strong>1</strong>" in request(updated)
        print("PASS: rebuilt image serves new behavior at the same URL with SQLite sentinel retained", flush=True)
        before = saved.read_bytes()
        dockerfile = (root / "Dockerfile").read_text()
        (root / "Dockerfile").write_text(dockerfile + "\nRUN false\n")
        failed = subprocess.run([CLI, "rebuild", name, "--yes", "--json"], cwd=root, env=env, text=True, capture_output=True)
        assert failed.returncode == 1 and json.loads(failed.stdout)["schema_version"] == 1
        assert saved.read_bytes() == before and web(project)["Id"] == updated["Id"]
        record = Path(env["DEVKIT_STATE_DIR"]) / "rebuilds" / name / "operation.json"
        failure = json.loads(record.read_text())
        assert failure["phase"] == "failed" and not failure["built"]
        # Explicit manual retirement is safe in this disposable fixture: build never applied.
        record.unlink()
        (root / "Dockerfile").write_text(dockerfile)
        print("PASS: failed build retains saved configuration, runtime and data", flush=True)
        run("docker", "exec", updated["Id"], "touch", "/data/fail-health")
        (root / "message.txt").write_text("rebuild-v3")
        failed = subprocess.run([CLI, "rebuild", name, "--yes", "--json"], cwd=root, env=env, text=True, capture_output=True)
        assert failed.returncode == 1, failed.stdout
        failure = json.loads(record.read_text())
        assert failure["phase"] == "failed" and failure["built"]
        assert saved.read_bytes() == before
        blocked = subprocess.run([CLI, "start", name], cwd=root, env=env, capture_output=True)
        assert blocked.returncode == 1
        run("docker", "exec", web(project)["Id"], "rm", "/data/fail-health")
        recovered = json.loads(run(CLI, "rebuild", name, "--recover", "--yes", "--json", cwd=root, capture=True))
        assert recovered["data"]["apply"]
        assert "rebuild-v3" in request(web(project)) and "<strong>1</strong>" in request(web(project))
        print("PASS: failed health apply blocks stale start; same-candidate recovery preserves sentinel", flush=True)
        run(CLI, "stop", name, cwd=root)
        (root / "message.txt").write_text("rebuild-stopped")
        run(CLI, "rebuild", name, "--yes", "--json", cwd=root, capture=True)
        assert not web(project)["State"]["Running"]
        run(CLI, "start", name, cwd=root)
        assert "rebuild-stopped" in request(web(project)) and "<strong>1</strong>" in request(web(project))
        print("PASS: stopped rebuild stages image without starting services; explicit start retains data", flush=True)
    finally:
        if name:
            # The fixture owns all of these resources; retire recovery evidence only
            # for teardown, never to resume or recreate an interrupted preview.
            record = Path(env["DEVKIT_STATE_DIR"]) / "rebuilds" / name / "operation.json"
            if record.exists():
                record.unlink()
            destroy(root, name)


def main():
    if os.environ.get("DEVKIT_RUNTIME_TEST") != "1":
        raise SystemExit("Set DEVKIT_RUNTIME_TEST=1 to create temporary test containers.")
    proxy_probe = os.environ.get("DEVKIT_PROXY_PROBE", "loopback")
    if proxy_probe not in ("loopback", "bridge"):
        raise SystemExit("DEVKIT_PROXY_PROBE must be loopback or bridge.")
    project = "smoke-" + uuid.uuid4().hex[:8]
    proxy = "devkit-smoke-edge-" + project
    network_exists = subprocess.run(["docker", "network", "inspect", "devkit-proxy"],
                                    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0
    if not network_exists:
        run("docker", "network", "create", "devkit-proxy")
    with tempfile.TemporaryDirectory(prefix="devkit-smoke-") as tmp:
        env["DEVKIT_STATE_DIR"] = str(Path(tmp) / "state")
        env["DEVKIT_CONFIG_DIR"] = str(Path(tmp) / "config")
        if os.environ.get("DEVKIT_REBUILD_PREFLIGHT") == "1":
            try:
                rebuild_checks(tmp, project, preflight_only=True)
            finally:
                if not network_exists:
                    run("docker", "network", "rm", "devkit-proxy")
            return
        if os.environ.get("DEVKIT_REBUILD_ONLY") == "1":
            try:
                rebuild_checks(tmp, project)
            finally:
                if not network_exists:
                    run("docker", "network", "rm", "devkit-proxy")
            return
        root = Path(tmp) / "repo"
        shutil.copytree(KIT / "project-template", root)
        cfg = json.loads((root / "devkit.json").read_text())
        cfg["project"] = project
        (root / "devkit.json").write_text(json.dumps(cfg))
        run("git", "init", "-b", "main", cwd=root)
        run("git", "config", "user.name", "Devkit acceptance", cwd=root)
        run("git", "config", "user.email", "devkit@example.invalid", cwd=root)
        run("git", "config", "commit.gpgsign", "false", cwd=root)
        run("git", "config", "core.hooksPath", "/dev/null", cwd=root)
        run("git", "add", ".", cwd=root)
        run("git", "commit", "-m", "Acceptance sample", cwd=root)
        try:
            paths = []
            for index, branch in enumerate(("try/a", "try-a")):
                # Worktrees are created by the user's tools; devkit only runs previews in them.
                task = Path(tmp) / f"task-{index}"
                run("git", "worktree", "add", "-b", branch, task, cwd=root)
                paths.append(task)
                run(CLI, "live", cwd=task)
            a, b = web(project, "try/a"), web(project, "try-a")
            assert a["Config"]["Labels"]["devkit.url"] != b["Config"]["Labels"]["devkit.url"]
            (paths[0] / "message.txt").write_text("First live task")
            (paths[1] / "message.txt").write_text("Second live task")
            assert "First live task" in request(a)
            assert "Second live task" in request(b)
            assert "<strong>1</strong>" in request(a, "POST")
            assert "<strong>0</strong>" in request(b)
            print("PASS: simultaneous live previews, slug collision avoidance, independent data", flush=True)
            run("git", "add", "message.txt", cwd=paths[0])
            run("git", "commit", "-m", "Review version", cwd=paths[0])
            run(CLI, "review", "HEAD", cwd=paths[0])
            review = web(project, mode="review")
            labels = review["Config"]["Labels"]
            image_id = review["Image"]
            assert image_id == labels["devkit.image"]
            (paths[0] / "message.txt").write_text("Agent edits after review build")
            assert "Agent edits after review build" in request(a)
            assert "First live task" in request(review)
            assert "<strong>1</strong>" in request(review, "POST")
            live_marker, review_marker = "live-log-" + project, "review-log-" + project
            log_marker(a, live_marker)
            log_marker(review, review_marker)
            live_id = a["Config"]["Labels"]["devkit.preview"]
            review_id = labels["devkit.preview"]
            # The review started last. Exec must still select the live checkout.
            code = "import os, sys; print(os.getuid(), os.getgid(), sys.stdin.read(), open('message.txt').read())"
            result = subprocess.run([CLI, "exec", "python", "-c", code], cwd=paths[0], env=env,
                                    input="stdin", text=True, capture_output=True, check=True)
            assert result.stdout.strip() == f"{os.getuid()} {os.getgid()} stdin Agent edits after review build"
            result = subprocess.run([CLI, "exec", "-s", "web", "python", "-c", "raise SystemExit(23)"],
                                    cwd=paths[1], env=env)
            assert result.returncode == 23
            print("PASS: live exec selection, UID/GID, stdin and service exit status", flush=True)
            live_logs, review_logs = exact_logs(root, live_id), exact_logs(root, review_id)
            assert live_marker in live_logs and review_marker not in live_logs
            assert review_marker in review_logs and live_marker not in review_logs
            assert web(project, "try/a")["Id"] == a["Id"]
            assert web(project, mode="review")["Id"] == review["Id"]
            assert "<strong>1</strong>" in request(a) and "<strong>1</strong>" in request(review)
            run(CLI, "stop", review_id, cwd=root)
            stopped = web(project, mode="review")
            assert stopped["Id"] == review["Id"] and compose_ids(review_id) == {review["Id"]}
            assert not stopped["State"]["Running"] and stopped["State"]["Status"] == "exited"
            assert review_marker in exact_logs(root, review_id)
            still_stopped = web(project, mode="review")
            assert not still_stopped["State"]["Running"] and still_stopped["Id"] == stopped["Id"]
            assert still_stopped["Mounts"] == stopped["Mounts"]
            print("PASS: exact live/review log isolation and retained stopped logs without lifecycle/data changes", flush=True)
            run(CLI, "start", labels["devkit.preview"], cwd=root)
            review = web(project, mode="review")
            assert review["Image"] == image_id
            assert "<strong>1</strong>" in request(review)
            print("PASS: commit-based image stays fixed; stop/start retains data", flush=True)
            run("docker", "run", "-d", "--name", proxy, "--network", "devkit-proxy",
                "-p", "127.0.0.1::443", "-v", "/var/run/docker.sock:/var/run/docker.sock:ro",
                "traefik:v3", "--entrypoints.websecure.address=:443", "--providers.docker=true",
                "--providers.docker.exposedbydefault=false", "--providers.docker.network=devkit-proxy")
            address = run("docker", "port", proxy, "443/tcp", capture=True).strip()
            port = address.rsplit(":", 1)[1]
            host = labels["devkit.url"].removeprefix("https://")
            probe = ["curl", "-ksS", "--connect-timeout", "3", "--max-time", "5", "--noproxy", "*", "--resolve",
                     f"{host}:{port}:127.0.0.1", f"https://{host}:{port}/"]
            if proxy_probe == "bridge":
                # Same proxy/Host route from the fixture network on hosts where
                # Docker's loopback published-port path is unavailable. This
                # smoke check deliberately does not validate certificates.
                code = ("import http.client,ssl; "
                        f"c=http.client.HTTPSConnection({proxy!r},443,timeout=5,context=ssl._create_unverified_context()); "
                        f"c.request('GET','/',headers={{'Host':{host!r}}}); "
                        "r=c.getresponse(); print(r.read().decode()); c.close()")
                probe = ["docker", "exec", review["Id"], "python", "-c", code]
            for attempt in range(30):
                try:
                    response = subprocess.run(probe, text=True, capture_output=True, timeout=10)
                except subprocess.TimeoutExpired:
                    continue
                if "First live task" in response.stdout:
                    break
                time.sleep(1)
            else:
                raise AssertionError("Traefik did not route to the review app")
            print(f"PASS: real Traefik hostname routing over test TLS via {proxy_probe} (not certificate verification/ACME)", flush=True)
            # Only the second disposable checkout is orphaned; both surviving
            # previews retain their exact containers, volumes and SQLite sentinel.
            orphan_id = b["Config"]["Labels"]["devkit.preview"]
            run("git", "worktree", "remove", "--force", paths[1], cwd=root)
            before = {c["Id"] for c in containers(project)}
            # A replacement directory at the old path blocks even confirmed GC.
            paths[1].mkdir()
            uncertain = json.loads(run(CLI, "gc", "--yes", "--json", cwd=root, capture=True))
            assert uncertain["complete"] and uncertain["data"]["apply"]
            kept = {t["id"]: t["reason"] for t in uncertain["data"]["targets"] if t["outcome"] == "kept"}
            assert kept == {live_id: "source_present", review_id: "source_present", orphan_id: "source_unknown"}, kept
            assert any(c["target"] == orphan_id and c["status"] == "warn" for c in uncertain["checks"])
            assert {c["Id"] for c in containers(project)} == before
            paths[1].rmdir()
            gc_plan = json.loads(run(CLI, "gc", "--json", cwd=root, capture=True))
            assert gc_plan["complete"] and not gc_plan["data"]["apply"]
            targets = {t["id"]: t["outcome"] for t in gc_plan["data"]["targets"]}
            assert targets == {live_id: "kept", review_id: "kept", orphan_id: "planned"}, targets
            assert {c["Id"] for c in containers(project)} == before
            orphan_ids = compose_ids(orphan_id)
            assert orphan_ids == {b["Id"]}
            gc_applied = json.loads(run(CLI, "gc", "--yes", "--json", cwd=root, capture=True))
            assert gc_applied["complete"] and gc_applied["data"]["apply"]
            targets = {t["id"]: t["outcome"] for t in gc_applied["data"]["targets"]}
            assert targets == {live_id: "kept", review_id: "kept", orphan_id: "destroyed"}, targets
            for prior in (a, review):
                after = next(c for c in containers(project) if c["Id"] == prior["Id"])
                assert after["Mounts"] == prior["Mounts"]
                assert "<strong>1</strong>" in request(after)
            assert_removed(orphan_id, orphan_ids)
            assert not (root / ".git/devkit/runs" / orphan_id).exists()
            print("PASS: GC JSON exact orphan outcome; surviving containers, volumes and data retained", flush=True)
            rebuild_checks(tmp, project + "-rebuild")
        finally:
            subprocess.run(["docker", "rm", "-f", proxy], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            for path in (root / ".git/devkit/runs").glob("*/compose.json"):
                destroy(root, path.parent.name)
            if not network_exists:
                run("docker", "network", "rm", "devkit-proxy")
    print("PASS: test containers and volumes cleaned up; downloaded image caches retained", flush=True)


if __name__ == "__main__":
    main()
