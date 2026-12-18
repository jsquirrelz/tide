"""Offline checks of the A06/A07 driver. Fakes stand in for the cluster; no process is started."""
import ast
import contextlib
import copy
import hashlib
import json
import pathlib
import re
import sys
import tempfile
import threading
import unittest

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
        self.fixed_receipts, self.fixed_refs, self.fixed_events = list(receipts), list(refs), list(events)
        self.tide_answers = tide or {}

    def list_objects(self):
        self.calls += 1
        return copy.deepcopy(self.scene(self))

    def apply(self, procedure):
        self.project_uids[procedure] = PROJECT_UID
        return failure.PROCEDURES[procedure][0], PROJECT_UID

    def deny(self, resource):
        self.phase.add('denied')
        self.actions.append('deny')
        self.denials.append(dict(resource=resource))
        return dict(resource=resource, canI=dict(patch='no', update='no'), deniedAt=DENIED_AT)

    def restore(self):
        result = [dict(resource=d['resource'], rulesSHA256='r', originalRulesSHA256='r', canI=dict(patch='yes', update='yes'))
                  for d in self.denials]
        self.denials = []
        self.phase.add('restored')
        return result

    def restart_manager(self):
        self.phase.add('restarted')
        self.actions.append('restart')
        return dict(previousPodUID='m1', podUID='m2')

    def release(self, name):
        self.phase.add('released:' + name)
        self.actions.append('release:' + name)

    def delete_job(self, value):
        self.phase.add('deleted:' + value['metadata']['uid'])
        return dict(jobUID=value['metadata']['uid'])

    def receipts(self, uid):
        return self.fixed_receipts, self.fixed_refs

    def fault_events(self):
        return self.fixed_events

    def tide(self, *args):
        self.phase.add('tide:' + args[-1])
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

    def test_acceptance_without_a_stale_base_is_unobserved(self):
        check, _ = self.run_stale('accepted')
        self.assertEqual((check['state'], check['observed']['consumesInfrastructureAttempt']), ('FAIL', 'unobserved'))

    def test_a_check_requested_after_the_base_moved_is_not_stale(self):
        check, _ = self.run_stale('refused', late_requested='2026-12-17T09:06:00Z')
        self.assertEqual(check['state'], 'FAIL')


# ------------------------------------------------------------------- A07 relay

def relay_scene(q):
    if q.calls <= 2:
        check, conditions = check_exe('relay-1', 'j1'), []
    elif 'restarted' not in q.phase:
        check = check_exe('relay-1', 'j1', state='Failed', settled=True, cents=10)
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

    def test_a_second_reset_fails(self):
        with scripted('a07-relay', relay_scene, receipts=RELAY_RECEIPTS, events=[RESET, RESET]) as q:
            with self.assertRaises(Failure):
                q.a07_relay()
            self.assertEqual(states(q)['fault-injected'], 'FAIL')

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
        self.assertEqual(q.actions, ['deny', 'release:blocked.check', 'release:sibling.executor', 'restart'])
        self.assertEqual(len(q.complete()), len(failure.PROCEDURES['a06'][3]))
        self.assertEqual(q.checks[[c['name'] for c in q.checks].index('stale-resume-refused')]['observed']['exit'], 1)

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


# --------------------------------------------------------------------- budgets

def frozen(name, **tasks_):
    """A Project whose work never changes."""
    return lambda q: snapshot([project(name)], tasks=[task(k, [], exe('e-' + k, 'j-' + k)) for k in tasks_ or ('x',)])


def churning(name):
    """A Project whose work keeps changing but never reaches what the procedure waits for."""
    return lambda q: snapshot([project(name, [cond('Progress', 'True', 'Step' + str(q.calls))])])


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

    def test_moving_work_never_extends_the_wait_budget(self):
        for procedure, budget in (('a07-relay', failure.FIRST_CHECK_SECONDS), ('a07-merge', failure.FIRST_ACCEPTANCE_SECONDS),
                                  ('a07-stale', failure.FIRST_ACCEPTANCE_SECONDS), ('a07-repair', failure.TOURNAMENT_SECONDS)):
            with self.subTest(procedure=procedure):
                elapsed, reason = self.stuck(procedure, churning(failure.PROCEDURES[procedure][0]))
                self.assertLessEqual(elapsed, budget + 4)
                self.assertGreaterEqual(elapsed, budget)
                self.assertIn('timed out', reason)

    def test_first_waits_fail_within_six_minutes_and_repair_within_fifteen(self):
        self.assertLessEqual(max(failure.FIRST_CHECK_SECONDS, failure.FIRST_ACCEPTANCE_SECONDS, failure.OUTCOME_SECONDS,
                                 failure.SETTLE_SECONDS, failure.HELD_EXIT_SECONDS, failure.STEP_SECONDS), 360)
        self.assertLessEqual(failure.TOURNAMENT_SECONDS, 900)
        self.assertLessEqual(failure.STALL_SECONDS, 180)

    def test_every_wait_names_its_budget(self):
        """No wait falls back to the base default, and none outlasts a named budget."""
        allowed = {'FIRST_CHECK_SECONDS', 'FIRST_ACCEPTANCE_SECONDS', 'STEP_SECONDS', 'OUTCOME_SECONDS', 'HELD_EXIT_SECONDS',
                   'SETTLE_SECONDS', 'TOURNAMENT_SECONDS', 'ROLLOUT_SECONDS', 'seconds'}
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
                else:
                    self.assertIn(getattr(budget, 'id', None), allowed)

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
            self.assertLessEqual(q.processes.now, failure.TOURNAMENT_SECONDS + 4)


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
                return b'{"msg":"planner held"}\n'
            q.kubectl = kubectl

            def stalled():
                raise failure.Failure('timed out: tournament repair')
            q.a07_repair = stalled
            q.a07_relay = lambda: None.get('x')
            q.execute()
            self.assertIn('deployment/' + NS + '-controller-manager', logs[0])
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

    def test_projects(self):
        for procedure, (name, goal, attempts, _) in failure.PROCEDURES.items():
            spec = failure.failure_project(target(), name, goal, attempts)['spec']
            self.assertEqual((spec['outcomePrompt'], spec['topologyMode']), (goal, 'stages'))
            self.assertEqual(spec['stageDefaults']['integration'].get('maxInfrastructureAttempts'), attempts)
            self.assertNotIn('baseRef', json.dumps(spec['subagent']))
        self.assertEqual(failure.PROCEDURES['a07-stale'][2], 1)

    def test_every_asserted_reason_exists_in_go_source(self):
        source = ''.join(p.read_text() for d in ('internal/controller', 'internal/stage', 'api/v1alpha3')
                         for p in (failure.base.REPO / d).glob('*.go') if not p.name.endswith('_test.go'))
        driver = (HERE / 'failure.py').read_text()
        names = set(re.findall(r"'((?:Task|Stage)[A-Z][A-Za-z]+)'", driver)) | {'VerifyHalt', 'Ready', 'Completed', 'Failed', 'Unknown'}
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

    def test_an_interrupt_halts_every_procedure_before_cleanup(self):
        import _thread
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            runnable(q, ['a07-relay', 'a07-merge'])
            q.sleep = lambda seconds: threading.Event().wait(.01)
            q.processes.clock = lambda: 0.0
            waiting = threading.Event()

            def forever():
                waiting.set()
                q.wait('never', lambda: None, 3600)

            def interrupt():
                waiting.wait(5)
                _thread.interrupt_main()
                q.wait('never', lambda: None, 3600)
            q.a07_relay, q.a07_merge = forever, interrupt
            q.diagnose = lambda: {}
            # Cleanup runs its own commands, so the halt must be over by then.
            q.cleanup = lambda: q.processes.check() or dict(state='removed')
            self.assertEqual(q.run(), 'FAIL')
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

    def test_the_concurrent_endpoint_has_room_for_every_held_window(self):
        value = failure.overlay(NS, 'Y2E=')
        self.assertEqual(value['maxConcurrent'], failure.ENDPOINT_SLOTS)
        # Merge and stale each hold one check while their sibling runs; relay and repair need at least one more each.
        self.assertGreaterEqual(failure.ENDPOINT_SLOTS, 2 + 2 + 1 + 1)


class Manager:
    """One manager Deployment. A deleted Pod is replaced after a few reads."""

    def __init__(self):
        self.pod, self.count, self.deleting, self.lock = 'm1', 1, 0, threading.Lock()
        self.deleted, self.execs, self.first_read = [], [], threading.Event()

    def read(self):
        with self.lock:
            if self.deleting:
                self.deleting -= 1
                if not self.deleting:
                    self.count += 1
                    self.pod = 'm' + str(self.count)
                return None
            pod = self.pod
        return dict(metadata=dict(name='manager-' + pod, uid=pod), spec=dict(serviceAccountName='manager'))

    def delete(self, path, uid):
        with self.lock:
            if uid != self.pod or self.deleting:
                # The API server accepts a repeated delete of a terminating Pod.
                self.deleted.append(uid)
                return
            self.deleted.append(uid)
            self.deleting = 3


def managed(q, cluster):
    q.manager = cluster.read
    q.delete = cluster.delete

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

    def test_concurrent_restarts_each_rotate_their_own_pod(self):
        cluster, results = Manager(), []
        with scripted('a07-relay', lambda q: snapshot([])) as q:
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
            restart = lambda: results.append(failure.Qualification.restart_manager(q))
            self.concurrently(restart, restart)
            self.assertEqual(sorted(r['previousPodUID'] for r in results), ['m1', 'm2'])
            self.assertEqual(sorted(r['podUID'] for r in results), ['m2', 'm3'])
            # Each outgoing Pod's log is kept before it is deleted.
            self.assertEqual((q.root / 'manager-m1.log').read_bytes(), b'log of manager-m1')
            self.assertEqual((q.root / 'manager-m2.log').read_bytes(), b'log of manager-m2')
            self.assertEqual(sorted(e['podUID'] for e in q.events if e['step'] == 'manager-restart'), ['m2', 'm3'])

    def test_receipts_never_read_a_pod_being_restarted(self):
        cluster = Manager()
        with scripted('a07-relay', lambda q: snapshot([])) as q:
            managed(q, cluster)
            q.sleep = lambda seconds: threading.Event().wait(.01)
            started = threading.Event()
            read = cluster.read
            q.manager = lambda: (started.set(), read())[1]

            def restart():
                started.wait(5)
                failure.Qualification.restart_manager(q)
            self.concurrently(lambda: failure.Qualification.receipts(q, PROJECT_UID), restart)
            self.assertEqual(cluster.execs, [('m1', True)])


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
