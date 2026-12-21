#!/usr/bin/env python3
"""Exercise dashboard commits with real Git and pnpm in a disposable repository."""
import os
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def main():
    with tempfile.TemporaryDirectory(prefix="devkit hook ") as tmp:
        repo = Path(tmp)
        env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")

        def git(*args, fail=False):
            result = subprocess.run(["git", *args], cwd=repo, env=env, text=True,
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
            if (result.returncode != 0) != fail:
                raise AssertionError(result.stdout)
            return result.stdout.strip()

        files = subprocess.check_output(
            ["git", "ls-files", "-z", "--", ".gitignore", "frontend", "web",
             "project-template/AGENTS.md"], cwd=ROOT, env=env)
        subprocess.run(["git", "checkout-index", "-z", "--stdin", f"--prefix={repo}/"],
                       cwd=ROOT, env=env, input=files, check=True)
        git("init", "-b", "main")
        git("config", "user.name", "Dashboard test")
        git("config", "user.email", "test@example.invalid")
        git("add", ".")
        git("commit", "-m", "Initial dashboard")
        git("config", "core.hooksPath", str(ROOT / ".githooks"))

        # Backend commits must work without any frontend dependencies.
        (repo / "backend.go").write_text("package test\n")
        git("add", "backend.go")
        git("commit", "-m", "Backend only")
        (repo / "frontend/node_modules").symlink_to(ROOT / "frontend/node_modules")
        guidance = repo / "project-template/AGENTS.md"
        guidance.write_text("staged-guidance-123")
        git("add", "project-template/AGENTS.md")
        guidance.write_text("unstaged-guidance-456")
        (repo / "backend.go").write_text("unrelated change")
        (repo / "frontend/public/private.txt").write_text("untracked")
        git("commit", "-m", "Change guidance")
        git("grep", "-l", "staged-guidance-123", "HEAD", "--", "web/dist/assets")
        git("grep", "-l", "unstaged-guidance-456", "HEAD", "--", "web/dist/assets", fail=True)
        assert guidance.read_text() == "unstaged-guidance-456"
        assert git("show", "HEAD:backend.go") == "package test"
        assert not git("status", "--porcelain", "--", "web/dist")
        assert not (repo / "web/dist/private.txt").exists()

        asset = repo / "web/dist/index.html"
        original = asset.read_bytes()
        asset.write_text("local edits")
        public = repo / "frontend/public/example.txt"
        public.write_text("included")
        git("add", "frontend/public/example.txt")
        before = git("write-tree")
        git("commit", "-m", "Protect local edits", fail=True)
        assert asset.read_text() == "local edits" and git("write-tree") == before
        asset.write_bytes(original)
        git("commit", "-m", "Add public file")
        assert git("show", "HEAD:web/dist/example.txt") == "included"

        # A manual build may already have removed obsolete output in the worktree.
        public.unlink()
        git("add", "frontend/public/example.txt")
        (repo / "web/dist/example.txt").unlink()
        git("commit", "-m", "Remove public file")
        assert not git("status", "--porcelain", "--", "web/dist")
        assert not git("ls-tree", "HEAD", "--", "web/dist/example.txt")

        # Changing a linked binary icon must also update its generated copy.
        icon = repo / "web/favicon.ico"
        icon.write_bytes(icon.read_bytes() + b"\x00fixture")
        git("add", "web/favicon.ico")
        git("commit", "-m", "Change icon")
        assert git("rev-parse", "HEAD:web/favicon.ico") == git("rev-parse", "HEAD:web/dist/favicon.ico")

        asset.write_text("incorrect bundle")
        git("add", "web/dist/index.html")
        before = git("write-tree")
        git("commit", "-m", "Reject stale assets", fail=True)
        assert git("write-tree") == before and asset.read_text() == "incorrect bundle"
        git("restore", "--source=HEAD", "--staged", "--worktree", "web/dist/index.html")

        (repo / "frontend/src/main.ts").write_text("const broken: string = 42\n")
        git("add", "frontend/src/main.ts")
        before = git("write-tree")
        failure = git("commit", "-m", "Reject invalid TypeScript", fail=True)
        assert "TS2322" in failure, failure
        assert git("write-tree") == before and not git("status", "--porcelain", "--", "web/dist")
        print("Dashboard hook acceptance passed")


if __name__ == "__main__":
    main()
