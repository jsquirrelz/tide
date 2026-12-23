#!/usr/bin/env python3
"""Run the fixture qualification drivers as concurrent, isolated shards.

Each shard is one driver with one procedure selection, executed in its own
namespace and Helm release, so a manager restart, a withdrawn ClusterRole rule
or a fixture hold in one shard never reaches another. Procedures a driver
already runs together in one release share one shard. Every Go helper a driver
needs is built once, before any shard starts. Shards start longest-first into
at most --lanes concurrent slots, which pairs the long procedures with short
ones; with --node-container a slot is filled only while the kind node's CPU and
memory are below their thresholds. A shard gives up its slot when its driver
announces teardown, so the next shard installs while the last one's namespace
is removed.
The default command is inert: it prints the plan.
`execute` runs it and writes sweep.json under --root. See README.md.
"""
import argparse
import json
import re
import pathlib
import subprocess
import sys
import threading
import time

HERE = pathlib.Path(__file__).resolve().parent
SCRIPTS = HERE.parent

# Measured seconds per shard on a 4 CPU / 6 GiB node, install and cleanup
# included (evidence of b8f91126 and 30796346; billing-halt of b33d01ed). They order the queue only;
# every driver keeps its own deadlines. A tuple of procedures is one shard:
# failure.py runs a07-relay, -repair, -merge and -stale together in one release
# by design (its README, Schedule), so they share one install and one teardown.
# a06 and a07-accept withdraw manager RBAC rules and keep releases of their own.
# billing-halt counts every Job over a quiet window and keeps its own too.
SHARDS = (
    ('failure', ('a07-relay', 'a07-repair', 'a07-merge', 'a07-stale'), 1400),
    ('flow', 'A08', 820),
    ('flow', 'A10', 700),
    ('flow', 'A09', 640),
    ('rollback', None, 1110),
    ('failure', 'a06', 420),
    ('failure', 'a07-accept', 400),
    ('admission', 'A04', 500),
    ('admission', 'A03', 450),
    ('admission', 'A05', 400),
    ('failure', 'billing-halt', 190),
)
# The label a group of procedures gives its namespace: the members' common prefix.
GROUP_SUFFIX = 'group'
# Go helpers a driver runs, as (driver flag, binary name, package). The sweep
# builds each once before the first shard; a build never runs under a run deadline.
HELPERS = {
    'flow': (('--plan-digest', 'plandigest', './scripts/stage-qualification-flow/plandigest'),),
}
BUILD_SECONDS = 900
DRIVERS = {
    'failure': ('stage-qualification-failure/failure.py', ('--relay-option', 'A')),
    'flow': ('stage-qualification-flow/flow.py', ()),
    'admission': ('stage-qualification-admission/admission.py', ()),
    'rollback': ('stage-rollback-qualification/qualify.py', ()),
}
# The drivers refuse a namespace without "tide" or longer than this.
NAMESPACE_LIMIT = 40
# Three concurrent live passes is the measured safe load of one node.
DEFAULT_LANES = 3
# With node load admission the lane count is only a ceiling; load decides.
DEFAULT_GATED_LANES = 5
# Admission: a new shard starts only while the node's mean CPU over the last
# LOAD_WINDOW samples and its current memory are below these fractions of its
# limits, and at least START_GAP_SECONDS after the previous start, so the last
# install's own load is visible before the next decision.
CPU_THRESHOLD = .7
MEMORY_THRESHOLD = .8
START_GAP_SECONDS = 30
LOAD_WINDOW = 3
LOAD_INTERVAL_SECONDS = 5


def label(procedures):
    """A shard's name part: its one procedure, or its group's common prefix and GROUP_SUFFIX."""
    if procedures is None or isinstance(procedures, str):
        return procedures
    if len(procedures) == 1:
        return procedures[0]
    common = procedures[0]
    for p in procedures[1:]:
        while not p.startswith(common):
            common = common[:-1]
    return common.rstrip('-') + '-' + GROUP_SUFFIX


def namespace(prefix, driver, procedure):
    name = '-'.join(p for p in (prefix, driver[:4], (procedure or '').lower()) if p)
    if 'tide' not in name or len(name) > NAMESPACE_LIMIT:
        raise ValueError(f'namespace {name!r} must contain "tide" and stay at most {NAMESPACE_LIMIT} characters')
    return name


def members(driver, procedures, selected):
    """The procedures of one shard that a selection keeps: all of them for the driver, else the named ones."""
    if procedures is None or isinstance(procedures, str):
        return procedures if selected is None or driver in selected or f'{driver}:{procedures}' in selected else ()
    if selected is None or driver in selected:
        return tuple(procedures)
    return tuple(p for p in procedures if f'{driver}:{p}' in selected)


def plan(prefix, selected=None):
    """Shards in start order: longest first, each with its namespace and the procedures it passes."""
    shards = []
    for driver, procedures, seconds in SHARDS:
        kept = members(driver, procedures, selected)
        if kept == ():
            continue
        name = label(kept)
        shards.append(dict(driver=driver, procedure=name, seconds=seconds, namespace=namespace(prefix, driver, name),
                           procedures=[kept] if isinstance(kept, str) else list(kept or ())))
    if selected is not None and not shards:
        raise ValueError('no shard matches the selection')
    shards.sort(key=lambda s: -s['seconds'])
    return shards


def projected(shards, lanes):
    """Wall seconds of the greedy schedule the runner follows, from the measured shard times."""
    free = [0] * lanes
    for shard in shards:
        i = free.index(min(free))
        free[i] += shard['seconds']
    return max(free)


def command(shard, args):
    path, extra = DRIVERS[shard['driver']]
    argv = [sys.executable, '-B', str(SCRIPTS / path), 'execute', '--kubeconfig', args.kubeconfig,
            '--context', args.context, '--node-uid', args.node_uid, '--namespace', shard['namespace'],
            '--tide', args.tide, '--root', str(pathlib.Path(args.root) / shard['namespace'])]
    for image in args.image:
        argv += ['--image', image]
    for procedure in shard['procedures']:
        argv += ['--procedure', procedure]
    for flag, path in sorted((getattr(args, 'helpers', None) or {}).get(shard['driver'], {}).items()):
        argv += [flag, str(path)]
    if getattr(args, 'quiet_seconds', None) is not None:
        argv += ['--quiet-seconds', f'{args.quiet_seconds:g}']
    return argv + list(extra)


def build_helpers(shards, directory, run=subprocess.run):
    """Build every Go helper the selected drivers need, once, into directory. Returns {driver: {flag: path}}."""
    built, result = {}, {}
    for driver in sorted({s['driver'] for s in shards}):
        for flag, name, package in HELPERS.get(driver, ()):
            if name not in built:
                path = pathlib.Path(directory) / name
                done = run(['go', '-C', str(SCRIPTS.parent), 'build', '-o', str(path), package],
                           stdin=subprocess.DEVNULL, capture_output=True, timeout=BUILD_SECONDS)
                if done.returncode or not path.is_file():
                    tail = (done.stdout + done.stderr).decode(errors='replace').strip()[-300:]
                    raise RuntimeError(f'helper {name} build failed: {tail}')
                built[name] = path
            result.setdefault(driver, {})[flag] = built[name]
    return result


def docker(args, run=subprocess.run):
    done = run(['docker', *args], stdin=subprocess.DEVNULL, capture_output=True, timeout=30)
    if done.returncode:
        raise RuntimeError(f'docker {args[0]}: exit {done.returncode}')
    return done.stdout.decode().strip()


class NodeLoad:
    """CPU and memory of the kind node container as fractions of its own limits, from docker stats."""

    def __init__(self, container, run=subprocess.run):
        self.container, self.run = container, run
        nano = docker(['inspect', '--format', '{{.HostConfig.NanoCpus}}', container], run)
        self.cpus = int(nano) / 1e9 if nano.isdigit() and int(nano) else 0
        if not self.cpus:
            raise RuntimeError('node container has no CPU limit, so its load has no denominator')

    def __call__(self):
        line = docker(['stats', '--no-stream', '--format', '{{.CPUPerc}} {{.MemPerc}}', self.container], self.run)
        found = re.fullmatch(r'([0-9.]+)% ([0-9.]+)%', line)
        if not found:
            raise RuntimeError(f'unreadable docker stats line: {line[:80]!r}')
        return dict(cpu=round(float(found[1]) / 100 / self.cpus, 3), memory=round(float(found[2]) / 100, 3))


class Admission:
    """Admit the next shard while the node has room for it.

    The first shard, and any shard while none holds a lane, starts at once, so
    the sweep always progresses. Otherwise a start needs START_GAP_SECONDS since
    the last one, a mean CPU below cpu over the last LOAD_WINDOW samples and a
    current memory below memory. A failed sample admits nothing but that first shard.
    """

    def __init__(self, sample, cpu=CPU_THRESHOLD, memory=MEMORY_THRESHOLD, gap=START_GAP_SECONDS,
                 clock=time.monotonic, sleep=time.sleep):
        self.sample, self.cpu, self.memory, self.gap, self.clock, self.sleep = sample, cpu, memory, gap, clock, sleep
        self.readings, self.last = [], None

    def read(self):
        try:
            value = self.sample()
        except Exception as error:  # an unreadable node admits nothing extra
            return dict(error=str(error)[:200])
        self.readings = (self.readings + [value])[-LOAD_WINDOW:]
        return value

    def wait(self, active):
        """Block until one more shard may start. Returns the load it was admitted under."""
        while True:
            value = self.read()
            if not active():
                self.last = self.clock()
                return dict(value, reason='idle')
            mean = sum(r['cpu'] for r in self.readings) / len(self.readings) if self.readings else None
            if 'error' not in value and (self.last is None or self.clock() - self.last >= self.gap) \
                    and mean < self.cpu and value['memory'] < self.memory:
                self.last = self.clock()
                return dict(value, meanCPU=round(mean, 3), reason='room')
            self.sleep(LOAD_INTERVAL_SECONDS)


def tearing_down(line):
    """The line a driver prints once only its teardown remains (qualify.Qualification.announce_teardown)."""
    try:
        value = json.loads(line)
    except ValueError:
        return False
    return isinstance(value, dict) and value.get('phase') == 'teardown'


def follow(argv, out, free):
    """Run one driver, copying its output to out, and free its lane at its teardown line. Returns its exit status."""
    with subprocess.Popen(argv, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT) as p:
        for line in p.stdout:
            out.write(line)
            out.flush()
            if tearing_down(line):
                free()
        return p.wait()


class Runner:
    """Starts shards into free lanes the moment one ends or begins its teardown; no polling interval.

    launch(shard, free) runs one shard and may call free() once only teardown remains.
    """

    def __init__(self, shards, lanes, launch, clock=time.monotonic, admission=None):
        self.shards, self.lanes, self.launch, self.clock, self.admission = shards, lanes, launch, clock, admission
        self.results, self.lock, self.active = [], threading.Lock(), 0

    def run(self):
        slots, threads, start = threading.Semaphore(self.lanes), [], self.clock()
        for shard in self.shards:
            slots.acquire()
            load = self.admission.wait(lambda: self.active) if self.admission else None
            with self.lock:
                self.active += 1
            t = threading.Thread(target=self.one, args=(dict(shard, admittedLoad=load) if load else shard, slots, start))
            t.start()
            threads.append(t)
        for t in threads:
            t.join()
        return dict(lanes=self.lanes, seconds=round(self.clock() - start, 1),
                    state='PASS' if all(r['exit'] == 0 for r in self.results) else 'FAIL',
                    shards=sorted(self.results, key=lambda r: r['started']))

    def one(self, shard, slots, start):
        began, freed, once = self.clock(), [], threading.Lock()

        def free():
            with once:
                if not freed:
                    freed.append(self.clock())
                    with self.lock:
                        self.active -= 1
                    slots.release()
        try:
            code = self.launch(shard, free)
        except Exception as error:  # a shard that cannot start fails closed
            code = f'launch failed: {error}'
        finally:
            free()
        with self.lock:
            self.results.append(dict(shard, started=round(began - start, 1), seconds=round(self.clock() - began, 1),
                                     laneSeconds=round(freed[0] - began, 1), exit=code))


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.split('\n')[0])
    parser.add_argument('action', nargs='?', choices=('plan', 'execute'), default='plan')
    parser.add_argument('--prefix', default='tide-q', help='namespace prefix; must keep "tide" in every name')
    parser.add_argument('--lanes', type=int, help=f'concurrent shards; default {DEFAULT_LANES}, or a ceiling of '
                        f'{DEFAULT_GATED_LANES} under --node-container')
    parser.add_argument('--node-container', help='kind node container: admit shards by its CPU and memory (docker stats)')
    parser.add_argument('--cpu-threshold', type=float, default=CPU_THRESHOLD, help='mean node CPU fraction below which a shard may start')
    parser.add_argument('--memory-threshold', type=float, default=MEMORY_THRESHOLD)
    parser.add_argument('--only', action='append', help='driver, or driver:procedure; repeatable')
    for flag in ('--kubeconfig', '--context', '--node-uid', '--tide', '--root'):
        parser.add_argument(flag)
    parser.add_argument('--image', action='append', default=[])
    parser.add_argument('--quiet-seconds', type=float, help="every driver's quiet window; default: each driver's own")
    args = parser.parse_args(argv)
    if args.lanes is None:
        args.lanes = DEFAULT_GATED_LANES if args.node_container else DEFAULT_LANES
    if args.lanes < 1:
        parser.error('--lanes must be at least 1')
    shards = plan(args.prefix, set(args.only) if args.only else None)
    if args.action == 'plan':
        print(json.dumps(dict(mode='INERT', lanes=args.lanes, projectedSeconds=projected(shards, args.lanes),
                              serialSeconds=sum(s['seconds'] for s in shards), shards=shards), indent=1))
        return 0
    missing = [f for f in ('kubeconfig', 'context', 'node_uid', 'tide', 'root') if not getattr(args, f)]
    if missing:
        parser.error('execute needs ' + ', '.join('--' + m.replace('_', '-') for m in missing))
    root = pathlib.Path(args.root)
    if not root.is_absolute() or root.exists():
        parser.error('--root must be a fresh absolute directory')
    root.mkdir(parents=True)
    admission = None
    try:
        if args.node_container:
            # The container must be the node the drivers verify by UID; never trust a name.
            uid = subprocess.run(['kubectl', '--kubeconfig', args.kubeconfig, '--context', args.context, 'get', 'node',
                                  args.node_container, '-o', 'jsonpath={.metadata.uid}'], stdin=subprocess.DEVNULL,
                                 capture_output=True, timeout=60).stdout.decode().strip()
            if uid != args.node_uid:
                raise RuntimeError('--node-container is not the node named by --node-uid')
            admission = Admission(NodeLoad(args.node_container), args.cpu_threshold, args.memory_threshold)
        (root / 'bin').mkdir()
        args.helpers = build_helpers(shards, root / 'bin')
    except Exception as error:
        (root / 'sweep.json').write_text(json.dumps(dict(state='FAIL', error=str(error)[:500], shards=[]), indent=1))
        print(json.dumps(dict(state='FAIL', error=str(error)[:500])))
        return 1

    def launch(shard, free):
        with open(root / (shard['namespace'] + '.out'), 'wb') as out:
            return follow(command(shard, args), out, free)

    result = Runner(shards, args.lanes, launch, admission=admission).run()
    (root / 'sweep.json').write_text(json.dumps(result, indent=1))
    print(json.dumps(dict(state=result['state'], seconds=result['seconds'], sweep=str(root / 'sweep.json'))))
    return 0 if result['state'] == 'PASS' else 1


if __name__ == '__main__':
    sys.exit(main())
