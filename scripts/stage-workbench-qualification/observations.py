#!/usr/bin/env python3
"""Expected-state observations for the workbench drivers, read from controller state.

Each capture subcommand reads one namespace through kubectl and writes the JSON
one browser driver takes as --observations. Every read is a GET. The only writes
are replace and retire, which create, delete and recreate one Project that
this producer labels as its own, always behind a UID precondition. A fact that
is missing, ambiguous or not covered by the tracker's history refuses the
capture with exit status 1; nothing is guessed. See README.md.
"""
import argparse
import datetime
import hashlib
import json
import pathlib
import re
import secrets
import signal
import subprocess
import time

TIDE = 'tideproject.k8s'
API = TIDE + '/v1alpha3'
SNAPSHOT = ','.join(f'{kind}.{TIDE}' for kind in ('projects', 'stages', 'tasks', 'milestones', 'phases', 'plans')) + ',jobs.batch,pods'
KINDS = ('Project', 'Stage', 'Task', 'Milestone', 'Phase', 'Plan', 'Job', 'Pod')
# The dispatch inventory lists only these Job roles (cmd/dashboard/api/dispatches.go).
ROLES = ('planner', 'executor', 'verifier', 'reporter', 'reducer')
AGENT = 'subagent'
OBSERVER = 'tide-qualification-observer'
# Each paid slot and the roles its retained receipt carries: the inventory role
# (internal/stage/settled_dispatch.go) and the attribution role (stage_budget.go).
SLOTS = {'Stage': {'plannerExecution': ('planner', 'planner'), 'verificationExecution': ('verifier', 'outcome')},
         'Task': {'stageExecution': ('executor', 'executor'), 'stageCheckExecution': ('verifier', 'taskCheck')}}
LOG_TAIL = 200
# A finished dispatch Job lives for its 600 second TTL or longer, so samples at
# most this far apart see every Job at least once.
MAX_GAP = 300
EVENT_CAP = 500
TERMINAL = ('Succeeded', 'Failed')
TASK_HANDOFF = 'Stage revision approval applies to a Stage, not a Project or Task.'
DNS_LABEL = r'[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?'


class Failure(Exception):
    """A capture that cannot be made exactly. Nothing is written."""


class Replaced(Failure):
    """The namespace now has another UID; its history ends here."""


# ------------------------------------------------------------------ reading

def run(argv, input_bytes=None):
    try:
        p = subprocess.run(argv, input=input_bytes, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=90)
    except subprocess.TimeoutExpired:
        return 124, b'', b'timed out'
    return p.returncode, p.stdout, p.stderr


class Kube:
    """One explicit cluster identity and namespace. Nothing falls back to ambient state."""

    def __init__(self, kubeconfig, context, namespace, runner=run):
        if not kubeconfig or not pathlib.Path(kubeconfig).is_absolute():
            raise Failure('--kubeconfig must be an absolute path')
        if not context:
            raise Failure('--context is required')
        if not re.fullmatch(DNS_LABEL, namespace or ''):
            raise Failure('--namespace must be a DNS label')
        self.kubeconfig, self.context, self.namespace, self.runner = str(kubeconfig), context, namespace, runner

    def kubectl(self, *args, input_bytes=None):
        argv = ['kubectl', '--kubeconfig', self.kubeconfig, '--context', self.context, '--request-timeout=25s', *args]
        code, out, err = self.runner(argv, input_bytes)
        if code:
            tail = (err or out or b'').decode(errors='replace').strip().splitlines()
            raise Failure(f'kubectl {args[0]} exit {code}: {tail[-1][:300] if tail else "no output"}')
        return out

    def get(self, *args):
        data = self.kubectl('get', *args, '--ignore-not-found', '-o', 'json')
        return json.loads(data) if data.strip() else None

    def namespace_uid(self):
        value = self.get('namespace', self.namespace)
        return value and value['metadata']['uid']

    def snapshot(self):
        """One consistent list of every kind the dashboard reads for membership and inventory."""
        items = json.loads(self.kubectl('get', SNAPSHOT, '-n', self.namespace, '-o', 'json'))['items']
        result = {kind: [] for kind in KINDS}
        for value in items:
            if value.get('kind') in result:
                result[value['kind']].append(value)
        return result

    def events(self):
        return json.loads(self.kubectl('get', 'events', '-n', self.namespace, '-o', 'json'))['items']

    def logs(self, pod, container):
        """The exact tail the dispatch-log handler opens: timestamps, last 200 lines."""
        data = self.kubectl('logs', '-n', self.namespace, pod, '-c', container, '--timestamps', f'--tail={LOG_TAIL}')
        lines = data.decode('utf-8', errors='replace').split('\n')
        return lines[:-1] if lines and lines[-1] == '' else lines


def meta(value):
    return value.get('metadata', {})


def uid_of(value):
    return meta(value).get('uid', '')


def labels(value):
    return meta(value).get('labels') or {}


def seconds(text):
    return datetime.datetime.fromisoformat(text.replace('Z', '+00:00')).timestamp()


def stamp(at):
    return datetime.datetime.fromtimestamp(at, datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')


def ref(member):
    return dict(kind=member['kind'], name=member['name'], uid=member['uid'])


def controller(value):
    return next((r for r in meta(value).get('ownerReferences') or [] if r.get('controller')), None)


def lineage(value, project_uid, kind, name, uid):
    """matchesReadLineage: explicit anchors that contradict the resolved parent exclude the object."""
    anchor = labels(value).get(TIDE + '/project-uid', '')
    if project_uid and anchor and anchor != project_uid:
        return False
    for r in meta(value).get('ownerReferences') or []:
        if r.get('kind') == kind or r.get('controller'):
            if r.get('kind') != kind or r.get('name') != name or (uid and r.get('uid') != uid):
                return False
    return True


def topology(project):
    return 'stages' if project['spec'].get('topologyMode') == 'stages' else 'legacy'


def find_project(snapshot, name):
    found = [p for p in snapshot['Project'] if meta(p).get('name') == name]
    if len(found) != 1 or not uid_of(found[0]):
        raise Failure(f'Project {name} is absent or lacks a UID')
    if meta(found[0]).get('deletionTimestamp'):
        raise Failure(f'Project {name} is terminating')
    return found[0]


def member(kind, value, parent):
    return dict(kind=kind, name=meta(value)['name'], uid=uid_of(value), parent=parent, value=value,
                activity=labels(value).get(TIDE + '/tidepool-role', ''),
                rung=value.get('spec', {}).get('rung', '') if kind == 'Task' else '')


def members(snapshot, project):
    """Scope membership exactly as the dashboard resolves it (dispatches.go, stage_scopes.go)."""
    uid, name, namespace = uid_of(project), meta(project)['name'], meta(project)['namespace']
    result = {uid: dict(kind='Project', name=name, uid=uid, parent='', value=project, activity='', rung='')}
    if topology(project) == 'stages':
        children = {}

        def add(value, kind, root, parent):
            if not root or (root.get('kind'), root.get('name'), root.get('uid')) != ('Project', name, uid) \
                    or not uid_of(value) or meta(value).get('namespace') != namespace:
                return
            r = controller(value)
            if not r or (r.get('kind'), r.get('name'), r.get('uid')) != (parent.get('kind'), parent.get('name'), parent.get('uid')) \
                    or not lineage(value, uid, parent.get('kind'), parent.get('name'), parent.get('uid')):
                return
            children.setdefault(parent.get('uid'), []).append((kind, value, parent))
        for value in snapshot['Stage']:
            parent = value['spec'].get('parentRef') or {}
            if parent.get('kind') in ('Project', 'Stage'):
                add(value, 'Stage', value['spec'].get('projectRef'), parent)
        for value in snapshot['Task']:
            stage = value['spec'].get('stageRef')
            if stage and value['spec'].get('projectRef'):
                add(value, 'Task', value['spec']['projectRef'], dict(kind='Stage', name=stage.get('name'), uid=stage.get('uid')))
        queue = [uid]
        for key in queue:
            parent = result[key]
            for kind, value, declared in children.get(parent['uid'], []):
                if uid_of(value) in result or declared.get('kind') != parent['kind'] or declared.get('name') != parent['name']:
                    continue
                result[uid_of(value)] = member(kind, value, parent['uid'])
                queue.append(uid_of(value))
        return result
    objects, parents = [], {name: uid}
    for kind, parent_kind, field in (('Milestone', 'Project', 'projectRef'), ('Phase', 'Milestone', 'milestoneRef'),
                                     ('Plan', 'Phase', 'phaseRef'), ('Task', 'Plan', 'planRef')):
        following = {}
        for value in snapshot[kind]:
            if kind == 'Task' and value['spec'].get('stageRef'):
                continue
            objects.append((kind, value))
            parent_name = value['spec'].get(field)
            parent_uid = parents.get(parent_name)
            if parent_uid is None or not uid_of(value) or not lineage(value, uid, parent_kind, parent_name, parent_uid):
                continue
            result[uid_of(value)] = member(kind, value, parent_uid)
            following[meta(value)['name']] = uid_of(value)
        parents = following
    # Controller links add strategy hosts and seed or candidate Tasks.
    owned = {}
    for kind, value in objects:
        r = controller(value)
        if r and uid_of(value):
            owned.setdefault(r.get('uid'), []).append((kind, value))
    queue = list(result)
    for key in queue:
        parent = result[key]
        for kind, value in owned.get(parent['uid'], []):
            if uid_of(value) in result or not lineage(value, uid, parent['kind'], parent['name'], parent['uid']):
                continue
            result[uid_of(value)] = member(kind, value, parent['uid'])
            queue.append(uid_of(value))
    return result


def pod_view(pod):
    spec = pod.get('spec', {})
    return dict(name=meta(pod)['name'], uid=uid_of(pod), phase=pod.get('status', {}).get('phase', ''),
                containers=[c['name'] for c in spec.get('initContainers') or []] + [c['name'] for c in spec.get('containers') or []])


def live_rows(snapshot, project, scope):
    """Current Jobs as the inventory lists them, before the retained-receipt overlay."""
    pods = {}
    for pod in snapshot['Pod']:
        r = controller(pod)
        if r and r.get('kind') == 'Job':
            pods.setdefault(r.get('uid'), []).append(pod)
    rows, seen = [], set()
    for job in snapshot['Job']:
        uid, r = uid_of(job), controller(job)
        if not uid or uid in seen or not r:
            continue
        owner = scope.get(r.get('uid'))
        if not owner or owner['name'] != r.get('name') or owner['kind'] != r.get('kind') \
                or not lineage(job, uid_of(project), owner['kind'], owner['name'], owner['uid']):
            continue
        role = labels(job).get(TIDE + '/role', '')
        if role not in ROLES:
            continue
        job_role = role
        if role == 'executor' and owner['rung'] not in ('', 'task'):
            role = 'planner'
        if job_role == 'executor' and owner['activity'] == 'reduce':
            role = 'reducer'
        attempt = labels(job).get(TIDE + '/attempt', '')
        seen.add(uid)
        rows.append(dict(job=job, owner=owner, role=role, jobRole=job_role,
                         attempt=int(attempt) if attempt.isdigit() else None,
                         pods=sorted(pods.get(uid, []), key=lambda p: meta(p)['name'])))
    return sorted(rows, key=lambda row: meta(row['job'])['name'])


# ------------------------------------------------------------------ tracking

def new_track(namespace, now):
    return dict(namespace=namespace, namespaceUID=None, startedAt=now, firstSampleAt=None, lastSampleAt=None,
                samples=0, failures=0, maxGapSeconds=0, stoppedAt=None, projects={}, jobs={}, pods={}, executions={})


def observe(track, snapshot, now):
    """Fold one snapshot into the history. Settled receipts never change once seen."""
    if track['lastSampleAt'] is not None:
        track['maxGapSeconds'] = max(track['maxGapSeconds'], now - track['lastSampleAt'])
    else:
        track['firstSampleAt'] = now
    track['lastSampleAt'] = now
    track['samples'] += 1
    for project in snapshot['Project']:
        track['projects'].setdefault(uid_of(project), dict(name=meta(project)['name'], createdAt=meta(project).get('creationTimestamp', '')))
    for job in snapshot['Job']:
        r = controller(job) or {}
        record = track['jobs'].setdefault(uid_of(job), dict(firstSeen=now))
        record.update(name=meta(job)['name'], lastSeen=now, controller={k: r.get(k, '') for k in ('kind', 'name', 'uid')},
                      role=labels(job).get(TIDE + '/role', ''), ownerReferences=meta(job).get('ownerReferences') or [],
                      projectUID=labels(job).get(TIDE + '/project-uid', ''))
    for pod in snapshot['Pod']:
        r = controller(pod) or {}
        record = track['pods'].setdefault(uid_of(pod), dict(firstSeen=now))
        record.update(pod_view(pod), lastSeen=now, job={k: r.get(k, '') for k in ('kind', 'name', 'uid')})
    for kind, slots in SLOTS.items():
        for value in snapshot[kind]:
            for slot in slots:
                e = value.get('status', {}).get(slot)
                if not e or not e.get('id'):
                    continue
                owner = dict(kind=kind, name=meta(value)['name'], uid=uid_of(value))
                record = track['executions'].setdefault(e['id'], dict(slot=slot, owner=owner, firstSeen=now, conflict=False))
                if record['slot'] != slot or record['owner'] != owner:
                    record['conflict'] = True
                if record.get('settled'):
                    if not e.get('settled') or e.get('settledCostCents') != record['settledCostCents'] or e.get('jobUID', '') != record['jobUID']:
                        record['conflict'] = True
                    continue
                record.update(lastSeen=now, ownerUID=e.get('ownerUID', ''), jobUID=e.get('jobUID', ''), jobName=e.get('jobName', ''),
                              attempt=e.get('attempt'), state=e.get('state', ''), settled=bool(e.get('settled')),
                              settledCostCents=e.get('settledCostCents'),
                              reservedCents=(e.get('reservation') or {}).get('cents'))


def write_json(path, value):
    path = pathlib.Path(path)
    temporary = path.with_name(path.name + '.tmp')
    temporary.write_text(json.dumps(value, indent=1) + '\n')
    temporary.replace(path)


def load_track(state):
    path = pathlib.Path(state) / 'track.json'
    if not path.exists():
        raise Failure('no tracker history: start "track" before the Projects it describes')
    return json.loads(path.read_text())


def tracked(kube, args, clock=time.time, sleep=time.sleep):
    """Sample the namespace until told to stop, keeping one history file current."""
    state = pathlib.Path(args.state)
    state.mkdir(parents=True, exist_ok=True)
    path, stop = state / 'track.json', state / 'stop'
    track = json.loads(path.read_text()) if path.exists() else new_track(kube.namespace, clock())
    if track['namespace'] != kube.namespace:
        raise Failure('tracker history belongs to another namespace')
    halted = []
    previous = {sig: signal.signal(sig, lambda *_: halted.append(True)) for sig in (signal.SIGTERM, signal.SIGINT)}
    try:
        sample(kube, track, path, stop, halted, clock() + args.seconds, args.interval, clock, sleep)
    finally:
        for sig, handler in previous.items():
            signal.signal(sig, handler)
    track['stoppedAt'] = clock()
    write_json(path, track)
    return dict(state='STOPPED', samples=track['samples'], maxGapSeconds=round(track['maxGapSeconds'], 1), failures=track['failures'])


def sample(kube, track, path, stop, halted, deadline, interval, clock, sleep):
    while not halted and not stop.exists() and clock() < deadline:
        try:
            current = kube.namespace_uid()
            if current:
                if track['namespaceUID'] not in (None, current):
                    raise Replaced('namespace was replaced')
                track['namespaceUID'] = current
                observe(track, kube.snapshot(), clock())
            elif track['namespaceUID']:
                break
        except Replaced:
            raise
        except Failure:
            track['failures'] += 1
        write_json(path, track)
        sleep(interval)


def covered(track, kube, project, now):
    """The history saw every Job and every receipt of this Project, or the capture refuses."""
    if track['namespaceUID'] != kube.namespace_uid():
        raise Failure('tracker history belongs to another namespace instance')
    if track['firstSampleAt'] is None or track['firstSampleAt'] > seconds(meta(project)['creationTimestamp']):
        raise Failure('tracker started after the Project was created; its history may be incomplete')
    gap = max(track['maxGapSeconds'], now - track['lastSampleAt'])
    if gap > MAX_GAP:
        raise Failure(f'tracker history has a {round(gap)} second gap; a Job could have come and gone unseen')


def single_strategy(project, scope):
    """Planner slot roles live only in Git for multi-candidate rounds; single planning names them."""
    layers = [(project['spec'].get('stageDefaults') or {}).get('planning') or {}]
    layers += [((m['value']['spec'].get('policy') or {}).get('planning') or {}) for m in scope.values() if m['kind'] == 'Stage']
    if any(layer.get('strategy') not in (None, 'single') for layer in layers):
        raise Failure('a planning strategy other than single names planner roles only in retained Git input')


def history(track, scope):
    """Every receipt of the current members, proved complete by contiguous attempts."""
    result, slots = [], {}
    for identity, e in track['executions'].items():
        owner = scope.get(e['owner']['uid'])
        if not owner or (owner['kind'], owner['name']) != (e['owner']['kind'], e['owner']['name']):
            continue
        if e['conflict'] or (e['ownerUID'] and e['ownerUID'] != owner['uid']) or type(e.get('attempt')) is not int:
            raise Failure(f'execution {identity} changed identity between samples')
        slots.setdefault((owner['uid'], e['slot']), []).append(e)
        result.append(dict(e, id=identity, member=owner))
    for (owner, slot), attempts in slots.items():
        numbers = sorted(e['attempt'] for e in attempts)
        if numbers != list(range(1, len(numbers) + 1)):
            raise Failure(f'{slot} of {owner} skipped an attempt between samples: {numbers}')
        if any(not e['settled'] for e in attempts if e['attempt'] != numbers[-1]):
            raise Failure(f'{slot} of {owner} was replaced before its settlement was seen')
    return sorted(result, key=lambda e: e['id'])


# ------------------------------------------------------------------ captures

def stage_members(scope, kind):
    return sorted((m for m in scope.values() if m['kind'] == kind), key=lambda m: m['name'])


def capture(kube, procedure, project, section, **extra):
    return dict(project=dict(name=meta(project)['name'], namespace=meta(project)['namespace'], uid=uid_of(project)),
                **{procedure: section}, capture=dict(procedure=procedure.upper(), at=stamp(time.time()),
                                                     namespace=kube.namespace, context=kube.context, **extra))


def ledger_path(state):
    return pathlib.Path(state) / 'created.json'


def replaced(kube, args, sleep=time.sleep, clock=time.monotonic):
    """Create a Project, delete it by UID and create it again under the same name.

    Only the object this call created is ever deleted. The ledger is written
    before each create, so a lost response cannot orphan it.
    """
    if not re.fullmatch(DNS_LABEL, args.name):
        raise Failure('--name must be a DNS label')
    path = ledger_path(args.state)
    if path.exists():
        raise Failure('this state directory already holds a replaced Project')
    manifest = json.loads(pathlib.Path(args.manifest).read_text())
    if manifest.get('apiVersion') != API or manifest.get('kind') != 'Project' or manifest.get('spec', {}).get('topologyMode') != 'stages':
        raise Failure('--manifest must be a Stage-mode tideproject.k8s/v1alpha3 Project')
    namespace_uid = kube.namespace_uid()
    if not namespace_uid:
        raise Failure('namespace is absent')
    if kube.get(f'projects.{TIDE}', args.name, '-n', kube.namespace):
        raise Failure(f'Project {args.name} already exists; the producer replaces only what it creates')
    token = secrets.token_hex(8)
    value = dict(apiVersion=API, kind='Project', spec=manifest['spec'],
                 metadata=dict(name=args.name, namespace=kube.namespace, labels={OBSERVER: token}))
    ledger = dict(namespace=kube.namespace, namespaceUID=namespace_uid, name=args.name, token=token, uids=[], phase='creating')
    pathlib.Path(args.state).mkdir(parents=True, exist_ok=True)
    write_json(path, ledger)

    def create():
        created = json.loads(kube.kubectl('create', '-f', '-', '-o', 'json', input_bytes=json.dumps(value).encode()))
        ledger['uids'].append(uid_of(created))
        write_json(path, ledger)
        return uid_of(created)
    old = create()
    if args.collect:
        ledger['collected'] = first_dispatch(kube, ledger, old, args.wait_seconds, sleep, clock)
        write_json(path, ledger)
    remove(kube, ledger, old, args.wait_seconds, sleep, clock)
    if args.collect:
        # Deleting the Project garbage-collects its Jobs and their Pods.
        deadline = clock() + args.wait_seconds
        while any(uid_of(p) == ledger['collected']['podUid'] for p in kube.snapshot()['Pod']):
            if clock() > deadline:
                raise Failure(f'Pod {ledger["collected"]["pod"]} outlived its deleted Project by {args.wait_seconds} seconds')
            sleep(2)
    ledger['phase'] = 'recreating'
    write_json(path, ledger)
    new = create()
    ledger['phase'] = 'recreated'
    write_json(path, ledger)
    return dict(state='REPLACED', name=args.name, oldUid=old, newUid=new, collected=ledger.get('collected'))


def first_dispatch(kube, ledger, uid, wait, sleep, clock):
    """The first dispatch Pod of the created Project. Current dispatch Jobs keep their
    Pods for their source's lifetime, so deleting that source is what collects one."""
    deadline = clock() + wait
    while True:
        snapshot = kube.snapshot()
        project = next((p for p in snapshot['Project'] if uid_of(p) == uid and labels(p).get(OBSERVER) == ledger['token']), None)
        if project is None:
            raise Failure('the created Project vanished before it dispatched')
        scope = members(snapshot, project)
        for row in live_rows(snapshot, project, scope):
            for pod in row['pods']:
                if AGENT in pod_view(pod)['containers']:
                    return source(row['owner'], dict(name=meta(row['job'])['name'], uid=uid_of(row['job'])), pod_view(pod))
        if clock() > deadline:
            raise Failure(f'the created Project dispatched no Pod within {wait} seconds')
        sleep(2)


def owned(kube, ledger, uid):
    """The current object at the ledger's name, only if it is exactly the one recorded."""
    current = kube.get(f'projects.{TIDE}', ledger['name'], '-n', kube.namespace)
    if current is None:
        return None
    if uid_of(current) != uid or labels(current).get(OBSERVER) != ledger['token'] or kube.namespace_uid() != ledger['namespaceUID']:
        raise Failure(f'Project {ledger["name"]} is not the object this producer created; nothing was deleted')
    return current


def remove(kube, ledger, uid, wait, sleep, clock):
    if owned(kube, ledger, uid) is None:
        raise Failure('the created Project vanished before deletion')
    options = dict(apiVersion='v1', kind='DeleteOptions', preconditions=dict(uid=uid), propagationPolicy='Background')
    kube.kubectl('delete', '--raw', f'/apis/{API}/namespaces/{kube.namespace}/projects/{ledger["name"]}', '-f', '-',
                 input_bytes=json.dumps(options).encode())
    deadline = clock() + wait
    while owned(kube, ledger, uid) is not None:
        if clock() > deadline:
            raise Failure(f'Project {ledger["name"]} ({uid}) still exists after {wait} seconds')
        sleep(2)


def retired(kube, args, sleep=time.sleep, clock=time.monotonic):
    path = ledger_path(args.state)
    if not path.exists():
        return dict(state='NOTHING CREATED')
    ledger = json.loads(path.read_text())
    if ledger['namespace'] != kube.namespace:
        raise Failure('the ledger names another namespace')
    if ledger['uids'] and owned(kube, ledger, ledger['uids'][-1]) is not None:
        remove(kube, ledger, ledger['uids'][-1], args.wait_seconds, sleep, clock)
    ledger['phase'] = 'retired'
    write_json(path, ledger)
    return dict(state='RETIRED', name=ledger['name'], uids=ledger['uids'])


def a13(kube, args):
    path = ledger_path(args.state)
    if not path.exists():
        raise Failure('no replaced Project: run "replace" first')
    ledger = json.loads(path.read_text())
    if ledger['phase'] != 'recreated' or len(ledger['uids']) != 2 or ledger['namespace'] != kube.namespace:
        raise Failure('the replaced Project was not recreated')
    snapshot = kube.snapshot()
    project = find_project(snapshot, ledger['name'])
    if uid_of(project) != ledger['uids'][1] or labels(project).get(OBSERVER) != ledger['token'] or kube.namespace_uid() != ledger['namespaceUID']:
        raise Failure('the Project under the replaced name is not the recreated object')
    if any(uid_of(p) == ledger['uids'][0] for p in snapshot['Project']):
        raise Failure('the deleted Project UID still exists')
    scope = members(snapshot, project)
    targets = []
    for m in stage_members(scope, 'Stage') + stage_members(scope, 'Task'):
        target = ref(m)
        title = m['value']['spec'].get('title') if m['kind'] == 'Stage' else None
        if title:
            target['title'] = title
        targets.append(target)
    if not any(t['kind'] == 'Stage' for t in targets) or not any(t['kind'] == 'Task' for t in targets):
        raise Failure('the replaced Project has no Stage and Task yet; capture after admission')
    return capture(kube, 'a13', project, dict(
        targets=targets, replaced=dict(kind='Project', name=ledger['name'], oldUid=ledger['uids'][0], newUid=ledger['uids'][1]),
        maxEvents=args.max_events))


def source(owner, job, pod):
    return dict(owner=ref(owner), job=job['name'], jobUid=job['uid'], pod=pod['name'], podUid=pod['uid'], container=AGENT)


def a14(kube, args):
    snapshot = kube.snapshot()
    project, other = find_project(snapshot, args.project), find_project(snapshot, args.other_project)
    if uid_of(project) == uid_of(other):
        raise Failure('A14 needs two different Projects')
    scope = members(snapshot, project)
    live = []
    for row in live_rows(snapshot, project, scope):
        if args.job and meta(row['job'])['name'] != args.job:
            continue
        for pod in row['pods']:
            running = any(c.get('name') == AGENT and (c.get('state') or {}).get('running')
                          for c in pod.get('status', {}).get('containerStatuses') or [])
            if pod.get('status', {}).get('phase') == 'Running' and running and not meta(pod).get('deletionTimestamp'):
                live.append(source(row['owner'], dict(name=meta(row['job'])['name'], uid=uid_of(row['job'])), pod_view(pod)))
    if len(live) != 1:
        raise Failure(f'{len(live)} running {AGENT} containers in {args.project}; A14 needs exactly one (use --job)')
    present = {uid_of(p) for p in snapshot['Pod']}
    if args.missing_replaced:
        # Dispatch Jobs keep their Pods for their source's lifetime
        # (internal/dispatch/podjob/jobspec.go), so a live Project rarely loses
        # one. The replaced Project's first instance lost its Pods with it.
        path = ledger_path(args.state)
        collected = json.loads(path.read_text()).get('collected') if path.exists() else None
        if not collected or collected['podUid'] in present:
            raise Failure('no collected Pod from the replaced Project: run "replace --collect" first')
        return capture(kube, 'a14', project, dict(
            otherProject=dict(name=meta(other)['name'], namespace=meta(other)['namespace'], uid=uid_of(other)),
            liveDispatch=live[0], missingPod=collected), missingPodSource='replaced Project, first instance')
    track = load_track(args.state)
    if track['namespaceUID'] != kube.namespace_uid():
        raise Failure('tracker history belongs to another namespace instance')
    gone = []
    for uid, pod in track['pods'].items():
        job = track['jobs'].get(pod['job'].get('uid', ''))
        owner = job and scope.get(job['controller']['uid'])
        if uid in present or not owner or (owner['kind'], owner['name']) != (job['controller']['kind'], job['controller']['name']) \
                or job['role'] not in ROLES or AGENT not in pod['containers']:
            continue
        gone.append((pod['lastSeen'], source(owner, dict(name=job['name'], uid=pod['job']['uid']), pod)))
    if not gone:
        raise Failure(f'no garbage-collected dispatch Pod of {args.project} has been observed yet (see --missing-replaced)')
    return capture(kube, 'a14', project, dict(
        otherProject=dict(name=meta(other)['name'], namespace=meta(other)['namespace'], uid=uid_of(other)),
        liveDispatch=live[0], missingPod=max(gone, key=lambda g: g[0])[1]), missingPodSource=args.project)


def settled_stage(kube, args, snapshot, project, scope):
    """The receipts of a quiet Stage Project, refused unless they are provably complete."""
    budget = project.get('status', {}).get('budget') or {}
    if budget.get('pendingUsage'):
        raise Failure('Project usage is pending settlement')
    track = load_track(args.state)
    covered(track, kube, project, time.time())
    single_strategy(project, scope)
    executions = history(track, scope)
    unsettled = [e['id'] for e in executions if not e['settled']]
    if unsettled:
        raise Failure('executions await settlement: ' + ', '.join(unsettled[:5]))
    if any(type(e['settledCostCents']) is not int for e in executions):
        raise Failure('a settled execution lacks its exact charge')
    total = sum(e['settledCostCents'] for e in executions)
    if total != budget.get('costSpentCents', 0) or budget.get('unknownCostDispatches', 0):
        raise Failure(f'receipts sum to {total} cents but the Project records {budget.get("costSpentCents", 0)}'
                      f' with {budget.get("unknownCostDispatches", 0)} unknown-cost dispatches')
    return executions


def a15(kube, args, clock=time.time):
    snapshot = kube.snapshot()
    project = find_project(snapshot, args.project)
    scope = members(snapshot, project)
    rows = live_rows(snapshot, project, scope)
    busy = [meta(p)['name'] for row in rows for p in row['pods'] if p.get('status', {}).get('phase') not in TERMINAL]
    if busy:
        raise Failure('logged Pods have not exited: ' + ', '.join(busy[:5]))
    executions = settled_stage(kube, args, snapshot, project, scope) if topology(project) == 'stages' else []
    by_job = {e['jobUID']: e for e in executions if e['jobUID']}
    present = {uid_of(j) for j in snapshot['Job']}
    listed = {uid_of(row['job']) for row in rows}
    dispatches = []
    for row in rows:
        job = row['job']
        d = dict(jobName=meta(job)['name'], jobUid=uid_of(job), owner=ref(row['owner']), role=row['role'], archived=False,
                 pods=[pod_view(p) for p in row['pods']])
        if row['attempt'] is not None:
            d['attempt'] = row['attempt']
        receipt = by_job.get(uid_of(job))
        if receipt:
            if receipt['jobName'] != d['jobName'] or receipt['member']['uid'] != row['owner']['uid'] or receipt['attempt'] != row['attempt'] \
                    or SLOTS[receipt['member']['kind']][receipt['slot']][0] != row['jobRole']:
                raise Failure(f'receipt {receipt["id"]} disagrees with Job {d["jobName"]}')
            d['settledCents'] = receipt['settledCostCents']
        logged = [p for p in row['pods'] if AGENT in pod_view(p)['containers']]
        if logged:
            pod = max(logged, key=lambda p: meta(p).get('creationTimestamp', ''))
            lines = kube.logs(meta(pod)['name'], AGENT)
            if lines:
                d['log'] = dict(container=AGENT, pod=meta(pod)['name'], terminal=True, lines=len(lines),
                                lineDigests=[hashlib.sha256(line.encode()).hexdigest() for line in lines])
        dispatches.append(d)
    for e in executions:
        if not e['jobUID'] or e['jobUID'] in listed:
            continue
        if e['jobUID'] in present:
            raise Failure(f'receipt {e["id"]} names a present Job the inventory does not list')
        dispatches.append(dict(jobName=e['jobName'], jobUid=e['jobUID'], owner=ref(e['member']),
                               role=SLOTS[e['member']['kind']][e['slot']][0], attempt=e['attempt'], archived=True,
                               settledCents=e['settledCostCents'], pods=[]))
    if not dispatches:
        raise Failure(f'{args.project} has no dispatches')
    dispatches.sort(key=lambda d: (d['jobName'], d['jobUid']))
    now = clock()
    expiries = [seconds(j['status']['completionTime']) + j['spec']['ttlSecondsAfterFinished'] for j in (row['job'] for row in rows)
                if j.get('spec', {}).get('ttlSecondsAfterFinished') is not None and j.get('status', {}).get('completionTime')]
    stable = min(expiries, default=None)
    if stable is not None and stable - now < args.min_window:
        raise Failure(f'a Job expires at {stamp(stable)}, inside the {args.min_window} second driver window; capture again after it')
    return capture(kube, 'a15', project, dict(
        pollCycles=args.poll_cycles, streamTimeoutMs=args.stream_timeout_ms, requiredRoles=sorted({d['role'] for d in dispatches}),
        dispatches=dispatches, eventUids=event_uids(kube.events(), snapshot, scope, rows, args.events)),
        stableUntil=stable and stamp(stable))


def event_time(event):
    series = event.get('series') or {}
    for value in (series.get('lastObservedTime'), event.get('lastTimestamp'), event.get('eventTime'), meta(event).get('creationTimestamp')):
        if value:
            return seconds(value)
    return 0


def event_uids(events, snapshot, scope, rows, limit):
    """Events the activity endpoint keeps (activity.go), newest first, within its 500-row cap."""
    targets = {uid_of(r['job']): ('Job', meta(r['job'])['name'], 'batch/v1') for r in rows}
    for pod in snapshot['Pod']:
        r = controller(pod)
        if r and r.get('kind') == 'Job' and r.get('apiVersion', 'batch/v1') in ('', 'batch/v1') \
                and targets.get(r.get('uid'), ('', ''))[:2] == ('Job', r.get('name')):
            targets[uid_of(pod)] = ('Pod', meta(pod)['name'], 'v1')
    kept = []
    for event in events:
        involved = event.get('involvedObject') or {}
        if not uid_of(event) or not involved.get('uid') or involved.get('namespace') != meta(event).get('namespace'):
            continue
        target, owner = targets.get(involved['uid']), scope.get(involved['uid'])
        if target and target == (involved.get('kind'), involved.get('name'), involved.get('apiVersion')) \
                or owner and (owner['kind'], owner['name']) == (involved.get('kind'), involved.get('name')):
            kept.append((-event_time(event), uid_of(event)))
    return [uid for _, uid in sorted(kept)[:min(limit, EVENT_CAP)]]


def valid_digest(value):
    return isinstance(value, str) and re.fullmatch('[0-9a-f]{64}', value) is not None


def same_ref(a, b):
    return {k: v for k, v in (a or {}).items() if v} == {k: v for k, v in (b or {}).items() if v}


def bindings_valid(stage, digest):
    spec = stage['spec']
    plan = spec.get('plan') or {}
    return bool(uid_of(stage)) and (spec.get('projectRef') or {}).get('kind') == 'Project' and (spec.get('projectRef') or {}).get('uid') \
        and plan.get('revision', 0) > 0 and valid_digest(plan.get('digest')) and valid_digest(digest)


def admission_matches(stage, digest):
    """internal/stage/bindings.go AdmissionMatches."""
    if not bindings_valid(stage, digest):
        return False
    plan, admitted = stage['spec']['plan'], stage.get('status', {}).get('admittedRevision') or {}
    manifest = plan.get('childrenManifest') or {}
    return bool(admitted.get('admittedAt')) and valid_digest(admitted.get('seal')) \
        and (admitted.get('key') or {}).get('revision') == plan.get('revision') and (admitted.get('key') or {}).get('planDigest') == plan.get('digest') \
        and same_ref(admitted.get('artifact'), plan.get('artifact')) and same_ref(admitted.get('manifest'), manifest) \
        and admitted.get('manifestDigest') == manifest.get('sha256') and valid_digest(admitted.get('manifestDigest')) \
        and admitted.get('effectivePolicyDigest') == digest and admitted.get('childMode', '') == plan.get('childMode', '')


def approval_matches(stage, digest):
    """internal/stage/bindings.go ApprovalMatches."""
    if not bindings_valid(stage, digest):
        return False
    plan, approval = stage['spec']['plan'], stage.get('status', {}).get('approval') or {}
    artifact = (plan.get('artifact') or {}).get('sha256')
    return bool(approval.get('approvedAt')) and bool(approval.get('actor')) \
        and approval.get('projectUID') == stage['spec']['projectRef']['uid'] and approval.get('stageUID') == uid_of(stage) \
        and (approval.get('key') or {}).get('revision') == plan.get('revision') and (approval.get('key') or {}).get('planDigest') == plan.get('digest') \
        and approval.get('artifactHash') == artifact and valid_digest(artifact) and approval.get('effectivePolicyDigest') == digest


def recorded_digest(stage):
    """The policy digest the controller sealed. The dashboard recomputes it from ancestry
    policy; the two differ only if a policy changed after admission, which then fails visibly."""
    status = stage.get('status', {})
    for record in (status.get('admittedRevision'), status.get('pendingRevision')):
        if record and valid_digest(record.get('effectivePolicyDigest')):
            return record['effectivePolicyDigest']
    return None


def shell_quote(value):
    return "'" + value.replace("'", "'\"'\"'") + "'"


def stage_handoff(project, stage):
    """cmd/dashboard/api/stage_inspector.go stageApprovalHandoff, in its order."""
    digest = recorded_digest(stage)
    plan, pending = stage['spec'].get('plan'), stage.get('status', {}).get('pendingRevision')
    if meta(project).get('deletionTimestamp') or meta(stage).get('deletionTimestamp'):
        return dict(unavailableReason='The Project or Stage is terminating.')
    if admission_matches(stage, digest):
        return dict(unavailableReason='This revision is already admitted; approval does not retry or accept work.')
    if approval_matches(stage, digest):
        return dict(unavailableReason='A matching revision approval is already recorded; admission and dispatch remain independent.')
    if not uid_of(stage) or meta(stage).get('generation', 0) < 1:
        return dict(unavailableReason='The Stage snapshot lacks immutable identity or generation.')
    if not plan or not pending:
        return dict(unavailableReason='This Stage has no pending revision to review.')
    manifest = plan.get('childrenManifest') or {}
    if (pending.get('key') or {}).get('revision') != plan.get('revision') or (pending.get('key') or {}).get('planDigest') != plan.get('digest') \
            or not same_ref(pending.get('artifact'), plan.get('artifact')) or not same_ref(pending.get('manifest'), manifest) \
            or pending.get('manifestDigest') != manifest.get('sha256') or pending.get('childMode', '') != plan.get('childMode', '') \
            or pending.get('effectivePolicyDigest') != digest or pending.get('seal') or pending.get('admittedAt') \
            or not valid_digest(plan.get('digest')) or not valid_digest((plan.get('artifact') or {}).get('sha256')) \
            or not valid_digest(pending.get('manifestDigest')):
        return dict(unavailableReason='The pending revision or policy changed, or admission is already sealed; inspect again.')
    args = ['tide', 'approve', 'stage/' + meta(stage)['name'], '--namespace', meta(stage)['namespace'], '--revision', str(plan['revision']),
            '--digest', plan['digest'], '--expected-uid', uid_of(stage), '--project-uid', uid_of(project),
            '--generation', str(meta(stage)['generation'])]
    return dict(command=' '.join(shell_quote(a) for a in args), actorRequired=True)


def revision_approval(stage):
    if not (stage.get('status', {}).get('approval')):
        return 'not recorded'
    digest = recorded_digest(stage)
    if digest is None:
        return None
    return 'matching' if approval_matches(stage, digest) else 'stale or mismatched'


ARTIFACTS = {'Stage': (('spec', 'plan', 'artifact'), ('spec', 'plan', 'childrenManifest'), ('status', 'plannerExecution', 'output'),
                       ('status', 'verificationExecution', 'input'), ('status', 'verificationExecution', 'output')),
             'Task': (('status', 'stageExecution', 'output'), ('status', 'stageCheckExecution', 'output'))}


def scope_artifacts(m):
    """Artifact references the CR itself pins. Git-only acceptance rows are not reproduced here."""
    found = {}
    for path in ARTIFACTS[m['kind']]:
        value = m['value']
        for key in path:
            value = (value or {}).get(key)
        if not value:
            continue
        row = {k: value.get(k, '') for k in ('path', 'commit', 'sha256', 'sourceUID')}
        if not all(row.values()):
            continue
        if row['sourceUID'] != m['uid']:
            raise Failure(f'{m["kind"]}/{m["name"]} pins an artifact of another scope')
        found.setdefault(row['path'], []).append(row)
    # The driver finds a file by path, so a path with two different references is ambiguous.
    return [rows[0] for _, rows in sorted(found.items()) if all(r == rows[0] for r in rows)]


def ancestors(scope, m):
    chain, key = [], m['uid'] if m['kind'] == 'Stage' else m['parent']
    while key in scope and scope[key]['kind'] == 'Stage':
        chain.append(scope[key])
        key = scope[key]['parent']
    return chain


def a16(kube, args):
    snapshot = kube.snapshot()
    project = find_project(snapshot, args.project)
    if topology(project) != 'stages':
        raise Failure('role attribution and envelopes exist only for Stage Projects')
    scope = members(snapshot, project)
    executions = settled_stage(kube, args, snapshot, project, scope)
    settled_jobs = {e['jobUID'] for e in executions}
    for job in snapshot['Job']:
        # Only paid dispatch lanes hold reservations (internal/budget/obligation.go).
        if labels(job).get(TIDE + '/project-uid') == uid_of(project) and labels(job).get(TIDE + '/level') != 'system' \
                and labels(job).get(TIDE + '/role') in ('planner', 'executor', 'verifier') and uid_of(job) not in settled_jobs and not (meta(job).get('annotations') or {}).get(TIDE + '/usage-acknowledgement'):
            raise Failure(f'Job {meta(job)["name"]} holds a reservation this producer cannot price')
    budget, spec = project.get('status', {}).get('budget') or {}, project['spec'].get('budget') or {}
    status = dict(costSpentCents=budget.get('costSpentCents', 0), unknownCostDispatches=budget.get('unknownCostDispatches', 0),
                  tokensSpent=budget.get('tokensSpent', 0), reservedCents=0, explicitCapCents=spec.get('absoluteCapCents', 0))
    executor, check = {}, {}
    for e in executions:
        if e['slot'] in ('stageExecution', 'stageCheckExecution'):
            totals = executor if e['slot'] == 'stageExecution' else check
            totals[e['member']['uid']] = totals.get(e['member']['uid'], 0) + e['settledCostCents']
    tasks, stages = stage_members(scope, 'Task'), stage_members(scope, 'Stage')
    for task in tasks:
        tally = (task['value'].get('status', {}).get('loopStatus') or {}).get('costCents', 0)
        if tally != executor.get(task['uid'], 0) + check.get(task['uid'], 0):
            raise Failure(f'Task {task["name"]} tallies {tally} cents against its receipts; the dashboard withholds envelopes')
    settled = {s['uid']: sum(executor.get(t['uid'], 0) for t in tasks if s['uid'] in {a['uid'] for a in ancestors(scope, t)}) for s in stages}
    scopes = []
    for m in stages + tasks:
        entry = ref(m)
        envelopes = []
        for s in ancestors(scope, m):
            allocation = s['value']['spec'].get('budget')
            if not allocation:
                continue
            holds = sum(1 for c in s['value'].get('status', {}).get('conditions') or [] if c.get('type') == 'BudgetExhausted'
                        and c.get('status') == 'True' and c.get('observedGeneration') == meta(s['value']).get('generation'))
            envelopes.append(dict(ref(s), allocatedCents=allocation['allocatedCents'], settledCents=settled[s['uid']], reservedCents=0,
                                  headroomCents=max(0, allocation['allocatedCents'] - settled[s['uid']]), holds=holds))
        entry['envelopes'] = envelopes
        artifacts = scope_artifacts(m)
        if artifacts:
            entry['artifacts'] = artifacts
        stage = m['value'] if m['kind'] == 'Stage' else scope.get(m['parent'], {}).get('value')
        entry['handoff'] = stage_handoff(project, m['value']) if m['kind'] == 'Stage' else dict(unavailableReason=TASK_HANDOFF)
        approval = stage and revision_approval(stage)
        if approval:
            entry['revisionApproval'] = approval
        scopes.append(entry)
    receipts = [dict(id=e['id'], role=SLOTS[e['member']['kind']][e['slot']][1], cents=e['settledCostCents']) for e in executions]
    return capture(kube, 'a16', project, dict(actor=args.actor, projectStatus=status, receipts=receipts, scopes=scopes))


def a18(kube, args):
    snapshot = kube.snapshot()
    legacy, stages = [], []
    for name in args.legacy:
        project = find_project(snapshot, name)
        if topology(project) != 'legacy':
            raise Failure(f'{name} is not a legacy Project')
        scope = members(snapshot, project)
        found = sorted((ref(m) for m in scope.values() if m['kind'] != 'Project'), key=lambda r: (r['kind'], r['name']))
        plans = [dict(name=m['name'], uid=m['uid'], tasks=sorted(t['name'] for t in scope.values() if t['kind'] == 'Task' and t['parent'] == m['uid']))
                 for m in stage_members(scope, 'Plan')]
        if not any(r['kind'] == 'Task' for r in found) or not plans:
            raise Failure(f'{name} has no legacy Plan and Task to open')
        legacy.append(dict(name=name, namespace=kube.namespace, uid=uid_of(project), scopes=found, plans=plans))
    for name in args.stage:
        project = find_project(snapshot, name)
        if topology(project) != 'stages':
            raise Failure(f'{name} is not a Stage Project')
        stages.append(dict(name=name, namespace=kube.namespace, uid=uid_of(project)))
    return capture(kube, 'a18', find_project(snapshot, args.legacy[0]), dict(legacyProjects=legacy, stageProjects=stages))


# ------------------------------------------------------------------ command

def parser():
    root = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = root.add_subparsers(dest='command', required=True)

    def command(name, help_text, out=True, state=True):
        p = commands.add_parser(name, help=help_text)
        for flag in ('--kubeconfig', '--context', '--namespace'):
            p.add_argument(flag, required=True)
        if state:
            p.add_argument('--state', required=True, help='producer directory: tracker history and the replaced-Project ledger')
        if out:
            p.add_argument('--out', required=True, help='observations file to write')
        return p
    p = command('track', 'sample the namespace until <state>/stop exists', out=False)
    p.add_argument('--interval', type=float, default=5)
    p.add_argument('--seconds', type=float, default=4 * 3600)
    p = command('replace', 'create, delete and recreate one labelled Project (A13)', out=False)
    p.add_argument('--name', required=True)
    p.add_argument('--manifest', required=True, help='a Stage-mode Project manifest; only its spec is used')
    p.add_argument('--collect', action='store_true', help='delete the first instance only after it dispatched a Pod (A14)')
    p.add_argument('--wait-seconds', type=float, default=300)
    p = command('retire', 'delete the recreated Project by UID', out=False)
    p.add_argument('--wait-seconds', type=float, default=300)
    p = command('a13', 'selection targets and the replaced Project')
    p.add_argument('--max-events', type=int, default=40)
    p = command('a14', 'a second Project, one running and one garbage-collected dispatch Pod')
    p.add_argument('--project', required=True)
    p.add_argument('--other-project', required=True)
    p.add_argument('--job', help='the dispatch Job whose Pod is running, when several are')
    p.add_argument('--missing-replaced', action='store_true', help='use the Pod collected with the replaced Project\'s first instance')
    p = command('a15', 'every dispatch, retained receipt and exited log tail')
    p.add_argument('--project', required=True)
    p.add_argument('--poll-cycles', type=int, default=4)
    p.add_argument('--stream-timeout-ms', type=int, default=30000)
    p.add_argument('--min-window', type=float, default=240, help='seconds before the next Job TTL expiry')
    p.add_argument('--events', type=int, default=50)
    p = command('a16', 'accounting, receipts by role, envelopes, artifacts and handoffs')
    p.add_argument('--project', required=True)
    p.add_argument('--actor', default='qualification-observer')
    p = command('a18', 'legacy hierarchies and Stage Projects of one release', state=False)
    p.add_argument('--legacy', action='append', required=True)
    p.add_argument('--stage', action='append', required=True)
    return root


CAPTURES = {'a13': a13, 'a14': a14, 'a15': a15, 'a16': a16, 'a18': a18}


def main(argv=None, runner=run):
    args = parser().parse_args(argv)
    try:
        kube = Kube(args.kubeconfig, args.context, args.namespace, runner)
        if args.command in CAPTURES:
            value = CAPTURES[args.command](kube, args)
            write_json(args.out, value)
            result = dict(state='WRITTEN', procedure=args.command.upper(), out=str(args.out))
        else:
            result = dict(track=tracked, replace=replaced, retire=retired)[args.command](kube, args)
    except Failure as error:
        print(json.dumps(dict(state='REFUSED', command=args.command, error=str(error))))
        return 1
    print(json.dumps(result))
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
