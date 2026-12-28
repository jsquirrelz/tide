# REVIEWED TEMPLATE ONLY: bind a fresh credential at execution; no original authorization value retained.
"""Deterministic OpenAI chat fixture for admission qualification; never forwards requests or calls a model.

A local variant of ../stage-cpu-comparison/testdata/parent-reviewed-server.py.
Planner emissions are keyed by the pinned Stage goal; see GOALS below. Every
reply is sent as soon as it is decided: no admission check depends on pacing.
"""
import hashlib
import json
import re
import ssl
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PATH = '/api/parallel/v1/chat/completions'
PLANNER_INPUT = 'Author the Stage proposal from this immutable planning input:\n'
OUTCOME_SUBJECT = 'Pinned Stage outcome subject:\n'
README = b'# CPU fixture\n'
TOOLS = {'StagePlannerEmission', 'StageOutcomeDecision', 'GateDecision', 'ChildCRDEmission'}


def pinned_input(messages, marker):
    for message in messages:
        content = message.get('content', '')
        if message.get('role') == 'user' and isinstance(content, str) and marker in content:
            return json.loads(content.split(marker, 1)[1])
    raise ValueError('fixture requires the pinned input')


def task(key):
    path, content = key + '.txt', 'fixture ' + key
    spec = {'promptPath': f'tasks/{key}.md', 'declaredOutputPaths': [path], 'filesTouched': [path],
            'verification': {'phase': 'Locked', 'version': 1, 'gateCommand': f'test "$(cat {path})" = "{content}"',
                             'requiredArtifacts': [path]}}
    prompt = f'FIXTURE_FILE:{path} Write {path} containing exactly {content}, with no other file changes.'
    return {'childKey': key, 'spec': spec}, {spec['promptPath']: prompt}


def stage(key, goal):
    return {'childKey': key, 'spec': {'title': key, 'goal': goal, 'policy': {'verification': {
        'commands': ['test -f README.md'], 'requiredArtifacts': ['README.md']}}}}, {}


def proposal(goal, mode, children, prompts):
    acceptance = [{'id': 'admission', 'description': 'Assigned files pass independent checks and children have native acceptance.'}]
    return {'version': 1, 'planningMarkdown': f'# Admission fixture\nAssigned goal: {goal}.\n',
            'manifest': {'manifestVersion': 1, 'childMode': mode, 'children': children},
            'acceptance': acceptance, 'taskPrompts': prompts}


def tasks(goal, *keys):
    children, prompts = [], {}
    for key in keys:
        value, prompt = task(key)
        children.append(value)
        prompts.update(prompt)
    return proposal(goal, 'tasks', children, prompts)


def emission(pinned):
    """One proposal per goal. A05_GATED claims no work at revision 1 and repairs at revision 2."""
    goal = pinned['scope']['goal']
    name, _, arg = goal.partition(':')
    if name == 'A03_STAGE':
        value, _ = stage('inner', 'A03_HOLD')
        return proposal(goal, 'stages', [value], {})
    if name == 'A03_HOLD':
        return tasks(goal, 'hold')
    if name == 'A03_TASK':
        return tasks(goal, arg)
    if name == 'A03_PAIR':
        return tasks(goal, arg + '-1', arg + '-2')
    if name == 'A04_PAIR':
        return tasks(goal, 'alpha', 'beta')
    if name == 'A04_SINGLE':
        return tasks(goal, 'solo')
    if name == 'A05_SIBLING':
        return tasks(goal, 'sibling')
    if name == 'A05_GATED' and pinned['targetRevision'] == 1:
        value = proposal(goal, 'tasks', [], {})
        value['acceptance'] = [{'id': 'first', 'description': 'first.txt contains exactly fixture first. README is retained.'}]
        value['noWork'] = {'reason': 'Evaluate the existing repository against the outcome', 'evidenceRefs': [{
            'path': 'README.md', 'commit': pinned['baseCommit'], 'sourceUID': pinned['scope']['projectRef']['uid'],
            'sha256': hashlib.sha256(README).hexdigest()}]}
        return value
    if name == 'A05_GATED' and pinned['targetRevision'] == 2 and pinned['repair']['findings']:
        value = tasks(goal, 'first')
        value['acceptance'] = [{'id': 'first', 'description': 'first.txt contains exactly fixture first. README is retained.'}]
        value['planningMarkdown'] = '# Repair the missing first.txt and verify independently\n'
        return value
    raise ValueError('unknown admission fixture goal')


def outcome(pinned):
    plan = pinned['subject']['scope']['priorPlan']
    decision = {'verdict': 'APPROVED', 'summary': 'deterministic Stage outcome fixture', 'findings': [],
                'criteria': [{'id': c['id'], 'verdict': 'APPROVED', 'reason': 'worker independently checks committed evidence'}
                             for c in plan['acceptance']]}
    if plan.get('noWork'):
        judgment = {'verdict': 'REPAIRABLE', 'reason': 'README documents the base fixture but does not supply first.txt'}
        decision.update(verdict='REPAIRABLE', summary='Missing first.txt', noWork=judgment,
                        criteria=[dict(id=c['id'], **judgment) for c in plan['acceptance']])
    return decision


def respond(body):
    tools = {t['function']['name'] for t in body.get('tools', [])}
    text = json.dumps(body['messages'])
    rounds = sum(m.get('role') == 'tool' for m in body['messages'])
    if not tools & TOOLS:
        if rounds:
            return None
        path = text.split('FIXTURE_FILE:', 1)[1].split(' ', 1)[0]
        return 'write_file', {'path': path, 'content': 'fixture ' + path[:-4]}
    if not rounds:
        return 'git_read', {'git_args': 'show HEAD:README.md'}
    if 'StagePlannerEmission' in tools:
        return 'StagePlannerEmission', emission(pinned_input(body['messages'], PLANNER_INPUT))
    if {'StageOutcomeDecision', 'GateDecision'} & tools and (record := check_records(body['messages'])):
        return record
    if 'StageOutcomeDecision' in tools:
        return 'StageOutcomeDecision', outcome(pinned_input(body['messages'], OUTCOME_SUBJECT))
    return 'GateDecision', {'verdict': 'APPROVED', 'summary': 'deterministic fixture', 'findings': []}


def reply_calls(name, args):
    """The calls of one reply. A planner sends each child of its plan on its own, then the final call."""
    if name != 'StagePlannerEmission':
        return [(name, args)]
    manifest, calls = args['manifest'], []
    for child in manifest['children']:
        if manifest['childMode'] == 'stages':
            calls.append(('submit_stage', child))
        else:
            calls.append(('submit_task', {**child, 'prompt': args['taskPrompts'][child['spec']['promptPath']]}))
    return calls + [(name, {key: args[key] for key in ('planningMarkdown', 'acceptance', 'noWork') if key in args})]


def check_records(messages):
    """The call that records something for the requirement a check asks for, or None when it asks for the final call.

    Every record quotes the declared commands, which these fixtures leave to decide."""
    for message in reversed(messages):
        text = message.get('content')
        if message.get('role') not in ('tool', 'user') or not isinstance(text, str):
            continue
        if 'Make the final call.' in text:
            return None
        if 'of the instructions with list_requirements' in text:
            prompt = next(m['content'] for m in messages if m.get('role') == 'user')
            instructions = prompt.partition('\nTask instructions:\n')[2] or prompt
            return 'list_requirements', {'sentences': [line for line in instructions.splitlines() if line.strip()][:1]}
        asked = re.search(r'[Rr]equirement (\S+?)(?: still has sentences without a record)?:\n((?:\d+\. .*(?:\n|$))+)', text)
        if asked:
            return 'record_observations', {'requirement': asked[1], 'observations': [{
                'sentences': [int(n) for n in re.findall(r'^(\d+)\. ', asked[2], re.M)], 'situation': 'the declared checks ran',
                'result': 'their exit codes decide', 'kind': 'command', 'quote': 'exit_code='}]}
    return None


class Handler(BaseHTTPRequestHandler):

    def log_message(self, *args):
        pass

    def do_POST(self):
        if self.path != PATH or self.headers.get('Authorization') != '__FRESH_INFERENCE_AUTHORIZATION__':
            self.send_error(403)
            return
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        if body.get('model') != 'fixture-coder':
            self.send_error(403)
            return
        call = respond(body)
        message = {'role': 'assistant', 'content': 'completed'}
        if call:
            message = {'role': 'assistant', 'content': None, 'tool_calls': [
                {'id': f'fixture_call_{n}', 'type': 'function', 'function': {'name': name, 'arguments': json.dumps(args)}}
                for n, (name, args) in enumerate(reply_calls(*call))]}
        response = {'id': 'fixture', 'object': 'chat.completion', 'created': 1, 'model': 'fixture-coder',
                    'choices': [{'index': 0, 'message': message, 'finish_reason': 'tool_calls' if call else 'stop'}],
                    'usage': {'prompt_tokens': 8, 'completion_tokens': 2, 'total_tokens': 10}}
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.end_headers()
        self.wfile.write(json.dumps(response).encode())
        print(json.dumps({'event': 'fixture-request', 'tool': call[0] if call else 'final'}), flush=True)


if __name__ == '__main__':
    server = ThreadingHTTPServer(('0.0.0.0', 9443), Handler)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain('/tls/tls.crt', '/tls/tls.key')
    server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
