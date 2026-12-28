"""Deterministic fault fixture for A06, A07 and the billing halt. It never forwards a request or calls a model.

The reviewed endpoint in ../stage-cpu-comparison/testdata/parent-reviewed-server.py
is loaded unchanged and still answers every request this module does not claim.
Claimed requests belong to the FAILURE_* goals and the `FAILURE_TASK:<key>`
prompts authored here. Each injected fault prints one `fixture-fault` line so
the driver can prove the fault happened from the inference Pod log.

The reviewed endpoint's fixed pacing sleeps are removed (Unpaced): a request
answers as soon as its reply is decided. A window a check needs stays open only
through a hold the driver releases.

A held request waits until the driver releases its hold by creating a file named
after it in RELEASES, then answers at once. Every later request of a released hold
answers at once too. A lost release ends each request at HOLD_SECONDS. Each
`fixture-hold` line carries `seq`, the hold's own request count, because the
lines carry no time and the fixture Pod's clock is the node's.

A file named `<task>.exhausted` in RELEASES is a provider switch, not a hold. While
it exists, that Task's executor gets the provider's own out-of-credit response, and
once it is removed the same requests are answered normally again. The response carries
no TIDE marker: credproxy classifies it and the worker reports it, as with a provider.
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
# Well under the worker's request timeout, so a held request always gets its answer.
HOLD_SECONDS = 45
RELEASES = '/tmp/fixture-releases'
HOLD_NAME = re.compile(r'[a-z]+\.(executor|check|seat|exhausted)')
# How often a held request looks for its release file.
RELEASE_POLL_SECONDS = .1
# What an OpenAI account without credit answers on the /openai route this kit's endpoint uses. The bytes are
# a row credproxy's own classifier test accepts (internal/credproxy/billing_openai_test.go), which a test pins.
EXHAUSTED_STATUS = 429
EXHAUSTED_BODY = (b'{"error":{"type":"insufficient_quota","code":"insufficient_quota",'
                  b'"message":"You exceeded your current quota"}}')


class Task:
    """Executor and independent check behaviour for one FAILURE_TASK key."""

    def __init__(self, written=None, declared=None, executor_hold=False, executor_reads=0, check_hold=False, check_rounds=0,
                 verdict='APPROVED'):
        self.written, self.declared = written, declared
        self.executor_hold, self.executor_reads = executor_hold, executor_reads
        self.check_hold, self.check_rounds, self.verdict = check_hold, check_rounds, verdict


def _task(key, **fields):
    fields.setdefault('written', key + '.txt')
    fields.setdefault('declared', fields['written'])
    return key, Task(**fields)


# Holds keep each fault window open until the driver has acted in it. Each held
# request of a Task waits on the same hold, so the rounds bound a lost release.
TASKS = dict([
    _task('blocked', check_hold=True, check_rounds=3, verdict='BLOCKED'),
    # Writing outside the declared path makes the worker stop with `blocked`.
    _task('failed', written='undeclared.txt', declared='failed.txt'),
    # Never released: the driver deletes this executor's Job while it waits.
    _task('unknown', executor_hold=True, executor_reads=8),
    _task('sibling', executor_hold=True, executor_reads=8),
    _task('dependent'),
    _task('relay'),
    # The concurrent group's holds each last 17 held requests (765 s): an executor's
    # 15 reads, its write and its final reply; a check's 16 rounds and its verdict.
    _task('left', written='shared.txt', executor_hold=True, executor_reads=15),
    _task('right', written='shared.txt', check_hold=True, check_rounds=16),
    _task('early', executor_hold=True, executor_reads=15),
    _task('late', check_hold=True, check_rounds=16),
    _task('gate', check_hold=True, check_rounds=3),
    _task('draft'),
    _task('final'),
    _task('bounded'),
    # Three equal executors for two slots (LANE_EXECUTORS). The driver picks which running one the provider refuses.
    _task('alpha', executor_hold=True, executor_reads=15),
    _task('beta', executor_hold=True, executor_reads=15),
    _task('gamma', executor_hold=True, executor_reads=15),
])
CONCURRENT_HOLDS = ('left.executor', 'right.check', 'early.executor', 'late.check')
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
    'FAILURE_BILLING_ROOT': ('stages', ['lane']),
    'FAILURE_BILLING_LANE': ('tasks', ['alpha', 'beta', 'gamma']),
}
STAGE_GOALS = {'tour': 'FAILURE_A07_TOUR', 'bound': 'FAILURE_A07_BOUND', 'lane': 'FAILURE_BILLING_LANE'}
# Only a Stage proposal carries an executor limit, so the lane is a child of its root. The third Task has no slot
# until the refused executor settles, and by then only the billing halt can hold it.
LANE_EXECUTORS = 2
DEPENDENCIES = {'dependent': ['failed']}
# A plan carrying this criterion is repairable only at its first revision; a
# repair keeps the criterion, as the manager requires.
REPAIRABLE_CRITERION = 'initial'


class Unpaced:
    """Stands in for the reviewed module's time: its fixed pacing sleeps return at once."""

    def __getattr__(self, name):
        return getattr(time, name)

    def sleep(self, seconds):
        pass


def load_reviewed(source, authorization):
    """Execute the reviewed fixture as a module, without its server entry point or its pacing."""
    if source.count(TOKEN) != 1:
        raise ValueError('reviewed fixture must carry exactly one authorization placeholder')
    namespace = {'__name__': 'reviewed_fixture'}
    exec(compile(source.replace(TOKEN, authorization), REVIEWED, 'exec'), namespace)
    namespace['time'] = Unpaced()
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
    spec = {'title': key, 'goal': STAGE_GOALS[key], 'policy': policy}
    if key == 'lane':
        spec['concurrency'] = {'executor': LANE_EXECUTORS}
    return {'childKey': key, 'spec': spec}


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
    def __init__(self, kind, call=None, hold=None, event=None, payer=None):
        # payer: the Task whose provider switch decides whether this request is answered.
        self.kind, self.call, self.hold, self.event, self.payer = kind, call, hold, event, payer

    def __repr__(self):
        return f'Action({self.kind!r}, {self.call!r}, {self.hold!r}, {self.event!r})'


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
        return Action('reply', steps[rounds] if rounds < len(steps) else None, key + '.executor' if task.executor_hold else None, payer=key)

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
        hold = key + '.check' if task.check_hold else None
        if rounds <= task.check_rounds:
            return Action('reply', ('git_read', {'git_args': 'log --oneline -2'}), hold)
        if record := self.reviewed['check_records'](messages):
            return Action('reply', record, hold)
        decision = {'verdict': verdict, 'summary': f'fixture {verdict.lower()} for {key}', 'findings': []}
        if verdict != 'APPROVED':
            decision['findings'] = [{'severity': 'blocker', 'summary': 'Operator resolution required', 'detail': key}]
        return Action('reply', ('GateDecision', decision), hold, dict(kind='check-verdict', task=key, verdict=verdict))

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
        if record := self.reviewed['check_records'](messages):
            return Action('reply', record)
        criteria = [item['id'] for item in scope['priorPlan']['acceptance']]
        first = pinned['subject']['admission']['key']['revision'] == 1
        verdict = 'REPAIRABLE' if REPAIRABLE_CRITERION in criteria and first else 'APPROVED'
        reason = ('the draft does not supply the final artifact' if verdict == 'REPAIRABLE'
                  else 'worker independently checks committed commands, artifacts and native child evidence')
        decision = {'verdict': verdict, 'summary': f'fixture outcome {verdict.lower()}', 'findings': [],
                    'criteria': [{'id': c, 'verdict': verdict, 'reason': reason} for c in criteria]}
        return Action('reply', ('StageOutcomeDecision', decision), 0, dict(kind='outcome', goal=scope['goal'], verdict=verdict))


def completion(calls, rounds):
    message = {'role': 'assistant', 'content': 'completed'}
    if calls:
        message = {'role': 'assistant', 'content': None, 'tool_calls': [
            {'id': f'failure_call_{rounds}_{n}', 'type': 'function', 'function': {'name': name, 'arguments': json.dumps(args)}}
            for n, (name, args) in enumerate(calls)]}
    return {'id': 'fixture', 'object': 'chat.completion', 'created': 1, 'model': 'fixture-coder',
            'choices': [{'index': 0, 'message': message, 'finish_reason': 'tool_calls' if calls else 'stop'}],
            'usage': {'prompt_tokens': 8, 'completion_tokens': 2, 'total_tokens': 10}}


class Holds:
    """Hold a request until the driver creates the hold's release file, at most HOLD_SECONDS."""

    def __init__(self, directory=RELEASES, sleep=time.sleep, clock=time.monotonic):
        self.directory, self.sleep, self.clock = directory, sleep, clock
        self.lock, self.counts = threading.Lock(), {}

    def released(self, name):
        return os.path.exists(os.path.join(self.directory, name))

    def wait(self, name):
        if not HOLD_NAME.fullmatch(name):
            raise ValueError('malformed hold ' + name)
        with self.lock:
            seq = self.counts[name] = self.counts.get(name, 0) + 1
        start = self.clock()
        while not self.released(name):
            if self.clock() - start >= HOLD_SECONDS:
                return dict(hold=name, released=False, seconds=round(self.clock() - start, 1), seq=seq)
            self.sleep(RELEASE_POLL_SECONDS)
        return dict(hold=name, released=True, seconds=round(self.clock() - start, 1), seq=seq)


def release_command(name):
    """The command the driver runs in the fixture container to release one hold."""
    if not HOLD_NAME.fullmatch(name):
        raise ValueError('malformed hold ' + name)
    script = ('import os, sys; os.makedirs(sys.argv[1], exist_ok=True); '
              'open(os.path.join(sys.argv[1], sys.argv[2]), "a").close()')
    return ['python', '-c', script, RELEASES, name]


def close_command(name):
    """The command the driver runs in the fixture container to hold one released hold again."""
    if not HOLD_NAME.fullmatch(name):
        raise ValueError('malformed hold ' + name)
    script = ('import os, sys; p = os.path.join(sys.argv[1], sys.argv[2]); '
              'os.path.exists(p) and os.remove(p)')
    return ['python', '-c', script, RELEASES, name]


def handler(reviewed, faults, authorization, holds=None, emit=print):
    base = reviewed['Handler']
    holds = holds or Holds()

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
            if action.hold:
                emit(json.dumps(dict(event='fixture-hold', **holds.wait(action.hold)), sort_keys=True), flush=True)
            # Read after the hold, so a switch thrown before the release decides the released request.
            if action.payer and holds.released(action.payer + '.exhausted'):
                emit(json.dumps(dict(event='fixture-fault', kind='credit-exhausted', task=action.payer), sort_keys=True), flush=True)
                return self.answer(EXHAUSTED_STATUS, EXHAUSTED_BODY)
            rounds = sum(m.get('role') == 'tool' for m in body.get('messages', []))
            calls = reviewed['reply_calls'](*action.call) if action.call else []
            self.answer(200, json.dumps(completion(calls, rounds)).encode())
            emit(json.dumps({'event': 'fixture-request', 'tool': action.call[0] if action.call else 'final', 'tokens': 10, 'scenario': 'failure'}), flush=True)

        def answer(self, status, data):
            self.send_response(status)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(data)))
            self.end_headers()
            self.wfile.write(data)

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
