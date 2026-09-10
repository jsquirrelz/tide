#!/usr/bin/env python3
"""Exercise only the proposed ledger's SQL primitive in disposable PostgreSQL."""

from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile
import time
import uuid

from run import docker, ROOT

POSTGRES = "postgres:18.6-alpine@sha256:d3e1620b530c944afa6e887d22eb899824da68e19c52024bf98f5220c88a65b2"


def main():
    os.umask(0o077)
    output = Path(tempfile.mkdtemp(prefix="tide-mcp-ledger-"))
    name = "tide-mcp-ledger-" + uuid.uuid4().hex[:12]
    volume = name + "-data"
    created_volume = False
    created_container = False

    def sql(query):
        return docker("exec", name, "psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1",
                      "-qAt", "-c", query)

    def charge(dispatch, digest="approved"):
        # Only hardcoded fixture names enter SQL text; this is not a service API.
        assert dispatch.isalpha() and digest.isalpha()
        return int(sql(f"SET ROLE policy; SELECT charge('{dispatch}', '{digest}');"))

    def record(check, observed, expected):
        row = dict(check=check, passed=observed == expected, observed=observed, expected=expected)
        with (output / "receipts.jsonl").open("a") as stream:
            stream.write(json.dumps(row) + "\n")
        print(json.dumps(row), flush=True)
        assert row["passed"], check

    def ready():
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            # Wait for initialization's temporary server to finish too.
            try:
                if sql("SELECT 1") == "1" and "init process complete" in docker("logs", name):
                    return
            except subprocess.CalledProcessError:
                pass
            time.sleep(0.2)
        raise RuntimeError("PostgreSQL did not become ready")

    def interrupted(_signum, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGTERM, interrupted)
    try:
        docker("volume", "create", "--label", "tide.probe=" + name, volume)
        created_volume = True
        created_container = True
        docker("run", "-d", "--name", name, "--label", "tide.probe=" + name,
               "--network", "none", "--memory", "256m", "--cpus", "1",
               "--security-opt", "no-new-privileges",
               "--env", "POSTGRES_HOST_AUTH_METHOD=trust",
               "--mount", f"type=volume,src={volume},dst=/var/lib/postgresql",
               "--mount", f"type=bind,src={ROOT / 'ledger.sql'},dst=/fixture.sql,readonly",
               POSTGRES)
        ready()
        docker("exec", name, "psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1", "-f", "/fixture.sql")
        (output / "image.txt").write_text(POSTGRES + "\n")
        record("missing-grant-denied", charge("missing"), 0)
        record("wrong-grant-denied", charge("concurrent", "wrong"), 0)
        record("expired-grant-denied", charge("expired"), 0)
        record("revoked-grant-denied", charge("revoked"), 0)
        with ThreadPoolExecutor(max_workers=8) as pool:
            results = list(pool.map(lambda _: charge("concurrent"), range(16)))
        record("concurrent-admissions", sum(results), 2)
        record("exhausted-grant-denied", charge("concurrent"), 0)
        record("separate-dispatch-admitted", charge("separate"), 1)
        record("cannot-register", sql("SELECT has_table_privilege('policy', 'dispatch_grant', 'INSERT')"), "f")
        record("cannot-refill", sql("SELECT has_table_privilege('policy', 'dispatch_grant', 'UPDATE')"), "f")
        # A killed server recovers committed WAL from its own disposable volume.
        docker("kill", "--signal", "KILL", name)
        docker("start", name)
        ready()
        record("committed-count-survives-crash", charge("concurrent"), 0)
        record("unspent-count-survives-crash", charge("separate"), 1)
        record("separate-now-exhausted", charge("separate"), 0)
        # Lost registration is fail-closed; data-plane requests never recreate it.
        sql("DELETE FROM dispatch_grant WHERE dispatch = 'concurrent'")
        record("deleted-state-denied", charge("concurrent"), 0)
        record("deleted-state-not-recreated", sql("SELECT count(*) FROM dispatch_grant WHERE dispatch = 'concurrent'"), "0")
        record("sql-component-complete", True, True)
    finally:
        if created_container:
            (output / "postgres.log").write_text(docker("logs", name, check=False))
            docker("rm", "-f", name, check=False)
        if created_volume:
            docker("volume", "rm", volume, check=False)
        print(f"Local evidence: {output}", flush=True)


if __name__ == "__main__":
    main()
