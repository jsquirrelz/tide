#!/usr/bin/env python3
"""Live A08/A09/A10 qualification through the shipping chart and the `tide` CLI.

Import and the default command are inert. `execute` needs an explicit cluster
identity and refuses to run when it does not match. No model is called: every
dispatch uses the reviewed deterministic endpoint from ../stage-cpu-comparison.
Installation, identity, evidence and cleanup come from
../stage-rollback-qualification/qualify.py. See README.md.
"""
import argparse
import datetime
import hashlib
import json
import pathlib
import signal
import sys
import time

HERE = pathlib.Path(__file__).resolve().parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(HERE.parent / 'stage-rollback-qualification'))
import qualify  # noqa: E402

fixture, shared = qualify.fixture, qualify.shared
Failure, Unavailable = qualify.Failure, qualify.Unavailable
REPO, TIDE_API, ROLES = qualify.REPO, qualify.TIDE_API, qualify.ROLES

PROCEDURES = ('A08', 'A09', 'A10')
# Every check a procedure must record. A check that was never observed is a FAIL.
CHECKS = {
    'A08': (
        ('drain-requested', 'CLI previews the branch and records a drain rescope of the running left branch'),
        ('drain-keeps-inflight', 'Draining is observed while the same executor Job and container still run'),
        ('drain-settles-known', 'The drained executor completes and settles once at a known charge'),
        ('drain-complete', 'Revision 2 is admitted, the old Task is retained and a new Task UID runs'),
        ('join-pinned', 'The join keeps its revision 1 pin and holds with PrerequisiteRevisionChanged'),
        ('cull-terminates', 'A cull rescope deletes the running revision 2 Job, which settles Unknown at its reservation'),
        ('cull-complete', 'Revision 3 is admitted with both superseded revisions retained'),
        ('sibling-unaffected', 'The right branch never loses a Job and is accepted'),
        ('join-recovers', 'A CLI rescope re-pins the join, which is accepted'),
        ('accepted-exact', 'Root and Project are accepted and every receipt reconciles exactly'),
    ),
    'A09': (
        ('planner-hold', 'A second planner holds with the ancestor planner limit while another plans'),
        ('executor-hold', 'A second executor holds with the ancestor executor limit while another runs'),
        ('taskcheck-hold', 'A second Task check holds with the ancestor verifier limit while another verifies'),
        ('outcome-hold', 'A Stage outcome holds with the ancestor verifier limit while another verifies'),
        ('limits-invariant', 'No snapshot ever shows more occupants than a role limit'),
        ('lost-job-unknown', 'A deleted running executor settles Unknown at its reservation, once'),
        ('restart-preserves-limits', 'After a manager restart the held work starts only after its holder finished'),
        ('exact-settlement', 'Both Projects reconcile exactly with the expected unknown count'),
    ),
    'A10': (
        ('reservation-interrupted', 'The manager dies while a receipt is reserved but undispatched; it completes once'),
        ('bind-interrupted', 'The manager dies while a Job is bound; the same container finishes and settles once'),
        ('completion-before-settlement', 'A Job completes while no manager runs; it settles once as known'),
        ('ttl-before-observation', 'A completed Job is removed before any manager observes it; it settles once as known'),
        ('single-dispatch', 'No execution ever has a second Job or a changed charge'),
        ('exact-settlement', 'Both Projects are accepted and reconcile exactly with no unknown charge'),
    ),
}
TOTAL_SECONDS = 3 * 3600
STEP_SECONDS = 900
ROLLOUT_SECONDS = 300
TERMINAL = ('Completed', 'Failed', 'Unknown')
PLAN_DIGEST_PACKAGE = './scripts/stage-qualification-flow/plandigest'
# One cold build of the digest helper; it never runs under a run deadline.
BUILD_SECONDS = 900
SLOTS = (('Stage', 'plannerExecution', 'planner'), ('Stage', 'verificationExecution', 'outcome'),
         ('Task', 'stageExecution', 'executor'), ('Task', 'stageCheckExecution', 'taskcheck'))
# The A09 verification Project binds its shallow executor at once and its deep leaf's only after four
# sequential planner levels (the root's children, then deep, inner and leaf). Live sweep-4fb644c0 spent about
# three minutes a level on a loaded node and missed a fixed 600 s wait while each level moved. The wait is
# stall-checked (qualify.STALL_SECONDS), so this ceiling only ends planning that keeps moving but never binds.
BRANCH_BIND_SECONDS = 1800
# Longer than the controllers' 30 second requeue, so a next dispatch had a full
# opportunity to appear before a Project that cannot be accepted counts as quiet.
# Bound to that backstop: --quiet-seconds shrinks it once no requeue is periodic.
QUIET_SECONDS = 45
# An outcome makes two requests, and a closed seat holds each at most HOLD_SECONDS.
HELD_OUTCOME_SECONDS = 2 * qualify.fixture.HOLD_SECONDS
# A dashboard read that fails with the same cause while nothing else changes, for longer than
# several of its ten-second request deadlines, is not transient: the step bound only repeats it.
UNOBSERVABLE_SECONDS = 120
# Fail-closed results: a Task or Stage showing one can never be accepted at its current revision.
TERMINAL_REASONS = ('TaskIntegrationRecheckExhausted', 'VerificationLoopExhausted', 'TaskExecutorUnknown', 'TaskCheckUnknown',
                    'StagePlannerUnknown', 'StageOutcomeUnknown')
# Fail-closed results a rescope can replace: each counts only as observed at its object's current generation.
# A failed outcome never redispatches, and an exhausted repair loop never repairs again.
GENERATION_TERMINAL_REASONS = ('StageOutcomeFailed', 'StageRepairExhausted')
TERMINAL_TYPES = ('Ready', 'StageReady', 'StageCheckReady', 'Waiting')
LEADER_LEASE = 'tide-controller-leader.tideproject.k8s'
PLANNER_FULL = 'stage planning preparation held: ancestor Stage planner concurrency is full'
FILES = {'first': 'fixture first', 'third': 'fixture third', 'second': 'fixture second'}


def fixture_files():
    """The files the flow layer adds beside the reviewed endpoint."""
    return qualify.hold_fixture_files()


def project_spec(target, goal, files, base_ref='main'):
    """The reviewed fixture spec with one outcome and checks for exactly the files it produces."""
    spec = json.loads((HERE.parent / 'stage-cpu-comparison/testdata/current-project-spec.json').read_text())
    url = qualify.repository_url(target.namespace)
    spec.update(outcomePrompt=goal, targetRepo=url)
    spec['git'] = dict(repoURL=url, credsSecretRef='git-fixture', baseRef=base_ref)
    spec['subagent']['image'] = target.images['worker']
    spec['stageDefaults']['verification'].update(
        commands=[f'test "$(cat {f}.txt)" = "{FILES[f]}"' for f in files], requiredArtifacts=[f + '.txt' for f in files])
    return spec


def verification(files):
    return dict(verification=dict(commands=[f'test "$(cat {f}.txt)" = "{FILES[f]}"' for f in files],
                                  requiredArtifacts=[f + '.txt' for f in files]))


def task_child(key, prompt_path):
    path = key + '.txt'
    return dict(childKey=key, spec=dict(promptPath=prompt_path, declaredOutputPaths=[path], filesTouched=[path], verification=dict(
        phase='Locked', version=1, gateCommand=f'test "$(cat {path})" = "{FILES[key]}"', requiredArtifacts=[path])))


def task_prompt(key, inspect=False, hold=None):
    """The fixture recognises these markers. INSPECT makes eight executor requests; each waits on
    the named flow_server.py hold, or on the inspect hold, until the driver releases it."""
    text = f'PARALLEL_{key.upper()}_TASK: Write {key}.txt containing exactly {FILES[key]}, with no other file changes.'
    text += ' INSPECT_WORKTREE: Inspect the base and README, then verify the file and worktree status.' if inspect else ''
    return text + (f' FLOW_HOLD:{hold}' if hold else '')


def artifact(path, commit, data, source):
    return dict(path=path, commit=commit, sha256=hashlib.sha256(data).hexdigest(), sourceUID=source)


# ------------------------------------------------------------- observations

def condition(value, kind):
    return qualify.condition(value, kind)


def members(snapshot, project_uid, kind):
    return [v for v in snapshot.get(kind, []) if qualify.belongs(v, project_uid)]


def receipts(snapshot, project_uid):
    """Every current native receipt of one Project, in a form each check can read."""
    result = []
    for kind, slot, role in SLOTS:
        for owner in members(snapshot, project_uid, kind):
            e = owner.get('status', {}).get(slot)
            if not e:
                continue
            reservation = e.get('reservation') or {}
            result.append(dict(
                id=e.get('id', ''), role=role, slot=slot, owner=kind + '/' + owner['metadata']['name'],
                ownerUID=owner['metadata']['uid'], state=e.get('state', ''), attempt=e.get('attempt'),
                reservationCents=reservation.get('cents'), dispatchStartedAt=e.get('dispatchStartedAt'),
                jobName=e.get('jobName', ''), jobUID=e.get('jobUID', ''), finishedAt=e.get('finishedAt'),
                settled=e.get('settled') is True, cents=e.get('settledCostCents')))
    return result


def boundary(r):
    """The last durable dispatch boundary a receipt has crossed."""
    if r['settled']:
        return 'settled'
    if r['state'] in TERMINAL:
        return 'terminal-unsettled'
    if r['jobUID']:
        return 'bound'
    if r['dispatchStartedAt']:
        return 'dispatching'
    if r['reservationCents'] is not None:
        return 'reserved'
    return 'intent'


def occupancy(snapshot, project_uid):
    """Occupants by limit, counted as the controllers count them."""
    counts = dict(planner=[], executor=[], verifier=[])
    for r in receipts(snapshot, project_uid):
        if r['role'] == 'planner' and r['state'] in ('Requested', 'Running'):
            counts['planner'].append(r['owner'])
        elif r['role'] == 'executor' and (r['state'] in ('Requested', 'Running') or not r['settled']):
            counts['executor'].append(r['owner'])
        elif r['role'] in ('taskcheck', 'outcome') and not r['settled']:
            counts['verifier'].append(r['owner'])
    return counts


def verifier_full(root):
    return f'ancestor Stage {root} verifier concurrency is full'


def holds(snapshot, project_uid, root):
    """Holds whose exact condition names an ancestor limit, by role."""
    wanted = {
        'planner': ('Stage', 'PlannerIntentReady', 'PlannerIntentHeld', PLANNER_FULL),
        'executor': ('Task', 'StageDispatchReady', 'StageDispatchHeld', f'ancestor Stage {root} executor concurrency is full'),
        'taskcheck': ('Task', 'StageCheckReady', 'StageCheckHeld', verifier_full(root)),
        'outcome': ('Stage', 'OutcomeIntentReady', 'OutcomeIntentHeld', verifier_full(root)),
    }
    found = []
    for role, (kind, name, reason, message) in wanted.items():
        for value in members(snapshot, project_uid, kind):
            c = condition(value, name)
            if (c.get('status'), c.get('reason'), c.get('message')) == ('False', reason, message):
                found.append(dict(role=role, owner=kind + '/' + value['metadata']['name'], condition=name, reason=reason, message=message))
    return found


def descendants(snapshot, project_uid, owner):
    """Owners below one held Stage: its descendant Stages and their Tasks. A Task owns nothing."""
    kind, name = owner.split('/', 1)
    stages = {s['metadata']['uid']: s for s in members(snapshot, project_uid, 'Stage')}
    top = next((uid for uid, s in stages.items() if s['metadata']['name'] == name), None)
    if kind != 'Stage' or top is None:
        return set()
    below, changed = {top}, True
    while changed:
        more = {uid for uid, s in stages.items() if s['spec']['parentRef'].get('uid') in below}
        changed = not more <= below
        below |= more
    tasks = [t for t in members(snapshot, project_uid, 'Task') if (t['spec'].get('stageRef') or {}).get('uid') in below]
    return {'Stage/' + stages[uid]['metadata']['name'] for uid in below - {top}} | {'Task/' + t['metadata']['name'] for t in tasks}


def contended(snapshot, project_uid, root):
    """Holds observed while another owner occupies the same limit in the same snapshot.

    Work below a held Stage is not contention: a stages-mode parent's outcome
    reaches the verifier limit while its own last child still verifies.
    """
    counts, result = occupancy(snapshot, project_uid), []
    for hold in holds(snapshot, project_uid, root):
        limit = 'verifier' if hold['role'] in ('taskcheck', 'outcome') else hold['role']
        own = descendants(snapshot, project_uid, hold['owner'])
        others = [o for o in counts[limit] if o != hold['owner'] and o not in own]
        if others:
            result.append(dict(hold, occupiedBy=others))
    return result


def project_accepted(project):
    c = condition(project, 'StageReady')
    return (c.get('status'), c.get('reason')) == ('True', 'StageProjectAccepted')


def stage_accepted(value):
    if not value:
        return False
    c = condition(value, 'Ready')
    return (c.get('status'), c.get('reason')) == ('True', 'StageAccepted')


def task_accepted(value):
    if not value:
        return False
    c = condition(value, 'StageReady')
    return (c.get('status'), c.get('reason')) == ('True', 'TaskAccepted')


def terminal(snapshot, project_uid, top):
    """The first terminal condition one Stage or a current member below it shows, with its owner.

    Members of a superseded revision keep their last conditions, so only those admitted at
    their parent's current revision count.
    """
    stages = {s['metadata']['uid']: s for s in members(snapshot, project_uid, 'Stage')}

    def revision(uid):
        return ((stages[uid].get('status', {}).get('admittedRevision') or {}).get('key') or {}).get('revision')
    scope, frontier = [], [top] if top in stages else []
    while frontier:
        uid = frontier.pop()
        scope.append(stages[uid])
        frontier += [k for k, s in stages.items() if s['spec']['parentRef'].get('uid') == uid
                     and s['spec'].get('parentAdmission', {}).get('revision') == revision(uid)]
    owners = {s['metadata']['uid'] for s in scope}
    scope += [t for t in members(snapshot, project_uid, 'Task') if (t['spec'].get('stageRef') or {}).get('uid') in owners
              and t['spec']['stageRef'].get('revision') == revision(t['spec']['stageRef']['uid'])]
    for value in scope:
        for c in value.get('status', {}).get('conditions', []):
            current = c.get('observedGeneration') == value['metadata'].get('generation')
            if c.get('type') in TERMINAL_TYPES and (c.get('reason') in TERMINAL_REASONS
                                                     or c.get('reason') in GENERATION_TERMINAL_REASONS and current):
                return dict(object=value['kind'] + '/' + value['metadata']['name'],
                            **{k: c.get(k, '') for k in ('type', 'status', 'reason', 'message', 'lastTransitionTime')})
    return None


def quiet(snapshot, project_uid):
    """No receipt can still change its charge and no Pod of the Project still runs."""
    rows = receipts(snapshot, project_uid)
    owners = {r['ownerUID'] for r in rows}
    jobs = {j['metadata']['uid'] for j in snapshot.get('Job', [])
            if any(o['uid'] in owners for o in j['metadata'].get('ownerReferences', []))}
    running = [p for p in snapshot.get('Pod', []) if p.get('status', {}).get('phase') not in ('Succeeded', 'Failed')
               and any(o['uid'] in jobs for o in p['metadata'].get('ownerReferences', []))]
    return bool(rows) and all(r['settled'] for r in rows) and not running


def settlement(snapshot, project, budget, unknown, history):
    """Exact accounting. Returns (passed, observation); every failed condition is named.

    history holds the dashboard's dispatch rows, or None when retained receipts are
    unobservable. A replaced attempt's receipt leaves its live slot and stays only in
    the archive; the inventory shows it as a settled row, on its Job's row while that
    Job exists. Each settled row not bound to a live receipt counts once.
    """
    rows = receipts(snapshot, project['metadata']['uid'])
    spend = project.get('status', {}).get('budget', {})
    ids = [r['id'] for r in rows]
    bound = {r['jobUID'] for r in rows if r['jobUID']}
    archived = [d for d in history or [] if (d.get('archived') or d.get('settledCents') is not None) and d.get('uid') not in bound]
    total = sum(r['cents'] for r in rows if type(r['cents']) is int) + sum(d['settledCents'] for d in archived if type(d.get('settledCents')) is int)
    attribution = (budget or {}).get('attribution')
    observed = dict(
        receipts=len(rows), archivedReceipts=len(archived), settledCents=total, costSpentCents=spend.get('costSpentCents', 0),
        unknownCostDispatches=spend.get('unknownCostDispatches', 0), expectedUnknown=unknown,
        unknownReceipts=sorted([r['id'] for r in rows if r['state'] == 'Unknown'] + ['archived/' + d['uid'] for d in archived if d.get('state') == 'Unknown']),
        pendingUsage=bool(spend.get('pendingUsage')), reservedCents=(budget or {}).get('reservedCents'),
        reservationCount=(budget or {}).get('reservationCount'), recordedCents=(budget or {}).get('recordedCents'),
        attribution=attribution)
    problems = []
    if not rows:
        problems.append('no receipts')
    if len(ids) != len(set(ids)):
        problems.append('duplicate execution ID')
    for r in rows:
        if not r['settled'] or r['state'] not in TERMINAL or type(r['cents']) is not int:
            problems.append('unsettled or uncharged receipt ' + r['id'])
        elif r['state'] == 'Unknown' and (r['reservationCents'] is None or r['cents'] < r['reservationCents']):
            problems.append('unknown charge below its reservation ' + r['id'])
    if history is None:
        problems.append('retained dispatch history unobservable')
    for d in archived:
        # A row for a Job that still exists carries that Job's state, not the receipt's.
        terminal = TERMINAL if d.get('archived') else ('Succeeded', 'Failed')
        if type(d.get('settledCents')) is not int or d.get('state') not in terminal:
            problems.append('unsettled archived receipt ' + str(d.get('uid')))
    if total != observed['costSpentCents']:
        problems.append('receipts do not sum to the Project charge')
    if observed['pendingUsage']:
        problems.append('pending usage remains')
    if observed['unknownCostDispatches'] != unknown or len(observed['unknownReceipts']) != unknown:
        problems.append('unknown classification differs')
    if budget is None:
        problems.append('dashboard budget unobservable')
    else:
        if observed['reservedCents'] != 0 or observed['reservationCount'] != 0:
            problems.append('a reservation remains')
        if observed['recordedCents'] != observed['costSpentCents']:
            problems.append('dashboard records a different charge')
        if not isinstance(attribution, dict) or attribution.get('unattributedCents') != 0 \
                or sum(attribution.get('roles', {}).values()) != observed['costSpentCents']:
            problems.append('role attribution does not cover the charge')
    observed['problems'] = problems
    return not problems, observed


def conditions(snapshot, project_uid):
    """Every condition of the Project and its Stages and Tasks, as (type, status, reason)."""
    owners = [p for p in snapshot.get('Project', []) if p['metadata']['uid'] == project_uid]
    owners += members(snapshot, project_uid, 'Stage') + members(snapshot, project_uid, 'Task')
    return sorted((v.get('kind', ''), v['metadata']['uid'], tuple(sorted(
        (c.get('type'), c.get('status'), c.get('reason')) for c in v.get('status', {}).get('conditions', []))))
        for v in owners)


def restarts(pod):
    """In-place restarts of a Pod's manager container; only `kubectl logs --previous` still holds the last one's log."""
    return next((c.get('restartCount', 0) for c in pod.get('status', {}).get('containerStatuses', []) if c.get('name') == 'manager'), 0)


WORKER_JOBS = ('tide-stage-outcome-', 'tide-stage-check-', 'tide-stage-task-')


def container_statuses(pod):
    status = pod.get('status', {})
    return status.get('initContainerStatuses', []) + status.get('containerStatuses', [])


def failed_worker_pods(snapshot):
    """Each Pod of a failed outcome, check or executor Job, as (Job, Pod)."""
    failed = {job['metadata']['uid']: job for job in snapshot.get('Job', [])
              if job['metadata']['name'].startswith(WORKER_JOBS)
              and any(c.get('type') == 'Failed' and c.get('status') == 'True' for c in job.get('status', {}).get('conditions', []))}
    return [(failed[owner['uid']], pod) for pod in snapshot.get('Pod', [])
            for owner in pod['metadata'].get('ownerReferences', []) if owner.get('uid') in failed]


def parse_time(value):
    return datetime.datetime.fromisoformat(value.replace('Z', '+00:00'))


# ---------------------------------------------------------------- execution

class Final(Failure):
    """A settlement wait ended early because its outcome can no longer change."""

    def __init__(self, observed):
        super().__init__('settled without exact accounting: ' + '; '.join(observed['problems'] or ['not accepted']))
        self.observed = observed


def build_plan_digest(path, processes=None):
    """Compile the digest helper, so each digest is one process rather than a go run.

    Callers build it before any run deadline starts: a cold build on a loaded host
    outlasted the install it overlapped (sweep-4fb644c0 A08).
    """
    (processes or qualify.Runner()).call(['go', '-C', str(REPO), 'build', '-o', str(path), PLAN_DIGEST_PACKAGE],
                                         seconds=BUILD_SECONDS)
    return pathlib.Path(path)


class Terminal(Failure):
    """An acceptance wait met a fail-closed result that no later step can turn into acceptance."""

    def __init__(self, label, observed):
        super().__init__(f'{label}: {observed["object"]} {observed["type"]} {observed["reason"]} is terminal')
        self.observed = observed


class Flow(qualify.Qualification):
    def __init__(self, target, root, procedures=PROCEDURES, processes=None, sleep=time.sleep, plan_digest=None):
        super().__init__(target, root, processes or qualify.Runner(), sleep)
        self.quiet_seconds = QUIET_SECONDS
        self.procedures, self.checks, self.observers = tuple(procedures), [], []
        self.run_id, self.retained = None, set()
        # Built before the run (main, or a sweep for all its shards), never under a run deadline.
        self.digest_binary = pathlib.Path(plan_digest) if plan_digest else self.root / 'plandigest'

    # -- evidence

    def record(self, procedure, name, passed, /, **observed):
        if name not in dict(CHECKS[procedure]):
            raise Failure('unknown check: ' + name)
        self.checks.append(dict(procedure=procedure, check=name, result='PASS' if passed is True else 'FAIL', observed=observed))
        self.event('check', procedure=procedure, check=name, result=self.checks[-1]['result'])
        if passed is not True:
            # A recorded failure is not raised: the procedure goes on and may retire its Project or restart the manager.
            self.retain_once(procedure)
        return passed is True

    def verdict(self):
        """Every expected check recorded exactly once and passed; anything unrecorded fails."""
        table = []
        for procedure in self.procedures:
            for name, description in CHECKS[procedure]:
                found = [c for c in self.checks if (c['procedure'], c['check']) == (procedure, name)]
                result = found[0]['result'] if len(found) == 1 else 'FAIL'
                table.append(dict(procedure=procedure, check=name, description=description, result=result,
                                  recorded=len(found), observed=found[0]['observed'] if len(found) == 1 else 'not observed'))
        return table

    def save(self, state, **fields):
        table = self.verdict()
        if state == 'PASS' and any(row['result'] != 'PASS' for row in table):
            state = 'FAIL'
        return super().save(state, checks=table, **fields)

    def run(self):
        state = super().run()
        return 'PASS' if state == 'PASS' and all(row['result'] == 'PASS' for row in self.verdict()) else 'FAIL'

    def cleanup(self):
        """A run that stopped its manager must restore it, or no Project can settle and leave."""
        if self.ledger.get('namespace'):
            try:
                with self.processes.scope(self.processes.clock() + 120):
                    if self.get('namespace', self.target.namespace) and not self.manager_pods():
                        self.kubectl('scale', 'deployment/' + self.deployment(), '-n', self.target.namespace, '--replicas=1')
                        self.wait('manager before cleanup', self.manager, 110)
            except Failure:
                pass
        return super().cleanup()

    # -- observations

    def snapshot(self):
        value = super().snapshot()
        for observer in list(self.observers):
            observer(value)
        return value

    def stage_task_snapshot(self):
        """A lighter read for tight boundary polling. Observers see only full snapshots."""
        items = json.loads(self.kubectl('get', 'projects,stages,tasks', '-n', self.target.namespace, '-o', 'json'))['items']
        return {kind: [v for v in items if v['kind'] == kind] for kind in ('Project', 'Stage', 'Task')}

    def dashboard(self, route):
        """One dashboard API read through the API server's Service proxy: (value, None) or (None, reason).

        The reason keeps kubectl's own message, which carries the dashboard's HTTP
        status and body, so an unobservable read names its cause in the evidence.
        """
        ns = self.target.namespace
        path = f'/api/v1/namespaces/{ns}/services/{ns}-dashboard:80/proxy/api/v1/{route}'
        # stdout stays the bare response; stderr follows the exit marker.
        script = 'exec 3>&1; err=$("$@" 2>&1 1>&3); status=$?; printf "\\n%s%s\\n%s" "dashboard-exit=" "$status" "$err"'
        try:
            output = self.call('kubectl get', ['sh', '-c', script, 'sh', *self.kubectl_args('get', '--raw', path)], allow_nonzero=True).decode()
        except Failure as error:
            return None, str(error)[:300]
        body, _, rest = output.rpartition('dashboard-exit=')
        status, _, message = rest.partition('\n')
        if status.strip() != '0':
            return None, ' '.join(message.split())[:300] or 'kubectl exit ' + status.strip()
        try:
            return json.loads(body), None
        except ValueError:
            return None, 'unparseable dashboard response'

    def budget(self, name, uid):
        ns = self.target.namespace
        return self.dashboard(f'projects/{name}/budget?namespace={ns}&projectUid={uid}&scopeUid={uid}')

    def history(self, name, uid):
        """Dispatch rows including retained receipts, or None and why the archive is not covered."""
        inventory, reason = self.dashboard(f'projects/{name}/dispatches?namespace={self.target.namespace}&projectUid={uid}')
        if inventory is None:
            return None, reason
        if inventory.get('projectUid') != uid:
            return None, 'dispatch inventory names another Project'
        if inventory.get('coverage', '').startswith('Current Jobs and Pods only'):
            return None, inventory['coverage']
        return inventory.get('dispatches'), None

    def root_stage(self, snapshot, uid):
        roots = [s for s in members(snapshot, uid, 'Stage') if s['spec']['parentRef']['kind'] == 'Project']
        return roots[0] if len(roots) == 1 else None

    def child(self, snapshot, uid, key, parent=None):
        """The Stage admitted for one manifest child key, optionally under one parent."""
        found = [s for s in members(snapshot, uid, 'Stage') if s['spec'].get('parentAdmission', {}).get('childKey') == key
                 and (parent is None or s['spec']['parentRef'].get('uid') == parent)]
        return found[0] if len(found) == 1 else None

    def acceptance(self, label, uid, find, accepted=stage_accepted):
        """Wait until find(snapshot) is accepted. A terminal result in its current subtree fails at once with its condition."""
        def check():
            s = self.snapshot()
            value = find(s)
            if value and accepted(value):
                return value
            found = value and terminal(s, uid, value['metadata']['uid'])
            if found:
                raise Terminal(label, found)
            return None
        return self.wait(label, check)

    def tasks_of(self, snapshot, stage_uid):
        return [t for t in snapshot['Task'] if (t['spec'].get('stageRef') or {}).get('uid') == stage_uid]

    def running_pod(self, snapshot, job_uid):
        for pod in snapshot['Pod']:
            if job_uid and any(o['uid'] == job_uid for o in pod['metadata'].get('ownerReferences', [])) \
                    and pod.get('status', {}).get('phase') == 'Running':
                states = [c for c in pod['status'].get('containerStatuses', []) if c.get('state', {}).get('running')]
                if states:
                    return dict(podUID=pod['metadata']['uid'], containerID=states[0].get('containerID', ''))
        return None

    def job_finished(self, snapshot, job_uid):
        job = next((j for j in snapshot['Job'] if j['metadata']['uid'] == job_uid), None)
        pods = [p for p in snapshot['Pod'] if any(o['uid'] == job_uid for o in p['metadata'].get('ownerReferences', []))]
        done = job and any(c.get('type') in ('Complete', 'Failed') and c.get('status') == 'True'
                           for c in job.get('status', {}).get('conditions', []))
        return bool(done) and all(p.get('status', {}).get('phase') in ('Succeeded', 'Failed') for p in pods)

    def lease_holder(self):
        lease = self.get('lease', LEADER_LEASE, '-n', self.target.namespace)
        return (lease or {}).get('spec', {}).get('holderIdentity', '')

    # -- commands

    def tide_output(self, *args):
        """Run the CLI and keep both its exit status and its combined output."""
        output = self.processes.call(['sh', '-c', '"$@" 2>&1; echo "tide-exit=$?"', 'sh', *self.tide_args(*args)],
                                     allow_nonzero=True, limit=65536).decode()
        body, _, status = output.rpartition('tide-exit=')
        return int(status.strip() or 1), body

    def delete_raw(self, path, uid, grace=None):
        options = dict(apiVersion='v1', kind='DeleteOptions', preconditions=dict(uid=uid), propagationPolicy='Background')
        if grace is not None:
            options['gracePeriodSeconds'] = grace
        self.kubectl('delete', '--raw', path, '-f', '-', input_bytes=shared.raw(options))

    def deployment(self):
        items = self.items('deployments', '-n', self.target.namespace, '-l', 'control-plane=controller-manager')
        if len(items) != 1:
            raise Failure('release has no single manager Deployment')
        return items[0]['metadata']['name']

    def manager_pods(self):
        return self.items('pods', '-n', self.target.namespace, '-l', 'control-plane=controller-manager')

    def manager_log(self, pod, *args):
        return self.kubectl('logs', '-n', self.target.namespace, pod['metadata']['name'], '-c', 'manager', '--tail=-1', *args,
                            limit=32 * 1024**2)

    def pod_log(self, pod, *args):
        return self.kubectl('logs', '-n', self.target.namespace, pod['metadata']['name'], '--all-containers', '--prefix', '--tail=-1', *args,
                            limit=32 * 1024**2)

    def keep_outgoing(self, pod):
        """Keep a manager Pod's log, and its previous container's, before the Pod is deleted."""
        uid = pod['metadata']['uid']
        for suffix, args in [('', ())] + ([('-previous', ('--previous',))] if restarts(pod) else []):
            try:
                self.write(f'manager-{uid}{suffix}.log', self.manager_log(pod, *args))
            except Failure as error:
                self.event('manager-log-lost', podUID=uid, previous=bool(suffix), error=str(error)[:300])

    def kill_manager(self):
        """Keep the Ready manager Pod's log, then delete it without a grace period. Returns its identity once it is gone."""
        pod = self.wait('ready manager', self.manager, ROLLOUT_SECONDS)
        name, uid = pod['metadata']['name'], pod['metadata']['uid']
        self.keep_outgoing(pod)
        self.delete_raw(f'/api/v1/namespaces/{self.target.namespace}/pods/{name}', uid, grace=0)
        self.wait('manager Pod removal', lambda: not any(p['metadata']['uid'] == uid for p in self.manager_pods()), 120)
        return dict(name=name, uid=uid)

    def await_manager(self, previous):
        pod = self.wait('replacement manager', lambda: (lambda p: p if p and p['metadata']['uid'] != previous['uid'] else None)(self.manager()),
                        ROLLOUT_SECONDS)
        container = next(c for c in pod['spec']['containers'] if c['name'] == 'manager')
        if container['image'] != self.target.images['manager']:
            raise Failure('replacement manager runs another image')
        return dict(name=pod['metadata']['name'], uid=pod['metadata']['uid'])

    def stop_manager(self):
        """Scale the release's own Deployment to zero and remove its Pod at once."""
        pod = self.wait('ready manager', self.manager, ROLLOUT_SECONDS)
        self.kubectl('scale', 'deployment/' + self.deployment(), '-n', self.target.namespace, '--replicas=0')
        for value in self.manager_pods():
            self.keep_outgoing(value)
            self.delete_raw(f"/api/v1/namespaces/{self.target.namespace}/pods/{value['metadata']['name']}", value['metadata']['uid'], grace=0)
        self.wait('manager stopped', lambda: not self.manager_pods(), 120)
        return dict(name=pod['metadata']['name'], uid=pod['metadata']['uid'])

    def start_manager(self, previous):
        self.kubectl('scale', 'deployment/' + self.deployment(), '-n', self.target.namespace, '--replicas=1')
        return self.await_manager(previous)

    def retain_once(self, procedure):
        """Keep a procedure's evidence at its first failure, recorded or raised: the earliest state is nearest its cause."""
        if procedure not in self.retained:
            self.retained.add(procedure)
            self.retain_failure(procedure)

    def retain_failure(self, procedure):
        """Record the failed procedure's conditions and keep every running manager's log and its objects before anything restarts it.

        Each part is kept on its own. A part that cannot be read is recorded as
        preserve-failed and never replaces the procedure's own failure.
        """
        try:
            self.event('diagnosis', procedure=procedure, diagnosis=self.diagnose())
        except Exception as failure:
            self.event('diagnosis', procedure=procedure, diagnosis=type(failure).__name__)

        def keep(name, read):
            try:
                self.write(name, read())
            except Exception as error:
                self.event('preserve-failed', procedure=procedure, file=name, error=f'{type(error).__name__}: {error}'[:300])
        try:
            pods = self.manager_pods()
        except Exception as error:
            pods = []
            self.event('preserve-failed', procedure=procedure, file=procedure + '-manager-*.log', error=f'{type(error).__name__}: {error}'[:300])
        # A container restart, such as a lost leader election, keeps its log only as --previous.
        self.event('manager-restarts', procedure=procedure, managers=[
            dict(pod=pod['metadata']['uid'], restartCount=status.get('restartCount', 0), lastState=status.get('lastState', {}))
            for pod in pods for status in pod.get('status', {}).get('containerStatuses', []) if status.get('name') == 'manager'])
        for pod in pods:
            name = f"{procedure}-manager-{pod['metadata']['uid']}"
            keep(name + '.log', lambda pod=pod: self.manager_log(pod))
            if restarts(pod):
                keep(name + '-previous.log', lambda pod=pod: self.manager_log(pod, '--previous'))
        # The dashboard's request log holds the status and duration of every accounting read.
        try:
            dashboards = self.items('pods', '-n', self.target.namespace, '-l', 'app.kubernetes.io/name=tide-dashboard')
        except Exception as error:
            dashboards = []
            self.event('preserve-failed', procedure=procedure, file=procedure + '-dashboard-*.log', error=f'{type(error).__name__}: {error}'[:300])
        for pod in dashboards:
            name = f"{procedure}-dashboard-{pod['metadata']['uid']}"
            keep(name + '.log', lambda pod=pod: self.pod_log(pod))
            if any(status.get('restartCount') for status in container_statuses(pod)):
                keep(name + '-previous.log', lambda pod=pod: self.pod_log(pod, '--previous'))

        snapshot = {}

        def objects():
            snapshot.update(self.snapshot())
            return shared.raw({k: snapshot[k] for k in ('Project', 'Stage', 'Task', 'Job')})
        keep(procedure + '-objects.json', objects)
        # A failed worker Job's own output is only in its Pod's log until the Job is collected.
        for job, pod in failed_worker_pods(snapshot):
            name = f"{procedure}-pod-{pod['metadata']['uid']}"
            self.event('worker-log', procedure=procedure, job=job['metadata']['name'], pod=pod['metadata']['name'], podUID=pod['metadata']['uid'])
            keep(name + '.log', lambda pod=pod: self.pod_log(pod))
            if any(status.get('restartCount', 0) for status in container_statuses(pod)):
                keep(name + '-previous.log', lambda pod=pod: self.pod_log(pod, '--previous'))

    def lose_job(self, job_uid):
        """Remove one Job, then kill its Pods without grace, so its work cannot finish.

        The Job goes first, so its controller cannot replace a killed Pod; a zero grace
        period shortens the deletion that garbage collection already started.
        """
        pods = [p for p in self.snapshot()['Pod'] if any(o['uid'] == job_uid for o in p['metadata'].get('ownerReferences', []))]
        return self.delete_job(job_uid, kill=pods)

    def delete_job(self, job_uid, kill=()):
        """Remove one Job by UID, as the TTL controller would, and wait until it and its Pods are gone."""
        snapshot = self.snapshot()
        job = next((j for j in snapshot['Job'] if j['metadata']['uid'] == job_uid), None)
        if job is None:
            raise Failure('Job to delete is absent')
        self.delete_raw(f"/apis/batch/v1/namespaces/{self.target.namespace}/jobs/{job['metadata']['name']}", job_uid)
        for pod in kill:
            try:
                self.delete_raw(f"/api/v1/namespaces/{self.target.namespace}/pods/{pod['metadata']['name']}", pod['metadata']['uid'], grace=0)
            except Failure:
                pass

        def gone():
            s = self.snapshot()
            return not any(j['metadata']['uid'] == job_uid for j in s['Job']) and not any(
                any(o['uid'] == job_uid for o in p['metadata'].get('ownerReferences', [])) for p in s['Pod'])
        self.wait('Job removal', gone, 180)
        return job['metadata']['name']

    # -- fixture repository

    def publish(self, label, commits, start='main'):
        """Commit reviewed files on a new branch of the fixture remote, starting from start. Returns each commit SHA in order."""
        ns, repository = self.target.namespace, self.root / ('git-' + label)
        repo = 'deployment/repo'

        def git(*args):
            return self.call('git', ['git', '-C', str(repository), '-c', 'user.name=Fixture', '-c',
                                     'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false',
                                     '-c', 'core.hooksPath=/dev/null', *args]).decode().strip()
        bundle = self.kubectl('exec', '-n', ns, repo, '--', 'git', '--git-dir=/srv/git/repo.git', 'bundle', 'create',
                              '-', 'refs/heads/' + start, limit=1024**2)
        self.write(label + '-seed.bundle', bundle)
        self.call('git clone', ['git', 'clone', '-q', '-b', start, str(self.root / (label + '-seed.bundle')), str(repository)])
        if start != 'main':
            git('checkout', '-qB', 'main')
        result = []
        for message, files in commits(result):
            for path, data in files.items():
                (repository / path).parent.mkdir(parents=True, exist_ok=True)
                (repository / path).write_bytes(data)
                git('add', path)
            git('commit', '-qm', 'qualification: ' + message)
            result.append(git('rev-parse', 'HEAD'))
        branch = self.published_branch(label)
        git('bundle', 'create', str(self.root / (label + '.bundle')), 'main')
        self.kubectl('exec', '-i', '-n', ns, repo, '--', 'sh', '-c',
                     f'cat > /tmp/{label}.bundle && git --git-dir=/srv/git/repo.git fetch -q /tmp/{label}.bundle main:refs/heads/{branch}',
                     input_bytes=(self.root / (label + '.bundle')).read_bytes())
        return result

    def published_branch(self, label):
        return f'qualification/{self.run_id}/{label}'

    def pending_project(self, name, goal, files):
        """Create a Project whose base does not exist yet, so its UID can be bound into reviewed files first."""
        spec = project_spec(self.target, goal, files, base_ref=f'qualification/{self.run_id}/pending-{name}')
        manifest = self.write(name + '.json', shared.raw(qualify.tide_object('Project', name, self.target.namespace, spec)))
        self.call('tide apply', self.tide_args('apply', '-f', str(manifest)))

        def held():
            project = self.project(name, self.stage_task_snapshot())
            c = condition(project, 'CloneFailed')
            return project if (c.get('status'), c.get('reason')) == ('True', 'BaseRefUnresolvable') else None
        return self.wait('unresolvable base hold ' + name, held, 300)

    def release_project(self, name, project, commit, roots=None):
        """Point the held Project at its reviewed base. The resource version makes the edit exact."""
        spec = dict(git=dict(baseRef=commit))
        if roots:
            spec['stageRootManifest'] = roots
        patch = dict(metadata=dict(resourceVersion=project['metadata']['resourceVersion']), spec=spec)
        self.kubectl('patch', 'project', name, '-n', self.target.namespace, '--type', 'merge', '-p', json.dumps(patch))

        def cloned():
            git = self.project(name, self.stage_task_snapshot()).get('status', {}).get('git', {})
            return git if git.get('cloneComplete') and git.get('baseSHA') == commit else None
        return self.wait('reviewed base clone ' + name, cloned, 300)

    def apply_project(self, name, goal, files):
        spec = project_spec(self.target, goal, files)
        manifest = self.write(name + '.json', shared.raw(qualify.tide_object('Project', name, self.target.namespace, spec)))
        self.call('tide apply', self.tide_args('apply', '-f', str(manifest)))
        return self.project(name, self.stage_task_snapshot())['metadata']['uid']

    def plan_digest(self, request):
        binary = self.digest_binary
        if not binary.is_file():
            raise Failure('plan digest helper is not built')
        output = self.call('plan digest', [str(binary)], input_bytes=shared.raw(request), seconds=60)
        digest = output.decode().strip()
        if len(digest) != 64:
            raise Failure('plan digest helper returned no digest')
        return digest

    def settled(self, name, unknown, accepted=True):
        """Wait for quiet exact accounting and return the observation; a timeout records the last one.

        Without acceptance, the same receipts must stay settled for the quiet window.
        A quiet Project with an accounting problem whose receipts, acceptance,
        conditions and problems stay the same for the quiet window, with budget and
        history read on every poll, cannot change any more: it fails then with that
        observation instead of at the step bound. A failed snapshot restarts that
        window. A dashboard read that keeps failing with the same cause, with
        everything else unchanged, fails the same way after UNOBSERVABLE_SECONDS,
        unless acceptance is awaited and has not come.
        """
        last, stable, final = {}, {}, {}

        def exact():
            try:
                snapshot = self.snapshot()
            except Unavailable:
                final.clear()
                raise
            project = self.project(name, snapshot)
            uid = project['metadata']['uid']
            now, is_accepted = self.processes.clock(), project_accepted(project)
            if not quiet(snapshot, uid):
                last.update(accepted=is_accepted, quiet=False)
                stable.clear()
                final.clear()
                return None
            (budget, budget_error), (history, history_error) = self.budget(name, uid), self.history(name, uid)
            passed, observed = settlement(snapshot, project, budget, unknown, history)
            observed.update({k: v for k, v in (('budgetError', budget_error), ('historyError', history_error)) if v})
            observed['accepted'] = is_accepted
            last.update(observed, quiet=True)
            signature = sorted((r['id'], r['state'], r['cents']) for r in receipts(snapshot, uid))
            if accepted:
                if passed and is_accepted:
                    return observed
            else:
                if stable.get('signature') != signature:
                    stable.update(signature=signature, since=now)
                if passed and now - stable['since'] >= self.quiet_seconds:
                    return observed
            # Exact accounting awaiting acceptance is never final: a slow
            # outcome dispatch looks the same until its Job appears. An
            # unobservable read is final only once it keeps its cause past
            # UNOBSERVABLE_SECONDS, and only when acceptance cannot still come.
            unobservable = budget is None or history is None
            if not observed['problems'] or unobservable and accepted and not is_accepted:
                final.clear()
                return None
            key = (signature, is_accepted, observed['problems'], conditions(snapshot, uid), budget_error, history_error)
            if final.get('key') != key:
                final.update(key=key, since=now)
            elif now - final['since'] >= (UNOBSERVABLE_SECONDS if unobservable else self.quiet_seconds):
                raise Final(dict(observed, final=True, quietSeconds=round(now - final['since'], 1)))
            return None
        try:
            return True, self.wait('exact settlement ' + name, exact)
        except Final as outcome:
            return False, outcome.observed
        except Failure as error:
            return False, dict(last, error=str(error))

    def track_dispatches(self, uid, seen):
        """Observer: every Job UID and charge each execution ID ever showed."""
        def observe(snapshot):
            for r in receipts(snapshot, uid):
                row = seen.setdefault(r['id'], dict(jobs=set(), charges=set(), role=r['role']))
                if r['jobUID']:
                    row['jobs'].add(r['jobUID'])
                if r['settled']:
                    row['charges'].add(r['cents'])
        return observe

    # -- A08

    def a08(self):
        name = 'flow-a08'
        # The revision 1 executor runs until Draining is seen; every other executor except the culled one answers at once.
        self.gates(inspect=False, culled=False, plain=True)
        pending = self.pending_project(name, 'PARALLEL_DEPTH_ROOT', ('first', 'third', 'second'))
        uid = pending['metadata']['uid']
        base, replacement = self.a08_base(pending)
        self.release_project(name, self.project(name, self.stage_task_snapshot()), base)
        seen = {}
        self.observers.append(self.track_dispatches(uid, seen))
        try:
            self.a08_branch(name, uid, replacement, seen)
        finally:
            self.observers.clear()

    def a08_base(self, pending):
        """Commit both reviewed left-branch replacements before the base exists.

        A replacement names its Project UID. These two need no runtime UIDs, so
        they are committed into the base, which the run branch already contains.
        """
        uid = pending['metadata']['uid']
        policy = verification(('first',))
        # Only the policy layers and the Project UID enter the digest. The
        # default root has no policy and the replaced Stage's layer is replaced.
        chain = [dict(metadata=dict(name='root', uid='root')), dict(metadata=dict(name='shallow', uid='shallow'))]

        def commits(done):
            # Revision 2 runs until the cull deletes its Job: its hold is never released.
            prompts = {f'a08/r{n}/first.md': task_prompt('first', inspect=n == 2, hold='culled' if n == 2 else None).encode() for n in (2, 3)}
            plans = {f'a08/r{n}/children.json': shared.raw(dict(manifestVersion=1, childMode='tasks', children=[task_child('first', f'a08/r{n}/first.md')]))
                     for n in (2, 3)}
            notes = {f'a08/r{n}/plan.json': json.dumps(f'Revision {n} of the left branch rewrites first.txt.').encode() for n in (2, 3)}
            yield 'reviewed left branch plans', {**prompts, **plans, **notes}
            replacements = {}
            for n in (2, 3):
                plan = dict(revision=n, childMode='tasks', digest='0' * 64,
                            artifact=artifact(f'a08/r{n}/plan.json', done[0], notes[f'a08/r{n}/plan.json'], uid),
                            childrenManifest=artifact(f'a08/r{n}/children.json', done[0], plans[f'a08/r{n}/children.json'], uid),
                            acceptance=[dict(id=f'left-r{n}', description='first.txt passes its independent check.')])
                proposal = dict(title='shallow', goal='PARALLEL_DEPTH_FIRST', policy=policy, plan=plan)
                plan['digest'] = self.plan_digest(dict(project=pending, ancestors=chain, proposal=proposal,
                                                       manifest=json.loads(plans[f'a08/r{n}/children.json'])))
                replacements[f'a08/r{n}/replacement.json'] = shared.raw(proposal)
            yield 'reviewed left branch replacements', replacements
        _, base = self.publish('a08', commits)
        reviewed = self.root / 'git-a08'

        def replacement(n):
            return artifact(f'a08/r{n}/replacement.json', base, (reviewed / f'a08/r{n}/replacement.json').read_bytes(), uid)
        return base, replacement

    def left(self, snapshot, uid):
        root = self.root_stage(snapshot, uid)
        return root and self.child(snapshot, uid, 'shallow', root['metadata']['uid'])

    def running_executor(self, name, uid, revision):
        """The left branch's executor for one revision while its container runs."""
        def running():
            s = self.snapshot()
            scope = self.left(s, uid)
            if not scope:
                return None
            for task in self.tasks_of(s, scope['metadata']['uid']):
                e = task.get('status', {}).get('stageExecution') or {}
                pod = task['spec']['stageRef'].get('revision') == revision and self.running_pod(s, e.get('jobUID'))
                if pod and e.get('state') == 'Running':
                    return s, scope, task, dict(pod, id=e['id'], jobUID=e['jobUID'])
            return None
        return self.wait(f'left branch revision {revision} executor', running)

    def rescope(self, scope, request, mode, replacement, reason, replacement_ref=None):
        """Preview, then force. A replacement_ref asks the manager to retain the commit from that remote branch first.

        The CLI fences the inspected generation and admitted revision key, not the
        resourceVersion a running Stage's status moves on its own, and rereads
        through status-only races itself. A refusal therefore means the
        inspected spec or revision changed, and is reported, not retried.
        """
        key = scope['status']['admittedRevision']['key']
        args = ['rescope', 'stage/' + scope['metadata']['name'], '--expected-uid', scope['metadata']['uid'],
                '--project-uid', scope['spec']['projectRef']['uid'], '--generation', str(scope['metadata']['generation']),
                '--revision', str(key['revision']), '--digest', key['planDigest'], '--to-revision', str(key['revision'] + 1),
                '--request-id', request, '--mode', mode, '--reason', reason, '--replacement', json.dumps(replacement, separators=(',', ':'))]
        if replacement_ref:
            args += ['--replacement-ref', replacement_ref]
        preview = self.tide_output(*args, '--dry-run')
        applied = self.tide_output(*args, '--force') if preview[0] == 0 else (None, 'not attempted')
        return dict(preview=dict(exit=preview[0], output=preview[1][-2000:]), force=dict(exit=applied[0], output=applied[1][-2000:]),
                    fromRevision=key['revision'])

    def applied(self, check, cli):
        """A refused rescope never reaches the state a later wait expects: fail now, keeping the CLI output."""
        if cli['force']['exit'] != 0:
            self.record('A08', check, False, cli=cli)
            raise Failure(f'{check}: rescope was not applied: ' + (cli['force']['output'] if cli['force']['exit'] is not None else cli['preview']['output']))

    def rescope_state(self, name, uid, state, revision=None):
        def reached():
            s = self.snapshot()
            scope = self.left(s, uid)
            status = (scope or {}).get('status', {})
            if (status.get('rescope') or {}).get('state') != state:
                return None
            if revision is not None and (status.get('admittedRevision') or {}).get('key', {}).get('revision') != revision:
                return None
            return s, scope
        return self.wait(f'left branch rescope {state}', reached)

    def join_hold(self, snapshot, uid, left_uid, pinned):
        """The join's current pin on the left branch and its prerequisite hold."""
        root = self.root_stage(snapshot, uid)
        join = root and self.child(snapshot, uid, 'join', root['metadata']['uid'])
        if not join:
            return None
        pins = [p for p in join['spec'].get('executionDependencies', []) if p['target']['uid'] == left_uid]
        conditions = [dict(owner='Stage/' + join['metadata']['name'], type=t, reason=condition(join, t).get('reason'))
                      for t in ('PlannerIntentReady', 'Ready')]
        for task in self.tasks_of(snapshot, join['metadata']['uid']):
            conditions.append(dict(owner='Task/' + task['metadata']['name'], type='StageDispatchReady',
                                   reason=condition(task, 'StageDispatchReady').get('reason')))
        started = [t['metadata']['name'] for t in self.tasks_of(snapshot, join['metadata']['uid'])
                   if (t.get('status', {}).get('stageExecution') or {}).get('dispatchStartedAt')]
        held = any(c['reason'] == 'PrerequisiteRevisionChanged' for c in conditions)
        return dict(join=join, pins=pins, conditions=conditions, started=started,
                    passed=held and [p['revision'] for p in pins] == [pinned] and not started)

    def a08_branch(self, name, uid, replacement, seen):
        snapshot, scope, task, work = self.running_executor(name, uid, 1)
        request = f'a08-drain-{self.run_id}'
        drain = self.rescope(scope, request, 'drain', replacement(2), 'Qualification drains the running left branch.')
        self.applied('drain-requested', drain)
        recorded = self.left(self.snapshot(), uid)['spec'].get('rescope') or {}
        self.record('A08', 'drain-requested', drain['preview']['exit'] == 0 and 'affects' in drain['preview']['output']
                    and drain['force']['exit'] == 0 and recorded.get('requestID') == request and recorded.get('mode') == 'drain',
                    cli=drain, recorded=recorded)

        def draining():
            s = self.snapshot()
            current = self.left(s, uid)
            if ((current or {}).get('status', {}).get('rescope') or {}).get('state') != 'Draining':
                return None
            job = next((j for j in s['Job'] if j['metadata']['uid'] == work['jobUID']), None)
            return dict(jobUID=job and job['metadata']['uid'], deleting=bool(job and job['metadata'].get('deletionTimestamp')),
                        pod=self.running_pod(s, work['jobUID']))
        try:
            during = self.wait('left branch draining', draining, 120)
            self.record('A08', 'drain-keeps-inflight', during['jobUID'] == work['jobUID'] and not during['deleting']
                        and during['pod'] == {k: work[k] for k in ('podUID', 'containerID')}, before=work, during=during)
        except Failure as error:
            self.record('A08', 'drain-keeps-inflight', False, before=work, error=str(error))
        finally:
            self.gates(inspect=True)

        s, scope = self.rescope_state(name, uid, 'Complete', 2)
        old = next(r for r in receipts(s, uid) if r['id'] == work['id'])
        unknown_before = self.project(name, s)['status'].get('budget', {}).get('unknownCostDispatches', 0)
        self.record('A08', 'drain-settles-known', old['state'] == 'Completed' and old['settled'] and type(old['cents']) is int
                    and old['jobUID'] == work['jobUID'] and seen[work['id']]['jobs'] == {work['jobUID']}
                    and unknown_before == 0, receipt=old, unknownCostDispatches=unknown_before)
        tasks = self.tasks_of(s, scope['metadata']['uid'])
        fresh = [t for t in tasks if t['spec']['stageRef'].get('revision') == 2]
        superseded = scope['status'].get('superseded', [])
        self.record('A08', 'drain-complete', any(t['metadata']['uid'] == task['metadata']['uid'] for t in tasks)
                    and len(fresh) == 1 and fresh[0]['metadata']['uid'] != task['metadata']['uid']
                    and [v['request']['mode'] for v in superseded] == ['drain'],
                    oldTask=task['metadata']['uid'], newTasks=[t['metadata']['uid'] for t in fresh],
                    superseded=[v['request']['requestID'] for v in superseded], rescope=scope['status'].get('rescope'))
        try:
            hold = self.wait('join prerequisite hold', lambda: (lambda h: h if h and h['passed'] else None)(
                self.join_hold(self.snapshot(), uid, scope['metadata']['uid'], 1)), 180)
        except Failure as error:
            hold = dict(self.join_hold(self.snapshot(), uid, scope['metadata']['uid'], 1) or {}, passed=False, error=str(error))
        self.record('A08', 'join-pinned', hold['passed'], **{k: v for k, v in hold.items() if k != 'join'})

        s, scope, task, work = self.running_executor(name, uid, 2)
        cull = self.rescope(scope, f'a08-cull-{self.run_id}', 'cull', replacement(3), 'Qualification culls the replacement in flight.')
        self.applied('cull-terminates', cull)
        s, scope = self.rescope_state(name, uid, 'Complete', 3)
        ended = next(r for r in receipts(s, uid) if r['id'] == work['id'])
        project = self.project(name, s)
        self.record('A08', 'cull-terminates', cull['force']['exit'] == 0 and ended['state'] == 'Unknown' and ended['settled']
                    and ended['cents'] == ended['reservationCents'] and ended['jobUID'] == work['jobUID']
                    and not any(j['metadata']['uid'] == work['jobUID'] for j in s['Job'])
                    and project['status']['budget'].get('unknownCostDispatches') == 1,
                    cli=cull, receipt=ended, unknownCostDispatches=project['status']['budget'].get('unknownCostDispatches'))
        superseded = scope['status'].get('superseded', [])
        self.record('A08', 'cull-complete', [v['request']['mode'] for v in superseded] == ['drain', 'cull']
                    and len([t for t in self.tasks_of(s, scope['metadata']['uid']) if t['spec']['stageRef'].get('revision') == 3]) == 1,
                    superseded=[dict(mode=v['request']['mode'], revision=v['admission']['key']['revision']) for v in superseded],
                    rescope=scope['status'].get('rescope'))
        self.a08_join(name, uid, scope, seen)

    def a08_join(self, name, uid, left, seen):
        """Re-pin the join through the CLI. Its replacement names live UIDs, so it is authored now.

        It is pushed to a branch descending from the Project base, and the CLI
        asks the manager to retain it from there without moving the run branch.
        """
        s = self.snapshot()
        root = self.root_stage(s, uid)
        try:
            self.acceptance('right branch acceptance', uid, lambda s: self.child(s, uid, 'deep', root['metadata']['uid']))
        except Terminal as error:
            self.record('A08', 'sibling-unaffected', False, terminal=error.observed)
            self.record('A08', 'join-recovers', False, reason='the right branch cannot be accepted, so neither can the join')
            self.a08_accept(name, False)
            return
        s = self.snapshot()
        right = self.child(s, uid, 'deep', root['metadata']['uid'])
        right_rows = [r for r in receipts(s, uid) if r['id'] in seen and r['ownerUID'] in self.subtree(s, uid, right['metadata']['uid'])]
        self.record('A08', 'sibling-unaffected', stage_accepted(right) and bool(right_rows)
                    and all(r['state'] == 'Completed' and len(seen[r['id']]['jobs']) <= 1 for r in right_rows),
                    receipts=[dict(id=r['id'], state=r['state'], cents=r['cents']) for r in right_rows])
        join = self.child(s, uid, 'join', root['metadata']['uid'])
        project = self.project(name, s)
        result = {}
        try:
            # The replacement pins the left branch as accepted at its culled-to revision, so that acceptance is observed first.
            culled_to = left['status']['admittedRevision']['key']['revision']
            left = self.acceptance('left branch acceptance', uid, lambda s: self.left(s, uid),
                                   lambda v: stage_accepted(v) and v['status']['admittedRevision']['key']['revision'] == culled_to)
            result['pins'] = pins = [dict(target=dict(kind='Stage', name=v['metadata']['name'], uid=v['metadata']['uid']),
                                          revision=v['status']['admittedRevision']['key']['revision'], evidence='accepted') for v in (right, left)]
            key = join['status']['admittedRevision']['key']
            revision = key['revision'] + 1
            plan_path, children_path = f'a08/join-r{revision}/plan.json', f'a08/join-r{revision}/children.json'
            prompt = task_prompt('second').encode()
            children = shared.raw(dict(manifestVersion=1, childMode='tasks', children=[task_child('second', f'a08/join-r{revision}/second.md')]))
            note = json.dumps('The join re-pins both accepted branches.').encode()
            chain = [v for v in (root, join)]

            def commits(done):
                yield 'reviewed join plan', {f'a08/join-r{revision}/second.md': prompt, children_path: children, plan_path: note}
                plan = dict(revision=revision, childMode='tasks', digest='0' * 64,
                            artifact=artifact(plan_path, done[0], note, uid), childrenManifest=artifact(children_path, done[0], children, uid),
                            acceptance=[dict(id='join', description='second.txt passes with both accepted inputs.')])
                proposal = dict(title='join', goal='PARALLEL_DEPENDENT', policy=verification(('second',)), executionDependencies=pins, plan=plan)
                plan['digest'] = self.plan_digest(dict(project=project, ancestors=chain, proposal=proposal, manifest=json.loads(children)))
                yield 'reviewed join replacement', {f'a08/join-r{revision}/replacement.json': shared.raw(proposal)}
            _, commit = self.publish('a08-join', commits, start=self.published_branch('a08'))
            data = (self.root / 'git-a08-join' / f'a08/join-r{revision}/replacement.json').read_bytes()
            result['cli'] = self.rescope(join, f'a08-join-{self.run_id}', 'drain', artifact(f'a08/join-r{revision}/replacement.json', commit, data, uid),
                                         'Qualification re-pins the join to the accepted branches.',
                                         replacement_ref='refs/heads/' + self.published_branch('a08-join'))

            def recovered():
                current = self.child(self.snapshot(), uid, 'join', root['metadata']['uid'])
                return current if ((current or {}).get('status', {}).get('rescope') or {}).get('state') == 'Complete' else None
            if result['cli']['force']['exit'] == 0:
                current = self.wait('join rescope Complete', recovered)
                result['accepted'] = stage_accepted(self.acceptance('join acceptance', uid, lambda s: self.child(s, uid, 'join', root['metadata']['uid'])))
                result['revision'] = current['status']['admittedRevision']['key']['revision']
        except Terminal as error:
            result.update(error=str(error), terminal=error.observed)
        except Failure as error:
            result['error'] = str(error)
        recovered = self.record('A08', 'join-recovers', result.get('accepted') is True
                                and result.get('revision') == join['status']['admittedRevision']['key']['revision'] + 1, **result)
        self.a08_accept(name, recovered)

    def a08_accept(self, name, recovered):
        """Root and Project acceptance needs the re-pinned join, so without it nothing is awaited."""
        if not recovered:
            self.record('A08', 'accepted-exact', False, reason='join-recovers failed, so the Project cannot be accepted')
            return
        passed, observed = self.settled(name, unknown=1)
        self.record('A08', 'accepted-exact', passed and observed.get('accepted') is True, **observed)

    def subtree(self, snapshot, uid, top):
        """UIDs of one Stage, its descendant Stages and their Tasks."""
        stages, changed = {top}, True
        while changed:
            more = {s['metadata']['uid'] for s in members(snapshot, uid, 'Stage') if s['spec']['parentRef'].get('uid') in stages}
            changed = not more <= stages
            stages |= more
        return stages | {t['metadata']['uid'] for t in members(snapshot, uid, 'Task') if (t['spec'].get('stageRef') or {}).get('uid') in stages}

    # -- A09

    def limited_project(self, name, goal, files, limits):
        """A Project whose single root Stage carries the requested ancestor limits."""
        pending = self.pending_project(name, goal, files)
        uid = pending['metadata']['uid']
        roots = shared.raw(dict(manifestVersion=1, childMode='stages', children=[
            dict(childKey='root', spec=dict(title='Limited root', goal=goal, concurrency=limits))]))
        (commit,) = self.publish(name, lambda done: iter([('limited root', {'roots.json': roots})]))
        self.release_project(name, self.project(name, self.stage_task_snapshot()), commit, artifact('roots.json', commit, roots, uid))
        return uid

    def watch_limits(self, uid, limits, state):
        """Observer: largest occupancy per limited role and every contended hold, across every snapshot."""
        def observe(snapshot):
            root = self.root_stage(snapshot, uid)
            if not root:
                return
            state['snapshots'] += 1
            for role, names in occupancy(snapshot, uid).items():
                if role in limits:
                    state['max'][role] = max(state['max'].get(role, 0), len(names))
                    if len(names) > limits[role]:
                        state['violations'].append(dict(role=role, occupants=names))
            for hold in contended(snapshot, uid, root['metadata']['name']):
                state['holds'].setdefault(hold['role'], hold)
        return observe

    def a09(self):
        limits = dict(planner=1, executor=1, verifier=1)
        first = dict(snapshots=0, max={}, violations=[], holds={})
        second = dict(snapshots=0, max={}, violations=[], holds={})
        restarts = {}
        # The holding executor runs until the driver deletes it, so it cannot finish first.
        self.gates(plain=False)
        try:
            uid = self.limited_project('flow-a09-exec', 'PARALLEL_ROOT', ('first', 'third', 'second'), limits)
            self.observers.append(self.watch_limits(uid, limits, first))
            restarts['executor'], lost = self.a09_lost_job('flow-a09-exec', uid)
            exact_first = self.settled('flow-a09-exec', unknown=1, accepted=False)
        finally:
            self.observers.clear()
        # Two independent branches share the root's one verifier slot: deep's leaf and
        # shallow each check one Task, then deep's three outcomes and shallow's one follow.
        # Both executors wait until both are bound, so neither branch verifies alone. The
        # first check holds the slot on the closed check seat until the manager restarts.
        self.gates(plain=False, inspect=False)
        self.seats(check=False)
        try:
            uid = self.limited_project('flow-a09-verify', 'PARALLEL_DEPTH_ROOT', ('first', 'third', 'second'), dict(verifier=1))
            self.observers.append(self.watch_limits(uid, dict(verifier=1), second))
            self.a09_paired_executors(uid)
            restarts['verifier'] = self.a09_held_check('flow-a09-verify', uid, second)
            self.a09_held_outcome(uid)
            exact_second = self.settled('flow-a09-verify', unknown=0)
        finally:
            self.observers.clear()
            self.seats(check=True, outcome=True)
        holds = {**second['holds'], **first['holds']}
        for role in ('planner', 'executor', 'taskcheck', 'outcome'):
            self.record('A09', role + '-hold', role in holds, hold=holds.get(role))
        self.record('A09', 'limits-invariant', first['snapshots'] > 0 and second['snapshots'] > 0
                    and not first['violations'] and not second['violations'],
                    executionProject=dict(first, holds=sorted(first['holds'])), verificationProject=dict(second, holds=sorted(second['holds'])))
        self.record('A09', 'lost-job-unknown', lost['passed'], **lost)
        self.record('A09', 'restart-preserves-limits', all(r.get('passed') for r in restarts.values()) and len(restarts) == 2, **restarts)
        self.record('A09', 'exact-settlement', exact_first[0] and exact_second[0] and exact_second[1].get('accepted') is True,
                    executionProject=exact_first[1], verificationProject=exact_second[1])

    def contention(self, uid, role, seconds=STEP_SECONDS):
        """A snapshot with a contended hold for one role, its holder and the held owner."""
        def found():
            s = self.snapshot()
            root = self.root_stage(s, uid)
            hold = root and next((h for h in contended(s, uid, root['metadata']['name']) if h['role'] == role), None)
            return hold and (s, hold)
        return self.wait(role + ' contention', found, seconds)

    def a09_lost_job(self, name, uid):
        """Delete the running executor that holds the slot while no manager runs, then restart the manager.

        The manager stops as soon as the holder's Job is bound, usually before its container
        starts, and the Job is deleted at the first poll that shows that container running. A
        holder that finished first is a completed dispatch, not a lost one, and fails the check.
        Its hold stays closed until the holder settles.
        """
        snapshot, hold = self.contention(uid, 'executor')
        holder = next(r for r in receipts(snapshot, uid) if r['role'] == 'executor' and r['owner'] in hold['occupiedBy'])

        def bound():
            s = self.snapshot()
            r = next(r for r in receipts(s, uid) if r['id'] == holder['id'])
            return r if boundary(r) == 'bound' and not self.job_finished(s, r['jobUID']) else None
        holder = self.wait('bound holding executor', bound)
        previous = self.stop_manager()

        def started():
            s = self.snapshot()
            if self.running_pod(s, holder['jobUID']):
                return dict(running=True, receipt=next(r for r in receipts(s, uid) if r['id'] == holder['id']))
            return self.job_finished(s, holder['jobUID']) and dict(running=False, receipt=next(r for r in receipts(s, uid) if r['id'] == holder['id']))
        at_deletion = self.wait('holding executor container', started)
        self.lose_job(holder['jobUID'])
        outage = at_deletion['receipt']
        replacement = self.start_manager(previous)
        unknown = self.wait('lost executor settlement', lambda: (lambda r: r if r['settled'] else None)(
            next(r for r in receipts(self.snapshot(), uid) if r['id'] == holder['id'])))
        # A force-deleted Pod leaves the API before the kubelet stops its container,
        # which can still finish through a released hold. The hold opens only after
        # the holder settles, for the sibling that waited on its slot.
        self.gates(plain=True)
        held_owner = hold['owner']

        def sibling():
            r = next((r for r in receipts(self.snapshot(), uid) if r['role'] == 'executor' and r['owner'] == held_owner), None)
            return r if r and r['settled'] else None
        try:
            follower = self.wait('held executor completion', sibling)
        except Failure as error:
            follower = dict(error=str(error))
        project = self.project(name, self.snapshot())
        lost = dict(holder=holder['id'], outageBoundary=boundary(outage), holderRunningAtDeletion=at_deletion['running'], receipt=unknown,
                    unknownCostDispatches=project['status'].get('budget', {}).get('unknownCostDispatches'))
        lost['passed'] = lost['holderRunningAtDeletion'] and lost['outageBoundary'] == 'bound' and unknown['state'] == 'Unknown' \
            and unknown['cents'] == unknown['reservationCents'] \
            and unknown['jobUID'] == holder['jobUID'] and lost['unknownCostDispatches'] == 1
        order = dict(manager=dict(previous=previous['uid'], replacement=replacement['uid']), held=held_owner, follower=follower,
                     holderFinishedAt=unknown['finishedAt'])
        order['passed'] = previous['uid'] != replacement['uid'] and follower.get('state') == 'Completed' \
            and bool(follower.get('dispatchStartedAt')) and bool(unknown['finishedAt']) \
            and parse_time(follower['dispatchStartedAt']) >= parse_time(unknown['finishedAt'])
        return order, lost

    def a09_paired_executors(self, uid):
        """Release both branch executors together once each is bound.

        The shallow executor is bound first and waits while the deep branch plans
        three more levels; its eight INSPECT requests outlast that by far. The wait
        ends early only once the Project stops moving (BRANCH_BIND_SECONDS).
        """
        def bound():
            rows = [r for r in receipts(self.snapshot(), uid) if r['role'] == 'executor' and r['jobUID']]
            return rows if len(rows) >= 2 else None
        rows = self.wait('both branch executors bound', bound, BRANCH_BIND_SECONDS, moving=uid)
        self.gates(plain=True, inspect=True)
        return rows

    def a09_held_check(self, name, uid, state):
        """Restart the manager while a Task check is held, then show the held check waited for its holder."""
        snapshot, hold = self.contention(uid, 'taskcheck')
        holder = next(r for r in receipts(snapshot, uid) if r['role'] in ('taskcheck', 'outcome') and r['owner'] in hold['occupiedBy'])
        previous = self.kill_manager()
        replacement = self.await_manager(previous)
        # The holder answers only after the restart. Outcomes are held from now on, so the first
        # branch's outcome keeps the verifier limit while the other branch's outcome waits for it.
        self.seats(outcome=False, check=True)

        def done():
            rows = receipts(self.snapshot(), uid)
            first = next(r for r in rows if r['id'] == holder['id'])
            held = next((r for r in rows if r['role'] == 'taskcheck' and r['owner'] == hold['owner']), None)
            return first['settled'] and held and held['settled'] and (first, held)
        try:
            first, held = self.wait('held check completion', done)
        except Failure as error:
            return dict(passed=False, error=str(error))
        return dict(manager=dict(previous=previous['uid'], replacement=replacement['uid']), holder=first, held=held,
                    passed=previous['uid'] != replacement['uid'] and bool(first['finishedAt']) and bool(held['dispatchStartedAt'])
                    and parse_time(held['dispatchStartedAt']) >= parse_time(first['finishedAt']))

    def a09_held_outcome(self, uid):
        """Open the outcome seat once an outcome holds on the verifier limit, or once a held outcome has run out by itself."""
        try:
            self.contention(uid, 'outcome', HELD_OUTCOME_SECONDS)
        except Failure as error:
            self.event('outcome-contention-unseen', error=str(error)[:300])
        finally:
            self.seats(outcome=True)

    # -- A10

    def interrupt_at(self, uid, wanted, seconds=STEP_SECONDS):
        """Kill the manager when a receipt first shows one boundary, and read that receipt while no leader exists."""
        attempts, tried, end = [], set(), self.processes.clock() + seconds
        pod = self.wait('ready manager', self.manager, ROLLOUT_SECONDS)
        while self.processes.clock() < end:
            self.processes.check()
            try:
                snapshot = self.stage_task_snapshot()
            except Unavailable:
                self.sleep(.2)
                continue
            project = next((p for p in snapshot['Project'] if p['metadata']['uid'] == uid), None)
            if project is None:
                raise Failure('interrupted Project is absent')
            target = next((r for r in receipts(snapshot, uid) if r['id'] not in tried and boundary(r) == wanted), None)
            if target is None:
                if project_accepted(project):
                    break
                self.sleep(.1)
                continue
            tried.add(target['id'])
            self.delete_raw(f"/api/v1/namespaces/{self.target.namespace}/pods/{pod['metadata']['name']}", pod['metadata']['uid'], grace=0)
            self.wait('manager Pod removal', lambda: not any(p['metadata']['uid'] == pod['metadata']['uid'] for p in self.manager_pods()), 120)
            during = next((r for r in receipts(self.stage_task_snapshot(), uid) if r['id'] == target['id']), None)
            holder = self.lease_holder()
            attempt = dict(id=target['id'], role=target['role'], seen=wanted, duringOutage=during and boundary(during),
                           leaseHolder=holder, killedPod=pod['metadata']['uid'],
                           leaderAbsent=holder.startswith(pod['metadata']['name'] + '_') or holder == '')
            replacement = self.await_manager(dict(uid=pod['metadata']['uid']))
            attempt['replacement'] = replacement['uid']
            attempts.append(attempt)
            pod = self.wait('ready manager', self.manager, ROLLOUT_SECONDS)
            if attempt['duringOutage'] == wanted and attempt['leaderAbsent']:
                return attempts, attempt
        return attempts, None

    def a10(self):
        seen = {}
        # The reservation boundary needs no running executor.
        self.gates(inspect=True, plain=True)
        reserve_uid = self.apply_project('flow-a10-reserve', 'PARALLEL_DEPTH_FIRST', ('first',))
        self.observers.append(self.track_dispatches(reserve_uid, seen))
        try:
            attempts, hit = self.interrupt_at(reserve_uid, 'reserved')
            reserve_exact = self.settled('flow-a10-reserve', unknown=0)
        finally:
            self.observers.clear()
        if hit:
            final = next((r for r in receipts(self.snapshot(), reserve_uid) if r['id'] == hit['id']), None)
            hit['final'] = final
        self.record('A10', 'reservation-interrupted', bool(hit) and hit['final'] is not None and hit['final']['state'] == 'Completed'
                    and hit['final']['settled'] and len(seen.get(hit['id'], {}).get('jobs', ())) == 1, attempts=attempts, hit=hit)

        # The outage executor must outlive a manager kill and a continuity window; it runs until released.
        # The root planner waits on the closed planner seat until no manager runs.
        self.gates(inspect=False)
        self.seats(planner=False)
        try:
            uid = self.apply_project('flow-a10-outage', 'PARALLEL_DEPTH_FIRST', ('first',))
            self.observers.append(self.track_dispatches(uid, seen))
            self.a10_planner(uid, seen)
            self.a10_executor(uid, seen)
            outage_exact = self.settled('flow-a10-outage', unknown=0)
        finally:
            self.observers.clear()
            self.seats(planner=True)
        repeated = {i: dict(jobs=sorted(v['jobs']), charges=sorted(v['charges'])) for i, v in seen.items()
                    if len(v['jobs']) > 1 or len(v['charges']) > 1}
        self.record('A10', 'single-dispatch', bool(seen) and not repeated, executions=len(seen), repeated=repeated)
        self.record('A10', 'exact-settlement', reserve_exact[0] and outage_exact[0], reserveProject=reserve_exact[1], outageProject=outage_exact[1])

    def receipt(self, uid, predicate, label):
        return self.wait(label, lambda: next((r for r in receipts(self.snapshot(), uid) if predicate(r)), None))

    def a10_planner(self, uid, seen):
        """Stop every manager while the root planner runs; its Job completes unobserved.

        The planner waits on the closed planner seat, which opens only once no manager runs.
        """
        try:
            def running():
                s = self.snapshot()
                return next((r for r in receipts(s, uid) if r['role'] == 'planner' and r['state'] == 'Running'
                             and self.running_pod(s, r['jobUID'])), None)
            work = self.wait('running root planner', running)
            previous = self.stop_manager()
            self.seats(planner=True)
            self.wait('planner Job completion without a manager', lambda: self.job_finished(self.snapshot(), work['jobUID']))
            outage = next(r for r in receipts(self.snapshot(), uid) if r['id'] == work['id'])
            self.start_manager(previous)
            final = self.receipt(uid, lambda r: r['id'] == work['id'] and r['settled'], 'planner settlement')
            project = self.project('flow-a10-outage', self.snapshot())
            observed = dict(work=work, outageBoundary=boundary(outage), final=final,
                            unknownCostDispatches=project['status'].get('budget', {}).get('unknownCostDispatches', 0))
            passed = observed['outageBoundary'] == 'bound' and final['state'] == 'Completed' and type(final['cents']) is int \
                and observed['unknownCostDispatches'] == 0 and seen[work['id']]['jobs'] == {work['jobUID']}
        except Failure as error:
            passed, observed = False, dict(error=str(error))
            self.seats(planner=True)
        self.record('A10', 'completion-before-settlement', passed, **observed)

    def a10_executor(self, uid, seen):
        """Kill the manager while the executor is bound, then remove the finished Job before any manager sees it."""
        def running():
            s = self.snapshot()
            r = next((r for r in receipts(s, uid) if r['role'] == 'executor' and r['state'] == 'Running'), None)
            pod = r and self.running_pod(s, r['jobUID'])
            return pod and dict(r, pod=pod)
        try:
            work = self.wait('running executor', running)
            killed = self.kill_manager()
            during = next(r for r in receipts(self.snapshot(), uid) if r['id'] == work['id'])
            holder = self.lease_holder()
            replacement = self.await_manager(killed)
            self.wait('replacement leadership', lambda: self.lease_holder().startswith(replacement['name'] + '_'), ROLLOUT_SECONDS)
            # The new leader has a full requeue period to disturb the running container.
            continuity, end = [], self.processes.clock() + self.quiet_seconds
            while True:
                s = self.snapshot()
                r = next((r for r in receipts(s, uid) if r['id'] == work['id']), {})
                continuity.append(dict(jobUID=r.get('jobUID'), boundary=r and boundary(r), pod=self.running_pod(s, r.get('jobUID'))))
                if self.processes.clock() >= end:
                    break
                self.sleep(min(5, end - self.processes.clock()))
            observed = dict(work=work, killed=killed['uid'], replacement=replacement['uid'], duringOutage=boundary(during),
                            leaseHolder=holder, continuity=continuity)
            bound = observed['duringOutage'] == 'bound' and (holder.startswith(killed['name'] + '_') or holder == '') \
                and bool(continuity) and all(c['jobUID'] == work['jobUID'] and c['boundary'] == 'bound' and c['pod'] == work['pod']
                                             for c in continuity)
        except Failure as error:
            bound, observed, work = False, dict(error=str(error)), None
        released = False
        try:
            if work is None:
                raise Failure('no bound executor to observe')
            previous = self.stop_manager()
            # Released only now, so no manager observes the executor finish.
            self.gates(inspect=True)
            released = True
            self.wait('executor Job completion without a manager', lambda: self.job_finished(self.snapshot(), work['jobUID']))
            removed = self.delete_job(work['jobUID'])
            outage = next(r for r in receipts(self.snapshot(), uid) if r['id'] == work['id'])
            self.start_manager(previous)
            final = self.receipt(uid, lambda r: r['id'] == work['id'] and r['settled'], 'executor settlement')
            project = self.project('flow-a10-outage', self.snapshot())
            ttl = dict(job=removed, outageBoundary=boundary(outage), final=final,
                       unknownCostDispatches=project['status'].get('budget', {}).get('unknownCostDispatches', 0))
            expired = ttl['outageBoundary'] == 'bound' and final['state'] == 'Completed' and type(final['cents']) is int \
                and ttl['unknownCostDispatches'] == 0 and seen[work['id']]['jobs'] == {work['jobUID']}
        except Failure as error:
            expired, ttl = False, dict(error=str(error))
        finally:
            if not released:
                self.gates(inspect=True)
        if work is not None and bound:
            settled = next((r for r in receipts(self.snapshot(), uid) if r['id'] == work['id']), {})
            bound = settled.get('state') == 'Completed' and settled.get('settled') is True
            observed['final'] = settled
        self.record('A10', 'bind-interrupted', bound, **observed)
        self.record('A10', 'ttl-before-observation', expired, **ttl)

    # -- protocol

    def execute(self):
        with self.processes.scope(self.processes.clock() + TOTAL_SECONDS):
            self.preflight()
            self.prepare()
            self.run_id = self.ledger['run']
            self.event('installed', rollout=self.switch(True, True),
                       fixtureSHA256={name: shared.sha(text.encode()) for name, text in fixture_files().items()})
            for procedure in self.procedures:
                try:
                    with self.processes.scope(self.processes.clock() + TOTAL_SECONDS // len(self.procedures)):
                        getattr(self, procedure.lower())()
                except Failure as error:
                    self.observers.clear()
                    self.event('procedure-failed', procedure=procedure, error=str(error)[:500])
                    self.retain_once(procedure)
                    # The release may still be degraded. A stopped manager must run again before more work.
                    if not self.manager_pods():
                        self.kubectl('scale', 'deployment/' + self.deployment(), '-n', self.target.namespace, '--replicas=1')
                        self.wait('manager after failure', self.manager, ROLLOUT_SECONDS)
                except Exception as error:
                    # A driver defect ends the run; its procedure's evidence is kept before cleanup removes the namespace.
                    self.observers.clear()
                    self.event('procedure-failed', procedure=procedure, error=f'{type(error).__name__}: {error}'[:500])
                    self.retain_once(procedure)
                    raise


def plan(procedures=PROCEDURES):
    return dict(mode='INERT', liveActions='NOT RUN', roles=list(ROLES), totalSeconds=TOTAL_SECONDS,
                procedures={p: [dict(check=n, asserts=d) for n, d in CHECKS[p]] for p in procedures},
                sourceSHA256=hashlib.sha256(pathlib.Path(__file__).read_bytes()).hexdigest(),
                fixtureSHA256={name: shared.sha(text.encode()) for name, text in fixture_files().items()})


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
    parser.add_argument('--plan-digest', help='absolute path of a prebuilt plan digest helper; default: build one into --root first')
    qualify.add_quiet_argument(parser, QUIET_SECONDS)
    args = parser.parse_args(argv)
    procedures = tuple(p for p in PROCEDURES if p in (args.procedure or PROCEDURES))
    if args.plan_digest and not (pathlib.Path(args.plan_digest).is_absolute() and pathlib.Path(args.plan_digest).is_file()):
        raise Failure('--plan-digest must name an existing absolute file')
    if args.mode == 'plan':
        print(json.dumps(plan(procedures), indent=1))
        return 0
    required = ('kubeconfig', 'context', 'node_uid', 'namespace', 'image', 'tide', 'root')
    if not all(getattr(args, name) for name in required):
        raise Failure('missing explicit arguments: ' + ', '.join('--' + n.replace('_', '-') for n in required if not getattr(args, n)))
    if any('=' not in value for value in args.image) or len({v.split('=', 1)[0] for v in args.image}) != len(args.image):
        raise Failure('each --image must name one distinct role')
    target = qualify.Target(args.kubeconfig, args.context, args.node_uid, args.namespace,
                            dict(value.split('=', 1) for value in args.image), args.tide)
    root = pathlib.Path(args.root).resolve()
    if args.mode == 'execute':
        root.mkdir(mode=0o700)
        if not args.plan_digest:
            build_plan_digest(root / 'plandigest')
    flow = Flow(target, root, procedures, plan_digest=args.plan_digest)
    flow.quiet_seconds = args.quiet_seconds

    def interrupt(*_):
        raise KeyboardInterrupt()
    previous = signal.signal(signal.SIGTERM, interrupt)
    try:
        if args.mode == 'cleanup':
            flow.ledger = json.loads((root / 'created.json').read_text())
            result = flow.cleanup()
            flow.write('cleanup.json', shared.raw(result))
            print(json.dumps(result))
            return 0
        flow.live = True
        state = flow.run()
    finally:
        signal.signal(signal.SIGTERM, previous)
        flow.stop_following()
    print(json.dumps(dict(state=state, evidence=str(root / 'evidence.json'))))
    return 0 if state == 'PASS' else 1


if __name__ == '__main__':
    raise SystemExit(main())
