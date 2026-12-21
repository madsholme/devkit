#!/usr/bin/env python3
"""Run bootstrap distro branches with mocked host commands; never invokes real sudo."""
import ast
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "bootstrap.sh"
# The bootstrap script starts this mock for every host command. Avoid loading
# site packages and parser modules per command under the ten-second deadline.
MOCK = r'''#!/usr/bin/python3 -S
import os, sys
name=os.path.basename(sys.argv[0])
args=sys.argv[1:]
root=os.environ['MOCK_ROOT']
if name=='sudo':
 name,args=args[0],args[1:]
with open(os.path.join(root,'calls'),'a') as f: f.write(ascii([name,*args])+'\n')
if name=='id':
 if args[0]=='-u': print('1234')
 elif args[0]=='-gn': print('developers')
 elif args[0]=='-g': print('5678')
 elif args[0]=='-un': print('demo')
 elif args[0]=='-nG':
  with open(os.path.join(root,'groups')) as f: print(f.read())
 else: sys.exit(90)
elif name=='uname': print(os.environ.get('MOCK_ARCH','x86_64'))
elif name=='getent': print('group:x:1000:')
elif name=='usermod':
 assert args[0]=='-aG' and args[2]=='demo'
 with open(os.path.join(root,'groups'),'a') as f: f.write(' '+args[1])
elif name in ('mktemp','tee','chmod','ln','rm'):
 assert all(os.path.dirname(p)==root+'/units' for p in args if not p.startswith('-') and p!='0644')
 os.execv('/usr/bin/'+name,[name,*args])
elif name=='stat':
 assert args==['-c','%u',root+'/run/user/1234/devkit-secrets']
 print('0')
elif name=='findmnt':
 assert args==['-n','-M',root+'/run/user/1234','-t','tmpfs']
 sys.exit(1 if os.environ.get('MOCK_DISK') else 0)
elif name=='/usr/bin/python3':
 # Run the real repair on disposable directories, simulating only ownership.
 assert args==['-I','-S','-','1234','5678']
 import types
 original=os.fstat
 def metadata(fd):
  st=original(fd)
  path=os.readlink('/proc/self/fd/'+str(fd))
  assert path in (root+'/run/user/1234',root+'/run/user/1234/devkit-secrets')
  return types.SimpleNamespace(st_uid=1234 if path.endswith('/1234') else 0,
                               st_gid=0,st_mode=st.st_mode,st_dev=st.st_dev)
 def change_owner(fd,uid,gid):
  assert original(fd).st_mode & 0o777==0o700
  assert (uid,gid)==(1234,5678)
  with open(root+'/owner','w') as f: f.write(str(original(fd).st_ino))
 os.fstat,os.fchown=metadata,change_owner
 sys.argv=args[2:]
 exec(sys.stdin.read(),{})
elif name=='systemctl':
 if 'devkit-runtime-secrets.service' in args and args[0]=='enable' and os.environ.get('MOCK_UNIT_FAIL'):
  sys.exit(43)
 if args[0]=='is-active': sys.exit(0 if os.environ.get('MOCK_ACTIVE')=='yes' else 1)
 if args[0]=='cat': sys.exit(0 if os.environ.get('MOCK_MODULAR')=='yes' else 1)
elif name in ('apt-get','dnf'):
 if os.environ.get('MOCK_FAIL')=='yes' and 'swtpm' in args: sys.exit(42)
elif name=='docker': print('Docker mock')
elif name=='tailscale': print('100.64.0.1' if args[0]=='ip' else 'mock')
elif name=='loginctl': print('yes')
elif name=='git': print('demo@example.test')
elif name in ('firewall-cmd','ufw'): sys.exit(1)
else: sys.exit(90)
'''

class Bootstrap(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        mock = self.bin / 'mock'
        mock.write_text(MOCK)
        mock.chmod(0o755)
        for name in ('sudo', 'id', 'uname', 'getent', 'usermod', 'systemctl',
                     'apt-get', 'dnf', 'docker', 'tailscale', 'loginctl', 'git',
                     'firewall-cmd', 'ufw', 'stat', 'findmnt'):
            (self.bin / name).symlink_to(mock)
        (self.root / 'groups').write_text('demo docker')
        self.units = self.root / 'units'
        self.units.mkdir()
        self.unit = self.units / 'devkit-runtime-secrets.service'
        # Redirect host paths into a disposable filesystem.
        script = SCRIPT.read_text().replace('/etc/os-release', str(self.root / 'os-release'))
        script = script.replace('/run/systemd/system', str(self.root))
        script = script.replace('/etc/systemd/system', str(self.units))
        script = script.replace('/run/user/', str(self.root)+'/run/user/')
        self.runtime = self.root/'run/user/1234'
        self.script = self.root / 'bootstrap.sh'
        self.script.write_text(script)

    def run_bootstrap(self, distro='ubuntu', args=('--qemu',), **overrides):
        (self.root / 'os-release').write_text(f'ID={distro}\nVERSION_CODENAME=noble\n')
        env = dict(os.environ, PATH=str(self.bin)+':/usr/bin:/bin', MOCK_ROOT=str(self.root), **overrides)
        result = subprocess.run(['sh', str(self.script), *args], cwd=self.root, env=env, capture_output=True, text=True, timeout=10)
        calls = [ast.literal_eval(s) for s in (self.root / 'calls').read_text().splitlines()] if (self.root/'calls').exists() else []
        return result, calls

    def test_ubuntu_and_idempotent_groups(self):
        result, calls = self.run_bootstrap()
        self.assertEqual(result.returncode, 0, result.stderr)
        packages = next(c for c in calls if c[0]=='apt-get' and 'swtpm' in c)
        self.assertTrue(any(c[0] == 'apt-get' and 'age' in c for c in calls))
        self.assertIn('qemu-system-x86', packages)
        self.assertIn('ovmf', packages)
        self.assertIn(['systemctl','enable','--now','libvirtd.service'], calls)
        self.assertEqual(sum(c[0]=='usermod' for c in calls), 2)
        result, calls = self.run_bootstrap()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(sum(c[0]=='usermod' for c in calls), 2)

    def test_fedora_modular_and_spice(self):
        result, calls = self.run_bootstrap('fedora', MOCK_MODULAR='yes')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(any(c[0] == 'dnf' and 'age' in c for c in calls))
        packages = next(c for c in calls if c[0]=='dnf' and 'swtpm' in c)
        for package in ('qemu-ui-spice-core','qemu-device-display-qxl','edk2-ovmf','libvirt-daemon-kvm'):
            self.assertIn(package, packages)
        self.assertIn(['systemctl','enable','--now','virtqemud.socket','virtqemud-ro.socket'], calls)

    def test_existing_daemon_is_preserved(self):
        result, calls = self.run_bootstrap('fedora', MOCK_MODULAR='yes', MOCK_ACTIVE='yes')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual([c for c in calls if c[0]=='systemctl' and 'enable' in c],
                         [['systemctl','enable','--now',self.unit.name]])

    def test_boot_unit_prepares_private_directory_for_installing_user(self):
        result, calls = self.run_bootstrap('debian', args=())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(['systemctl','enable','--now',self.unit.name], calls)
        self.assertEqual(self.unit.stat().st_mode & 0o777, 0o644)
        lines = self.unit.read_text().splitlines()
        for line in ['User=demo', 'Group=developers', 'Type=oneshot',
                     'Requires=user-runtime-dir@1234.service', 'After=user-runtime-dir@1234.service',
                     'Before=docker.service user@1234.service', 'WantedBy=docker.service user@1234.service']:
            self.assertIn(line, lines)
        commands = [shlex.split(line.split('=',1)[1]) for line in lines if line.startswith('ExecStart')]
        self.assertIn('--mountpoint', commands[0])
        self.assertIn(str(self.runtime), commands[0])
        self.assertIn('tmpfs', commands[0])
        # Execute the directory commands as this test user against an empty
        # runtime, then simulate another boot and a rerun with a mounted dir.
        runtime = self.runtime
        runtime.mkdir(parents=True)
        target = runtime / 'devkit-secrets'
        def prepare():
            for argv in commands[1:]:
                self.assertIn(argv[0], ('/usr/bin/test', '/usr/bin/install'))
                self.assertEqual(argv[-1], str(target))
                subprocess.run(argv, check=True)
        prepare()
        self.assertEqual(target.stat().st_mode & 0o777, 0o700)
        target.rmdir()
        prepare()
        inode = target.stat().st_ino
        (target/'keep').write_text('kept')
        prepare()
        self.assertEqual(target.stat().st_ino, inode)
        self.assertEqual((target/'keep').read_text(), 'kept')
        target.rename(runtime/'original')
        target.symlink_to(runtime/'original')
        with self.assertRaises(subprocess.CalledProcessError):
            prepare()
        if shutil.which('systemd-analyze'):
            check = subprocess.run(['systemd-analyze','verify',str(self.unit)], capture_output=True, text=True, timeout=10)
            self.assertEqual(check.returncode, 0, check.stderr)

    def test_only_empty_docker_directory_on_tmpfs_is_repaired_in_place(self):
        self.runtime.mkdir(parents=True, mode=0o700)
        target = self.runtime/'devkit-secrets'
        target.mkdir()
        target.chmod(0o755)
        inode = target.stat().st_ino
        (target/'keep').write_text('kept')
        result, _ = self.run_bootstrap(args=())
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual((target/'keep').read_text(), 'kept')
        (target/'keep').unlink()
        result, _ = self.run_bootstrap(args=(), MOCK_DISK='yes')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(target.stat().st_mode & 0o777, 0o755)
        self.assertFalse((self.root/'owner').exists())
        result, _ = self.run_bootstrap(args=())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(target.stat().st_mode & 0o777, 0o700)
        self.assertEqual((self.root/'owner').read_text(), str(inode))

    def test_runtime_unit_preserves_edits_and_rejects_symlinks(self):
        result, _ = self.run_bootstrap(args=())
        self.assertEqual(result.returncode, 0, result.stderr)
        original = self.unit.stat().st_ino
        result, _ = self.run_bootstrap(args=())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.unit.stat().st_ino, original)
        self.unit.write_text('custom unit')
        result, _ = self.run_bootstrap(args=())
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.unit.read_text(), 'custom unit')
        self.unit.rename(self.root/'custom')
        self.unit.symlink_to(self.root/'custom')
        result, _ = self.run_bootstrap(args=())
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(self.unit.is_symlink())
        self.assertEqual((self.root/'custom').read_text(), 'custom unit')

    def test_runtime_unit_start_failure_stops_bootstrap(self):
        result, _ = self.run_bootstrap(args=(), MOCK_UNIT_FAIL='yes')
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn('==> Done',result.stdout)

    def test_arm_and_normal_bootstrap(self):
        result, calls = self.run_bootstrap(MOCK_ARCH='aarch64')
        self.assertEqual(result.returncode, 0, result.stderr)
        packages = next(c for c in calls if c[0]=='apt-get' and 'swtpm' in c)
        self.assertIn('qemu-system-arm', packages)
        self.assertIn('qemu-efi-aarch64', packages)
        (self.root/'calls').unlink()
        result, calls = self.run_bootstrap(args=())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(any('swtpm' in c or 'libvirt' in c for c in calls))

    def test_failure_stops_before_groups_and_services(self):
        result, calls = self.run_bootstrap(MOCK_FAIL='yes')
        self.assertEqual(result.returncode, 42)
        self.assertFalse(any(c[0] in ('usermod','systemctl') for c in calls))

    def test_unknown_option_has_no_side_effects(self):
        result, calls = self.run_bootstrap(args=('--typo',))
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(calls, [])

if __name__ == '__main__':
    unittest.main()
