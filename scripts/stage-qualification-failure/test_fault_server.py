"""Offline checks of the fault fixture against the unchanged reviewed endpoint. No socket is opened."""
import io
import json
import pathlib
import socket
import sys
import types
import unittest

sys.dont_write_bytecode = True
HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import fault_server as fs  # noqa: E402

AUTH = 'Bearer offline-test'
REVIEWED_SOURCE = (HERE.parent / 'stage-cpu-comparison/testdata/parent-reviewed-server.py').read_text()


def reviewed():
    namespace = fs.load_reviewed(REVIEWED_SOURCE, AUTH)
    # The reviewed endpoint paces its own replies. Offline tests do not wait.
    namespace['time'] = types.SimpleNamespace(sleep=lambda seconds: None)
    return namespace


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

    def test_slow_executors_read_before_writing_and_stay_below_the_client_timeout(self):
        prompt = [user('FAILURE_TASK:sibling Write')]
        calls = [self.decide(prompt + [tool('x')] * n, EXECUTOR_TOOLS) for n in range(10)]
        self.assertEqual([c.call[0] if c.call else None for c in calls], ['git_read'] * 8 + ['write_file', None])
        self.assertTrue(all(0 < c.delay <= fs.MAX_DELAY < 60 for c in calls))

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
        self.assertTrue(all(fs.TASKS[k].check_delay <= fs.MAX_DELAY for k in fs.TASKS))

    def test_reviewed_source_must_carry_one_placeholder(self):
        with self.assertRaises(ValueError):
            fs.load_reviewed(REVIEWED_SOURCE.replace(fs.TOKEN, 'x'), AUTH)


class Connection:
    def __init__(self):
        self.calls = []

    def setsockopt(self, *args):
        self.calls.append(('setsockopt',) + args)

    def close(self):
        self.calls.append(('close',))


class Handler(unittest.TestCase):
    def serve(self, payload, path=fs.PATH, auth=AUTH):
        namespace = reviewed()
        events, sleeps = [], []
        cls = fs.handler(namespace, fs.Faults(namespace), AUTH, sleep=sleeps.append, emit=lambda line, flush: events.append(json.loads(line)))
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
        self.assertEqual(sleeps, [40])
        self.assertEqual(events[0], dict(event='fixture-fault', kind='check-verdict', task='blocked', verdict='BLOCKED'))

    def test_reset_aborts_the_connection_without_a_response(self):
        h, events, _ = self.serve(body(check_messages('relay', 1), CHECK_TOOLS))
        self.assertEqual(h.connection.calls[0][:3], ('setsockopt', socket.SOL_SOCKET, socket.SO_LINGER))
        self.assertEqual(h.connection.calls[-1], ('close',))
        self.assertEqual(h.wfile.getvalue(), b'')
        self.assertTrue(h.close_connection)
        self.assertEqual(events, [dict(event='fixture-fault', kind='transport-reset', task='relay')])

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
