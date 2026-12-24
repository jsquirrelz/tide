"""Offline tests for ship.py: input hashing, reuse planning and pinning. Go is real; no Docker."""
import hashlib, io, json, os, pathlib, shutil, subprocess, sys, tarfile, tempfile, unittest
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import ship

MAIN = 'package main\n\nimport _ "example.test/m/lib"\n\nfunc main() {}\n'
LIB = 'package lib\n\nimport _ "embed"\n\n//go:embed data.txt\nvar Data string\n'
ROLES = [('app', 'Dockerfile.app', './cmd/app', ()), ('static', 'Dockerfile.static', None, ('static',))]


class Source:
    """A minimal module laid out the way ship-build.sh extracts a commit."""

    def __init__(self, root):
        self.out = pathlib.Path(root)
        self.src = self.out / 'source'
        for name, text in {'go.mod': 'module example.test/m\n\ngo 1.21\n', 'go.sum': '', '.dockerignore': '**\n',
                           'Dockerfile.app': 'FROM scratch\n', 'Dockerfile.static': 'FROM scratch\n',
                           'cmd/app/main.go': MAIN, 'lib/lib.go': LIB, 'lib/data.txt': 'one\n', 'lib/lib_test.go': 'package lib\n',
                           'other/other.go': 'package other\n', 'static/conf': 'a\n'}.items():
            self.write(name, text)
        (self.out / 'REV').write_text('a' * 40 + '\n')

    def write(self, name, text):
        p = self.src / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)

    def hashes(self):
        return {role: ship.input_hash(self.src, ship.role_inputs(self.src, df, main, dirs)) for role, df, main, dirs in ROLES}


def oci_archive(path, tamper=False):
    """An OCI layout whose index points at a linux/amd64 manifest through a nested index, as buildx writes it."""
    blobs = {}

    def add(data):
        d = 'sha256:' + hashlib.sha256(data).hexdigest()
        blobs[d] = data
        return d, len(data)

    layer, lsize = add(b'layer')
    config, csize = add(json.dumps(dict(os='linux', architecture='amd64', config={})).encode())
    manifest = json.dumps(dict(schemaVersion=2, mediaType='application/vnd.oci.image.manifest.v1+json',
                               config=dict(digest=config, size=csize), layers=[dict(digest=layer, size=lsize)])).encode()
    mdigest, msize = add(manifest)
    nested = json.dumps(dict(manifests=[dict(mediaType='application/vnd.oci.image.manifest.v1+json', digest=mdigest, size=msize,
                                             platform=dict(os='linux', architecture='amd64'))])).encode()
    ndigest, nsize = add(nested)
    if tamper:
        blobs[layer] = b'other'
    with tarfile.open(path, 'w') as t:
        index = json.dumps(dict(manifests=[dict(mediaType='application/vnd.oci.image.index.v1+json', digest=ndigest, size=nsize)])).encode()
        for name, data in [('index.json', index)] + [('blobs/' + d.replace(':', '/'), b) for d, b in blobs.items()]:
            i = tarfile.TarInfo(name); i.size = len(data); t.addfile(i, io.BytesIO(data))
    return mdigest, config


@unittest.skipUnless(shutil.which('go'), 'go is required')
class InputHashTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.s = Source(self.tmp)
        self.base = self.s.hashes()

    def tearDown(self):
        shutil.rmtree(self.tmp)

    def changed(self, name, text):
        self.s.write(name, text)
        now = self.s.hashes()
        changed = {role for role in now if now[role] != self.base[role]}
        self.base = now
        return changed

    def test_imported_package_change_rebuilds_only_its_binary(self):
        self.assertEqual(self.changed('lib/lib.go', LIB + 'var X = 1\n'), {'app'})

    def test_embedded_file_counts(self):
        self.assertEqual(self.changed('lib/data.txt', 'two\n'), {'app'})

    def test_new_file_in_imported_package_counts(self):
        self.assertEqual(self.changed('lib/more.go', 'package lib\n'), {'app'})

    def test_test_files_and_unimported_packages_do_not_count(self):
        self.assertEqual(self.changed('lib/lib_test.go', 'package lib\n\nvar Y = 2\n'), set())
        self.assertEqual(self.changed('other/other.go', 'package other\n\nvar Z = 3\n'), set())

    def test_module_files_and_dockerfile_count(self):
        self.assertEqual(self.changed('go.sum', 'x\n'), {'app'})
        self.assertEqual(self.changed('Dockerfile.static', 'FROM scratch\nUSER 1\n'), {'static'})
        self.assertEqual(self.changed('.dockerignore', '**\n!x\n'), {'app', 'static'})

    def test_declared_directory_counts(self):
        self.assertEqual(self.changed('static/new', 'b\n'), {'static'})

    def test_unlistable_package_builds_without_storing(self):
        self.s.write('cmd/app/main.go', 'package main\n\nimport _ "example.test/m/missing"\n')
        with tempfile.TemporaryDirectory() as state, mock.patch.object(ship, 'ROLES', ROLES), \
                mock.patch.dict(os.environ, TIDE_SHIP_STATE=state), mock.patch('sys.stderr', io.StringIO()), \
                mock.patch('sys.stdout', io.StringIO()):
            roles = ship.plan(self.s.out)
        self.assertEqual(roles['app'], dict(inputHash=None, reuse=False))
        self.assertIsNotNone(roles['static']['inputHash'])


class PlanAndPinTest(unittest.TestCase):
    def setUp(self):
        self.tmp = pathlib.Path(tempfile.mkdtemp())
        self.env = mock.patch.dict(os.environ, TIDE_SHIP_STATE=str(self.tmp / 'state'))
        self.env.start()
        self.roles = mock.patch.object(ship, 'ROLES', [ROLES[1]])
        self.roles.start()

    def tearDown(self):
        self.roles.stop()
        self.env.stop()
        shutil.rmtree(self.tmp)

    def build(self, name, rev, tamper=False):
        out = self.tmp / name
        (out / 'source/static').mkdir(parents=True)
        for f, text in {'Dockerfile.static': 'FROM scratch\n', '.dockerignore': '**\n', 'static/conf': 'a\n'}.items():
            (out / 'source' / f).write_text(text)
        (out / 'REV').write_text(rev)
        with mock.patch('sys.stdout', io.StringIO()):
            roles = ship.plan(out)
            if not roles['static']['reuse']:
                (out / 'build').mkdir()
                self.digest, self.config = oci_archive(out / 'build/static.oci.tar', tamper)
            ship.pin(out)
        return out

    def test_unchanged_inputs_reuse_the_stored_pin(self):
        first = self.build('one', 'a' * 40)
        second = self.build('two', 'b' * 40)
        pin = json.loads((second / 'pins/static.pin').read_text())
        self.assertEqual(pin, dict(image=f'docker.io/library/tide-candidate-static@{self.digest}', configID=self.config))
        self.assertEqual((first / 'pins/static.pin').read_text(), (second / 'pins/static.pin').read_text())
        record = json.loads((second / 'ship.json').read_text())['roles']['static']
        self.assertEqual((record['reused'], record['builtFrom']), (True, 'a' * 40))
        self.assertEqual(ship.bake(second)['target'], {})
        with tarfile.open(second / 'pins/static.oci.tar') as t:
            index = json.load(t.extractfile('index.json'))
        self.assertEqual(index['manifests'][0]['digest'], self.digest)

    def test_tampered_blob_fails_pinning_and_stores_nothing(self):
        with self.assertRaisesRegex(ValueError, 'does not match its digest'):
            self.build('one', 'a' * 40, tamper=True)
        self.assertEqual([p for p in (self.tmp / 'state').rglob('pin.json')], [])

    def test_corrupted_stored_pin_is_refused(self):
        self.build('one', 'a' * 40)
        stored, = (self.tmp / 'state/static').glob('*/image.oci.tar')
        data = stored.read_bytes().replace(b'layer', b'LAYER')
        stored.unlink(); stored.write_bytes(data)
        with self.assertRaisesRegex(ValueError, 'does not match its digest'):
            self.build('two', 'b' * 40)

    def test_force_rebuilds(self):
        self.build('one', 'a' * 40)
        with mock.patch.dict(os.environ, TIDE_SHIP_FORCE='static'), mock.patch('sys.stdout', io.StringIO()):
            out = self.tmp / 'two'
            shutil.copytree(self.tmp / 'one/source', out / 'source')
            (out / 'REV').write_text('b' * 40)
            roles = ship.plan(out, force={'static'})
        self.assertFalse(roles['static']['reuse'])

    def test_prune_keeps_the_newest_pins(self):
        store = self.tmp / 'state'
        for n in range(5):
            d = store / 'static' / str(n)
            d.mkdir(parents=True)
            (d / 'pin.json').write_text('{}')
            os.utime(d / 'pin.json', (n, n))
        ship.prune(store, keep=2)
        self.assertEqual(sorted(p.name for p in (store / 'static').iterdir()), ['3', '4'])


if __name__ == '__main__':
    unittest.main()
