"""Offline checks of the A06/A07 and billing-halt driver. Fakes stand in for the cluster; no process is started."""
import ast
import contextlib
import hashlib
import io
import json
import pathlib
import re
import sys
import tempfile
import threading
import unittest
from unittest import mock

sys.dont_write_bytecode = True
HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import failure  # noqa: E402

base, shared, Failure = failure.base, failure.shared, failure.Failure
NS = 'tide-failure-test'
PROJECT_UID = '11111111-2222-3333-4444-555555555555'
NODE_UID = '99999999-8888-7777-6666-555555555555'
DENIED_AT = '2026-12-17T10:00:00Z'


def target():
    images = {role: f'example.invalid/{role}@sha256:' + '0' * 64 for role in failure.ROLES}
    return base.Target('/fake/kubeconfig', 'fake', NODE_UID, NS, images, '/fake/tide')


def cond(kind, status, reason, message='', at='2026-12-17T10:00:00Z'):
    return dict(type=kind, status=status, reason=reason, message=message, lastTransitionTime=at, observedGeneration=1)


def exe(id_, job, state='Running', settled=False, cents=None, attempt=1, **fields):
    # The API omits settled, jobUID and settledCostCents while they are empty.
    value = dict(id=id_, state=state, attempt=attempt, requestedAt='2026-12-17T09:00:00Z',
                 executorID='tide-stage-task-exec', dispatchStartedAt='2026-12-17T09:00:01Z', **fields)
    if job:
        value['jobUID'] = job
    if settled:
        value['settled'] = True
    if cents is not None:
        value['settledCostCents'] = cents
    return value


def check_exe(id_, job, **fields):
    fields.setdefault('parent', dict(name='stage-root', uid='stage-uid', revision=1, planDigest='a' * 64, childKey='x'))
    return exe(id_, job, **fields)


def task(key, conditions=(), work=None, check=None):
    status = dict(conditions=list(conditions))
    if work:
        status['stageExecution'] = work
    if check:
        status['stageCheckExecution'] = check
    return dict(kind='Task', metadata=dict(name='task-' + key, uid='uid-' + key, generation=1),
                spec=dict(projectRef=dict(kind='Project', name='p', uid=PROJECT_UID), stageRef=dict(childKey=key)), status=status)


def stage(goal, conditions=(), parent='Stage', **status):
    return dict(kind='Stage', metadata=dict(name='stage-' + goal.lower(), uid='uid-' + goal, generation=1),
                spec=dict(projectRef=dict(kind='Project', name='p', uid=PROJECT_UID), parentRef=dict(kind=parent), goal=goal),
                status=dict(conditions=list(conditions), **status))


def project(name, conditions=(), cents=0, annotations=None):
    return dict(kind='Project', metadata=dict(name=name, uid=PROJECT_UID, generation=1, annotations=annotations or {}),
                spec=dict(topologyMode='stages'),
                status=dict(conditions=list(conditions), budget=dict(costSpentCents=cents, tokensSpent=10 * cents)))


def pod(job, running=False, finished=None, exit_code=0):
    state = dict(running=dict(startedAt='2026-12-17T09:00:02Z')) if running else dict(
        terminated=dict(exitCode=exit_code, finishedAt=finished or '2026-12-17T10:05:00Z'))
    return dict(kind='Pod', metadata=dict(uid='pod-' + job, ownerReferences=[dict(kind='Job', uid=job)]),
                status=dict(containerStatuses=[dict(name='subagent', containerID='c-' + job, state=state)]))


def job(uid, owner, active=0):
    return dict(kind='Job', metadata=dict(name='job-' + uid, uid=uid, ownerReferences=[dict(uid=owner)]), status=dict(active=active))


def snapshot(projects, stages=(), tasks=(), jobs=(), pods=()):
    return dict(Project=list(projects), Stage=list(stages), Task=list(tasks), Job=list(jobs), Pod=list(pods))


def receipt(kind, owner, execution):
    return dict(ref=f'refs/tide/{kind}/x/{execution["id"]}', object='0' * 40, kind=kind, owner=dict(uid=owner), execution=execution)


def lease(holder_pod, transitions, acquired='2026-12-17T10:00:00.000000Z'):
    return dict(kind='Lease', metadata=dict(name=failure.LEASE, resourceVersion=str(transitions)),
                spec=dict(holderIdentity=holder_pod + '_0f0e', leaseTransitions=transitions, acquireTime=acquired))


def accepted_task(key, work, check):
    return task(key, [cond('StageReady', 'True', 'TaskAccepted')], work, check)


class Clock(base.Runner):
    def __init__(self):
        super().__init__()
        self.now = 0.0

    def clock(self):
        return self.now

    def call(self, *args, **kwargs):
        raise AssertionError('offline tests start no process')


class Scripted(failure.Qualification):
    """A driver whose cluster is a function of the faults it has injected."""

    def __init__(self, root, procedure, scene, receipts=(), refs=(), events=(), tide=None):
        clock = Clock()
        super().__init__(target(), root, clock, lambda seconds: setattr(clock, 'now', clock.now + seconds), [procedure])
        self.scene, self.phase, self.calls, self.actions = scene, set(), 0, []
        self.fixed_receipts, self.fixed_refs, self.fixed_events = receipts if callable(receipts) else list(receipts), list(refs), list(events)
        self.tide_answers = tide or {}
        self.pod, self.transitions = 'm1', 4
        self.release_log, self.holds_log = [], []
        self.marks, self.tide_calls = [failure.CREDPROXY_MARK], []

    def list_objects(self):
        self.calls += 1
        # A JSON round trip: the copy kubectl's output would be, at a fraction of deepcopy's cost.
        return json.loads(json.dumps(self.scene(self)))

    def apply(self, procedure):
        self.project_uids[procedure] = PROJECT_UID
        return failure.PROCEDURES[procedure][0], PROJECT_UID

    def deny(self, resource):
        self.phase.add('denied')
        self.actions.append('deny')
        self.denials.append(dict(resource=resource))
        return dict(resource=resource, canI=dict(patch='no', update='no'), deniedAt=DENIED_AT,
                    deniedRulesSHA256=shared.sha(shared.raw(['denied'])))

    def restore(self):
        result = [dict(resource=d['resource'], rulesSHA256='r', originalRulesSHA256='r', canI=dict(patch='yes', update='yes'))
                  for d in self.denials]
        self.denials = []
        self.phase.add('restored')
        return result

    def role(self):
        return dict(rules=['denied' if self.denials else 'original'])

    def manager(self):
        return dict(metadata=dict(name='manager-' + self.pod, uid=self.pod), spec=dict(serviceAccountName='manager'))

    def lease(self):
        return lease('manager-' + self.pod, self.transitions)

    def rotate_manager(self, previous, before, last):
        self.phase.add('restarted')
        self.actions.append('restart')
        self.pod, self.transitions = 'm' + str(int(self.pod[1:]) + 1), self.transitions + 1
        return self.manager(), self.lease()

    def release(self, name, reason='driver', procedure=None):
        self.phase.add('released:' + name)
        self.actions.append('release:' + name)
        self.released.add(name)
        self.release_log.append((name, reason, procedure))

    def provider(self, task, exhausted):
        action = ('exhaust:' if exhausted else 'refill:') + task
        self.phase.add(action)
        self.actions.append(action)

    def credproxy_marks(self, pod):
        if pod != 'pod-ja':
            raise AssertionError('the credproxy log of another Pod was read: ' + pod)
        return self.marks

    def delete_job(self, value):
        self.phase.add('deleted:' + value['metadata']['uid'])
        return dict(jobUID=value['metadata']['uid'])

    def receipts(self, uid):
        return self.fixed_receipts(self) if callable(self.fixed_receipts) else self.fixed_receipts, self.fixed_refs

    def fault_events(self):
        return self.fixed_events

    def hold_lines(self):
        return self.holds_log(self) if callable(self.holds_log) else list(self.holds_log)

    def tide(self, *args):
        self.phase.add('tide:' + args[-1])
        self.tide_calls.append(args)
        self.actions.append('tide:' + args[-1])
        return self.tide_answers[args[-1]]


@contextlib.contextmanager
def scripted(procedure, scene, **fields):
    with tempfile.TemporaryDirectory() as root:
        yield Scripted(pathlib.Path(root), procedure, scene, **fields)


def states(q):
    return {c['name']: c['state'] for c in q.checks}


# ------------------------------------------------------------------ A07 accept

def accept_scene(changed_check=False):
    running = check_exe('check-1', 'jc')

    def scene(q):
        name = 'a07-accept'
        if 'restored' not in q.phase:
            pods = [pod('jc', running='released:gate.check' not in q.phase)]
            return snapshot([project(name)], [stage('FAILURE_A07_ACCEPT_ROOT', parent='Project')],
                            [task('gate', [cond('StageReady', 'False', 'TaskAcceptancePending')], exe('exec-1', 'je', 'Completed', True, 1), running)],
                            [job('jc', 'uid-gate', active=1)], pods)
        final = check_exe('check-2' if changed_check else 'check-1', 'jc', state='Completed', settled=True, settledCostCents=1)
        return snapshot([project(name, [cond('StageReady', 'True', 'StageProjectAccepted')], cents=2)],
                        [stage('FAILURE_A07_ACCEPT_ROOT', [cond('Ready', 'True', 'StageAccepted')], parent='Project')],
                        [accepted_task('gate', exe('exec-1', 'je', 'Completed', True, 1), final)], [job('jc', 'uid-gate')], [pod('jc')])
    return scene


def accept_receipts(check_id='check-1'):
    return [receipt('task-settlements', 'uid-gate', exe('exec-1', 'je', 'Completed', True, 1)),
            receipt('task-check-settlements', 'uid-gate', check_exe(check_id, 'jc', state='Completed', settled=True, cents=1))]


ACCEPT_REFS = [failure.owner_prefix('task-acceptances', 'uid-gate') + 'abc']


class AcceptProcedure(unittest.TestCase):
    def test_interrupted_acceptance_passes_every_check(self):
        with scripted('a07-accept', accept_scene(), receipts=accept_receipts(), refs=ACCEPT_REFS) as q:
            q.a07_accept()
            self.assertEqual(set(states(q).values()), {'PASS'})
            self.assertEqual([c['name'] for c in q.complete()], list(failure.PROCEDURES['a07-accept'][3]))
            # The held check is released only once the denial is in force.
            self.assertEqual(q.actions, ['deny', 'release:gate.check', 'restart'])

    def test_a_second_check_is_not_an_exact_acceptance(self):
        with scripted('a07-accept', accept_scene(changed_check=True), receipts=accept_receipts('check-2'), refs=ACCEPT_REFS) as q:
            with self.assertRaises(Failure):
                q.a07_accept()
            self.assertEqual(states(q)['accepted-once'], 'FAIL')

    def test_a_second_acceptance_reference_fails(self):
        with scripted('a07-accept', accept_scene(), receipts=accept_receipts(), refs=ACCEPT_REFS * 2) as q:
            with self.assertRaises(Failure):
                q.a07_accept()
            self.assertEqual(states(q)['accepted-once'], 'FAIL')

    def root_unverified_scene(self, snapshots):
        def scene(q):
            value = accept_scene()(q)
            if failure.project_accepted(value['Project'][0]) and q.unverified_reads < snapshots:
                q.unverified_reads += 1
                value['Stage'][0]['status']['conditions'] = [cond('Ready', 'False', 'StageAcceptanceUnverified')]
            return value
        return scene

    def test_a_root_reverifying_behind_the_project_passes_once_both_are_accepted(self):
        with scripted('a07-accept', self.root_unverified_scene(2), receipts=accept_receipts(), refs=ACCEPT_REFS) as q:
            q.unverified_reads = 0
            q.a07_accept()
            self.assertEqual(set(states(q).values()), {'PASS'})
            self.assertEqual(q.unverified_reads, 2)

    def test_a_root_that_stays_unverified_fails_project_acceptance(self):
        with scripted('a07-accept', self.root_unverified_scene(10 ** 6), receipts=accept_receipts(), refs=ACCEPT_REFS) as q:
            q.unverified_reads = 0
            with self.assertRaises(Failure):
                q.a07_accept()
            self.assertEqual(states(q)['project-accepted'], 'FAIL')

    def test_one_cent_of_unarchived_spend_fails_settlement(self):
        def scene(q):
            value = accept_scene()(q)
            value['Project'][0]['status']['budget']['costSpentCents'] += 1
            return value
        with scripted('a07-accept', scene, receipts=accept_receipts(), refs=ACCEPT_REFS) as q:
            with self.assertRaises(Failure):
                q.a07_accept()
            self.assertEqual(states(q)['exact-settlement'], 'FAIL')
            self.assertEqual(q.checks[-1]['observed']['errors'], ['archived 2 cents, Project 3'])

    def test_a_denial_lost_before_the_turn_is_not_restarted(self):
        with scripted('a07-accept', accept_scene(), receipts=accept_receipts(), refs=ACCEPT_REFS) as q:
            q.role = lambda: dict(rules=['original'])
            with self.assertRaises(Failure):
                q.a07_accept()
            self.assertEqual(states(q), {'status-denied': 'PASS', 'restart-while-denied': 'FAIL'})
            self.assertEqual(q.checks[-1]['observed']['error'], 'pre-restart state lost before the restart')
            self.assertEqual(q.actions, ['deny', 'release:gate.check'])

    def test_status_that_moves_during_the_denial_fails(self):
        def scene(q):
            value = accept_scene()(q)
            if 'denied' in q.phase and 'restored' not in q.phase:
                value['Task'][0]['status']['conditions'][0]['message'] = str(q.calls)
            return value
        with scripted('a07-accept', scene, receipts=accept_receipts(), refs=ACCEPT_REFS) as q:
            with self.assertRaises(Failure):
                q.a07_accept()
            self.assertEqual(states(q), {'status-denied': 'FAIL'})


# ------------------------------------------------------------------- A07 stale

def stale_scene(outcome, late_requested='2026-12-17T09:00:00Z'):
    def scene(q):
        early_done, late_done = 'released:early.executor' in q.phase, 'released:late.check' in q.phase
        early_ready = [cond('StageReady', 'True', 'TaskAccepted', at='2026-12-17T09:05:00Z')] if early_done else []
        first = check_exe('late-1', 'jl', state='Completed' if late_done else 'Running', settled=late_done, cents=1)
        first['requestedAt'] = late_requested
        late, conditions = first, []
        if late_done:
            if outcome == 'refused':
                conditions = [cond('StageCheckReady', 'False', 'TaskIntegrationRecheckExhausted', 'original infrastructure attempt bound reached')]
            elif outcome == 'rechecked':
                late = check_exe('late-2', 'jl2', state='Completed', settled=True, cents=1, attempt=2)
                conditions = [cond('StageReady', 'True', 'TaskAccepted')]
            else:
                conditions = [cond('StageReady', 'True', 'TaskAccepted')]
        tasks = [task('early', early_ready, exe('e1', 'je1', 'Completed', True, 1), check_exe('early-1', 'jc1', state='Completed', settled=True, cents=1)),
                 task('late', conditions, exe('e2', 'je2', 'Completed', True, 1), late)]
        return snapshot([project('a07-stale', cents=4 if outcome != 'rechecked' else 5)], tasks=tasks, pods=[pod('jl', running=not late_done)])
    return scene


def stale_receipts(outcome):
    result = [receipt('task-settlements', 'uid-early', exe('e1', 'je1', 'Completed', True, 1)),
              receipt('task-check-settlements', 'uid-early', check_exe('early-1', 'jc1', state='Completed', settled=True, cents=1)),
              receipt('task-settlements', 'uid-late', exe('e2', 'je2', 'Completed', True, 1)),
              receipt('task-check-settlements', 'uid-late', check_exe('late-1', 'jl', state='Completed', settled=True, cents=1))]
    if outcome == 'rechecked':
        result.append(receipt('task-check-settlements', 'uid-late', check_exe('late-2', 'jl2', state='Completed', settled=True, cents=1, attempt=2)))
    return result


class StaleProcedure(unittest.TestCase):
    def run_stale(self, outcome, **scene):
        with scripted('a07-stale', stale_scene(outcome, **scene), receipts=stale_receipts(outcome)) as q:
            try:
                q.a07_stale()
            except Failure:
                pass
            return next(c for c in q.checks if c['name'] == 'stale-base-recheck'), states(q)

    def test_refused_recheck_records_that_it_consumes_an_attempt(self):
        check, all_states = self.run_stale('refused')
        self.assertEqual(check['state'], 'PASS')
        self.assertIs(check['observed']['consumesInfrastructureAttempt'], True)
        self.assertEqual(set(all_states.values()), {'PASS'})

    def test_the_fast_sibling_runs_only_after_the_slow_check_and_the_slow_check_ends_after_it(self):
        with scripted('a07-stale', stale_scene('refused'), receipts=stale_receipts('refused')) as q:
            q.a07_stale()
            self.assertEqual(q.actions, ['release:early.executor', 'release:late.check'])

    def test_second_check_records_that_it_does_not(self):
        check, _ = self.run_stale('rechecked')
        self.assertEqual(check['state'], 'PASS')
        self.assertIs(check['observed']['consumesInfrastructureAttempt'], False)

    def test_acceptance_without_a_stale_base_is_a_contradiction(self):
        # Acceptance on attempt 1 means the window was never exercised; the wait stops at the first such observation.
        check, _ = self.run_stale('accepted')
        self.assertEqual(check['state'], 'FAIL')
        self.assertEqual(check['observed']['contradiction']['reason'], 'late was accepted by check attempt 1')

    def test_a_check_requested_after_the_base_moved_is_not_stale(self):
        check, _ = self.run_stale('refused', late_requested='2026-12-17T09:06:00Z')
        self.assertEqual(check['state'], 'FAIL')


# ------------------------------------------------------------------- A07 relay

def relay_at(point):
    """Relay's Task at one sub-point of its prepared retry, up to the restart."""
    def scene(q):
        value = relay_scene(q)
        # The third observation shows attempt 1 failed; the restart's re-read is the fourth.
        if q.calls > 3 and 'restarted' not in q.phase and point != 'pre-bind':
            second = check_exe('relay-2', 'j2', attempt=2, state='Running')
            if point == 'settled':
                second.update(state='Completed', settled=True, settledCostCents=1)
            value['Task'][0]['status']['stageCheckExecution'] = second
            if point in ('in-flight', 'settled'):
                value['Pod'].append(dict(pod('j2', running=point == 'in-flight'), metadata=dict(uid='pod-j2', ownerReferences=[dict(kind='Job', uid='j2')])))
                value['Pod'][-1]['status']['startTime'] = '2026-12-17T09:10:00Z'
        return value
    return scene


def relay_scene(q):
    if q.calls <= 2:
        check, conditions = check_exe('relay-1', 'j1'), []
    elif 'restarted' not in q.phase:
        check = check_exe('relay-1', 'j1', state='Failed', settled=True, cents=10, finishedAt='2026-12-17T09:05:00Z')
        conditions = [cond('StageCheckReady', 'False', 'TaskInfrastructureRetry')]
    else:
        check = check_exe('relay-2', 'j2', state='Completed', settled=True, cents=1, attempt=2)
        conditions = [cond('StageReady', 'True', 'TaskAccepted')]
    project_conditions = [cond('StageReady', 'True', 'StageProjectAccepted')] if 'restarted' in q.phase else []
    return snapshot([project('a07-relay', project_conditions, cents=12)], tasks=[task('relay', conditions, exe('e', 'je', 'Completed', True, 1), check)])


RELAY_RECEIPTS = [receipt('task-settlements', 'uid-relay', exe('e', 'je', 'Completed', True, 1)),
                  receipt('task-check-settlements', 'uid-relay', check_exe('relay-1', 'j1', state='Failed', settled=True, cents=10)),
                  receipt('task-check-settlements', 'uid-relay', check_exe('relay-2', 'j2', state='Completed', settled=True, cents=1, attempt=2))]
RESET = dict(event='fixture-fault', kind='transport-reset', task='relay')


class RelayProcedure(unittest.TestCase):
    def test_one_reset_and_an_accepted_retry_pass(self):
        with scripted('a07-relay', relay_scene, receipts=RELAY_RECEIPTS, events=[RESET]) as q:
            q.a07_relay()
            self.assertEqual(set(states(q).values()), {'PASS'})

    def test_the_project_acceptance_wait_records_its_outcome_dispatch(self):
        def scene(q):
            value = relay_scene(q)
            if 'restarted' in q.phase:
                value['Task'][0]['spec']['stageRef']['uid'] = 'uid-FAILURE_A07_RELAY'
                value['Task'][0]['status']['conditions'] = [cond('StageReady', 'True', 'TaskAccepted', at='2026-12-17T10:00:00Z')]
                value['Stage'] = [stage('FAILURE_A07_RELAY', [cond('Ready', 'True', 'StageAccepted')], parent='Project',
                                        verificationExecution=exe('eval-1', 'jv1', 'Completed', True, 1))]
                outcome = job('jv1', 'uid-FAILURE_A07_RELAY')
                outcome['metadata']['creationTimestamp'] = '2026-12-17T10:00:40Z'
                value['Job'] = [outcome]
                value['Project'][0]['status']['budget'].update(costSpentCents=13, tokensSpent=130)
            return value
        receipts = RELAY_RECEIPTS + [receipt('stage-outcome-settlements', 'uid-FAILURE_A07_RELAY', exe('eval-1', 'jv1', 'Completed', True, 1))]
        with scripted('a07-relay', scene, receipts=receipts, events=[RESET]) as q:
            q.a07_relay()
            self.assertEqual(set(states(q).values()), {'PASS'})
            injected = next(c for c in q.checks if c['name'] == 'fault-injected')
            self.assertEqual(injected['observed']['outcomeDispatchLatency'], 40)

    def test_a_second_reset_fails(self):
        with scripted('a07-relay', relay_scene, receipts=RELAY_RECEIPTS, events=[RESET, RESET]) as q:
            with self.assertRaises(Failure):
                q.a07_relay()
            self.assertEqual(states(q)['fault-injected'], 'FAIL')

    def test_the_restart_records_which_sub_point_of_the_retry_it_met(self):
        for point in ('pre-bind', 'bound-no-pod', 'in-flight'):
            with self.subTest(point=point), scripted('a07-relay', relay_at(point), receipts=RELAY_RECEIPTS, events=[RESET]) as q:
                q.a07_relay()
                self.assertEqual(set(states(q).values()), {'PASS'})
                self.assertEqual(q.actions, ['restart'])
                pre = next(c for c in q.checks if c['name'] == 'restart')['observed']['preRestart']
                self.assertEqual(pre['subPoint'], point)
                self.assertEqual(pre['attempt1'], dict(id='relay-1', jobUID='j1', finishedAt='2026-12-17T09:05:00Z', state='Failed'))
                if point == 'pre-bind':
                    self.assertNotIn('attempt2', pre)
                else:
                    self.assertEqual(pre['attempt2'], dict(id='relay-2', jobUID='j2', dispatchStartedAt='2026-12-17T09:00:01Z'))
                self.assertEqual('pod' in pre, point == 'in-flight')

    def test_a_retry_that_settled_before_the_turn_is_not_restarted(self):
        with scripted('a07-relay', relay_at('settled'), receipts=RELAY_RECEIPTS, events=[RESET]) as q:
            with self.assertRaises(Failure):
                q.a07_relay()
            restart = next(c for c in q.checks if c['name'] == 'restart')
            self.assertEqual((restart['state'], restart['observed']['error']), ('FAIL', 'pre-restart state lost before the restart'))
            self.assertEqual(q.actions, [])

    def test_a_repeated_check_identity_fails(self):
        repeated = RELAY_RECEIPTS[:2] + [receipt('task-check-settlements', 'uid-relay', check_exe('relay-1', 'j2', state='Completed', settled=True, cents=1, attempt=2))]
        with scripted('a07-relay', relay_scene, receipts=repeated, events=[RESET]) as q:
            with self.assertRaises(Failure):
                q.a07_relay()
            self.assertEqual(states(q)['no-duplicate-executions'], 'FAIL')


# ------------------------------------------------------------------- A07 merge

def merge_scene(q):
    left_done, right_done = 'released:left.executor' in q.phase, 'released:right.check' in q.phase
    left = task('left', [cond('StageReady', 'True', 'TaskAccepted')] if left_done else [],
                exe('el', 'jel', 'Completed' if left_done else 'Running', left_done, 1 if left_done else None),
                check_exe('cl', 'jcl', state='Completed', settled=True, cents=1) if left_done else None)
    right_conditions = [cond('StageCheckReady', 'False', 'TaskIntegrationIncomplete')] if right_done else []
    right = task('right', right_conditions, exe('er', 'jer', 'Completed', True, 1),
                 check_exe('cr', 'jcr', state='Completed' if right_done else 'Running', settled=right_done, cents=1 if right_done else None))
    return snapshot([project('a07-merge', cents=4)], tasks=[left, right], pods=[pod('jcr', running=not right_done)])


MERGE_RECEIPTS = [receipt('task-settlements', 'uid-left', exe('el', 'jel', 'Completed', True, 1)),
                  receipt('task-check-settlements', 'uid-left', check_exe('cl', 'jcl', state='Completed', settled=True, cents=1)),
                  receipt('task-settlements', 'uid-right', exe('er', 'jer', 'Completed', True, 1)),
                  receipt('task-check-settlements', 'uid-right', check_exe('cr', 'jcr', state='Completed', settled=True, cents=1))]


class MergeProcedure(unittest.TestCase):
    def test_the_conflict_is_released_only_after_the_restart(self):
        with scripted('a07-merge', merge_scene, receipts=MERGE_RECEIPTS) as q:
            q.a07_merge()
            self.assertEqual(set(states(q).values()), {'PASS'})
            self.assertEqual(q.actions, ['release:left.executor', 'restart', 'release:right.check'])

    def test_the_held_conflict_records_whether_it_outlived_the_restart(self):
        def held(seq, released, hold='right.check'):
            return dict(event='fixture-hold', hold=hold, released=released, seconds=45.0, seq=seq)
        final = failure.HELD_REQUESTS['right.check']
        # A round that ran out before the release is routine: the next round is held again.
        # Only the hold's final request, its verdict, answering unreleased means the hold ran out.
        # Rounds before the arrival, and other holds' lines, are never counted.
        arrival = [held(1, False), held(2, False), held(final, False, 'late.check')]
        for name, before, after, state, counts in (
                ('answered', arrival, [held(3, True), held(4, True)], 'released', (0, 2)),
                ('round ran out', arrival, [held(3, False), held(4, True)], 'released', (1, 1)),
                ('verdict released', arrival, [held(n, False) for n in range(3, final)] + [held(final, True)], 'released', (final - 3, 1)),
                ('verdict ran out', arrival, [held(n, False) for n in range(3, final + 1)], 'expired', (final - 2, 0)),
                ('verdict ran out before the arrival', [held(n, False) for n in range(1, final + 1)], [], 'expired', (0, 0))):
            with self.subTest(name), scripted('a07-merge', merge_scene, receipts=MERGE_RECEIPTS) as q:
                q.holds_log = lambda q, before=before, after=after: before + (after if 'released:right.check' in q.phase else [])
                q.a07_merge()
                observed = next(c for c in q.checks if c['name'] == 'conflict-held')['observed']
                watermark = max(v['seq'] for v in before if v['hold'] == 'right.check')
                self.assertEqual(observed['holdState'], dict(hold='right.check', state=state, watermark=watermark, finalRequest=final,
                                                             expiredCount=counts[0], releasedCount=counts[1]))
                self.assertEqual(set(states(q).values()), {'PASS'})

    def test_every_concurrent_hold_ends_on_its_seventeenth_request(self):
        self.assertEqual({h: failure.HELD_REQUESTS[h] for h in failure.fixture.CONCURRENT_HOLDS},
                         {h: 17 for h in failure.fixture.CONCURRENT_HOLDS})

    def test_right_accepted_first_is_a_lost_hold(self):
        # Right's check is held until after the restart, so right can only be accepted first if its hold was lost.
        def scene(q):
            value = merge_scene(q)
            value['Task'][1]['status']['conditions'] = [cond('StageReady', 'True', 'TaskAccepted')]
            return value
        with scripted('a07-merge', scene, receipts=MERGE_RECEIPTS) as q:
            with self.assertRaises(Failure):
                q.a07_merge()
            self.assertEqual(states(q), {'one-accepted': 'FAIL'})
            self.assertEqual(q.checks[-1]['observed']['contradiction']['reason'],
                             'right was accepted or its check settled before right.check was released')

    def test_a_conflict_that_settled_before_the_turn_is_not_restarted(self):
        def scene(q):
            value = merge_scene(q)
            # Left is accepted on the second observation; the restart's re-read is the third.
            if 'released:left.executor' in q.phase and q.calls > 2:
                value['Task'][1]['status']['stageCheckExecution'].update(state='Completed', settled=True, settledCostCents=1)
                value['Pod'] = [pod('jcr')]
            return value
        with scripted('a07-merge', scene, receipts=MERGE_RECEIPTS) as q:
            with self.assertRaises(Failure):
                q.a07_merge()
            self.assertEqual(states(q), {'one-accepted': 'PASS', 'restart': 'FAIL'})
            self.assertEqual(q.checks[-1]['observed']['error'], 'pre-restart state lost before the restart')
            self.assertEqual(q.actions, ['release:left.executor'])


# ---------------------------------------------------------------------- A06

def a06_scene(dependent_message='prerequisite: task acceptance receipt absent', failed_reason='TaskExecutorFailed',
              failed_message='Executor exec-f failed with blocked. Review', late_sibling=False):
    blocked_check = check_exe('check-b', 'jb')
    message = ('Verification blocked. Review the retained verdict before running tide resume task/task-blocked --namespace '
               f'{NS} --project-uid {PROJECT_UID} --expected-uid uid-blocked --stage-uid stage-uid --revision 1 --digest '
               + 'a' * 64 + ' --execution-id check-b')

    def scene(q):
        p, done = 'restored' in q.phase, 'tide:check-b' in q.phase
        unknown_job = 'deleted:ju' not in q.phase
        settled = p and 'released:sibling.executor' in q.phase
        if settled and late_sibling:
            # The sibling executor keeps running for a few observations after the hold is released.
            q.sibling_polls = getattr(q, 'sibling_polls', 0) + 1
            settled = q.sibling_polls > 4
        sibling_work = exe('exec-s', 'js', 'Completed' if settled else 'Running', settled, 1 if settled else None)
        blocked = task('blocked', [], exe('exec-b', 'jbe', 'Completed', True, 1),
                       dict(blocked_check, state='Completed', settled=True, settledCostCents=1) if p else blocked_check)
        project_conditions = []
        annotations = {}
        if p and not done:
            blocked['status']['conditions'] = [cond('VerifyHalt', 'True', 'StageVerificationBlocked', message),
                                               cond('StageReady', 'False', 'StageVerificationBlocked', message)]
            project_conditions = [cond('VerifyHalt', 'True', 'StageVerificationBlocked', message),
                                  cond('StageReady', 'False', 'StageVerificationBlocked', message)]
        if done:
            resolved = cond('VerifyHalt', 'False', 'StageVerificationResolved', 'released')
            blocked['status']['conditions'] = [resolved, cond('StageReady', 'False', 'StageVerificationResolved')]
            project_conditions = [resolved, cond('StageReady', 'False', 'StageVerificationResolved')]
            annotations = {failure.RESOLUTION: 'check-b'}
        sibling = task('sibling', [cond('StageReady', 'True', 'TaskAccepted')] if done else [], sibling_work,
                       check_exe('check-s', 'jcs', state='Completed', settled=True, cents=1) if done else None)
        tasks = [blocked, sibling,
                 task('unknown', [cond('StageReady', 'False', 'TaskExecutorUnknown')] if not unknown_job else [],
                      exe('exec-u', 'ju', 'Unknown' if not unknown_job else 'Running', not unknown_job, 10 if not unknown_job else None)),
                 task('failed', [cond('StageReady', 'False', failed_reason, failed_message)],
                      exe('exec-f', 'jf', 'Failed', True, 1)),
                 task('dependent', [cond('StageDispatchReady', 'False', 'StageDispatchHeld', dependent_message)])]
        pods = [pod('jb', running='released:blocked.check' not in q.phase), pod('js', running=not settled, finished='2026-12-17T10:01:00Z')]
        jobs = [job('jb', 'uid-blocked'), job('js', 'uid-sibling')]
        if unknown_job:
            pods.append(pod('ju', running=True))
            jobs.append(job('ju', 'uid-unknown', active=1))
        return snapshot([project('a06-failure', project_conditions, cents=15, annotations=annotations)],
                        [stage('FAILURE_A06_ROOT', [cond('Ready', 'False', 'StageAcceptancePending')], parent='Project')], tasks, jobs, pods)
    return scene


A06_RECEIPTS = [receipt('task-settlements', 'uid-' + k, exe('exec-' + k[0], 'j' + k[0] + ('e' if k == 'blocked' else ''), s, True, c))
                for k, s, c in (('blocked', 'Completed', 1), ('sibling', 'Completed', 1), ('unknown', 'Unknown', 10), ('failed', 'Failed', 1))]
A06_RECEIPTS[1]['execution']['jobUID'] = 'js'
A06_RECEIPTS[2]['execution']['jobUID'] = 'ju'
A06_RECEIPTS += [receipt('task-check-settlements', 'uid-blocked', check_exe('check-b', 'jb', state='Completed', settled=True, cents=1)),
                 receipt('task-check-settlements', 'uid-sibling', check_exe('check-s', 'jcs', state='Completed', settled=True, cents=1))]
A06_TIDE = {'exec-b': (1, 'Error: verification owner or execution changed'),
            'check-b': (0, 'tide: released task/task-blocked verification hold for check-b at revision 1.')}


class A06Procedure(unittest.TestCase):
    def run_a06(self, scene, **fields):
        fields.setdefault('receipts', A06_RECEIPTS)
        fields.setdefault('tide', A06_TIDE)
        with scripted('a06', scene, **fields) as q:
            try:
                q.a06()
            except Failure:
                pass
            return q

    def test_holds_progress_and_exact_resume_pass(self):
        q = self.run_a06(a06_scene())
        self.assertEqual([c['name'] for c in q.checks if c['state'] != 'PASS'], [])
        # Both held Jobs are released only once the denial is in force; the deleted executor never is.
        self.assertEqual(q.actions, ['deny', 'release:blocked.check', 'release:sibling.executor', 'restart', 'tide:exec-b', 'tide:check-b'])
        self.assertEqual(len(q.complete()), len(failure.PROCEDURES['a06'][3]))
        self.assertEqual(q.checks[[c['name'] for c in q.checks].index('stale-resume-refused')]['observed']['exit'], 1)

    def test_a_project_status_changed_before_the_turn_is_not_restarted(self):
        scene = a06_scene()

        def changed(q):
            value = scene(q)
            if q.calls > getattr(q, 'restart_poll', 10 ** 6):
                value['Project'][0]['status']['budget']['costSpentCents'] += 1
            return value
        with scripted('a06', changed, receipts=A06_RECEIPTS, tide=A06_TIDE) as q:
            original = q.unchanged

            def unchanged(label, read, seconds=failure.QUIET_SECONDS):
                result = original(label, read, seconds)
                q.restart_poll = q.calls
                return result
            q.unchanged = unchanged
            with self.assertRaises(Failure):
                q.a06()
            self.assertEqual(states(q), {'status-denied': 'PASS', 'restart-while-denied': 'FAIL'})
            self.assertEqual(q.checks[-1]['observed']['error'], 'pre-restart state lost before the restart')
            self.assertNotIn('restart', q.actions)

    def test_sibling_still_running_after_release_is_awaited(self):
        q = self.run_a06(a06_scene(late_sibling=True))
        self.assertEqual([c['name'] for c in q.checks if c['state'] != 'PASS'], [])

    def test_accepted_stale_resume_fails(self):
        q = self.run_a06(a06_scene(), tide=dict(A06_TIDE, **{'exec-b': (0, 'released')}))
        self.assertEqual(states(q)['stale-resume-refused'], 'FAIL')

    def test_dependent_held_for_another_reason_fails(self):
        q = self.run_a06(a06_scene(dependent_message='billing hold'))
        self.assertEqual(states(q)['dependent-held'], 'FAIL')

    def test_failed_executor_needs_its_own_reason(self):
        q = self.run_a06(a06_scene(failed_reason='TaskAcceptancePending'))
        self.assertEqual(states(q)['failed-executor'], 'FAIL')

    def test_failed_executor_needs_the_worker_terminal_reason(self):
        q = self.run_a06(a06_scene(failed_message='Executor exec-f failed with exit 137. Review'))
        self.assertEqual(states(q)['failed-executor'], 'FAIL')


# --------------------------------------------------------------- billing halt

def go_text(path, pattern):
    """The product's own string literal, its concatenated parts joined."""
    found = re.search(pattern, (base.REPO / path).read_text(), re.S)
    return ''.join(re.findall(r'"((?:[^"\\]|\\.)*)"', found.group(1)))


HALT_FORMAT = go_text('internal/controller/billing_halt.go', r'Message: fmt\.Sprintf\((.*?), executionID, project\.Name, project\.Namespace, project\.UID\)')
LANE_UID = 'uid-' + failure.LANE
BILLING_TIDE = {LANE_UID: (1, f'Error: tide: project "billing-halt" is {PROJECT_UID}, which is not incarnation {LANE_UID}'),
                PROJECT_UID: (0, f'tide: released the billing hold on project "billing-halt" ({PROJECT_UID}); new dispatch may resume')}
REFUSED = dict(event='fixture-fault', kind='credit-exhausted', task='alpha')
FULL = f'ancestor Stage stage-{failure.LANE.lower()} {failure.CAPACITY_FULL}'


def billing_work(q):
    """Every execution at this point of the procedure, by Task key and slot. The refused Task is alpha."""
    halted, settled_, resumed = 'released:alpha.executor' in q.phase, 'released:beta.executor' in q.phase, 'tide:' + PROJECT_UID in q.phase
    work = {('alpha', 'work'): exe('exec-a', 'ja', 'Failed', True, 10) if halted else exe('exec-a', 'ja'),
            ('beta', 'work'): exe('exec-b', 'jb', 'Completed', True, 1) if settled_ else exe('exec-b', 'jb')}
    if resumed:
        work.update({('beta', 'check'): check_exe('check-b', 'jcb', state='Completed', settled=True, cents=1),
                     ('gamma', 'work'): exe('exec-g', 'jg', 'Completed', True, 1),
                     ('gamma', 'check'): check_exe('check-g', 'jcg', state='Completed', settled=True, cents=1)})
    return work


def billing_scene(change=lambda q, value: None):
    def scene(q):
        halted, settled_, resumed = 'released:alpha.executor' in q.phase, 'released:beta.executor' in q.phase, 'tide:' + PROJECT_UID in q.phase
        work, conditions, annotations = billing_work(q), {k: [] for k in failure.LANE_TASKS}, {}
        hold = f'ExecutionHeld: Project billing-halt has {failure.BILLING_HOLD}'
        halt = []
        if halted:
            halt = [cond('BillingHalt', 'True', 'CreditBalanceTooLow', HALT_FORMAT.replace('%s', '{}').format('exec-a', 'billing-halt', NS, PROJECT_UID))]
            conditions['alpha'] = [cond('StageReady', 'False', 'TaskExecutorFailed', 'Executor exec-a failed with tool_failure.')]
        if resumed:
            halt = [cond('BillingHalt', 'False', 'BillingResumed')]
            annotations = {failure.BILLING_RESUMED_AT: '2026-12-17T10:06:00Z'}
            conditions['beta'] = conditions['gamma'] = [cond('StageReady', 'True', 'TaskAccepted')]
        else:
            conditions['gamma'] = [cond('StageDispatchReady', 'False', 'StageDispatchHeld', hold if halted else FULL)]
            if settled_:
                conditions['beta'] = [cond('StageCheckReady', 'False', 'StageCheckHeld', hold)]
        pods = [pod('ja', running=not halted), pod('jb', running=not settled_)]
        pods[0]['metadata']['name'], pods[1]['metadata']['name'] = 'pod-ja', 'pod-jb'
        if halted:
            pods[0]['status']['containerStatuses'][0]['state']['terminated'].update(exitCode=1, message=json.dumps(
                dict(exitCode=1, reason='billing-halt: agent-error: Error code: 429', terminalReason='tool_failure')))
        value = snapshot([project('billing-halt', halt, sum(e.get('settledCostCents', 0) for e in work.values()), annotations)],
                         [stage('FAILURE_BILLING_ROOT', [cond('Ready', 'False', 'StageAcceptancePending')], parent='Project'),
                          stage(failure.LANE, [cond('Ready', 'False', 'StageAcceptancePending')])],
                         [task(k, conditions[k], work.get((k, 'work')), work.get((k, 'check'))) for k in failure.LANE_TASKS],
                         [job(e['jobUID'], 'uid-' + k, active=int(not e.get('settled'))) for (k, _), e in work.items()], pods)
        change(q, value)
        return value
    return scene


def billing_receipts(q):
    return [receipt('task-settlements' if slot == 'work' else 'task-check-settlements', 'uid-' + k, e)
            for (k, slot), e in billing_work(q).items() if e.get('settled')]


def in_window(q):
    """Mark the quiet window, so a scene can change only inside it."""
    original = q.unchanged

    def unchanged(*args):
        q.phase.add('window')
        return original(*args)
    q.unchanged = unchanged


def halt_of(value):
    return value['Project'][0]['status']['conditions'][0]


class BillingHaltProcedure(unittest.TestCase):
    def run_billing(self, change=lambda q, value: None, setup=lambda q: None, **fields):
        fields.setdefault('receipts', billing_receipts)
        fields.setdefault('events', [REFUSED])
        with scripted('billing-halt', billing_scene(change), **dict(dict(tide=BILLING_TIDE), **fields)) as q:
            q.holds_log = [dict(event='fixture-hold', hold='alpha.executor', released=True, seq=1)]
            in_window(q)
            setup(q)
            try:
                q.billing_halt()
            except Failure:
                pass
            return q

    def assertStopsAt(self, name, q):
        self.assertEqual([c['name'] for c in q.checks if c['state'] == 'FAIL'], [name])
        self.assertEqual(q.checks[-1]['name'] if q.checks[-1]['state'] == 'FAIL' else None, name)

    def test_halt_settlement_quiet_and_exact_resume_pass(self):
        q = self.run_billing()
        self.assertEqual([c['name'] for c in q.checks if c['state'] != 'PASS'], [])
        self.assertEqual([c['name'] for c in q.complete()], list(failure.PROCEDURES['billing-halt'][3]))
        self.assertEqual({c['state'] for c in q.complete()}, {'PASS'})
        # The provider is switched off before the refused request is let go, and back on before the operator resumes.
        self.assertEqual(q.actions, ['exhaust:alpha', 'release:alpha.executor', 'release:beta.executor', 'tide:' + LANE_UID,
                                     'refill:alpha', 'release:gamma.executor', 'tide:' + PROJECT_UID])
        # The resume is the condition message's own command, not one the driver builds.
        self.assertEqual(q.tide_calls[-1], ('resume', 'billing-halt', '--namespace', NS, '--billing', '--project-uid', PROJECT_UID))

    def test_the_roles_follow_whichever_two_executors_took_the_slots(self):
        def change(q, value):
            for v in value['Task']:
                key = v['spec']['stageRef']['childKey']
                v['spec']['stageRef']['childKey'] = dict(alpha='beta', beta='gamma', gamma='alpha')[key]
        q = self.run_billing(change)
        observed = q.checks[0]['observed']
        self.assertEqual((observed['exhausted']['task'], observed['running']['task'], observed['queued']['task']), ('beta', 'gamma', 'alpha'))
        self.assertEqual(q.actions[:2], ['exhaust:beta', 'release:beta.executor'])

    def test_the_trigger_waits_for_two_running_executors_and_a_third_without_a_slot(self):
        def one(q, value):
            value['Pod'].pop()

        def not_full(q, value):
            value['Task'][2]['status']['conditions'] = [cond('StageDispatchReady', 'False', 'StageDispatchHeld', 'containing approval is absent')]
        for change in (one, not_full):
            with self.subTest(change=change.__name__):
                q = self.run_billing(change)
                self.assertStopsAt('work-in-flight', q)
                self.assertEqual(q.actions, [])

    def test_a_halt_that_names_anything_else_fails(self):
        def message(old, new):
            def change(q, value):
                if 'released:alpha.executor' in q.phase:
                    halt_of(value)['message'] = halt_of(value)['message'].replace(old, new)
            return change

        def reason(q, value):
            if 'released:alpha.executor' in q.phase:
                halt_of(value)['reason'] = 'Other'

        def running_ended(q, value):
            if 'released:alpha.executor' in q.phase:
                value['Pod'].pop()
        for name, change in (('execution', message('exec-a', 'exec-b')), ('project UID', message(PROJECT_UID, NODE_UID)),
                             ('project', message('resume billing-halt', 'resume other')), ('namespace', message('--namespace ' + NS, '--namespace other')),
                             ('no command', message('tide resume', 'ask')),
                             ('reason', reason), ('running', running_ended)):
            with self.subTest(changed=name):
                self.assertStopsAt('billing-halted', self.run_billing(change))

    def test_the_refusal_must_cross_credproxy_and_the_worker_exactly_once(self):
        def stub(**fields):
            def change(q, value):
                state = value['Pod'][0]['status']['containerStatuses'][0]['state'].get('terminated')
                if state:
                    state['message'] = json.dumps(dict(json.loads(state['message']), **fields))
            return change

        def unread(q, value):
            value['Pod'][0]['status']['containerStatuses'][0]['state'].get('terminated', {}).pop('message', None)
        mark = failure.CREDPROXY_MARK
        for name, fields in (('unclassified', dict(setup=lambda q: q.marks.clear())), ('classified twice', dict(setup=lambda q: q.marks.append(mark))),
                             ('never refused', dict(events=[])), ('refused twice', dict(events=[REFUSED] * 2)),
                             ('another Task', dict(events=[dict(REFUSED, task='beta')])),
                             ('worker reason', dict(change=stub(reason='agent-error: Error code: 429'))),
                             ('worker exit', dict(change=stub(exitCode=0))), ('no worker message', dict(change=unread))):
            with self.subTest(changed=name):
                self.assertStopsAt('provider-exhausted', self.run_billing(**fields))

    def test_a_refusal_that_never_halts_keeps_where_the_signal_was_lost(self):
        def unhalted(q, value):
            value['Project'][0]['status']['conditions'] = []
        q = self.run_billing(unhalted, setup=lambda q: q.marks.clear())
        self.assertStopsAt('billing-halted', q)
        self.assertIn('timed out: billing halt', q.checks[-1]['observed']['unobservable'])
        lost = next(e for e in q.events if e['step'] == 'billing-halt-missing')
        self.assertEqual((lost['refusals'], lost['credproxy'], lost['worker']['exitCode']), ([REFUSED], [], 1))

    def test_the_running_executor_must_settle_its_own_charge_under_the_halt(self):
        def beta(**fields):
            def change(q, value):
                if 'released:beta.executor' in q.phase:
                    value['Task'][1]['status']['stageExecution'].update(fields)
            return change

        def lifted(q, value):
            if 'released:beta.executor' in q.phase:
                halt_of(value)['status'] = 'False'
        for name, change in (('failed', beta(state='Failed')), ('another charge', beta(settledCostCents=2)), ('another Job', beta(jobUID='jb2')),
                             ('unsettled', beta(settled=False)), ('halt lifted', lifted)):
            with self.subTest(changed=name):
                self.assertStopsAt('running-settled', self.run_billing(change))
        self.assertStopsAt('running-settled', self.run_billing(receipts=lambda q: billing_receipts(q)[:1]))
        # The sum alone would still be exact if the charge were archived under another Task.
        misfiled = lambda q: [dict(r, owner=dict(uid='uid-gamma')) if r['owner']['uid'] == 'uid-beta' else r for r in billing_receipts(q)]
        self.assertStopsAt('running-settled', self.run_billing(receipts=misfiled))

    def test_nothing_may_start_while_the_halt_stands(self):
        def after(phase, act):
            def change(q, value):
                if phase in q.phase and 'tide:' + LANE_UID not in q.phase:
                    act(value)
            return change

        def a_job(owner):
            return lambda value: value['Job'].append(job('jx', owner))

        def an_intent(value):
            value['Task'][2]['status']['stageExecution'] = exe('exec-g', None, 'Requested')
        for name, act in (('Stage Job', a_job(LANE_UID)), ('Task Job', a_job('uid-gamma')), ('check Job', a_job('uid-beta')),
                          ('Project Job', a_job(PROJECT_UID)), ('execution', an_intent)):
            with self.subTest(started=name, when='the quiet window'):
                self.assertStopsAt('quiet-while-halted', self.run_billing(after('window', act)))
            with self.subTest(started=name, when='the running work settles'):
                q = self.run_billing(after('released:beta.executor', act))
                self.assertStopsAt('running-settled', q)
                self.assertEqual(q.checks[-1]['observed']['contradiction']['reason'], 'work started after the provider was switched off')

    def test_a_quiet_window_needs_work_that_only_the_halt_holds(self):
        for index, kind, reason in ((1, 'StageCheckReady', 'StageCheckHeld'), (2, 'StageDispatchReady', 'StageDispatchHeld')):
            def change(q, value, index=index, kind=kind, reason=reason):
                if 'released:beta.executor' in q.phase:
                    value['Task'][index]['status']['conditions'] = [cond(kind, 'False', reason, 'project admission lease is held by another worker')]
            with self.subTest(held=kind):
                self.assertStopsAt('quiet-while-halted', self.run_billing(change))

    def test_a_wrong_uid_must_be_refused_and_change_nothing(self):
        def stamped(q, value):
            if 'tide:' + LANE_UID in q.phase:
                value['Project'][0]['metadata']['annotations'] = {failure.BILLING_RESUMED_AT: 'x'}

        def released(q, value):
            if 'tide:' + LANE_UID in q.phase:
                halt_of(value).update(status='False', reason='BillingResumed')
        refusal = BILLING_TIDE[LANE_UID][1]
        for name, fields in (('accepted', dict(tide=dict(BILLING_TIDE, **{LANE_UID: (0, refusal)}))),
                             ('refused for another reason', dict(tide=dict(BILLING_TIDE, **{LANE_UID: (1, 'Error: connection refused')}))),
                             ('annotation', dict(change=stamped)), ('halt', dict(change=released))):
            with self.subTest(changed=name):
                q = self.run_billing(**fields)
                self.assertStopsAt('wrong-uid-refused', q)
                self.assertNotIn('refill:alpha', q.actions)

    def test_the_resume_must_exit_zero_and_leave_both_marks(self):
        def after_resume(act):
            return lambda q, value: act(value) if 'tide:' + PROJECT_UID in q.phase else None
        for name, fields in (
                ('exit', dict(tide=dict(BILLING_TIDE, **{PROJECT_UID: (1, BILLING_TIDE[PROJECT_UID][1])}))),
                ('still halted', dict(change=after_resume(lambda value: halt_of(value).update(status='True')))),
                ('reason', dict(change=after_resume(lambda value: halt_of(value).update(reason='Other')))),
                ('no stamp', dict(change=after_resume(lambda value: value['Project'][0]['metadata']['annotations'].clear())))):
            with self.subTest(changed=name):
                self.assertStopsAt('exact-resume', self.run_billing(**fields))

    def test_the_held_work_must_start_anew_and_be_accepted(self):
        def after_resume(act):
            return lambda q, value: act(value) if 'tide:' + PROJECT_UID in q.phase else None

        def halted_again(value):
            value['Project'][0]['status']['conditions'].append(cond('BillingHalt', 'True', 'CreditBalanceTooLow', 'again'))
        for name, act in (
                ('queued unaccepted', lambda value: value['Task'][2]['status'].update(conditions=[])),
                ('running unaccepted', lambda value: value['Task'][1]['status'].update(conditions=[])),
                ('running executor repeated', lambda value: value['Task'][1]['status']['stageExecution'].update(id='exec-b2')),
                ('check reused a Job', lambda value: value['Task'][1]['status']['stageCheckExecution'].update(jobUID='jb')),
                ('queued failed', lambda value: value['Task'][2]['status']['stageExecution'].update(state='Failed')),
                ('refused attempt retried', lambda value: value['Task'][0]['status']['stageExecution'].update(id='exec-a2')),
                ('refused attempt accepted', lambda value: value['Task'][0]['status'].update(conditions=[cond('StageReady', 'True', 'TaskAccepted')])),
                ('halted again', halted_again)):
            with self.subTest(changed=name):
                self.assertStopsAt('held-work-completed', self.run_billing(after_resume(act)))

    def test_the_refused_attempt_stays_the_only_one_and_is_never_accepted(self):
        def finally_(act):
            return lambda q, value: act(value) if 'settling' in q.phase else None

        def settling(q):
            original = q.final_accounting
            q.final_accounting = lambda *args: q.phase.add('settling') or original(*args)
        for name, act in (
                ('second Job', lambda value: value['Job'].append(job('ja2', 'uid-alpha'))),
                ('accepted', lambda value: value['Task'][0]['status'].update(conditions=[cond('StageReady', 'True', 'TaskAccepted')])),
                ('lane accepted', lambda value: value['Stage'][1]['status'].update(conditions=[cond('Ready', 'True', 'StageAccepted')])),
                ('root accepted', lambda value: value['Stage'][0]['status'].update(conditions=[cond('Ready', 'True', 'StageAccepted')])),
                ('Project accepted', lambda value: value['Project'][0]['status']['conditions'].append(cond('StageReady', 'True', 'StageProjectAccepted'))),
                ('halted again', lambda value: halt_of(value).update(status='True', reason='CreditBalanceTooLow'))):
            with self.subTest(changed=name):
                self.assertStopsAt('exhausted-attempt-final', self.run_billing(finally_(act), settling))

        def later_request(q):
            q.holds_log = lambda q: [dict(hold='alpha.executor', seq=2 if 'refill:alpha' in q.phase else 1)]

        def unread(q):
            q.hold_watermark = lambda name: None
        for name, setup in (('later request', later_request), ('requests unread', unread)):
            with self.subTest(changed=name):
                self.assertStopsAt('exhausted-attempt-final', self.run_billing(setup=setup))
        accepted = [failure.owner_prefix('task-acceptances', 'uid-alpha') + 'abc']
        self.assertStopsAt('exhausted-attempt-final', self.run_billing(refs=accepted))
        checked = lambda q: billing_receipts(q) + ([receipt('task-check-settlements', 'uid-alpha', check_exe('check-a', 'jca', settled=True, cents=0))]
                                                   if 'settling' in q.phase else [])
        self.assertStopsAt('exhausted-attempt-final', self.run_billing(receipts=checked, setup=settling))

    def test_the_provider_switch_and_the_credproxy_log_use_the_named_containers(self):
        with tempfile.TemporaryDirectory() as root:
            q, calls = failure.Qualification(target(), root, Clock(), lambda seconds: None, ['billing-halt']), []
            lines = [b'2026/12/17 10:00:00 ' + failure.CREDPROXY_MARK.encode(), b'2026/12/17 10:00:01 credproxy listening', b'']

            def kubectl(*args, **kwargs):
                calls.append(args)
                return b'\n'.join(lines)
            q.kubectl = kubectl
            q.provider('alpha', exhausted=True)
            q.provider('alpha', exhausted=False)
            self.assertEqual(q.credproxy_marks('pod-ja'), [failure.CREDPROXY_MARK])
            exec_ = ('exec', '-n', NS, 'deployment/inference', '--')
            self.assertEqual(calls[0], exec_ + tuple(failure.fixture.release_command('alpha.exhausted')))
            self.assertEqual(calls[1], exec_ + tuple(failure.fixture.close_command('alpha.exhausted')))
            self.assertEqual(calls[2], ('logs', '-n', NS, 'pod-ja', '-c', 'tide-credproxy', '--tail=-1'))
            # A provider switch is not a hold: teardown never needs to open it.
            self.assertEqual(q.released, set())

    def test_every_text_the_billing_checks_read_is_the_products_own(self):
        read = lambda path: (base.REPO / path).read_text()
        self.assertEqual(failure.advertised_billing(HALT_FORMAT.replace('%s', '{}').format('e-1', 'p', 'ns', PROJECT_UID)),
                         dict(execution='e-1', command=['tide', 'resume', 'p', '--namespace', 'ns', '--billing', '--project-uid', PROJECT_UID]))
        self.assertIsNone(failure.advertised_billing('credit is exhausted'))
        classified = go_text('internal/credproxy/server.go', r'log\.Printf\(("billing-halt: .*?"), routePrefix, resp\.StatusCode\)')
        self.assertEqual(failure.CREDPROXY_MARK, classified % ('/openai', failure.fixture.EXHAUSTED_STATUS))
        self.assertIn(f'ContainerNameCredproxy = "{failure.CREDPROXY_CONTAINER}"', read('internal/dispatch/podjob/jobspec.go'))
        self.assertEqual(failure.WORKER_MARK, json.loads(read('pkg/dispatch/testdata/billing_halt_golden.json'))['reasonPrefix'])
        held = go_text('internal/stage/task_holds.go', r'fmt\.Errorf\(("%w: %s %s has %s execution hold"), ErrExecutionHeld')
        self.assertTrue(held.replace('%w: ', '').replace('%s', '{}').format('Project', 'p', 'BillingHalt').endswith('Project p has ' + failure.BILLING_HOLD))
        self.assertIn(f'errors.New("{failure.CAPACITY_FULL}")', read('internal/stage/task_capacity.go'))
        self.assertIn('ancestor Stage %s %w', read('internal/stage/task_capacity.go'))
        resume = read('cmd/tide/resume.go')
        self.assertIn('is %s, which is not incarnation %s', resume)
        self.assertIn('released the billing hold', resume)


# ------------------------------------------------------------- contradictions

def universe():
    """Every Task and Stage the fixture plans, running and unaccepted except left, under one Project."""
    root = stage('FAILURE_ROOT', parent='Project')
    stages = [root, stage(failure.TOUR), stage(failure.BOUND)]
    for s_ in stages:
        s_['metadata']['uid'] = 'uid-' + s_['spec']['goal']
    tasks = [task(k, [cond('StageReady', 'True', 'TaskAccepted')] if k == 'left' else [], exe('exec-' + k, 'j-' + k), check_exe('check-' + k, 'jc-' + k))
             for k in failure.fixture.TASKS]
    return snapshot([project('p')], stages, tasks)


def find(value, selector, key):
    if selector in ('task', 'tasks'):
        return next(t for t in value['Task'] if t['spec']['stageRef']['childKey'] == (key or 'relay'))
    if selector in ('stage', 'stages'):
        return next(v for v in value['Stage'] if v['spec']['goal'] == (key or failure.TOUR))
    if selector == 'root':
        return value['Stage'][0]
    return value['Project'][0]


def quiet_ctx():
    """Driver records under which no state rule holds in the universe."""
    return dict(unknown=dict(deleted=True), denial=dict(check=dict(id='check-blocked', jobUID='jc-blocked'),
                                                        sibling=dict(id='exec-sibling', jobUID='j-sibling')),
                before=dict(id='check-gate'),
                billing=dict(exhausted='alpha', running='beta', queued='gamma', before=dict(id='exec-alpha')))


def settle(e, state='Completed'):
    e.update(state=state, settled=True, settledCostCents=1)


def accept(value, key):
    find(value, 'task', key)['status']['conditions'].append(cond('StageReady', 'True', 'TaskAccepted'))


def unaccept(value, key):
    find(value, 'task', key)['status']['conditions'] = []


def attempt(value, key, n, settled_=False):
    e = check_exe(f'check-{key}-{n}', f'jc-{key}-{n}', attempt=n)
    if settled_:
        settle(e)
    find(value, 'task', key)['status']['stageCheckExecution'] = e


def accept_stage(value, goal, revision):
    v = find(value, 'stage', goal)
    v['status']['conditions'].append(cond('Ready', 'True', 'StageAccepted'))
    v['status']['admittedRevision'] = dict(key=dict(revision=revision))


# One scene for each state rule, by its label: (change the universe, then the driver records it reads).
STATE_SCENES = {
    'unknown reports TaskExecutorUnknown before its Job was deleted': (
        lambda v: find(v, 'task', 'unknown')['status']['conditions'].append(cond('StageReady', 'False', 'TaskExecutorUnknown')), dict(unknown=None)),
    'the unknown executor settled before the driver deleted its Job': (
        lambda v: settle(find(v, 'task', 'unknown')['status']['stageExecution'], 'Unknown'), dict(unknown=None)),
    'the sibling executor settled before the denial': (lambda v: settle(find(v, 'task', 'sibling')['status']['stageExecution']), dict(denial=None)),
    'the blocked check settled before the denial': (lambda v: settle(find(v, 'task', 'blocked')['status']['stageCheckExecution']), dict(denial=None)),
    'the blocked check Job failed without a terminated agent container': (
        lambda v: v['Job'].append(dict(job('jc-blocked', 'uid-blocked'), status=dict(failed=1))), {}),
    'the blocked check settled Failed or Unknown': (lambda v: settle(find(v, 'task', 'blocked')['status']['stageCheckExecution'], 'Failed'), {}),
    'the sibling execution differs from the one running at the denial': (
        lambda v: find(v, 'task', 'sibling')['status']['stageExecution'].update(id='exec-sibling-2'), {}),
    'the gate check settled before the denial': (lambda v: settle(find(v, 'task', 'gate')['status']['stageCheckExecution']), {}),
    'the gate check differs from the one denied': (lambda v: attempt(v, 'gate', 2), {}),
    'relay was accepted by check attempt 1': (lambda v: accept(v, 'relay'), {}),
    'a second relay check settled': (lambda v: attempt(v, 'relay', 2, settled_=True), {}),
    'relay reached check attempt 3': (lambda v: attempt(v, 'relay', 3), {}),
    'right was accepted or its check settled before right.check was released': (lambda v: accept(v, 'right'), {}),
    'left is not accepted': (lambda v: unaccept(v, 'left'), {}),
    'left is no longer accepted': (lambda v: unaccept(v, 'left'), {}),
    "right's check settled": (lambda v: settle(find(v, 'task', 'right')['status']['stageCheckExecution']), {}),
    "late's first check settled before early was accepted": (lambda v: settle(find(v, 'task', 'late')['status']['stageCheckExecution']), {}),
    'late was accepted by check attempt 1': (lambda v: accept(v, 'late'), {}),
    'the tournament Stage was accepted at revision 1': (lambda v: accept_stage(v, failure.TOUR, 1), {}),
    'a revision 2 evaluation settled': (
        lambda v: find(v, 'stage', failure.TOUR)['status'].update(verificationExecution=exe('eval-2', 'jv', 'Completed', True, 1, targetRevision=2)), {}),
    'a bound repair planner targets a later revision': (
        lambda v: find(v, 'stage', failure.BOUND)['status'].update(plannerExecution=exe('plan-2', 'jp', targetRevision=2)), {}),
    'a lane executor settled before the provider was switched off': (lambda v: settle(find(v, 'task', 'gamma')['status']['stageExecution'], 'Failed'), {}),
    'work started after the provider was switched off': (
        lambda v: None, dict(billing=dict(quiet_ctx()['billing'], executions=[], jobs=[]))),
    'the refused executor settled without failing': (lambda v: settle(find(v, 'task', 'alpha')['status']['stageExecution']), {}),
    'the running executor settled before its release': (lambda v: settle(find(v, 'task', 'beta')['status']['stageExecution']), {}),
    'the billing halt ended before the resume': (
        lambda v: find(v, 'project', None)['status']['conditions'].append(cond('BillingHalt', 'False', 'BillingResumed')),
        dict(billing=dict(quiet_ctx()['billing'], halted=True))),
    'the running executor settled without completing': (lambda v: settle(find(v, 'task', 'beta')['status']['stageExecution'], 'Unknown'), {}),
    'independent work failed after the resume': (lambda v: settle(find(v, 'task', 'gamma')['status']['stageExecution'], 'Failed'), {}),
    'the refused attempt was retried or accepted': (lambda v: find(v, 'task', 'alpha')['status']['stageExecution'].update(id='exec-alpha-2'), {}),
    'a Stage planner settled Unknown': (
        lambda v: find(v, 'stage', failure.TOUR)['status'].update(plannerExecution=exe('plan-tour', None, 'Unknown', True, 10)), {}),
}


def contradiction_cases():
    """Every row of every wait's table as (procedure, wait, the row's label, a scene showing it, driver records)."""
    for (procedure, label), rules in failure.CONTRADICTIONS.items():
        for rule in failure.GLOBAL + rules:
            if rule[0] == 'state':
                change, ctx = STATE_SCENES[rule[1]]
                value = universe()
                change(value)
                yield procedure, label, rule[1], value, dict(quiet_ctx(), **ctx)
                continue
            selector, key, types, reasons = rule
            for kind in types:
                for reason in reasons:
                    value = universe()
                    find(value, selector, key)['status']['conditions'].append(cond(kind, 'False', reason, 'shown ' + reason))
                    yield procedure, label, (kind, reason), value, quiet_ctx()


def wait_in(q, procedure, label, ctx):
    q.begin(procedure)
    q.seen.ctx.update(ctx)
    q.project_uids[procedure] = PROJECT_UID
    return q.wait(label, lambda: q.snapshot() and None, 600)


# --------------------------------------------------------------------- budgets

def frozen(name, **tasks_):
    """A Project whose work never changes."""
    return lambda q: snapshot([project(name)], tasks=[task(k, [], exe('e-' + k, 'j-' + k)) for k in tasks_ or ('x',)])


def capacity_held(name, others_move):
    """A Project whose only work waits on executor capacity that another Project's held executor occupies."""
    def scene(q):
        held = task('x', [cond('Waiting', 'True', 'ExecutorCapacityFull')])
        occupant = job('j-other', 'uid-other', active=1)
        if others_move:
            occupant['status']['active'] = 1 + q.calls % 2
        return snapshot([project(name)], tasks=[held], jobs=[occupant])
    return scene


def churning(name):
    """A Project whose work keeps changing but never reaches what the procedure waits for."""
    return lambda q: snapshot([project(name, [cond('Progress', 'True', 'Step' + str(q.calls))])])


def receipt_moves(name):
    """A Project whose only movement, every 100 s, is in its receipts: a reservation, a dispatch, a Job only the receipt
    names, that Job's Pod pending and then running, and a retry at the same ID. Then nothing moves."""
    def scene(q):
        step = min(int(q.processes.now // 100), 6)
        work = dict(id='e-x', state='Requested', attempt=2 if step >= 6 else 1, requestedAt='2026-12-17T09:00:00Z')
        if step >= 1:
            work['reservation'] = dict(reservedAt='2026-12-17T09:01:00Z')
        if step >= 2:
            work['dispatchStartedAt'] = '2026-12-17T09:02:00Z'
        jobs, pods = [], []
        if step >= 3:
            work.update(jobUID='j-x', state='Running')
            jobs.append(job('j-x', 'uid-unrelated', active=1))
        if step >= 4:
            pods.append(dict(kind='Pod', metadata=dict(uid='pod-x', ownerReferences=[dict(kind='Job', uid='j-x')]),
                             status=dict(phase='Pending' if step == 4 else 'Running')))
        return snapshot([project(name)], tasks=[task('x', [], work)], jobs=jobs, pods=pods)
    return scene


class Budgets(unittest.TestCase):
    def stuck(self, procedure, scene):
        with scripted(procedure, scene) as q:
            with self.assertRaises(Failure):
                getattr(q, procedure.replace('-', '_'))()
            failed = [c for c in q.checks if c['state'] == 'FAIL']
            return q.processes.now, failed[0]['observed'].get('unobservable', '') if failed else ''

    def test_a_stalled_step_fails_within_the_stall_bound(self):
        for procedure in ('a07-relay', 'a07-merge', 'a07-stale', 'a07-repair'):
            with self.subTest(procedure=procedure):
                elapsed, reason = self.stuck(procedure, frozen(failure.PROCEDURES[procedure][0]))
                self.assertLessEqual(elapsed, failure.STALL_SECONDS + 4)
                self.assertIn('stalled', reason)

    def test_a_shared_capacity_hold_waits_on_the_whole_namespace(self):
        # Live a07-merge stalled while its sibling waited on ExecutorCapacityFull behind other procedures' held executors.
        budget = failure.budget('a07-merge', 'first sibling acceptance')
        elapsed, reason = self.stuck('a07-merge', capacity_held('a07-merge', others_move=True))
        self.assertGreaterEqual(elapsed, budget)
        self.assertIn('timed out', reason)
        elapsed, reason = self.stuck('a07-merge', capacity_held('a07-merge', others_move=False))
        self.assertLessEqual(elapsed, failure.STALL_SECONDS + 4)
        self.assertIn('stalled', reason)

    def test_receipt_and_job_movement_resets_the_stall_bound(self):
        # Live a07-repair failed as stalled 47 s after its tournament planner's attempt 11 was reserved.
        elapsed, reason = self.stuck('a07-merge', receipt_moves('a07-merge'))
        self.assertGreaterEqual(elapsed, 600 + failure.STALL_SECONDS)
        self.assertLessEqual(elapsed, 600 + failure.STALL_SECONDS + 4)
        self.assertIn('stalled', reason)

    def test_moving_work_never_extends_the_wait_budget(self):
        for procedure, budget in (('a07-relay', failure.budget('a07-relay', 'relay retry')),
                                  ('a07-merge', failure.budget('a07-merge', 'first sibling acceptance')),
                                  ('a07-stale', failure.budget('a07-stale', 'early acceptance')),
                                  ('a07-repair', failure.budget('a07-repair', 'tournament repair'))):
            with self.subTest(procedure=procedure):
                elapsed, reason = self.stuck(procedure, churning(failure.PROCEDURES[procedure][0]))
                self.assertLessEqual(elapsed, budget + 4)
                self.assertGreaterEqual(elapsed, budget)
                self.assertIn('timed out', reason)

    def test_exclusive_waits_fail_within_six_minutes(self):
        self.assertLessEqual(max(failure.FIRST_CHECK_SECONDS, failure.OUTCOME_SECONDS,
                                 failure.SETTLE_SECONDS, failure.HELD_EXIT_SECONDS, failure.STEP_SECONDS), 360)
        self.assertLessEqual(failure.STALL_SECONDS, 180)

    def test_every_wait_names_its_budget(self):
        """No wait falls back to the base default, and none outlasts a named budget."""
        allowed = {'FIRST_CHECK_SECONDS', 'STEP_SECONDS', 'OUTCOME_SECONDS', 'HELD_EXIT_SECONDS',
                   'SETTLE_SECONDS', 'ROLLOUT_SECONDS', 'RESTART_SECONDS', 'RECEIPT_SECONDS', 'seconds'}
        calls = [c for c in ast.walk(ast.parse((HERE / 'failure.py').read_text())) if isinstance(c, ast.Call)
                 and isinstance(c.func, ast.Attribute) and c.func.attr in ('wait', 'observe') and isinstance(c.func.value, ast.Name)
                 and c.func.value.id == 'self']
        self.assertGreater(len(calls), 25)
        for call in calls:
            budget = call.args[2 if call.func.attr == 'wait' else 5] if len(call.args) > (2 if call.func.attr == 'wait' else 5) else None
            with self.subTest(line=call.lineno):
                self.assertIsNotNone(budget)
                if isinstance(budget, ast.Constant):
                    self.assertLessEqual(budget.value, 360)
                elif isinstance(budget, ast.Call):
                    # A derived budget names its own procedure and wait, which the Budgets table checks.
                    self.assertEqual(ast.unparse(budget.func), 'self.budget')
                    self.assertEqual(ast.unparse(budget.args[0]), 'P')
                else:
                    self.assertIn(getattr(budget, 'id', None), allowed)

    def test_each_concurrent_wait_budget_is_its_measured_components_at_one_and_a_half(self):
        m = failure.MEASURED
        expected = {  # wait: (components, seconds with O alone, seconds with O contended)
            ('a07-relay', 'relay retry'): ('B+3S+2R', 1020, 1020), ('a07-relay', 'relay acceptance'): ('S+A+3R', 810, 810),
            ('a07-relay', 'Project acceptance'): ('O+S+A+2R', 660, 1110), ('a07-relay', 'quiet a07-relay'): ('S+2R', 540, 540),
            ('a07-merge', 'first sibling acceptance'): ('B+4S+X+A+2R', 1350, 1350), ('a07-merge', 'integration conflict'): ('X+S+3R', 720, 720),
            ('a07-merge', 'quiet a07-merge'): ('S+2R', 540, 540),
            ('a07-stale', 'early acceptance'): ('B+4S+X+A+3R', 1500, 1500), ('a07-stale', 'stale base'): ('X+S+3R', 720, 720),
            ('a07-stale', 'quiet a07-stale'): ('S+3R', 720, 720),
            ('a07-repair', 'tournament repair'): ('B+4S+T+2A+O+S+2R', 2610, 3060), ('a07-repair', 'repair acceptance'): ('T+3S+2A+O+3R', 2310, 2760),
            ('a07-repair', 'repair exhaustion'): ('O+S+A+2R', 660, 1110), ('a07-repair', 'quiet a07-repair'): ('S+2R', 540, 540),
            ('billing-halt', 'billing fault window'): ('B+3S', 690, 690), ('billing-halt', 'held work acceptance'): ('3S+A', 750, 750)}
        self.assertEqual(set(failure.COMPONENTS), set(expected))

        def total(formula, o):
            values = dict(m, O=o)
            return sum(int(t[:-len(n)] or 1) * values[n] for t in formula.split('+') for n in [t.lstrip('0123456789')])
        for (procedure, label), (formula, alone, contended) in expected.items():
            with self.subTest(wait=label):
                self.assertEqual(sum(dict(m, O=0).get(c, 0) for c in failure.COMPONENTS[procedure, label] if c != 'O')
                                 + m['O_alone'] * failure.COMPONENTS[procedure, label].count('O'), total(formula, m['O_alone']))
                self.assertEqual(failure.budget(procedure, label), alone)
                self.assertEqual(failure.budget(procedure, label, 'contended-defect'), contended)
                self.assertEqual(alone, -(-1.5 * total(formula, m['O_alone']) // 30) * 30)
        # Each restarting procedure's waits carry the other restarters' R, and the first wait after its own restart one more.
        # billing-halt runs alone and restarts nothing.
        self.assertEqual(failure.K, {'a07-relay': 2, 'a07-merge': 2, 'a07-stale': 3, 'a07-repair': 2, 'billing-halt': 0})
        after_own = {('a07-relay', 'relay acceptance'), ('a07-merge', 'integration conflict'), ('a07-repair', 'repair acceptance')}
        for (procedure, label), components in failure.COMPONENTS.items():
            with self.subTest(restarts=label):
                self.assertEqual(components.count('R'), failure.K[procedure] + ((procedure, label) in after_own))
        for (procedure, label), measured in failure.MEASURED_WAITS.items():
            with self.subTest(measured=label):
                self.assertGreaterEqual(failure.budget(procedure, label), 1.5 * measured)

    def test_the_measured_table_holds_the_restart_bounds(self):
        m = failure.MEASURED
        self.assertEqual((m['RESTART_SECONDS'], m['TURN_SECONDS']), (120, 240))
        self.assertEqual((failure.RESTART_SECONDS, failure.TURN_SECONDS), (m['RESTART_SECONDS'], m['TURN_SECONDS']))
        # Two other procedures can restart before this one's turn.
        self.assertEqual(m['TURN_SECONDS'], (len(failure.RESTARTING) - 1) * m['RESTART_SECONDS'])

    def test_the_run_deadline_is_the_repair_critical_path(self):
        self.assertEqual((failure.total_seconds('alone'), failure.total_seconds('contended-defect')), (6210, 7560))
        self.assertEqual(failure.TOTAL_SECONDS, 6210)
        # billing-halt runs alone first, so only a run that selects it adds its path.
        self.assertEqual((failure.total_seconds('alone', ['a07-merge']), failure.total_seconds('alone', ['billing-halt'])), (6210, 8190))
        self.assertGreaterEqual(8190, failure.MEASURED['P0'] + failure.critical_path('billing-halt') + failure.critical_path('a07-repair'))
        for policy in failure.OUTCOME_POLICIES:
            for procedure in ('a07-relay', 'a07-merge', 'a07-stale'):
                with self.subTest(policy=policy, procedure=procedure):
                    self.assertGreaterEqual(failure.total_seconds(policy), failure.MEASURED['P0'] + failure.critical_path(procedure, policy))

    def test_the_stall_checked_waits_are_unchanged(self):
        tree = ast.parse((HERE / 'failure.py').read_text())
        stalled = sorted((c.func.attr, ast.unparse(c.args[0 if c.func.attr == 'wait' else 3]), ast.unparse(c.args[3 if c.func.attr == 'wait' else 6]))
                         for c in ast.walk(tree) if isinstance(c, ast.Call) and isinstance(c.func, ast.Attribute)
                         and c.func.attr in ('wait', 'observe') and isinstance(c.func.value, ast.Name) and c.func.value.id == 'self'
                         and len(c.args) > (3 if c.func.attr == 'wait' else 6))
        # As in 87f2057a, plus billing-halt's two waits on moving work. Its waits under the halt are frozen on purpose.
        self.assertEqual(stalled, sorted([
            ('observe', "'billing fault window'", 'uid'), ('observe', "'held work acceptance'", 'uid'),
            ('observe', "'quiet ' + name", 'self.project_uids[procedure]'), ('wait', "'A06 fault windows'", 'uid'),
            ('observe', "'relay retry'", 'uid'), ('observe', "'tournament repair'", 'uid'), ('observe', "'repair acceptance'", 'uid'),
            ('observe', "'repair exhaustion'", 'uid'), ('observe', "'first sibling acceptance'", 'uid'),
            ('observe', "'early acceptance'", 'uid'), ('wait', "'gate check'", 'uid'), ('wait', 'label', 'moving')]))
        self.assertEqual(failure.STALL_SECONDS, 150)

    def test_a_wait_cut_short_by_the_run_deadline_names_itself(self):
        with scripted('a07-merge', churning('a07-merge')) as q:
            with q.processes.scope(100):
                with self.assertRaises(Failure):
                    q.a07_merge()
            unobservable = q.checks[-1]['observed']['unobservable']
            self.assertEqual(unobservable, 'first sibling acceptance timed out at the run deadline (backstop 1350 s)')
            self.assertLessEqual(q.processes.now, 100 + failure.POLL_SECONDS)

    def test_measured_constants_derive_the_hold_spans(self):
        m = failure.MEASURED
        self.assertEqual({k: m[k] for k in ('B', 'S', 'S_median', 'A', 'G', 'C', 'X', 'R', 'T', 'O_alone', 'O_contended', 'F', 'P0')},
                         dict(B=30, S=140, S_median=84, A=61, G=110, C=47, X=10, R=110, T=644, O_alone=13, O_contended=310, F=112, P0=580))
        self.assertEqual(m['T'], 7 * m['S_median'] + (m['S'] - m['S_median']))
        self.assertEqual((failure.RESTART_SECONDS, failure.TURN_SECONDS), (120, 240))
        self.assertEqual(failure.HOLD_LIFETIME_SECONDS, 765)
        self.assertEqual(failure.HOLD_SPANS, {'left.executor': 390, 'early.executor': 500, 'late.check': 558, 'right.check': 696})

    def test_held_work_fits_the_product_bounds_read_from_source(self):
        """Every bound a 765 s hold must fit is read from the product, so a changed bound fails here first."""
        repo = failure.base.REPO

        def const(path, pattern):
            return int(re.search(pattern, (repo / path).read_text(), re.M).group(1))
        check_floor = const('internal/dispatch/podjob/caps.go', r'^const verifierCapsFloorSeconds int32 = (\d+)$')
        executor_floor = const('internal/dispatch/podjob/caps.go', r'^const executorCapsFloorSeconds int32 = (\d+)$')
        grace = const('internal/dispatch/podjob/jobspec.go', r'^\s*DefaultWallClockGraceSeconds = (\d+)$')
        self.assertIn('const stageJobActivationWindow = stageadmission.TaskActivationWindow',
                      (repo / 'internal/controller/stage_job.go').read_text().splitlines())
        activation = 60 * const('internal/stage/task_execution.go', r'^const TaskActivationWindow = (\d+) \* time\.Minute$')
        executor_rounds, check_rounds = (const('internal/controller/dispatch_helpers.go', rf'^\s*default{kind}Iterations\s*= (\d+)$')
                                         for kind in ('Executor', 'Verifier'))
        verification = failure.failure_project(target(), 'p', 'g')['spec']['stageDefaults']['verification']
        window = 60 * int(re.fullmatch(r'(\d+)m', verification['maxDuration']).group(1))
        lease = int(re.search(r'^  leaseDurationSeconds: (\d+)$', (repo / 'charts/tide/values.yaml').read_text(), re.M).group(1))
        # An attempt-1 check starts at most 1.5 B after apply; its cap is the floor or what the window leaves.
        offset = 1.5 * failure.MEASURED['B']
        check_cap = min(check_floor, window - offset - grace - min(activation, (window - offset) / 4))
        lifetime = failure.HOLD_LIFETIME_SECONDS
        self.assertLessEqual(lifetime + grace, check_cap)
        self.assertLess(lifetime + grace, executor_floor)
        tasks = failure.fixture.TASKS
        # The worker bounds model rounds, one per agent turn, by the envelope's caps.iterations.
        self.assertLessEqual(max(tasks[k].executor_reads + 2 for k in ('left', 'early')), executor_rounds)
        self.assertLessEqual(max(tasks[k].check_rounds + 2 for k in ('right', 'late')), check_rounds)
        for hold, span in failure.HOLD_SPANS.items():
            with self.subTest(hold=hold):
                self.assertLessEqual(span, lifetime)
        # No ReleaseOnCancel: a new Pod waits out the old lease before it leads.
        self.assertLessEqual(lease + failure.MEASURED['restart'], failure.RESTART_SECONDS)

    def test_every_contradiction_fails_its_wait_within_one_poll(self):
        cases = 0
        for procedure, label, row, value, ctx in contradiction_cases():
            with self.subTest(procedure=procedure, wait=label, row=row), scripted(procedure, lambda q, v=value: v) as q:
                cases += 1
                if label == 'pre-restart':
                    with self.assertRaises(Failure):
                        q.begin(procedure)
                        q.seen.ctx.update(ctx)
                        q.project_uids[procedure] = PROJECT_UID
                        check = 'restart-while-denied' if procedure in failure.EXCLUSIVE else 'restart'
                        q.restart_manager(procedure, check, 'x', lambda s_, lease_: (True, {}))
                    observed = q.checks[-1]['observed']
                    self.assertEqual(observed['error'], 'pre-restart state lost before the restart')
                    found = observed['contradiction']
                    self.assertEqual(q.actions, [])
                else:
                    with self.assertRaises(failure.Contradiction) as caught:
                        wait_in(q, procedure, label, ctx)
                    found = caught.exception.observed
                    self.assertLessEqual(q.processes.now, failure.POLL_SECONDS)
                    self.assertNotIn('timed out', str(caught.exception))
                    self.assertNotIn('stalled', str(caught.exception))
                if isinstance(row, tuple):
                    self.assertEqual((found['type'], found['reason'], found['message']), (row[0], row[1], 'shown ' + row[1]))
                    self.assertRegex(found['object'], r'^(Task|Stage|Project)/')
                else:
                    self.assertEqual((found['type'], found['reason']), ('state', row))
        self.assertGreater(cases, 300)
        # A check that settled Unknown stops its Task at that revision. Live a07-stale stalled on it for 150 s.
        value = universe()
        find(value, 'task', 'early')['status']['conditions'].append(cond('StageReady', 'False', 'TaskCheckUnknown', 'shown'))
        with scripted('a07-stale', lambda q: value) as q, self.assertRaises(failure.Contradiction) as caught:
            wait_in(q, 'a07-stale', 'early acceptance', quiet_ctx())
        self.assertEqual((caught.exception.observed['childKey'], caught.exception.observed['reason']), ('early', 'TaskCheckUnknown'))
        # A planner that settled Unknown never redispatches. Live a07-repair: the tour planner stopped at 05:47:01 and its
        # Stage showed only StagePlanPending until the step budget ran out. The manager now names it StagePlannerUnknown.
        for shown in (False, True):
            value = universe()
            tour = find(value, 'stage', failure.TOUR)
            tour['status']['plannerExecution'] = exe('plan-tour', None, 'Unknown', True, 10)
            tour['status']['conditions'].append(cond('Ready', 'False', 'StagePlannerUnknown', 'shown') if shown else cond('Ready', 'False', 'StagePlanPending'))
            with self.subTest(shown=shown), scripted('a07-repair', lambda q, v=value: v) as q, self.assertRaises(failure.Contradiction) as caught:
                wait_in(q, 'a07-repair', 'tournament repair', quiet_ctx())
            found = caught.exception.observed
            self.assertLessEqual(q.processes.now, failure.POLL_SECONDS)
            if shown:
                self.assertEqual((found['goal'], found['reason']), (failure.TOUR, 'StagePlannerUnknown'))
            else:
                self.assertEqual((found['type'], found['reason']), ('state', 'a Stage planner settled Unknown'))
                self.assertIn('plan-tour', found['message'])
        # The settlement waits still read the stopped planner's charge instead of failing on it.
        with scripted('a07-repair', lambda q: value) as q, self.assertRaises(Failure) as caught:
            wait_in(q, 'a07-repair', 'quiet a07-repair', quiet_ctx())
        self.assertNotIsInstance(caught.exception, failure.Contradiction)
        # The rows every wait shares: the manager's switches, a disabled runtime and disabled dispatch.
        self.assertEqual({(r[0], t, x) for r in failure.GLOBAL for t in r[2] for x in r[3]},
                         {('project', 'StageAdmissionEnabled', 'DisabledByManager'), ('project', 'StageDispatchEnabled', 'DisabledByManager'),
                          ('project', 'StageReady', 'StageRuntimeUnavailable'), ('stages', 'Ready', 'StageAdmissionDisabled'),
                          ('stages', 'Ready', 'StageDispatchDisabled'), ('tasks', 'StageReady', 'StageDispatchDisabled'),
                          ('tasks', 'StageCheckReady', 'StageDispatchDisabled')})

    def test_expected_reasons_and_transient_holds_never_fail_a_wait(self):
        rows = [(p, l, r) for (p, l), rs in failure.EXPECTED.items() for r in rs]
        rows += [(p, l, (sel, None, kind, reason)) for (p, l) in failure.CONTRADICTIONS if l != 'pre-restart' for reason in failure.NEVER
                 for sel, kind in (('tasks', 'StageReady'), ('tasks', 'StageCheckReady'), ('stages', 'Ready'), ('project', 'StageReady'))]
        for procedure, label, (selector, key, kind, reason) in rows:
            with self.subTest(procedure=procedure, wait=label, row=(key, kind, reason)):
                value = universe()
                objects = value['Task'] + value['Stage'] if key is None and selector != 'project' else [find(value, selector, key)]
                for v in objects:
                    if (selector == 'tasks') == (v['kind'] == 'Task') or selector != 'tasks' and key is not None:
                        v['status']['conditions'].append(cond(kind, 'False', reason))
                        if reason == 'StageRuntimeUnavailable':
                            v['status'].pop('stageExecution', None)
                with scripted(procedure, lambda q, v=value: v) as q:
                    q.begin(procedure)
                    q.seen.ctx.update(quiet_ctx())
                    q.project_uids[procedure] = PROJECT_UID
                    self.assertTrue(q.wait(label, lambda: q.snapshot(), 600))

    def test_every_procedure_wait_has_a_contradiction_row(self):
        tree = ast.parse((HERE / 'failure.py').read_text())
        methods = {n.name: n for n in ast.walk(tree) if isinstance(n, ast.FunctionDef)}
        for procedure, (name, _, _, checks) in failure.PROCEDURES.items():
            method = methods[procedure.replace('-', '_')]
            labels = [c.args[0 if c.func.attr == 'wait' else 3].value for c in ast.walk(method) if isinstance(c, ast.Call)
                      and isinstance(c.func, ast.Attribute) and c.func.attr in ('wait', 'observe')]
            with self.subTest(procedure=procedure):
                self.assertGreater(len(labels), 1)
                for label in labels + ['quiet ' + name]:
                    self.assertIn((procedure, label), failure.CONTRADICTIONS)
                restarts = any(isinstance(c, ast.Call) and getattr(c.func, 'attr', '') == 'restart_manager' for c in ast.walk(method))
                self.assertEqual((procedure, 'pre-restart') in failure.CONTRADICTIONS, restarts)

    def test_a_project_whose_dispatch_is_disabled_fails_the_first_wait_at_once(self):
        def scene(q):
            value = merge_scene(q)
            value['Project'][0]['status']['conditions'].append(cond('StageDispatchEnabled', 'False', 'DisabledByManager', 'This manager blocks new Stage Job dispatch'))
            return value
        with scripted('a07-merge', scene) as q:
            with self.assertRaises(Failure):
                q.a07_merge()
            check = q.checks[-1]
            self.assertEqual((check['name'], check['state']), ('one-accepted', 'FAIL'))
            self.assertEqual({k: check['observed']['contradiction'][k] for k in ('object', 'type', 'reason')},
                             dict(object='Project/a07-merge', type='StageDispatchEnabled', reason='DisabledByManager'))
            self.assertLessEqual(q.processes.now, failure.POLL_SECONDS)

    def test_a_held_check_that_never_exits_fails_soon_after_the_denial(self):
        def scene(q):
            value = accept_scene()(q)
            value['Pod'] = [pod('jc', running=True)]
            return value
        with scripted('a07-accept', scene) as q:
            with self.assertRaisesRegex(Failure, 'gate check exit'):
                q.a07_accept()
            self.assertLessEqual(q.processes.now, failure.HELD_EXIT_SECONDS + 4)

    def test_a_repair_that_moves_but_never_ends_fails_at_its_own_budget(self):
        def scene(q):
            tour = stage('FAILURE_A07_TOUR', [cond('Ready', 'False', 'StageRepairPlanning'), cond('Progress', 'True', 'Step' + str(q.calls))])
            return snapshot([project('a07-repair')], [tour])
        with scripted('a07-repair', scene) as q:
            with self.assertRaises(Failure):
                q.a07_repair()
            self.assertEqual(states(q), {'repairable': 'PASS', 'restart': 'PASS', 'repair-accepted': 'FAIL'})
            self.assertEqual(q.actions, ['restart'])
            self.assertLessEqual(q.processes.now, failure.budget('a07-repair', 'tournament repair')
                                 + failure.budget('a07-repair', 'repair acceptance') + 8)
            self.assertGreaterEqual(q.processes.now, failure.budget('a07-repair', 'repair acceptance'))


# ------------------------------------------------------------------ functions

class Functions(unittest.TestCase):
    def test_denial_records_the_apiserver_write_time(self):
        # kubectl prints managedFields only with --show-managed-fields.
        rules = [dict(apiGroups=['x'], resources=['projects/status'], verbs=['patch'])]
        role = dict(apiVersion='rbac.authorization.k8s.io/v1', kind='ClusterRole', rules=rules,
                    metadata=dict(name='r', uid='role-uid', resourceVersion='1'))
        with scripted('a06', lambda q: snapshot([])) as q:
            q.role = lambda: role

            def kubectl(*args, **kwargs):
                written = dict(role, rules=[], metadata=dict(role['metadata']))
                if '--show-managed-fields' in args:
                    written['metadata']['managedFields'] = [dict(manager='kubectl-replace', time='2026-12-18T02:12:59Z')]
                return json.dumps(written).encode()
            q.kubectl = kubectl
            q.can_i = lambda verb, resource: 'no'
            self.assertEqual(failure.Qualification.deny(q, 'projects/status')['deniedAt'], '2026-12-18T02:12:59Z')

    def test_unexpected_error_in_one_procedure_is_located_and_the_next_runs(self):
        ran = []
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            q.procedures = ['a07-repair', 'a07-relay']
            q.preflight = q.prepare = q.install = q.verify_identity = lambda: None
            q.kubectl = lambda *args, **kwargs: b''
            q.a07_repair = lambda: None.get('x')
            q.a07_relay = lambda: ran.append('a07-relay')
            q.execute()
        self.assertEqual(ran, ['a07-relay'])
        failed = [e for e in q.events if e.get('step') == 'procedure-failed']
        self.assertEqual([e['procedure'] for e in failed], ['a07-repair'])
        self.assertIn('AttributeError', failed[0]['error'])
        self.assertIn('test_failure.py', failed[0]['where'])

    def test_failed_procedure_keeps_its_manager_log_and_objects(self):
        # Later procedures restart the manager, so its log is kept when the failure happens.
        with scripted('a07-repair', lambda q: snapshot([project('a07-repair')])) as q:
            q.procedures = ['a07-repair', 'a07-relay']
            q.preflight = q.prepare = q.install = q.verify_identity = lambda: None
            logs = []

            def kubectl(*args, **kwargs):
                logs.append(args)
                if args[0] == 'get':
                    return json.dumps(dict(items=[dict(metadata=dict(name='manager-0', uid='m'), status={})])).encode()
                return b'{"msg":"planner held"}\n'
            q.kubectl = kubectl

            def stalled():
                raise failure.Failure('timed out: tournament repair')
            q.a07_repair = stalled
            q.a07_relay = lambda: None.get('x')
            q.execute()
            self.assertEqual(logs[1][:6], ('logs', '-n', NS, 'manager-0', '-c', 'manager'))
            self.assertEqual((q.root / 'a07-repair-manager.log').read_bytes(), b'{"msg":"planner held"}\n')
            self.assertEqual([v['metadata']['name'] for v in json.loads((q.root / 'a07-repair-objects.json').read_text())['Project']],
                             ['a07-repair'])
            self.assertTrue((q.root / 'a07-relay-manager.log').exists())

    def test_authorization_review_names_the_subresource(self):
        # kubectl reads projects/status as resource projects named status, which
        # the main projects grant answers. Only --subresource reviews the status grant.
        calls = []

        class Review(Clock):
            def call(self, args, **kwargs):
                calls.append(args)
                return b'no\n'

        with scripted('a06', lambda q: snapshot([])) as q:
            q.processes = Review()
            q.manager = lambda: dict(spec=dict(serviceAccountName='manager'))
            self.assertEqual(q.can_i('patch', 'projects/status'), 'no')
            self.assertEqual(q.can_i('update', 'tasks'), 'no')
        status, plain = calls[0][calls[0].index('can-i'):], calls[1][calls[1].index('can-i'):]
        self.assertEqual(status[:5], ['can-i', 'patch', 'projects', '--subresource', 'status'])
        self.assertEqual(plain[:3], ['can-i', 'update', 'tasks'])
        self.assertNotIn('--subresource', plain)

    def test_without_resource_removes_exactly_one_grant(self):
        rules = [dict(apiGroups=['x'], resources=['tasks/status', 'stages/status'], verbs=['patch']),
                 dict(apiGroups=['x'], resources=['projects/status'], verbs=['patch']), dict(apiGroups=['y'], resources=['jobs'], verbs=['get'])]
        self.assertEqual(failure.without_resource(rules, 'projects/status'), [rules[0], rules[2]])
        self.assertEqual(failure.without_resource(rules, 'tasks/status')[0]['resources'], ['stages/status'])
        with self.assertRaises(Failure):
            failure.without_resource(rules, 'plans/status')
        with self.assertRaises(Failure):
            failure.without_resource(rules + [rules[1]], 'projects/status')

    def test_chart_manager_role_grants_each_denied_status_in_one_rule(self):
        text = (failure.base.REPO / 'charts/tide/templates/manager-rbac.yaml').read_text().split('\n---', 1)[0]
        rules = [block for block in text.split('\n- apiGroups:')[1:]]
        for resource in ('projects/status', 'tasks/status'):
            self.assertEqual(sum(re.search(r'^  - ' + re.escape(resource) + '$', r, re.M) is not None for r in rules), 1, resource)

    def test_receipt_listing(self):
        record = dict(task=dict(uid='t'), execution=dict(id='e', settled=True, settledCostCents=1))
        text = ('@@ref refs/tide/task-acceptances/a/b 1\n@@receipt refs/tide/task-settlements/a/b 2\n'
                + json.dumps(record, indent=1) + '\n\n@@end\n')
        receipts, refs = failure.parse_receipts(text)
        self.assertEqual((receipts[0]['kind'], receipts[0]['owner'], refs), ('task-settlements', dict(uid='t'), ['refs/tide/task-acceptances/a/b']))
        for broken in (text.replace('@@end\n', ''), text + 'stray\n', text.replace('"task"', '"other"')):
            with self.assertRaises(Failure):
                failure.parse_receipts(broken)

    def test_duplicates(self):
        one = receipt('task-settlements', 't', exe('a', 'j1', 'Completed', True, 1))
        self.assertEqual(failure.duplicates([one])['duplicateIDs'], [])
        again = receipt('task-settlements', 't', exe('b', 'j2', 'Completed', True, 1))
        found = failure.duplicates([one, again, receipt('task-check-settlements', 'u', exe('a', 'j1', 'Completed', True, 1))])
        self.assertEqual((found['duplicateIDs'], found['duplicateJobUIDs'], found['tasksWithRepeatedExecutor']), (['a'], ['j1'], ['t']))

    def test_resume_arguments_match_the_advertised_command(self):
        t = task('blocked', check=check_exe('check-b', 'jb'))
        args = failure.resume_args(t, PROJECT_UID)
        message = ('Verification blocked. Review the retained verdict before running tide resume task/task-blocked '
                   f'--namespace {NS} ' + ' '.join(args[2:]))
        self.assertEqual(failure.advertised_resume(message), dict(address=args[1], namespace=NS, flags=args[2:]))
        self.assertIsNone(failure.advertised_resume('Verification blocked. Inspect the original receipt before resuming.'))

    def test_support_resources_change_only_the_fixture_entry_point(self):
        mine, reviewed = failure.support_resources(target()), base.support_resources(target())
        changed = [(a['kind'], a['metadata']['name']) for a, b in zip(mine, reviewed) if a != b]
        self.assertEqual(changed, [('ConfigMap', 'stage-inference-fixture'), ('Deployment', 'inference')])
        config = next(v for v in mine if v['kind'] == 'ConfigMap')
        self.assertEqual(config['data']['fault_server.py'], (HERE / 'fault_server.py').read_text())
        self.assertEqual(set(config['data']) - {'fault_server.py'}, set(next(v for v in reviewed if v['kind'] == 'ConfigMap')['data']))

    def test_chart_values_enable_both_switches_and_a_valid_stage_panel(self):
        values = failure.chart_values(target())
        self.assertEqual((values['stageAdmissionEnabled'], values['stageDispatchEnabled']), (True, True))
        stage_ = values['subagent']['tournament']['levels']['stage']
        panel = stage_['panel']
        # The manager's ParseTournamentLevelDefaults and validateVerifyPanel rules.
        self.assertTrue(stage_['enabled'] and stage_['n'] >= 2 and len(panel['seats']) == panel['k'] > 1)
        self.assertEqual(len({json.dumps(s, sort_keys=True) for s in panel['seats']}), panel['k'])
        self.assertIn(panel['reduce']['strategy'], ('dominance', 'quorum'))
        self.assertTrue(1 <= panel['reduce']['minSuccess'] <= panel['k'])
        self.assertEqual(failure.ROUND_JOBS, 7)
        self.assertEqual(values['subagent']['verify'], dict(posture='disabled'))

    def test_install_ends_only_once_the_webhook_answers(self):
        """sweep-4fb644c0 a07-merge: tide apply right after the manager was Ready failed closed with connection refused."""
        with tempfile.TemporaryDirectory() as directory:
            q = failure.Qualification(target(), directory, Clock(), lambda seconds: None, ['a06'])
            order, container = [], dict(name='manager', image=target().images['manager'], args=[
                '--stage-admission-enabled=true', '--stage-dispatch-enabled=true',
                '--tournament-levels-json=' + json.dumps(dict(stage=failure.TOURNAMENT))])
            q.verify_identity = q.adopt = lambda: None
            q.helm = lambda *args, **kwargs: order.append('helm')
            q.manager = lambda: dict(metadata=dict(uid='m'), spec=dict(containers=[container]))
            q.get = lambda *args: dict(metadata=dict(uid='i'), status=dict(availableReplicas=1))
            q.role = lambda: dict(metadata=dict(uid='r'), rules=[])
            q.probe = lambda admission: order.append(('probe', admission)) or dict(removed=failure.base.REMOVED_TOPOLOGY, stages='allowed')
            q.install()
            self.assertEqual(order, ['helm', ('probe', True)])
            installed = next(e for e in q.events if e['step'] == 'installed')
            self.assertEqual(installed['webhook'], dict(removed=failure.base.REMOVED_TOPOLOGY, stages='allowed'))

    def test_projects(self):
        for procedure, (name, goal, attempts, _) in failure.PROCEDURES.items():
            spec = failure.failure_project(target(), name, goal, attempts)['spec']
            self.assertEqual((spec['outcomePrompt'], spec['topologyMode']), (goal, 'stages'))
            self.assertEqual(spec['stageDefaults']['integration'].get('maxInfrastructureAttempts'), attempts)
            self.assertNotIn('baseRef', json.dumps(spec['subagent']))
        self.assertEqual(failure.PROCEDURES['a07-stale'][2], 1)

    def test_every_asserted_reason_exists_in_go_source(self):
        source = ''.join(p.read_text() for d in ('internal', 'api') for p in (failure.base.REPO / d).rglob('*.go')
                         if not p.name.endswith('_test.go'))
        driver = (HERE / 'failure.py').read_text()
        names = set(re.findall(r"'((?:Task|Stage)[A-Z][A-Za-z]+)'", driver)) | {'VerifyHalt', 'Ready', 'Completed', 'Failed', 'Unknown'}
        # Every reason and condition type a contradiction, expectation or transient hold names.
        rules = [r for rs in failure.CONTRADICTIONS.values() for r in rs if r[0] != 'state'] + list(failure.GLOBAL)
        names |= {x for r in rules for x in r[2] + r[3]} | set(failure.U) | set(failure.NEVER)
        names |= {x for rs in failure.EXPECTED.values() for r in rs for x in r[2:]}
        # Every condition type the driver reads, such as an outcome's OutcomeIntentReady hold reason.
        read = set(re.findall(r"(?:status_of|condition)\([^()]*(?:\([^()]*\))?[^()]*, '([A-Za-z]+)'\)", driver))
        self.assertIn('OutcomeIntentReady', read)
        names |= read
        self.assertGreater(len(names), 20)
        for name in sorted(names):
            self.assertIn('"' + name + '"', source, name)
        for text in failure.PREREQUISITE_HOLDS + (failure.RESOLUTION,):
            self.assertIn('"' + text + '"', source, text)
        for field in ('stageExecution', 'stageCheckExecution', 'plannerExecution', 'verificationExecution', 'admittedRevision',
                      'executorID', 'targetRevision', 'settledCostCents', 'childKey', 'planDigest', 'maxInfrastructureAttempts'):
            self.assertIn('json:"' + field, source, field)

    def test_plan_is_inert(self):
        value = failure.plan()
        self.assertEqual((value['mode'], value['liveActions']), ('INERT', 'NOT RUN'))
        self.assertEqual(set(value['sourceSHA256']), {'failure.py', 'fault_server.py'})


# ------------------------------------------------------------------ concurrency

def runnable(q, procedures):
    q.procedures = list(procedures)
    q.preflight = q.prepare = q.install = q.verify_identity = lambda: None
    q.kubectl = lambda *args, **kwargs: b''


class Schedule(unittest.TestCase):
    def test_exclusive_procedures_run_alone_and_the_rest_together(self):
        active, overlaps, lock, met = set(), {}, threading.Lock(), []
        # Serial execution would break this barrier; its action sees who is inside together.
        together = threading.Barrier(4, action=lambda: met.append(set(active)), timeout=5)

        def procedure(name):
            def body():
                with lock:
                    overlaps[name] = set(active)
                    active.add(name)
                try:
                    if name in failure.EXCLUSIVE:
                        threading.Event().wait(.1)
                    else:
                        together.wait()
                    with lock:
                        overlaps[name] |= active - {name}
                finally:
                    with lock:
                        active.discard(name)
            return body
        with scripted('a06', lambda q: snapshot([])) as q:
            runnable(q, failure.PROCEDURES)
            for name in failure.PROCEDURES:
                setattr(q, name.replace('-', '_'), procedure(name))
            q.execute()
        self.assertEqual([e for e in q.events if e['step'] == 'procedure-failed'], [])
        for name in failure.EXCLUSIVE:
            self.assertEqual(overlaps[name], set())
        self.assertEqual(met, [set(failure.PROCEDURES) - set(failure.EXCLUSIVE)])

    def test_concurrent_checks_are_reported_in_declared_order(self):
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            runnable(q, ['a07-relay', 'a07-merge'])
            merge_done = threading.Event()

            def relay():
                merge_done.wait(5)
                for name in failure.PROCEDURES['a07-relay'][3]:
                    q.record('a07-relay', name, True, 'x')

            def merge():
                for name in failure.PROCEDURES['a07-merge'][3]:
                    q.record('a07-merge', name, True, 'x')
                merge_done.set()
            q.a07_relay, q.a07_merge = relay, merge
            q.execute()
            self.assertEqual([c['procedure'] for c in q.checks][0], 'a07-merge')
            self.assertTrue(all(re.fullmatch(r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ', c['at']) for c in q.checks))
            self.assertEqual([(c['procedure'], c['name']) for c in q.complete()],
                             [(p, n) for p in ('a07-relay', 'a07-merge') for n in failure.PROCEDURES[p][3]])

    def test_one_failed_concurrent_procedure_is_preserved_and_the_others_finish(self):
        with scripted('a07-relay', lambda q: snapshot([project('a07-merge')])) as q:
            runnable(q, ['a07-relay', 'a07-merge', 'a07-stale'])
            finished = []

            def stalled():
                raise Failure('timed out: integration conflict')
            q.a07_merge = stalled
            q.a07_relay = lambda: finished.append('a07-relay')
            q.a07_stale = lambda: finished.append('a07-stale')
            q.execute()
            self.assertEqual(sorted(finished), ['a07-relay', 'a07-stale'])
            self.assertEqual([e['procedure'] for e in q.events if e['step'] == 'procedure-failed'], ['a07-merge'])
            self.assertTrue((q.root / 'a07-merge-objects.json').exists())

    def test_a_recorded_failed_check_is_preserved_before_its_project_is_deleted(self):
        with scripted('a07-relay', lambda q: snapshot([project('a07-merge')])) as q:
            runnable(q, ['a07-relay', 'a07-merge'])
            order, write = [], q.write
            q.write = lambda name, data: (order.append('write:' + name), write(name, data))
            q.delete = lambda path, uid: order.append('delete')

            def merge():
                q.project_uids['a07-merge'] = PROJECT_UID
                q.record('a07-merge', failure.PROCEDURES['a07-merge'][3][0], False, 'a recorded check failed')
                order.append('went on')
            q.a07_merge, q.a07_relay = merge, lambda: None
            q.execute()
            self.assertNotIn('went on', order)
            self.assertLess(order.index('write:a07-merge-objects.json'), order.index('delete'))
            self.assertEqual([c['state'] for c in q.checks if c['procedure'] == 'a07-merge'], ['FAIL'])

    def test_a_failed_procedure_deletes_its_own_project_then_releases_its_own_holds(self):
        with scripted('a07-relay', lambda q: snapshot([project('a07-merge')])) as q:
            runnable(q, ['a07-relay', 'a07-merge', 'a07-stale'])
            order, lock = [], threading.Lock()
            write = q.write

            def recorded_write(name, data):
                with lock:
                    order.append('write:' + name)
                return write(name, data)
            q.write = recorded_write
            q.delete = lambda path, uid: order.append(('delete', path, uid))
            release = q.release
            q.release = lambda name, **kw: (order.append(('release', name, kw.get('reason'), kw.get('procedure'))), release(name, **kw))

            class Forbidden:
                def acquire(self, *args, **kwargs):
                    raise AssertionError('teardown took the manager turn')
            q.manager_lock = Forbidden()

            def merge():
                q.project_uids['a07-merge'] = PROJECT_UID
                q.release('left.executor')
                raise Failure('timed out: integration conflict')

            def stale():
                q.project_uids['a07-stale'] = 'other-uid'
            q.a07_merge, q.a07_stale, q.a07_relay = merge, stale, lambda: None
            q.execute()
            tail = order[order.index('write:a07-merge-objects.json'):]
            path = f'/apis/{base.TIDE_API}/namespaces/{NS}/projects/a07-merge'
            self.assertEqual([o for o in tail if isinstance(o, tuple)],
                             [('delete', path, PROJECT_UID), ('release', 'right.check', 'teardown', 'a07-merge')])
            deleted = [e for e in q.events if e['step'] == 'teardown-delete']
            self.assertEqual([{k: e[k] for k in ('procedure', 'project', 'uid')} for e in deleted],
                             [dict(procedure='a07-merge', project='a07-merge', uid=PROJECT_UID)])
            # The host time is stamped by event() itself, so the record keeps it alongside apiAt.
            self.assertTrue(all(re.fullmatch(r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ', e['at']) for e in deleted))
            self.assertEqual([{k: t[k] for k in ('procedure', 'project', 'uid')} for t in q.teardowns], [dict(procedure='a07-merge', project='a07-merge', uid=PROJECT_UID)])
            self.assertEqual([o for o in order if isinstance(o, tuple) and o[0] == 'delete'], [('delete', path, PROJECT_UID)])

    def test_a_project_never_applied_is_not_torn_down(self):
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            runnable(q, ['a07-merge'])
            q.delete = lambda path, uid: self.fail('nothing to delete')

            def merge():
                raise Failure('timed out: first sibling acceptance')
            q.a07_merge = merge
            q.execute()
            self.assertEqual(q.release_log, [])

    def test_an_interrupt_halts_every_procedure_before_cleanup(self):
        import _thread
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            runnable(q, ['a07-relay', 'a07-merge'])
            q.sleep = lambda seconds: threading.Event().wait(.01)
            q.processes.clock = lambda: 0.0
            waiting = threading.Event()

            def forever():
                q.project_uids['a07-relay'] = PROJECT_UID
                waiting.set()
                q.wait('never', lambda: None, 3600)

            def interrupt():
                waiting.wait(5)
                _thread.interrupt_main()
                q.wait('never', lambda: None, 3600)
            q.a07_relay, q.a07_merge = forever, interrupt
            q.diagnose = lambda: {}
            q.ledger['namespace'] = 'namespace-uid'
            # Cleanup runs its own commands, so the halt must be over by then.
            q.cleanup = lambda: q.processes.check() or q.release_log.append('cleanup') or dict(state='removed')
            self.assertEqual(q.run(), 'FAIL')
            # Every hold still closed is opened once the halt is over, before cleanup.
            self.assertEqual(q.release_log, [('left.executor', 'run-end', 'a07-merge'), ('right.check', 'run-end', 'a07-merge'), 'cleanup'])
            for thread in [t for t in threading.enumerate() if t.name in ('a07-relay', 'a07-merge')]:
                # Each procedure has finished; only its thread's exit may still be under way.
                thread.join(1)
                self.assertFalse(thread.is_alive())
            evidence = json.loads((q.root / 'evidence.json').read_text())
            self.assertEqual(evidence['cleanup'], dict(state='removed'))
            self.assertIn('KeyboardInterrupt', evidence['error'])
            stopped = [e for e in q.events if e['step'] == 'procedure-failed']
            self.assertEqual(sorted(e['procedure'] for e in stopped), ['a07-merge', 'a07-relay'])
            self.assertTrue(all('stopped' in e['error'] for e in stopped))
            # A halted run ends every Project in cleanup; a halted procedure tears nothing down itself.
            self.assertEqual([e['step'] for e in q.events if e['step'].startswith('teardown')], [])

    def test_the_run_end_release_needs_the_cluster_identity(self):
        with scripted('a07-merge', lambda q: snapshot([])) as q:
            runnable(q, ['a07-merge', 'a07-stale'])
            q.ledger['namespace'] = 'namespace-uid'
            q.execute = lambda: None
            q.diagnose, q.cleanup = (lambda: {}), (lambda: dict(state='removed'))

            def replaced():
                raise Failure('namespace was replaced')
            q.verify_identity = replaced
            q.kubectl = lambda *args, **kwargs: self.fail('nothing may be exec\'d')
            q.run()
            self.assertEqual(q.release_log, [])
            skipped = [e for e in q.events if e['step'] == 'run-end-release-skipped']
            self.assertEqual([e['error'] for e in skipped], ['namespace was replaced'])

    def test_every_hold_is_released_only_after_unheld_work(self):
        held = set(failure.fixture.CONCURRENT_HOLDS)
        self.assertEqual(set(failure.RELEASE_AFTER), held)
        self.assertEqual(failure.RELEASE_AFTER, {
            'left.executor': ('right.executor', 'right.check-start'), 'early.executor': ('late.executor', 'late.check-start'),
            'late.check': ('early.check', 'early.acceptance'), 'right.check': ('left.acceptance', 'restart')})
        for hold, after in failure.RELEASE_AFTER.items():
            with self.subTest(hold=hold):
                self.assertFalse(set(after) & held)

        def task_of(s, key):
            return failure.task_named(s, PROJECT_UID, key)

        def fact(s, phase, name):
            # Each dependency the table names, as the procedure's own snapshot shows it at the release.
            key, _, part = name.partition('.')
            if name == 'restart':
                return 'restarted' in phase
            if part == 'executor':
                return (failure.execution(task_of(s, key), 'stageExecution') or {}).get('settled') is True
            if part == 'check':
                return (failure.execution(task_of(s, key), 'stageCheckExecution') or {}).get('settled') is True
            if part == 'check-start':
                return bool(failure.live_pod(s, (failure.execution(task_of(s, key), 'stageCheckExecution') or {}).get('jobUID')))
            return failure.task_accepted(task_of(s, key))
        def starting(scene, key):
            # The unheld sibling's executor and check start only after a few observations.
            def value(q):
                found = scene(q)
                if q.calls <= 3:
                    t = next(t for t in found['Task'] if t['metadata']['name'] == 'task-' + key)
                    t['status']['stageExecution'].update(state='Running', settled=False)
                    t['status'].pop('stageCheckExecution')
                    found['Pod'] = []
                return found
            return value
        for procedure, scene, receipts, run in (('a07-merge', starting(merge_scene, 'right'), MERGE_RECEIPTS, 'a07_merge'),
                                                ('a07-stale', starting(stale_scene('refused'), 'late'), stale_receipts('refused'), 'a07_stale')):
            with scripted(procedure, scene, receipts=receipts) as q:
                seen, release = [], q.release

                def releasing(name, q=q, scene=scene, seen=seen, release=release, **kw):
                    s, phase = scene(q), set(q.phase)
                    seen.append((name, {d: fact(s, phase, d) for d in failure.RELEASE_AFTER[name]}))
                    return release(name, **kw)
                q.release = releasing
                try:
                    getattr(q, run)()
                except Exception:
                    # A release out of order can break the scene; what the release saw is the finding.
                    pass
                for name, facts in seen:
                    with self.subTest(release=name):
                        self.assertEqual(facts, {d: True for d in facts})
                self.assertEqual([n for n, _ in seen], list(failure.HOLDS[procedure]))
                self.assertEqual(set(states(q).values()), {'PASS'})

    def test_the_concurrent_group_restarts_once_per_restarting_procedure_on_its_own_thread(self):
        def repair_scene(q):
            # The repair restarts, then its acceptance meets a contradiction and the procedure ends.
            reason = 'StageRepairExhausted' if 'restarted' in q.phase else 'StageRepairPlanning'
            return snapshot([project('a07-repair')], [stage('FAILURE_A07_TOUR', [cond('Ready', 'False', reason)])])
        scenes = {'a07-relay': (relay_scene, RELAY_RECEIPTS), 'a07-merge': (merge_scene, MERGE_RECEIPTS), 'a07-repair': (repair_scene, [])}
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            runnable(q, list(scenes))
            views = {p: type('View', (), dict(phase=set(), calls=0))() for p in scenes}
            restarts, lock = [], threading.Lock()

            def list_objects():
                view = views[q.seen.procedure]
                view.calls += 1
                return json.loads(json.dumps(scenes[q.seen.procedure][0](view)))
            q.list_objects = list_objects
            q.receipts = lambda uid: (scenes[q.seen.procedure][1], [])
            q.fixed_events = [RESET]
            rotate, release, restart = q.rotate_manager, q.release, q.restart_manager

            def rotate_manager(*args):
                views[q.seen.procedure].phase.add('restarted')
                return rotate(*args)

            def releasing(name, **kw):
                views[q.seen.procedure].phase.add('released:' + name)
                return release(name, **kw)

            def restart_manager(procedure, *args):
                with lock:
                    restarts.append((procedure, threading.current_thread().name))
                return restart(procedure, *args)
            q.rotate_manager, q.release, q.restart_manager = rotate_manager, releasing, restart_manager
            q.together(list(scenes))
            self.assertEqual(sorted(restarts), [(p, p) for p in sorted(scenes)])
            events = [e for e in q.events if e['step'] == 'manager-restart']
            self.assertEqual(sorted(e['procedure'] for e in events), sorted(scenes))
            # Serialized: each restart deleted the Pod the one before it started.
            self.assertEqual(sorted((e['previousPodUID'], e['podUID']) for e in events), [('m1', 'm2'), ('m2', 'm3'), ('m3', 'm4')])
            self.assertEqual([e['procedure'] for e in q.events if e['step'] == 'procedure-failed'], ['a07-repair'])
            self.assertEqual({p: s for p, s in ((c['procedure'], c['state']) for c in q.checks) if p != 'a07-repair'},
                             {'a07-relay': 'PASS', 'a07-merge': 'PASS'})

    def test_every_hold_belongs_to_exactly_one_procedure(self):
        owners = {}
        for procedure, holds in failure.HOLDS.items():
            for hold in holds:
                owners.setdefault(hold, []).append(procedure)
        self.assertEqual({h: len(p) for h, p in owners.items()}, {h: 1 for h in owners})
        self.assertEqual(set(failure.HOLDS), set(failure.PROCEDURES))
        held = {k + '.executor' for k, t in failure.fixture.TASKS.items() if t.executor_hold} | \
            {k + '.check' for k, t in failure.fixture.TASKS.items() if t.check_hold}
        self.assertEqual(set(owners), held)

        def planned(goal):
            mode, keys = failure.fixture.GOALS.get(goal, ('tasks', []))
            return set(keys) if mode == 'tasks' else set().union(*(planned(failure.fixture.STAGE_GOALS[k]) for k in keys))
        for hold, (procedure,) in owners.items():
            # The hold's Task is planned only under its procedure's goal.
            self.assertIn(hold.split('.')[0], planned(failure.PROCEDURES[procedure][1]), hold)
        self.assertEqual(failure.HOLDS['a07-relay'], ())
        self.assertEqual(set(failure.fixture.CONCURRENT_HOLDS),
                         {h for p in failure.PROCEDURES if p not in failure.EXCLUSIVE for h in failure.HOLDS[p]})

    def test_the_concurrent_endpoint_has_room_for_every_held_window(self):
        value = failure.overlay(NS, 'Y2E=')
        self.assertEqual(value['maxConcurrent'], failure.ENDPOINT_SLOTS)
        # Merge and stale each hold one check while their sibling runs; relay and repair need at least one more each.
        self.assertGreaterEqual(failure.ENDPOINT_SLOTS, 2 + 2 + 1 + 1)
        concurrent = [h for p in failure.PROCEDURES if p not in failure.EXCLUSIVE for h in failure.HOLDS[p]]
        self.assertLessEqual(len(concurrent), failure.ENDPOINT_SLOTS - 1)
        # Worst case: every hold and a full tournament round of seats at once fills the endpoint; the rest queues.
        self.assertEqual(len(concurrent) + failure.TOURNAMENT['n'] * failure.TOURNAMENT['panel']['k'], failure.ENDPOINT_SLOTS)


class Manager:
    """One manager Deployment and its leader Lease. A deleted Pod is replaced after a few reads,
    and the new Pod leads once the old lease has expired, a few Lease reads later."""

    def __init__(self, lease='moves', acquired='2026-12-17T10:00:00.000000Z'):
        self.pod, self.count, self.deleting, self.lock = 'm1', 1, 0, threading.Lock()
        self.deleted, self.execs, self.first_read = [], [], threading.Event()
        self.mode, self.acquired, self.leader, self.transitions, self.expiring = lease, acquired, 'm1', 1, 0

    def read(self):
        with self.lock:
            if self.deleting:
                self.deleting -= 1
                if not self.deleting:
                    self.count += 1
                    self.pod = 'm' + str(self.count)
                    self.expiring = 2
                return None
            pod = self.pod
        return dict(metadata=dict(name='manager-' + pod, uid=pod), spec=dict(serviceAccountName='manager'))

    def lease(self):
        with self.lock:
            if self.leader != self.pod and not self.deleting and self.mode != 'stuck':
                self.expiring -= 1
                if self.expiring <= 0:
                    self.leader = self.pod
                    self.transitions += self.mode != 'no-transition'
            return lease('manager-' + self.leader, self.transitions, self.acquired)

    def delete(self, path, uid):
        with self.lock:
            if uid != self.pod or self.deleting:
                # The API server accepts a repeated delete of a terminating Pod.
                self.deleted.append(uid)
                return
            self.deleted.append(uid)
            self.deleting = 3


def managed(q, cluster):
    q.manager, q.lease, q.delete = cluster.read, cluster.lease, cluster.delete
    q.rotate_manager = lambda *args: failure.Qualification.rotate_manager(q, *args)

    def kubectl(*args, **kwargs):
        if args[0] == 'logs':
            return ('log of ' + args[3]).encode()
        if args[0] == 'exec':
            pod = args[3].split('-', 1)[1]
            # Give a concurrent restart the chance to delete this Pod mid-read.
            threading.Event().wait(.2)
            with cluster.lock:
                cluster.execs.append((pod, pod == cluster.pod and not cluster.deleting))
            return b''
        raise AssertionError(args)
    q.kubectl = kubectl


def valid(s, lease_):
    return True, dict(read=True)


class FakeLock:
    """A manager lock another procedure holds for `held` seconds of the driver's clock."""

    def __init__(self, q, held):
        self.q, self.held, self.acquired = q, held, False

    def acquire(self, timeout=-1):
        if self.held > timeout:
            self.q.processes.now += timeout
            self.held -= timeout
            return False
        self.q.processes.now += self.held
        self.held, self.acquired = 0, True
        return True

    def release(self):
        self.acquired = False


class ManagerTurns(unittest.TestCase):
    def concurrently(self, *work):
        errors = []

        def body(w):
            try:
                w()
            except BaseException as error:
                errors.append(error)
        threads = [threading.Thread(target=body, args=(w,)) for w in work]
        for thread in threads:
            thread.start()
        for thread in threads:
            thread.join(10)
        if errors:
            raise errors[0]

    def restart(self, q, procedure='a07-relay', still_valid=valid):
        return q.restart_manager(procedure, 'restart', 'the manager restarts', still_valid)

    def test_concurrent_restarts_each_rotate_their_own_pod(self):
        cluster, results = Manager(), []
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            q.procedures = ['a07-relay', 'a07-merge']
            managed(q, cluster)
            q.sleep = lambda seconds: threading.Event().wait(.01)
            read = cluster.read
            both = threading.Barrier(2, timeout=.5)

            def first_read():
                # Unserialized restarts would both read m1 here before either deletes it.
                try:
                    both.wait()
                except threading.BrokenBarrierError:
                    pass
                return read()
            q.manager = first_read
            self.concurrently(lambda: results.append(self.restart(q, 'a07-relay')), lambda: results.append(self.restart(q, 'a07-merge')))
            self.assertEqual(sorted(r['previousPodUID'] for r in results), ['m1', 'm2'])
            self.assertEqual(sorted(r['podUID'] for r in results), ['m2', 'm3'])
            for r in results:
                # Completion is the new Pod leading, read only from the API server.
                self.assertTrue(r['leaseHolder'].startswith('manager-' + r['podUID'] + '_'))
                self.assertGreater(r['leaseTransitionsAfter'], r['leaseTransitionsBefore'])
                self.assertEqual(r['preRestart'], dict(read=True))
                self.assertEqual(set(r) >= {'leaseAcquireTime', 'turnWaitSeconds', 'restartSeconds', 'lockHolderAtArrival'}, True)
            # Each outgoing Pod's log is kept before it is deleted.
            self.assertEqual((q.root / 'manager-m1.log').read_bytes(), b'log of manager-m1')
            self.assertEqual((q.root / 'manager-m2.log').read_bytes(), b'log of manager-m2')
            restarts = [e for e in q.events if e['step'] == 'manager-restart']
            self.assertEqual(sorted(e['podUID'] for e in restarts), ['m2', 'm3'])
            self.assertEqual(sorted(e['procedure'] for e in restarts), ['a07-merge', 'a07-relay'])

    def test_completion_never_compares_the_lease_acquire_time(self):
        for skew in ('2026-12-17T09:50:00.000000Z', '2026-12-17T10:10:00.000000Z'):
            with self.subTest(acquired=skew), scripted('a07-relay', lambda q: snapshot([])) as q:
                managed(q, Manager(acquired=skew))
                result = self.restart(q)
                self.assertEqual((result['podUID'], result['leaseAcquireTime']), ('m2', skew))

    def test_a_lease_that_does_not_move_to_the_new_pod_fails_at_the_phase_bound(self):
        for mode in ('stuck', 'no-transition'):
            with self.subTest(lease=mode), scripted('a07-relay', lambda q: snapshot([])) as q:
                managed(q, Manager(lease=mode))
                with self.assertRaises(Failure):
                    self.restart(q)
                check = q.checks[-1]
                self.assertEqual((check['name'], check['state']), ('restart', 'FAIL'))
                self.assertEqual(check['observed']['error'], 'manager restart not complete within 120 s')
                self.assertEqual(check['observed']['last']['podUID'], 'm2')
                self.assertGreaterEqual(q.processes.now, failure.RESTART_SECONDS)
                self.assertLessEqual(q.processes.now, failure.RESTART_SECONDS + failure.POLL_SECONDS)

    def test_a_turn_held_past_its_bound_names_the_holder(self):
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            managed(q, Manager())
            q.manager_lock = FakeLock(q, failure.TURN_SECONDS + 1)
            q.lock_holder = dict(procedure='a07-merge', since=-5.0)
            with self.assertRaises(Failure):
                self.restart(q)
            observed = q.checks[-1]['observed']
            self.assertEqual(observed['error'], 'restart turn not obtained within 240 s')
            self.assertEqual(observed['lockHolder'], dict(procedure='a07-merge', since=-5.0, heldSeconds=245.0))
            self.assertEqual(q.processes.now, failure.TURN_SECONDS)

    def test_a_holder_leaving_as_the_turn_times_out_is_still_named(self):
        holder = dict(procedure='a07-merge', since=-5.0)

        class Leaving(Scripted):
            # Another thread's turn ends between any two reads of the holder.
            @property
            def lock_holder(self):
                return self.holders.pop(0) if self.holders else None

            @lock_holder.setter
            def lock_holder(self, value):
                self.holders = [value, value, value] if value else []
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            q.__class__ = Leaving
            q.lock_holder = holder
            managed(q, Manager())
            q.manager_lock = FakeLock(q, failure.TURN_SECONDS + 1)
            with self.assertRaises(Failure):
                self.restart(q)
            observed = q.checks[-1]['observed']
            self.assertEqual(observed['error'], 'restart turn not obtained within 240 s')
            self.assertEqual(observed['lockHolder'], dict(holder, heldSeconds=245.0))

    def test_the_whole_turn_is_bounded_by_the_restart_bound(self):
        # A slow re-read leaves the phases only what remains of the one bound.
        cluster = Manager()
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            managed(q, cluster)

            def slow(s, lease_):
                q.processes.now += failure.RESTART_SECONDS - failure.POLL_SECONDS
                return True, {}
            with self.assertRaises(Failure):
                self.restart(q, still_valid=slow)
            self.assertEqual(q.checks[-1]['observed']['error'], 'manager restart not complete within 120 s')
            self.assertLessEqual(q.processes.now, failure.RESTART_SECONDS + failure.POLL_SECONDS)

    def test_a_halt_while_waiting_for_the_turn_restarts_nothing(self):
        # The run clears the halt before cleanup; a waiter that saw it must not restart then.
        cluster = Manager()
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            managed(q, cluster)
            q.sleep = lambda seconds: threading.Event().wait(.01)
            q.manager_lock.acquire()

            def cleanup():
                q.processes.halt.clear()
                q.manager_lock.release()
            halt, end = threading.Timer(.2, q.processes.halt.set), threading.Timer(1.5, cleanup)
            halt.start(), end.start()
            try:
                with self.assertRaises(base.Stopped):
                    self.restart(q)
            finally:
                halt.join(), end.join()
            self.assertEqual(cluster.deleted, [])

    def test_a_long_turn_is_never_a_stall(self):
        # A held Project is frozen on purpose while it waits for its turn.
        with scripted('a07-relay', frozen('a07-relay')) as q:
            managed(q, Manager())
            q.manager_lock = FakeLock(q, failure.STALL_SECONDS + 60)
            result = self.restart(q)
            self.assertEqual((result['podUID'], result['turnWaitSeconds']), ('m2', failure.STALL_SECONDS + 60))

    def test_lost_pre_restart_state_deletes_nothing_and_a_later_restart_still_runs(self):
        cluster = Manager()
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            q.procedures = ['a07-relay', 'a07-repair']
            managed(q, cluster)
            seen = []

            def lost(s, lease_):
                seen.append((s, lease_['spec']['holderIdentity']))
                return False, dict(subPoint='settled')
            with self.assertRaises(Failure):
                self.restart(q, still_valid=lost)
            observed = q.checks[-1]['observed']
            self.assertEqual((observed['error'], observed['preRestart']), ('pre-restart state lost before the restart', dict(subPoint='settled')))
            self.assertEqual(cluster.deleted, [])
            # The raw snapshot is the re-read; it never feeds the thread's stall tracker.
            self.assertEqual(seen[0], (snapshot([]), 'manager-m1_0f0e'))
            self.assertIsNone(getattr(q.seen, 'snapshot', None))
            self.assertEqual(self.restart(q, 'a07-repair')['podUID'], 'm2')

    def test_a_restart_waits_for_the_turn_of_another_in_progress(self):
        cluster, order = Manager(), []
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            q.procedures = ['a07-merge', 'a07-relay']
            managed(q, cluster)
            q.sleep = lambda seconds: threading.Event().wait(.01)
            inside, proceed = threading.Event(), threading.Event()
            rotate = q.rotate_manager

            def slow(*args):
                order.append(('rotate', threading.current_thread().name))
                inside.set()
                proceed.wait(5)
                return rotate(*args)
            q.rotate_manager = slow
            results = {}

            def merge():
                threading.current_thread().name = 'a07-merge'
                results['a07-merge'] = self.restart(q, 'a07-merge')

            def relay():
                threading.current_thread().name = 'a07-relay'
                inside.wait(5)
                threading.Timer(.3, proceed.set).start()
                results['a07-relay'] = self.restart(q, 'a07-relay')
            self.concurrently(merge, relay)
            self.assertEqual(order, [('rotate', 'a07-merge'), ('rotate', 'a07-relay')])
            self.assertEqual(results['a07-relay']['lockHolderAtArrival']['procedure'], 'a07-merge')
            self.assertIsNone(results['a07-merge']['lockHolderAtArrival'])

    def test_receipts_take_no_manager_turn(self):
        cluster = Manager()
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            managed(q, cluster)
            q.receipts = lambda uid: failure.Qualification.receipts(q, uid)
            with q.manager_lock:
                done = []
                self.concurrently(lambda: done.append(q.receipts(PROJECT_UID)))
            self.assertEqual(done, [([], [])])

    def test_receipts_read_again_from_a_pod_rotated_during_the_read(self):
        cluster = Manager()
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            managed(q, cluster)
            q.sleep = lambda seconds: threading.Event().wait(.01)
            started = threading.Event()
            read = cluster.read
            q.manager = lambda: (started.set(), read())[1]

            def restart():
                started.wait(5)
                self.restart(q)
            self.concurrently(lambda: failure.Qualification.receipts(q, PROJECT_UID), restart)
            # Only a read whose Pod was current before and after it counts.
            self.assertEqual(cluster.execs[0], ('m1', False))
            self.assertEqual(cluster.execs[-1], ('m2', True))

    def test_receipts_fail_closed_when_the_pod_never_holds_still(self):
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            pods = iter(range(10 ** 6))
            q.manager = lambda: (lambda n: dict(metadata=dict(name='manager-m' + str(n), uid='m' + str(n))))(next(pods))
            q.kubectl = lambda *args, **kwargs: b''
            with self.assertRaisesRegex(Failure, 'receipt read'):
                failure.Qualification.receipts(q, PROJECT_UID)
            self.assertLessEqual(q.processes.now, failure.RECEIPT_SECONDS + failure.POLL_SECONDS)


class Protocol(unittest.TestCase):
    def test_unreached_checks_fail_and_block_a_pass(self):
        with scripted('a07-merge', lambda q: snapshot([project('a07-merge')])) as q:
            q.execute = lambda: q.record('a07-merge', 'one-accepted', True, 'x')
            q.cleanup = lambda: dict(state='removed')
            q.diagnose = lambda: {}
            self.assertEqual(q.run(), 'FAIL')
            evidence = json.loads((q.root / 'evidence.json').read_text())
            self.assertEqual([c['state'] for c in evidence['checks']], ['PASS', 'FAIL', 'FAIL', 'FAIL', 'FAIL'])
            self.assertEqual(evidence['checks'][1]['observed']['unobservable'], 'the procedure stopped before this check')

    def test_pass_requires_every_check_and_cleanup(self):
        with scripted('a07-merge', lambda q: snapshot([project('a07-merge')])) as q:
            def everything():
                for name in failure.PROCEDURES['a07-merge'][3]:
                    q.record('a07-merge', name, True, 'x')
            q.execute, q.diagnose = everything, lambda: {}
            q.cleanup = lambda: dict(state='removed')
            self.assertEqual(q.run(), 'PASS')
        with scripted('a07-merge', lambda q: snapshot([project('a07-merge')])) as q:
            q.execute, q.diagnose = lambda: [q.record('a07-merge', n, True, 'x') for n in failure.PROCEDURES['a07-merge'][3]], lambda: {}
            q.cleanup = lambda: dict(state='INCOMPLETE')
            self.assertEqual(q.run(), 'FAIL')

    def test_a_denial_is_restored_before_cleanup(self):
        order = []
        with scripted('a07-accept', lambda q: snapshot([project('a07-accept')])) as q:
            def execute():
                q.deny('tasks/status')
                raise KeyboardInterrupt()
            q.execute, q.diagnose = execute, lambda: {}
            def restore():
                order.append('restore')
                q.denials.clear()
                return []
            q.restore = restore
            q.cleanup = lambda: order.append('cleanup') or dict(state='removed')
            self.assertEqual(q.run(), 'FAIL')
            self.assertEqual(order, ['restore', 'cleanup'])

    def test_the_outcome_budget_policy_is_echoed_in_the_evidence(self):
        for policy, o in (('alone', 13), ('contended-defect', 310)):
            with self.subTest(policy=policy), tempfile.TemporaryDirectory() as root:
                q = failure.Qualification(target(), root, Clock(), procedures=['a07-repair'], outcome_budget=policy)
                q.save('RUNNING')
                evidence = json.loads((pathlib.Path(root) / 'evidence.json').read_text())
                self.assertEqual({k: evidence['budgetPolicy'][k] for k in ('outcome', 'O')}, dict(outcome=policy, O=o))
                self.assertEqual(q.budget('a07-repair', 'tournament repair'), failure.budget('a07-repair', 'tournament repair', policy))
                self.assertEqual(q.total, failure.total_seconds(policy))
        self.assertEqual(json.loads(failure.json.dumps(failure.plan()))['budgetPolicy']['outcome'], 'alone')

    def test_a_live_run_requires_the_humans_relay_decision(self):
        def argv(root, *extra):
            images = [f'--image={role}=example.invalid/{role}@sha256:' + '0' * 64 for role in failure.ROLES]
            return ['execute', '--kubeconfig=/fake/kubeconfig', '--context=fake', '--node-uid=' + NODE_UID,
                    '--namespace=' + NS, '--tide=/fake/tide', '--root=' + root, *images, *extra]
        # A test never starts a live run, whatever the gate does.
        never = mock.patch.object(failure.Qualification, 'run', lambda q: self.fail('a live run started'))
        with tempfile.TemporaryDirectory() as parent, never:
            root = str(pathlib.Path(parent) / 'run')
            with self.assertRaisesRegex(Failure, '--relay-option'):
                failure.main(argv(root))
            self.assertFalse(pathlib.Path(root).exists())
            with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                failure.main(argv(root, '--relay-option=B'))
            self.assertFalse(pathlib.Path(root).exists())
        with tempfile.TemporaryDirectory() as root:
            q = failure.Qualification(target(), root, Clock(), procedures=['a07-relay'], relay_option='A')
            q.save('RUNNING')
            self.assertEqual(json.loads((pathlib.Path(root) / 'evidence.json').read_text())['decisions'], dict(relay='A'))

    def test_a_slow_outcome_dispatch_is_reported_with_what_overlapped_it(self):
        def scene(q):
            tour = stage('FAILURE_A07_TOUR', [cond('Ready', 'False', 'StageRepairRequested')],
                         verificationExecution=exe('eval-1', 'jv1', 'Completed', True, 1))
            draft = task('draft', [cond('StageReady', 'True', 'TaskAccepted', at='2026-12-17T10:00:00Z')])
            draft['spec']['stageRef']['uid'] = 'uid-FAILURE_A07_TOUR'
            outcome = dict(job('jv1', 'uid-FAILURE_A07_TOUR'))
            outcome['metadata']['creationTimestamp'] = '2026-12-17T10:05:00Z'
            return snapshot([project('a07-repair')], [tour], [draft], [outcome])
        with scripted('a07-repair', scene) as q:
            # Only API server times are compared with the interval; a host-clock time alone places nothing.
            q.events += [dict(step='teardown-delete', at='2026-12-17T10:30:00Z', apiAt='2026-12-17T10:02:00Z', procedure='a07-merge'),
                         dict(step='manager-restart', at='2026-12-17T09:00:00Z', apiAt='2026-12-17T10:03:00Z', procedure='a07-relay'),
                         dict(step='manager-restart', at='2026-12-17T10:04:00Z', apiAt='2026-12-17T10:09:00Z', procedure='a07-merge'),
                         dict(step='teardown-delete', at='2026-12-17T10:04:00Z', apiAt=None, procedure='a07-stale')]
            with self.assertRaises(Failure):
                q.a07_repair()
            repairable = q.checks[0]
            self.assertEqual((repairable['name'], repairable['state']), ('repairable', 'PASS'))
            self.assertEqual(repairable['observed']['outcomeDispatchLatency'], 300)
            slow = [e for e in q.events if e['step'] == 'outcome-dispatch-latency']
            self.assertEqual(len(slow), 1)
            self.assertEqual({k: slow[0][k] for k in ('procedure', 'wait', 'seconds')}, dict(procedure='a07-repair', wait='tournament repair', seconds=300))
            self.assertEqual([(e['step'], e['procedure']) for e in slow[0]['overlapping']], [('teardown-delete', 'a07-merge'), ('manager-restart', 'a07-relay')])
            self.assertEqual([(e['step'], e['procedure']) for e in slow[0]['unplaced']], [('teardown-delete', 'a07-stale')])
            q.save('PASS')
            evidence = json.loads((q.root / 'evidence.json').read_text())
            self.assertEqual([e['seconds'] for e in evidence['outcomeDispatchLatency']], [300])

    def test_records_are_declared_and_single(self):
        with scripted('a07-merge', lambda q: snapshot([project('a07-merge')])) as q:
            with self.assertRaises(Failure):
                q.record('a07-merge', 'invented', True, 'x')
            q.record('a07-merge', 'restart', True, 'x')
            with self.assertRaises(Failure):
                q.record('a07-merge', 'restart', True, 'x')

    def test_evidence_never_keeps_a_credential(self):
        with scripted('a07-merge', lambda q: snapshot([project('a07-merge')])) as q:
            q.secrets.append(b'secret-value')
            with self.assertRaises(Failure):
                q.save('RUNNING', leaked='secret-value')


if __name__ == '__main__':
    unittest.main()
