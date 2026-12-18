#!/usr/bin/env python3
"""Live A06/A07 failure qualification through the shipping chart and the `tide` CLI.

Import and the default command are inert. `execute` needs an explicit cluster
identity and refuses to run when it does not match. No model is called: every
role talks to the reviewed deterministic endpoint from ../stage-cpu-comparison,
extended by fault_server.py in this directory. Faults are real: a Job deleted
by UID, the manager Pod deleted by UID, rules removed from and restored to the
manager ClusterRole this run installed, and a transport reset by the fixture.
See README.md.
"""
import argparse
import base64
import calendar
import contextlib
import hashlib
import importlib.util
import json
import pathlib
import re
import secrets
import signal
import sys
import threading
import time
import traceback

# The shared packages are content addressed, so importing them must leave no trace.
sys.dont_write_bytecode = True
HERE = pathlib.Path(__file__).resolve().parent
_spec = importlib.util.spec_from_file_location('rollback_qualify', HERE.parent / 'stage-rollback-qualification/qualify.py')
base = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(base)
shared = base.shared
_spec = importlib.util.spec_from_file_location('failure_fixture', HERE / 'fault_server.py')
fixture = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(fixture)

Failure, Unavailable = base.Failure, base.Unavailable
ROLES = base.ROLES
TOTAL_SECONDS = 4800
# Each wait's budget is about 2-3x what it took in a passing run with 45 s Stage
# steps, and never more than the former 900 s step budget. A wait that names its
# Project also fails once that Project's work stops changing for STALL_SECONDS.
FIRST_CHECK_SECONDS = 360  # apply, planner, executors, then a check Pod runs: about three steps
FIRST_ACCEPTANCE_SECONDS = 360  # apply, planner, executor and check, then TaskAccepted: three to four steps
STEP_SECONDS = 180  # one Job or one reconcile, across at most one manager restart
OUTCOME_SECONDS = 240  # one check or evaluation, then the acceptance or outcome it decides
# A released check exits in seconds. A lost release ends after 4 held rounds of 45 s.
HELD_EXIT_SECONDS = 180
SETTLE_SECONDS = 240
# Repair and its acceptance are each a tournament round of 7 Jobs, a Task and an
# evaluation: about 8 minutes at 45 s steps. The stall bound is what fails them fast.
TOURNAMENT_SECONDS = 900
# Over three 45 s steps, and over one manager restart, without any change.
STALL_SECONDS = 150
ROLLOUT_SECONDS = 180
# Longer than the controllers' 30 second poll, so a suppressed write had at
# least one complete opportunity to appear.
QUIET_SECONDS = 40
TOURNAMENT = dict(enabled=True, n=2, panel=dict(k=2, seats=[dict(lens='scope'), dict(lens='risk')],
                                                reduce=dict(strategy='dominance', minSuccess=1)))
# Each tournament round is N candidates, N*K seats and one merge.
ROUND_JOBS = TOURNAMENT['n'] * (1 + TOURNAMENT['panel']['k']) + 1
DEFAULT_INFRASTRUCTURE_ATTEMPTS = 3
# A06 and A07-accept each withdraw a manager status permission that every other
# Project's progress needs, so each runs alone. The rest run together.
EXCLUSIVE = ('a06', 'a07-accept')
# Concurrent procedures share the fixture endpoint. Its reviewed 3 slots would
# queue their Jobs behind held fault windows.
ENDPOINT_SLOTS = 8
PREREQUISITE_HOLDS = ('task acceptance receipt absent', 'accepted Task requires authoritative observed execution')
RECEIPT_FILES = {'stage-planner-settlements': 'planner-settlement.json', 'stage-outcome-settlements': 'outcome-settlement.json',
                 'task-settlements': 'settlement.json', 'task-check-settlements': 'check-settlement.json'}
RESOLUTION = 'tideproject.k8s/stage-verify-resolution'

PROCEDURES = {
    'a06': ('a06-failure', 'FAILURE_A06_ROOT', None, (
        'unknown-executor', 'status-denied', 'restart-while-denied', 'rbac-restored', 'blocked-hold', 'sibling-progress',
        'stale-resume-refused', 'exact-resume', 'sibling-accepted', 'failed-executor', 'dependent-held',
        'blocked-unaccepted', 'no-duplicate-executions', 'exact-settlement')),
    'a07-relay': ('a07-relay', 'FAILURE_A07_RELAY_ROOT', None, (
        'retry-prepared', 'restart', 'retry-accepted', 'fault-injected', 'no-duplicate-executions', 'exact-settlement')),
    'a07-repair': ('a07-repair', 'FAILURE_A07_REPAIR_ROOT', None, (
        'repairable', 'restart', 'repair-accepted', 'bounded-exhaustion', 'tournament-rounds', 'no-duplicate-executions',
        'exact-settlement')),
    'a07-merge': ('a07-merge', 'FAILURE_A07_MERGE_ROOT', None, (
        'one-accepted', 'restart', 'conflict-held', 'no-duplicate-executions', 'exact-settlement')),
    'a07-stale': ('a07-stale', 'FAILURE_A07_STALE_ROOT', 1, (
        'early-accepted', 'stale-base-recheck', 'no-duplicate-executions', 'exact-settlement')),
    'a07-accept': ('a07-accept', 'FAILURE_A07_ACCEPT_ROOT', None, (
        'status-denied', 'restart-while-denied', 'rbac-restored', 'accepted-once', 'project-accepted',
        'no-duplicate-executions', 'exact-settlement')),
}


# ---------------------------------------------------------------- manifests

def overlay(namespace, ca):
    return dict(namespace=namespace, caBundle=ca, maxConcurrent=ENDPOINT_SLOTS)


def chart_values(target):
    values = base.chart_values(target, True, True)
    values['subagent']['tournament'] = dict(levels=dict(stage=TOURNAMENT))
    return values


def support_resources(target):
    """The reviewed fixtures, with the inference Deployment serving fault_server.py instead of the plain launcher."""
    result = base.support_resources(target)
    config = next(v for v in result if v['kind'] == 'ConfigMap' and v['metadata']['name'] == 'stage-inference-fixture')
    config['data']['fault_server.py'] = (HERE / 'fault_server.py').read_text()
    inference = next(v for v in result if v['kind'] == 'Deployment' and v['metadata']['name'] == 'inference')
    container = inference['spec']['template']['spec']['containers'][0]
    if container.get('command') != ['python', '/script/launcher.py']:
        raise Failure('shared inference launcher changed')
    container['command'] = ['python', '/script/fault_server.py']
    return result


def failure_project(target, name, goal, infrastructure_attempts=None):
    spec = json.loads((HERE.parent / 'stage-cpu-comparison/testdata/current-project-spec.json').read_text())
    url = base.repository_url(target.namespace)
    spec.update(outcomePrompt=goal, targetRepo=url, budget=dict(absoluteCapCents=2000))
    spec['git'] = dict(repoURL=url, credsSecretRef='git-fixture', baseRef='main')
    spec['subagent']['image'] = target.images['worker']
    # Stage outcome commands pass on the fixture base. Quality comes from the verdicts.
    spec['stageDefaults']['verification'].update(commands=['test -f README.md'], requiredArtifacts=['README.md'],
                                                 budgetCents=40, maxDuration='45m', maxRepairAttempts=0)
    if infrastructure_attempts is not None:
        spec['stageDefaults']['integration']['maxInfrastructureAttempts'] = infrastructure_attempts
    return base.tide_object('Project', name, target.namespace, spec)


# ------------------------------------------------------------- observations

condition, belongs, project_view, live_pod = base.condition, base.belongs, base.project_view, base.live_pod


def status_of(value, kind):
    c = condition(value, kind)
    return {k: c.get(k, '') for k in ('status', 'reason', 'message')}


def is_reason(value, kind, status, reason):
    c = condition(value, kind)
    return c.get('status') == status and c.get('reason') == reason


def task_accepted(task):
    return is_reason(task, 'StageReady', 'True', 'TaskAccepted')


def stage_accepted(stage):
    return is_reason(stage, 'Ready', 'True', 'StageAccepted')


def project_accepted(project):
    return is_reason(project, 'StageReady', 'True', 'StageProjectAccepted')


def members(snapshot, uid):
    return [v for v in snapshot['Stage'] + snapshot['Task'] if belongs(v, uid)]


def task_named(snapshot, uid, key):
    found = [t for t in snapshot['Task'] if belongs(t, uid) and (t['spec'].get('stageRef') or {}).get('childKey') == key]
    if len(found) > 1:
        raise Failure('more than one Task carries child key ' + key)
    return found[0] if found else None


def stage_goal(snapshot, uid, goal):
    found = [s for s in snapshot['Stage'] if belongs(s, uid) and s['spec'].get('goal') == goal]
    if len(found) > 1:
        raise Failure('more than one Stage carries goal ' + goal)
    return found[0] if found else None


def root_stage(snapshot, uid):
    return next((s for s in snapshot['Stage'] if belongs(s, uid) and s['spec']['parentRef']['kind'] == 'Project'), None)


def execution(value, slot):
    return (value or {}).get('status', {}).get(slot) or None


def identity(e):
    return e and {k: e.get(k) for k in ('id', 'jobUID', 'attempt', 'state', 'settled', 'settledCostCents')}


def terminated(snapshot, job_uid):
    """The agent container's exit, read from the Pod of one exact Job."""
    for pod in snapshot['Pod']:
        if not job_uid or not any(o['uid'] == job_uid for o in pod['metadata'].get('ownerReferences', [])):
            continue
        for container in pod.get('status', {}).get('containerStatuses', []):
            state = container.get('state', {}).get('terminated')
            if container['name'] == 'subagent' and state:
                return dict(podUID=pod['metadata']['uid'], exitCode=state.get('exitCode'), finishedAt=state.get('finishedAt'))
    return None


def project_jobs(snapshot, project):
    owners = {project['metadata']['uid']} | {v['metadata']['uid'] for v in members(snapshot, project['metadata']['uid'])}
    return [j for j in snapshot['Job'] if any(o['uid'] in owners for o in j['metadata'].get('ownerReferences', []))]


def quiet(snapshot, project):
    """Every current paid execution has settled and no owned Job still runs."""
    current = base.executions(snapshot, project['metadata']['uid'])
    if any(not e['settled'] for e in current.values()) or project_view(project)['pendingUsage']:
        return False
    return not any(j.get('status', {}).get('active') for j in project_jobs(snapshot, project))


def parse_receipts(text):
    """Read the manager's settlement archive listing: `@@receipt ref object` blocks and `@@ref` lines."""
    receipts, refs, current, lines = [], [], None, []
    for line in text.splitlines():
        if line.startswith('@@receipt '):
            if current is not None:
                raise Failure('receipt archive listing is truncated')
            current, lines = line.split(' ')[1:3], []
        elif line == '@@end':
            if current is None:
                raise Failure('receipt archive listing is malformed')
            record = json.loads('\n'.join(lines))
            kind = current[0].split('/')[2]
            owner = record.get('task') or record.get('stage')
            if not isinstance(owner, dict) or not isinstance(record.get('execution'), dict):
                raise Failure('settlement receipt lacks its owner or execution')
            receipts.append(dict(ref=current[0], object=current[1], kind=kind, owner=owner, execution=record['execution']))
            current = None
        elif current is not None:
            lines.append(line)
        elif line.startswith('@@ref '):
            refs.append(line.split(' ')[1])
        elif line.strip():
            raise Failure('unexpected receipt archive output')
    if current is not None:
        raise Failure('receipt archive listing is truncated')
    return receipts, refs


def progress(snapshot, uid):
    """What changes whenever a Project's work moves: its Jobs, their Pods, its executions and its conditions."""
    owned = [p for p in snapshot['Project'] if p['metadata']['uid'] == uid] + members(snapshot, uid)
    owners = {v['metadata']['uid'] for v in owned}
    jobs = [j for j in snapshot['Job'] if any(o['uid'] in owners for o in j['metadata'].get('ownerReferences', []))]
    job_uids = {j['metadata']['uid'] for j in jobs}
    return shared.sha(shared.raw(dict(
        jobs=sorted([j['metadata']['uid']] + [j.get('status', {}).get(k, 0) for k in ('active', 'succeeded', 'failed')] for j in jobs),
        pods=sorted([p['metadata']['uid']] + sorted(s for c in p.get('status', {}).get('containerStatuses', []) for s in c.get('state', {}))
                    for p in snapshot['Pod'] if any(o['uid'] in job_uids for o in p['metadata'].get('ownerReferences', []))),
        executions=sorted([k, e['state'], e['settled']] for k, e in base.executions(snapshot, uid).items()),
        conditions=sorted([v['kind'], v['metadata']['name'], c.get('type', ''), c.get('status', ''), c.get('reason', '')]
                          for v in owned for c in v.get('status', {}).get('conditions', [])))))


def owner_prefix(kind, uid):
    return f'refs/tide/{kind}/{hashlib.sha256(uid.encode()).hexdigest()}/'


def duplicates(receipts):
    """Execution identity is single use: one receipt per ID and per Job."""
    ids = [r['execution'].get('id') for r in receipts]
    jobs = [r['execution'].get('jobUID') for r in receipts if r['execution'].get('jobUID')]
    executors = {}
    for r in receipts:
        if r['kind'] == 'task-settlements':
            executors[r['owner']['uid']] = executors.get(r['owner']['uid'], 0) + 1
    return dict(receipts=len(receipts), duplicateIDs=sorted({i for i in ids if ids.count(i) > 1 or not i}),
                duplicateJobUIDs=sorted({j for j in jobs if jobs.count(j) > 1}),
                tasksWithRepeatedExecutor=sorted(uid for uid, n in executors.items() if n > 1))


def settlement(snapshot, project, receipts):
    """Exact accounting: archived receipts are known, unique, sum to the Project charge and match current status."""
    view = project_view(project)
    errors = []
    if any(r['execution'].get('settled') is not True or type(r['execution'].get('settledCostCents')) is not int
           or r['execution']['settledCostCents'] < 0 for r in receipts):
        errors.append('a receipt lacks an exact settled charge')
    archived = {r['execution'].get('id'): r['execution'].get('settledCostCents') for r in receipts}
    total = sum(c for c in archived.values() if type(c) is int)
    current = base.executions(snapshot, project['metadata']['uid'])
    for identity_, e in current.items():
        if not e['settled']:
            errors.append('unsettled ' + identity_)
        elif archived.get(identity_) != e['cents']:
            errors.append('status differs from archive for ' + identity_)
    if total != view['costSpentCents']:
        errors.append(f'archived {total} cents, Project {view["costSpentCents"]}')
    if view['pendingUsage']:
        errors.append('Project usage is pending')
    return dict(archivedCents=total, costSpentCents=view['costSpentCents'], tokensSpent=view['tokensSpent'],
                unknownCostDispatches=view['unknownCostDispatches'], pendingUsage=view['pendingUsage'],
                currentExecutions=len(current), errors=errors)


def without_resource(rules, resource):
    """Remove exactly one resource from exactly one rule. Every other rule stays byte identical."""
    result, removed = [], 0
    for rule in rules:
        if resource in rule.get('resources', []):
            removed += 1
            rule = dict(rule, resources=[r for r in rule['resources'] if r != resource])
            if not rule['resources']:
                continue
        result.append(rule)
    if removed != 1:
        raise Failure(f'manager role grants {resource} in {removed} rules, expected exactly one')
    return result


def resume_args(task, project_uid):
    e = task['status']['stageCheckExecution']
    parent = e['parent']
    return ['resume', 'task/' + task['metadata']['name'], '--project-uid', project_uid, '--expected-uid', task['metadata']['uid'],
            '--stage-uid', parent['uid'], '--revision', str(parent['revision']), '--digest', parent['planDigest'],
            '--execution-id', e['id']]


def advertised_resume(message):
    """The exact command a blocked verification tells its operator to run."""
    match = re.search(r'tide resume (\S+) --namespace (\S+) (.*)$', message or '')
    if not match:
        return None
    return dict(address=match.group(1), namespace=match.group(2), flags=match.group(3).split(' '))


def timestamp(text):
    return calendar.timegm(time.strptime(text, '%Y-%m-%dT%H:%M:%SZ')) if text else None


# ---------------------------------------------------------------- execution

class Qualification(base.Qualification):
    def __init__(self, target, root, processes=None, sleep=time.sleep, procedures=None):
        super().__init__(target, root, processes or base.Runner(), sleep)
        self.procedures = list(procedures or PROCEDURES)
        self.checks, self.denials, self.project_uids = [], [], {}
        # The last snapshot each thread read, which a stall check compares, and the thread's procedure.
        self.seen = threading.local()
        # Restarts and in-Pod reads take turns, so none meets a manager Pod another procedure is deleting.
        self.manager_lock = threading.Lock()

    # -- check records

    def record(self, procedure, name, ok, assertion, **observed):
        if name not in PROCEDURES[procedure][3]:
            raise Failure('undeclared check ' + procedure + '.' + name)
        if any(c['procedure'] == procedure and c['name'] == name for c in self.checks):
            raise Failure('check recorded twice: ' + procedure + '.' + name)
        # The time lets each check be placed against the manager restarts other procedures made.
        self.checks.append(dict(procedure=procedure, name=name, state='PASS' if ok else 'FAIL', assertion=assertion,
                                at=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), observed=observed))
        self.save('RUNNING')
        if not ok:
            raise Failure(f'{procedure}.{name} failed')

    def observe(self, procedure, name, assertion, label, check, seconds, moving=None):
        """Wait for an observation. Timing out or stalling records the check as unobservable, which is a failure."""
        try:
            return self.wait(label, check, seconds, moving)
        except Failure as error:
            self.record(procedure, name, False, assertion, unobservable=str(error)[:300])

    def wait(self, label, check, seconds, moving=None):
        """The base wait. With a Project UID it also fails once that Project's work shows no change for STALL_SECONDS.

        Progress never extends the absolute deadline; it only keeps the earlier stall bound from ending the wait.
        """
        if moving is None:
            return super().wait(label, check, seconds)
        last = dict(token=None, at=self.processes.clock())

        def watched():
            value = check()
            if value:
                return value
            observed = getattr(self.seen, 'snapshot', None)
            token, now = observed and progress(observed, moving), self.processes.clock()
            if token != last['token']:
                last.update(token=token, at=now)
            elif now - last['at'] >= STALL_SECONDS:
                raise Failure(f'stalled: {label}: no change in the Project\'s Jobs, Pods, executions or conditions for {STALL_SECONDS} s')
            return None
        return super().wait(label, watched, seconds)

    def snapshot(self):
        value = self.list_objects()
        self.seen.snapshot = value
        return value

    def list_objects(self):
        return super().snapshot()

    def complete(self):
        """Every declared check, in declaration order. Anything not observed is a failure."""
        result = []
        for procedure in self.procedures:
            for name in PROCEDURES[procedure][3]:
                found = next((c for c in self.checks if c['procedure'] == procedure and c['name'] == name), None)
                result.append(found or dict(procedure=procedure, name=name, state='FAIL', assertion='not reached',
                                            observed=dict(unobservable='the procedure stopped before this check')))
        return result

    def save(self, state, **fields):
        return super().save(state, checks=self.checks, **fields)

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
        self.write('overlay.json', shared.raw(overlay(ns, self.ca)))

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
        for value in support_resources(self.target):
            self.create(value)
        self.write('values.json', shared.raw(chart_values(self.target)))
        self.expect_cluster_objects()

    def install(self):
        """Install the shipping chart with both Stage switches and the Stage tournament panel."""
        self.verify_identity()
        self.write('values.json', shared.raw(chart_values(self.target)))
        self.helm('upgrade', '--install', seconds=ROLLOUT_SECONDS)
        self.switches = (True, True)
        self.adopt()
        pod = self.wait('manager rollout', self.manager, 300)
        container = next(c for c in pod['spec']['containers'] if c['name'] == 'manager')
        if container['image'] != self.target.images['manager']:
            raise Failure('manager image differs from its digest')
        for flag in ('--stage-admission-enabled=true', '--stage-dispatch-enabled=true'):
            if flag not in container['args']:
                raise Failure('manager runs without ' + flag)
        levels = [json.loads(a.split('=', 1)[1]) for a in container['args'] if a.startswith('--tournament-levels-json=')]
        if len(levels) != 1 or levels[0].get('stage') != TOURNAMENT:
            raise Failure('manager runs without the Stage tournament panel')

        def inference():
            value = self.get('deployment', 'inference', '-n', self.target.namespace)
            return value if value and value.get('status', {}).get('availableReplicas') == 1 else None
        fixture = self.wait('fault fixture', inference, 300)
        role = self.role()
        self.event('installed', managerPodUID=pod['metadata']['uid'], managerRoleUID=role['metadata']['uid'],
                   managerRulesSHA256=shared.sha(shared.raw(role['rules'])), tournament=levels[0]['stage'],
                   faultFixtureSHA256=shared.sha((HERE / 'fault_server.py').read_bytes()),
                   inferenceDeploymentUID=fixture['metadata']['uid'])

    # -- faults

    def role(self):
        name = self.target.namespace + '-manager-role'
        value = self.get('clusterrole', name)
        owned = next((v for v in self.ledger['created'] if v['kind'] == 'ClusterRole' and v['name'] == name), None)
        if not value or not owned or value['metadata']['uid'] != owned['uid']:
            raise Failure('manager ClusterRole is not the one this run installed')
        return value

    def replace_rules(self, role, rules):
        metadata = {k: v for k, v in role['metadata'].items() if k != 'managedFields'}
        # resourceVersion stays, so a concurrent change to the role fails this write.
        value = dict(apiVersion=role['apiVersion'], kind=role['kind'], metadata=metadata, rules=rules)
        # kubectl strips managedFields from its output unless asked; deny reads the write time from them.
        return json.loads(self.kubectl('replace', '-f', '-', '-o', 'json', '--show-managed-fields', input_bytes=shared.raw(value)))

    def can_i(self, verb, resource):
        """kubectl reads kind/x as a named object, so a subresource must be reviewed through --subresource."""
        account = self.wait('current manager', self.manager, ROLLOUT_SECONDS)['spec']['serviceAccountName']
        kind, _, subresource = resource.partition('/')
        review = [kind, '--subresource', subresource] if subresource else [kind]
        output = self.processes.call(self.kubectl_args(
            'auth', 'can-i', verb, *review, '-n', self.target.namespace,
            '--as', f'system:serviceaccount:{self.target.namespace}:{account}'), allow_nonzero=True).decode().strip()
        if output not in ('yes', 'no'):
            raise Unavailable('authorization review gave no answer')
        return output

    def deny(self, resource):
        """Withdraw one status permission from the manager. The original rules stay in memory for restore."""
        role = self.role()
        original = role['rules']
        self.denials.append(dict(uid=role['metadata']['uid'], rules=original, resource=resource))
        updated = self.replace_rules(role, without_resource(original, resource))
        times = [m.get('time') for m in updated['metadata'].get('managedFields', []) if m.get('time')]
        answer = {verb: self.wait('authorization review', lambda verb=verb: self.can_i(verb, resource), 60) for verb in ('patch', 'update')}
        return dict(resource=resource, roleUID=role['metadata']['uid'], originalRulesSHA256=shared.sha(shared.raw(original)),
                    deniedRulesSHA256=shared.sha(shared.raw(updated['rules'])), deniedAt=max(times) if times else '',
                    canI=answer)

    def restore(self):
        """Return the manager role to its exact original rules."""
        result = []
        while self.denials:
            denial = self.denials[-1]
            role = self.role()
            if role['metadata']['uid'] != denial['uid']:
                raise Failure('manager ClusterRole was replaced')
            restored = self.replace_rules(role, denial['rules'])
            self.denials.pop()
            answer = {verb: self.wait('authorization review', lambda verb=verb: self.can_i(verb, denial['resource']), 60)
                      for verb in ('patch', 'update')}
            result.append(dict(resource=denial['resource'], rulesSHA256=shared.sha(shared.raw(restored['rules'])),
                               originalRulesSHA256=shared.sha(shared.raw(denial['rules'])), canI=answer))
        return result

    @contextlib.contextmanager
    def manager_turn(self):
        deadline = self.processes.deadline
        if not self.manager_lock.acquire(timeout=-1 if deadline is None else max(0, deadline - self.processes.clock())):
            raise Failure('timed out waiting for the manager turn')
        try:
            yield
        finally:
            self.manager_lock.release()

    def restart_manager(self):
        """Delete the manager Pod by UID and wait for a different Pod to become Ready.

        One restart at a time, so each rotates exactly the Pod it read. The outgoing
        Pod's log is kept first: another procedure's restart would otherwise lose it
        before a later failure is preserved.
        """
        asked = self.processes.clock()
        with self.manager_turn():
            turn = self.processes.clock()
            previous = self.wait('current manager', self.manager, ROLLOUT_SECONDS)
            ns, name, uid = self.target.namespace, previous['metadata']['name'], previous['metadata']['uid']
            try:
                self.write(f'manager-{uid}.log', self.kubectl('logs', '-n', ns, name, '-c', 'manager', '--tail=-1', limit=32 * 1024**2))
            except Failure as error:
                self.event('manager-log-lost', podUID=uid, error=str(error)[:300])
            self.delete(f'/api/v1/namespaces/{ns}/pods/{name}', uid)

            def rotated():
                pod = self.manager()
                return pod if pod and pod['metadata']['uid'] != uid else None
            current = self.wait('manager restart', rotated, ROLLOUT_SECONDS)
        result = dict(previousPodUID=uid, podUID=current['metadata']['uid'], turnWaitSeconds=round(turn - asked, 1))
        self.event('manager-restart', procedure=getattr(self.seen, 'procedure', None), **result)
        return result

    def delete_job(self, job):
        ns = self.target.namespace
        self.delete(f'/apis/batch/v1/namespaces/{ns}/jobs/{job["metadata"]["name"]}', job['metadata']['uid'])
        return dict(job=job['metadata']['name'], jobUID=job['metadata']['uid'])

    def release(self, name):
        """Open one fixture hold. A lost release would only end at the fixture's own bound, so a failed exec is retried."""
        command = fixture.release_command(name)

        def attempt():
            try:
                self.kubectl('exec', '-n', self.target.namespace, 'deployment/inference', '--', *command)
            except Failure as error:
                raise Unavailable(str(error)) from error
            return True
        self.wait('fixture release ' + name, attempt, 60)
        self.event('fixture-release', hold=name)

    def fault_events(self):
        output = self.kubectl('logs', '-n', self.target.namespace, 'deployment/inference', '--tail=-1', limit=8 * 1024**2).decode()
        events = []
        for line in output.splitlines():
            try:
                value = json.loads(line)
            except ValueError:
                continue
            if isinstance(value, dict) and value.get('event') == 'fixture-fault':
                events.append(value)
        return events

    # -- observations

    def receipts(self, project_uid):
        """Every settlement receipt and other TIDE reference in the Project's native repository."""
        if not re.fullmatch(r'[0-9a-f-]{36}', project_uid):
            raise Failure('Project UID is malformed')
        cases = ''.join(f'refs/tide/{kind}/*) file={file} ;; ' for kind, file in RECEIPT_FILES.items())
        script = ('set -eu; cd "/workspaces/$1/workspace/repo.git"; '
                  "git for-each-ref --format='%(refname) %(objectname)' refs/tide/ | while read -r ref obj; do "
                  f'case "$ref" in {cases}*) echo "@@ref $ref $obj"; continue ;; esac; '
                  'echo "@@receipt $ref $obj"; git show "$obj:$file"; echo; echo "@@end"; done')
        with self.manager_turn():
            pod = self.wait('current manager', self.manager, ROLLOUT_SECONDS)
            output = self.kubectl('exec', '-n', self.target.namespace, pod['metadata']['name'], '-c', 'manager', '--',
                                  'sh', '-c', script, 'sh', project_uid, limit=32 * 1024**2).decode()
        return parse_receipts(output)

    def tide(self, *args):
        """Run the CLI and keep its exit status and combined output."""
        output = self.processes.call(['sh', '-c', '"$@" 2>&1; printf "\\nexit=%s\\n" "$?"', 'sh', *self.tide_args(*args)],
                                     allow_nonzero=True, limit=65536).decode()
        body, _, status = output.rstrip('\n').rpartition('\nexit=')
        if not status.isdigit():
            raise Failure('tide exit status was not observed')
        return int(status), body.strip()[-2000:]

    def apply(self, procedure):
        name, goal, attempts, _ = PROCEDURES[procedure]
        manifest = self.write(name + '.json', shared.raw(failure_project(self.target, name, goal, attempts)))
        self.call('tide apply', self.tide_args('apply', '-f', str(manifest)))
        uid = self.project(name)['metadata']['uid']
        self.project_uids[procedure] = uid
        return name, uid

    def unchanged(self, label, read, seconds=QUIET_SECONDS):
        """Sample one value until the quiet period ends. Any change ends the observation."""
        first, samples, end = read(), 1, self.processes.clock() + seconds
        while self.processes.clock() < end:
            self.processes.check()
            self.sleep(5)
            samples += 1
            if read() != first:
                return dict(unchanged=False, samples=samples, label=label)
        return dict(unchanged=True, samples=samples, seconds=seconds, sha256=shared.sha(shared.raw(first)), label=label)

    def final_accounting(self, procedure, name, expect_project=None):
        """Wait for quiet work, then check execution identity and exact settlement against the archive."""
        snapshot = self.observe(procedure, 'exact-settlement', 'all work settles', 'quiet ' + name,
                                lambda: (lambda s: s if quiet(s, self.project(name, s)) else None)(self.snapshot()),
                                SETTLE_SECONDS, self.project_uids[procedure])
        project = self.project(name, snapshot)
        receipts, refs = self.receipts(project['metadata']['uid'])
        found = duplicates(receipts)
        self.record(procedure, 'no-duplicate-executions', not (found['duplicateIDs'] or found['duplicateJobUIDs']
                                                               or found['tasksWithRepeatedExecutor']),
                    'each execution ID and Job UID appears in one receipt, and no Task ran its executor twice', **found)
        result = settlement(snapshot, project, receipts)
        self.record(procedure, 'exact-settlement', not result['errors'],
                    'archived receipts sum to the Project charge, nothing is pending, and current status matches each receipt', **result)
        return snapshot, receipts, refs

    # -- A06

    def a06(self):
        P = 'a06'
        name, uid = self.apply(P)
        state = dict(unknown=None, denial=None)

        def faults():
            """Delete the slow executor's Job, then deny Project status while the blocked check and the sibling both run."""
            s = self.snapshot()
            unknown = task_named(s, uid, 'unknown')
            e = execution(unknown, 'stageExecution')
            job = e and next((j for j in s['Job'] if j['metadata']['uid'] == e.get('jobUID')), None)
            if state['unknown'] is None and job and live_pod(s, e.get('jobUID')):
                state['unknown'] = dict(execution=identity(e), deleted=self.delete_job(job))
                self.event('a06-unknown', **state['unknown'])
            blocked, sibling = task_named(s, uid, 'blocked'), task_named(s, uid, 'sibling')
            check, work = execution(blocked, 'stageCheckExecution'), execution(sibling, 'stageExecution')
            if state['denial'] is None and check and work and live_pod(s, check.get('jobUID')) and live_pod(s, work.get('jobUID')):
                rbac = self.deny('projects/status')
                # Read after the denial is in force, so no permitted write can follow it.
                state['denial'] = dict(check=identity(check), sibling=identity(work), project=self.project(name)['status'], rbac=rbac)
                self.event('a06-denied', check=state['denial']['check'], sibling=state['denial']['sibling'],
                           rbac=state['denial']['rbac'])
                # Both now finish while the denial holds.
                self.release('blocked.check')
                self.release('sibling.executor')
            return state['unknown'] is not None and state['denial'] is not None
        self.wait('A06 fault windows', faults, FIRST_CHECK_SECONDS, uid)
        denial = state['denial']

        # The check finishes while its result cannot reach the Project.
        def check_exited():
            s = self.snapshot()
            return terminated(s, denial['check']['jobUID'])
        exited = self.wait('blocked check exit', check_exited, HELD_EXIT_SECONDS)
        quiet_denied = self.unchanged('Project status while denied', lambda: self.project(name)['status'])
        self.record(P, 'status-denied', denial['rbac']['canI'] == dict(patch='no', update='no') and quiet_denied['unchanged'],
                    'the manager may not patch or update projects/status, and the Project status stays unchanged after the blocked check exits',
                    rbac=denial['rbac'], checkExit=exited, quiet=quiet_denied)
        restart = self.restart_manager()
        quiet_restarted = self.unchanged('Project status after restart', lambda: self.project(name)['status'])
        self.record(P, 'restart-while-denied', quiet_restarted['unchanged'] and self.project(name)['status'] == denial['project'],
                    'a new manager Pod starts while the denial holds, and the Project status still matches the pre-denial status',
                    restart=restart, quiet=quiet_restarted)
        restored = self.restore()
        self.record(P, 'rbac-restored', len(restored) == 1 and restored[0]['rulesSHA256'] == restored[0]['originalRulesSHA256']
                    and restored[0]['canI'] == dict(patch='yes', update='yes'),
                    'the manager role returns to its exact original rules and may write projects/status again', restored=restored)

        def halted():
            s = self.snapshot()
            project, blocked = self.project(name, s), task_named(s, uid, 'blocked')
            local = status_of(blocked, 'VerifyHalt')
            if local['status'] == 'True' and is_reason(project, 'VerifyHalt', 'True', 'StageVerificationBlocked'):
                return s
            return None
        s = self.observe(P, 'blocked-hold', 'the blocked verdict halts the Task and the Project', 'verification hold', halted, STEP_SECONDS)
        project, blocked = self.project(name, s), task_named(s, uid, 'blocked')
        local, held = status_of(blocked, 'VerifyHalt'), status_of(project, 'VerifyHalt')
        exact = resume_args(blocked, uid)
        advertised = advertised_resume(held['message'])
        self.record(P, 'blocked-hold', local['reason'] == 'StageVerificationBlocked' and held['message'] == local['message']
                    and status_of(project, 'StageReady')['reason'] == 'StageVerificationBlocked'
                    and identity(execution(blocked, 'stageCheckExecution'))['id'] == denial['check']['id']
                    and advertised == dict(address=exact[1], namespace=self.target.namespace, flags=exact[2:]),
                    'Task and Project VerifyHalt are True with StageVerificationBlocked on the same check, and the advertised resume command is exact',
                    task=local, project=held, projectReady=status_of(project, 'StageReady'), advertised=advertised, check=identity(execution(blocked, 'stageCheckExecution')))

        def sibling_done():
            s = self.snapshot()
            sibling = task_named(s, uid, 'sibling')
            e = execution(sibling, 'stageExecution')
            exit_ = terminated(s, denial['sibling']['jobUID'])
            return (e, exit_) if e and e.get('settled') is True and exit_ else None
        e, exit_ = self.observe(P, 'sibling-progress', 'the sibling executor finishes and settles', 'sibling executor', sibling_done, STEP_SECONDS)
        finished, denied = timestamp(exit_['finishedAt']), timestamp(denial['rbac']['deniedAt'])
        self.record(P, 'sibling-progress', e['id'] == denial['sibling']['id'] and e.get('jobUID') == denial['sibling']['jobUID']
                    and e['state'] == 'Completed' and exit_['exitCode'] == 0 and finished is not None and denied is not None and finished > denied,
                    'the sibling executor that was running at the denial exits 0 after it, then settles Completed with the same execution and Job',
                    before=denial['sibling'], after=identity(e), exit=exit_, deniedAt=denial['rbac']['deniedAt'])

        stale = list(exact)
        stale[-1] = execution(blocked, 'stageExecution')['id']
        code, output = self.tide(*stale)
        after = self.project(name)
        self.record(P, 'stale-resume-refused', code != 0 and status_of(after, 'VerifyHalt') == held
                    and RESOLUTION not in after['metadata'].get('annotations', {}),
                    'resume naming another execution exits nonzero and leaves the Project hold and annotations untouched',
                    exit=code, output=output, projectHalt=status_of(after, 'VerifyHalt'))
        code, output = self.tide(*exact)
        self.event('a06-resume', exit=code, output=output[:2000])

        def resolved():
            s = self.snapshot()
            project, task = self.project(name, s), task_named(s, uid, 'blocked')
            if is_reason(task, 'VerifyHalt', 'False', 'StageVerificationResolved') and is_reason(project, 'VerifyHalt', 'False', 'StageVerificationResolved'):
                return s
            return None
        s = self.observe(P, 'exact-resume', 'exact resume releases both holds', 'verification release', resolved, STEP_SECONDS)
        project = self.project(name, s)
        self.record(P, 'exact-resume', code == 0 and 'released task/' in output
                    and project['metadata'].get('annotations', {}).get(RESOLUTION) == exact[-1],
                    'the exact command exits 0, both holds become StageVerificationResolved and the Project records the released execution',
                    exit=code, output=output, task=status_of(task_named(s, uid, 'blocked'), 'VerifyHalt'),
                    project=status_of(project, 'VerifyHalt'), resolution=project['metadata'].get('annotations', {}).get(RESOLUTION))

        s = self.observe(P, 'sibling-accepted', 'the sibling is accepted after resume', 'sibling acceptance',
                         lambda: (lambda s: s if task_accepted(task_named(s, uid, 'sibling')) else None)(self.snapshot()), OUTCOME_SECONDS)
        sibling = task_named(s, uid, 'sibling')
        self.record(P, 'sibling-accepted', True, 'the independent sibling reaches TaskAccepted',
                    ready=status_of(sibling, 'StageReady'), check=identity(execution(sibling, 'stageCheckExecution')))

        snapshot, receipts, _ = self.final_accounting(P, name)
        failed = task_named(snapshot, uid, 'failed')
        e = execution(failed, 'stageExecution')
        ready = status_of(failed, 'StageReady')
        self.record(P, 'failed-executor', ready['status'] == 'False' and ready['reason'] == 'TaskExecutorFailed'
                    and 'failed with blocked' in ready['message'] and bool(e) and e['state'] == 'Failed' and e.get('settled') is True,
                    'the out-of-scope executor settles Failed and its Task reports TaskExecutorFailed with the worker reason',
                    ready=ready, execution=identity(e))
        unknown = task_named(snapshot, uid, 'unknown')
        e, ready = execution(unknown, 'stageExecution'), status_of(unknown, 'StageReady')
        archived = [r['execution'] for r in receipts if r['kind'] == 'task-settlements' and r['owner'].get('uid') == unknown['metadata']['uid']]
        self.record(P, 'unknown-executor', ready['status'] == 'False' and ready['reason'] == 'TaskExecutorUnknown' and bool(e)
                    and e['state'] == 'Unknown' and e.get('settled') is True and e['id'] == state['unknown']['execution']['id']
                    and len(archived) == 1 and archived[0]['id'] == e['id'],
                    'the executor whose Job was deleted settles Unknown once and its Task reports TaskExecutorUnknown',
                    injected=state['unknown'], ready=ready, execution=identity(e), receipts=len(archived))
        dependent = task_named(snapshot, uid, 'dependent')
        held_ = status_of(dependent, 'StageDispatchReady')
        jobs = [j['metadata']['name'] for j in project_jobs(snapshot, self.project(name, snapshot))
                if any(o['uid'] == dependent['metadata']['uid'] for o in j['metadata'].get('ownerReferences', []))]
        self.record(P, 'dependent-held', not execution(dependent, 'stageExecution') and not jobs and held_['status'] == 'False'
                    and held_['reason'] == 'StageDispatchHeld' and any(m in held_['message'] for m in PREREQUISITE_HOLDS),
                    'the dependent of the failed Task never dispatches and holds on its missing prerequisite acceptance',
                    dispatch=held_, ready=status_of(dependent, 'StageReady'), jobs=jobs)
        blocked, root, project = task_named(snapshot, uid, 'blocked'), root_stage(snapshot, uid), self.project(name, snapshot)
        self.record(P, 'blocked-unaccepted', not task_accepted(blocked) and not stage_accepted(root) and not project_accepted(project),
                    'releasing the hold grants no acceptance to the blocked Task, the root Stage or the Project',
                    blocked=status_of(blocked, 'StageReady'), root=status_of(root, 'Ready'), project=status_of(project, 'StageReady'))

    # -- A07

    def a07_relay(self):
        P = 'a07-relay'
        name, uid = self.apply(P)
        first = {}

        def retry():
            s = self.snapshot()
            task = task_named(s, uid, 'relay')
            e = execution(task, 'stageCheckExecution')
            if e and e['attempt'] == 1 and e.get('jobUID'):
                first.setdefault('check', identity(e))
                first['executorID'] = e['executorID']
            if first and e and (e['attempt'] >= 2 or status_of(task, 'StageCheckReady')['reason'] == 'TaskInfrastructureRetry'):
                return s, task
            return None
        s, task = self.observe(P, 'retry-prepared', 'a transport failure prepares a second check', 'relay retry', retry, FIRST_CHECK_SECONDS, uid)
        self.record(P, 'retry-prepared', True, 'the reset check is followed by TaskInfrastructureRetry or a second check attempt',
                    first=first, current=identity(execution(task, 'stageCheckExecution')), condition=status_of(task, 'StageCheckReady'))
        self.record(P, 'restart', True, 'the manager restarts during the retry', **self.restart_manager())
        s = self.observe(P, 'retry-accepted', 'the retried check accepts the Task', 'relay acceptance',
                         lambda: (lambda s: s if task_accepted(task_named(s, uid, 'relay')) else None)(self.snapshot()), OUTCOME_SECONDS)
        e = execution(task_named(s, uid, 'relay'), 'stageCheckExecution')
        self.record(P, 'retry-accepted', e['attempt'] == 2 and e['executorID'] == first['executorID']
                    and e['id'] != first['check']['id'] and e.get('jobUID') not in (None, first['check']['jobUID'])
                    and e['attempt'] <= DEFAULT_INFRASTRUCTURE_ATTEMPTS,
                    'the Task is accepted by check attempt 2 of the same executor, with a new check identity and Job',
                    first=first, accepted=identity(e))
        events = [v for v in self.fault_events() if v.get('kind') == 'transport-reset']
        self.wait('Project acceptance', lambda: project_accepted(self.project(name)), OUTCOME_SECONDS)
        snapshot, receipts, _ = self.final_accounting(P, name)
        relay = task_named(snapshot, uid, 'relay')
        checks = sorted((r['execution'] for r in receipts if r['kind'] == 'task-check-settlements'
                         and r['owner'].get('uid') == relay['metadata']['uid']), key=lambda e: e['attempt'])
        self.record(P, 'fault-injected', events == [dict(event='fixture-fault', kind='transport-reset', task='relay')]
                    and [c['attempt'] for c in checks] == [1, 2] and checks[0]['state'] == 'Failed' and checks[1]['state'] == 'Completed',
                    'the fixture reset exactly one relay check, whose receipt settled Failed before the accepted retry',
                    events=events, checks=[identity(c) for c in checks])

    def a07_repair(self):
        P = 'a07-repair'
        name, uid = self.apply(P)

        def repairing():
            s = self.snapshot()
            tour = stage_goal(s, uid, 'FAILURE_A07_TOUR')
            planner = execution(tour, 'plannerExecution')
            ready = status_of(tour, 'Ready')
            if ready['reason'] in ('StageRepairRequested', 'StageRepairPlanning') or (planner and planner['targetRevision'] == 2):
                return tour
            return None
        tour = self.observe(P, 'repairable', 'the tournament Stage requests repair', 'tournament repair', repairing, TOURNAMENT_SECONDS, uid)
        self.record(P, 'repairable', True, 'the first outcome is REPAIRABLE and a repair planner targets revision 2',
                    ready=status_of(tour, 'Ready'), verification=identity(execution(tour, 'verificationExecution')),
                    planner=dict(identity(execution(tour, 'plannerExecution')) or {}, targetRevision=(execution(tour, 'plannerExecution') or {}).get('targetRevision')))
        self.record(P, 'restart', True, 'the manager restarts during repair', **self.restart_manager())
        s = self.observe(P, 'repair-accepted', 'the repaired Stage is accepted', 'repair acceptance',
                         lambda: (lambda s: s if stage_accepted(stage_goal(s, uid, 'FAILURE_A07_TOUR')) else None)(self.snapshot()), TOURNAMENT_SECONDS, uid)
        tour = stage_goal(s, uid, 'FAILURE_A07_TOUR')
        admitted = tour['status'].get('admittedRevision', {}).get('key', {}).get('revision')
        verification = execution(tour, 'verificationExecution')
        self.record(P, 'repair-accepted', admitted == 2 and verification['attempt'] == 2 and verification['targetRevision'] == 2,
                    'the tournament Stage is accepted on admitted revision 2 by its second evaluation',
                    admittedRevision=admitted, verification=dict(identity(verification), targetRevision=verification['targetRevision']),
                    ready=status_of(tour, 'Ready'))
        s = self.observe(P, 'bounded-exhaustion', 'the bounded Stage exhausts repair', 'repair exhaustion',
                         lambda: (lambda s: s if status_of(stage_goal(s, uid, 'FAILURE_A07_BOUND'), 'Ready')['reason'] == 'StageRepairExhausted' else None)(self.snapshot()),
                         OUTCOME_SECONDS, uid)
        snapshot, receipts, _ = self.final_accounting(P, name)
        tour, bound = stage_goal(snapshot, uid, 'FAILURE_A07_TOUR'), stage_goal(snapshot, uid, 'FAILURE_A07_BOUND')

        def owned(kind, stage):
            return [r['execution'] for r in receipts if r['kind'] == kind and r['owner'].get('uid') == stage['metadata']['uid']]
        rounds = {}
        for e in owned('stage-planner-settlements', tour):
            rounds[e['targetRevision']] = rounds.get(e['targetRevision'], 0) + 1
        outcomes = sorted(e['attempt'] for e in owned('stage-outcome-settlements', tour))
        self.record(P, 'tournament-rounds', rounds == {1: ROUND_JOBS, 2: ROUND_JOBS} and outcomes == [1, 2],
                    f'each tournament revision settles {ROUND_JOBS} planning Jobs and the Stage settles two evaluations',
                    plannerReceiptsByRevision={str(k): v for k, v in sorted(rounds.items())}, outcomeAttempts=outcomes)
        bounded_outcomes = owned('stage-outcome-settlements', bound)
        repairs = [e for e in owned('stage-planner-settlements', bound) if e['targetRevision'] > 1]
        ready = status_of(bound, 'Ready')
        self.record(P, 'bounded-exhaustion', ready['status'] == 'False' and len(bounded_outcomes) == 1 and not repairs
                    and not stage_accepted(bound),
                    'with zero repairs allowed, one REPAIRABLE evaluation ends in StageRepairExhausted and no repair planner',
                    ready=ready, outcomes=[identity(e) for e in bounded_outcomes], repairPlanners=len(repairs))

    def a07_merge(self):
        P = 'a07-merge'
        name, uid = self.apply(P)
        opened = set()

        def first():
            """Left executes only once right's check runs, so right's check starts on the base without left."""
            s = self.snapshot()
            right = execution(task_named(s, uid, 'right'), 'stageCheckExecution')
            if not opened and right and live_pod(s, right.get('jobUID')):
                self.release('left.executor')
                opened.add('left.executor')
            accepted = [k for k in ('left', 'right') if task_accepted(task_named(s, uid, k))]
            return accepted or None
        accepted = self.observe(P, 'one-accepted', 'one sibling is accepted', 'first sibling acceptance', first, FIRST_ACCEPTANCE_SECONDS, uid)
        self.record(P, 'one-accepted', len(accepted) == 1, 'exactly one of the two siblings writing the same line is accepted first',
                    accepted=accepted)
        winner, loser = accepted[0], 'right' if accepted == ['left'] else 'left'
        self.record(P, 'restart', True, 'the manager restarts between the acceptance and the conflicting integration',
                    **self.restart_manager())
        self.release('right.check')
        self.observe(P, 'conflict-held', 'the other sibling stops at integration', 'integration conflict',
                     lambda: status_of(task_named(self.snapshot(), uid, loser), 'StageCheckReady')['reason'] == 'TaskIntegrationIncomplete',
                     OUTCOME_SECONDS)
        held = self.unchanged('conflicted Task', lambda: (lambda t: (task_accepted(t), status_of(t, 'StageCheckReady')['reason']))(
            task_named(self.snapshot(), uid, loser)))
        snapshot = self.snapshot()
        task = task_named(snapshot, uid, loser)
        self.record(P, 'conflict-held', held['unchanged'] and not task_accepted(task) and task_accepted(task_named(snapshot, uid, winner))
                    and status_of(task, 'StageCheckReady')['reason'] == 'TaskIntegrationIncomplete',
                    'the conflicting sibling reports TaskIntegrationIncomplete and stays unaccepted while the first stays accepted',
                    task=loser, check=status_of(task, 'StageCheckReady'), ready=status_of(task, 'StageReady'),
                    execution=identity(execution(task, 'stageCheckExecution')), quiet=held)
        self.final_accounting(P, name)

    def a07_stale(self):
        """Record, without asserting a policy, whether a stale-base recheck consumes an infrastructure attempt."""
        P = 'a07-stale'
        name, uid = self.apply(P)
        seen = {}

        def accepted_early():
            s = self.snapshot()
            late = execution(task_named(s, uid, 'late'), 'stageCheckExecution')
            if late and late['attempt'] == 1 and 'late' not in seen:
                seen['late'] = dict(identity(late), requestedAt=late['requestedAt'], executorID=late['executorID'])
            # The fast sibling executes only once the slow check runs on the base without it.
            if 'early' not in seen and late and late['attempt'] == 1 and live_pod(s, late.get('jobUID')):
                self.release('early.executor')
                seen['early'] = True
            early = task_named(s, uid, 'early')
            return early if task_accepted(early) else None
        early = self.observe(P, 'early-accepted', 'the fast sibling is accepted', 'early acceptance', accepted_early, FIRST_ACCEPTANCE_SECONDS, uid)
        accepted_at = condition(early, 'StageReady').get('lastTransitionTime', '')
        self.record(P, 'early-accepted', True, 'the fast sibling reaches TaskAccepted', acceptedAt=accepted_at)
        self.release('late.check')

        def resolved():
            s = self.snapshot()
            late = task_named(s, uid, 'late')
            e = execution(late, 'stageCheckExecution')
            if e and e['attempt'] == 1 and 'late' not in seen:
                seen['late'] = dict(identity(e), requestedAt=e['requestedAt'], executorID=e['executorID'])
            reason = status_of(late, 'StageCheckReady')['reason']
            if reason == 'TaskIntegrationRecheckExhausted' or (e and e['attempt'] >= 2) or task_accepted(late):
                return late
            return None
        late = self.observe(P, 'stale-base-recheck', 'the slow sibling meets the moved base', 'stale base', resolved, OUTCOME_SECONDS)
        e = execution(late, 'stageCheckExecution')
        check = status_of(late, 'StageCheckReady')
        first = seen.get('late')
        stale = bool(first) and timestamp(first['requestedAt']) is not None and timestamp(accepted_at) is not None \
            and timestamp(first['requestedAt']) <= timestamp(accepted_at)
        refused = check['reason'] == 'TaskIntegrationRecheckExhausted'
        rechecked = e['attempt'] >= 2
        self.record(P, 'stale-base-recheck', stale and (refused or rechecked),
                    'the slow check began before the fast sibling integrated, and the moved base either produced a second check or was refused',
                    maxInfrastructureAttempts=PROCEDURES[P][2], firstCheck=first, earlyAcceptedAt=accepted_at,
                    current=identity(e), condition=check, accepted=task_accepted(late),
                    consumesInfrastructureAttempt=refused if (refused or rechecked) else 'unobserved')
        self.final_accounting(P, name)

    def a07_accept(self):
        P = 'a07-accept'
        name, uid = self.apply(P)

        def running():
            s = self.snapshot()
            task = task_named(s, uid, 'gate')
            e = execution(task, 'stageCheckExecution')
            return (task, e) if e and live_pod(s, e.get('jobUID')) else None
        task, check = self.wait('gate check', running, FIRST_CHECK_SECONDS, uid)
        before = identity(check)
        rbac = self.deny('tasks/status')
        self.release('gate.check')
        exited = self.wait('gate check exit', lambda: terminated(self.snapshot(), before['jobUID']), HELD_EXIT_SECONDS)

        def task_status():
            return task_named(self.snapshot(), uid, 'gate')['status']
        frozen = task_status()
        quiet_denied = self.unchanged('Task status while denied', task_status)
        self.record(P, 'status-denied', rbac['canI'] == dict(patch='no', update='no') and quiet_denied['unchanged']
                    and not task_accepted(task_named(self.snapshot(), uid, 'gate')),
                    'with tasks/status withdrawn, the finished check cannot record completion or acceptance',
                    rbac=rbac, checkExit=exited, quiet=quiet_denied)
        restart = self.restart_manager()
        quiet_restarted = self.unchanged('Task status after restart', task_status)
        self.record(P, 'restart-while-denied', quiet_restarted['unchanged'] and task_status() == frozen,
                    'a new manager Pod starts while the denial holds and the Task status stays frozen', restart=restart, quiet=quiet_restarted)
        restored = self.restore()
        self.record(P, 'rbac-restored', len(restored) == 1 and restored[0]['rulesSHA256'] == restored[0]['originalRulesSHA256']
                    and restored[0]['canI'] == dict(patch='yes', update='yes'),
                    'the manager role returns to its exact original rules', restored=restored)
        s = self.observe(P, 'accepted-once', 'the Task is accepted after restore', 'gate acceptance',
                         lambda: (lambda s: s if task_accepted(task_named(s, uid, 'gate')) else None)(self.snapshot()), STEP_SECONDS)
        task = task_named(s, uid, 'gate')
        after = identity(execution(task, 'stageCheckExecution'))
        receipts, refs = self.receipts(uid)
        checks = [r for r in receipts if r['kind'] == 'task-check-settlements' and r['owner'].get('uid') == task['metadata']['uid']]
        acceptances = [r for r in refs if r.startswith(owner_prefix('task-acceptances', task['metadata']['uid']))]
        self.record(P, 'accepted-once', after['id'] == before['id'] and after['jobUID'] == before['jobUID'] and len(checks) == 1
                    and len(acceptances) == 1,
                    'the original check completes the acceptance, with one check receipt and one acceptance reference',
                    before=before, after=after, checkReceipts=len(checks), acceptanceRefs=acceptances)
        s = self.observe(P, 'project-accepted', 'the Project is accepted', 'Project acceptance',
                         lambda: (lambda s: s if project_accepted(self.project(name, s)) else None)(self.snapshot()), OUTCOME_SECONDS)
        self.record(P, 'project-accepted', stage_accepted(root_stage(s, uid)),
                    'the root Stage and the Project are accepted after the interrupted acceptance',
                    root=status_of(root_stage(s, uid), 'Ready'), project=status_of(self.project(name, s), 'StageReady'))
        self.final_accounting(P, name)

    # -- protocol

    def execute(self):
        with self.processes.scope(self.processes.clock() + TOTAL_SECONDS):
            self.preflight()
            self.prepare()
            self.install()
            for procedure in self.procedures:
                if procedure in EXCLUSIVE:
                    self.attempt(procedure)
            self.together([p for p in self.procedures if p not in EXCLUSIVE])

    def attempt(self, procedure):
        """Run one procedure. Its failure ends it alone; a changed cluster identity ends the run."""
        self.seen.procedure = procedure
        try:
            getattr(self, procedure.replace('-', '_'))()
        except Failure as error:
            self.event('procedure-failed', procedure=procedure, error=str(error)[:500])
            self.preserve(procedure)
        except Exception as error:
            # A driver defect ends this procedure only; the location makes it actionable.
            frame = traceback.extract_tb(error.__traceback__)[-1]
            self.event('procedure-failed', procedure=procedure, error=f'{type(error).__name__}: {error}'[:500],
                       where=f'{pathlib.Path(frame.filename).name}:{frame.lineno} in {frame.name}')
            self.preserve(procedure)
        finally:
            if self.denials:
                self.event('restored', procedure=procedure, rules=self.restore())
        self.verify_identity()

    def together(self, procedures):
        """Run procedures in threads under this thread's deadline. Anything that would end the run halts them all first.

        Completion is read from events, not Thread.join: an interrupt inside join can leave a finished thread joinable only at the bound.
        """
        deadline, errors = self.processes.deadline, []
        done = [threading.Event() for _ in procedures]

        def run(procedure, finished):
            try:
                with self.processes.scope(deadline):
                    self.attempt(procedure)
            except BaseException as error:
                errors.append(error)
                self.processes.halt.set()
            finally:
                finished.set()
        threads = [threading.Thread(target=run, args=(p, e), name=p, daemon=True) for p, e in zip(procedures, done)]
        try:
            for thread in threads:
                thread.start()
            for finished in done:
                while not finished.wait(.2):
                    pass
        except BaseException:
            self.processes.halt.set()
            # Every command a procedure runs is bounded, so each thread sees the halt soon.
            end = time.monotonic() + 120
            for thread, finished in zip(threads, done):
                if thread.ident is not None:
                    finished.wait(max(0, end - time.monotonic()))
            raise
        if errors:
            raise errors[0]

    def preserve(self, procedure):
        """Keep a failed procedure's manager log and objects. Each restart already kept its outgoing Pod's log."""
        ns = self.target.namespace
        try:
            self.write(procedure + '-manager.log', self.kubectl(
                'logs', '-n', ns, 'deployment/' + ns + '-controller-manager', '--tail=-1', limit=32 * 1024**2))
            s = self.snapshot()
            self.write(procedure + '-objects.json', shared.raw({k: s[k] for k in ('Project', 'Stage', 'Task', 'Job')}))
        except (Failure, Unavailable) as error:
            self.event('preserve-failed', procedure=procedure, error=str(error)[:300])

    def run(self):
        state, fields = 'FAIL', {}
        try:
            self.execute()
        except BaseException as error:
            fields['error'] = f'{type(error).__name__}: {error}'[:500]
        finally:
            # Every procedure thread has stopped; restore, diagnosis and cleanup run again.
            self.processes.halt.clear()
            # A denied role would keep cleanup from settling the Projects.
            try:
                if self.denials:
                    with self.processes.scope(self.processes.clock() + 120):
                        fields['restored'] = self.restore()
            except BaseException as error:
                fields['restored'] = dict(state='INCOMPLETE', error=f'{type(error).__name__}: {error}'[:500])
            failed = 'error' in fields or any(c['state'] != 'PASS' for c in self.complete())
            if self.ledger['namespace'] and failed:
                try:
                    with self.processes.scope(self.processes.clock() + 30):
                        fields['diagnosis'] = self.diagnose()
                except Exception as failure:
                    fields['diagnosis'] = type(failure).__name__
            try:
                fields['cleanup'] = self.cleanup()
            except BaseException as error:
                fields['cleanup'] = dict(state='INCOMPLETE', error=f'{type(error).__name__}: {error}'[:500])
        checks = self.complete()
        if 'error' not in fields and not self.denials and fields.get('cleanup', {}).get('state') == 'removed' \
                and checks and all(c['state'] == 'PASS' for c in checks):
            state = 'PASS'
        self.checks = checks
        self.save(state, **fields)
        return state


def plan():
    return dict(mode='INERT', liveActions='NOT RUN', roles=list(ROLES), totalSeconds=TOTAL_SECONDS,
                procedures={k: dict(project=v[0], goal=v[1], maxInfrastructureAttempts=v[2], checks=list(v[3])) for k, v in PROCEDURES.items()},
                tournament=TOURNAMENT, roundJobs=ROUND_JOBS,
                sourceSHA256={p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in (HERE / 'failure.py', HERE / 'fault_server.py')})


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('mode', nargs='?', choices=['plan', 'execute', 'cleanup'], default='plan')
    parser.add_argument('--kubeconfig')
    parser.add_argument('--context')
    parser.add_argument('--node-uid')
    parser.add_argument('--namespace')
    parser.add_argument('--image', action='append', default=[], metavar='ROLE=REF@sha256:DIGEST')
    parser.add_argument('--tide', help='absolute path of the tide CLI built from this checkout')
    parser.add_argument('--root', help='fresh evidence directory, or the retained one for cleanup')
    parser.add_argument('--procedure', action='append', choices=list(PROCEDURES), help='run only these procedures (default: all)')
    args = parser.parse_args(argv)
    if args.mode == 'plan':
        print(json.dumps(plan(), indent=1))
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
    qualification = Qualification(target, root, procedures=args.procedure)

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
        state = qualification.run()
    finally:
        signal.signal(signal.SIGTERM, previous)
    print(json.dumps(dict(state=state, evidence=str(root / 'evidence.json'))))
    return 0 if state == 'PASS' else 1


if __name__ == '__main__':
    raise SystemExit(main())
