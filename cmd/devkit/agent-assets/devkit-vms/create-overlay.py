"""Create a fresh qcow2 overlay, applying the Fedora AMD policy before publication."""
import argparse
import os
from pathlib import Path
import subprocess
import tempfile

LINK = "/etc/systemd/system/multi-user.target.wants/mcelog.service"
UNIT = "/usr/lib/systemd/system/mcelog.service"
# From the signed x86_64 mcelog RPMs 175-{13.fc43,14.fc44,15.fc45}.
STOCK_SHA256 = "78d3ea288eebc5583a1ad0ea169ba1f41b20b6db89508b1f501ad61c6d01b056"
LOCAL_UNIT_DIRS = ("/etc/systemd/system.control", "/etc/systemd/system",
                   "/etc/systemd/system.attached", "/usr/local/lib/systemd/system")


def affected_cpu(cpuinfo):
    fields = {}
    for line in cpuinfo.split("\n\n", 1)[0].splitlines():
        key, _, value = line.partition(":")
        fields[key.strip()] = value.strip()
    family = fields.get("cpu family", "")
    return fields.get("vendor_id") == "AuthenticAMD" and family.isdecimal() and int(family) >= 16


def is_fedora(g):
    release = "/etc/os-release"
    if not g.is_symlink(release) and not g.exists(release):
        release = "/usr/lib/os-release"
    if not g.is_file(release, followsymlinks=True):
        return False
    ids = [line for line in g.cat(release).splitlines() if line.partition("=")[0].strip() == "ID"]
    return len(ids) == 1 and ids[0] in ("ID=fedora", 'ID="fedora"', "ID='fedora'")


def stock_unit(g):
    # A wants link to the package still activates a higher-priority local unit.
    for directory in LOCAL_UNIT_DIRS:
        unit = directory + "/mcelog.service"
        if g.is_symlink(unit) or g.exists(unit):
            return False
    for directory in (*LOCAL_UNIT_DIRS, os.path.dirname(UNIT)):
        dropins = directory + "/mcelog.service.d"
        if g.is_symlink(dropins) or g.exists(dropins):
            return False
    return (g.is_file(UNIT) and g.realpath(UNIT) == UNIT
            and g.checksum("sha256", UNIT) == STOCK_SHA256)


def disable_mcelog(g):
    roots = g.inspect_os()
    if len(roots) != 1:
        return False
    mounts = g.inspect_get_mountpoints(roots[0])
    root = mounts.get("/")
    # Never inspect shadowed configuration or edit a hidden root copy.
    if not root or any((path + "/").startswith(("/etc/", "/usr/lib/", "/usr/local/lib/"))
                       for path in mounts):
        return False
    g.mount_ro(root, "/")
    for directory in ("/usr", "/usr/local"):
        if directory in mounts:
            g.mount_ro(mounts[directory], directory)
    if not is_fedora(g):
        return False
    parent = os.path.dirname(LINK)
    if (not g.is_symlink(LINK) or g.realpath(parent) != parent or g.readlink(LINK) != UNIT
            or not stock_unit(g)):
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
