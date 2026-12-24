"""Run the qualification drivers' offline tests, dealt into shards.

Each driver directory (every scripts/stage-* directory, hack/qualification and
hack/scripts) holds stdlib unittest files that import their siblings, so each
directory runs in its own interpreter from that directory; the drivers' node
--test files run beside them. Shard I of N runs, in each directory, every N-th
test in id order from an offset that turns with the directory, so one slow
suite spreads over every shard and the small suites do not all land on the
first. No test here may reach Docker, kind, a network service or credentials:
one that needs them skips.

--shard=I/N runs one shard, as make test-fast does; with no argument every
shard runs concurrently, as CI does. Rejected: one unittest process over every
directory, because sibling modules of different drivers would share
sys.modules; and pytest, because the drivers are stdlib-only.
"""

import argparse
import concurrent.futures
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import time
import unittest

ROOT = Path(__file__).resolve().parents[2]
SHARDS = 5


def python_suites():
    """Every driver directory holding unittest files; fail closed on a
    scripts/stage-* directory with no offline test at all."""
    drivers = sorted(path for path in (ROOT / "scripts").glob("stage-*") if path.is_dir())
    untested = [path.name for path in drivers if not any(path.glob("test_*.py")) and not any(path.glob("test/*.test.mjs"))]
    if untested:
        raise SystemExit(f"driver directory has no offline test: {', '.join(untested)}")
    return [path for path in drivers if any(path.glob("test_*.py"))] + [ROOT / "hack/qualification", ROOT / "hack/scripts"]


def node_tests():
    return sorted((ROOT / "scripts").glob("stage-*/test/*.test.mjs"))


def dealt(items, shard, count, offset):
    """The items shard (0-based) of count runs, dealt in turn from offset."""
    return [item for index, item in enumerate(items) if (index + offset) % count == shard]


def flatten(suite):
    for test in suite:
        if isinstance(test, unittest.TestSuite):
            yield from flatten(test)
        else:
            yield test


def without_git_maintenance(env):
    """Settings that keep Git from repacking in the background. A fetch or commit may detach a repack that
    still writes packs while a test removes its temporary repository, and the removal then fails."""
    n = int(env.get("GIT_CONFIG_COUNT") or 0)
    return {"GIT_CONFIG_COUNT": str(n + 1), f"GIT_CONFIG_KEY_{n}": "maintenance.auto", f"GIT_CONFIG_VALUE_{n}": "false"}


def run_directory(directory, shard, count, offset):
    """Discover one directory's tests in this interpreter and run its share."""
    os.environ.update(without_git_maintenance(os.environ))
    sys.path.insert(0, str(directory))
    os.chdir(directory)
    # Interrupt tests signal themselves; a shell's background job inherits SIGINT ignored.
    signal.signal(signal.SIGINT, signal.default_int_handler)
    tests = sorted(flatten(unittest.defaultTestLoader.discover(str(directory), "test_*.py",
                                                                top_level_dir=str(directory))), key=lambda t: t.id())
    name = os.path.relpath(directory, ROOT)
    if not tests:
        print(f"{name}: no tests discovered", flush=True)
        return 1
    chosen = dealt(tests, shard, count, offset)
    print(f"== {name}: {len(chosen)} of {len(tests)} tests", flush=True)
    if not chosen:
        return 0
    return 0 if unittest.TextTestRunner(verbosity=1).run(unittest.TestSuite(chosen)).wasSuccessful() else 1


def run_shard(shard, count):
    suites = python_suites()
    failed = []
    for offset, directory in enumerate(suites):
        code = subprocess.call([sys.executable, "-B", __file__, f"--directory={directory}",
                                f"--shard={shard + 1}/{count}", f"--offset={offset}"], cwd=directory)
        if code:
            failed.append(str(directory.relative_to(ROOT)))
    files = dealt(node_tests(), shard, count, len(suites))
    if files:
        node = shutil.which("node")
        if not node:
            raise SystemExit("Install node to run the drivers' node --test files.")
        print(f"== node --test: {len(files)} files", flush=True)
        if subprocess.call([node, "--test", *map(str, files)], cwd=ROOT):
            failed.append("node --test")
    print(f"driver tests shard {shard + 1}/{count}: {'FAIL ' + ', '.join(failed) if failed else 'PASS'}", flush=True)
    return 1 if failed else 0


def run_all(count):
    """Every shard concurrently; a failed shard prints its whole output, a passed one its verdict."""
    def one(shard):
        start = time.monotonic()
        done = subprocess.run([sys.executable, "-B", __file__, f"--shard={shard + 1}/{count}"], cwd=ROOT,
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        return done.returncode, done.stdout, time.monotonic() - start
    with concurrent.futures.ThreadPoolExecutor(count) as pool:
        results = list(pool.map(one, range(count)))
    for code, output, elapsed in results:
        verdict = output if code else output.rstrip().splitlines()[-1]
        print(f"{verdict}\n  elapsed: {elapsed:.1f}s", flush=True)
    return 1 if any(code for code, _, _ in results) else 0


def shard_argument(value):
    shard, _, count = value.partition("/")
    try:
        shard, count = int(shard), int(count)
    except ValueError:
        raise argparse.ArgumentTypeError("expected I/N") from None
    if not 1 <= shard <= count:
        raise argparse.ArgumentTypeError("expected 1 <= I <= N")
    return shard - 1, count


def main(argv):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--shard", type=shard_argument)
    parser.add_argument("--directory", type=Path, help=argparse.SUPPRESS)
    parser.add_argument("--offset", type=int, default=0, help=argparse.SUPPRESS)
    args = parser.parse_args(argv)
    if args.directory:
        return run_directory(args.directory.resolve(), *(args.shard or (0, 1)), args.offset)
    if args.shard:
        return run_shard(*args.shard)
    return run_all(SHARDS)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
