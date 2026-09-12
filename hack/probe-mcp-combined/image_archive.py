"""Verify a Docker-saved runtime archive without extracting files to disk."""
import hashlib
import json
import tarfile
import time


def inspect_image(run, reference, attempts=3, pause=5.0, retried=None):
    """Read-only docker image inspect with a bounded missing-image retry.

    Docker Desktop intermittently reports a present image as missing shortly
    after heavy kind image loads; the listing recovers within seconds. Only
    the read-only inspect retries and only on that exact response — a
    genuinely absent image still fails after the bounded attempts, and every
    other error propagates immediately.
    """
    for attempt in range(attempts):
        try:
            return json.loads(run(["docker", "image", "inspect", reference]))[0]
        except RuntimeError as error:
            if "No such image" not in str(error) or attempt == attempts - 1:
                raise
            if retried is not None:
                retried(attempt, str(error))
            time.sleep(pause)
    raise RuntimeError("unreachable")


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
