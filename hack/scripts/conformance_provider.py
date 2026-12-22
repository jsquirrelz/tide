#!/usr/bin/env python3
"""Live provider conformance through the Stage runtime.

Runs one Stage Project (test/integration/kind/testdata/conformance-fixture/
project.yaml) against a named PROVIDER and MODEL through the real manager ->
Job -> credproxy -> unified LangGraph worker path, and certifies three legs:

  verifier-golden-verdict      every independent Task check that ran settled
                               Completed with a retained output, which the
                               manager admits only with a bounded verdict
                               (APPROVED, REPAIRABLE or BLOCKED), and the root
                               Stage outcome published one of those verdicts.
  planner-child-crd-roundtrip  the root Stage planner settled Completed and its
                               JSON proposal was admitted (sealed) with at
                               least one child Task materialized under it.
  executor-smoke               the run branch in the Project's repository
                               carries both instructed files with the
                               instructed functions, and at least two executor
                               commits authored by this Project's Tasks.

The record schema (LEG/RESULT/EVIDENCE) is the one
pkg/dispatch.TestEnabledVendorsHaveConformanceRecord reads.

Everything before the first cluster call is offline: the provider must have a
credproxy route (internal/credproxy/providers.go names its key variable), the
key file ~/.tide/<provider>.key must be non-empty and the fixture must carry a
budget cap. The key goes to the cluster only on stdin, never in an argument,
a file this script writes or a last-applied annotation.

Usage:
  PROVIDER=<vendor> MODEL=<model> python3 hack/scripts/conformance_provider.py [--record=<path>]

Optional environment: NAMESPACE (default tide-conformance-fixture, the TIDE
release and watched namespace), IMAGE (the worker image pinned on the
Project), TIMEOUT_SECS (default 1800).
"""
import argparse
import base64
import datetime
import json
import os
import pathlib
import re
import subprocess
import sys
import time

REPO = pathlib.Path(__file__).resolve().parents[2]
FIXTURE = REPO / 'test/integration/kind/testdata/conformance-fixture/project.yaml'
ROUTES = REPO / 'internal/credproxy/providers.go'
GIT_REMOTE = REPO / 'examples/projects/medium'
GIT_REMOTE_NAMESPACE = 'tide-sample-medium'
PROJECT = 'conformance-fixture-project'
FIXTURE_NAMESPACE = 'tide-conformance-fixture'
DEFAULT_IMAGE = 'ghcr.io/jsquirrelz/tide-langgraph-verifier:test'
DEFAULT_TIMEOUT = 1800
POLL_SECONDS = 10
LEGS = ('verifier-golden-verdict', 'planner-child-crd-roundtrip', 'executor-smoke')
VERDICTS = ('APPROVED', 'REPAIRABLE', 'BLOCKED')
# Each instructed file and the declaration its content must carry.
OUTPUTS = {'conform.go': 'func Conform(name string) string', 'salute.go': 'func Salute(name string) string'}
# Fail-closed results: once one shows, the Project cannot be accepted without an operator.
FAIL_CLOSED = ('TaskIntegrationRecheckExhausted', 'VerificationLoopExhausted', 'TaskExecutorUnknown', 'TaskCheckUnknown',
               'StagePlannerUnknown', 'StageOutcomeUnknown', 'StageOutcomeFailed', 'StageRepairExhausted')
AUTHORED = re.compile(r'tide: task ([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}) authored')
UID = re.compile(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}')
SAFE = {'provider': re.compile(r'[a-z][a-z0-9-]{0,62}'), 'model': re.compile(r'[A-Za-z0-9][A-Za-z0-9._:/@-]{0,252}'),
        'image': re.compile(r'[A-Za-z0-9][A-Za-z0-9._:/@-]{0,511}'), 'namespace': re.compile(r'[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'),
        'branch': re.compile(r'[A-Za-z0-9][A-Za-z0-9._/-]{0,254}')}
# Reads the run branch from the manager's view of the Projects volume. Arguments: Project UID, branch, files.
REPO_SCRIPT = r'''set -eu
git_dir="/workspaces/$1/workspace/repo.git"
branch="$2"
shift 2
g() { git -c safe.directory='*' --git-dir="$git_dir" "$@"; }
tip=$(g rev-parse --verify "refs/heads/$branch^{commit}")
echo "@@tip $tip"
for f in "$@"; do
  echo "@@file $f"
  g show "$tip:$f" 2>/dev/null || true
  echo "@@end"
done
echo "@@log"
g log --format=%s "$tip"
'''


class Refusal(Exception):
    """A precondition failed before any provider spend."""


# ----------------------------------------------------------------- offline

def key_variables(source):
    """Provider name -> API key variable, from the credproxy route table."""
    routes = {}
    for body in re.findall(r'providerRoute\{(.*?)\n\}', source, re.S):
        prefix = re.search(r'Prefix:\s*"/([a-z0-9-]+)"', body)
        key = re.search(r'KeyEnvVar:\s*"([A-Z][A-Z0-9_]*)"', body)
        if prefix and key:
            routes[prefix.group(1)] = key.group(1)
    return routes


def require(kind, value):
    if not SAFE[kind].fullmatch(value or ''):
        raise Refusal(f'{kind} {value!r} is missing or malformed')
    return value


def configure(env, home, routes_source, fixture_text):
    """Every offline precondition. Returns the run configuration without the key."""
    provider, model = env.get('PROVIDER', ''), env.get('MODEL', '')
    if not provider or not model:
        raise Refusal('PROVIDER and MODEL are both required; no model is baked in '
                      '(e.g. PROVIDER=anthropic MODEL=claude-haiku-4-5)')
    require('provider', provider)
    require('model', model)
    routes = key_variables(routes_source)
    if provider not in routes:
        raise Refusal(f'provider {provider!r} has no credproxy route (known: {", ".join(sorted(routes)) or "none"})')
    timeout = env.get('TIMEOUT_SECS', str(DEFAULT_TIMEOUT))
    if not timeout.isdigit() or int(timeout) < 60:
        raise Refusal('TIMEOUT_SECS must be an integer of at least 60')
    if not re.search(r'^\s+absoluteCapCents:\s*[1-9][0-9]*\s*$', fixture_text, re.M):
        raise Refusal(f'{FIXTURE} carries no budget.absoluteCapCents; refusing an uncapped live run')
    key_file = pathlib.Path(home) / '.tide' / f'{provider}.key'
    if not key_file.is_file() or not key_file.read_text().strip():
        raise Refusal(f'{key_file} is missing or empty; place the real {provider} API key there, outside the repository')
    return dict(provider=provider, model=model, key_variable=routes[provider], key_file=key_file,
                namespace=require('namespace', env.get('NAMESPACE', FIXTURE_NAMESPACE)),
                image=require('image', env.get('IMAGE', DEFAULT_IMAGE)), timeout=int(timeout),
                secret=f'tide-secrets-{provider}')


def render_project(template, config):
    text = template
    for placeholder, value in (('__VENDOR__', config['provider']), ('__MODEL__', config['model']),
                               ('__SECRET_NAME__', config['secret']), ('__IMAGE__', config['image'])):
        text = text.replace(placeholder, value)
    text = re.sub(r'^(  namespace:) .*$', lambda m: m.group(1) + ' ' + config['namespace'], text, count=1, flags=re.M)
    if re.search(r'__[A-Z_]+__', text):
        raise Refusal('fixture keeps an unsubstituted placeholder')
    return text


def secret_manifest(config, key):
    """The provider Secret. GIT_PAT is empty: the fixture remote is anonymous."""
    data = {config['key_variable']: key, 'GIT_PAT': ''}
    return json.dumps(dict(apiVersion='v1', kind='Secret', type='Opaque',
                           metadata=dict(name=config['secret'], namespace=config['namespace']),
                           data={k: base64.b64encode(v.encode()).decode() for k, v in data.items()}))


# ------------------------------------------------------------ observations

def condition(value, kind):
    return next((c for c in (value or {}).get('status', {}).get('conditions', []) if c.get('type') == kind), {})


def project_accepted(project):
    c = condition(project, 'StageReady')
    return (c.get('status'), c.get('reason')) == ('True', 'StageProjectAccepted')


def belongs(value, uid):
    return ((value.get('spec') or {}).get('projectRef') or {}).get('uid') == uid


def root_stage(snapshot):
    uid = snapshot['project']['metadata']['uid']
    roots = [s for s in snapshot['stages'] if belongs(s, uid) and s['spec'].get('parentRef', {}).get('kind') == 'Project']
    return roots[0] if len(roots) == 1 else None


def tasks(snapshot):
    uid = snapshot['project']['metadata']['uid']
    return [t for t in snapshot['tasks'] if belongs(t, uid)]


def fail_closed(snapshot):
    """The first fail-closed condition on the Project, one of its Stages or Tasks."""
    uid = snapshot['project']['metadata']['uid']
    owned = [snapshot['project']] + [v for v in snapshot['stages'] + snapshot['tasks'] if belongs(v, uid)]
    for value in owned:
        for c in value.get('status', {}).get('conditions', []):
            if c.get('reason') in FAIL_CLOSED:
                return f"{value.get('kind', '')}/{value['metadata']['name']} {c['type']}={c.get('status')} {c['reason']}"
    return None


def settled(snapshot):
    """Why the wait can end, or None while the Project can still move."""
    project = snapshot['project']
    if project_accepted(project):
        return 'accepted'
    if project.get('status', {}).get('phase') == 'BudgetExceeded':
        return 'budget exceeded'
    return fail_closed(snapshot)


def progress(snapshot):
    ready = condition(snapshot['project'], 'StageReady')
    root = root_stage(snapshot) or {}
    rs = root.get('status', {})
    states = [f"{t['metadata']['name']}:{(t.get('status', {}).get('stageExecution') or {}).get('state', '-')}"
              f"/{(t.get('status', {}).get('stageCheckExecution') or {}).get('state', '-')}" for t in tasks(snapshot)]
    return (f"project={ready.get('reason', '-')} planner={(rs.get('plannerExecution') or {}).get('state', '-')} "
            f"outcome={(rs.get('verificationExecution') or {}).get('state', '-')} tasks=[{' '.join(states)}]")


def verifier_leg(snapshot):
    root = root_stage(snapshot)
    checks = [(t['metadata']['name'], t['status']['stageCheckExecution']) for t in tasks(snapshot)
              if t.get('status', {}).get('stageCheckExecution')]
    if not checks:
        return 'FAIL', 'no independent Task check ran'
    bad = [f'{name}={e.get("state")}' for name, e in checks if e.get('state') != 'Completed' or not e.get('output')]
    if bad:
        return 'FAIL', f'Task check without a retained verdict: {", ".join(bad)}'
    outcome = ((root or {}).get('status') or {}).get('verificationExecution') or {}
    decision = ((((root or {}).get('status') or {}).get('loopStatus') or {}).get('lastEvaluation') or {}).get('decision')
    if outcome.get('state') != 'Completed' or decision not in VERDICTS:
        return 'FAIL', (f'root Stage outcome state={outcome.get("state", "<none>")} decision={decision or "<none>"}; '
                        f'{len(checks)} Task check(s) Completed')
    return 'PASS', (f'{len(checks)} Task check(s) Completed with a retained bounded verdict; root Stage '
                    f'{root["metadata"]["name"]} outcome {outcome.get("id", "")} published "{decision}"')


def planner_leg(snapshot):
    root = root_stage(snapshot)
    if root is None:
        return 'FAIL', 'no single root Stage was admitted for the Project'
    status = root.get('status', {})
    planner = status.get('plannerExecution') or {}
    admitted = status.get('admittedRevision') or {}
    if planner.get('state') != 'Completed' or not planner.get('output'):
        return 'FAIL', f'root Stage planner state={planner.get("state", "<none>")} without a retained proposal'
    if not admitted.get('seal'):
        return 'FAIL', 'root Stage proposal was never admitted (no sealed revision)'
    revision = (admitted.get('key') or {}).get('revision')
    children = [t for t in tasks(snapshot) if (t['spec'].get('stageRef') or {}).get('uid') == root['metadata']['uid']
                and t['spec']['stageRef'].get('revision') == revision]
    if not children:
        return 'FAIL', f'root Stage revision {revision} admitted no child Task'
    return 'PASS', (f'{len(children)} child Task(s) materialized under root Stage {root["metadata"]["name"]} revision '
                    f'{revision} from planner {planner.get("id", "")}')


def parse_repository(text):
    """The run-branch view REPO_SCRIPT prints."""
    view, current, lines, log = dict(tip='', files={}, subjects=[]), None, [], False
    for line in text.splitlines():
        if log:
            view['subjects'].append(line)
        elif line.startswith('@@tip '):
            view['tip'] = line[6:].strip()
        elif line.startswith('@@file '):
            current, lines = line[7:], []
        elif line == '@@end' and current is not None:
            view['files'][current] = '\n'.join(lines)
            current = None
        elif line == '@@log':
            log = True
        elif current is not None:
            lines.append(line)
    return view


def executor_leg(snapshot, view, branch):
    if not branch:
        return 'FAIL', 'the Project recorded no run branch'
    if view is None or not view.get('tip'):
        return 'FAIL', f'run branch {branch} could not be read from the Project repository'
    missing = [f for f, declaration in OUTPUTS.items() if declaration not in view['files'].get(f, '')]
    owned = {t['metadata']['uid'] for t in tasks(snapshot)}
    authors = {m.group(1) for s in view['subjects'] for m in [AUTHORED.fullmatch(s.strip())] if m and m.group(1) in owned}
    if missing or len(authors) < 2:
        return 'FAIL', (f'run branch {branch} at {view["tip"][:12]} lacks {", ".join(missing) or "nothing"}; '
                        f'{len(authors)} Task-authored commit(s) from this Project')
    return 'PASS', (f'run branch {branch} at {view["tip"][:12]} carries {" + ".join(OUTPUTS)} with their functions, '
                    f'with {len(authors)} Task-authored commits from this Project as ancestors')


def record(config, cluster, results, date):
    lines = [f'# Conformance record: {config["provider"]}', '', f'vendor: {config["provider"]}', f'model: {config["model"]}',
             f'date: {date}', f'cluster: {cluster}', 'topology: stages']
    for leg in LEGS:
        result, detail = results[leg]
        lines += ['', f'LEG: {leg}', f'RESULT: {result}', f'EVIDENCE: {detail}']
    return '\n'.join(lines) + '\n'


# ----------------------------------------------------------------- cluster

class Kubectl:
    def __init__(self, run=subprocess.run):
        self._run = run

    def __call__(self, *args, stdin=None, check=True):
        try:
            p = self._run(['kubectl', *args], input=stdin.encode() if stdin is not None else None, capture_output=True)
        except FileNotFoundError as error:
            raise RuntimeError('kubectl is not on PATH') from error
        if check and p.returncode != 0:
            raise RuntimeError(f'kubectl {" ".join(args[:3])} failed ({p.returncode}): {p.stderr.decode(errors="replace")[-400:]}')
        return p.stdout.decode(errors='replace')

    def json(self, *args):
        return json.loads(self(*args, '-o', 'json'))


def manager(kube, namespace):
    """The one manager Deployment in the namespace; it must watch that namespace."""
    found = kube.json('get', 'deployment', '-n', namespace, '-l', 'control-plane=controller-manager')['items']
    if len(found) != 1:
        raise Refusal(f'expected one TIDE manager Deployment in {namespace}, found {len(found)}; install the chart there '
                      '(see the fixture README)')
    container = next((c for c in found[0]['spec']['template']['spec']['containers'] if c['name'] == 'manager'), {})
    watched = next((e.get('value') for e in container.get('env', []) if e.get('name') == 'WATCH_NAMESPACE'), None)
    if watched != namespace:
        raise Refusal(f'the manager in {namespace} watches {watched!r}; the Stage runtime needs it to watch {namespace}')
    return found[0]['metadata']['name']


def preflight(kube, config):
    ns = config['namespace']
    if not kube('cluster-info', check=False).strip():
        raise Refusal('kubectl reaches no cluster')
    deployment = manager(kube, ns)
    for kind, name in (('secret', 'tide-signing-key'), ('pvc', 'tide-projects')):
        if not kube('get', kind, name, '-n', ns, '--ignore-not-found', '-o', 'name').strip():
            raise Refusal(f'{kind}/{name} is absent from {ns}; the chart install did not complete')
    if kube('get', 'project', PROJECT, '-n', ns, '--ignore-not-found', '-o', 'name').strip():
        raise Refusal(f'project/{PROJECT} already exists in {ns}; delete it so this run records only its own evidence')
    return deployment


def git_remote(kube):
    for name in ('namespace.yaml', 'demo-remote-pvc.yaml', 'demo-remote-init-job.yaml'):
        kube('apply', '-f', str(GIT_REMOTE / name))
    kube('wait', '--for=condition=Complete', 'job/demo-remote-init', '-n', GIT_REMOTE_NAMESPACE, '--timeout=2m', check=False)
    kube('apply', '-f', str(GIT_REMOTE / 'git-http-server-deployment.yaml'))
    kube('wait', '--for=condition=Available', 'deployment/git-http-server', '-n', GIT_REMOTE_NAMESPACE, '--timeout=2m')


def snapshot(kube, namespace):
    return dict(project=kube.json('get', 'project', PROJECT, '-n', namespace),
                stages=kube.json('get', 'stages', '-n', namespace)['items'],
                tasks=kube.json('get', 'tasks', '-n', namespace)['items'])


def repository(kube, namespace, deployment, project_uid, branch, out=print):
    if not UID.fullmatch(project_uid or '') or not SAFE['branch'].fullmatch(branch or '') or '..' in branch:
        return None
    try:
        return parse_repository(kube('exec', '-n', namespace, f'deployment/{deployment}', '-c', 'manager', '--',
                                     'sh', '-c', REPO_SCRIPT, 'sh', project_uid, branch, *OUTPUTS))
    except RuntimeError as error:
        out(f'  run branch read failed: {error}')
        return None


def run(config, key, kube, out=print, clock=time.monotonic, sleep=time.sleep):
    ns = config['namespace']
    out(f'conformance-provider: PROVIDER={config["provider"]} MODEL={config["model"]} NAMESPACE={ns} IMAGE={config["image"]}')
    deployment = preflight(kube, config)
    out('applying the examples/projects/medium git remote...')
    git_remote(kube)
    out(f'creating Secret/{config["secret"]} from {config["key_file"]}...')
    kube('delete', 'secret', config['secret'], '-n', ns, '--ignore-not-found')
    kube('create', '-f', '-', stdin=secret_manifest(config, key))
    out('applying the Stage Project...')
    kube('apply', '-f', '-', stdin=render_project(FIXTURE.read_text(), config))
    deadline, ended = clock() + config['timeout'], None
    snap = snapshot(kube, ns)
    while True:
        ended = settled(snap)
        out(f'  [{max(0, int(deadline - clock()))}s left] {progress(snap)}')
        if ended or clock() >= deadline:
            break
        sleep(POLL_SECONDS)
        try:
            snap = snapshot(kube, ns)
        except RuntimeError as error:
            out(f'  snapshot read failed; keeping the last one: {error}')
    out(f'wait ended: {ended or "timeout"}')
    branch = snap['project'].get('status', {}).get('git', {}).get('branchName', '')
    view = repository(kube, ns, deployment, snap['project']['metadata']['uid'], branch, out)
    return {LEGS[0]: verifier_leg(snap), LEGS[1]: planner_leg(snap), LEGS[2]: executor_leg(snap, view, branch)}


def main(argv=None, env=None, home=None, kube=None, out=print, clock=time.monotonic, sleep=time.sleep, today=None):
    parser = argparse.ArgumentParser(description='Live provider conformance through the Stage runtime.')
    parser.add_argument('--record', help='write the conformance record to this path')
    args = parser.parse_args(argv)
    env = os.environ if env is None else env
    try:
        config = configure(env, home or pathlib.Path.home(), ROUTES.read_text(), FIXTURE.read_text())
        key = config['key_file'].read_text().strip()
        kube = kube or Kubectl()
        results = run(config, key, kube, out=out, clock=clock, sleep=sleep)
    except (Refusal, RuntimeError) as error:
        out(f'ERROR: {error}')
        return 1
    out('')
    for leg in LEGS:
        out(f'LEG {leg}: {results[leg][0]} ({results[leg][1]})')
    if args.record:
        cluster = kube('config', 'current-context', check=False).strip() or 'unknown'
        date = today or datetime.datetime.now(datetime.timezone.utc).date().isoformat()
        path = pathlib.Path(args.record)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(record(config, cluster, results, date))
        out(f'record written to {path}')
    return 0 if all(results[leg][0] == 'PASS' for leg in LEGS) else 1


if __name__ == '__main__':
    sys.exit(main())
