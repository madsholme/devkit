"""Create a fresh qcow2 overlay, applying the Fedora AMD policy before publication."""
import argparse
import os
from pathlib import Path
import subprocess
import tempfile

LINK = "/etc/systemd/system/multi-user.target.wants/mcelog.service"
UNIT = "/usr/lib/systemd/system/mcelog.service"


def affected_cpu(cpuinfo):
    fields = {}
    for line in cpuinfo.split("\n\n", 1)[0].splitlines():
        key, _, value = line.partition(":")
        fields[key.strip()] = value.strip()
    family = fields.get("cpu family", "")
    return fields.get("vendor_id") == "AuthenticAMD" and family.isdecimal() and int(family) >= 16


def disable_mcelog(g):
    roots = g.inspect_os()
    if len(roots) != 1:
        return False
    root = g.inspect_get_mountpoints(roots[0]).get("/")
    if not root:
        return False
    g.mount_ro(root, "/")
    release = "/etc/os-release"
    if not g.is_file(release, followsymlinks=True):
        release = "/usr/lib/os-release"
    if not g.is_file(release, followsymlinks=True):
        return False
    if not any(line in ("ID=fedora", 'ID="fedora"', "ID='fedora'") for line in g.cat(release).splitlines()):
        return False
    # Match the Fedora package's single [Install] link. Keep overrides and masks.
    parent = os.path.dirname(LINK)
    if (not g.is_symlink(LINK) or g.realpath(parent) != parent or g.readlink(LINK) != UNIT
            or not g.is_file(UNIT) or g.is_symlink("/etc/systemd/system/mcelog.service")
            or g.is_file("/etc/systemd/system/mcelog.service")
            or g.is_dir("/etc/systemd/system/mcelog.service.d")):
        return False
    g.umount_all()
    g.mount(root, "/")
    if g.realpath(parent) != parent or g.readlink(LINK) != UNIT:
        raise RuntimeError("mcelog enablement changed while remounting")
    g.rm(LINK)
    if g.is_symlink(LINK):
        raise RuntimeError("mcelog remains enabled")
    return True


def inspect_overlay(path):
    import guestfs

    g = guestfs.GuestFS(python_return_dict=True)
    try:
        g.set_backend("direct")
        g.set_network(False)
        g.add_drive_opts(str(path), format="qcow2")
        g.launch()
        changed = disable_mcelog(g)
        g.shutdown()
        return changed
    finally:
        g.close()


def create_overlay(base, disk, cpuinfo):
    base = base.resolve(strict=True)
    if os.path.lexists(disk):
        raise FileExistsError(disk)
    # Work in a private sibling directory. Never open an existing destination
    # for writing, even if another creator wins the race during inspection.
    with tempfile.TemporaryDirectory(dir=disk.parent) as tmp:
        path = Path(tmp) / "disk.qcow2"
        command = ["qemu-img", "create", "-q", "-f", "qcow2", "-F", "qcow2", "-b", base, path]
        subprocess.run(command, check=True)
        if affected_cpu(cpuinfo) and not inspect_overlay(path):
            # Even a read-only mount may replay a journal. Publish a clean overlay.
            path.unlink()
            subprocess.run(command, check=True)
        os.link(path, disk)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("base", type=Path)
    parser.add_argument("disk", type=Path)
    args = parser.parse_args()
    create_overlay(args.base, args.disk, Path("/proc/cpuinfo").read_text())
