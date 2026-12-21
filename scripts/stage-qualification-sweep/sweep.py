#!/usr/bin/env python3
"""Run the fixture qualification drivers as concurrent, isolated shards.

Each shard is one driver with one procedure selection, executed in its own
namespace and Helm release, so a manager restart, a withdrawn ClusterRole rule
or a fixture hold in one shard never reaches another. Shards start
longest-first into at most --lanes concurrent slots, which pairs the long
procedures with short ones. A shard gives up its slot when its driver announces
teardown, so the next shard installs while the last one's namespace is removed.
The default command is inert: it prints the plan.
`execute` runs it and writes sweep.json under --root. See README.md.
"""
import argparse
import json
import pathlib
import subprocess
import sys
import threading
import time

HERE = pathlib.Path(__file__).resolve().parent
SCRIPTS = HERE.parent

# Measured seconds per shard on a 4 CPU / 6 GiB node, install and cleanup
# included (evidence of b8f91126 and 30796346). They order the queue only;
# every driver keeps its own deadlines.
SHARDS = (
    ('failure', 'a07-repair', 1300),
    ('flow', 'A08', 820),
    ('flow', 'A10', 700),
    ('flow', 'A09', 640),
    ('rollback', None, 1110),
    ('failure', 'a06', 420),
    ('failure', 'a07-relay', 420),
    ('failure', 'a07-accept', 400),
    ('failure', 'a07-merge', 380),
    ('failure', 'a07-stale', 300),
    ('admission', 'A04', 500),
    ('admission', 'A03', 450),
    ('admission', 'A05', 400),
)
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


def namespace(prefix, driver, procedure):
    name = '-'.join(p for p in (prefix, driver[:4], (procedure or '').lower()) if p)
    if 'tide' not in name or len(name) > NAMESPACE_LIMIT:
        raise ValueError(f'namespace {name!r} must contain "tide" and stay at most {NAMESPACE_LIMIT} characters')
    return name


def plan(prefix, selected=None):
    """Shards in start order: longest first, each with its namespace."""
    shards = [s for s in SHARDS if selected is None or s[0] in selected or f'{s[0]}:{s[1]}' in selected]
    if selected is not None and not shards:
        raise ValueError('no shard matches the selection')
    shards.sort(key=lambda s: -s[2])
    return [dict(driver=d, procedure=p, seconds=s, namespace=namespace(prefix, d, p)) for d, p, s in shards]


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
    if shard['procedure']:
        argv += ['--procedure', shard['procedure']]
    if getattr(args, 'quiet_seconds', None) is not None:
        argv += ['--quiet-seconds', f'{args.quiet_seconds:g}']
    return argv + list(extra)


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

    def __init__(self, shards, lanes, launch, clock=time.monotonic):
        self.shards, self.lanes, self.launch, self.clock = shards, lanes, launch, clock
        self.results, self.lock = [], threading.Lock()

    def run(self):
        slots, threads, start = threading.Semaphore(self.lanes), [], self.clock()
        for shard in self.shards:
            slots.acquire()
            t = threading.Thread(target=self.one, args=(shard, slots, start))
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
    parser.add_argument('--lanes', type=int, default=DEFAULT_LANES)
    parser.add_argument('--only', action='append', help='driver, or driver:procedure; repeatable')
    for flag in ('--kubeconfig', '--context', '--node-uid', '--tide', '--root'):
        parser.add_argument(flag)
    parser.add_argument('--image', action='append', default=[])
    parser.add_argument('--quiet-seconds', type=float, help="every driver's quiet window; default: each driver's own")
    args = parser.parse_args(argv)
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

    def launch(shard, free):
        with open(root / (shard['namespace'] + '.out'), 'wb') as out:
            return follow(command(shard, args), out, free)

    result = Runner(shards, args.lanes, launch).run()
    (root / 'sweep.json').write_text(json.dumps(result, indent=1))
    print(json.dumps(dict(state=result['state'], seconds=result['seconds'], sweep=str(root / 'sweep.json'))))
    return 0 if result['state'] == 'PASS' else 1


if __name__ == '__main__':
    sys.exit(main())
