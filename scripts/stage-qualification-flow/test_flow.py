"""Offline controls. Git is real. No cluster, Helm, image or model is contacted."""
import contextlib
import copy
import io
import json
import pathlib
import tempfile
import unittest
import urllib.parse

import flow

qualify = flow.qualify
NODE = '11111111-2222-3333-4444-555555555555'
NS = 'tide-offline'
# A held request ends by itself after the fixture's bound; an INSPECT executor makes eight.
HOLD_CAP = 8 * 45
SEATS = ('planner.seat', 'outcome.seat', 'check.seat')
LANES = (('Stage', 'plannerExecution', 'plan', 3), ('Task', 'stageExecution', 'task', 120),
         ('Task', 'stageCheckExecution', 'check', 3), ('Stage', 'verificationExecution', 'outcome', 3))


def target():
    images = {role: f'docker.io/library/tide-candidate-{role}@sha256:{index:064x}' for index, role in enumerate(qualify.ROLES, 1)}
    return qualify.Target('/fixture/kubeconfig', 'fixture', NODE, NS, images, '/fixture/tide')


def scratch(test):
    """An evidence directory of the test's own: concurrent runs must not share evidence.json."""
    directory = tempfile.TemporaryDirectory()
    test.addCleanup(directory.cleanup)
    return directory.name


def ref(kind, name, uid):
    return dict(kind=kind, name=name, uid=uid)


class World(qualify.Runner):
    """One namespace in virtual time. Dispatch advances one durable boundary per poll
    while a leader runs; Jobs finish on the clock alone. Each fault corrupts one behaviour."""

    def __init__(self, fault=None):
        super().__init__()
        self.now, self.fault, self.count = 0., fault, 0
        self.projects, self.stages, self.tasks, self.jobs, self.pods = {}, {}, {}, {}, {}
        self.replicas, self.manager, self.lease, self.lease_expiry = 1, None, '', 0.
        self.deleted, self.commands, self.logs_refused = [], [], False
        self.dashboard_refusal, self.dashboard_pod = '', None
        # Fixture holds, as the flow layer serves them: every executor hold starts closed, every seat open.
        self.gates, self.gate_log, self.created = {s: 0. for s in SEATS}, [], []
        self.spawn()

    def clock(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds

    def uid(self, prefix):
        self.count += 1
        return f'{prefix}-{self.count}'

    # -- manager

    def spawn(self):
        name = self.uid('manager')
        self.manager = dict(name=name, uid=name + '-uid', active=max(self.now, self.lease_expiry), id=name + '_' + self.uid('lease'))

    def leading(self):
        if not self.manager or self.now < self.manager['active']:
            return False
        self.lease = self.manager['id']
        return True

    def manager_pod(self):
        m = self.manager
        return dict(metadata=dict(name=m['name'], uid=m['uid'], labels={'control-plane': 'controller-manager'}),
                    spec=dict(containers=[dict(name='manager', image=target().images['manager'])]),
                    status=dict(conditions=[dict(type='Ready', status='True')],
                                containerStatuses=[dict(name='manager', restartCount=1 if m.get('crashed') else 0,
                                                        lastState=dict(terminated=dict(exitCode=1, reason='Error')) if m.get('crashed') else {})]))

    # -- dispatch

    def receipt(self, owner, slot, lane):
        e = owner['status'].get(slot)
        if e is None and self.leading():
            e = owner['status'][slot] = dict(id=f"tide-stage-{lane}-{owner['metadata']['uid']}", state='Requested', attempt=1,
                                              jobName=f"tide-stage-{lane}-{owner['metadata']['uid']}")
        return e

    def job_done(self, e):
        job = self.jobs.get(e.get('jobUID'))
        return job is not None and job['done']

    def advance(self):
        for job in self.jobs.values():
            if job['done']:
                continue
            if job['seat'] and job['seat'] not in self.gates and self.now < job['start'] + HOLD_CAP:
                continue
            if job['hold']:
                opened = self.gates.get(job['hold'])
                if opened is not None and self.now >= max(job['start'], opened) + 3:
                    job['ended'] = 'released'
                elif self.now >= job['start'] + HOLD_CAP:
                    job['ended'] = 'cap'
                else:
                    continue
            elif self.now < job['start'] + job['duration']:
                continue
            job['done'] = True
            pod = self.pods[job['pod']]
            pod['status'] = dict(phase='Succeeded', containerStatuses=[dict(name='subagent', state=dict(terminated=dict(exitCode=0)))])
        for project in self.projects.values():
            self.step(project)

    def step(self, project):
        uid = project['metadata']['uid']
        root = self.stages[uid]
        for kind, slot, lane, duration in LANES:
            owner = root if kind == 'Stage' else self.tasks.get(uid)
            if owner is None:
                if not self.leading():
                    return
                owner = self.tasks[uid] = dict(kind='Task', metadata=dict(name='task-' + uid, uid=self.uid('task')),
                                               spec=dict(projectRef=ref('Project', project['metadata']['name'], uid),
                                                         stageRef=dict(uid=root['metadata']['uid'], revision=1)), status={})
            e = self.receipt(owner, slot, lane)
            hold, seat = ('inspect.executor', None) if lane == 'task' else (None, 'planner.seat')
            if e is None or not e.get('settled') and not self.dispatch(project, e, duration, hold, seat):
                return
        if self.leading():
            project['status']['conditions'] = [dict(type='StageReady', status='True', reason='StageProjectAccepted')]

    def dispatch(self, project, e, duration, hold=None, seat=None):
        """One boundary per call while leading. True once the receipt is settled."""
        if not self.leading():
            return False
        if 'reservation' not in e:
            e['reservation'] = dict(cents=10)
            if self.fault != 'skip-reserved':
                return False
        if 'dispatchStartedAt' not in e:
            e['dispatchStartedAt'] = self.stamp()
            return False
        if 'jobUID' not in e:
            e.update(jobUID=self.create_job(e, duration, hold, seat), state='Running')
            return False
        if e['state'] == 'Running':
            job = self.jobs.get(e['jobUID'])
            if job is not None and not job['done']:
                return False
            completed = job is not None or e.get('removedAfterCompletion')
            unknown = not completed or self.fault == 'unknown-ttl' and e.get('removedAfterCompletion')
            e.update(state='Unknown' if unknown else 'Completed', finishedAt=self.stamp())
            return False
        cents = 10 if e['state'] == 'Unknown' else 1
        e.update(settled=True, settledCostCents=cents)
        budget = project['status']['budget']
        budget['costSpentCents'] += cents + (5 if self.fault == 'wrong-cost' else 0)
        budget['unknownCostDispatches'] += e['state'] == 'Unknown'
        return True

    def stamp(self):
        return '2026-12-17T00:%02d:%02dZ' % divmod(int(self.now), 60)

    def create_job(self, e, duration, hold=None, seat=None):
        uid = self.uid('job')
        pod = self.uid('pod')
        self.jobs[uid] = dict(name=e['jobName'], uid=uid, start=self.now, duration=duration, done=False, pod=pod, hold=hold, seat=seat)
        self.created.append(self.jobs[uid])
        self.pods[pod] = dict(name=e['jobName'] + '-pod', uid=pod, job=uid, status=dict(phase='Running', containerStatuses=[
            dict(name='subagent', containerID=self.uid('container'), state=dict(running=dict(startedAt=self.stamp())))]))
        return uid

    # -- reads

    def objects(self, kinds):
        result = []
        if 'projects' in kinds:
            result += self.projects.values()
        if 'stages' in kinds:
            result += self.stages.values()
        if 'tasks' in kinds:
            result += self.tasks.values()
        if 'jobs' in kinds:
            for job in self.jobs.values():
                conditions = [dict(type='Complete', status='True')] if job['done'] else []
                if job.get('failed'):
                    conditions = [dict(type='Failed', status='True', reason='BackoffLimitExceeded')]
                result.append(dict(kind='Job', metadata=dict(name=job['name'], uid=job['uid'], ownerReferences=[]), status=dict(conditions=conditions)))
        if 'pods' in kinds:
            for pod in self.pods.values():
                result.append(dict(kind='Pod', metadata=dict(name=pod['name'], uid=pod['uid'], ownerReferences=[dict(kind='Job', uid=pod['job'])]),
                                   status=pod['status']))
        # The one reader serializes the list at once, so it needs no copy.
        return result

    def budget(self, name):
        project = self.projects[name]
        rows = [e for owner in list(self.stages.values()) + list(self.tasks.values()) if flow.qualify.belongs(owner, project['metadata']['uid'])
                for e in owner['status'].values() if isinstance(e, dict) and 'id' in e]
        reserved = [e for e in rows if 'reservation' in e and not e.get('settled')]
        spent = project['status']['budget']['costSpentCents']
        return dict(reservedCents=sum(e['reservation']['cents'] for e in reserved), reservationCount=len(reserved),
                    recordedCents=spent, unknownCostDispatches=project['status']['budget']['unknownCostDispatches'],
                    attribution=dict(roles=dict(all=spent), unattributedCents=0))

    # -- command surface

    def call(self, args, seconds=30, input_bytes=None, limit=64 * 1024**2, allow_nonzero=False):
        self.check()
        self.commands.append(args)
        self.now += .1
        if args[0] == 'git':
            return qualify.Runner().call(args, 60, input_bytes, limit, allow_nonzero)
        if args[0] == '/fixture/tide':
            command = args[args.index('--namespace') + 2:]
            assert command[:2] == ['apply', '-f'], command
            self.create(json.loads(pathlib.Path(command[2]).read_text()))
            return b''
        if args[:2] == ['sh', '-c'] and 'dashboard-exit=' in args[2]:
            # Flow.dashboard: the response, then the exit marker and kubectl's own message.
            assert allow_nonzero and args[4:7] == ['kubectl', '--kubeconfig', '/fixture/kubeconfig'], args
            if self.dashboard_refusal:
                return b'\ndashboard-exit=1\n' + self.dashboard_refusal.encode()
            return self.call(args[4:]) + b'\ndashboard-exit=0\n'
        assert args[:5] == ['kubectl', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture'], args
        return self.kubectl(args[6:], input_bytes)

    def create(self, manifest):
        name, uid = manifest['metadata']['name'], self.uid('project')
        project = dict(manifest, kind='Project', metadata=dict(manifest['metadata'], uid=uid, generation=1),
                       status=dict(budget=dict(costSpentCents=0, unknownCostDispatches=0)))
        self.projects[name] = project
        self.stages[uid] = dict(kind='Stage', metadata=dict(name='root-' + uid, uid=self.uid('stage')),
                                spec=dict(projectRef=ref('Project', name, uid), parentRef=ref('Project', name, uid),
                                          parentAdmission=dict(childKey='root')), status={})

    def kubectl(self, args, input_bytes):
        verb = args[0]
        if verb == 'get':
            data = self.read(args[1:])
            # Like kubectl: --ignore-not-found prints nothing for an empty list.
            if '--ignore-not-found' in args and json.loads(data).get('items', None) == []:
                return b''
            return data
        if verb == 'delete':
            return self.delete(args[args.index('--raw') + 1], json.loads(input_bytes))
        if verb == 'logs':
            assert args[1:3] == ['-n', NS] and '--tail=-1' in args, args
            if self.logs_refused:
                raise flow.Failure('kubectl logs: direct process nonzero exit')
            if '--previous' in args:
                restarted = any(s.get('restartCount') for p in self.pods.values() if p['name'] == args[3] for s in flow.container_statuses(p))
                if self.dashboard_pod and self.dashboard_pod['metadata']['name'] == args[3]:
                    restarted = any(s.get('restartCount') for s in flow.container_statuses(self.dashboard_pod))
                if not restarted and not self.manager.get('crashed'):
                    raise flow.Failure('previous terminated container not found')
                return f'previous log of {args[3]}\n'.encode()
            return f'log of {args[3]}\n'.encode()
        if verb == 'exec':
            assert args[1:5] == ['-n', NS, 'deployment/inference', '--'], args
            command, name = args[5:], args[-1]
            if command == flow.fixture.release_command(name):
                self.gates.setdefault(name, self.now)
            elif command == flow.fixture.close_command(name):
                self.gates.pop(name, None)
            else:
                raise AssertionError(args)
            self.gate_log.append((self.now, name, name in self.gates, self.manager is not None))
            return b''
        if verb == 'scale':
            self.replicas = int(args[-1].split('=')[1])
            if self.replicas and not self.manager:
                self.spawn()
            return b''
        raise AssertionError(args)

    def delete(self, path, options):
        uid = options['preconditions']['uid']
        self.deleted.append(path)
        if '/pods/' in path:
            assert self.manager and self.manager['uid'] == uid and options.get('gracePeriodSeconds') == 0
            if self.fault == 'late-kill':
                for project in self.projects.values():
                    self.step(project)
            self.manager, self.lease_expiry = None, self.now + 15
            if self.replicas:
                self.spawn()
            return b''
        assert '/jobs/' in path and options['propagationPolicy'] == 'Background'
        job = self.jobs.pop(uid)
        self.pods.pop(job['pod'])
        for owner in list(self.stages.values()) + list(self.tasks.values()):
            for e in owner['status'].values():
                if isinstance(e, dict) and e.get('jobUID') == uid:
                    e['removedAfterCompletion'] = job['done']
        return b''

    def read(self, args):
        if args[0] == '--raw':
            route = urllib.parse.urlsplit(args[1])
            query = urllib.parse.parse_qs(route.query)
            name, endpoint = route.path.split('/projects/')[1].split('/')
            if endpoint == 'dispatches':
                return json.dumps(dict(projectUid=self.projects[name]['metadata']['uid'], dispatches=[],
                                       coverage='Current Jobs and Pods plus settled Jobs with retained receipts.')).encode()
            result = self.budget(name)
            # Like the dashboard: role attribution is built only for a named scope.
            if query.get('scopeUid') != [self.projects[name]['metadata']['uid']]:
                result.pop('attribution')
            return json.dumps(result).encode()
        if args[0] in ('projects,stages,tasks,jobs,pods', 'projects,stages,tasks'):
            shown = {e.get('jobUID') for o in self.tasks.values() for e in [o['status'].get('stageExecution') or {}]}
            self.advance()
            if self.fault == 'restart-container' and self.manager and self.leading():
                for pod in self.pods.values():
                    for c in pod['status'].get('containerStatuses', []):
                        if c.get('state', {}).get('running') and self.manager.get('restarted'):
                            c['containerID'] = c['containerID'] + '-restarted'
            if self.fault == 'double-job' and self.manager and self.manager.get('restarted') and self.leading():
                for owner in self.tasks.values():
                    e = owner['status'].get('stageExecution')
                    if e and e.get('state') == 'Running' and e['jobUID'] in shown and not e.get('swapped'):
                        e['swapped'], e['jobUID'] = True, self.create_job(e, 5)
            return json.dumps(dict(items=self.objects(args[0]))).encode()
        if args[0] == 'pods' and 'app.kubernetes.io/name=tide-dashboard' in args:
            return json.dumps(dict(items=[self.dashboard_pod] if self.dashboard_pod else [])).encode()
        if args[0] == 'pods':
            return json.dumps(dict(items=[self.manager_pod()] if self.manager else [])).encode()
        if args[0] == 'deployments':
            return json.dumps(dict(items=[dict(metadata=dict(name=NS + '-controller-manager'))])).encode()
        if args[0] == 'lease':
            self.leading()
            return json.dumps(dict(spec=dict(holderIdentity=self.lease))).encode()
        raise AssertionError(args)


class Restarts(World):
    def spawn(self):
        restarted = self.manager is not None or self.count > 1
        super().spawn()
        self.manager['restarted'] = restarted


class LostJob:
    """One executor holding the slot while its sibling waits, paced by snapshot reads."""

    def __init__(self, finish_after, always_unknown=False):
        self.reads, self.manager, self.deleted, self.running_at_delete, self.stopped_at = 0, True, False, None, None
        self.started, self.finish_after, self.always_unknown = None, finish_after, always_unknown
        # A force-deleted Pod's container outlives its API object on the node, so
        # a hold released before the holder settles lets it finish (flow-40).
        self.released, self.outcome = False, None

    def running(self):
        return self.started is not None and not self.deleted and self.reads < self.started + self.finish_after

    def finished(self):
        return self.started is not None and not self.deleted and not self.running()

    def snapshot(self):
        self.reads += 1
        if self.reads >= 3 and self.started is None:
            self.started = self.reads
        bound = self.reads >= 2
        holder = receipt(id='h', jobUID='J' if bound else '', reservation=dict(cents=10), state='Requested', dispatchStartedAt='2026-01-01T00:00:00Z')
        sibling = None
        if not self.manager and self.running():
            holder['state'] = 'Requested' if self.stopped_at else 'Running'
        if self.manager and self.stopped_at is not None:
            if self.outcome is None:
                self.outcome = 'Unknown' if self.always_unknown or self.running_at_delete and not self.released else 'Completed'
            lost = self.outcome == 'Unknown'
            holder.update(state=self.outcome, settled=True, settledCostCents=10 if lost else 1,
                          finishedAt='2026-01-01T00:01:00Z')
            if self.released:
                sibling = receipt(id='s', jobUID='S', state='Completed', settled=True, settledCostCents=1,
                                  dispatchStartedAt='2026-01-01T00:02:00Z')
        elif self.manager and self.running():
            holder['state'] = 'Running'
        pods = [dict(metadata=dict(uid='pod', ownerReferences=[dict(uid='J')]),
                     status=dict(phase='Running', containerStatuses=[dict(containerID='c', state=dict(running=dict(startedAt='2026-01-01T00:00:10Z')))]))] if self.running() else []
        jobs = [dict(metadata=dict(uid='J', name='j'), status=dict(conditions=[dict(type='Complete', status='True')] if self.finished() else []))] \
            if bound and not self.deleted else []
        project = dict(kind='Project', metadata=dict(name='p', uid='P'),
                       status=dict(budget=dict(unknownCostDispatches=1 if self.outcome == 'Unknown' else 0)))
        return snapshot([stage('root')], [task('a', dict(stageExecution=holder)), task('b', dict(stageExecution=sibling) if sibling else {})],
                        project, jobs, pods)


class A09Tests(unittest.TestCase):
    def trial(self, finish_after, always_unknown=False):
        world, lost = World(), LostJob(finish_after, always_unknown)
        f = flow.Flow(target(), scratch(self), ('A09',), world, world.sleep)
        f.snapshot = lost.snapshot
        f.contention = lambda uid, role: (lost.snapshot(), dict(owner='Task/b', occupiedBy=['Task/a']))

        def stop():
            lost.manager, lost.stopped_at = False, lost.reads
            return dict(uid='old')

        def delete(job_uid):
            lost.running_at_delete, lost.deleted = lost.running(), True
        f.lose_job = delete

        def start(previous):
            lost.manager = True
            return dict(uid='new')
        f.stop_manager, f.start_manager = stop, start
        f.delete_job = lambda job_uid: self.fail('a graceful delete lets the holder finish')
        self.gated = []

        def gates(**states):
            lost.released = lost.released or states.get('plain') is True
            self.gated.append((states, lost.deleted, lost.outcome))
        f.gates = gates
        return lost, f.a09_lost_job('p', 'P')[1]

    def test_lost_executor_is_deleted_while_its_container_runs(self):
        lost, observed = self.trial(finish_after=40)
        self.assertLess(lost.stopped_at, lost.started, 'the manager stops before the holder runs, so it cannot observe its end')
        self.assertTrue(observed['passed'], observed)
        self.assertEqual(self.gated, [(dict(plain=True), True, 'Unknown')], 'the held sibling is released only after the holder settles lost')

    def test_the_holder_is_held_from_before_its_project_exists(self):
        f = flow.Flow(target(), scratch(self), ('A09',), World())
        order = []
        f.gates = lambda **states: order.append(states)

        def project(*args):
            order.append('project')
            raise flow.Failure('stop')
        f.limited_project = project
        with self.assertRaises(flow.Failure):
            f.a09()
        self.assertEqual(order, [dict(plain=False), 'project'])

    def test_the_verification_project_pairs_two_independent_branches(self):
        """A stages-mode root with verifier=1: one branch's outcome becomes ready while the other branch verifies."""
        f = flow.Flow(target(), scratch(self), ('A09',), World())
        order = []
        f.gates = lambda **states: order.append(states)

        def project(name, goal, files, limits):
            order.append((name, goal, tuple(files), limits))
            return name + '-uid'
        f.limited_project = project
        f.a09_lost_job = lambda name, uid: (dict(passed=True), dict(passed=True))
        f.settled = lambda name, unknown, accepted=True: (True, dict(accepted=True))
        f.a09_paired_executors = lambda uid: order.append(('paired', uid))
        f.a09_held_check = lambda name, uid, state: order.append(('held', uid)) or dict(passed=True)
        f.seats = lambda **states: order.append(('seats', states))
        f.contention = lambda uid, role, seconds: order.append(('contention', role, seconds))
        f.a09()
        closed = dict(plain=False, inspect=False)
        self.assertIn(closed, order)
        self.assertEqual(order[order.index(closed):], [
            closed, ('seats', dict(check=False)), ('flow-a09-verify', 'PARALLEL_DEPTH_ROOT', ('first', 'third', 'second'), dict(verifier=1)),
            ('paired', 'flow-a09-verify-uid'), ('held', 'flow-a09-verify-uid'),
            ('contention', 'outcome', flow.HELD_OUTCOME_SECONDS), ('seats', dict(outcome=True)),
            ('seats', dict(check=True, outcome=True))])

    def test_the_held_check_answers_after_the_restart_and_outcomes_are_held_from_then(self):
        f = flow.Flow(target(), scratch(self), ('A09',), World())
        order = []
        holder = receipt(id='h', jobUID='j', state='Completed', settled=True, finishedAt='2026-01-01T00:01:00Z')
        held = receipt(id='g', jobUID='k', state='Completed', settled=True, dispatchStartedAt='2026-01-01T00:02:00Z')
        done = snapshot([stage('root')], [task('a', dict(stageCheckExecution=holder)), task('b', dict(stageCheckExecution=held))])
        f.contention = lambda uid, role: (done, dict(owner='Task/b', occupiedBy=['Task/a']))
        f.kill_manager = lambda: order.append('kill') or dict(uid='old')
        f.await_manager = lambda previous: order.append('replacement') or dict(uid='new')
        f.seats = lambda **states: order.append(states)
        f.snapshot = lambda: done
        self.assertTrue(f.a09_held_check('p', 'P', {})['passed'])
        self.assertEqual(order, ['kill', 'replacement', dict(outcome=False, check=True)])

    def test_an_unseen_outcome_contention_still_opens_the_seat(self):
        f = flow.Flow(target(), scratch(self), ('A09',), World())
        order = []

        def unseen(uid, role, seconds):
            raise flow.Failure('timed out: outcome contention')
        f.contention, f.seats = unseen, lambda **states: order.append(states)
        f.a09_held_outcome('P')
        self.assertEqual(order, [dict(outcome=True)])
        self.assertEqual([e['step'] for e in f.events], ['outcome-contention-unseen'])

    def test_both_branch_executors_are_released_together_once_bound(self):
        world = World()
        f = flow.Flow(target(), scratch(self), ('A09',), world, world.sleep)
        shallow = task('first', dict(stageExecution=receipt(id='s', jobUID='js')), stage_uid='shallow-uid')
        leaf = task('third', dict(stageExecution=receipt(id='l', jobUID='')), stage_uid='leaf-uid')
        bound = task('third', dict(stageExecution=receipt(id='l', jobUID='jl')), stage_uid='leaf-uid')
        reads, gated = [snapshot([stage('root')], [shallow]), snapshot([stage('root')], [shallow, leaf]),
                        snapshot([stage('root')], [shallow, bound])], []
        seen = []

        def read():
            seen.append(len(reads))
            return reads.pop(0) if len(reads) > 1 else reads[0]
        f.snapshot = read
        f.gates = lambda **states: gated.append((states, len(seen)))
        f.a09_paired_executors('P')
        self.assertEqual(gated, [(dict(plain=True, inspect=True), 3)], 'both holds open only after the second executor is bound')

    def test_branch_executors_bind_after_minutes_of_planning_and_a_frozen_wait_stalls(self):
        """sweep-4fb644c0 A09: the deep branch planned level after level under load and a fixed 600 s wait ended while each moved."""
        for frozen in (False, True):
            with self.subTest(frozen=frozen):
                world = World()
                f = flow.Flow(target(), scratch(self), ('A09',), world, world.sleep)
                shallow = task('first', dict(stageExecution=receipt(id='s', jobUID='js')), stage_uid='shallow-uid')

                def read():
                    level = 0 if frozen else min(int(world.clock() // 120), 6)
                    planners = [stage(f'level-{n}', dict(plannerExecution=receipt(id=f'p{n}', state='Completed' if n < level else 'Running')))
                                for n in range(level + 1)]
                    leaf = [task('third', dict(stageExecution=receipt(id='l', jobUID='jl')), stage_uid='leaf-uid')] if level == 6 else []
                    f.seen.snapshot = snapshot(planners, [shallow] + leaf)
                    return f.seen.snapshot
                gated = []
                f.snapshot, f.gates = read, lambda **states: gated.append(states)
                with f.processes.scope(world.clock() + 3600):
                    if frozen:
                        with self.assertRaisesRegex(flow.Failure, 'stalled: both branch executors bound'):
                            f.a09_paired_executors('P')
                        self.assertLessEqual(world.clock(), qualify.STALL_SECONDS + 5)
                    else:
                        self.assertEqual([r['id'] for r in f.a09_paired_executors('P')], ['s', 'l'])
                        self.assertGreaterEqual(world.clock(), 720)
                self.assertEqual(gated, [] if frozen else [dict(plain=True, inspect=True)])

    def test_a_holder_that_finished_before_deletion_is_not_a_lost_job(self):
        for always_unknown in (False, True):
            with self.subTest(always_unknown=always_unknown):
                lost, observed = self.trial(finish_after=0, always_unknown=always_unknown)
                self.assertFalse(observed['holderRunningAtDeletion'])
                self.assertFalse(observed['passed'])


class FailureRetentionTests(unittest.TestCase):
    def test_a_failed_procedure_keeps_the_manager_log(self):
        world = World()
        with tempfile.TemporaryDirectory() as directory:
            f = flow.Flow(target(), directory, ('A08',), world, world.sleep)
            f.diagnose = lambda: dict(conditions={})
            f.retain_failure('A08')
            pod = world.manager_pod()['metadata']
            kept = pathlib.Path(directory) / f"A08-manager-{pod['uid']}.log"
            self.assertEqual(kept.read_text(), f"log of {pod['name']}\n")
            self.assertFalse((pathlib.Path(directory) / f"A08-manager-{pod['uid']}-previous.log").exists())
            self.assertIn('diagnosis', [e['step'] for e in f.events])

    def test_a_restarted_manager_keeps_its_previous_log_and_exit(self):
        world = World()
        world.manager['crashed'] = True
        with tempfile.TemporaryDirectory() as directory:
            f = flow.Flow(target(), directory, ('A08',), world, world.sleep)
            f.diagnose = lambda: dict(conditions={})
            f.retain_failure('A08')
            pod = world.manager_pod()['metadata']
            previous = pathlib.Path(directory) / f"A08-manager-{pod['uid']}-previous.log"
            self.assertEqual(previous.read_text(), f"previous log of {pod['name']}\n")
            restarts = [e for e in f.events if e['step'] == 'manager-restarts']
            self.assertEqual(restarts[-1]['managers'][0]['restartCount'], 1)
            self.assertEqual(restarts[-1]['managers'][0]['lastState'], dict(terminated=dict(exitCode=1, reason='Error')))

    def test_a_failed_procedure_keeps_the_dashboard_log(self):
        for restarted in (False, True):
            with self.subTest(restarted=restarted), tempfile.TemporaryDirectory() as directory:
                world = World()
                world.dashboard_pod = dict(metadata=dict(name='tide-dashboard-x', uid='d-uid'),
                                           status=dict(containerStatuses=[dict(name='dashboard', restartCount=int(restarted))]))
                self.retained(world, directory).retain_failure('A08')
                root = pathlib.Path(directory)
                self.assertEqual((root / 'A08-dashboard-d-uid.log').read_text(), 'log of tide-dashboard-x\n')
                previous = root / 'A08-dashboard-d-uid-previous.log'
                self.assertEqual(previous.read_text() if previous.exists() else None, 'previous log of tide-dashboard-x\n' if restarted else None)

    def retained(self, world, directory, procedure='A08'):
        f = flow.Flow(target(), directory, (procedure,), world, world.sleep)
        f.diagnose = lambda: dict(conditions={})
        return f

    def test_a_failed_procedure_keeps_its_objects_with_status(self):
        world = World()
        world.create(dict(metadata=dict(name='flow-a08'), spec={}))
        with tempfile.TemporaryDirectory() as directory:
            self.retained(world, directory).retain_failure('A08')
            objects = json.loads((pathlib.Path(directory) / 'A08-objects.json').read_text())
            self.assertEqual(sorted(objects), ['Job', 'Project', 'Stage', 'Task'])
            self.assertEqual([p['metadata']['name'] for p in objects['Project']], ['flow-a08'])
            self.assertIn('budget', objects['Project'][0]['status'])

    def test_a_failed_worker_job_keeps_every_container_log_of_its_pods(self):
        world = World()
        world.create(dict(metadata=dict(name='flow-a08'), spec={}))
        kept = {}
        for name, failed, restarted in (('tide-stage-outcome-' + 'a' * 40, True, True), ('tide-stage-check-' + 'b' * 40, True, False),
                                        ('tide-stage-task-' + 'c' * 40, False, False), ('tide-clone-other', True, False)):
            uid = world.create_job(dict(jobName=name), 1)
            job = world.jobs[uid]
            job['done'], job['failed'] = not failed, failed
            world.pods[job['pod']]['status']['initContainerStatuses'] = [dict(name='worktree-checkout', restartCount=int(restarted))]
            kept[name] = world.pods[job['pod']]
        with tempfile.TemporaryDirectory() as directory:
            f = self.retained(world, directory)
            f.retain_failure('A08')
            root = pathlib.Path(directory)
            logs = sorted(p.name for p in root.glob('A08-pod-*'))
            outcome, check = kept['tide-stage-outcome-' + 'a' * 40], kept['tide-stage-check-' + 'b' * 40]
            self.assertEqual(logs, sorted([f"A08-pod-{outcome['uid']}.log", f"A08-pod-{outcome['uid']}-previous.log", f"A08-pod-{check['uid']}.log"]))
            self.assertEqual((root / f"A08-pod-{outcome['uid']}.log").read_text(), f"log of {outcome['name']}\n")
            self.assertEqual((root / f"A08-pod-{outcome['uid']}-previous.log").read_text(), f"previous log of {outcome['name']}\n")
            self.assertTrue(all('--all-containers' in c for c in world.commands if 'logs' in c and c[c.index('logs') + 3].endswith('-pod')))
            self.assertEqual(sorted(e['job'] for e in f.events if e['step'] == 'worker-log'),
                             ['tide-stage-check-' + 'b' * 40, 'tide-stage-outcome-' + 'a' * 40])

    def test_an_unreadable_log_or_pod_list_is_recorded_and_the_rest_is_kept(self):
        for case in ('log', 'pods'):
            with self.subTest(case=case), tempfile.TemporaryDirectory() as directory:
                world = World()
                f = self.retained(world, directory)
                if case == 'log':
                    world.logs_refused = True
                else:
                    f.manager_pods = lambda: (_ for _ in ()).throw(flow.qualify.Unavailable('kubectl get: timeout'))
                f.retain_failure('A08')
                self.assertEqual([e['procedure'] for e in f.events if e['step'] == 'preserve-failed'], ['A08'])
                self.assertFalse(list(pathlib.Path(directory).glob('A08-manager-*')))
                self.assertTrue((pathlib.Path(directory) / 'A08-objects.json').exists())

    def test_a_killed_or_stopped_manager_keeps_its_outgoing_log(self):
        for stop, crashed in (('kill_manager', False), ('stop_manager', False), ('kill_manager', True)):
            with self.subTest(stop=stop, crashed=crashed), tempfile.TemporaryDirectory() as directory:
                world = World()
                world.manager['crashed'] = crashed
                pod = world.manager_pod()['metadata']
                getattr(self.retained(world, directory), stop)()
                root = pathlib.Path(directory)
                self.assertEqual((root / f"manager-{pod['uid']}.log").read_text(), f"log of {pod['name']}\n")
                self.assertEqual((root / f"manager-{pod['uid']}-previous.log").exists(), crashed)

    def test_a_driver_defect_keeps_the_failed_procedure_evidence_and_ends_the_run(self):
        world = World()
        with tempfile.TemporaryDirectory() as directory:
            f = self.retained(world, directory)
            f.preflight = f.prepare = lambda: None
            f.switch = lambda *args: {}
            f.ledger['run'] = 'offline'

            def defect():
                raise KeyError('missing field')
            f.a08 = defect
            with self.assertRaises(KeyError):
                f.execute()
            self.assertEqual([e['procedure'] for e in f.events if e['step'] == 'procedure-failed'], ['A08'])
            self.assertTrue((pathlib.Path(directory) / 'A08-objects.json').exists())

    def executed(self, world, directory, procedure):
        f = self.retained(world, directory)
        f.preflight = f.prepare = lambda: None
        f.switch = lambda *args: {}
        f.ledger['run'] = 'offline'
        f.a08 = lambda: procedure(f)
        f.execute()
        return f

    def test_a_recorded_failed_check_keeps_the_evidence_before_the_procedure_moves_on(self):
        """A failed check that is recorded, not raised, keeps the log and objects as they stood at that failure."""
        world = World()
        world.create(dict(metadata=dict(name='flow-a08'), spec={}))
        pod = world.manager_pod()['metadata']

        def procedure(f):
            f.record('A08', 'join-recovers', False, error='timed out: join acceptance')
            f.record('A08', 'accepted-exact', False, reason='join-recovers failed')
            # Later steps retire the Project and replace the manager.
            world.projects.clear()
            f.kill_manager()
        with tempfile.TemporaryDirectory() as directory:
            f = self.executed(world, directory, procedure)
            root = pathlib.Path(directory)
            objects = json.loads((root / 'A08-objects.json').read_text())
            self.assertEqual([p['metadata']['name'] for p in objects['Project']], ['flow-a08'])
            self.assertEqual((root / f"A08-manager-{pod['uid']}.log").read_text(), f"log of {pod['name']}\n")
            self.assertEqual([e['procedure'] for e in f.events if e['step'] == 'diagnosis'], ['A08'], 'kept once, at the first failure')
            self.assertEqual([c['result'] for c in f.checks], ['FAIL', 'FAIL'])
            self.assertNotIn('procedure-failed', [e['step'] for e in f.events])

    def test_unkept_evidence_never_masks_a_recorded_failure(self):
        world = World()
        with tempfile.TemporaryDirectory() as directory:
            f = self.retained(world, directory)
            f.manager_pods = f.snapshot = lambda: (_ for _ in ()).throw(flow.qualify.Unavailable('kubectl get: timeout'))
            self.assertFalse(f.record('A08', 'join-recovers', False))
            self.assertEqual(f.checks[-1]['result'], 'FAIL')
            self.assertEqual(sorted(e['file'] for e in f.events if e['step'] == 'preserve-failed'),
                             ['A08-manager-*.log', 'A08-objects.json'])

    def test_a_passing_check_keeps_nothing(self):
        world = World()
        with tempfile.TemporaryDirectory() as directory:
            f = self.executed(world, directory, lambda f: f.record('A08', 'drain-requested', True))
            self.assertFalse(list(pathlib.Path(directory).glob('A08-*')))


class LoseJobTests(unittest.TestCase):
    def test_the_job_goes_first_then_its_pods_die_without_grace(self):
        f = flow.Flow(target(), scratch(self), ('A09',), World())
        pods = [dict(metadata=dict(name='j-1', uid='pod', ownerReferences=[dict(uid='J')])),
                dict(metadata=dict(name='other', uid='o', ownerReferences=[dict(uid='K')]))]
        f.snapshot = lambda: dict(Job=[dict(metadata=dict(name='j', uid='J'))], Pod=pods)
        deleted = []
        f.delete_raw = lambda path, uid, grace=None: deleted.append((path.rsplit('/', 2)[-2], uid, grace))
        f.wait = lambda label, check, seconds=0: True
        f.lose_job('J')
        self.assertEqual(deleted, [('jobs', 'J', None), ('pods', 'pod', 0)])


class A10Tests(unittest.TestCase):
    def flow(self, fault=None):
        world = Restarts(fault)
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        f = flow.Flow(target(), directory.name, ('A10',), world, world.sleep)
        f.run_id = 'offline'
        return f, world

    def results(self, f):
        return {row['check']: row['result'] for row in f.verdict()}

    def test_every_boundary_settles_once_as_known(self):
        f, world = self.flow()
        with f.processes.scope(world.clock() + 7200):
            f.a10()
        self.assertEqual(set(self.results(f).values()), {'PASS'}, [c for c in f.checks if c['result'] != 'PASS'])
        observed = {c['check']: c['observed'] for c in f.checks}
        self.assertEqual(observed['reservation-interrupted']['hit']['duringOutage'], 'reserved')
        self.assertEqual(observed['bind-interrupted']['duringOutage'], 'bound')
        self.assertEqual(observed['completion-before-settlement']['outageBoundary'], 'bound')
        self.assertEqual(observed['ttl-before-observation']['final']['state'], 'Completed')
        # Each outage killed or stopped a manager without a grace period.
        self.assertTrue(all('/pods/' in p or '/jobs/' in p for p in world.deleted))
        # Every held executor ran until the driver released it, never to the fixture's bound.
        held = [j for j in world.created if j['hold']]
        self.assertEqual([j['ended'] for j in held], ['released', 'released'])
        # The outage executor is released only once no manager runs, so its end is unobserved.
        opened = [(at, managed) for at, name, released, managed in world.gate_log if name == 'inspect.executor' and released]
        self.assertEqual([managed for _, managed in opened], [True, False])
        self.assertLess(held[1]['start'], opened[1][0])
        # The outage planner waits on its closed seat, which opens only once no manager runs.
        seat = [(released, managed) for _, name, released, managed in world.gate_log if name == 'planner.seat']
        self.assertEqual(seat, [(False, True), (True, False), (True, True)])

    def test_each_defect_fails_its_own_check(self):
        for fault, failed in {
                'skip-reserved': {'reservation-interrupted'},
                'late-kill': {'reservation-interrupted'},
                'unknown-ttl': {'ttl-before-observation', 'exact-settlement'},
                'restart-container': {'bind-interrupted'},
                'double-job': {'single-dispatch'},
                'wrong-cost': {'exact-settlement'}}.items():
            with self.subTest(fault=fault):
                f, world = self.flow(fault)
                with f.processes.scope(world.clock() + 7200):
                    f.a10()
                results = self.results(f)
                self.assertEqual({k for k, v in results.items() if v != 'PASS'} & failed, failed, results)
                for name in failed:
                    self.assertTrue([c for c in f.checks if c['check'] == name], 'a failed check must still be recorded')


class SettledTests(unittest.TestCase):
    """A final outcome is reported once it has been quiet and unchanged past a requeue; a pass is never earlier."""

    def settle(self, fault=None, accepted=True, patch=lambda f: None):
        world = World(fault)
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        f = flow.Flow(target(), directory.name, ('A10',), world, world.sleep)
        f.run_id = 'offline'
        f.gates(inspect=True)
        f.apply_project('p', 'PARALLEL_DEPTH_FIRST', ('first',))
        patch(f)
        quiet_at = []

        def observe(s):
            if not quiet_at and flow.quiet(s, world.projects['p']['metadata']['uid']):
                quiet_at.append(world.clock())
        f.observers.append(observe)
        with f.processes.scope(world.clock() + 7200):
            passed, observed = f.settled('p', unknown=0, accepted=accepted)
        return passed, observed, world.clock() - quiet_at[0]

    def test_a_final_wrong_outcome_fails_after_one_quiet_window(self):
        for accepted in (True, False):
            with self.subTest(accepted=accepted):
                passed, observed, after = self.settle('wrong-cost', accepted)
                self.assertFalse(passed)
                self.assertIn('receipts do not sum to the Project charge', observed['problems'])
                self.assertTrue(observed['final'])
                self.assertGreaterEqual(after, flow.QUIET_SECONDS)
                self.assertLess(after, flow.QUIET_SECONDS + 15, 'a final outcome must not wait out the step')

    def test_an_exact_outcome_passes_as_early_as_before(self):
        passed, observed, after = self.settle()
        self.assertTrue(passed, observed)
        self.assertLess(after, 10)
        passed, observed, after = self.settle(accepted=False)
        self.assertTrue(passed, observed)
        self.assertGreaterEqual(after, flow.QUIET_SECONDS, 'an unaccepted Project still needs its full quiet window')

    def test_exact_accounting_awaiting_acceptance_is_not_final(self):
        """A slow outcome dispatch leaves an exact Project quiet and unaccepted; acceptance can still come."""
        def late(f):
            real, world = f.snapshot, f.processes

            def delayed():
                value = real()
                if world.clock() < 400:
                    for project in value['Project']:
                        project['status']['conditions'] = [c for c in project['status'].get('conditions', []) if c.get('type') != 'StageReady']
                return value
            f.snapshot = delayed
        passed, observed, after = self.settle(patch=late)
        self.assertTrue(passed, observed)
        self.assertNotIn('final', observed)

    def test_an_unobservable_read_never_counts_as_stable(self):
        def intermittent(read):
            def patch(f):
                real, count = getattr(f, read), []

                def flaky(name, uid):
                    count.append(1)
                    return (None, 'refused') if len(count) % 5 == 0 else real(name, uid)
                setattr(f, read, flaky)
            return patch

        def changing(read):
            def patch(f):
                count = []

                def refused(name, uid):
                    count.append(1)
                    return None, 'refused ' + str(len(count) % 2)
                setattr(f, read, refused)
            return patch

        def unavailable(f):
            real, count = f.snapshot, []

            def flaky():
                count.append(1)
                if len(count) % 5 == 0:
                    raise flow.Unavailable('apiserver')
                return real()
            f.snapshot = flaky
        for name, patch in {'intermittent budget': intermittent('budget'), 'intermittent history': intermittent('history'),
                            'changing budget cause': changing('budget'), 'changing history cause': changing('history'),
                            'intermittent snapshot': unavailable}.items():
            with self.subTest(case=name):
                passed, observed, after = self.settle('wrong-cost', patch=patch)
                self.assertFalse(passed)
                self.assertNotIn('final', observed)
                self.assertGreater(after, qualify.STEP_SECONDS - 200, 'an unobservable outcome waits out its step')

    def test_a_persistently_unobservable_read_fails_after_its_own_window(self):
        """Live flow-5714a11b: both dashboard reads failed alike from the first quiet poll of an accepted Project and the wait ran 600 s."""
        for fault in (None, 'wrong-cost'):
            for read in ('budget', 'history'):
                with self.subTest(fault=fault, read=read):
                    passed, observed, after = self.settle(fault, patch=lambda f, read=read: setattr(f, read, lambda name, uid: (None, 'refused')))
                    self.assertFalse(passed)
                    self.assertTrue(observed['final'])
                    self.assertEqual(observed[read + 'Error'], 'refused')
                    self.assertGreaterEqual(after, flow.UNOBSERVABLE_SECONDS)
                    self.assertLess(after, flow.UNOBSERVABLE_SECONDS + 15, 'a persistent cause must not wait out the step')
        self.assertGreater(flow.UNOBSERVABLE_SECONDS, 2 * flow.QUIET_SECONDS, 'a transient dashboard outage must have room to recover')

    def test_an_unobservable_read_that_recovers_inside_its_window_still_passes(self):
        def recovering(f):
            real, world, first = f.budget, f.processes, []

            def budget(name, uid):
                first.append(first[0] if first else world.clock())
                return (None, 'refused') if world.clock() - first[0] < flow.UNOBSERVABLE_SECONDS - 20 else real(name, uid)
            f.budget = budget
        passed, observed, after = self.settle(patch=recovering)
        self.assertTrue(passed, observed)
        self.assertNotIn('final', observed)
        self.assertGreaterEqual(after, flow.UNOBSERVABLE_SECONDS - 20)

    def test_an_unaccepted_project_with_an_unobservable_read_is_never_final(self):
        """Acceptance can still come, and with it a different accounting tree for the dashboard to read."""
        def unaccepted(f):
            real = f.snapshot

            def snapshot():
                value = real()
                for project in value['Project']:
                    project['status']['conditions'] = [c for c in project['status'].get('conditions', []) if c.get('type') != 'StageReady']
                return value
            f.snapshot = snapshot
            f.budget = lambda name, uid: (None, 'refused')
        passed, observed, after = self.settle(patch=unaccepted)
        self.assertFalse(passed)
        self.assertNotIn('final', observed)
        self.assertGreater(after, qualify.STEP_SECONDS - 200)

    def test_an_unobservable_dashboard_read_names_its_cause(self):
        refusal = 'Error from server (ServiceUnavailable): project accounting recheck failed'
        passed, observed, _ = self.settle(patch=lambda f: setattr(f.processes, 'dashboard_refusal', refusal))
        self.assertFalse(passed)
        self.assertEqual((observed['budgetError'], observed['historyError']), (refusal, refusal))
        self.assertIn('dashboard budget unobservable', observed['problems'])
        self.assertIn('retained dispatch history unobservable', observed['problems'])
        passed, observed, _ = self.settle()
        self.assertTrue(passed)
        self.assertNotIn('budgetError', observed)
        self.assertNotIn('historyError', observed)

    def test_history_without_the_archive_names_the_coverage(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        coverage = 'Current Jobs and Pods only. Retained settlement history is unavailable.'
        for inventory, expected in ((dict(projectUid='P', coverage=coverage, dispatches=[]), (None, coverage)),
                                    (dict(projectUid='other', coverage='', dispatches=[]), (None, 'dispatch inventory names another Project')),
                                    (dict(projectUid='P', coverage='Current Jobs and Pods plus settled Jobs', dispatches=[1]), ([1], None))):
            with self.subTest(expected=expected):
                f.dashboard = lambda route, inventory=inventory: (inventory, None)
                self.assertEqual(f.history('p', 'P'), expected)


class PlanDigestTests(unittest.TestCase):
    def go(self, calls, digest=b'a' * 64):
        class Go(qualify.Runner):
            def call(self, args, seconds=30, input_bytes=None, limit=64 * 1024**2, allow_nonzero=False):
                calls.append((args, input_bytes))
                if args[0] != 'go':
                    return digest + b'\n'
                pathlib.Path(args[args.index('-o') + 1]).write_bytes(b'')
                return b''
        return Go()

    def test_the_helper_is_built_once_and_each_digest_is_one_process(self):
        calls = []
        with tempfile.TemporaryDirectory() as directory:
            binary = str(pathlib.Path(directory) / 'plandigest')
            flow.build_plan_digest(binary, self.go(calls))
            f = flow.Flow(target(), directory, ('A08',), self.go(calls))
            digests = [f.plan_digest(dict(request=n)) for n in range(3)]
            (build,), runs = [c for c, _ in calls if c[0] == 'go'], calls[1:]
            self.assertEqual(build, ['go', '-C', str(flow.REPO), 'build', '-o', binary, './scripts/stage-qualification-flow/plandigest'])
            self.assertEqual([args for args, _ in runs], [[binary]] * 3)
            self.assertEqual([json.loads(data) for _, data in runs], [dict(request=n) for n in range(3)])
            self.assertEqual(digests, ['a' * 64] * 3)

    def test_a_prebuilt_helper_is_run_where_it_is_and_nothing_is_built(self):
        """sweep-4fb644c0 A08 failed when a cold go build under its run deadline lost to three installs."""
        calls = []
        with tempfile.TemporaryDirectory() as directory, tempfile.TemporaryDirectory() as shared_bin:
            prebuilt = pathlib.Path(shared_bin) / 'plandigest'
            prebuilt.write_bytes(b'')
            f = flow.Flow(target(), directory, ('A08',), self.go(calls, b'b' * 64), plan_digest=prebuilt)
            self.assertEqual(f.plan_digest({}), 'b' * 64)
            self.assertEqual(calls, [([str(prebuilt)], b'{}')])

    def test_main_refuses_a_prebuilt_helper_that_is_not_an_absolute_file(self):
        with self.assertRaisesRegex(flow.Failure, '--plan-digest must name an existing absolute file'):
            flow.main(['execute', '--plan-digest', 'relative/plandigest'])

    def test_a_digest_needs_the_built_helper(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        with self.assertRaisesRegex(flow.Failure, 'not built'):
            f.plan_digest({})


class Stop(Exception):
    pass


class A08DrainHoldTests(unittest.TestCase):
    """The revision 1 executor is held until Draining is observed, and released however that wait ends."""

    def drain(self, state):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        f.run_id = 'offline'
        pod = dict(metadata=dict(uid='pod', ownerReferences=[dict(uid='J')]),
                   status=dict(phase='Running', containerStatuses=[dict(containerID='c', state=dict(running=dict(startedAt='t')))]))
        live = dict(Job=[dict(metadata=dict(uid='J', name='j'))], Pod=[pod], Stage=[], Task=[])
        scope = dict(metadata=dict(name='left', uid='L'), spec=dict(rescope=dict(requestID='a08-drain-offline', mode='drain')),
                     status=dict(rescope=dict(state=state)))
        work = dict(podUID='pod', containerID='c', id='e', jobUID='J')
        order = []
        f.running_executor = lambda name, uid, revision: (live, scope, dict(metadata=dict(uid='T')), work)
        f.rescope = lambda *args, **kwargs: dict(preview=dict(exit=0, output='affects'), force=dict(exit=0, output=''))
        f.left = lambda s, uid: scope

        def snapshot():
            order.append('read')
            return live
        f.snapshot = snapshot
        f.wait = lambda label, check, seconds=0: check() or (_ for _ in ()).throw(flow.Failure('timed out: ' + label))
        f.gates = lambda **states: order.append(states)

        def stop(*args):
            raise Stop()
        f.rescope_state = stop
        with self.assertRaises(Stop):
            f.a08_branch('flow-a08', 'P', lambda n: {}, dict(e=dict(jobs={'J'})))
        return order, {c['check']: c['result'] for c in f.checks}

    def test_the_drained_executor_is_released_once_draining_is_seen(self):
        order, results = self.drain('Draining')
        self.assertEqual(results['drain-keeps-inflight'], 'PASS')
        self.assertEqual(order[-1], dict(inspect=True))
        self.assertEqual(order.count(dict(inspect=True)), 1)
        self.assertGreater(order.index(dict(inspect=True)), order.index('read'))

    def test_the_first_executor_is_held_from_before_its_project_exists(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        order = []
        f.gates = lambda **states: order.append(states)

        def project(*args):
            order.append('project')
            raise Stop()
        f.pending_project = project
        with self.assertRaises(Stop):
            f.a08()
        self.assertEqual(order, [dict(inspect=False, culled=False, plain=True), 'project'])

    def test_a_drain_that_is_never_seen_still_releases_the_executor(self):
        order, results = self.drain('Pending')
        self.assertEqual(results['drain-keeps-inflight'], 'FAIL')
        self.assertEqual(order[-1], dict(inspect=True))


class A08JoinTests(unittest.TestCase):
    """The join re-pins both branches as accepted, so the driver observes both acceptances before authoring it."""

    def snapshot(self, left_accepted, right_accepted=True, below=()):
        project = ref('Project', 'flow-a08', 'p')

        def stage(key, uid, parent, revision, accepted=False):
            ready = dict(type='Ready', status='True', reason='StageAccepted') if accepted else dict(type='Ready', status='False', reason='StageAcceptancePending')
            return dict(kind='Stage', metadata=dict(name='stage-' + key, uid=uid, generation=1),
                        spec=dict(projectRef=project, parentRef=parent, parentAdmission=dict(childKey=key), plan=dict(revision=revision)),
                        status=dict(admittedRevision=dict(key=dict(revision=revision, planDigest='d' * 64)), conditions=[ready]))
        root = ref('Stage', 'stage-root', 'root')
        stages = [stage('root', 'root', project, 1), stage('shallow', 'left', root, 3, left_accepted), stage('deep', 'right', root, 1, right_accepted),
                  stage('join', 'join', root, 1)]
        # Each (kind, parent UID, revision, condition) adds one member: a Task, or a nested Stage at that parent revision.
        tasks = []
        for n, (kind, parent, revision, condition) in enumerate(below):
            if kind == 'Stage':
                child = stage('nested-' + str(n), 'nested-' + str(n), ref('Stage', 'stage-' + parent, parent), 1)
                child['spec']['parentAdmission']['revision'] = revision
                child['status']['conditions'].append(condition)
                stages.append(child)
            else:
                tasks.append(dict(kind='Task', metadata=dict(name='task-' + str(n), uid='task-' + str(n)),
                                  spec=dict(projectRef=project, stageRef=dict(uid=parent, revision=revision)), status=dict(conditions=[condition])))
        return dict(Project=[dict(kind='Project', metadata=dict(name='flow-a08', uid='p'), spec={}, status=dict(budget={}))],
                    Stage=stages, Task=tasks, Job=[], Pod=[])

    def join(self, left_accepted, right_accepted=True, below=()):
        world = World()
        f = flow.Flow(target(), scratch(self), ('A08',), world, world.sleep)
        f.diagnose = lambda: dict(conditions={})
        f.retain_failure = lambda procedure: None
        snapshot = self.snapshot(left_accepted, right_accepted, below)
        f.snapshot = lambda: snapshot
        authored = []

        def publish(*args, **kwargs):
            authored.append(args)
            raise flow.Failure('stopped at authoring')
        f.publish = publish
        f.a08_join('flow-a08', 'p', next(s for s in snapshot['Stage'] if s['metadata']['uid'] == 'left'), {})
        return f, authored, next(c for c in f.checks if c['check'] == 'join-recovers')

    def test_an_unaccepted_left_branch_fails_the_join_before_its_replacement_is_authored(self):
        f, authored, check = self.join(False)
        self.assertEqual(authored, [])
        self.assertEqual(check['result'], 'FAIL')
        self.assertEqual(check['observed']['error'], 'timed out: left branch acceptance')

    def test_an_accepted_left_branch_is_pinned_at_its_accepted_revision(self):
        # The culled revision 2 executor stays TaskExecutorUnknown; a superseded revision never stops a wait.
        f, authored, check = self.join(True, below=[('Task', 'left', 2, held('StageReady', 'TaskExecutorUnknown', 'culled'))])
        self.assertEqual(len(authored), 1)
        self.assertEqual(check['observed']['error'], 'stopped at authoring')
        self.assertEqual([(p['target']['uid'], p['revision']) for p in check['observed']['pins']], [('right', 1), ('left', 3)])


    def test_a_terminal_result_fails_each_acceptance_wait_at_once(self):
        """Live flow-41: the right branch Task showed TaskIntegrationRecheckExhausted at 05:40:49 and the wait ran its 600 s."""
        for kind, condition, reason in (('Task', 'StageCheckReady', 'TaskIntegrationRecheckExhausted'), ('Task', 'Waiting', 'VerificationLoopExhausted'),
                                        ('Task', 'StageReady', 'TaskExecutorUnknown'), ('Task', 'StageReady', 'TaskCheckUnknown'),
                                        ('Stage', 'Ready', 'StagePlannerUnknown'), ('Stage', 'Ready', 'StageOutcomeUnknown')):
            shown = held(condition, reason, 'shown ' + reason)
            with self.subTest(branch='right', reason=reason):
                f, authored, check = self.join(True, False, [(kind, 'right', 1, shown)])
                results = {c['check']: c for c in f.checks}
                self.assertEqual(f.processes.now, 0)
                self.assertEqual(authored, [])
                self.assertEqual(results['sibling-unaffected']['result'], 'FAIL')
                self.assertEqual(results['sibling-unaffected']['observed']['terminal'],
                                 dict(object=kind + '/' + ('task-0' if kind == 'Task' else 'stage-nested-0'), type=condition, status='False',
                                      reason=reason, message='shown ' + reason, lastTransitionTime=''))
                self.assertEqual((check['result'], results['accepted-exact']['result']), ('FAIL', 'FAIL'))
            with self.subTest(branch='left', reason=reason):
                f, authored, check = self.join(False, below=[(kind, 'left', 3, shown)])
                self.assertEqual(f.processes.now, 0)
                self.assertEqual(authored, [])
                self.assertEqual((check['result'], check['observed']['terminal']['reason']), ('FAIL', reason))
                self.assertNotIn('timed out', check['observed']['error'])
        # A member of a superseded revision keeps its last condition and never stops the wait.
        f, authored, check = self.join(False, below=[('Stage', 'left', 2, held('Ready', 'StageOutcomeUnknown', 'old'))])
        self.assertEqual(check['observed']['error'], 'timed out: left branch acceptance')


    def test_a_failed_or_exhausted_outcome_at_the_current_generation_is_terminal(self):
        """Live flow-17aeee1b: the join's outcome Job failed, its Stage showed StageOutcomeFailed, and the wait ran its 600 s.

        A failed outcome never redispatches and an exhausted repair loop never repairs again,
        so either decides the wait once observed at the Stage's current generation.
        """
        for reason in ('StageOutcomeFailed', 'StageRepairExhausted'):
            current = dict(held('Ready', reason, 'shown ' + reason), observedGeneration=1)
            with self.subTest(reason=reason):
                f, authored, check = self.join(False, below=[('Stage', 'left', 3, current)])
                self.assertEqual(f.processes.now, 0)
                self.assertEqual(authored, [])
                self.assertEqual((check['result'], check['observed']['terminal']['reason']), ('FAIL', reason))
            with self.subTest(reason=reason, generation='earlier'):
                # A rescope moves the generation; an earlier generation's result no longer decides the wait.
                f, authored, check = self.join(False, below=[('Stage', 'left', 3, dict(current, observedGeneration=0))])
                self.assertEqual(check['observed']['error'], 'timed out: left branch acceptance')


class FixtureLayerTests(unittest.TestCase):
    def test_the_flow_layer_serves_inference_beside_the_reviewed_endpoint(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        config = next(v for v in f.support_resources() if v['kind'] == 'ConfigMap')
        self.assertEqual(config['data']['flow_server.py'], (flow.HERE / 'flow_server.py').read_text())
        self.assertEqual(config['data']['fault_server.py'], (flow.HERE.parent / 'stage-qualification-failure/fault_server.py').read_text())
        inference = next(v for v in f.support_resources() if v['kind'] == 'Deployment' and v['metadata']['name'] == 'inference')
        self.assertEqual(inference['spec']['template']['spec']['containers'][0]['command'], ['python', '/script/flow_server.py'])

    def test_gates_release_and_close_each_named_executor_hold(self):
        world = World()
        f = flow.Flow(target(), scratch(self), ('A08',), world, world.sleep)
        f.gates(inspect=True, plain=False)
        f.gates(inspect=False, culled=False)
        self.assertEqual([(name, released) for _, name, released, _ in world.gate_log],
                         [('inspect.executor', True), ('plain.executor', False), ('inspect.executor', False), ('culled.executor', False)])
        self.assertEqual([e['step'] for e in f.events if e['step'] == 'fixture-gate'], ['fixture-gate'] * 4)


class A08AcceptanceTests(unittest.TestCase):
    def test_acceptance_is_not_awaited_once_the_join_cannot_recover(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        f.settled = lambda *args, **kwargs: self.fail('an unrecoverable join cannot be accepted, so nothing is awaited')
        f.a08_accept('flow-a08', recovered=False)
        (check,) = f.checks
        self.assertEqual((check['check'], check['result']), ('accepted-exact', 'FAIL'))
        self.assertIn('join-recovers', check['observed']['reason'])

    def test_a_recovered_join_awaits_exact_acceptance(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        calls = []
        f.settled = lambda name, unknown: calls.append((name, unknown)) or (True, dict(accepted=True))
        f.a08_accept('flow-a08', recovered=True)
        self.assertEqual(calls, [('flow-a08', 1)])
        self.assertEqual(f.checks[-1]['result'], 'PASS')


def receipt(**fields):
    value = dict(id='x', state='Running', attempt=1, jobName='x')
    value.update(fields)
    return value


def snapshot(stages=(), tasks=(), project=None, jobs=(), pods=()):
    return dict(Project=[project] if project else [], Stage=list(stages), Task=list(tasks), Job=list(jobs), Pod=list(pods))


def stage(name, status=None, conditions=(), parent=None, key='root', uid=None, **spec):
    owner = ref('Project', 'p', 'P') if parent is None else ref('Stage', parent, parent + '-uid')
    return dict(kind='Stage', metadata=dict(name=name, uid=uid or name + '-uid'),
                spec=dict(projectRef=ref('Project', 'p', 'P'), parentRef=owner, parentAdmission=dict(childKey=key), **spec),
                status=dict(status or {}, conditions=list(conditions)))


def task(name, status=None, conditions=(), stage_uid='root-uid', revision=1):
    return dict(kind='Task', metadata=dict(name=name, uid=name + '-uid'),
                spec=dict(projectRef=ref('Project', 'p', 'P'), stageRef=dict(uid=stage_uid, revision=revision)),
                status=dict(status or {}, conditions=list(conditions)))


def held(kind, reason, message):
    return dict(type=kind, status='False', reason=reason, message=message)


class JudgmentTests(unittest.TestCase):
    def test_boundary_names_each_durable_write(self):
        cases = [({}, 'intent'), (dict(reservation=dict(cents=10)), 'reserved'),
                 (dict(reservation=dict(cents=10), dispatchStartedAt='t'), 'dispatching'),
                 (dict(reservation=dict(cents=10), dispatchStartedAt='t', jobUID='j'), 'bound'),
                 (dict(jobUID='j', state='Completed'), 'terminal-unsettled'),
                 (dict(jobUID='j', state='Unknown', settled=True, settledCostCents=10), 'settled')]
        for fields, expected in cases:
            with self.subTest(expected=expected):
                rows = flow.receipts(snapshot([stage('root', dict(plannerExecution=receipt(**fields)))]), 'P')
                self.assertEqual(flow.boundary(rows[0]), expected)

    def test_contention_requires_exact_hold_and_another_occupant(self):
        busy = task('a', dict(stageExecution=receipt(state='Running', jobUID='j')))
        hold = task('b', conditions=[held('StageDispatchReady', 'StageDispatchHeld', 'ancestor Stage root executor concurrency is full')])
        self.assertEqual([h['role'] for h in flow.contended(snapshot([stage('root')], [busy, hold]), 'P', 'root')], ['executor'])
        for name, tasks in {
                'no occupant': [hold],
                'self occupied': [task('b', dict(stageExecution=receipt(state='Running')), hold['status']['conditions'])],
                'other ancestor': [busy, task('b', conditions=[held('StageDispatchReady', 'StageDispatchHeld', 'ancestor Stage other executor concurrency is full')])],
                'other reason': [busy, task('b', conditions=[held('StageDispatchReady', 'StageDispatchBlocked', 'ancestor Stage root executor concurrency is full')])],
                'settled occupant': [task('a', dict(stageExecution=receipt(state='Completed', settled=True, settledCostCents=1))), hold]}.items():
            with self.subTest(case=name):
                self.assertEqual(flow.contended(snapshot([stage('root')], tasks), 'P', 'root'), [])

    def test_shared_verifier_limit_counts_checks_and_outcomes(self):
        outcome = stage('child', dict(verificationExecution=receipt(state='Running')), parent='root', key='child')
        hold = task('b', conditions=[held('StageCheckReady', 'StageCheckHeld', flow.verifier_full('root'))])
        found = flow.contended(snapshot([stage('root'), outcome], [hold]), 'P', 'root')
        self.assertEqual([(h['role'], h['occupiedBy']) for h in found], [('taskcheck', ['Stage/child'])])
        planner = stage('child', dict(plannerExecution=receipt(state='Requested')), parent='root', key='child')
        waiting = stage('other', conditions=[held('PlannerIntentReady', 'PlannerIntentHeld', flow.PLANNER_FULL)], parent='root', key='other')
        self.assertEqual([h['role'] for h in flow.contended(snapshot([stage('root'), planner, waiting]), 'P', 'root')], ['planner'])
        # A terminal unsettled executor still occupies its slot; a terminal planner does not.
        counts = flow.occupancy(snapshot([stage('root', dict(plannerExecution=receipt(state='Completed')))],
                                         [task('a', dict(stageExecution=receipt(state='Unknown')))]), 'P')
        self.assertEqual((counts['planner'], counts['executor']), ([], ['Task/a']))

    def test_an_outcome_held_by_its_own_descendants_is_not_contention(self):
        """A stages-mode parent's outcome reaches the verifier limit while its own child verifies; only a sibling contends."""
        hold = [held('OutcomeIntentReady', 'OutcomeIntentHeld', flow.verifier_full('root'))]
        branch = stage('deep', conditions=hold, parent='root', key='deep')
        leaf = stage('leaf', dict(verificationExecution=receipt(state='Running')), parent='deep', key='leaf')
        own = task('t', dict(stageCheckExecution=receipt(state='Running')), stage_uid='leaf-uid')
        self.assertEqual(flow.contended(snapshot([stage('root'), branch, leaf]), 'P', 'root'), [])
        self.assertEqual(flow.contended(snapshot([stage('root'), branch, stage('leaf', parent='deep', key='leaf')], [own]), 'P', 'root'), [])
        sibling = task('a', dict(stageCheckExecution=receipt(state='Running')), stage_uid='shallow-uid')
        found = flow.contended(snapshot([stage('root'), branch, leaf, stage('shallow', parent='root', key='shallow')], [sibling]), 'P', 'root')
        self.assertEqual([(h['role'], h['owner'], h['occupiedBy']) for h in found], [('outcome', 'Stage/deep', ['Task/a'])])

    def exact(self, **change):
        rows = [stage('root', dict(plannerExecution=receipt(id='p', jobUID='p-job', state='Completed', settled=True, settledCostCents=1,
                                                            reservation=dict(cents=10)))),
                ]
        tasks = [task('a', dict(stageExecution=receipt(id='e', state='Unknown', settled=True, settledCostCents=10, reservation=dict(cents=10))))]
        project = dict(kind='Project', metadata=dict(name='p', uid='P'), status=dict(budget=dict(costSpentCents=11, unknownCostDispatches=1)))
        budget = dict(reservedCents=0, reservationCount=0, recordedCents=11, attribution=dict(roles=dict(planner=1, executor=10), unattributedCents=0))
        s = snapshot(rows, tasks, project)
        missing = change.pop('nobudget', False)
        history = change.pop('history', [dict(uid='p-job', archived=True, state='Completed', settledCents=1)])
        for path, value in change.items():
            holder, key = {'spent': (project['status']['budget'], 'costSpentCents'), 'unknown': (project['status']['budget'], 'unknownCostDispatches'),
                           'pending': (project['status']['budget'], 'pendingUsage'), 'reserved': (budget, 'reservedCents'),
                           'count': (budget, 'reservationCount'), 'recorded': (budget, 'recordedCents'),
                           'unattributed': (budget['attribution'], 'unattributedCents'), 'roles': (budget['attribution'], 'roles'),
                           'cents': (tasks[0]['status']['stageExecution'], 'settledCostCents'),
                           'settled': (tasks[0]['status']['stageExecution'], 'settled'),
                           'id': (tasks[0]['status']['stageExecution'], 'id')}[path]
            holder[key] = value
        return flow.settlement(s, project, None if missing else budget, 1, history)

    def test_settlement_is_exact_and_names_every_difference(self):
        passed, observed = self.exact()
        self.assertTrue(passed, observed['problems'])
        for change in (dict(spent=12), dict(unknown=0), dict(pending=dict(sourceKind='Task')), dict(reserved=10), dict(count=1),
                       dict(recorded=10), dict(unattributed=1), dict(roles=dict(planner=1)), dict(cents=9, spent=10, recorded=10,
                       roles=dict(planner=1, executor=9)), dict(settled=False), dict(id='p'), dict(nobudget=True)):
            with self.subTest(change=change):
                passed, observed = self.exact(**change)
                self.assertFalse(passed)
                self.assertTrue(observed['problems'])

    def test_settlement_counts_each_archived_receipt_once(self):
        """A replaced attempt's receipt leaves its live slot; its retained archive row still covers its charge."""
        replaced = dict(uid='old-job', archived=True, state='Completed', settledCents=2)
        live = dict(uid='p-job', archived=True, state='Completed', settledCents=1)
        covered = dict(spent=13, recorded=13, roles=dict(planner=3, executor=10))
        passed, observed = self.exact(history=[live, replaced], **covered)
        self.assertTrue(passed, observed['problems'])
        self.assertEqual((observed['settledCents'], observed['archivedReceipts']), (13, 1))
        for name, history in {'not retained': [live], 'history unobservable': None}.items():
            with self.subTest(case=name):
                passed, observed = self.exact(history=history, **covered)
                self.assertFalse(passed)
                self.assertTrue(observed['problems'])
        unknown = dict(replaced, state='Unknown')
        passed, observed = self.exact(history=[live, unknown], **covered)
        self.assertIn('unknown classification differs', observed['problems'])
        # A row for a Job that still exists carries the Job's state, as the dashboard reports it (flow-40).
        for state in ('Succeeded', 'Failed'):
            present = dict(replaced, archived=False, state=state)
            passed, observed = self.exact(history=[dict(live, archived=False, state='Succeeded'), present], **covered)
            self.assertTrue(passed, f'a replaced attempt whose {state} Job still exists is a retained receipt too: {observed["problems"]}')
        passed, observed = self.exact(history=[dict(live, archived=False), dict(replaced, archived=False, state='Running')], **covered)
        self.assertFalse(passed, 'a settled receipt on a running Job has not stopped')
        passed, observed = self.exact(history=[dict(present, settledCents=None, state='Running')], **covered)
        self.assertFalse(passed, 'an unsettled Job is not a receipt')

    def test_join_hold_needs_the_stale_pin_and_no_dispatch(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        pin = [dict(target=ref('Stage', 'left', 'left-uid'), revision=1, evidence='accepted')]
        join = stage('join', key='join', parent='root', executionDependencies=pin)
        waiting = task('j', conditions=[held('StageDispatchReady', 'PrerequisiteRevisionChanged', 'Stage left is changing revision')],
                       stage_uid='join-uid')
        root = stage('root')
        self.assertTrue(f.join_hold(snapshot([root, join], [waiting]), 'P', 'left-uid', 1)['passed'])
        repinned = copy.deepcopy(join)
        repinned['spec']['executionDependencies'][0]['revision'] = 2
        started = copy.deepcopy(waiting)
        started['status']['stageExecution'] = receipt(dispatchStartedAt='t')
        ready = task('j', conditions=[dict(type='StageDispatchReady', status='True', reason='StageExecutionObserved')], stage_uid='join-uid')
        for name, value in {'re-pinned': snapshot([root, repinned], [waiting]), 'dispatched': snapshot([root, join], [started]),
                            'not held': snapshot([root, join], [ready])}.items():
            with self.subTest(case=name):
                self.assertFalse(f.join_hold(value, 'P', 'left-uid', 1)['passed'])

    def test_limit_observer_records_every_violation(self):
        f = flow.Flow(target(), scratch(self), ('A09',), World())
        state = dict(snapshots=0, max={}, violations=[], holds={})
        observe = f.watch_limits('P', dict(executor=1), state)
        two = [task(n, dict(stageExecution=receipt(id=n, state='Running'))) for n in 'ab']
        observe(snapshot([stage('root')], two[:1]))
        self.assertEqual((state['max'], state['violations']), ({'executor': 1}, []))
        observe(snapshot([stage('root')], two))
        self.assertEqual(state['max'], {'executor': 2})
        self.assertEqual(len(state['violations']), 1)


class Repository(World):
    """The fixture remote: a real seed repository whose fetches are recorded and applied."""

    def __init__(self, seed):
        super().__init__()
        self.seed, self.fetched = seed, []

    def kubectl(self, args, input_bytes):
        if args[0] == 'exec':
            command = args[args.index('--') + 1:]
            if 'bundle' in command and 'create' in command:
                return qualify.Runner().call(['git', '-C', self.seed, 'bundle', 'create', '-', command[-1]])
            self.fetched.append((command[-1], input_bytes))
            with tempfile.NamedTemporaryFile(suffix='.bundle') as bundle:
                bundle.write(input_bytes)
                bundle.flush()
                qualify.Runner().call(['git', '-C', self.seed, 'fetch', '-q', bundle.name, command[-1].split()[-1]])
            return b''
        return super().kubectl(args, input_bytes)


class BaseTests(unittest.TestCase):
    def test_reviewed_replacements_bind_their_project_and_plan_commit(self):
        with tempfile.TemporaryDirectory() as directory:
            seed = pathlib.Path(directory) / 'seed'
            seed.mkdir()
            (seed / 'README.md').write_text('# fixture\n')
            git = ['git', '-C', str(seed), '-c', 'user.name=F', '-c', 'user.email=f@example.invalid', '-c', 'commit.gpgsign=false']
            for args in (['init', '-q', '-b', 'main'], ['add', '.'], ['commit', '-qm', 'seed']):
                qualify.Runner().call(git + args)
            root = pathlib.Path(directory) / 'root'
            root.mkdir()
            world = Repository(str(seed))
            f = flow.Flow(target(), root, ('A08',), world, world.sleep)
            f.run_id = 'offline'
            requests = []
            f.plan_digest = lambda request: requests.append(request) or 'd' * 64
            pending = dict(metadata=dict(name='flow-a08', uid='project-uid'), spec=dict(stageDefaults=dict(planning=dict(enabled=True))))
            base, replacement = f.a08_base(pending)
            reviewed = root / 'git-a08'
            show = lambda commit, path: qualify.Runner().call(['git', '-C', str(reviewed), 'show', f'{commit}:{path}'])  # noqa: E731
            parent = qualify.Runner().call(['git', '-C', str(reviewed), 'rev-parse', base + '^']).decode().strip()
            for n in (2, 3):
                ref_ = replacement(n)
                self.assertEqual((ref_['commit'], ref_['sourceUID']), (base, 'project-uid'))
                document = json.loads(show(base, ref_['path']))
                self.assertEqual(flow.shared.sha(show(base, ref_['path'])), ref_['sha256'])
                plan = document['plan']
                self.assertEqual((plan['revision'], plan['digest']), (n, 'd' * 64))
                for key in ('artifact', 'childrenManifest'):
                    self.assertEqual((plan[key]['commit'], plan[key]['sourceUID']), (parent, 'project-uid'))
                    self.assertEqual(flow.shared.sha(show(parent, plan[key]['path'])), plan[key]['sha256'])
                children = json.loads(show(parent, plan['childrenManifest']['path']))
                prompt = show(parent, children['children'][0]['spec']['promptPath']).decode()
                self.assertIn('PARALLEL_FIRST_TASK', prompt)
                self.assertEqual('INSPECT_WORKTREE' in prompt, n == 2)
                self.assertEqual('FLOW_HOLD:culled' in prompt, n == 2, 'the culled revision runs until its Job is deleted')
            # The digest helper saw the live Project and the replaced branch's own chain.
            self.assertEqual([r['project'] for r in requests], [pending, pending])
            self.assertEqual([len(r['ancestors']) for r in requests], [2, 2])
            self.assertEqual(world.fetched[0][0].split()[-1], 'main:refs/heads/qualification/offline/a08')
            # A later replacement starts from the published base, so the manager can retain it.
            (join,) = f.publish('a08-join', lambda done: iter([('join', {'join.json': b'{}'})]), start=f.published_branch('a08'))
            qualify.Runner().call(['git', '-C', str(root / 'git-a08-join'), 'merge-base', '--is-ancestor', base, join])
            self.assertEqual(world.fetched[1][0].split()[-1], 'main:refs/heads/qualification/offline/a08-join')
            self.assertEqual(qualify.Runner().call(['git', '-C', str(seed), 'rev-parse', 'refs/heads/qualification/offline/a08-join']).decode().strip(), join)


class EvidenceTests(unittest.TestCase):
    def flow(self, directory, execute):
        f = flow.Flow(target(), directory, ('A09',), World())
        f.execute = lambda: execute(f)
        return f

    def test_unrecorded_or_failed_checks_fail_the_run(self):
        names = [n for n, _ in flow.CHECKS['A09']]
        for name, execute in {
                'none': lambda f: None,
                'one failed': lambda f: [f.record('A09', n, n != 'outcome-hold') for n in names],
                'repeated': lambda f: [f.record('A09', n, True) for n in names + names[:1]]}.items():
            with self.subTest(case=name), tempfile.TemporaryDirectory() as directory:
                f = self.flow(directory, execute)
                self.assertEqual(f.run(), 'FAIL')
                evidence = json.loads((pathlib.Path(directory) / 'evidence.json').read_text())
                self.assertEqual(evidence['state'], 'FAIL')
        with tempfile.TemporaryDirectory() as directory:
            f = self.flow(directory, lambda f: [f.record('A09', n, True) for n in names])
            self.assertEqual(f.run(), 'PASS')
            self.assertEqual({r['result'] for r in json.loads((pathlib.Path(directory) / 'evidence.json').read_text())['checks']}, {'PASS'})

    def test_records_only_known_checks_and_only_true_passes(self):
        with tempfile.TemporaryDirectory() as directory:
            f = flow.Flow(target(), directory, ('A09',), World())
            with self.assertRaises(flow.Failure):
                f.record('A09', 'invented', True)
            f.record('A09', 'planner-hold', 'yes')
            self.assertEqual(f.checks[-1]['result'], 'FAIL')

    def test_an_observation_may_carry_its_own_verdict(self):
        """Procedures record an observation dict that already holds its 'passed' judgment."""
        with tempfile.TemporaryDirectory() as directory:
            f = flow.Flow(target(), directory, ('A09',), World())
            observed = dict(passed=True, receipt='unknown')
            f.record('A09', 'lost-job-unknown', observed['passed'], **observed)
            self.assertEqual(f.checks[-1]['result'], 'PASS')
            self.assertEqual(f.checks[-1]['observed'], observed)


class InputTests(unittest.TestCase):
    def test_default_is_inert_and_lists_every_check(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            self.assertEqual(flow.main([]), 0)
        value = json.loads(out.getvalue())
        self.assertEqual((value['mode'], value['liveActions']), ('INERT', 'NOT RUN'))
        self.assertEqual(value['fixtureSHA256'], {name: flow.shared.sha(text.encode()) for name, text in flow.fixture_files().items()})
        self.assertEqual(set(value['fixtureSHA256']), {'flow_server.py', 'fault_server.py'})
        self.assertEqual({p: len(v) for p, v in value['procedures'].items()}, {p: len(flow.CHECKS[p]) for p in flow.PROCEDURES})
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            flow.main(['plan', '--procedure', 'A10'])
        self.assertEqual(list(json.loads(out.getvalue())['procedures']), ['A10'])

    def test_execution_needs_every_identity(self):
        with self.assertRaisesRegex(flow.Failure, '--kubeconfig.*--node-uid.*--tide'):
            flow.main(['execute'])

    def test_cli_output_keeps_exit_status(self):
        class Shell(qualify.Runner):
            def call(self, args, **kwargs):
                assert args[:3] == ['sh', '-c', '"$@" 2>&1; echo "tide-exit=$?"'] and kwargs['allow_nonzero']
                return b'Stage snapshot changed, inspect again\ntide-exit=1\n'
        f = flow.Flow(target(), scratch(self), ('A08',), Shell())
        self.assertEqual(f.tide_output('rescope', 'stage/x'), (1, 'Stage snapshot changed, inspect again\n'))

    def test_rescope_names_the_inspected_revision_exactly(self):
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        calls = []
        f.tide_output = lambda *args: calls.append(args) or (0, 'stage/left revision 1 → 2 (drain) affects 1 Stage(s) and 1 Task(s).')
        scope = dict(metadata=dict(name='left', uid='L', resourceVersion='42', generation=3), spec=dict(projectRef=ref('Project', 'p', 'P')),
                     status=dict(admittedRevision=dict(key=dict(revision=1, planDigest='a' * 64))))
        result = f.rescope(scope, 'req', 'drain', dict(path='r.json'), 'why')
        preview, applied = calls
        self.assertEqual((preview[-1], applied[-1]), ('--dry-run', '--force'))
        flags = dict(zip(preview[2:-1:2], preview[3:-1:2]))
        self.assertEqual({k: flags[k] for k in ('--expected-uid', '--project-uid', '--generation', '--revision', '--digest', '--to-revision', '--mode')},
                         {'--expected-uid': 'L', '--project-uid': 'P', '--generation': '3', '--revision': '1',
                          '--digest': 'a' * 64, '--to-revision': '2', '--mode': 'drain'})
        self.assertNotIn('--resource-version', preview, 'status writes move the resourceVersion; it must not fence the rescope')
        self.assertEqual(result['fromRevision'], 1)
        calls.clear()
        f.rescope(scope, 'req', 'drain', dict(path='r.json'), 'why', replacement_ref='refs/heads/review')
        self.assertEqual([args[-1] for args in calls], ['--prepare', '--dry-run', '--force'])
        for args in calls:
            self.assertEqual(args[args.index('--replacement-ref') + 1], 'refs/heads/review')
        f.tide_output = lambda *args: calls.append(args) or (1, 'refused')
        calls.clear()
        self.assertEqual(f.rescope(scope, 'req', 'drain', {}, 'why')['force']['exit'], None)
        self.assertEqual(len(calls), 1, 'a refused preview must not be forced')

    def test_rescope_reports_a_refused_force_without_inspecting_again(self):
        """The CLI rereads through status churn itself; a refusal means the inspected spec or revision moved."""
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        scope = dict(metadata=dict(name='left', uid='L', resourceVersion='42', generation=3), spec=dict(projectRef=ref('Project', 'p', 'P')),
                     status=dict(admittedRevision=dict(key=dict(revision=1, planDigest='a' * 64))))
        refused = (1, 'Error: tide: Stage spec changed since inspection (generation 4, inspected 3), inspect again\n')
        calls, replies = [], [(0, 'affects'), refused]
        f.tide_output = lambda *args: calls.append(args) or replies.pop(0)
        f.snapshot = lambda: self.fail('a refusal must not trigger another inspection')
        result = f.rescope(scope, 'req', 'drain', {}, 'why')
        self.assertEqual(len(calls), 2)
        self.assertEqual((result['preview']['exit'], result['force']['exit']), (0, 1))
        self.assertIn('inspect again', result['force']['output'])

    def test_a_refused_rescope_fails_its_check_at_once(self):
        """A08 once waited ten minutes for a cull the CLI never applied, and lost the refusal."""
        f = flow.Flow(target(), scratch(self), ('A08',), World())
        applied = dict(preview=dict(exit=0, output='affects'), force=dict(exit=0, output='requested'))
        f.applied('cull-terminates', applied)
        self.assertEqual(f.checks, [])
        for force, shown in ((dict(exit=1, output='Error: stage resourceVersion changed\n'), 'stage resourceVersion changed'),
                             (dict(exit=None, output='not attempted'), 'refused preview')):
            with self.subTest(shown=shown):
                f.checks = []
                cli = dict(preview=dict(exit=0 if force['exit'] else 1, output='refused preview'), force=force)
                with self.assertRaisesRegex(flow.Failure, 'cull-terminates: rescope was not applied: .*' + shown):
                    f.applied('cull-terminates', cli)
                self.assertEqual([(c['check'], c['result'], c['observed']['cli']) for c in f.checks], [('cull-terminates', 'FAIL', cli)])

if __name__ == '__main__':
    unittest.main()
