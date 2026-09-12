import hashlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest

from image_archive import inspect_image, verify_archive


class ImageArchiveTests(unittest.TestCase):
    def test_exact_reference_and_config_are_required(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "runtime.tar"
            config = b'{"architecture":"amd64"}'
            identity = "sha256:" + hashlib.sha256(config).hexdigest()
            with tarfile.open(path, "w") as archive:
                for name, content in (("config.json", config), ("manifest.json", json.dumps([
                    {"Config": "config.json", "RepoTags": ["runtime:local"], "Layers": []}]).encode())):
                    item = tarfile.TarInfo(name)
                    item.size = len(content)
                    archive.addfile(item, io.BytesIO(content))
            self.assertEqual(verify_archive(path, "runtime:local", identity), hashlib.sha256(path.read_bytes()).hexdigest())
            for reference, expected in (("other:local", identity), ("runtime:local", "sha256:" + "0" * 64)):
                with self.assertRaises(AssertionError):
                    verify_archive(path, reference, expected)


class InspectImageRetryTests(unittest.TestCase):
    def test_transient_missing_image_retries_then_returns(self):
        calls, retries = [], []
        def run(args):
            calls.append(args)
            if len(calls) == 1:
                raise RuntimeError("command failed: docker\nNo such image: x:local")
            return json.dumps([{"Id": "sha256:abc"}])
        info = inspect_image(run, "x:local", pause=0, retried=lambda a, e: retries.append(a))
        self.assertEqual(info["Id"], "sha256:abc")
        self.assertEqual(len(calls), 2)
        self.assertEqual(retries, [0])

    def test_persistently_missing_image_still_fails(self):
        def run(args):
            raise RuntimeError("No such image: x:local")
        with self.assertRaises(RuntimeError):
            inspect_image(run, "x:local", attempts=3, pause=0)

    def test_other_errors_never_retry(self):
        calls = []
        def run(args):
            calls.append(args)
            raise RuntimeError("permission denied")
        with self.assertRaises(RuntimeError):
            inspect_image(run, "x:local", pause=0)
        self.assertEqual(len(calls), 1)
