import hashlib
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest

from image_archive import verify_archive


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
