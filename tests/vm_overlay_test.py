"""Offline Fedora provisioning, without a host service manager or real guest."""
import json
from pathlib import Path
import runpy
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parents[1] / "cmd/devkit/agent-assets/devkit-vms/create-overlay.py"
LINK = "/etc/systemd/system/multi-user.target.wants/mcelog.service"
UNIT = "/usr/lib/systemd/system/mcelog.service"
AMD = "vendor_id\t: AuthenticAMD\ncpu family\t: 26\n"
STOCK_SHA256 = "78d3ea288eebc5583a1ad0ea169ba1f41b20b6db89508b1f501ad61c6d01b056"


class Guest:
    """Small in-memory appliance filesystem. Only the guest API can remove links."""
    def __init__(self):
        self.release = 'NAME="Fedora Linux"\nID=fedora\n'
        self.links = {LINK: UNIT, LINK.replace("mcelog", "other"): "/other"}
        self.roots = ["btrfsvol:/dev/sda3/root"]
        self.writable = False
        self.mounts = {}
        self.mounted_ro = {}
        self.extra_paths = set()
        self.unit_digest = STOCK_SHA256

    def exists(self, path):
        return path in self.extra_paths or self.is_file(path)

    def checksum(self, algorithm, path):
        assert algorithm == "sha256" and path == UNIT and self.is_file(path)
        return self.unit_digest

    def inspect_os(self):
        return self.roots

    def inspect_get_mountpoints(self, root):
        return {"/": root, **self.mounts}

    def mount_ro(self, root, path):
        self.mounted_ro[path] = root

    def umount_all(self):
        self.mounted_ro.clear()

    def mount(self, root, path):
        assert root == self.roots[0] and path == "/"
        self.writable = True

    def is_file(self, path, **kwargs):
        if path in self.links:
            return kwargs.get("followsymlinks", False) and self.links[path] == "/usr/lib/os-release"
        if "/usr" in self.mounts and self.mounted_ro.get("/usr") != self.mounts["/usr"]:
            return False  # /etc/os-release points into /usr.
        return path in ("/etc/os-release", "/usr/lib/os-release", UNIT)

    def cat(self, path):
        assert path in ("/etc/os-release", "/usr/lib/os-release")
        return self.release

    def is_symlink(self, path):
        return path in self.links

    def readlink(self, path):
        return self.links[path]

    def realpath(self, path):
        return self.links.get(path, path)

    def rm(self, path):
        assert self.writable
        del self.links[path]


class OverlayTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.api = runpy.run_path(str(SCRIPT))

    def test_only_unsupported_amd(self):
        check = self.api["affected_cpu"]
        self.assertTrue(check(AMD))
        self.assertTrue(check(AMD.replace("26", "16")))
        for cpu in ("", "model name: AMD", AMD.replace("26", "15"),
                    AMD.replace("26", "unknown"), AMD.replace("AuthenticAMD", "GenuineIntel")):
            self.assertFalse(check(cpu), cpu)

    def test_disable_only_stock_fedora_link_and_repeat(self):
        guest = Guest()
        expected = guest.links.copy()
        del expected[LINK]
        for _ in range(2):
            self.api["disable_mcelog"](guest)
            self.assertEqual(guest.links, expected)

    def test_preserve_other_guests_and_custom_units(self):
        for release in ("ID=bazzite\nID_LIKE=fedora", "ID=ubuntu", "ID=fedora-coreos", ""):
            guest = Guest()
            guest.release = release
            self.api["disable_mcelog"](guest)
            self.assertEqual(guest.links[LINK], UNIT)
            self.assertFalse(guest.writable)
        for roots in ([], ["one", "two"]):
            guest = Guest()
            guest.roots = roots
            self.api["disable_mcelog"](guest)
            self.assertEqual(guest.links[LINK], UNIT)
        guest = Guest()
        guest.links[LINK] = "/etc/systemd/system/custom.service"
        self.api["disable_mcelog"](guest)
        self.assertEqual(guest.links[LINK], "/etc/systemd/system/custom.service")

    def assert_preserved(self, guest):
        before = guest.links.copy()
        self.assertFalse(self.api["disable_mcelog"](guest))
        self.assertEqual(guest.links, before)
        self.assertFalse(guest.writable)

    def test_ambiguous_os_identity_never_mounts_writable(self):
        for release in ("ID=fedora\nID=bazzite", "ID=bazzite\nID=fedora",
                        'ID="fedora"\n ID = ubuntu', "ID=fedora\nID=fedora"):
            with self.subTest(release=release):
                guest = Guest()
                guest.release = release
                self.assert_preserved(guest)
        guest = Guest()
        guest.links["/etc/os-release"] = "/missing"
        self.assert_preserved(guest)

    def test_preserve_local_units_masks_and_dropins(self):
        for directory in ("/etc/systemd/system", "/etc/systemd/system.control",
                          "/etc/systemd/system.attached", "/usr/local/lib/systemd/system",
                          "/usr/lib/systemd/system"):
            unit = directory + "/mcelog.service"
            with self.subTest(directory=directory):
                guest = Guest()
                guest.extra_paths.add(unit + ".d")
                self.assert_preserved(guest)
                if unit != UNIT:
                    guest = Guest()
                    guest.extra_paths.add(unit)
                    self.assert_preserved(guest)
                    guest = Guest()
                    guest.links[unit] = "/dev/null"
                    self.assert_preserved(guest)

    def test_preserve_modified_package_unit(self):
        guest = Guest()
        guest.unit_digest = "0" * 64
        self.assert_preserved(guest)

    def test_separate_usr_checked_read_only(self):
        guest = Guest()
        guest.mounts["/usr"] = "/dev/sda4"
        self.assertTrue(self.api["disable_mcelog"](guest))
        self.assertNotIn(LINK, guest.links)
        guest = Guest()
        guest.mounts = {"/usr": "/dev/sda4", "/usr/local": "/dev/sda5"}
        guest.extra_paths.add("/usr/local/lib/systemd/system/mcelog.service")
        self.assert_preserved(guest)
        self.assertEqual(guest.mounted_ro["/usr/local"], "/dev/sda5")

    def test_skip_mounts_hiding_unit_configuration(self):
        for path in ("/etc", "/etc/systemd", "/usr/lib/systemd", "/usr/local/lib"):
            with self.subTest(path=path):
                guest = Guest()
                guest.mounts[path] = "/dev/sda4"
                self.assert_preserved(guest)

    @unittest.skipUnless(shutil.which("qemu-img"), "requires qemu-img")
    def test_exclusive_creation_and_failed_inspection(self):
        create = self.api["create_overlay"]
        with tempfile.TemporaryDirectory() as d:
            base = Path(d) / "base.qcow2"
            disk = Path(d) / "new.qcow2"
            subprocess.run(["qemu-img", "create", "-q", "-f", "qcow2", base, "32M"], check=True)
            before = base.read_bytes()
            with patch.dict(create.__globals__, inspect_overlay=lambda path: self.fail("unexpected inspection")):
                create(base, disk, "vendor_id: GenuineIntel\ncpu family: 6")
                info = json.loads(subprocess.check_output(["qemu-img", "info", "--output=json", disk]))
                self.assertEqual(info["full-backing-filename"], str(base))
                with self.assertRaises(FileExistsError):
                    create(base, disk, AMD)
            def fail_inspection(path):
                self.assertNotEqual(path, base)
                raise RuntimeError("inspection failed")
            with patch.dict(create.__globals__, inspect_overlay=fail_inspection):
                with self.assertRaisesRegex(RuntimeError, "inspection failed"):
                    create(base, Path(d) / "failed.qcow2", AMD)
            self.assertEqual(set(Path(d).iterdir()), {base, disk})
            self.assertEqual(before, base.read_bytes())


if __name__ == "__main__":
    unittest.main()
