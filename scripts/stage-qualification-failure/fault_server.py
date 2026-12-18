"""Deterministic fault fixture for A06 and A07. It never forwards a request or calls a model.

The reviewed endpoint in ../stage-cpu-comparison/testdata/parent-reviewed-server.py
is loaded unchanged and still answers every request this module does not claim.
Claimed requests belong to the FAILURE_* goals and the `FAILURE_TASK:<key>`
prompts authored here. Each injected fault prints one `fixture-fault` line so
the driver can prove the fault happened from the inference Pod log.
"""
import io
import json
import os
import re
import socket
import ssl
import struct
import threading
import time

REVIEWED = '/script/server.py'
TOKEN = '__FRESH_INFERENCE_AUTHORIZATION__'
PATH = '/api/parallel/v1/chat/completions'
CHECK_PROMPT = 'Verify the exact integrated Task output using every retained acceptance check'
PLAN_MARKER = 'Author the Stage proposal from this immutable planning input:\n'
MERGE_LEAD = 'Merge the approved proposals in round.merge.'
MERGE_MARKER = 'Return one complete Stage proposal.\n'
OUTCOME_MARKER = 'Pinned Stage outcome subject:\n'
TASK_MARKER = re.compile(r'FAILURE_TASK:([a-z]+)')
CHECKED_CONTENT = re.compile(r'^\+fixture ([a-z]+)$', re.M)
PLANNING = ('StagePlannerEmission', 'StageOutcomeDecision', 'GateDecision', 'ChildCRDEmission')
# The worker's client times out a single request after 60 seconds.
MAX_DELAY = 45


class Task:
    """Executor and independent check behaviour for one FAILURE_TASK key."""

    def __init__(self, written=None, declared=None, executor_delay=0, executor_reads=0, check_delay=0, check_rounds=0, verdict='APPROVED'):
        self.written, self.declared = written, declared
        self.executor_delay, self.executor_reads = executor_delay, executor_reads
        self.check_delay, self.check_rounds, self.verdict = check_delay, check_rounds, verdict


def _task(key, **fields):
    fields.setdefault('written', key + '.txt')
    fields.setdefault('declared', fields['written'])
    return key, Task(**fields)


# Delays keep each fault window open long enough for the driver to observe it.
TASKS = dict([
    _task('blocked', check_delay=40, check_rounds=3, verdict='BLOCKED'),
    # Writing outside the declared path makes the worker stop with `blocked`.
    _task('failed', written='undeclared.txt', declared='failed.txt'),
    _task('unknown', executor_delay=30, executor_reads=8),
    _task('sibling', executor_delay=30, executor_reads=8),
    _task('dependent'),
    _task('relay'),
    _task('left', written='shared.txt', executor_delay=20),
    _task('right', written='shared.txt', check_delay=45, check_rounds=1),
    _task('early', executor_delay=20),
    _task('late', check_delay=45, check_rounds=1),
    _task('gate', check_delay=45, check_rounds=1),
    _task('draft'),
    _task('final'),
    _task('bounded'),
])
# Checks whose transport is reset once, before any verdict exists.
DROP_ONCE = ('relay',)
STAGE_POLICY = {'commands': ['test -f README.md'], 'requiredArtifacts': ['README.md']}
GOALS = {
    'FAILURE_A06_ROOT': ('tasks', ['blocked', 'failed', 'unknown', 'sibling', 'dependent']),
    'FAILURE_A07_RELAY_ROOT': ('tasks', ['relay']),
    'FAILURE_A07_MERGE_ROOT': ('tasks', ['left', 'right']),
    'FAILURE_A07_STALE_ROOT': ('tasks', ['early', 'late']),
    'FAILURE_A07_ACCEPT_ROOT': ('tasks', ['gate']),
    'FAILURE_A07_REPAIR_ROOT': ('stages', ['tour', 'bound']),
    'FAILURE_A07_BOUND': ('tasks', ['bounded']),
}
DEPENDENCIES = {'dependent': ['failed']}
# A plan carrying this criterion is repairable only at its first revision; a
# repair keeps the criterion, as the manager requires.
REPAIRABLE_CRITERION = 'initial'


def load_reviewed(source, authorization):
    """Execute the reviewed fixture as a module, without its server entry point."""
    if source.count(TOKEN) != 1:
        raise ValueError('reviewed fixture must carry exactly one authorization placeholder')
    namespace = {'__name__': 'reviewed_fixture'}
    exec(compile(source.replace(TOKEN, authorization), REVIEWED, 'exec'), namespace)
    return namespace


def task_spec(key):
    written, declared = TASKS[key].written, TASKS[key].declared
    content = 'fixture ' + key
    spec = {'promptPath': f'tasks/{key}.md', 'declaredOutputPaths': [declared], 'filesTouched': [declared],
            'verification': {'phase': 'Locked', 'version': 1, 'gateCommand': f'test "$(cat {declared})" = "{content}"',
                             'requiredArtifacts': [declared]}}
    if key in DEPENDENCIES:
        spec['executionDependencies'] = [{'childKey': k, 'evidence': 'accepted'} for k in DEPENDENCIES[key]]
    prompt = f'FAILURE_TASK:{key} Write {written} containing exactly {content}, with no other file changes.'
    return {'childKey': key, 'spec': spec}, prompt


def stage_child(key):
    verification = dict(STAGE_POLICY, maxRepairAttempts=1 if key == 'tour' else 0)
    policy = {'verification': verification}
    if key == 'tour':
        policy['planning'] = {'enabled': True, 'strategy': 'tournament', 'candidates': 2}
    return {'childKey': key, 'spec': {'title': key, 'goal': 'FAILURE_A07_' + key.upper(), 'policy': policy}}


def emission(goal, revision):
    """The Stage proposal for one FAILURE goal. A repair revision replaces the draft Task."""
    if goal == 'FAILURE_A07_TOUR':
        mode, keys, criterion = 'tasks', ['draft' if revision == 1 else 'final'], REPAIRABLE_CRITERION
    else:
        mode, keys = GOALS[goal]
        criterion = REPAIRABLE_CRITERION if goal == 'FAILURE_A07_BOUND' else 'failure-' + goal.lower().replace('_', '-')
    children, prompts = [], {}
    for key in keys:
        if mode == 'stages':
            children.append(stage_child(key))
            continue
        child, prompt = task_spec(key)
        children.append(child)
        prompts[child['spec']['promptPath']] = prompt
    return {'version': 1, 'planningMarkdown': f'# Failure qualification\nAssigned goal: {goal}. Revision {revision}.\n',
            'manifest': {'manifestVersion': 1, 'childMode': mode, 'children': children},
            'acceptance': [{'id': criterion, 'description': 'Every assigned child passes its independent check.'}],
            'taskPrompts': prompts}


def owned_goal(goal):
    return goal in GOALS or goal == 'FAILURE_A07_TOUR'


def user_text(messages):
    return '\n'.join(m.get('content', '') for m in messages if m.get('role') == 'user' and isinstance(m.get('content'), str))


def tool_text(messages):
    return '\n'.join(m.get('content', '') for m in messages if m.get('role') == 'tool' and isinstance(m.get('content'), str))


class Action:
    def __init__(self, kind, call=None, delay=0, event=None):
        self.kind, self.call, self.delay, self.event = kind, call, delay, event

    def __repr__(self):
        return f'Action({self.kind!r}, {self.call!r}, {self.delay!r}, {self.event!r})'


DELEGATE = Action('delegate')


class Faults:
    """Pure request routing. Shared state only records which one-shot faults fired."""

    def __init__(self, reviewed):
        self.reviewed, self.lock, self.fired = reviewed, threading.Lock(), set()

    def once(self, name):
        with self.lock:
            if name in self.fired:
                return False
            self.fired.add(name)
            return True

    def decide(self, body):
        messages = body.get('messages', [])
        tools = {t['function']['name'] for t in body.get('tools', [])}
        rounds = sum(m.get('role') == 'tool' for m in messages)
        text = user_text(messages)
        if CHECK_PROMPT in text and 'GateDecision' in tools:
            return self.check(messages, rounds)
        if 'StagePlannerEmission' in tools:
            return self.planner(messages, text, rounds)
        if 'StageOutcomeDecision' in tools:
            return self.outcome(messages, rounds)
        if not set(PLANNING) & tools:
            match = TASK_MARKER.search(json.dumps(messages))
            if match and match.group(1) in TASKS:
                return self.executor(match.group(1), rounds)
        return DELEGATE

    def executor(self, key, rounds):
        task = TASKS[key]
        steps = [('git_read', {'git_args': 'show HEAD:README.md'})] * task.executor_reads
        steps.append(('write_file', {'path': task.written, 'content': 'fixture ' + key}))
        return Action('reply', steps[rounds] if rounds < len(steps) else None, task.executor_delay)

    def check(self, messages, rounds):
        if rounds == 0:
            # The first parent is the integration base, so this shows only the candidate.
            return Action('reply', ('git_read', {'git_args': 'diff HEAD^1 HEAD'}))
        found = sorted(set(CHECKED_CONTENT.findall(tool_text(messages))) & set(TASKS))
        if len(found) != 1:
            return DELEGATE
        key = found[0]
        task, verdict = TASKS[key], TASKS[key].verdict
        if key in DROP_ONCE and self.once('reset:' + key):
            return Action('reset', event=dict(kind='transport-reset', task=key))
        if rounds <= task.check_rounds:
            return Action('reply', ('git_read', {'git_args': 'log --oneline -2'}), task.check_delay)
        decision = {'verdict': verdict, 'summary': f'fixture {verdict.lower()} for {key}', 'findings': []}
        if verdict != 'APPROVED':
            decision['findings'] = [{'severity': 'blocker', 'summary': 'Operator resolution required', 'detail': key}]
        return Action('reply', ('GateDecision', decision), task.check_delay, dict(kind='check-verdict', task=key, verdict=verdict))

    def planner(self, messages, text, rounds):
        if rounds == 0:
            return DELEGATE
        if MERGE_LEAD in text:
            # The reducer preserves the ranked winner, which is the first proposal.
            pinned = self.reviewed['pinned_input'](messages, MERGE_MARKER)
            if not owned_goal(pinned['scope']['goal']):
                return DELEGATE
            merge = pinned['round']['merge']
            winner = json.loads(merge[0]['proposal'])
            return Action('reply', ('StagePlannerEmission', winner), 0,
                          dict(kind='merge', goal=pinned['scope']['goal'], revision=pinned['targetRevision'], candidates=len(merge)))
        if PLAN_MARKER not in text:
            return DELEGATE
        pinned = self.reviewed['pinned_input'](messages, PLAN_MARKER)
        goal, revision = pinned['scope']['goal'], pinned['targetRevision']
        if not owned_goal(goal):
            return DELEGATE
        return Action('reply', ('StagePlannerEmission', emission(goal, revision)), 0, dict(kind='plan', goal=goal, revision=revision))

    def outcome(self, messages, rounds):
        if rounds == 0:
            return DELEGATE
        pinned = self.reviewed['pinned_input'](messages, OUTCOME_MARKER)
        scope = pinned['subject']['scope']
        if not owned_goal(scope.get('goal', '')):
            return DELEGATE
        criteria = [item['id'] for item in scope['priorPlan']['acceptance']]
        first = pinned['subject']['admission']['key']['revision'] == 1
        verdict = 'REPAIRABLE' if REPAIRABLE_CRITERION in criteria and first else 'APPROVED'
        reason = ('the draft does not supply the final artifact' if verdict == 'REPAIRABLE'
                  else 'worker independently checks committed commands, artifacts and native child evidence')
        decision = {'verdict': verdict, 'summary': f'fixture outcome {verdict.lower()}', 'findings': [],
                    'criteria': [{'id': c, 'verdict': verdict, 'reason': reason} for c in criteria]}
        return Action('reply', ('StageOutcomeDecision', decision), 0, dict(kind='outcome', goal=scope['goal'], verdict=verdict))


def completion(call, rounds):
    message = {'role': 'assistant', 'content': 'completed'}
    if call:
        name, args = call
        message = {'role': 'assistant', 'content': None, 'tool_calls': [
            {'id': f'failure_call_{rounds}', 'type': 'function', 'function': {'name': name, 'arguments': json.dumps(args)}}]}
    return {'id': 'fixture', 'object': 'chat.completion', 'created': 1, 'model': 'fixture-coder',
            'choices': [{'index': 0, 'message': message, 'finish_reason': 'tool_calls' if call else 'stop'}],
            'usage': {'prompt_tokens': 8, 'completion_tokens': 2, 'total_tokens': 10}}


def handler(reviewed, faults, authorization, sleep=time.sleep, emit=print):
    base = reviewed['Handler']

    class FaultHandler(base):
        def do_POST(self):
            if self.path != PATH or self.headers.get('Authorization') != authorization:
                return base.do_POST(self)
            raw = self.rfile.read(int(self.headers['Content-Length']))
            body = json.loads(raw)
            action = faults.decide(body) if body.get('model') == 'fixture-coder' else DELEGATE
            if action.kind == 'delegate':
                self.rfile = io.BytesIO(raw)
                return base.do_POST(self)
            if action.event:
                emit(json.dumps(dict(event='fixture-fault', **action.event), sort_keys=True), flush=True)
            if action.kind == 'reset':
                return self.reset()
            sleep(min(action.delay, MAX_DELAY))
            rounds = sum(m.get('role') == 'tool' for m in body.get('messages', []))
            data = json.dumps(completion(action.call, rounds)).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            emit(json.dumps({'event': 'fixture-request', 'tool': action.call[0] if action.call else 'final', 'tokens': 10, 'scenario': 'failure'}), flush=True)

        def reset(self):
            """Abort the accepted request with a TCP reset, so the client sees a connection error."""
            self.connection.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack('ii', 1, 0))
            self.connection.close()
            self.wfile = io.BytesIO()
            self.close_connection = True

    return FaultHandler


def main():
    from http.server import ThreadingHTTPServer
    authorization = 'Bearer ' + os.environ['FIXTURE_API_KEY']
    with open(REVIEWED) as source:
        reviewed = load_reviewed(source.read(), authorization)
    server = ThreadingHTTPServer(('0.0.0.0', 9443), handler(reviewed, Faults(reviewed), authorization))
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain('/tls/tls.crt', '/tls/tls.key')
    server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()


if __name__ == '__main__':
    main()
