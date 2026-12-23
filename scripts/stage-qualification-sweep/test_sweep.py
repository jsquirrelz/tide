import importlib.util
import io
import pathlib
import subprocess
import sys
import tempfile
import threading
import unittest

import sweep


class PlanTest(unittest.TestCase):
    def test_every_shard_has_an_admissible_distinct_namespace(self):
        shards = sweep.plan('tide-q')
        names = [s['namespace'] for s in shards]
        self.assertEqual(len(names), len(set(names)))
        for name in names:
            self.assertIn('tide', name)
            self.assertLessEqual(len(name), sweep.NAMESPACE_LIMIT)

    def test_shards_start_longest_first(self):
        seconds = [s['seconds'] for s in sweep.plan('tide-q')]
        self.assertEqual(seconds, sorted(seconds, reverse=True))

    def test_selection_by_driver_or_procedure(self):
        self.assertEqual({s['procedure'] for s in sweep.plan('tide-q', {'flow'})}, {'A08', 'A09', 'A10'})
        self.assertEqual([s['procedure'] for s in sweep.plan('tide-q', {'failure:a06'})], ['a06'])
        with self.assertRaises(ValueError):
            sweep.plan('tide-q', {'nothing'})

    def test_procedures_one_release_runs_together_share_one_shard(self):
        group = sweep.plan('tide-q', {'failure'})[0]
        self.assertEqual(group['namespace'], 'tide-q-fail-a07-group')
        self.assertEqual(group['procedures'], ['a07-relay', 'a07-repair', 'a07-merge', 'a07-stale'])
        named = sweep.plan('tide-q', {'failure:a07-merge', 'failure:a07-stale'})
        self.assertEqual([(s['namespace'], s['procedures']) for s in named], [('tide-q-fail-a07-group', ['a07-merge', 'a07-stale'])])
        for exclusive in ('a06', 'a07-accept', 'billing-halt'):
            self.assertEqual(sweep.plan('tide-q', {'failure:' + exclusive})[0]['procedures'], [exclusive],
                             'a procedure failure.py runs alone keeps its own release')

    def test_every_failure_procedure_has_a_shard(self):
        path = pathlib.Path(sweep.__file__).parents[1] / sweep.DRIVERS['failure'][0]
        spec = importlib.util.spec_from_file_location('sweep_failure_driver', path)
        driver = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(driver)
        planned = [p for s in sweep.plan('tide-q', {'failure'}) for p in s['procedures']]
        self.assertEqual(sorted(planned), sorted(driver.PROCEDURES))

    def test_a_prefix_that_breaks_the_namespace_rule_is_refused(self):
        with self.assertRaises(ValueError):
            sweep.plan('q')
        with self.assertRaises(ValueError):
            sweep.plan('tide-' + 'x' * 30)

    def test_projection_is_bounded_by_the_longest_shard_and_the_serial_sum(self):
        shards = sweep.plan('tide-q')
        longest, total = shards[0]['seconds'], sum(s['seconds'] for s in shards)
        self.assertEqual(sweep.projected(shards, 1), total)
        self.assertEqual(sweep.projected(shards, len(shards)), longest)
        self.assertLess(sweep.projected(shards, 3), total)

    def test_command_isolates_the_shard(self):
        args = sweep.main.__globals__['argparse'].Namespace(
            kubeconfig='/k', context='c', node_uid='u', tide='/t', root='/r', image=['manager=m@sha256:1'])
        shard = sweep.plan('tide-q', {'failure:a07-relay'})[0]
        argv = sweep.command(shard, args)
        self.assertEqual(argv[argv.index('--namespace') + 1], 'tide-q-fail-a07-relay')
        self.assertEqual(argv[argv.index('--root') + 1], '/r/tide-q-fail-a07-relay')
        self.assertEqual(argv[argv.index('--procedure') + 1], 'a07-relay')
        self.assertEqual(argv[-2:], ['--relay-option', 'A'])
        rollback = sweep.command(sweep.plan('tide-q', {'rollback'})[0], args)
        self.assertNotIn('--procedure', rollback)
        self.assertNotIn('--quiet-seconds', argv, 'each driver keeps its own quiet window unless one is named')
        args.quiet_seconds = 12.0
        self.assertEqual(sweep.command(shard, args)[-4:-2], ['--quiet-seconds', '12'])

    def test_a_group_passes_each_member_and_flow_gets_the_prebuilt_helper(self):
        args = sweep.main.__globals__['argparse'].Namespace(
            kubeconfig='/k', context='c', node_uid='u', tide='/t', root='/r', image=[],
            helpers={'flow': {'--plan-digest': '/r/bin/plandigest'}})
        group = sweep.command(sweep.plan('tide-q', {'failure'})[0], args)
        self.assertEqual([group[i + 1] for i, a in enumerate(group) if a == '--procedure'],
                         ['a07-relay', 'a07-repair', 'a07-merge', 'a07-stale'])
        self.assertNotIn('--plan-digest', group)
        a08 = sweep.command(sweep.plan('tide-q', {'flow:A08'})[0], args)
        self.assertEqual(a08[a08.index('--plan-digest') + 1], '/r/bin/plandigest')


class HelperTest(unittest.TestCase):
    def test_each_helper_is_built_once_before_any_shard(self):
        """sweep-4fb644c0 A08 failed: its driver compiled the digest helper under its own run deadline."""
        builds = []

        def run(args, **kwargs):
            builds.append(args)
            pathlib.Path(args[args.index('-o') + 1]).write_bytes(b'')
            return subprocess.CompletedProcess(args, 0, b'', b'')
        with tempfile.TemporaryDirectory() as directory:
            helpers = sweep.build_helpers(sweep.plan('tide-q'), directory, run)
            path = pathlib.Path(directory) / 'plandigest'
            self.assertEqual(helpers, {'flow': {'--plan-digest': path}})
            self.assertEqual(builds, [['go', '-C', str(sweep.SCRIPTS.parent), 'build', '-o', str(path),
                                       './scripts/stage-qualification-flow/plandigest']])
            self.assertEqual(sweep.build_helpers(sweep.plan('tide-q', {'admission'}), directory, run), {})

    def test_a_failed_build_is_an_error_before_any_shard(self):
        def run(args, **kwargs):
            return subprocess.CompletedProcess(args, 1, b'', b'go: cannot find module')
        with tempfile.TemporaryDirectory() as directory, self.assertRaisesRegex(RuntimeError, 'plandigest build failed: go: cannot find'):
            sweep.build_helpers(sweep.plan('tide-q', {'flow'}), directory, run)


class Clock:
    def __init__(self):
        self.now = 0.0

    def __call__(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds


class AdmissionTest(unittest.TestCase):
    def admission(self, loads, gap=30):
        clock, readings = Clock(), iter(loads)

        def sample():
            value = next(readings)
            if isinstance(value, Exception):
                raise value
            return dict(cpu=value, memory=.5)
        return sweep.Admission(sample, cpu=.7, memory=.8, gap=gap, clock=clock, sleep=clock.sleep), clock

    def test_an_idle_sweep_starts_at_once_whatever_the_load(self):
        admission, _ = self.admission([.99])
        self.assertEqual(admission.wait(lambda: 0)['reason'], 'idle')

    def test_a_busy_node_waits_for_the_mean_to_fall_and_for_the_gap(self):
        admission, clock = self.admission([.2, .95, .95, .6, .3, .3, .3, .3])
        admission.wait(lambda: 0)
        load = admission.wait(lambda: 1)
        self.assertEqual(load['reason'], 'room')
        self.assertLess(load['meanCPU'], .7)
        self.assertGreaterEqual(clock.now, 30)

    def test_memory_pressure_holds_the_start(self):
        clock, values = Clock(), iter([dict(cpu=.1, memory=.9)] * 3 + [dict(cpu=.1, memory=.5)])
        admission = sweep.Admission(lambda: next(values), gap=0, clock=clock, sleep=clock.sleep)
        self.assertEqual(admission.wait(lambda: 1)['memory'], .5)
        self.assertEqual(clock.now, 3 * sweep.LOAD_INTERVAL_SECONDS)

    def test_an_unreadable_node_admits_only_when_nothing_runs(self):
        busy = [1]
        admission, clock = self.admission([RuntimeError('docker gone')] * 3 + [RuntimeError('docker gone')], gap=0)

        def active():
            if clock.now >= 3 * sweep.LOAD_INTERVAL_SECONDS:
                busy[0] = 0
            return busy[0]
        self.assertEqual(admission.wait(active), dict(error='docker gone', reason='idle'))

    def test_node_load_is_a_fraction_of_the_container_limits(self):
        def run(args, **kwargs):
            out = b'4000000000' if args[1] == 'inspect' else b'312.00% 40.5%'
            return subprocess.CompletedProcess(args, 0, out, b'')
        self.assertEqual(sweep.NodeLoad('node', run)(), dict(cpu=.78, memory=.405))

        def unlimited(args, **kwargs):
            return subprocess.CompletedProcess(args, 0, b'0', b'')
        with self.assertRaisesRegex(RuntimeError, 'no CPU limit'):
            sweep.NodeLoad('node', unlimited)


class RunnerTest(unittest.TestCase):
    def test_lanes_bound_concurrency_and_every_shard_runs(self):
        lock, live, peak = threading.Lock(), [0], [0]
        gate = threading.Event()

        def launch(shard, free):
            with lock:
                live[0] += 1
                peak[0] = max(peak[0], live[0])
                if live[0] == 2:
                    gate.set()
            gate.wait(5)
            with lock:
                live[0] -= 1
            return 0

        shards = sweep.plan('tide-q')
        result = sweep.Runner(shards, 2, launch).run()
        self.assertEqual(peak[0], 2)
        self.assertEqual(result['state'], 'PASS')
        self.assertEqual(len(result['shards']), len(shards))

    def test_a_failed_or_unlaunchable_shard_fails_the_sweep_and_the_rest_still_run(self):
        ran = []

        def launch(shard, free):
            ran.append(shard['namespace'])
            if shard['procedure'] == 'a06':
                return 1
            if shard['procedure'] == 'A05':
                raise OSError('no driver')
            return 0

        shards = sweep.plan('tide-q')
        result = sweep.Runner(shards, 3, launch).run()
        self.assertEqual(result['state'], 'FAIL')
        self.assertEqual(len(ran), len(shards))
        exits = {r['procedure']: r['exit'] for r in result['shards']}
        self.assertEqual(exits['a06'], 1)
        self.assertTrue(str(exits['A05']).startswith('launch failed'))

    def test_a_shard_in_teardown_gives_its_lane_to_the_next(self):
        shards = sweep.plan('tide-q', {'flow'})
        started, ending = [], threading.Event()

        def launch(shard, free):
            started.append(shard['procedure'])
            if len(started) == 1:
                free()
                free()  # a repeated announcement frees the lane once
                self.assertTrue(ending.wait(5), 'the next shard starts while the first one tears down')
            elif len(started) == 2:
                ending.set()
            return 0
        result = sweep.Runner(shards, 1, launch).run()
        self.assertEqual(result['state'], 'PASS')
        self.assertEqual(len(started), 3)
        first = next(r for r in result['shards'] if r['procedure'] == started[0])
        self.assertLessEqual(first['laneSeconds'], first['seconds'])

    def test_the_teardown_line_frees_the_lane_and_the_exit_status_still_counts(self):
        script = ('import json, sys; print("working"); print(json.dumps(dict(phase="teardown", namespace="tide-x")), flush=True); '
                  'sys.exit(3)')
        freed, out = [], io.BytesIO()
        code = sweep.follow([sys.executable, '-c', script], out, lambda: freed.append(out.getvalue()))
        self.assertEqual(code, 3)
        self.assertEqual(len(freed), 1)
        self.assertIn(b'working', freed[0])
        self.assertFalse(sweep.tearing_down('{"phase": "running"}'))
        self.assertFalse(sweep.tearing_down('not json'))

    def test_admission_decides_each_start_and_is_recorded(self):
        calls = []

        class Gate:
            def wait(self, active):
                calls.append(active())
                return dict(cpu=.1, memory=.1, reason='room')

        def launch(shard, free):
            free()
            return 0
        result = sweep.Runner(sweep.plan('tide-q', {'flow'}), 3, launch, admission=Gate()).run()
        self.assertEqual(len(calls), 3)
        self.assertTrue(all(r['admittedLoad']['reason'] == 'room' for r in result['shards']))

    def test_execute_requires_target_identity(self):
        with self.assertRaises(SystemExit):
            sweep.main(['execute', '--root', '/nonexistent-fresh'])


if __name__ == '__main__':
    unittest.main()
