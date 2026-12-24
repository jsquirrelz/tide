#!/usr/bin/env python3
"""Live A03/A04/A05 qualification through the shipping chart and the `tide` CLI.

Import and the default command are inert. `execute` needs an explicit cluster
identity and refuses to run when it does not match. No model is called: every
dispatch uses the deterministic endpoint in fixture_server.py, a local variant
of the reviewed ../stage-cpu-comparison fixture. See README.md.
"""
import argparse
import base64
import hashlib
import json
import pathlib
import secrets
import signal
import sys
import time
import uuid

HERE = pathlib.Path(__file__).resolve().parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(HERE.parent / 'stage-rollback-qualification'))
import qualify as base  # noqa: E402

shared = base.shared
Failure, Unavailable = base.Failure, base.Unavailable
ROLES = base.ROLES

TOTAL_SECONDS = 5400
STEP_SECONDS = 420
# Longer than the 30 second Project requeue and the Stage retry backoff, so a
# refused write had complete opportunities to reappear. Bound to those backstops:
# --quiet-seconds shrinks every window once neither is periodic.
QUIET_SECONDS = 45
ACTOR = 'admission-qualification'
FIXTURE_SOURCE = 'admission-qualification-fixture'
FIXTURE_README = b'# CPU fixture\n'
QUOTA = 'admission-task-quota'
PLANNER_PREFIX = 'tide-stage-plan-'
STAGE_JOBS = (PLANNER_PREFIX, 'tide-stage-task-', 'tide-stage-check-', 'tide-stage-outcome-')
# The foreign object carries the Stage Task accounting finalizer from creation,
# so the Task controller has nothing to add and its metadata stays comparable.
FOREIGN_TASK_FINALIZER = 'tideproject.k8s/stage-task-accounting'

# Run order. Each procedure retires its own Projects, so any subset runs alone.
PROCEDURES = ('A04', 'A03', 'A05')
CHECKS = (
    'A04.first-child-held', 'A04.restart-after-first-child', 'A04.before-seal', 'A04.restart-before-seal',
    'A04.sealed-after-restore', 'A04.restart-after-seal', 'A04.foreign-child-refused',
    'A03.invalid-root.duplicate-key', 'A03.invalid-root.fanout', 'A03.invalid-root.manifest-bytes',
    'A03.invalid-root.self', 'A03.invalid-root.cycle', 'A03.invalid-root.unknown-key',
    'A03.limit.stages.exact', 'A03.limit.stages.over', 'A03.limit.tasks.exact', 'A03.limit.tasks.over',
    'A03.limit.edges.exact', 'A03.limit.edges.over',
    'A03.api.extra-root-child', 'A03.api.foreign-project', 'A03.api.sealed-goal',
    'A03.api.task-into-sealed-batch', 'A03.api.admitted-task-prompt',
    'A05.approve-r1', 'A05.r2-published', 'A05.stale-r1', 'A05.stale-digest', 'A05.stale-version',
    'A05.ambiguous', 'A05.held-under-stale', 'A05.exact-r2')


def child(key, goal, *deps, **policy):
    spec = dict(title=key, goal=goal)
    if deps:
        spec['executionDependencies'] = [dict(childKey=d, evidence='accepted') for d in deps]
    if policy:
        spec['policy'] = {k: dict(mode=v) for k, v in policy.items()}
    return dict(childKey=key, spec=spec)


def roots(*children):
    return dict(manifestVersion=1, childMode='stages', children=list(children))


ROOT_REFUSED = 'RootManifestRefused'
# Each invalid root batch: manifest, Project limits, the controller error that
# names it, and whether the pending intent is recorded before the refusal.
# Decoding precedes the pending record; graph validation follows it.
NEGATIVES = {
    'duplicate-key': (roots(child('a', 'A03_TASK:a'), child('a', 'A03_TASK:b')), None,
                      'invalid or duplicate manifest child key', False),
    'fanout': (roots(*(child(k, 'A03_TASK:' + k) for k in 'abc')), dict(maxChildren=2),
               'child manifest requires an array of at most 2 children', False),
    'manifest-bytes': (roots(child('a', 'A03_TASK:a')), dict(maxManifestBytes=64),
                       'manifest blob exceeds configured byte limit', False),
    'self': (roots(child('a', 'A03_TASK:a', 'a')), None, 'child cannot depend on itself', True),
    'cycle': (roots(child('a', 'A03_TASK:a', 'b'), child('b', 'A03_TASK:b', 'a')), None,
              'project dependency barrier cycle', True),
    'unknown-key': (roots(child('a', 'A03_TASK:a', 'missing')), None, 'unresolved manifest child key "missing"', True),
}
# Two contested batches per bound. Every batch is approved while admission is
# off, so both are eligible when the new manager starts. `exact` holds the
# limit that both batches reach together; `over` is one below it.
LIMITS = {
    'stages': (roots(child('x', 'A03_STAGE'), child('y', 'A03_STAGE')), 'maxActiveStages', 4, 1,
               'project active capacity exceeded: Stages 4/3,'),
    'tasks': (roots(child('x', 'A03_TASK:x'), child('y', 'A03_TASK:y')), 'maxActiveTasks', 2, 1,
              'project active capacity exceeded: Stages 2/64, Tasks 2/1'),
    'edges': (roots(child('x', 'A03_PAIR:x'), child('y', 'A03_PAIR:y'), child('z', 'A03_HOLD', 'x', 'y')),
              'maxExpandedEdges', 4, 2, 'expanded Project dependency graph exceeds configured edge limit'),
}
# The losing batch parks on its exhausted bound: a requeue with no error,
# published as the Stage's Waiting condition under this reason, never logged as a
# reconciler error. The condition follows the losing reconcile, which the
# contested window already outlasted; the wait only absorbs one status write.
LIMIT_REASONS = dict(stages='ProjectCapacityExceeded', tasks='ProjectCapacityExceeded', edges='ProjectGraphEdgeLimitExceeded')
PARKED_SECONDS = 60
# A04's squatter parks the foreign Stage the same way: its Waiting condition
# carries this reason and names the squatter's UID.
A04_FOREIGN_REASON = 'PendingChildCollision'
# Every limit Project's roots plan together, through the one fixture endpoint.
# It grants a freed slot to whichever waiter polls first, in no order, so with
# the reviewed 3 slots adm-4's stages-exact/x waited eight minutes behind later
# Projects' roots. A slot for each root keeps every wait independent of order.
ENDPOINT_SLOTS = 2 * sum(len(v[0]['children']) for v in LIMITS.values())
A04_ROOTS = roots(child('replay', 'A04_PAIR'), child('foreign', 'A04_SINGLE', approval='required'))
A05_ROOTS = roots(child('gated', 'A05_GATED'), child('sibling', 'A05_SIBLING'))


class CheckFailed(Failure):
    """A recorded check observed the wrong state. Later checks of its procedure are unobserved."""


# ---------------------------------------------------------------- pure views

def condition(value, kind):
    return base.condition(value, kind)


restarts = base.restarts


def key_of(record):
    return record and dict(revision=record['key']['revision'], planDigest=record['key']['planDigest'])


def roots_of(snapshot, project):
    uid = project['metadata']['uid']
    return {s['spec']['parentAdmission']['childKey']: s for s in snapshot['Stage']
            if s['spec']['parentRef'].get('kind') == 'Project' and s['spec']['parentRef'].get('uid') == uid}


def stage_children(snapshot, stage):
    uid = stage['metadata']['uid']
    stages = [s for s in snapshot['Stage'] if s['spec']['parentRef'].get('uid') == uid]
    tasks = [t for t in snapshot['Task'] if (t['spec'].get('stageRef') or {}).get('uid') == uid]
    return stages + tasks


def owned_jobs(snapshot, uid, prefix=''):
    return sorted(j['metadata']['uid'] for j in snapshot['Job'] if j['metadata']['name'].startswith(prefix)
                  and any(o['uid'] == uid for o in j['metadata'].get('ownerReferences', [])))


def identity(value):
    return dict(kind=value['kind'], name=value['metadata']['name'], uid=value['metadata']['uid'])


def stage_view(snapshot, stage):
    status = stage.get('status', {})
    ready = condition(stage, 'Ready')
    children = stage_children(snapshot, stage)
    planner = status.get('plannerExecution') or {}
    return dict(
        name=stage['metadata']['name'], uid=stage['metadata']['uid'], plan=stage['spec'].get('plan') and dict(
            revision=stage['spec']['plan']['revision'], digest=stage['spec']['plan']['digest']),
        pending=key_of(status.get('pendingRevision')), pendingSeal=(status.get('pendingRevision') or {}).get('seal', ''),
        admitted=key_of(status.get('admittedRevision')), seal=(status.get('admittedRevision') or {}).get('seal', ''),
        admittedAt=(status.get('admittedRevision') or {}).get('admittedAt', ''),
        approval=key_of(status.get('approval')), ready=dict(status=ready.get('status', ''), reason=ready.get('reason', '')),
        children=sorted((c['metadata']['name'], c['metadata']['uid']) for c in children),
        plannerID=planner.get('id', ''), plannerJobs=owned_jobs(snapshot, stage['metadata']['uid'], PLANNER_PREFIX),
        childJobs={c['metadata']['name']: job_roles(snapshot, c['metadata']['uid']) for c in children})


# A Task owns one executor Job and, once its executor settles, one independent check Job. Any other Job a child owns
# is grouped apart, so a duplicate of either role, or an unexpected Job, still counts against the child.
CHILD_JOB_ROLES = (('executor', 'tide-stage-task-'), ('check', 'tide-stage-check-'))


def job_roles(snapshot, uid):
    owned = {j['metadata']['uid']: j['metadata']['name'] for j in snapshot['Job']
             if any(o['uid'] == uid for o in j['metadata'].get('ownerReferences', []))}
    roles = {role: sorted(k for k, name in owned.items() if name.startswith(prefix)) for role, prefix in CHILD_JOB_ROLES}
    roles['other'] = sorted(k for k, name in owned.items() if not any(name.startswith(p) for _, p in CHILD_JOB_ROLES))
    return roles


def checks_explained(snapshot, stage):
    """Per Task: every check Job after the first is a recheck that a sibling's acceptance forced.

    Accepting a sibling moves the integration base, so a check that has not integrated yet settles and the Task is
    checked again on the new base. Jobs of one Task that overlap, or that no such acceptance separates, are duplicates.
    """
    tasks = [t for t in stage_children(snapshot, stage) if t['kind'] == 'Task']
    accepted = {t['metadata']['uid']: condition(t, 'StageReady').get('lastTransitionTime', '') for t in tasks
                if condition(t, 'StageReady').get('reason') == 'TaskAccepted'}
    result = {}
    for task in tasks:
        uid, status = task['metadata']['uid'], task.get('status', {})
        jobs = sorted((j for j in snapshot['Job'] if j['metadata']['uid'] in job_roles(snapshot, uid)['check']),
                      key=lambda j: j['metadata']['creationTimestamp'])
        current = status.get('stageCheckExecution') or {}
        explained = len(jobs) < 2 or (current.get('attempt'), current.get('jobName')) == (len(jobs), jobs[-1]['metadata']['name'])
        # The first check pins its base once the executor has finished, before its Job exists.
        pinned = (status.get('stageExecution') or {}).get('finishedAt', '')
        for before, after in zip(jobs, jobs[1:]):
            ended, created = before.get('status', {}).get('completionTime', ''), after['metadata']['creationTimestamp']
            explained = explained and bool(pinned and ended) and ended <= created and \
                any(pinned <= at <= created for sibling, at in accepted.items() if sibling != uid)
            pinned = ended
        result[task['metadata']['name']] = explained
    return result


def leaves(children, uid):
    out, stack = [], [uid]
    while stack:
        current = stack.pop()
        below = children.get(current, [])
        if below:
            stack.extend(below)
        else:
            out.append(current)
    return out


def expanded_edges(snapshot, project_uid):
    """Distinct execution edges between leaves, the same expansion the admission limit counts."""
    members = [s for s in snapshot['Stage'] if s['spec']['projectRef']['uid'] == project_uid] + \
        [t for t in snapshot['Task'] if (t['spec'].get('projectRef') or {}).get('uid') == project_uid]
    children = {}
    for value in members:
        parent = value['spec']['parentRef']['uid'] if value['kind'] == 'Stage' else value['spec']['stageRef']['uid']
        children.setdefault(parent, []).append(value['metadata']['uid'])
    seen = set()
    for value in members:
        for ref in value['spec'].get('executionDependencies') or []:
            targets = leaves(children, ref['target']['uid']) if ref['evidence'] == 'accepted' else []
            seen.update((t, o) for t in targets for o in leaves(children, value['metadata']['uid']))
    return len(seen)


def expected_task_name(project_uid, stage_uid, revision, key):
    """internal/stage pendingChildName: canonical JSON of the membership tuple."""
    digest = hashlib.sha256(json.dumps(dict(projectUID=project_uid, parentUID=stage_uid, revision=revision, childKey=key),
                                       separators=(',', ':'), sort_keys=True, ensure_ascii=False).encode()).hexdigest()
    return 'task-' + digest[:52]


def deny_status(rules, resource):
    """Remove one status subresource from every rule; drop rules left empty."""
    result = []
    for rule in rules:
        rule = dict(rule)
        if resource in rule.get('resources', []):
            rule['resources'] = [r for r in rule['resources'] if r != resource]
            if not rule['resources']:
                continue
        result.append(rule)
    return result


def material(value):
    """What a materializer could change on a foreign child: identity, spec and ownership metadata."""
    meta = value['metadata']
    return dict(uid=meta['uid'], generation=meta.get('generation'), specSHA256=shared.sha(shared.raw(value['spec'])),
                ownerReferences=meta.get('ownerReferences', []), labels=meta.get('labels', {}),
                annotations=meta.get('annotations', {}), finalizers=meta.get('finalizers', []))


# ---------------------------------------------------------------- execution

class Admission(base.Qualification):
    # No procedure reads the dashboard.
    runs_dashboard = False

    def __init__(self, target, root, processes=None, sleep=time.sleep, procedures=PROCEDURES):
        super().__init__(target, root, processes or base.Runner(), sleep)
        self.quiet_seconds = QUIET_SECONDS
        self.results, self.fixtures, self.denied = [], {}, None
        self.procedures = tuple(p for p in PROCEDURES if p in procedures)
        self.checks = selected(self.procedures)

    # -- recorded checks

    def check(self, name, asserts, observed, passed):
        if name not in self.checks or any(r['id'] == name for r in self.results):
            raise Failure('unknown or repeated check: ' + name)
        self.results.append(dict(id=name, asserts=asserts, observed=observed, result='PASS' if passed else 'FAIL'))
        self.save('RUNNING')
        if not passed:
            raise CheckFailed(name)

    def save(self, state, **fields):
        return super().save(state, checks=self.results, **fields)

    def procedure(self, label, work, projects):
        """A failing procedure leaves its unrecorded checks FAIL and the next procedure still runs."""
        try:
            work()
        except Exception as error:
            self.event('procedure-failed', procedure=label, error=f'{type(error).__name__}: {error}'[:500])
            # Before its Projects are retired and before the next procedure restarts the manager.
            self.preserve(label)
            if 'absolute operation deadline' in str(error):
                raise
        finally:
            if self.denied:
                self.rules(*self.denied)
                self.denied = None
        try:
            # Cleanup retires the last procedure's Projects and waits for their accounting itself.
            self.retire_projects(projects, wait=label != self.procedures[-1])
        except Exception as error:
            self.event('retire-failed', procedure=label, error=f'{type(error).__name__}: {error}'[:500])
            if 'absolute operation deadline' in str(error):
                raise

    def outcome(self):
        recorded = {r['id']: r['result'] for r in self.results}
        missing = [c for c in self.checks if c not in recorded]
        for name in missing:
            self.results.append(dict(id=name, asserts='', observed='not observed', result='FAIL'))
        return 'PASS' if not missing and all(v == 'PASS' for v in recorded.values()) else 'FAIL'

    # -- commands

    def tide(self, *args):
        return self.status_of(self.tide_args(*args))

    def approve(self, stage, project_uid, revision, digest, generation):
        """Status writes move a running Stage's resourceVersion; the inspected generation fences the decision."""
        return self.tide('approve', 'stage/' + stage['metadata']['name'], '--revision', str(revision), '--digest', digest,
                         '--actor', ACTOR, '--expected-uid', stage['metadata']['uid'], '--project-uid', project_uid,
                         '--generation', str(generation))

    def approve_current(self, project_name, key, revision, digest):
        """Approve the reviewed plan on a fresh snapshot. Only a changed snapshot is inspected again."""
        attempts = []
        for _ in range(3):
            s = self.snapshot()
            project = self.project(project_name, s)
            stage = roots_of(s, project)[key]
            plan = stage['spec'].get('plan') or {}
            if (plan.get('revision'), plan.get('digest')) != (revision, digest):
                raise Failure('the reviewed plan changed before approval: ' + project_name + '/' + key)
            code, output = self.approve(stage, project['metadata']['uid'], revision, digest, stage['metadata']['generation'])
            attempts.append(dict(exit=code, output=output[:300], generation=stage['metadata']['generation']))
            if code == 0 or 'Stage snapshot or Project identity changed' not in output:
                break
        return attempts[-1]['exit'], attempts[-1]['output'], attempts

    def retire_projects(self, names, wait=True):
        """Delete one procedure's Projects by UID so the next procedure starts on a quiet manager."""
        ns, removed = self.target.namespace, []
        for value in self.items('projects', '-n', ns):
            if value['metadata']['name'] in names and not value['metadata'].get('deletionTimestamp'):
                self.delete(f"/apis/{base.TIDE_API}/namespaces/{ns}/projects/{value['metadata']['name']}", value['metadata']['uid'])
                removed.append(value['metadata']['name'])
        if wait:
            self.wait('retired Projects', lambda: not [v for v in self.items('projects', '-n', ns)
                                                       if v['metadata']['name'] in names], 600)
        self.event('retired', projects=sorted(removed), awaited=wait)

    def keep_outgoing(self, pod):
        """Keep a manager Pod's log, and its previous container's, before the Pod is replaced."""
        uid = pod['metadata']['uid']
        for suffix, args in [('', ())] + ([('-previous', ('--previous',))] if restarts(pod) else []):
            try:
                self.write(f'manager-{uid}{suffix}.log', self.manager_log(pod, *args))
            except Failure as error:
                self.event('manager-log-lost', podUID=uid, previous=bool(suffix), error=str(error)[:300])

    def manager_logs(self, since):
        """The current manager's log from `since` on, its previous container's first when it restarted in place."""
        pod = self.wait('current manager', self.manager, 120)
        window = ('--since-time=' + since,)
        data = self.manager_log(pod, '--previous', *window) + b'\n' if restarts(pod) else b''
        return (data + self.manager_log(pod, *window)).decode(errors='replace').splitlines()

    def logged(self, since, *needles):
        """Manager log lines naming every needle, from the outgoing logs this run kept and the current manager.

        `since` is the creation time of the object the needles name: no earlier
        line can name it, so the live read skips a long log's older lines. On a
        single-node cluster the API server and kubelet share one clock. JSON log
        quoting is undone before matching.
        """
        kept = [line for path in sorted(self.root.glob('manager-*.log'))
                for line in path.read_bytes().decode(errors='replace').splitlines()]
        lines = (line.replace('\\"', '"') for line in kept + self.manager_logs(since))
        return [line[:600] for line in lines if all(n in line for n in needles)][:3]

    def switch(self, admission, dispatch):
        """A rollout replaces the manager Pod, so its log is kept first."""
        if self.switches not in (None, (admission, dispatch)):
            pod = self.manager()
            if pod:
                self.keep_outgoing(pod)
            else:
                self.event('manager-log-lost', podUID=None, previous=False, error='no ready manager before rollout')
        return super().switch(admission, dispatch)

    def restart(self, label):
        """Keep the outgoing Pod's log, delete the Pod by UID and wait for its replacement to be Ready."""
        old = self.wait('current manager', self.manager, 120)
        ns, name, uid = self.target.namespace, old['metadata']['name'], old['metadata']['uid']
        self.keep_outgoing(old)
        self.delete(f'/api/v1/namespaces/{ns}/pods/{name}', uid)

        def replaced():
            pod = self.manager()
            return pod if pod and pod['metadata']['uid'] != uid else None
        pod = self.wait('replacement manager ' + label, replaced, 300)
        self.event('restart', label=label, before=uid, after=pod['metadata']['uid'])
        return dict(before=uid, after=pod['metadata']['uid'])

    def quiet(self, label, observe):
        """The same observation holds for the whole quiet window."""
        first, end = observe(), self.processes.clock() + self.quiet_seconds
        while self.processes.clock() < end:
            self.processes.check()
            self.sleep(min(5, end - self.processes.clock()))
            if observe() != first:
                raise CheckFailed(label + ' changed during the quiet window')
        return first

    # -- installation

    def prepare(self):
        ns = self.target.namespace
        self.ledger['run'] = secrets.token_hex(8)
        self.save_ledger()
        namespace = self.create(dict(apiVersion='v1', kind='Namespace', metadata=dict(name=ns, labels={base.RUN_LABEL: self.ledger['run']})))
        self.ledger['namespace'] = namespace['metadata']['uid']
        self.save_ledger()
        inference, webhook = self.certificate('inference'), self.certificate(ns + '-webhook-service')
        self.ca = base64.b64encode(webhook[0]).decode()
        self.write('overlay.json', shared.raw(dict(namespace=ns, caBundle=self.ca, maxConcurrent=ENDPOINT_SLOTS)))

        def token():
            value = secrets.token_hex(32).encode()
            self.secrets.append(value)
            return value
        for name, data in {
                'tide-signing-key': {'TIDE_SIGNING_KEY': token()}, 'inference-key': {'api-key': token()},
                'inference-ca': {'ca.crt': inference[0]}, 'inference-tls': {'tls.crt': inference[0], 'tls.key': inference[1]},
                'webhook-server-cert': {'tls.crt': webhook[0], 'tls.key': webhook[1]},
                'git-fixture': {'username': b'fixture', 'password': token()}}.items():
            self.create(dict(apiVersion='v1', kind='Secret', metadata=dict(name=name, namespace=ns),
                             data={k: base64.b64encode(v).decode() for k, v in data.items()}))
        for value in fixture_resources(self.target):
            self.create(value)
        self.write('values.json', shared.raw(base.chart_values(self.target, True, True, self.runs_dashboard)))
        self.expect_cluster_objects()

    def available(self):
        for name in ('repo', 'inference'):
            value = self.get('deployment', name, '-n', self.target.namespace)
            if not value or value.get('status', {}).get('availableReplicas') != 1:
                return None
        return True

    def publish_fixtures(self):
        """Commit every root manifest on the fixture main branch. Each Project pins its own commit as base."""
        ns, repo, checkout = self.target.namespace, 'deployment/repo', self.root / 'fixtures'
        self.wait('fixture services', self.available, 300)

        def git(*args, **kwargs):
            return self.call('git', ['git', '-C', str(checkout), '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid',
                                     '-c', 'commit.gpgsign=false', '-c', 'core.hooksPath=/dev/null', *args], **kwargs).decode().strip()
        self.write('seed.bundle', self.kubectl('exec', '-n', ns, repo, '--', 'git', '--git-dir=/srv/git/repo.git',
                                               'bundle', 'create', '-', 'main', limit=1024**2))
        self.call('git clone', ['git', 'clone', '-q', '-b', 'main', str(self.root / 'seed.bundle'), str(checkout)])
        if (checkout / 'README.md').read_bytes() != FIXTURE_README:
            raise Failure('fixture README differs from the deterministic evidence')
        manifests = {'a04': A04_ROOTS, 'a05': A05_ROOTS, **{'neg-' + k: v[0] for k, v in NEGATIVES.items()},
                     **{'limit-' + k: v[0] for k, v in LIMITS.items()}}
        # One fast-import writes every manifest's commit; an add, a commit and a rev-parse for each cost 33 processes.
        stream, written = bytearray(), {}
        for mark, (name, value) in enumerate(manifests.items(), 1):
            path, message = f'roots/{name}.json', ('admission qualification: ' + name + '\n').encode()
            data = written[name] = json.dumps(value, separators=(',', ':')).encode()
            stream += b'commit refs/heads/main\nmark :%d\ncommitter Fixture <fixture@example.invalid> now\n' % mark
            stream += b'data %d\n%s\n' % (len(message), message) + (b'from refs/heads/main^0\n' if mark == 1 else b'')
            stream += b'M 100644 inline %s\ndata %d\n%s\n' % (path.encode(), len(data), data)
        marks = self.root / 'fixtures.marks'
        git('fast-import', '--quiet', '--date-format=now', '--export-marks=' + str(marks), input_bytes=bytes(stream))
        commits = dict(line.split() for line in marks.read_text().splitlines())
        marks.unlink()
        for mark, (name, data) in enumerate(written.items(), 1):
            self.fixtures[name] = dict(path=f'roots/{name}.json', commit=commits[f':{mark}'], sha256=shared.sha(data),
                                       sourceUID=FIXTURE_SOURCE)
        git('bundle', 'create', str(self.root / 'fixtures.bundle'), 'main')
        self.kubectl('exec', '-i', '-n', ns, repo, '--', 'sh', '-c',
                     'cat > /tmp/fixtures.bundle && git --git-dir=/srv/git/repo.git fetch -q /tmp/fixtures.bundle main:main',
                     input_bytes=(self.root / 'fixtures.bundle').read_bytes())
        head = self.kubectl('exec', '-n', ns, repo, '--', 'git', '--git-dir=/srv/git/repo.git', 'rev-parse', 'main').decode().strip()
        if head != git('rev-parse', 'HEAD'):
            raise Failure('fixture repository did not receive the manifests')
        self.event('fixtures', manifests=self.fixtures)

    def apply_project(self, name, fixture, limits=None, approval='required', repairs=0):
        value = project_manifest(self.target, name, self.fixtures[fixture], limits, approval, repairs)
        manifest = self.write('project-' + name + '.json', shared.raw(value))
        self.command('tide apply', self.tide_args('apply', '-f', str(manifest)))
        return self.project(name)

    # -- shared waits

    def root_ready(self, name, count, pending_keys=()):
        """Root batch sealed; each named root Stage holds an unsealed pending revision for approval."""
        def ready():
            s = self.snapshot()
            project = self.project(name, s)
            if not (project.get('status', {}).get('stageRootAdmission') or {}).get('seal'):
                return None
            stages = roots_of(s, project)
            if len(stages) != count:
                return None
            for key in pending_keys:
                view = stage_view(s, stages[key])
                if not view['pending'] or view['pendingSeal'] or view['ready']['reason'] != 'ApprovalRequired' \
                        or view['plan'] is None or view['plan']['revision'] != view['pending']['revision']:
                    return None
            return s, project, stages
        return self.wait('root and pending revisions of ' + name, ready)

    # ---------------------------------------------------------------- A04

    def a04(self):
        ns = self.target.namespace
        quota = self.create(dict(apiVersion='v1', kind='ResourceQuota', metadata=dict(name=QUOTA, namespace=ns),
                                 spec=dict(hard={'count/tasks.tideproject.k8s': '1'})))
        try:
            puid = self.a04_replay(quota)
        finally:
            # The quota would also hold every later procedure's Tasks.
            self.delete(f'/api/v1/namespaces/{ns}/resourcequotas/{QUOTA}', quota['metadata']['uid'])
        self.a04_foreign(puid)

    def a04_replay(self, quota):
        ns = self.target.namespace
        project = self.apply_project('a04', 'a04', approval='automatic')
        puid = project['metadata']['uid']
        self.root_ready('a04', 2)

        def replay(s=None):
            s = s or self.snapshot()
            return stage_view(s, roots_of(s, self.project('a04', s))['replay'])

        def first_held():
            view = replay()
            return view if view['pending'] and not view['admitted'] and len(view['children']) == 1 else None
        held = self.wait('first replay child', first_held)
        cause = self.logged(project['metadata']['creationTimestamp'], 'exceeded quota', QUOTA)
        self.check('A04.first-child-held', 'quota admits one of two children; the revision stays pending and unsealed; the API names the quota',
                   dict(view=held, quotaRefusal=cause), bool(cause) and len(held['plannerJobs']) == 1)

        def stable_view():
            view = replay()
            return {k: view[k] for k in ('pending', 'admitted', 'seal', 'children', 'plannerID', 'plannerJobs')}
        restart = self.restart('after-first-child')
        after = self.quiet('replay after first restart', stable_view)
        self.check('A04.restart-after-first-child', 'a new manager keeps the same first child UID, the same planner output and no seal',
                   dict(restart=restart, after=after),
                   after['children'] == held['children'] and after['plannerID'] == held['plannerID']
                   and after['plannerJobs'] == held['plannerJobs'] and not after['admitted'] and after['pending'] == held['pending'])

        role = self.get('clusterrole', ns + '-manager-role')
        original = role['rules']
        account = self.wait('current manager', self.manager, 120)['spec']['serviceAccountName']
        self.denied = (role['metadata']['uid'], original)
        self.rules(role['metadata']['uid'], deny_status(original, 'stages/status'))
        try:
            allowed = self.can_seal(account)
            self.set_quota(quota, '2')

            def both():
                view = replay()
                return view if len(view['children']) == 2 else None
            self.wait('second replay child', both)
            before = self.quiet('replay before seal', stable_view)
            self.check('A04.before-seal', 'with stage status writes denied, both children exist with the original first UID and no seal',
                       dict(canPatchStageStatus=allowed, view=before),
                       allowed == 'no' and set(held['children']) < set(before['children']) and not before['admitted'])
            restart = self.restart('before-seal')
            again = self.quiet('replay after second restart', stable_view)
            self.check('A04.restart-before-seal', 'a new manager recreates nothing and still cannot seal',
                       dict(restart=restart, after=again), again == before)
        finally:
            self.rules(*self.denied)
            self.denied = None
        restored = self.get('clusterrole', ns + '-manager-role')

        def sealed():
            view = replay()
            return view if view['seal'] else None
        sealed_view = self.wait('replay seal', sealed)
        self.check('A04.sealed-after-restore', 'restored RBAC seals exactly the pending revision with both original child UIDs',
                   dict(rulesRestored=restored['rules'] == original, view=sealed_view),
                   restored['rules'] == original and sealed_view['admitted'] == before['pending']
                   and sealed_view['children'] == before['children'] and self.can_seal(account) == 'yes')
        restart = self.restart('after-seal')

        def final_view():
            view = replay()
            return {k: view[k] for k in ('admitted', 'seal', 'admittedAt', 'children', 'plannerID', 'plannerJobs')}
        final = self.quiet('replay after seal restart', final_view)
        s = self.snapshot()
        jobs = replay(s)['childJobs']
        explained = checks_explained(s, roots_of(s, self.project('a04', s))['replay'])
        self.check('A04.restart-after-seal', 'one seal, the same children, one planner Job and at most one executor Job per child after '
                   'restart; a second check Job only follows a sibling acceptance that moved the base',
                   dict(restart=restart, after=final, childJobs=jobs, checksExplained=explained),
                   final == {k: sealed_view[k] for k in final} and len(final['plannerJobs']) == 1 and len(final['children']) == 2
                   and all(len(v['executor']) <= 1 and not v['other'] for v in jobs.values()) and all(explained.values()))
        return puid

    def rules(self, uid, rules):
        patch = [dict(op='test', path='/metadata/uid', value=uid), dict(op='replace', path='/rules', value=rules)]
        self.kubectl('patch', 'clusterrole', self.target.namespace + '-manager-role', '--type=json', '-p', json.dumps(patch))

    def can_seal(self, account):
        code, output = self.status_of(self.kubectl_args(
            'auth', 'can-i', 'patch', 'stages.tideproject.k8s', '--subresource=status', '-n', self.target.namespace,
            '--as', f'system:serviceaccount:{self.target.namespace}:{account}'))
        return output.splitlines()[-1].strip() if output else str(code)

    def set_quota(self, quota, hard):
        patch = [dict(op='test', path='/metadata/uid', value=quota['metadata']['uid']),
                 dict(op='replace', path='/spec/hard', value={'count/tasks.tideproject.k8s': hard})]
        self.kubectl('patch', 'resourcequota', QUOTA, '-n', self.target.namespace, '--type=json', '-p', json.dumps(patch))

    def a04_foreign(self, puid):
        ns = self.target.namespace
        s, project, stages = self.root_ready('a04', 2, ('foreign',))
        stage = stages['foreign']
        view = stage_view(s, stage)
        name = expected_task_name(puid, stage['metadata']['uid'], view['pending']['revision'], 'solo')
        # Recorded before creation: a lost create response must not strand its finalizer.
        self.ledger['foreign'] = dict(name=name, uid=None)
        self.save_ledger()
        # Stage-shaped and naming the pending revision, but owned by nothing: only the controller's own child is adopted.
        foreign = self.create(dict(apiVersion=base.TIDE_API, kind='Task', metadata=dict(
            name=name, namespace=ns, labels={base.RUN_LABEL: self.ledger['run']}, finalizers=[FOREIGN_TASK_FINALIZER]), spec=dict(
            projectRef=dict(kind='Project', name='a04', uid=puid),
            stageRef=dict(name=stage['metadata']['name'], uid=stage['metadata']['uid'], revision=view['plan']['revision'],
                          planDigest=view['plan']['digest'], childKey='solo'),
            promptPath='children/foreign.json', filesTouched=['foreign.txt'], declaredOutputPaths=['foreign.txt'])))
        self.ledger['foreign']['uid'] = foreign['metadata']['uid']
        self.save_ledger()
        before = material(foreign)
        code, output, _ = self.approve_current('a04', 'foreign', view['plan']['revision'], view['plan']['digest'])
        collision = self.parked(stage, A04_FOREIGN_REASON, foreign['metadata']['uid'])

        def observe():
            s = self.snapshot()
            current = next((t for t in s['Task'] if t['metadata']['name'] == name), None)
            v = stage_view(s, roots_of(s, self.project('a04', s))['foreign'])
            # The foreign Task names the Stage itself, so it is left out of the Stage's own children.
            return dict(seal=v['seal'], admitted=v['admitted'], children=[c for c in v['children'] if c[1] != foreign['metadata']['uid']],
                        foreign=current and material(current), foreignJobs=current and owned_jobs(s, current['metadata']['uid']))
        after = self.quiet('foreign collision', observe)
        self.check('A04.foreign-child-refused', 'an unrelated same-name Task is never adopted, changed or dispatched, and the batch stays unsealed',
                   dict(approval=dict(code=code, output=output[:400]), collision=collision, before=before, after=after),
                   code == 0 and bool(collision) and after['foreign'] == before and not after['seal'] and not after['admitted']
                   and after['children'] == [] and after['foreignJobs'] == [])

    def retire_owned(self):
        """Delete the foreign Task and remove the finalizer this driver gave it, bound to the UID it created.

        Nothing else owns that finalizer once the manager is gone, so a Task left
        behind would hold its namespace Terminating. A same-name Task with another
        UID is not this driver's and is never changed.
        """
        record = self.ledger.get('foreign')
        if not record:
            return
        ns, name = self.target.namespace, record['name']
        current = self.get('task', name, '-n', ns)
        if current and not record['uid'] and current['metadata'].get('labels', {}).get(base.RUN_LABEL) == self.ledger['run']:
            record['uid'] = current['metadata']['uid']
            self.save_ledger()
        if not current or current['metadata']['uid'] != record['uid']:
            return
        if not current['metadata'].get('deletionTimestamp'):
            self.delete(f'/apis/{base.TIDE_API}/namespaces/{ns}/tasks/{name}', record['uid'])

        def retired():
            value = self.get('task', name, '-n', ns)
            if not value or value['metadata']['uid'] != record['uid']:
                return True
            finalizers = value['metadata'].get('finalizers', [])
            if FOREIGN_TASK_FINALIZER in finalizers:
                index = finalizers.index(FOREIGN_TASK_FINALIZER)
                patch = [dict(op='test', path='/metadata/uid', value=record['uid']),
                         dict(op='test', path=f'/metadata/finalizers/{index}', value=FOREIGN_TASK_FINALIZER),
                         dict(op='remove', path=f'/metadata/finalizers/{index}')]
                try:
                    self.kubectl('patch', 'task', name, '-n', ns, '--type=json', '-p', json.dumps(patch))
                except Failure as error:
                    # A concurrent finalizer change or removal is read again.
                    raise Unavailable(str(error)) from error
            return None
        self.wait('foreign Task retirement', retired, 60)
        self.event('foreign-retired', task=name, uid=record['uid'])

    # ---------------------------------------------------------------- A03

    def a03(self):
        for name, (_, limits, _, _) in NEGATIVES.items():
            self.apply_project('neg-' + name, 'neg-' + name, limits)
        # Every refusal is established first, so one window watches them all.
        reasons = {name: self.refused(name, message) for name, (_, _, message, _) in NEGATIVES.items()}
        quiet = self.quiet_many('invalid roots', self.snapshot, {n: self.negative_view(n) for n in NEGATIVES}, self.quiet_seconds)
        self.each(NEGATIVES, lambda n: self.negative(n, NEGATIVES[n][2], NEGATIVES[n][3], reasons[n], *quiet[n]))
        for name, (_, field, limit, _, _) in LIMITS.items():
            self.apply_project(f'{name}-exact', 'limit-' + name, {field: limit})
            self.apply_project(f'{name}-over', 'limit-' + name, {field: limit - 1})
        contested = {}
        for name, (manifest, _, _, _, _) in LIMITS.items():
            keys = [c['childKey'] for c in manifest['children']]
            for case in ('exact', 'over'):
                s, project, stages = self.root_ready(f'{name}-{case}', len(keys), keys)
                contested[name, case] = (project, {k: stages[k] for k in ('x', 'y')})
        # Approval is recorded while admission is off, then one new manager
        # sees both batches eligible at once.
        disabled = self.switch(False, True)
        approvals = {}
        for (name, case), (project, stages) in contested.items():
            for key, stage in stages.items():
                plan = stage['spec']['plan']
                approvals[f'{name}-{case}/{key}'] = self.approve_current(f'{name}-{case}', key, plan['revision'], plan['digest'])
        s = self.snapshot()
        held = {f'{n}-{c}/{k}': stage_view(s, next(v for v in s['Stage'] if v['metadata']['uid'] == st['metadata']['uid']))
                for (n, c), (_, stages) in contested.items() for k, st in stages.items()}
        enabled = self.switch(True, True)
        self.event('contested-admission', disabled=disabled, enabled=enabled,
                   approvals={k: v[0] for k, v in approvals.items()}, beforeEnable={k: v['admitted'] for k, v in held.items()})
        cases = [(name, case) for name in LIMITS for case in ('exact', 'over')]
        for name, case in cases:
            self.admitted(name, case)
        quiet = self.quiet_many('contested admissions', self.snapshot, {c: self.contested_view(*c) for c in cases}, self.quiet_seconds)

        def record(c):
            _, _, limit, per_batch, message = LIMITS[c[0]]
            self.contested(*c, limit if c[1] == 'exact' else limit - 1, per_batch, message, approvals, held, *quiet[c])
        self.each(cases, record)
        self.a03_api(contested['tasks', 'exact'][0])

    def each(self, names, record):
        """Record the check of every name. A failure ends the procedure only after the whole group is recorded."""
        failed = []
        for name in names:
            try:
                record(name)
            except CheckFailed as error:
                failed.append(error)
        if failed:
            raise failed[0]

    def refused(self, name, message):
        project_name = 'neg-' + name

        def logged():
            since = self.project(project_name)['metadata']['creationTimestamp']
            return self.logged(since, message, project_name) or None
        return self.wait('refusal of ' + project_name, logged)

    def negative_view(self, name):
        project_name = 'neg-' + name

        def observe(s):
            project = self.project(project_name, s)
            status = project.get('status', {})
            ready = condition(project, 'StageReady')
            return dict(pending=bool(status.get('stageRootPending')), pendingSeal=(status.get('stageRootPending') or {}).get('seal', ''),
                        sealed=bool(status.get('stageRootAdmission')), stages=sorted(identity(v)['name'] for v in roots_of(s, project).values()),
                        jobs=sorted(j['metadata']['name'] for j in s['Job'] if j['metadata']['name'].startswith(STAGE_JOBS)
                                    and j['metadata'].get('labels', {}).get('tideproject.k8s/project-uid') == project['metadata']['uid']),
                        ready=dict(status=ready.get('status', ''), reason=ready.get('reason', ''), message=ready.get('message', '')))
        return observe

    def negative(self, name, message, pending, reason, observed, changed):
        # A refused root is a settled terminal state: StageReady names the
        # refusal, and the manager logs it once rather than retrying it.
        self.check('A03.invalid-root.' + name, f'refused with "{message}" and published as StageReady {ROOT_REFUSED}; '
                   f'pending intent {"kept unsealed" if pending else "never recorded"}; no Stage or Job; unchanged for {self.quiet_seconds:g}s',
                   dict(reason=reason, state=observed, changed=changed),
                   not changed and observed is not None and observed['pending'] == pending and not observed['pendingSeal']
                   and not observed['sealed'] and observed['stages'] == [] and observed['jobs'] == []
                   and observed['ready']['status'] == 'False' and observed['ready']['reason'] == ROOT_REFUSED
                   and message in observed['ready']['message'])

    def admitted(self, name, case):
        project_name, wanted = f'{name}-{case}', 2 if case == 'exact' else 1

        def sealed():
            s = self.snapshot()
            views = {k: stage_view(s, v) for k, v in roots_of(s, self.project(project_name, s)).items() if k in ('x', 'y')}
            return sum(bool(v['seal']) for v in views.values()) >= wanted
        self.wait('contested admission of ' + project_name, sealed)

    def contested_view(self, name, case):
        project_name = f'{name}-{case}'

        def observe(s):
            project = self.project(project_name, s)
            views = {k: stage_view(s, v) for k, v in roots_of(s, project).items() if k in ('x', 'y')}
            uid = project['metadata']['uid']
            members = [v for v in s['Stage'] if v['spec']['projectRef']['uid'] == uid] + \
                [t for t in s['Task'] if (t['spec'].get('projectRef') or {}).get('uid') == uid]
            # Admitted children start their own planners and executors, so
            # only membership and seals are compared across the window.
            return dict(batches={k: {f: v[f] for f in ('pending', 'admitted', 'seal', 'children')} for k, v in views.items()},
                        stages=sum(v['kind'] == 'Stage' for v in members), tasks=sum(v['kind'] == 'Task' for v in members),
                        edges=expanded_edges(s, uid))
        return observe

    def contested(self, name, case, limit, per_batch, message, approvals, held, observed, changed):
        project_name = f'{name}-{case}'
        wanted = 2 if case == 'exact' else 1
        asserts = f'two approved batches race at {name} limit {limit}: ' + (
            'both admit and the count equals the limit' if case == 'exact'
            else 'one admits completely, the other has no child, Job or seal and names the bound') + f'; unchanged for {self.quiet_seconds:g}s'
        if changed or observed is None:
            return self.check(f'A03.limit.{name}.{case}', asserts, dict(limit=limit, observed=observed, changed=changed), False)
        batches = observed['batches']
        winners = [k for k, v in batches.items() if v['seal']]
        losers = [k for k in batches if k not in winners]
        approved = all(approvals[f'{project_name}/{k}'][0] == 0 and not held[f'{project_name}/{k}']['admitted'] for k in batches)
        total = name
        passed = approved and len(winners) == wanted and all(
            len(batches[k]['children']) == per_batch and batches[k]['admitted'] == batches[k]['pending'] for k in winners)
        reasons = []
        if case == 'exact':
            passed = passed and observed[total] == limit
        else:
            loser = losers[0] if len(losers) == 1 else None
            stage = loser and next(v for v in self.snapshot()['Stage'] if v['spec']['parentAdmission']['childKey'] == loser
                                   and v['spec']['projectRef']['name'] == project_name)
            reasons = stage and self.parked(stage, LIMIT_REASONS[name], message)
            passed = passed and loser is not None and bool(reasons) and observed[total] <= limit and batches[loser]['children'] == [] \
                and batches[loser]['pending'] is not None and not batches[loser]['admitted'] and not batches[loser]['seal']
        self.check(f'A03.limit.{name}.{case}', asserts,
                   dict(limit=limit, observed=observed, changed=changed, winners=winners, refusal=reasons), passed)

    def parked(self, stage, reason, message):
        """The Stage's Waiting condition under reason naming message, or None when none appears within PARKED_SECONDS."""
        uid = stage['metadata']['uid']

        def published():
            current = next((v for v in self.snapshot()['Stage'] if v['metadata']['uid'] == uid), None)
            waiting = condition(current, 'Waiting')
            met = waiting.get('status') == 'True' and waiting.get('reason') == reason and message in waiting.get('message', '')
            return met and {k: waiting[k] for k in ('status', 'reason', 'message')}
        try:
            return self.wait('parked ' + stage['metadata']['name'], published, PARKED_SECONDS)
        except Failure as error:
            if not str(error).startswith('timed out: '):
                raise
            return None

    def a03_api(self, project):
        """Direct API proposals the deployed webhooks must refuse; none may persist."""
        ns, s = self.target.namespace, self.snapshot()
        stages = roots_of(s, self.project(project['metadata']['name'], s))
        root = stages['x']
        task = next(t for t in s['Task'] if (t['spec'].get('stageRef') or {}).get('uid') == root['metadata']['uid'])

        def fresh(value, name):
            spec = json.loads(json.dumps(value['spec']))
            if value['kind'] == 'Stage':
                spec.pop('plan', None)
            return dict(apiVersion=base.TIDE_API, kind=value['kind'], metadata=dict(name=name, namespace=ns), spec=spec)
        extra = fresh(root, 'admission-extra-root')
        extra['spec']['parentAdmission']['childKey'] = 'extra'
        foreign = fresh(root, 'admission-foreign-root')
        other = str(uuid.uuid4())
        foreign['spec']['projectRef']['uid'] = foreign['spec']['parentRef']['uid'] = other
        late = fresh(task, 'admission-late-task')
        late['spec']['stageRef']['childKey'] = 'extra'
        create = ('create', '--dry-run=server', '-f', '-')
        # Each case names the one object it could have written: a proposal
        # that must stay absent, or an admitted object that must stay as sealed.
        cases = {
            'extra-root-child': (create, extra, 'cannot add a child to a sealed Stage batch', ('Stage', extra)),
            'foreign-project': (create, foreign, 'project identity changed', ('Stage', foreign)),
            'sealed-goal': (('patch', 'stage', root['metadata']['name'], '-n', ns, '--type=merge', '--dry-run=server',
                             '-p', json.dumps(dict(spec=dict(goal='changed after seal')))), None,
                            'sealed Stage proposal is immutable', ('Stage', root)),
            'task-into-sealed-batch': (create, late, 'cannot add a Task to a sealed Stage batch', ('Task', late)),
            'admitted-task-prompt': (('patch', 'task', task['metadata']['name'], '-n', ns, '--type=merge', '--dry-run=server',
                                      '-p', json.dumps(dict(spec=dict(promptPath='tasks/changed.md')))), None,
                                     'admitted task proposal is immutable; rescope its parent Stage', ('Task', task)),
        }

        def written(kind, value):
            current = self.get(kind.lower(), value['metadata']['name'], '-n', ns)
            return current and dict(uid=current['metadata']['uid'], specSHA256=shared.sha(shared.raw(current['spec'])))
        for name, (args, body, message, (kind, subject)) in cases.items():
            before = written(kind, subject)
            code, output = self.status_of(self.kubectl_args(*args), input_bytes=body and shared.raw(body))
            after = written(kind, subject)
            self.check('A03.api.' + name, f'the deployed webhook refuses with "{message}"; the proposal is not stored and the admitted object is unchanged',
                       dict(exit=code, output=output[:400], before=before, after=after),
                       code != 0 and message in output and after == before
                       and (before is None) == ('metadata' in subject and 'uid' not in subject['metadata']))

    # ---------------------------------------------------------------- A05

    def a05(self):
        project = self.apply_project('a05', 'a05', repairs=1)
        puid = project['metadata']['uid']
        s, project, stages = self.root_ready('a05', 2, ('gated', 'sibling'))
        gated, sibling = stages['gated'], stages['sibling']
        first = stage_view(s, gated)
        code, output, attempts = self.approve_current('a05', 'gated', first['plan']['revision'], first['plan']['digest'])
        r1_generation = attempts[-1]['generation']
        self.check('A05.approve-r1', 'the exact revision 1 approval is recorded through the CLI',
                   dict(exit=code, output=output[:400], plan=first['plan']), code == 0 and 'Recorded approval for' in output)

        def republished():
            s = self.snapshot()
            stage = roots_of(s, self.project('a05', s))['gated']
            view = stage_view(s, stage)
            # A repair revision replaces the admission: revision 1's seal stays in the retained evaluator input, so the
            # repaired Stage holds no admitted revision while revision 2 waits (stage-schema.md, repairable verdicts).
            return (stage, view) if view['admitted'] is None and view['pending'] \
                and view['pending']['revision'] == 2 and view['ready']['reason'] == 'ApprovalRequired' else None
        gated, second = self.wait('material revision 2', republished, 900)
        evaluated = (gated['status'].get('verificationExecution') or {}).get('targetRevision')
        self.check('A05.r2-published', 'revision 1 sealed and evaluated, then a material repair revision 2 is pending and held with no '
                   'admitted revision; the stored approval is still revision 1', dict(first=first, second=second, evaluatedRevision=evaluated),
                   evaluated == 1 and second['plan'] == dict(revision=2, digest=second['pending']['planDigest'])
                   and second['pending']['planDigest'] != first['plan']['digest'] and second['children'] == []
                   and second['approval'] == dict(revision=1, planDigest=first['plan']['digest']))

        def unchanged():
            s = self.snapshot()
            current = roots_of(s, self.project('a05', s))
            return {k: {f: v[f] for f in ('approval', 'admitted', 'pending', 'children', 'seal')}
                    for k, v in ((k, stage_view(s, current[k])) for k in ('gated', 'sibling'))}
        baseline = unchanged()
        generation = gated['metadata']['generation']
        # stale-version: the r2 key under the snapshot reviewed at r1 is a stale decision; r2's publication moved the spec.
        stale = {
            'A05.stale-r1': ((1, first['plan']['digest'], generation), 'Stage has no matching pending revision and reviewed artifact; inspect again'),
            'A05.stale-digest': ((2, first['plan']['digest'], generation), 'Stage has no matching pending revision and reviewed artifact; inspect again'),
            'A05.stale-version': ((2, second['plan']['digest'], r1_generation), 'Stage snapshot or Project identity changed; inspect again'),
        }
        for name, ((revision, digest, inspected), message) in stale.items():
            code, output = self.approve(gated, puid, revision, digest, inspected)
            self.check(name, f'refused with "{message}" and no approval or admission changes',
                       dict(exit=code, output=output[:400], revision=revision, digest=digest, generation=inspected,
                            currentGeneration=generation),
                       code != 0 and message in output and unchanged() == baseline)
        s = self.snapshot()
        sib = stage_view(s, roots_of(s, self.project('a05', s))['sibling'])
        code, output = self.tide('approve', 'a05')
        listed = [f"stage/{gated['metadata']['name']} revision 2 digest {second['plan']['digest']}",
                  f"stage/{sibling['metadata']['name']} revision 1 digest {sib['plan']['digest']}"]
        self.check('A05.ambiguous', 'project-level approval is refused and lists both pending Stage revisions without choosing one',
                   dict(exit=code, output=output[:1200]),
                   code != 0 and 'Stage approval requires an explicit stage/name and revision/identity flags.' in output
                   and all(line in output for line in listed) and unchanged() == baseline)
        held = self.quiet('stale binding', unchanged)
        self.check('A05.held-under-stale', 'revision 2 creates no child and no Job while only the stale approval exists',
                   dict(state=held), held == baseline and held['gated']['children'] == []
                   and held['gated']['admitted'] is None)
        code, output, _ = self.approve_current('a05', 'gated', 2, second['plan']['digest'])

        def admitted():
            s = self.snapshot()
            view = stage_view(s, roots_of(s, self.project('a05', s))['gated'])
            return view if view['admitted'] and view['admitted']['revision'] == 2 and view['seal'] else None
        final = self.wait('exact revision 2 admission', admitted)
        tasks = [t for t in self.snapshot()['Task'] if (t['spec'].get('stageRef') or {}).get('uid') == gated['metadata']['uid']]
        self.check('A05.exact-r2', 'the exact revision 2 approval admits revision 2 and its child binds revision 2; the sibling stays unapproved',
                   dict(exit=code, output=output[:400], view=final, tasks=[t['spec']['stageRef'] for t in tasks]),
                   code == 0 and final['approval'] == final['admitted'] == dict(revision=2, planDigest=second['plan']['digest'])
                   and len(tasks) == 1 and all(t['spec']['stageRef']['revision'] == 2 for t in tasks)
                   and unchanged()['sibling'] == baseline['sibling'])

    # -- protocol

    def execute(self):
        with self.processes.scope(self.processes.clock() + TOTAL_SECONDS):
            self.preflight()
            self.prepare()
            self.event('installed', rollout=self.switch(True, True))
            self.publish_fixtures()
            projects = dict(A04={'a04'}, A03={'neg-' + k for k in NEGATIVES} | {f'{k}-{c}' for k in LIMITS for c in ('exact', 'over')},
                            A05={'a05'})
            for label in self.procedures:
                self.procedure(label, getattr(self, label.lower()), projects[label])

    def run(self):
        state, fields = 'FAIL', {}
        try:
            self.execute()
            state = 'PASS'
        except BaseException as error:
            fields['error'] = f'{type(error).__name__}: {error}'[:500]
        finally:
            # Cleanup deletes this ClusterRole by UID; restoring first keeps
            # the manager able to settle Projects while they are retired.
            if self.denied:
                try:
                    with self.processes.scope(self.processes.clock() + 30):
                        self.rules(*self.denied)
                    self.denied = None
                except Exception as error:
                    fields['rbacRestore'] = f'{type(error).__name__}: {error}'[:300]
            if self.ledger['namespace']:
                try:
                    with self.processes.scope(self.processes.clock() + 30):
                        fields['diagnosis'] = self.diagnose()
                except Exception as failure:
                    fields['diagnosis'] = type(failure).__name__
            try:
                fields['cleanup'] = self.cleanup()
            except BaseException as error:
                state = 'FAIL'
                fields['cleanup'] = dict(state='INCOMPLETE', error=f'{type(error).__name__}: {error}'[:500])
        if self.outcome() != 'PASS':
            state = 'FAIL'
        self.save(state, **fields)
        return state


# ---------------------------------------------------------------- manifests

def fixture_resources(target):
    """The reviewed support fixtures with this directory's deterministic planner in place of the shared one."""
    items = base.support_resources(target)
    server = (HERE / 'fixture_server.py').read_text()
    if server.count('__FRESH_INFERENCE_AUTHORIZATION__') != 1:
        raise Failure('fixture server must bind exactly one fresh credential')
    config = next(v for v in items if v['kind'] == 'ConfigMap' and v['metadata']['name'] == 'stage-inference-fixture')
    config['data']['server.py'] = server
    return items


def project_manifest(target, name, fixture, limits=None, approval='required', repairs=0):
    spec = json.loads((HERE.parent / 'stage-cpu-comparison/testdata/current-project-spec.json').read_text())
    url = base.repository_url(target.namespace)
    spec.update(outcomePrompt='ADMISSION_QUALIFICATION', targetRepo=url, budget=dict(absoluteCapCents=500))
    spec['git'] = dict(repoURL=url, credsSecretRef='git-fixture', baseRef=fixture['commit'])
    spec['stageRootManifest'] = dict(fixture)
    spec['subagent']['image'] = target.images['worker']
    spec['stageDefaults']['approval'] = dict(mode=approval)
    spec['stageDefaults']['verification'].update(commands=['test -f README.md'], requiredArtifacts=['README.md'],
                                                 maxRepairAttempts=repairs)
    if limits:
        spec['stageLimits'] = dict(limits)
    return base.tide_object('Project', name, target.namespace, spec)


def selected(procedures):
    return tuple(c for c in CHECKS if c.split('.')[0] in procedures)


def plan(procedures=PROCEDURES):
    return dict(mode='INERT', liveActions='NOT RUN', roles=list(ROLES), totalSeconds=TOTAL_SECONDS,
                procedures=list(procedures), checks=list(selected(procedures)),
                negatives={k: dict(limits=v[1], refusal=v[2], pendingRecorded=v[3]) for k, v in NEGATIVES.items()},
                limits={k: dict(field=v[1], exact=v[2], over=v[2] - 1, perBatch=v[3]) for k, v in LIMITS.items()},
                sourceSHA256={p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in (HERE / 'admission.py', HERE / 'fixture_server.py')})


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('mode', nargs='?', choices=['plan', 'execute', 'cleanup'], default='plan')
    parser.add_argument('--procedure', action='append', choices=PROCEDURES, help='repeat to select; default all three')
    parser.add_argument('--kubeconfig')
    parser.add_argument('--context')
    parser.add_argument('--node-uid')
    parser.add_argument('--namespace')
    parser.add_argument('--image', action='append', default=[], metavar='ROLE=REF@sha256:DIGEST')
    parser.add_argument('--tide', help='absolute path of the tide CLI built from this checkout')
    parser.add_argument('--root', help='fresh evidence directory, or the retained one for cleanup')
    base.add_quiet_argument(parser, QUIET_SECONDS)
    args = parser.parse_args(argv)
    procedures = tuple(p for p in PROCEDURES if p in (args.procedure or PROCEDURES))
    if args.mode == 'plan':
        print(json.dumps(plan(procedures), indent=1))
        return 0
    required = ('kubeconfig', 'context', 'node_uid', 'namespace', 'image', 'tide', 'root')
    if not all(getattr(args, name) for name in required):
        raise Failure('missing explicit arguments: ' + ', '.join('--' + n.replace('_', '-') for n in required if not getattr(args, n)))
    if any('=' not in value for value in args.image) or len({v.split('=', 1)[0] for v in args.image}) != len(args.image):
        raise Failure('each --image must name one distinct role')
    target = base.Target(args.kubeconfig, args.context, args.node_uid, args.namespace,
                         dict(value.split('=', 1) for value in args.image), args.tide)
    root = pathlib.Path(args.root).resolve()
    if args.mode == 'execute':
        root.mkdir(mode=0o700)
    qualification = Admission(target, root, procedures=procedures)
    qualification.quiet_seconds = args.quiet_seconds

    def interrupt(*_):
        raise KeyboardInterrupt()
    previous = signal.signal(signal.SIGTERM, interrupt)
    try:
        if args.mode == 'cleanup':
            qualification.ledger = json.loads((root / 'created.json').read_text())
            result = qualification.cleanup()
            qualification.write('cleanup.json', shared.raw(result))
            print(json.dumps(result))
            return 0
        qualification.live = True
        state = qualification.run()
    finally:
        signal.signal(signal.SIGTERM, previous)
        qualification.stop_following()
    print(json.dumps(dict(state=state, evidence=str(root / 'evidence.json'))))
    return 0 if state == 'PASS' else 1


if __name__ == '__main__':
    raise SystemExit(main())
