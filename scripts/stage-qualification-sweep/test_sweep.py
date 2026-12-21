import io
import sys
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

    def test_execute_requires_target_identity(self):
        with self.assertRaises(SystemExit):
            sweep.main(['execute', '--root', '/nonexistent-fresh'])


if __name__ == '__main__':
    unittest.main()
