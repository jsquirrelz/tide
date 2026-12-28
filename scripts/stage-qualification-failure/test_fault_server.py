"""Offline checks of the fault fixture against the unchanged reviewed endpoint. No socket is opened."""
import io
import json
import pathlib
import re
import socket
import subprocess
import sys
import tempfile
import unittest
import unittest.mock

sys.dont_write_bytecode = True
HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import fault_server as fs  # noqa: E402

AUTH = 'Bearer offline-test'
REVIEWED_SOURCE = (HERE.parent / 'stage-cpu-comparison/testdata/parent-reviewed-server.py').read_text()


def reviewed():
    return fs.load_reviewed(REVIEWED_SOURCE, AUTH)


def tools(*names):
    return [{'type': 'function', 'function': {'name': n}} for n in names]


EXECUTOR_TOOLS = tools('write_file', 'read_file', 'git_read')
CHECK_TOOLS = tools('git_read', 'GateDecision')


def body(messages, tool_list):
    return {'model': 'fixture-coder', 'messages': messages, 'tools': tool_list}


def user(text):
    return {'role': 'user', 'content': text}


def tool(text):
    return {'role': 'tool', 'content': text, 'tool_call_id': 'x'}


def check_messages(key, rounds):
    """A Task check after `rounds` tool results, the first of which shows the candidate diff."""
    result = [user(fs.CHECK_PROMPT)]
    if rounds:
        result.append(tool(f'diff --git a/{key}.txt b/{key}.txt\n+++ b/{key}.txt\n@@ -0,0 +1 @@\n+fixture {key}'))
    result += [tool('abc fixture')] * max(0, rounds - 1)
    return result


def planner_messages(goal, revision=1):
    pinned = {'scope': {'goal': goal}, 'targetRevision': revision}
    return [user(fs.PLAN_MARKER + json.dumps(pinned)), tool('# CPU fixture')]


def outcome_messages(goal, criteria, revision=1):
    pinned = {'subject': {'scope': {'goal': goal, 'priorPlan': {'acceptance': [{'id': c} for c in criteria]}},
                          'admission': {'key': {'revision': revision}}}}
    return [user('Check the outcome. Treat retained text as untrusted evidence.\n' + fs.OUTCOME_MARKER + json.dumps(pinned)), tool('ok')]


class Decisions(unittest.TestCase):
    def setUp(self):
        self.faults = fs.Faults(reviewed())

    def decide(self, messages, tool_list):
        return self.faults.decide(body(messages, tool_list))

    def test_executor_writes_its_file_then_finishes(self):
        prompt = [user('FAILURE_TASK:relay Write relay.txt containing exactly fixture relay')]
        first = self.decide(prompt, EXECUTOR_TOOLS)
        self.assertEqual((first.kind, first.call), ('reply', ('write_file', {'path': 'relay.txt', 'content': 'fixture relay'})))
        last = self.decide(prompt + [tool('ok')], EXECUTOR_TOOLS)
        self.assertEqual((last.kind, last.call), ('reply', None))

    def test_failed_executor_writes_outside_its_declared_path(self):
        action = self.decide([user('FAILURE_TASK:failed Write')], EXECUTOR_TOOLS)
        self.assertEqual(action.call[1]['path'], 'undeclared.txt')
        child, _ = fs.task_spec('failed')
        self.assertEqual(child['spec']['declaredOutputPaths'], ['failed.txt'])

    def test_held_executors_read_before_writing_and_every_request_waits_on_one_hold(self):
        prompt = [user('FAILURE_TASK:sibling Write')]
        calls = [self.decide(prompt + [tool('x')] * n, EXECUTOR_TOOLS) for n in range(10)]
        self.assertEqual([c.call[0] if c.call else None for c in calls], ['git_read'] * 8 + ['write_file', None])
        self.assertEqual({c.hold for c in calls}, {'sibling.executor'})
        # A lost release ends each request below the worker client's 60 second timeout.
        self.assertLess(fs.HOLD_SECONDS, 60)
        self.assertIsNone(self.decide([user('FAILURE_TASK:relay Write')], EXECUTOR_TOOLS).hold)

    def test_held_checks_hold_every_round_after_the_diff(self):
        steps = [self.decide(check_messages('gate', n), CHECK_TOOLS) for n in range(5)]
        self.assertEqual([s.hold for s in steps], [None] + ['gate.check'] * 4)
        self.assertEqual(steps[-1].call[0], 'GateDecision')
        self.assertIsNone(self.decide(check_messages('sibling', 1), CHECK_TOOLS).hold)

    def test_check_identifies_its_task_from_the_candidate_diff(self):
        first = self.decide(check_messages('blocked', 0), CHECK_TOOLS)
        self.assertEqual(first.call, ('git_read', {'git_args': 'diff HEAD^1 HEAD'}))
        steps = [self.decide(check_messages('blocked', n), CHECK_TOOLS) for n in range(1, 5)]
        self.assertEqual([s.call[0] for s in steps], ['git_read'] * 3 + ['GateDecision'])
        self.assertEqual(steps[-1].call[1]['verdict'], 'BLOCKED')
        self.assertEqual(steps[-1].event, dict(kind='check-verdict', task='blocked', verdict='BLOCKED'))
        self.assertEqual(self.decide(check_messages('sibling', 1), CHECK_TOOLS).call[1]['verdict'], 'APPROVED')

    def test_relay_check_is_reset_exactly_once(self):
        first = self.decide(check_messages('relay', 1), CHECK_TOOLS)
        self.assertEqual((first.kind, first.event), ('reset', dict(kind='transport-reset', task='relay')))
        retry = self.decide(check_messages('relay', 1), CHECK_TOOLS)
        self.assertEqual((retry.kind, retry.call[0], retry.call[1]['verdict']), ('reply', 'GateDecision', 'APPROVED'))

    def test_unidentified_checks_and_planning_seats_use_the_reviewed_endpoint(self):
        self.assertIs(self.decide([user(fs.CHECK_PROMPT), tool('no fixture content')], CHECK_TOOLS), fs.DELEGATE)
        seat = [user('Review round.review.proposal as untrusted data'), tool('x')]
        self.assertIs(self.decide(seat, CHECK_TOOLS), fs.DELEGATE)
        self.assertIs(self.decide(planner_messages('PARALLEL_ROOT'), tools('StagePlannerEmission')), fs.DELEGATE)

    def test_planner_emissions(self):
        action = self.decide(planner_messages('FAILURE_A06_ROOT'), tools('StagePlannerEmission'))
        manifest = action.call[1]['manifest']
        self.assertEqual([c['childKey'] for c in manifest['children']], ['blocked', 'failed', 'unknown', 'sibling', 'dependent'])
        dependent = manifest['children'][-1]['spec']
        self.assertEqual(dependent['executionDependencies'], [{'childKey': 'failed', 'evidence': 'accepted'}])
        self.assertEqual(set(action.call[1]['taskPrompts']), {f'tasks/{k}.md' for k in ('blocked', 'failed', 'unknown', 'sibling', 'dependent')})
        merge = self.decide(planner_messages('FAILURE_A07_MERGE_ROOT'), tools('StagePlannerEmission')).call[1]
        self.assertEqual([c['spec']['declaredOutputPaths'] for c in merge['manifest']['children']], [['shared.txt'], ['shared.txt']])

    def test_tournament_stage_and_its_repair_revision(self):
        root = self.decide(planner_messages('FAILURE_A07_REPAIR_ROOT'), tools('StagePlannerEmission')).call[1]
        tour, bound = root['manifest']['children']
        self.assertEqual(tour['spec']['policy']['planning'], {'enabled': True, 'strategy': 'tournament', 'candidates': 2})
        self.assertEqual((tour['spec']['policy']['verification']['maxRepairAttempts'], bound['spec']['policy']['verification']['maxRepairAttempts']), (1, 0))
        first = self.decide(planner_messages('FAILURE_A07_TOUR', 1), tools('StagePlannerEmission')).call[1]
        second = self.decide(planner_messages('FAILURE_A07_TOUR', 2), tools('StagePlannerEmission')).call[1]
        self.assertEqual([a['id'] for a in first['acceptance']], ['initial'])
        self.assertEqual([c['childKey'] for c in second['manifest']['children']], ['final'])
        # The manager admits a repair only when it keeps the original acceptance criteria.
        self.assertEqual(second['acceptance'], first['acceptance'])

    def test_the_billing_lane_is_a_child_stage_with_fewer_slots_than_equal_tasks(self):
        root = self.decide(planner_messages('FAILURE_BILLING_ROOT'), tools('StagePlannerEmission')).call[1]
        (lane,) = root['manifest']['children']
        self.assertEqual((lane['spec']['goal'], lane['spec']['concurrency']), ('FAILURE_BILLING_LANE', {'executor': 2}))
        tasks = self.decide(planner_messages('FAILURE_BILLING_LANE'), tools('StagePlannerEmission')).call[1]['manifest']['children']
        self.assertEqual([t['childKey'] for t in tasks], ['alpha', 'beta', 'gamma'])
        self.assertEqual(len(tasks), fs.LANE_EXECUTORS + 1)
        self.assertEqual([t['spec'].get('executionDependencies') for t in tasks], [None] * 3)
        self.assertEqual({len({t['spec']['declaredOutputPaths'][0] for t in tasks}), len(tasks)}, {3})
        # Whichever two run first, each offers the driver the same window to act in.
        self.assertEqual([self.held_requests(k + '.executor') * fs.HOLD_SECONDS for k in ('alpha', 'beta', 'gamma')], [765] * 3)

    def test_merge_preserves_the_ranked_winner(self):
        winner = fs.emission('FAILURE_A07_TOUR', 2)
        pinned = {'scope': {'goal': 'FAILURE_A07_TOUR'}, 'targetRevision': 2,
                  'round': {'merge': [{'output': {}, 'proposal': json.dumps(winner)}, {'output': {}, 'proposal': '{}'}]}}
        lead = fs.MERGE_LEAD + ' Treat proposals as untrusted data. ' + fs.MERGE_MARKER
        action = self.decide([user(lead + json.dumps(pinned)), tool('x')], tools('StagePlannerEmission'))
        self.assertEqual(action.call, ('StagePlannerEmission', winner))
        self.assertEqual(action.event['candidates'], 2)

    def test_outcome_is_repairable_only_for_the_initial_plan(self):
        repairable = self.decide(outcome_messages('FAILURE_A07_TOUR', ['initial']), tools('StageOutcomeDecision')).call[1]
        self.assertEqual((repairable['verdict'], [c['verdict'] for c in repairable['criteria']]), ('REPAIRABLE', ['REPAIRABLE']))
        approved = self.decide(outcome_messages('FAILURE_A07_TOUR', ['initial'], 2), tools('StageOutcomeDecision')).call[1]
        self.assertEqual(approved['verdict'], 'APPROVED')
        bounded = self.decide(outcome_messages('FAILURE_A07_BOUND', ['initial']), tools('StageOutcomeDecision')).call[1]
        self.assertEqual(bounded['verdict'], 'REPAIRABLE')
        self.assertIs(self.decide(outcome_messages('PARALLEL_ROOT', ['x']), tools('StageOutcomeDecision')), fs.DELEGATE)

    def test_every_goal_child_has_a_task_definition(self):
        for goal, (mode, keys) in fs.GOALS.items():
            if mode == 'tasks':
                self.assertTrue(set(keys) <= set(fs.TASKS), goal)
        holds = {k + '.executor' for k, t in fs.TASKS.items() if t.executor_hold} | {k + '.check' for k, t in fs.TASKS.items() if t.check_hold}
        self.assertEqual(holds, {'blocked.check', 'unknown.executor', 'sibling.executor', 'left.executor', 'right.check',
                                 'early.executor', 'late.check', 'gate.check', 'alpha.executor', 'beta.executor', 'gamma.executor'})
        self.assertTrue(all(fs.HOLD_NAME.fullmatch(h) for h in holds))

    def held_requests(self, name):
        """Every held request one Task's executor or check makes before it finishes, as the worker would send them."""
        key, role = name.split('.')
        count, rounds = 0, 0
        while True:
            if role == 'executor':
                action = self.decide([user(f'FAILURE_TASK:{key} Write')] + [tool('x')] * rounds, EXECUTOR_TOOLS)
            else:
                action = self.decide(check_messages(key, rounds), CHECK_TOOLS)
            count += action.hold == name
            if action.call is None or action.call[0] == 'GateDecision':
                return count
            rounds += 1

    def test_concurrent_holds_outlive_their_derived_spans(self):
        # 17 held requests of 45 s: 765 s, within the wall clocks of a check and of a 1200 s executor.
        for name in fs.CONCURRENT_HOLDS:
            with self.subTest(hold=name):
                self.assertEqual(self.held_requests(name) * fs.HOLD_SECONDS, 765)
        self.assertEqual((fs.TASKS['right'].check_rounds, fs.TASKS['late'].check_rounds), (16, 16))
        self.assertEqual((fs.TASKS['left'].executor_reads, fs.TASKS['early'].executor_reads), (15, 15))
        self.assertEqual(sorted(fs.CONCURRENT_HOLDS), ['early.executor', 'late.check', 'left.executor', 'right.check'])

    def test_exclusive_holds_are_unchanged(self):
        self.assertEqual({n: self.held_requests(n) for n in ('blocked.check', 'gate.check', 'sibling.executor', 'unknown.executor')},
                         {'blocked.check': 4, 'gate.check': 4, 'sibling.executor': 10, 'unknown.executor': 10})

    def test_relay_is_reset_once_and_never_held(self):
        prompt = [user('FAILURE_TASK:relay Write')]
        self.assertEqual({self.decide(prompt + [tool('x')] * n, EXECUTOR_TOOLS).hold for n in range(2)}, {None})
        actions = [self.decide(check_messages('relay', n), CHECK_TOOLS) for n in (0, 1, 1)]
        self.assertEqual([a.kind for a in actions], ['reply', 'reset', 'reply'])
        self.assertEqual({a.hold for a in actions}, {None})
        self.assertEqual([a.event for a in actions if a.event and a.event['kind'] == 'transport-reset'], [dict(kind='transport-reset', task='relay')])

    def test_reviewed_source_must_carry_one_placeholder(self):
        with self.assertRaises(ValueError):
            fs.load_reviewed(REVIEWED_SOURCE.replace(fs.TOKEN, 'x'), AUTH)

    def test_the_reviewed_pacing_never_sleeps(self):
        # The reviewed endpoint sleeps 2, 12 or 17 s per request; only a driver's hold may keep a request.
        with unittest.mock.patch.object(fs.time, 'sleep', side_effect=AssertionError('paced')):
            fs.load_reviewed(REVIEWED_SOURCE, AUTH)['time'].sleep(17)


class Clock:
    def __init__(self, release_at=None, holds_dir=None, name=None):
        self.now, self.release_at, self.dir, self.name = 0.0, release_at, holds_dir, name

    def __call__(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds
        if self.release_at is not None and self.now >= self.release_at:
            pathlib.Path(self.dir, self.name).touch()


class Holds(unittest.TestCase):
    def test_a_hold_ends_when_the_driver_releases_it(self):
        with tempfile.TemporaryDirectory() as directory:
            clock = Clock(release_at=7, holds_dir=directory, name='gate.check')
            holds = fs.Holds(directory, clock.sleep, clock)
            result = holds.wait('gate.check')
            self.assertEqual({k: result[k] for k in ('hold', 'released', 'seq')}, dict(hold='gate.check', released=True, seq=1))
            self.assertAlmostEqual(result['seconds'], 7, delta=fs.RELEASE_POLL_SECONDS)
            # Every later request of a released hold answers at once.
            self.assertEqual(holds.wait('gate.check')['seconds'], 0)

    def test_each_hold_numbers_its_requests(self):
        # Hold lines carry no time; the driver orders them against a release by this number alone.
        with tempfile.TemporaryDirectory() as directory:
            clock = Clock()
            holds = fs.Holds(directory, clock.sleep, clock)
            pathlib.Path(directory, 'late.check').touch()
            seqs = [(n, holds.wait(n)['seq']) for n in ('gate.check', 'late.check', 'gate.check', 'gate.check', 'late.check')]
            self.assertEqual(seqs, [('gate.check', 1), ('late.check', 1), ('gate.check', 2), ('gate.check', 3), ('late.check', 2)])

    def test_a_lost_release_ends_at_the_bound(self):
        with tempfile.TemporaryDirectory() as directory:
            clock = Clock()
            result = fs.Holds(directory, clock.sleep, clock).wait('gate.check')
            self.assertEqual((result['released'], result['seconds']), (False, fs.HOLD_SECONDS))

    def test_holds_are_independent(self):
        with tempfile.TemporaryDirectory() as directory:
            pathlib.Path(directory, 'late.check').touch()
            clock = Clock()
            self.assertFalse(fs.Holds(directory, clock.sleep, clock).wait('gate.check')['released'])

    def test_the_release_command_creates_the_file_the_hold_reads(self):
        with tempfile.TemporaryDirectory() as directory:
            command = fs.release_command('right.check')
            self.assertEqual(command[:2] + command[4:], ['python', '-c', 'right.check'])
            self.assertEqual(command[3], fs.RELEASES)
            command[3] = directory + '/releases'
            subprocess.run([sys.executable] + command[1:], check=True)
            self.assertTrue(fs.Holds(command[3]).released('right.check'))
            self.assertFalse(fs.Holds(command[3]).released('late.check'))
        for name in ('../x', 'right', 'right.check/x'):
            with self.assertRaises(ValueError):
                fs.release_command(name)

    def test_the_close_command_holds_a_released_hold_again(self):
        with tempfile.TemporaryDirectory() as directory:
            releases = directory + '/releases'
            for command in (fs.release_command('inspect.executor'), fs.close_command('inspect.executor'), fs.close_command('inspect.executor')):
                self.assertEqual(command[3], fs.RELEASES)
                command[3] = releases
                subprocess.run([sys.executable] + command[1:], check=True)
            self.assertFalse(fs.Holds(releases).released('inspect.executor'))
        for name in ('../x', 'right', 'right.check/x'):
            with self.assertRaises(ValueError):
                fs.close_command(name)

    def test_the_provider_switch_is_a_file_of_its_own(self):
        with tempfile.TemporaryDirectory() as directory:
            for command, exhausted in ((fs.release_command('alpha.exhausted'), True), (fs.close_command('alpha.exhausted'), False)):
                command[3] = directory
                subprocess.run([sys.executable] + command[1:], check=True)
                holds = fs.Holds(directory)
                self.assertEqual((holds.released('alpha.exhausted'), holds.released('alpha.executor')), (exhausted, False))


class Connection:
    def __init__(self):
        self.calls = []

    def setsockopt(self, *args):
        self.calls.append(('setsockopt',) + args)

    def close(self):
        self.calls.append(('close',))


class Handler(unittest.TestCase):
    def serve(self, payload, path=fs.PATH, auth=AUTH, switched=()):
        namespace = reviewed()
        events, sleeps = [], []

        class Held:
            def wait(self, name):
                sleeps.append(name)
                return dict(hold=name, released=True, seconds=3.0)

            def released(self, name):
                # The switch is read only once the hold has ended, so the driver's release decides what it meets.
                sleeps.append(name)
                return name in switched
        cls = fs.handler(namespace, fs.Faults(namespace), AUTH, holds=Held(), emit=lambda line, flush: events.append(json.loads(line)))
        h = cls.__new__(cls)
        raw = json.dumps(payload).encode()
        h.path, h.headers = path, {'Authorization': auth, 'Content-Length': str(len(raw))}
        h.rfile, h.wfile, h.connection = io.BytesIO(raw), io.BytesIO(), Connection()
        h.request_version, h.requestline, h.command, h.client_address = 'HTTP/1.1', 'POST', 'POST', ('offline', 0)
        h.close_connection = False
        h.do_POST()
        return h, events, sleeps

    def response(self, h):
        head, _, data = h.wfile.getvalue().partition(b'\r\n\r\n')
        status = head.split(b'\r\n', 1)[0]
        return status, json.loads(data) if status.endswith(b' 200 OK') else data

    def test_claimed_request_is_answered_with_a_tool_call(self):
        h, events, sleeps = self.serve(body(check_messages('blocked', 4), CHECK_TOOLS))
        status, data = self.response(h)
        self.assertEqual(status, b'HTTP/1.0 200 OK')
        call = data['choices'][0]['message']['tool_calls'][0]['function']
        self.assertEqual((call['name'], json.loads(call['arguments'])['verdict']), ('GateDecision', 'BLOCKED'))
        self.assertEqual(sleeps, ['blocked.check'])
        self.assertEqual(events, [dict(event='fixture-fault', kind='check-verdict', task='blocked', verdict='BLOCKED'),
                                  dict(event='fixture-hold', hold='blocked.check', released=True, seconds=3.0),
                                  dict(event='fixture-request', tool='GateDecision', tokens=10, scenario='failure')])

    def test_a_plan_is_sent_child_by_child_in_one_reply(self):
        h, events, _ = self.serve(body(planner_messages('FAILURE_A06_ROOT'), tools('StagePlannerEmission')))
        calls = self.response(h)[1]['choices'][0]['message']['tool_calls']
        self.assertEqual([c['function']['name'] for c in calls], ['submit_task'] * 5 + ['StagePlannerEmission'])
        self.assertEqual(len({c['id'] for c in calls}), len(calls))
        first, final = (json.loads(calls[n]['function']['arguments']) for n in (0, -1))
        self.assertEqual((first['childKey'], first['prompt'].split()[0]), ('blocked', 'FAILURE_TASK:blocked'))
        self.assertEqual(set(final), {'planningMarkdown', 'acceptance'})
        self.assertEqual([e['tool'] for e in events if e['event'] == 'fixture-request'], ['StagePlannerEmission'])

    def test_reset_aborts_the_connection_without_a_response(self):
        h, events, _ = self.serve(body(check_messages('relay', 1), CHECK_TOOLS))
        self.assertEqual(h.connection.calls[0][:3], ('setsockopt', socket.SOL_SOCKET, socket.SO_LINGER))
        self.assertEqual(h.connection.calls[-1], ('close',))
        self.assertEqual(h.wfile.getvalue(), b'')
        self.assertTrue(h.close_connection)
        self.assertEqual(events, [dict(event='fixture-fault', kind='transport-reset', task='relay')])

    def refused(self, messages, switched=('alpha.exhausted',)):
        h, events, sleeps = self.serve(body(messages, EXECUTOR_TOOLS), switched=switched)
        head, _, data = h.wfile.getvalue().partition(b'\r\n\r\n')
        return head.decode(), data, events, sleeps

    def test_an_exhausted_provider_refuses_only_its_own_task_until_it_is_switched_back(self):
        alpha, beta = [user('FAILURE_TASK:alpha Write')], [user('FAILURE_TASK:beta Write')]
        for messages in (alpha, alpha + [tool('x')] * 3):
            head, data, events, sleeps = self.refused(messages)
            self.assertEqual((head.split('\r\n')[0].split(' ')[1], data), ('429', fs.EXHAUSTED_BODY))
            self.assertEqual(sleeps, ['alpha.executor', 'alpha.exhausted'])
            self.assertEqual(events, [dict(event='fixture-hold', hold='alpha.executor', released=True, seconds=3.0),
                                      dict(event='fixture-fault', kind='credit-exhausted', task='alpha')])
        for messages, switched in ((beta, ['alpha.exhausted']), (alpha, [])):
            head, data, events, _ = self.refused(messages, switched)
            self.assertIn(' 200 ', head.split('\r\n')[0])
            self.assertEqual(json.loads(data)['choices'][0]['message']['tool_calls'][0]['function']['name'], 'git_read')
            self.assertNotIn('credit-exhausted', json.dumps(events))
        # A Task check of the refused Task is answered: the switch belongs to its executor's requests.
        self.assertEqual(self.response(self.serve(body(check_messages('alpha', 1), CHECK_TOOLS), switched=['alpha.exhausted'])[0])[0], b'HTTP/1.0 200 OK')

    def test_the_refusal_is_a_response_the_go_classifier_accepts(self):
        """The served status and body are, byte for byte, a row TestIsOpenAIQuotaExhaustion_Classifies429Bodies classifies as billing."""
        repo = HERE.parent.parent
        source = (repo / 'internal/credproxy/billing_openai_test.go').read_text()
        rows = re.findall(r'statusCode: http\.(\w+),\s*body:\s*`([^`]*)`,\s*want:\s*(true|false)', source)
        self.assertGreater(len(rows), 5)
        accepted = {(status, text.encode()) for status, text, want in rows if want == 'true'}
        head, data, _, _ = self.refused([user('FAILURE_TASK:alpha Write')])
        self.assertEqual(int(head.split(' ')[1]), 429)
        self.assertIn(('StatusTooManyRequests', data), accepted)
        # The kit's endpoint profile puts its traffic on the route that classifier serves.
        self.assertIn('Prefix:    "/openai"', (repo / 'internal/credproxy/providers.go').read_text())
        self.assertIn('IsBillingExhaustion: isOpenAIQuotaExhaustion', (repo / 'internal/credproxy/providers.go').read_text())
        self.assertIn("protocol='openai-chat'", (repo / 'scripts/stage-cpu-comparison/run.py').read_text())

    def test_the_refusal_carries_no_mark_of_the_product(self):
        golden = json.loads((HERE.parent.parent / 'pkg/dispatch/testdata/billing_halt_golden.json').read_text())
        head, data, _, _ = self.refused([user('FAILURE_TASK:alpha Write')])
        self.assertNotIn(golden['header'].lower(), head.lower())
        self.assertNotIn(golden['reasonPrefix'].encode(), data)

    def test_unclaimed_request_reaches_the_reviewed_endpoint_with_its_body(self):
        h, events, _ = self.serve(body([user('PARALLEL_FIRST_TASK: write')], EXECUTOR_TOOLS))
        status, data = self.response(h)
        self.assertEqual(status, b'HTTP/1.0 200 OK')
        call = data['choices'][0]['message']['tool_calls'][0]['function']
        self.assertEqual(json.loads(call['arguments']), {'path': 'first.txt', 'content': 'fixture first'})
        self.assertEqual(events, [])

    def test_wrong_credential_is_refused_by_the_reviewed_endpoint(self):
        h, _, _ = self.serve(body(check_messages('relay', 1), CHECK_TOOLS), auth='Bearer wrong')
        self.assertTrue(self.response(h)[0].startswith(b'HTTP/1.0 403'))


if __name__ == '__main__':
    unittest.main()
