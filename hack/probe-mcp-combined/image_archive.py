"""Verify a Docker-saved runtime archive without extracting files to disk."""
import hashlib
import json
import tarfile


def verify_archive(path, reference, image_id):
    with tarfile.open(path) as archive:
        manifest = json.load(archive.extractfile("manifest.json"))
        if len(manifest) != 1 or manifest[0].get("RepoTags") != [reference]:
            raise AssertionError("runtime archive has unexpected image references")
        config = archive.extractfile(manifest[0]["Config"]).read()
        if "sha256:" + hashlib.sha256(config).hexdigest() != image_id:
            raise AssertionError("runtime archive does not match the current built image")
    with open(path, "rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()
