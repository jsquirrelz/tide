"""Offline checks of the flow fixture layer against the unchanged reviewed endpoint. No socket is opened."""
import io
import json
import pathlib
import sys
import tempfile
import types
import unittest

sys.dont_write_bytecode = True
HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'stage-qualification-failure'))
sys.path.insert(0, str(HERE))
import flow_server  # noqa: E402

fs = flow_server.fault_server
AUTH = 'Bearer offline-test'
REVIEWED_SOURCE = (HERE.parent / 'stage-cpu-comparison/testdata/parent-reviewed-server.py').read_text()
EXECUTOR = [{'type': 'function', 'function': {'name': n}} for n in ('write_file', 'read_file', 'git_read')]


def tools(*names):
    return [{'type': 'function', 'function': {'name': n}} for n in names]


def body(prompt, tool_list=EXECUTOR, rounds=0):
    messages = [{'role': 'user', 'content': prompt}] + [{'role': 'tool', 'content': 'ok', 'tool_call_id': 'x'}] * rounds
    return {'model': 'fixture-coder', 'messages': messages, 'tools': tool_list}


INSPECT = 'PARALLEL_FIRST_TASK: Write first.txt. INSPECT_WORKTREE: Inspect the base and README.'
PLAIN = 'PARALLEL_THIRD_TASK: Write third.txt containing exactly fixture third.'
CULLED = INSPECT + ' FLOW_HOLD:culled'
PLANNER = body('Author the Stage proposal from this immutable planning input:\n' + json.dumps({'scope': {'goal': 'PARALLEL_LEAF'}}),
               tools('StagePlannerEmission'), rounds=1)
CHECK = body('Verify the exact integrated Task output using every retained acceptance check', tools('git_read', 'GateDecision'), rounds=1)


def request(cls, payload, auth=AUTH, path=fs.PATH):
    h = cls.__new__(cls)
    raw = json.dumps(payload).encode()
    h.path, h.headers = path, {'Authorization': auth, 'Content-Length': str(len(raw))}
    h.rfile, h.wfile = io.BytesIO(raw), io.BytesIO()
    h.request_version, h.requestline, h.command, h.client_address = 'HTTP/1.1', 'POST', 'POST', ('offline', 0)
    h.close_connection = False
    h.do_POST()
    head, _, data = h.wfile.getvalue().partition(b'\r\n\r\n')
    return head.split(b'\r\n', 1)[0], data


class Held:
    """Every hold is released; seconds is how long each request waited for it."""

    def __init__(self, seconds=1.0):
        self.names, self.seconds = [], seconds

    def wait(self, name):
        self.names.append(name)
        return dict(hold=name, released=True, seconds=self.seconds, seq=len(self.names))


class Layer(unittest.TestCase):
    def setUp(self):
        self.holds, self.events = Held(), []
        reviewed = fs.load_reviewed(REVIEWED_SOURCE, AUTH)
        self.cls = flow_server.handler(reviewed, self.holds, emit=lambda line, flush: self.events.append(json.loads(line)))
        plain = fs.load_reviewed(REVIEWED_SOURCE, AUTH)
        plain['time'] = types.SimpleNamespace(sleep=lambda seconds: None)
        self.reviewed = plain['Handler']

    def serve(self, payload, **kwargs):
        status, data = request(self.cls, payload, **kwargs)
        self.assertEqual((status, data), request(self.reviewed, payload, **kwargs), 'the layer must answer exactly as the reviewed endpoint')
        return status

    def test_executors_wait_on_their_hold_instead_of_the_reviewed_pacing(self):
        for prompt, hold in ((INSPECT, 'inspect.executor'), (PLAIN, 'plain.executor'), (CULLED, 'culled.executor')):
            for rounds in (0, 1):
                with self.subTest(hold=hold, rounds=rounds):
                    self.holds.names.clear()
                    self.assertTrue(self.serve(body(prompt, rounds=rounds)).endswith(b'200 OK'))
                    self.assertEqual(self.holds.names, [hold])
        self.assertEqual(self.events[-1], dict(event='fixture-hold', hold='culled.executor', released=True, seconds=1.0, seq=1))
        self.assertEqual(len([e for e in self.events if e['event'] == 'fixture-hold']), 6)

    def test_planning_and_verification_wait_only_on_their_seat(self):
        outcome = body('Pinned Stage outcome subject:\n' + json.dumps({'subject': {'scope': {'priorPlan': {'acceptance': []}}}}),
                       tools('StageOutcomeDecision'), rounds=1)
        for payload, seat in ((PLANNER, 'planner.seat'), (CHECK, 'check.seat'), (outcome, 'outcome.seat')):
            with self.subTest(seat=seat):
                self.holds.names.clear()
                self.assertTrue(self.serve(payload).endswith(b'200 OK'))
                self.assertEqual(self.holds.names, [seat])

    def test_an_open_seat_answers_without_a_hold_line(self):
        self.holds.seconds = 0.0
        self.serve(PLANNER)
        self.assertEqual(self.events, [], 'an open seat is not a hold')
        self.serve(body(PLAIN))
        self.assertEqual([e['hold'] for e in self.events if e['event'] == 'fixture-hold'], ['plain.executor'])

    def test_a_seat_a_driver_closed_logs_its_wait(self):
        self.serve(CHECK)
        self.assertEqual(self.events[0], dict(event='fixture-hold', hold='check.seat', released=True, seconds=1.0, seq=1))

    def test_seats_start_open_and_executor_holds_start_closed(self):
        with tempfile.TemporaryDirectory() as directory:
            flow_server.open_seats(directory)
            holds = fs.Holds(directory)
            self.assertTrue(all(holds.released(s) for s in flow_server.SEATS.values()))
            self.assertFalse(holds.released('plain.executor'))

    def plan(self, goal):
        """The plan behind a planner's calls: each child on its own, then the final call."""
        payload = body('Author the Stage proposal from this immutable planning input:\n' + json.dumps({'scope': {'goal': goal}}),
                       tools('StagePlannerEmission'), rounds=1)
        self.assertTrue(self.serve(payload).endswith(b'200 OK'))
        _, data = request(self.reviewed, payload)
        *children, final = [call['function'] for call in json.loads(data)['choices'][0]['message']['tool_calls']]
        self.assertEqual(final['name'], 'StagePlannerEmission')
        (submit,) = {call['name'] for call in children}
        return dict(childMode=dict(submit_task='tasks', submit_stage='stages')[submit],
                    children=[json.loads(call['arguments']) for call in children])

    def test_the_a09_verification_root_has_two_independent_branches_on_both_holds(self):
        """A09 releases inspect and plain together: shallow's one Task waits on one, deep's leaf Task on the other."""
        root = self.plan('PARALLEL_DEPTH_ROOT')
        self.assertEqual(root['childMode'], 'stages')
        after = {c['childKey']: [d['childKey'] for d in c['spec'].get('executionDependencies', [])] for c in root['children']}
        self.assertEqual(after, dict(deep=[], shallow=[], join=['deep', 'shallow']))
        holds = {}
        for goal in ('PARALLEL_DEPTH_FIRST', 'PARALLEL_DEPTH_THIRD'):
            for child in self.plan(goal)['children']:
                holds[goal] = flow_server.hold_name(body(child['prompt']))
        self.assertEqual(holds, dict(PARALLEL_DEPTH_FIRST='inspect.executor', PARALLEL_DEPTH_THIRD='plain.executor'))

    def test_a_refused_request_is_never_held(self):
        self.assertTrue(self.serve(body(INSPECT), auth='Bearer wrong').startswith(b'HTTP/1.0 403'))
        self.assertEqual(self.holds.names, [])

    def test_a_hold_does_not_outlive_its_request(self):
        self.serve(body(PLAIN))
        self.serve(CHECK)
        self.assertEqual(self.holds.names, ['plain.executor', 'check.seat'])

    def test_other_paths_answer_at_once(self):
        self.serve(body(PLAIN), path='/api/nested/v1/chat/completions')
        self.assertEqual(self.holds.names, [])

    def test_every_hold_name_is_one_the_driver_can_release(self):
        for payload in (body(INSPECT), body(PLAIN), body(CULLED), PLANNER, CHECK):
            fs.release_command(flow_server.hold_name(payload))
            fs.close_command(flow_server.hold_name(payload))
        self.assertIsNone(flow_server.hold_name(body('legacy', tools('ChildCRDEmission'))))


if __name__ == '__main__':
    unittest.main()
