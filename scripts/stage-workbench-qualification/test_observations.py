"""Offline controls for observations.py. kubectl answers from recorded objects; no cluster is contacted."""
import contextlib
import copy
import hashlib
import io
import json
import pathlib
import shutil
import subprocess
import tempfile
import time
import unittest

import observations as obs

NS, NS_UID = 'tide-rb-offline', 'namespace-uid-1'
HERE = pathlib.Path(__file__).resolve().parent
DIGEST = {name: hashlib.sha256(name.encode()).hexdigest() for name in ('plan', 'manifest', 'artifact', 'policy', 'seal', 'other')}


def at(offset):
    return obs.stamp(BASE + offset)


BASE = time.time() - 120


def owner(kind, name, uid, controller=True):
    return dict(apiVersion=obs.API if kind != 'Job' else 'batch/v1', kind=kind, name=name, uid=uid, controller=controller)


def tide(kind, name, uid, spec, status=None, refs=(), **meta):
    return dict(apiVersion=obs.API, kind=kind, metadata=dict(name=name, namespace=NS, uid=uid, generation=1, creationTimestamp=at(0),
                                                             ownerReferences=list(refs), **meta), spec=spec, status=status or {})


def job(name, uid, role, parent, attempt=1, ttl=None, done=at(60)):
    return dict(apiVersion='batch/v1', kind='Job',
                metadata=dict(name=name, namespace=NS, uid=uid, ownerReferences=[parent],
                              labels={obs.TIDE + '/role': role, obs.TIDE + '/attempt': str(attempt)}),
                spec=dict(ttlSecondsAfterFinished=ttl) if ttl is not None else {},
                status=dict(conditions=[dict(type='Complete', status='True')], completionTime=done) if done else dict(active=1))


def pod(name, uid, job_name, job_uid, phase='Succeeded'):
    state = dict(running=dict(startedAt=at(10))) if phase == 'Running' else dict(terminated=dict(exitCode=0))
    return dict(apiVersion='v1', kind='Pod',
                metadata=dict(name=name, namespace=NS, uid=uid, creationTimestamp=at(5), ownerReferences=[owner('Job', job_name, job_uid)]),
                spec=dict(initContainers=[dict(name='envelope-writer')], containers=[dict(name='subagent')]),
                status=dict(phase=phase, containerStatuses=[dict(name='subagent', state=state)]))


def execution(id_, owner_uid, job_name, job_uid, cents, attempt=1, settled=True, **extra):
    return dict(id=id_, ownerUID=owner_uid, jobName=job_name, jobUID=job_uid, attempt=attempt, state='Completed' if settled else 'Running',
                settled=settled, settledCostCents=cents if settled else None, reservation=dict(cents=10), **extra)


def ref(path, uid, commit='c' * 40):
    return dict(path=path, commit=commit, sha256=hashlib.sha256(path.encode()).hexdigest(), sourceUID=uid)


PROJECT_REF = dict(kind='Project', name='stage-imported', uid='sp-1')
PLAN = dict(revision=1, digest=DIGEST['plan'], childMode='tasks', artifact=ref('plan.json', 'st-1'), childrenManifest=ref('children.json', 'st-1'))


def world():
    """One namespace late in a rollback run: a legacy hold, a settled Stage Project and its history."""
    stage = tide('Stage', 'stage-a', 'st-1', dict(projectRef=PROJECT_REF, parentRef=PROJECT_REF, title='Imported outcome',
                                                  budget=dict(allocatedCents=100), plan=copy.deepcopy(PLAN)),
                 dict(admittedRevision=dict(key=dict(revision=1, planDigest=DIGEST['plan']), artifact=PLAN['artifact'],
                                            manifest=PLAN['childrenManifest'], manifestDigest=PLAN['childrenManifest']['sha256'],
                                            effectivePolicyDigest=DIGEST['policy'], childMode='tasks', seal=DIGEST['seal'], admittedAt=at(20)),
                      approval=dict(approvedAt=at(15), actor='automatic', projectUID='sp-1', stageUID='st-1',
                                    key=dict(revision=1, planDigest=DIGEST['plan']), artifactHash=PLAN['artifact']['sha256'],
                                    effectivePolicyDigest=DIGEST['policy']),
                      plannerExecution=execution('plan-1', 'st-1', 'tide-stage-plan-a', 'job-plan', 2, output=ref('planner-output.json', 'st-1')),
                      verificationExecution=execution('outcome-1', 'st-1', 'tide-stage-outcome-a', 'job-outcome', 3,
                                                      input=ref('outcome-input.json', 'st-1'), output=ref('outcome-output.json', 'st-1'))),
                 refs=[owner('Project', 'stage-imported', 'sp-1')])
    task = tide('Task', 'task-a', 'ta-1', dict(projectRef=PROJECT_REF, stageRef=dict(name='stage-a', uid='st-1')),
                dict(stageExecution=execution('exec-2', 'ta-1', 'tide-stage-task-a-2', 'job-exec-2', 5, attempt=2, output=ref('executor-output.json', 'ta-1')),
                     stageCheckExecution=execution('check-1', 'ta-1', 'tide-stage-check-a', 'job-check', 3, output=ref('check-output.json', 'ta-1')),
                     loopStatus=dict(costCents=9)),
                refs=[owner('Stage', 'stage-a', 'st-1')])
    project = tide('Project', 'stage-imported', 'sp-1', dict(topologyMode='stages', budget=dict(absoluteCapCents=200),
                                                             stageDefaults=dict(planning=dict(strategy='single'))),
                   dict(budget=dict(costSpentCents=14, tokensSpent=420)))
    legacy = tide('Project', 'legacy-running', 'lp-1', dict(budget=dict(absoluteCapCents=500)), dict(phase='Running'))
    hierarchy = [tide('Milestone', 'legacy-running', 'lm-1', dict(projectRef='legacy-running')),
                 tide('Phase', 'legacy-running', 'lph-1', dict(milestoneRef='legacy-running')),
                 tide('Plan', 'legacy-running', 'lpl-1', dict(phaseRef='legacy-running')),
                 tide('Task', 'legacy-hold-1', 'lt-1', dict(planRef='legacy-running')),
                 tide('Task', 'legacy-hold-2', 'lt-2', dict(planRef='legacy-running'))]
    jobs = [job('tide-stage-plan-a', 'job-plan', 'planner', owner('Stage', 'stage-a', 'st-1')),
            job('tide-stage-outcome-a', 'job-outcome', 'verifier', owner('Stage', 'stage-a', 'st-1')),
            job('tide-stage-task-a-2', 'job-exec-2', 'executor', owner('Task', 'task-a', 'ta-1'), attempt=2),
            job('tide-stage-check-a', 'job-check', 'verifier', owner('Task', 'task-a', 'ta-1')),
            job('tide-push-a', 'job-push', 'git-writer', owner('Stage', 'stage-a', 'st-1')),
            job('legacy-hold-2-executor', 'job-hold-2', 'executor', owner('Task', 'legacy-hold-2', 'lt-2'), done=None)]
    pods = [pod('plan-pod', 'pod-plan', 'tide-stage-plan-a', 'job-plan'), pod('outcome-pod', 'pod-outcome', 'tide-stage-outcome-a', 'job-outcome'),
            pod('exec-pod', 'pod-exec-2', 'tide-stage-task-a-2', 'job-exec-2'), pod('check-pod', 'pod-check', 'tide-stage-check-a', 'job-check'),
            pod('hold-2-pod', 'pod-hold-2', 'legacy-hold-2-executor', 'job-hold-2', 'Running')]
    return [project, legacy, stage, task, *hierarchy, *jobs, *pods]


def dispatched(project):
    """A created Project's first Stage, Task and running executor; the garbage collector takes them with it."""
    name, uid = project['metadata']['name'], project['metadata']['uid']
    root = dict(kind='Project', name=name, uid=uid)
    return [tide('Stage', f'{name}-stage', f'{uid}-st', dict(projectRef=root, parentRef=root), refs=[owner('Project', name, uid)]),
            tide('Task', f'{name}-task', f'{uid}-ta', dict(projectRef=root, stageRef=dict(name=f'{name}-stage', uid=f'{uid}-st')),
                 refs=[owner('Stage', f'{name}-stage', f'{uid}-st')]),
            job(f'{name}-exec', f'{uid}-job', 'executor', owner('Task', f'{name}-task', f'{uid}-ta'), done=None),
            pod(f'{name}-pod', f'{uid}-pod', f'{name}-exec', f'{uid}-job', 'Running')]


def early(objects):
    """The same namespace earlier: the first executor attempt and the first legacy hold still exist."""
    objects = copy.deepcopy(objects)
    task = next(v for v in objects if v['metadata']['uid'] == 'ta-1')
    task['status']['stageExecution'] = execution('exec-1', 'ta-1', 'tide-stage-task-a-1', 'job-exec-1', 1)
    objects += [job('tide-stage-task-a-1', 'job-exec-1', 'executor', owner('Task', 'task-a', 'ta-1')),
                pod('exec-1-pod', 'pod-exec-1', 'tide-stage-task-a-1', 'job-exec-1'),
                job('legacy-hold-1-executor', 'job-hold-1', 'executor', owner('Task', 'legacy-hold-1', 'lt-1')),
                pod('hold-1-pod', 'pod-hold-1', 'legacy-hold-1-executor', 'job-hold-1')]
    return [v for v in objects if v['metadata'].get('uid') not in ('job-exec-2', 'pod-exec-2')]


EVENTS = [dict(metadata=dict(uid='ev-job', namespace=NS, creationTimestamp=at(30)), lastTimestamp=at(30),
               involvedObject=dict(kind='Job', name='tide-stage-check-a', uid='job-check', apiVersion='batch/v1', namespace=NS)),
          dict(metadata=dict(uid='ev-stage', namespace=NS, creationTimestamp=at(40)), lastTimestamp=at(40),
               involvedObject=dict(kind='Stage', name='stage-a', uid='st-1', apiVersion=obs.API, namespace=NS)),
          dict(metadata=dict(uid='ev-other', namespace=NS, creationTimestamp=at(50)), lastTimestamp=at(50),
               involvedObject=dict(kind='Job', name='tide-push-a', uid='job-push', apiVersion='batch/v1', namespace=NS))]
LOG = '2026-12-20T10:00:00.000000001Z start\n2026-12-20T10:00:01.000000001Z done\n'


class Cluster:
    """Answers the exact kubectl argv the producer sends; any other command fails the test."""

    def __init__(self, objects):
        self.objects, self.calls, self.namespace, self.count = objects, [], dict(metadata=dict(name=NS, uid=NS_UID)), 0
        self.dispatching, self.children = False, {}

    def __call__(self, argv, input_bytes=None):
        self.calls.append(argv)
        assert argv[:6] == ['kubectl', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture', '--request-timeout=25s'], argv
        args = argv[6:]
        if args == ['get', 'namespace', NS, '--ignore-not-found', '-o', 'json']:
            return 0, json.dumps(self.namespace).encode() if self.namespace else b'', b''
        if args == ['get', obs.SNAPSHOT, '-n', NS, '-o', 'json']:
            return 0, json.dumps(dict(items=self.objects)).encode(), b''
        if args == ['get', 'events', '-n', NS, '-o', 'json']:
            return 0, json.dumps(dict(items=EVENTS)).encode(), b''
        if args[:2] == ['logs', '-n'] and args[4:] == ['-c', 'subagent', '--timestamps', '--tail=200']:
            return 0, LOG.encode(), b''
        if args[:2] == ['get', 'projects.' + obs.TIDE] and args[3:] == ['-n', NS, '--ignore-not-found', '-o', 'json']:
            found = [v for v in self.objects if v['kind'] == 'Project' and v['metadata']['name'] == args[2]]
            return 0, json.dumps(found[0]).encode() if found else b'', b''
        if args == ['create', '-f', '-', '-o', 'json']:
            value = json.loads(input_bytes)
            self.count += 1
            value['metadata'].update(uid=f'created-{self.count}', creationTimestamp=at(100), generation=1)
            self.objects.append(value)
            if self.dispatching:
                self.children[value['metadata']['uid']] = dispatched(value)
                self.objects += self.children[value['metadata']['uid']]
            return 0, json.dumps(value).encode(), b''
        if args[:2] == ['delete', '--raw'] and args[3:] == ['-f', '-']:
            name, wanted = args[2].rsplit('/', 1)[1], json.loads(input_bytes)['preconditions']['uid']
            found = [v for v in self.objects if v['kind'] == 'Project' and v['metadata']['name'] == name]
            if not found or found[0]['metadata']['uid'] != wanted:
                return 1, b'', b'Precondition failed: UID in precondition'
            self.objects.remove(found[0])
            for child in self.children.pop(wanted, []):
                self.objects.remove(child)
            return 0, b'{}', b''
        raise AssertionError(f'unexpected kubectl call: {args}')

    def writes(self):
        return [c[6] for c in self.calls if c[6] not in ('get', 'logs')]


class Producer(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.dir = pathlib.Path(directory.name)
        self.state = self.dir / 'state'
        self.state.mkdir()
        self.objects = world()
        self.cluster = Cluster(self.objects)
        self.kube = obs.Kube('/fixture/kubeconfig', 'fixture', NS, self.cluster)

    def track(self, *samples, stop=None):
        """Fold recorded snapshots into a history, the way the running tracker does."""
        track = obs.new_track(NS, BASE - 10)
        track['namespaceUID'] = NS_UID
        for offset, objects in samples:
            observe = Cluster(objects)
            obs.observe(track, obs.Kube('/fixture/kubeconfig', 'fixture', NS, observe).snapshot(), BASE + offset)
        obs.write_json(self.state / 'track.json', track)
        return track

    def history(self):
        before = [v for v in early(self.objects) if v['kind'] != 'Project' or v['metadata']['name'] != 'stage-imported']
        return self.track((-5, before), (30, early(self.objects)), (time.time() - BASE - 5, self.objects))

    def run_main(self, *argv):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = obs.main([argv[0], '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture', '--namespace', NS, *argv[1:]], self.cluster)
        return code, json.loads(out.getvalue())

    def capture(self, procedure, *argv):
        target = self.dir / (procedure + '.json')
        state = () if procedure == 'a18' else ('--state', str(self.state))
        code, result = self.run_main(procedure, *state, '--out', str(target), *argv)
        self.assertEqual(code, 0, result)
        return json.loads(target.read_text())

    def refused(self, procedure, *argv):
        code, result = self.run_main(procedure, '--state', str(self.state), '--out', str(self.dir / 'refused.json'), *argv)
        self.assertEqual((code, result['state']), (1, 'REFUSED'), result)
        self.assertFalse((self.dir / 'refused.json').exists())
        return result['error']


class MembershipTests(Producer):
    def test_stage_and_legacy_membership_follow_the_dashboard(self):
        snapshot = self.kube.snapshot()
        stage = obs.members(snapshot, obs.find_project(snapshot, 'stage-imported'))
        self.assertEqual(sorted((m['kind'], m['name']) for m in stage.values()), [('Project', 'stage-imported'), ('Stage', 'stage-a'), ('Task', 'task-a')])
        legacy = obs.members(snapshot, obs.find_project(snapshot, 'legacy-running'))
        self.assertEqual(sorted(m['kind'] for m in legacy.values()), ['Milestone', 'Phase', 'Plan', 'Project', 'Task', 'Task'])

    def test_a_contradicting_anchor_or_controller_leaves_the_scope(self):
        task = next(v for v in self.objects if v['metadata']['uid'] == 'ta-1')
        task['metadata']['labels'] = {obs.TIDE + '/project-uid': 'another-run'}
        snapshot = self.kube.snapshot()
        self.assertNotIn('ta-1', obs.members(snapshot, obs.find_project(snapshot, 'stage-imported')))
        task['metadata']['labels'] = {}
        task['metadata']['ownerReferences'] = [owner('Stage', 'stage-a', 'st-other')]
        snapshot = self.kube.snapshot()
        self.assertNotIn('ta-1', obs.members(snapshot, obs.find_project(snapshot, 'stage-imported')))


class A15Tests(Producer):
    def test_inventory_receipts_archive_and_exited_tails(self):
        self.history()
        value = self.capture('a15', '--project', 'stage-imported')
        rows = {d['jobName']: d for d in value['a15']['dispatches']}
        self.assertEqual(sorted(rows), ['tide-stage-check-a', 'tide-stage-outcome-a', 'tide-stage-plan-a', 'tide-stage-task-a-1', 'tide-stage-task-a-2'])
        self.assertEqual(rows['tide-stage-task-a-1'], dict(jobName='tide-stage-task-a-1', jobUid='job-exec-1', owner=dict(kind='Task', name='task-a', uid='ta-1'),
                                                           role='executor', attempt=1, archived=True, settledCents=1, pods=[]))
        live = rows['tide-stage-task-a-2']
        self.assertEqual((live['attempt'], live['settledCents'], live['archived']), (2, 5, False))
        self.assertEqual(live['pods'], [dict(name='exec-pod', uid='pod-exec-2', phase='Succeeded', containers=['envelope-writer', 'subagent'])])
        lines = LOG.splitlines()
        self.assertEqual(live['log'], dict(container='subagent', pod='exec-pod', terminal=True, lines=2,
                                           lineDigests=[hashlib.sha256(line.encode()).hexdigest() for line in lines]))
        self.assertEqual(rows['tide-stage-plan-a']['role'], 'planner')
        self.assertEqual(value['a15']['requiredRoles'], ['executor', 'planner', 'verifier'])
        self.assertEqual(value['a15']['eventUids'], ['ev-stage', 'ev-job'])
        self.assertEqual(value['project'], dict(name='stage-imported', namespace=NS, uid='sp-1'))
        self.assertEqual(self.cluster.writes(), [])

    def test_missing_or_ambiguous_history_refuses(self):
        self.history()
        busy = next(v for v in self.objects if v['metadata']['uid'] == 'pod-exec-2')
        busy['status']['phase'] = 'Running'
        self.assertIn('have not exited', self.refused('a15', '--project', 'stage-imported'))
        busy['status']['phase'] = 'Succeeded'
        cases = {
            'started after': lambda t: t.update(firstSampleAt=BASE + 5),
            'gap': lambda t: t.update(maxGapSeconds=obs.MAX_GAP + 1),
            'skipped an attempt': lambda t: t['executions'].pop('exec-1'),
            'replaced before its settlement': lambda t: t['executions']['exec-1'].update(settled=False, settledCostCents=None),
            'another namespace instance': lambda t: t.update(namespaceUID='other'),
        }
        for message, change in cases.items():
            with self.subTest(message):
                track = self.history()
                change(track)
                obs.write_json(self.state / 'track.json', track)
                self.assertIn(message, self.refused('a15', '--project', 'stage-imported'))

    def test_unexplained_spend_or_imminent_expiry_refuses(self):
        self.history()
        project = next(v for v in self.objects if v['metadata']['uid'] == 'sp-1')
        project['status']['budget']['costSpentCents'] = 15
        self.assertIn('receipts sum to 14 cents', self.refused('a15', '--project', 'stage-imported'))
        project['status']['budget']['costSpentCents'] = 14
        expiring = next(v for v in self.objects if v['metadata']['uid'] == 'job-check')
        expiring['spec']['ttlSecondsAfterFinished'] = 600
        expiring['status']['completionTime'] = obs.stamp(time.time() - 500)
        self.assertIn('inside the 240 second driver window', self.refused('a15', '--project', 'stage-imported'))

    def test_other_planning_strategies_refuse(self):
        self.history()
        project = next(v for v in self.objects if v['metadata']['uid'] == 'sp-1')
        project['spec']['stageDefaults']['planning']['strategy'] = 'tournament'
        self.assertIn('other than single', self.refused('a15', '--project', 'stage-imported'))


class A16Tests(Producer):
    def test_accounting_receipts_envelopes_artifacts_and_handoffs(self):
        self.history()
        value = self.capture('a16', '--project', 'stage-imported')['a16']
        self.assertEqual(value['projectStatus'], dict(costSpentCents=14, unknownCostDispatches=0, tokensSpent=420, reservedCents=0, explicitCapCents=200))
        self.assertEqual(sorted((r['id'], r['role'], r['cents']) for r in value['receipts']),
                         [('check-1', 'taskCheck', 3), ('exec-1', 'executor', 1), ('exec-2', 'executor', 5), ('outcome-1', 'outcome', 3), ('plan-1', 'planner', 2)])
        stage, task = value['scopes']
        envelope = dict(kind='Stage', name='stage-a', uid='st-1', allocatedCents=100, settledCents=6, reservedCents=0, headroomCents=94, holds=0)
        self.assertEqual((stage['envelopes'], task['envelopes']), ([envelope], [envelope]))
        self.assertEqual([a['path'] for a in stage['artifacts']], ['children.json', 'outcome-input.json', 'outcome-output.json', 'plan.json', 'planner-output.json'])
        self.assertEqual(stage['handoff'], dict(unavailableReason='This revision is already admitted; approval does not retry or accept work.'))
        self.assertEqual(task['handoff'], dict(unavailableReason=obs.TASK_HANDOFF))
        self.assertEqual((stage['revisionApproval'], task['revisionApproval']), ('matching', 'matching'))
        self.assertEqual(self.cluster.writes(), [])

    def test_a_pending_revision_yields_the_quoted_command(self):
        stage = copy.deepcopy(next(v for v in self.objects if v['metadata']['uid'] == 'st-1'))
        stage['metadata'].update(name="o'brien", generation=3)
        status = stage['status']
        pending = status.pop('admittedRevision')
        pending.pop('seal'), pending.pop('admittedAt')
        status['pendingRevision'], status['approval'] = pending, None
        handoff = obs.stage_handoff(next(v for v in self.objects if v['metadata']['uid'] == 'sp-1'), stage)
        self.assertTrue(handoff['actorRequired'])
        self.assertEqual(handoff['command'], "'tide' 'approve' 'stage/o'\"'\"'brien' '--namespace' 'tide-rb-offline' '--revision' '1' '--digest' "
                         f"'{DIGEST['plan']}' '--expected-uid' 'st-1' '--project-uid' 'sp-1' '--generation' '3'")
        self.assertEqual(obs.revision_approval(stage), 'not recorded')
        stage['status']['approval'] = dict(approvedAt=at(1), actor='x', projectUID='sp-1', stageUID='st-1', key=dict(revision=2), effectivePolicyDigest=DIGEST['policy'])
        self.assertEqual(obs.revision_approval(stage), 'stale or mismatched')

    def test_an_unpriced_reservation_or_task_tally_refuses(self):
        self.history()
        task = next(v for v in self.objects if v['metadata']['uid'] == 'ta-1')
        task['status']['loopStatus']['costCents'] = 8
        self.assertIn('withholds envelopes', self.refused('a16', '--project', 'stage-imported'))
        task['status']['loopStatus']['costCents'] = 9
        extra = job('tide-stage-plan-b', 'job-unknown', 'planner', owner('Stage', 'stage-a', 'st-1'))
        extra['metadata']['labels'][obs.TIDE + '/project-uid'] = 'sp-1'
        self.objects.append(extra)
        self.assertIn('cannot price', self.refused('a16', '--project', 'stage-imported'))


class A14Tests(Producer):
    def test_running_and_collected_pods(self):
        self.history()
        value = self.capture('a14', '--project', 'legacy-running', '--other-project', 'stage-imported')['a14']
        self.assertEqual(value['otherProject'], dict(name='stage-imported', namespace=NS, uid='sp-1'))
        self.assertEqual(value['liveDispatch'], dict(owner=dict(kind='Task', name='legacy-hold-2', uid='lt-2'), job='legacy-hold-2-executor',
                                                     jobUid='job-hold-2', pod='hold-2-pod', podUid='pod-hold-2', container='subagent'))
        self.assertEqual(value['missingPod'], dict(owner=dict(kind='Task', name='legacy-hold-1', uid='lt-1'), job='legacy-hold-1-executor',
                                                   jobUid='job-hold-1', pod='hold-1-pod', podUid='pod-hold-1', container='subagent'))

    def test_no_or_several_running_pods_and_no_collected_pod_refuse(self):
        self.track((0, self.objects))
        self.assertIn('no garbage-collected', self.refused('a14', '--project', 'legacy-running', '--other-project', 'stage-imported'))
        self.objects.append(pod('hold-2-pod-b', 'pod-hold-2b', 'legacy-hold-2-executor', 'job-hold-2', 'Running'))
        self.assertIn('needs exactly one', self.refused('a14', '--project', 'legacy-running', '--other-project', 'stage-imported'))
        self.assertIn('two different', self.refused('a14', '--project', 'legacy-running', '--other-project', 'legacy-running'))

    def test_the_replaced_projects_first_instance_may_supply_the_collected_pod(self):
        self.assertIn('replace --collect', self.refused('a14', '--project', 'legacy-running', '--other-project', 'stage-imported', '--missing-replaced'))
        self.cluster.dispatching = True
        code, result = self.run_main('replace', '--state', str(self.state), '--name', 'workbench-replaced', '--manifest', ReplaceTests.manifest(self), '--collect')
        self.assertEqual(code, 0, result)
        collected = dict(owner=dict(kind='Task', name='workbench-replaced-task', uid='created-1-ta'), job='workbench-replaced-exec',
                         jobUid='created-1-job', pod='workbench-replaced-pod', podUid='created-1-pod', container='subagent')
        self.assertEqual(result['collected'], collected)
        self.assertFalse([v for v in self.objects if v['metadata']['uid'].startswith('created-1')])
        value = self.capture('a14', '--project', 'legacy-running', '--other-project', 'stage-imported', '--missing-replaced')
        self.assertEqual(value['a14']['missingPod'], collected)
        self.assertEqual(value['capture']['missingPodSource'], 'replaced Project, first instance')


class ReplaceTests(Producer):
    def manifest(self):
        path = self.dir / 'stage.json'
        path.write_text(json.dumps(dict(apiVersion=obs.API, kind='Project', metadata=dict(name='ignored', namespace='elsewhere'),
                                        spec=dict(topologyMode='stages', outcomePrompt='PARALLEL_DEPTH_FIRST'))))
        return str(path)

    def replace(self):
        code, result = self.run_main('replace', '--state', str(self.state), '--name', 'workbench-replaced', '--manifest', self.manifest())
        self.assertEqual(code, 0, result)
        return result

    def test_replace_touches_only_its_own_object_and_feeds_a13(self):
        result = self.replace()
        self.assertEqual((result['oldUid'], result['newUid']), ('created-1', 'created-2'))
        self.assertEqual(self.cluster.writes(), ['create', 'delete', 'create'])
        created = next(v for v in self.objects if v['metadata']['uid'] == 'created-2')
        self.assertEqual((created['metadata']['namespace'], created['spec']['outcomePrompt']), (NS, 'PARALLEL_DEPTH_FIRST'))
        ledger = json.loads((self.state / 'created.json').read_text())
        self.assertEqual(created['metadata']['labels'], {obs.OBSERVER: ledger['token']})
        self.assertIn('no Stage and Task yet', self.refused('a13'))
        ref_ = dict(kind='Project', name='workbench-replaced', uid='created-2')
        self.objects += [tide('Stage', 'stage-r', 'sr-1', dict(projectRef=ref_, parentRef=ref_, title='Replacement root'), refs=[owner('Project', 'workbench-replaced', 'created-2')]),
                         tide('Task', 'task-r', 'tr-1', dict(projectRef=ref_, stageRef=dict(name='stage-r', uid='sr-1')), refs=[owner('Stage', 'stage-r', 'sr-1')])]
        value = self.capture('a13')
        self.assertEqual(value['project'], dict(name='workbench-replaced', namespace=NS, uid='created-2'))
        self.assertEqual(value['a13'], dict(targets=[dict(kind='Stage', name='stage-r', uid='sr-1', title='Replacement root'), dict(kind='Task', name='task-r', uid='tr-1')],
                                            replaced=dict(kind='Project', name='workbench-replaced', oldUid='created-1', newUid='created-2'), maxEvents=40))
        code, result = self.run_main('retire', '--state', str(self.state))
        self.assertEqual((code, result['state']), (0, 'RETIRED'))
        self.assertFalse([v for v in self.objects if v['metadata']['name'] == 'workbench-replaced' and v['kind'] == 'Project'])

    def test_never_deletes_what_it_did_not_create(self):
        code, result = self.run_main('replace', '--state', str(self.state), '--name', 'stage-imported', '--manifest', self.manifest())
        self.assertEqual((code, self.cluster.writes()), (1, []))
        self.assertIn('already exists', result['error'])
        self.replace()
        impostor = next(v for v in self.objects if v['metadata']['uid'] == 'created-2')
        impostor['metadata']['uid'] = 'someone-else'
        code, result = self.run_main('retire', '--state', str(self.state))
        self.assertEqual(code, 1)
        self.assertIn('not the object this producer created', result['error'])
        self.assertEqual(self.cluster.writes(), ['create', 'delete', 'create'])
        self.assertIn('not the recreated object', self.refused('a13'))

    def test_one_replacement_per_state_directory(self):
        self.replace()
        code, result = self.run_main('replace', '--state', str(self.state), '--name', 'workbench-other', '--manifest', self.manifest())
        self.assertEqual(code, 1)
        self.assertIn('already holds', result['error'])


class A18Tests(Producer):
    def test_legacy_hierarchy_and_stage_projects(self):
        value = self.capture('a18', '--legacy', 'legacy-running', '--stage', 'stage-imported')
        legacy = value['a18']['legacyProjects'][0]
        self.assertEqual([(s['kind'], s['name']) for s in legacy['scopes']],
                         [('Milestone', 'legacy-running'), ('Phase', 'legacy-running'), ('Plan', 'legacy-running'), ('Task', 'legacy-hold-1'), ('Task', 'legacy-hold-2')])
        self.assertEqual(legacy['plans'], [dict(name='legacy-running', uid='lpl-1', tasks=['legacy-hold-1', 'legacy-hold-2'])])
        self.assertEqual(value['a18']['stageProjects'], [dict(name='stage-imported', namespace=NS, uid='sp-1')])
        self.assertEqual(value['project']['uid'], 'lp-1')

    def test_wrong_topology_refuses(self):
        code, result = self.run_main('a18', '--out', str(self.dir / 'x.json'), '--legacy', 'stage-imported', '--stage', 'stage-imported')
        self.assertEqual(code, 1)
        self.assertIn('not a legacy Project', result['error'])


class TrackerTests(Producer):
    def test_waits_for_the_namespace_then_samples_until_stopped(self):
        self.cluster.namespace = None
        now = [BASE]

        def sleep(seconds):
            now[0] += seconds
            if now[0] > BASE + 10:
                self.cluster.namespace = dict(metadata=dict(name=NS, uid=NS_UID))
            if now[0] > BASE + 30:
                (self.state / 'stop').touch()
        args = obs.parser().parse_args(['track', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture', '--namespace', NS, '--state', str(self.state)])
        result = obs.tracked(self.kube, args, clock=lambda: now[0], sleep=sleep)
        track = json.loads((self.state / 'track.json').read_text())
        self.assertEqual((result['state'], track['namespaceUID'], track['maxGapSeconds']), ('STOPPED', NS_UID, 5))
        self.assertGreater(track['firstSampleAt'], BASE + 10)
        self.assertIn('job-hold-2', track['jobs'])
        self.assertEqual(track['executions']['exec-2']['settledCostCents'], 5)

    def test_a_replaced_namespace_stops_the_tracker(self):
        self.track((0, self.objects))
        args = obs.parser().parse_args(['track', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture', '--namespace', NS, '--state', str(self.state)])
        self.cluster.namespace = dict(metadata=dict(name=NS, uid='another'))
        with self.assertRaisesRegex(obs.Failure, 'replaced'):
            obs.tracked(self.kube, args, clock=time.time, sleep=lambda s: None)

    def test_a_settled_receipt_that_changes_is_a_conflict(self):
        track = self.track((0, self.objects))
        changed = copy.deepcopy(self.objects)
        next(v for v in changed if v['metadata']['uid'] == 'ta-1')['status']['stageExecution']['settledCostCents'] = 6
        obs.observe(track, obs.Kube('/fixture/kubeconfig', 'fixture', NS, Cluster(changed)).snapshot(), BASE + 5)
        self.assertTrue(track['executions']['exec-2']['conflict'])


@unittest.skipUnless(shutil.which('node'), 'node is not installed')
class DriverInputTests(Producer):
    manifest = ReplaceTests.manifest

    def test_every_capture_satisfies_its_driver(self):
        self.history()
        ReplaceTests.replace(self)
        ref_ = dict(kind='Project', name='workbench-replaced', uid='created-2')
        self.objects += [tide('Stage', 'stage-r', 'sr-1', dict(projectRef=ref_, parentRef=ref_), refs=[owner('Project', 'workbench-replaced', 'created-2')]),
                         tide('Task', 'task-r', 'tr-1', dict(projectRef=ref_, stageRef=dict(name='stage-r', uid='sr-1')), refs=[owner('Stage', 'stage-r', 'sr-1')])]
        files = {'a13': self.capture('a13')}
        files |= {p: self.capture(p, *a) for p, a in {
            'a14': ('--project', 'legacy-running', '--other-project', 'stage-imported'), 'a15': ('--project', 'stage-imported'),
            'a16': ('--project', 'stage-imported'), 'a18': ('--legacy', 'legacy-running', '--stage', 'stage-imported')}.items()}
        script = ('import { missingObservations } from ' + json.dumps((HERE / 'lib/checks.mjs').as_uri()) + ';'
                  'const files = JSON.parse(process.argv[1]);'
                  'console.log(JSON.stringify(Object.fromEntries(Object.entries(files).map(([p, o]) => [p, missingObservations(o, p)]))));')
        out = subprocess.run(['node', '--input-type=module', '-e', script, json.dumps(files)], capture_output=True, text=True, check=True).stdout
        self.assertEqual(json.loads(out), {p: [] for p in files})


if __name__ == '__main__':
    unittest.main()
