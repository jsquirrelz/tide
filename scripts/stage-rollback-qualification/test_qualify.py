"""Offline controls. Git, OpenSSL and chart rendering are real. No cluster is contacted."""
import contextlib
import copy
import functools
import io
import json
import os
import pathlib
import tempfile
import threading
import unittest

import qualify

NODE = '11111111-2222-3333-4444-555555555555'
NS = 'tide-offline'
CRDS = ['helm', 'template', 'tide-crds', str(qualify.REPO / 'charts/tide-crds')]
# A process budget spawn and reap latency on a loaded host cannot consume (../stage-cpu-comparison/test_runtime.py).
CLOSURE_BUDGET = 2


@functools.cache
def rendered_crds():
    """The CRD chart, rendered once: it cannot change during a run, and every preflight and CRD read renders it."""
    return qualify.Runner().call(CRDS, 60)


# Real chart renders and real OpenSSL, each run once per distinct input: no run depends on a fresh key or render.
RENDERS, CERTIFICATES = {}, {}


def render(real, args):
    """A chart render keyed by its arguments, each input file by its content."""
    key = tuple(pathlib.Path(a).read_bytes() if os.path.isfile(a) and not a.startswith(str(qualify.REPO)) else a for a in args)
    if key not in RENDERS:
        RENDERS[key] = real.call(args, 60)
    return RENDERS[key]


def certificate(real, args):
    """Write the key and certificate this recipe made first."""
    paths = [pathlib.Path(args[args.index(flag) + 1]) for flag in ('-keyout', '-out')]
    recipe = tuple(a for a in args if a not in map(str, paths))
    if recipe not in CERTIFICATES:
        real.call(args, 60)
        CERTIFICATES[recipe] = [path.read_bytes() for path in paths]
    for path, data in zip(paths, CERTIFICATES[recipe]):
        path.write_bytes(data)
    return b''


@functools.cache
def crd(name):
    return next(c for c in qualify.yaml_documents(rendered_crds()) if c and c['metadata']['name'] == name)


def target(**changes):
    images = {role: f'docker.io/library/tide-candidate-{role}@sha256:{index:064x}' for index, role in enumerate(qualify.ROLES, 1)}
    values = dict(kubeconfig='/fixture/kubeconfig', context='fixture', node_uid=NODE, namespace=NS, images=images, tide='/fixture/tide')
    return qualify.Target(**{**values, **changes})


class Cluster(qualify.Runner):
    """A deterministic cluster with virtual time. Faults corrupt one behaviour each."""

    def __init__(self, fault=None):
        super().__init__()
        self.real, self.now, self.fault, self.commands = qualify.Runner(), 0., fault, []
        self.count, self.objects, self.born, self.flags = 0, {}, {}, None
        self.node, self.repository = NODE, None
        self.docs, self.deleted = [], []
        # Inference fixture holds: hold name -> the time it was released; absent while closed.
        self.opened, self.gate_log = {}, []
        # The webhook refuses connections until this time; a 'webhook-starting' rollout serves 15 s after its Pod is Ready.
        self.serving_at = 0.
        # 'slow-cleanup': a deleted Project goes after its accounting settles, a deleted namespace after its
        # contents drain, and the first cluster-scoped list after that answers past its process deadline.
        self.going, self.late_lists = {}, 1
        self.shown = {}

    def clock(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds

    def uid(self, prefix='uid'):
        self.count += 1
        return f'{prefix}-{self.count}'

    def add(self, value, **status):
        value = copy.deepcopy(value)
        name, kind = value['metadata']['name'], value['kind']
        if (kind, name) in self.objects:
            raise qualify.Failure('already exists')
        value['metadata'].update(uid=self.uid(kind.lower()), generation=1)
        value.setdefault('status', status)
        self.objects[kind, name] = value
        self.born[value['metadata']['uid']] = self.now
        return value

    def job(self, name, owner, role='', running=True):
        key = ('Job', name)
        if key not in self.objects:
            job = self.add(dict(kind='Job', metadata=dict(
                name=name, labels={'tideproject.k8s/role': role}, ownerReferences=[dict(uid=owner['metadata']['uid'])])))
            self.add(dict(kind='Pod', metadata=dict(name=name + '-pod', ownerReferences=[dict(uid=job['metadata']['uid'])])),
                     containerStatuses=[dict(name='subagent', containerID=self.uid('container'),
                                             state=dict(running=dict(startedAt='t' + str(self.now))))])
        if not running:
            for status in self.objects['Pod', name + '-pod']['status']['containerStatuses']:
                status['state'] = dict(terminated=dict(exitCode=0))
        return self.objects[key]['metadata']['uid']

    def execution(self, owner, slot, name, start, finish, cents):
        """One paid attempt that starts once and settles at its own exact cost. finish is seconds, or a test of the attempt."""
        current = owner['status'].get(slot)
        if not current:
            current = owner['status'][slot] = dict(id=name, state='Running', dispatchStartedAt='t', born=start)
        done = finish(current) if callable(finish) else self.now >= current['born'] + finish
        current['jobUID'] = self.job(name, owner, 'stage', not done)
        if done and not current.get('settled'):
            current.update(state='Completed', settled=True, settledCostCents=cents)
            project = next(p for (k, _), p in self.objects.items() if k == 'Project' and p['metadata']['uid'] == owner['spec']['projectRef']['uid'])
            wrong = self.fault == 'wrong-cost' and slot == 'stageExecution' and project['metadata']['name'] != qualify.SOURCE
            project['status']['budget']['costSpentCents'] += 250 if wrong else cents
        return done

    def advance(self):
        for (kind, name), value in list(self.objects.items()):
            if kind == 'Project':
                self.stage(name, value)

    def stage(self, name, project):
        status, uid = project['status'], project['metadata']['uid']
        status.setdefault('budget', dict(costSpentCents=0))
        status.setdefault('git', dict(baseSHA=self.base, cloneComplete=True))
        if name == qualify.SOURCE and self.fault == 'source-changed' and ('Project', 'stage-both-off') in self.objects \
                and not status.get('changed'):
            status['changed'] = True
            status['budget']['costSpentCents'] += 1
        status['conditions'] = [dict(type=t, status=str(on), observedGeneration=1, message='',
                                     reason='EnabledByManager' if on else 'DisabledByManager')
                                for t, on in zip(('StageAdmissionEnabled', 'StageDispatchEnabled'), self.flags)]
        ref = dict(kind='Project', name=name, uid=uid)
        if ('Stage', name) not in self.objects:
            spec = dict(projectRef=ref, parentRef=ref)
            if 'stageRootManifest' in project['spec']:
                spec['contextRefs'] = [self.artifact]
            self.add(dict(kind='Stage', metadata=dict(name=name), spec=spec))
        stage = self.objects['Stage', name]
        if not self.execution(stage, 'plannerExecution', 'tide-stage-plan-' + name, self.now, 20, 2):
            return
        if ('Task', name) not in self.objects:
            self.add(dict(kind='Task', metadata=dict(name=name), spec=dict(projectRef=ref)))
        task = self.objects['Task', name]
        if not self.execution(task, 'stageExecution', 'tide-stage-task-' + name, self.now, self.inspected, 9):
            return
        reason = 'TaskAcceptancePending' if self.flags[1] else 'StageDispatchDisabled'
        task['status']['conditions'] = [dict(type='StageReady', status='False', reason=reason, message='held')]
        if not self.flags[1] and self.fault != 'leaked-job' and not task['status'].get('stageCheckExecution'):
            return
        if not self.execution(task, 'stageCheckExecution', 'tide-stage-check-' + name, self.now, 20, 3):
            return
        if self.execution(stage, 'verificationExecution', 'tide-stage-outcome-' + name, self.now, 20, 3):
            status['conditions'].append(dict(type='StageReady', status='True', reason='StageProjectAccepted', message=''))

    def inspected(self, execution):
        """The inspecting executor's eight requests each wait on inspect.executor, at most the fixture's hold bound."""
        opened = self.opened.get('inspect.executor')
        released = opened is not None and self.now >= max(opened, execution['born']) + 5
        return released or self.now >= execution['born'] + 8 * qualify.fixture.HOLD_SECONDS

    # -- command surface

    def first_line(self, args, seconds):
        self.commands.append(args)
        self.advance()
        show = lambda on: 'True(EnabledByManager)' if on else 'False(DisabledByManager)'  # noqa: E731
        return f'{NS}/{args[-1]} uid=x topology=stages ready=x admission={show(self.flags[0])} dispatch={show(self.flags[1])}'

    def call(self, args, seconds=30, input_bytes=None, limit=64 * 1024**2, allow_nonzero=False):
        self.check()
        self.commands.append(args)
        self.now += .1
        if args == CRDS:
            return rendered_crds()
        if args[0] == 'openssl':
            return certificate(self.real, args)
        if args[0] == 'helm' and 'template' in args:
            data = render(self.real, args)
            if NS in args:
                self.docs = [d for d in qualify.yaml_documents(data) if d]
            return data
        if args[0] == 'git':
            return self.real.call(args, 60, input_bytes, limit, allow_nonzero)
        if args[0] == 'helm':
            return self.upgrade(json.loads(pathlib.Path(args[args.index('--values') + 1]).read_text()))
        if args[0] == 'sh' and 'EXIT=' in args[2]:
            return self.call(args[4:], seconds, input_bytes, limit, allow_nonzero) + b'\nEXIT=0\n'
        if args[0] == 'sh' and self.now < self.serving_at:
            return (b'Error from server (InternalError): Internal error occurred: failed calling webhook: '
                    b'failing closed: connect: connection refused')
        if args[0] == 'sh':
            value = json.loads(input_bytes)
            if value['spec'].get('topologyMode') != 'stages':
                return b'denied: spec.topologyMode must be "stages": the Milestone/Phase/Plan/Wave hierarchy was removed'
            return b'denied: stage admission is disabled' if not self.flags[0] else b'project/x created (server dry run)'
        if args[0].endswith('/tide'):
            return self.tide(args[args.index('--namespace') + 2:], allow_nonzero)
        assert args[:5] == ['kubectl', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture']
        return self.kubectl(args[6:], input_bytes)

    def upgrade(self, values):
        self.flags = values['stageAdmissionEnabled'], values['stageDispatchEnabled']
        self.objects.pop(('Pod', 'manager'), None)
        manager = next(d for d in self.docs if d['kind'] == 'Deployment' and 'controller' in d['metadata']['name'])
        spec = copy.deepcopy(manager['spec']['template']['spec'])
        spec['containers'][0]['args'] = [f'--stage-{n}-enabled={str(on).lower()}' for n, on in zip(('admission', 'dispatch'), self.flags)]
        self.add(dict(kind='Pod', metadata=dict(name='manager'), spec=spec), conditions=[dict(type='Ready', status='True')])
        if self.fault == 'webhook-starting':
            self.serving_at = self.now + 15
        for d in self.docs:
            if d['kind'] in qualify.CLUSTER_PATHS and (d['kind'], d['metadata']['name']) not in self.objects:
                d = copy.deepcopy(d)
                d['metadata']['annotations'] = {'meta.helm.sh/release-name': NS, 'meta.helm.sh/release-namespace': NS}
                self.add(d)
        if self.fault == 'worker-restart':
            for (kind, name), value in self.objects.items():
                if kind == 'Pod' and name.startswith('tide-stage-task-'):
                    value['status']['containerStatuses'][0]['containerID'] = self.uid('container')
        return b''

    def tide(self, args, allow_nonzero):
        manifest = json.loads(pathlib.Path(args[args.index('-f') + 1]).read_text())
        if self.now < self.serving_at:
            raise qualify.Failure('direct process nonzero exit')
        if args[0] == 'apply':
            self.add(manifest)
            return b''
        checkout, review = args[args.index('--repository') + 1], manifest['spec']['stageRootManifest']
        location = review['commit'] + ':' + review['path']
        # A commit names its content, so each review is read from Git once.
        if location not in self.shown:
            self.shown[location] = self.real.call(['git', '-C', checkout, 'show', location])
        document = json.loads(self.shown[location])
        self.artifact = document['artifacts'][0]
        digest = qualify.shared.sha(qualify.shared.raw(document))
        if '--create' in args:
            if args[-1] != digest:
                assert allow_nonzero
                return b''
            self.add(manifest)
            return b''
        return json.dumps(dict(reviewSHA256=digest, provenance=document, roots=dict(
            children=[dict(spec=dict(contextRefs=[self.artifact]))]))).encode()

    def kubectl(self, args, input_bytes):
        if args[0] == 'create':
            return json.dumps(self.add(json.loads(input_bytes))).encode()
        if args[0] == 'exec':
            return self.exec(args, input_bytes)
        if args[0] == 'logs':
            assert args[3] == self.objects['Pod', 'manager']['metadata']['name'] and '--tail=-1' in args, args
            return b'manager log\n'
        if args[0] == 'delete':
            path, options = args[args.index('--raw') + 1], json.loads(input_bytes)
            key = next(k for k, v in self.objects.items() if v['metadata']['uid'] == options['preconditions']['uid'])
            assert path.endswith('/' + key[1])
            self.deleted.append(key)
            if self.fault == 'slow-cleanup' and key[0] in ('Project', 'Namespace'):
                # sweep-4fb644c0 A04: accounting cleanup took 169 s and namespace removal 96 s.
                self.going[key] = self.now + (170 if key[0] == 'Project' else 120)
                self.objects[key]['metadata']['deletionTimestamp'] = 'now'
                return b''
            if key[0] == 'Project' and self.fault == 'stuck-finalizer':
                self.objects[key]['metadata']['deletionTimestamp'] = 'now'
            else:
                del self.objects[key]
            if key[0] == 'Namespace':
                self.objects = {k: v for k, v in self.objects.items() if k[0] in qualify.CLUSTER_PATHS}
            return b''
        assert args[0] == 'get', args
        for key, at in list(self.going.items()):
            if self.now >= at:
                del self.going[key]
                del self.objects[key]
                if key[0] == 'Namespace':
                    self.objects = {k: v for k, v in self.objects.items() if k[0] in qualify.CLUSTER_PATHS}
        if args[1] == qualify.CLUSTER_LIST and self.fault == 'slow-cleanup' and ('Namespace', NS) not in self.objects \
                and self.late_lists and self.deleted:
            # The API server answers this list only after the command's deadline (sweep-4fb644c0 A04).
            self.late_lists -= 1
            self.now = min(self.now + 30, self.deadline or float('inf'))
            raise qualify.Failure('direct process work deadline')
        data = self.read(args[1:])
        # kubectl prints nothing for an empty list read with --ignore-not-found.
        if '--ignore-not-found' in args and data and json.loads(data) == {'items': []}:
            return b''
        return data

    def exec(self, args, input_bytes):
        command = args[args.index('--') + 1:]
        if args[3] == 'deployment/inference':
            released, hold = command == qualify.fixture.release_command(command[-1]), command[-1]
            assert released or command == qualify.fixture.close_command(hold)
            self.gate_log.append((self.now, hold, released, self.flags))
            if released:
                self.opened.setdefault(hold, self.now)
            else:
                self.opened.pop(hold, None)
            return b''
        if 'bundle' in command:
            return self.real.call(['git', '-C', self.repository, 'bundle', 'create', '-', 'main'])
        assert command[0] == 'sh' and 'review.bundle' in command[2] and input_bytes, command
        return b''

    def read(self, args):
        if args[0] == '--raw':
            return json.dumps([dict(name=n, uid=v['metadata']['uid'], topologyMode=v['spec'].get('topologyMode', ''))
                               for (k, n), v in self.objects.items() if k == 'Project']).encode()
        kind, name = args[0], args[1] if not args[1].startswith('-') else None
        if kind == 'nodes':
            return json.dumps(dict(items=[dict(metadata=dict(uid=self.node))])).encode()
        if kind == 'customresourcedefinition':
            return json.dumps(crd(name)).encode()
        if kind == qualify.CLUSTER_LIST:
            return json.dumps(dict(items=[v for (k, _), v in self.objects.items() if k in qualify.CLUSTER_PATHS])).encode()
        if kind.endswith('webhookconfigurations'):
            return json.dumps(dict(items=[])).encode()
        if kind == 'projects,stages,tasks,jobs,pods':
            self.advance()
            kinds = ('Project', 'Stage', 'Task', 'Job', 'Pod')
            return json.dumps(dict(items=[v for (k, _), v in self.objects.items() if k in kinds])).encode()
        if kind == 'pods':
            return json.dumps(dict(items=[self.objects['Pod', 'manager']])).encode()
        if kind == 'projects':
            return json.dumps(dict(items=[v for (k, _), v in self.objects.items() if k == 'Project'])).encode()
        value = next((v for (k, n), v in self.objects.items() if k.lower() == kind.lower() and n == name), None)
        return json.dumps(value).encode() if value else b''


class ProtocolTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        # Runs only read the seed repository, so every test shares one.
        directory = tempfile.TemporaryDirectory()
        cls.addClassCleanup(directory.cleanup)
        seed = pathlib.Path(directory.name) / 'seed'
        seed.mkdir()
        (seed / 'README.md').write_text('# CPU fixture\n')
        git = ['git', '-C', str(seed), '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false']
        real = qualify.Runner()
        for args in (['init', '-q', '-b', 'main'], ['add', '.'], ['commit', '-qm', 'fixture']):
            real.call(git + args)
        cls.seed, cls.base = str(seed), real.call(git + ['rev-parse', 'HEAD']).decode().strip()

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = pathlib.Path(directory.name)

    def qualification(self, fault=None, name='root'):
        cluster = Cluster(fault)
        cluster.repository, cluster.base = self.seed, self.base
        root = self.directory / name
        root.mkdir(mode=0o700)
        return qualify.Qualification(target(), root, cluster, cluster.sleep), cluster

    def evidence(self, q):
        return json.loads((q.root / 'evidence.json').read_text())

    def test_complete_protocol(self):
        q, cluster = self.qualification()
        state = q.run()
        evidence = self.evidence(q)
        self.assertEqual(state, 'PASS', evidence.get('error'))
        steps = [e for e in evidence['events'] if e['step'] == 'configuration']
        self.assertEqual([e['name'] for e in steps], [c[0] for c in qualify.CONFIGURATIONS])
        for event in steps:
            with self.subTest(configuration=event['name']):
                work = event['executor']
                settled = event['settlement']['executions'][work['id']]
                self.assertEqual((settled['jobUID'], settled['cents'], settled['state']), (work['jobUID'], 9, 'Completed'))
                self.assertNotEqual(event['rollout']['managerPodUID'], event['rollout']['previousManagerPodUID'])
                self.assertEqual(event['taskHold'] is None, event['rollout']['dispatch'])
                self.assertEqual(event['surfaces']['webhook']['removed'], qualify.REMOVED_TOPOLOGY)
        source = next(e for e in evidence['events'] if e['step'] == 'source')['source']
        self.assertEqual((source['topologyMode'], source['baseSHA']), ('stages', self.base))
        imported = next(e for e in evidence['events'] if e['step'] == 'import')
        self.assertEqual((imported['target']['costSpentCents'], imported['target']['tokensSpent']), (0, 0))
        self.assertEqual(imported['source'], source['uid'])
        self.assertNotEqual(imported['target']['uid'], imported['source'])
        self.assertEqual(evidence['cleanup']['state'], 'removed')
        self.assertNotIn('workbench-hold', [e['step'] for e in evidence['events']])
        self.assertEqual(cluster.objects, {})
        retained = b''.join(p.read_bytes() for p in q.root.rglob('*') if p.is_file())
        self.assertFalse([s for s in q.secrets if s in retained])

    def test_each_stage_executor_is_held_through_its_switch_and_released_after_it(self):
        """The inspecting executor once paced itself for 136 s so it would outlast a rollout; a driver-released hold
        keeps it running exactly until its configuration has been observed, so settlement follows at once."""
        q, cluster = self.qualification()
        state = q.run()
        evidence = self.evidence(q)
        self.assertEqual(state, 'PASS', evidence.get('error'))
        self.assertEqual(cluster.gate_log[0][1:3], ('plain.executor', True), 'only inspecting executors wait on the driver')
        inspect = [(at, released, flags) for at, hold, released, flags in cluster.gate_log if hold == 'inspect.executor']
        # The import source runs released; each configuration then closes the hold and opens it again.
        self.assertEqual([released for _, released, _ in inspect], [True] + [False, True] * len(qualify.CONFIGURATIONS))
        for (label, admission, dispatch), (_, _, closed_flags), (_, _, released_flags) in zip(qualify.CONFIGURATIONS, inspect[1::2], inspect[2::2]):
            with self.subTest(configuration=label):
                self.assertEqual(closed_flags, (True, True), 'the hold closes before the configuration is applied')
                self.assertEqual(released_flags, (admission, dispatch), 'the hold opens only once the configuration holds')
        waits = [e for e in evidence['events'] if e['step'] in ('wait', 'fixture-gate', 'configuration')]
        order = [e.get('label') or e.get('hold') or e['step'] for e in waits]
        for index, (label, _, _) in enumerate(qualify.CONFIGURATIONS):
            with self.subTest(configuration=label):
                start = [i for i, name in enumerate(order) if name.startswith('Stage executor ')][index]
                settle = [i for i, name in enumerate(order) if name == 'exact Stage settlement'][index]
                gates = [i for i, name in enumerate(order) if name == 'inspect.executor'][1:]
                self.assertLess(gates[2 * index], start)
                self.assertTrue(start < gates[2 * index + 1] < settle)
                self.assertIn('manager rollout', order[start:gates[2 * index + 1]])
        settlements = [e['seconds'] for e in evidence['events'] if e.get('label') == 'exact Stage settlement']
        self.assertTrue(settlements and max(settlements) < 30, settlements)

    def held(self, resume_after):
        """A run with the workbench hold; the operator resumes `resume_after` seconds into it, or never."""
        q, cluster = self.qualification(name='held')
        hold = self.directory / 'hold'
        hold.mkdir()
        q.pause, seen = hold, {}

        def sleep(seconds):
            cluster.sleep(seconds)
            if (hold / 'holding.json').exists() and not seen:
                seen.update(at=cluster.now, inspect='inspect.executor' in cluster.opened, holding=json.loads((hold / 'holding.json').read_text()))
            if seen and resume_after is not None and cluster.now >= seen['at'] + resume_after:
                (hold / 'resume').touch()
        q.sleep = sleep
        state = q.run()
        evidence = self.evidence(q)
        self.assertEqual(state, 'PASS', evidence.get('error'))
        return evidence, seen

    def test_workbench_hold_keeps_inspecting_executors_held_until_resumed(self):
        evidence, seen = self.held(60)
        self.assertFalse(seen['inspect'], 'an inspecting executor started during the hold stays running')
        steps = [e['step'] for e in evidence['events']]
        self.assertLess(len(steps) - 1 - steps[::-1].index('restored'), steps.index('workbench-hold'), 'both switches are on again')
        self.assertLessEqual({qualify.SOURCE, qualify.IMPORTED}, set(seen['holding']['projects']))
        self.assertLess(steps.index('workbench-hold'), steps.index('finished'))
        hold = next(e for e in evidence['events'] if e['step'] == 'workbench-hold')
        self.assertEqual(hold['result'], 'resumed')
        self.assertGreaterEqual(hold['seconds'], 60)

    def test_an_unanswered_workbench_hold_expires_without_deciding_the_verdict(self):
        evidence, seen = self.held(None)
        hold = next(e for e in evidence['events'] if e['step'] == 'workbench-hold')
        self.assertEqual(hold['result'], 'expired')
        self.assertGreaterEqual(hold['seconds'], seen['holding']['seconds'])
        self.assertEqual(seen['holding']['seconds'], qualify.HOLD_SECONDS)

    def test_each_defect_fails_and_still_cleans_up(self):
        for fault, message in {
                'worker-restart': 'did not span the manager restart', 'leaked-job': 'started while dispatch was disabled',
                'wrong-cost': 'timed out: exact Stage settlement', 'source-changed': 'changed the import source'}.items():
            with self.subTest(fault=fault):
                q, cluster = self.qualification(fault, fault)
                self.assertEqual(q.run(), 'FAIL')
                self.assertIn(message, self.evidence(q)['error'])
                self.assertEqual(cluster.objects, {})

    def test_a_failed_run_keeps_its_manager_log_and_objects_before_cleanup(self):
        """CLAUDE.md: a failed procedure keeps its manager log and objects before anything restarts or removes them."""
        q, cluster = self.qualification('wrong-cost')
        self.assertEqual(q.run(), 'FAIL')
        steps = [e['step'] for e in self.evidence(q)['events']]
        self.assertLess(steps.index('preserved'), steps.index('wait', steps.index('preserved')))
        self.assertNotIn('Project accounting cleanup', [e.get('label') for e in self.evidence(q)['events'][:steps.index('preserved')]])
        self.assertEqual((q.root / 'run-manager.log').read_bytes(), b'manager log\n')
        objects = json.loads((q.root / 'run-objects.json').read_text())
        self.assertEqual(sorted(objects), ['Job', 'Project', 'Stage', 'Task'])
        self.assertTrue(any(p['metadata']['name'] == qualify.SOURCE for p in objects['Project']))
        self.assertEqual(cluster.objects, {})

    def test_a_changed_source_records_both_views_and_each_changed_field(self):
        q, _ = self.qualification('source-changed')
        self.assertEqual(q.run(), 'FAIL')
        mismatch = self.evidence(q)['mismatch']
        before = mismatch['before']['costSpentCents']
        self.assertEqual(mismatch['after']['costSpentCents'], before + 1)
        self.assertEqual(mismatch['differences'], [dict(path='costSpentCents', before=before, after=before + 1)])

    def test_overdue_accounting_keeps_every_resource(self):
        q, cluster = self.qualification('stuck-finalizer')
        self.assertEqual(q.run(), 'FAIL')
        self.assertEqual(self.evidence(q)['cleanup']['state'], 'INCOMPLETE')
        self.assertEqual({k for k, _ in cluster.deleted}, {'Project'})
        self.assertIn(('Namespace', NS), cluster.objects)

    def test_cleanup_reads_outlast_slow_removals_and_a_late_list(self):
        """sweep-4fb644c0 A04: the two cleanup waits left 19 s of the cleanup budget and the next list read missed it."""
        q, cluster = self.qualification('slow-cleanup')
        q.prepare()
        q.switch(True, True)
        manifest = q.write('cleanup.json', qualify.shared.raw(qualify.stage_project(target(), 'cleanup')))
        q.command('tide apply', q.tide_args('apply', '-f', str(manifest)))
        result = q.cleanup()
        self.assertEqual(result['state'], 'removed')
        self.assertEqual(cluster.objects, {})
        self.assertEqual([e['attempt'] for e in q.events if e['step'] == 'cleanup-read-retry'], [1])

    def test_wrong_cluster_is_never_changed(self):
        q, cluster = self.qualification()
        cluster.node = 'another-node'
        self.assertEqual(q.run(), 'FAIL')
        self.assertIn('identity differs', self.evidence(q)['error'])
        self.assertEqual([c for c in cluster.commands if 'get' not in c], [])

    def test_prepare_creates_the_resources_its_hook_names(self):
        q, cluster = self.qualification()
        self.assertEqual(q.support_resources(), qualify.fixture_layer(target(), qualify.hold_fixture_files(), 'flow_server.py'))
        config = next(v for v in q.support_resources() if v['kind'] == 'ConfigMap')
        self.assertEqual(config['data']['flow_server.py'], (qualify.HERE.parent / 'stage-qualification-flow/flow_server.py').read_text())
        self.assertEqual(config['data']['fault_server.py'], (qualify.HERE.parent / 'stage-qualification-failure/fault_server.py').read_text())
        q.support_resources = lambda: qualify.fixture_layer(target(), {'layer.py': 'print(1)\n'}, 'layer.py')
        q.prepare()
        self.assertEqual(cluster.objects['ConfigMap', 'stage-inference-fixture']['data']['layer.py'], 'print(1)\n')

    def test_cleanup_spares_replaced_objects_and_other_clusters(self):
        q, cluster = self.qualification()
        q.prepare()
        q.switch(False, False)
        key = next(k for k in cluster.objects if k[0] == 'ClusterRole')
        cluster.objects[key]['metadata']['uid'] = 'someone-else'
        cluster.node = 'another-node'
        with self.assertRaisesRegex(qualify.Failure, 'nothing was removed'):
            q.cleanup()
        self.assertEqual(cluster.deleted, [])
        cluster.node = NODE
        resumed = qualify.Qualification(target(), q.root, cluster, cluster.sleep)
        resumed.ledger = json.loads((q.root / 'created.json').read_text())
        self.assertEqual(resumed.cleanup()['state'], 'removed')
        self.assertEqual(list(cluster.objects), [key])

    def test_cluster_objects_are_read_by_one_list_never_one_get_each(self):
        """sweep-4fb644c0 spent 150 s from preflight to rollout, mostly one kubectl get per cluster-scoped object."""
        q, cluster = self.qualification()
        self.assertEqual(q.run(), 'PASS', self.evidence(q).get('error'))
        kinds = {k.lower() for k in qualify.CLUSTER_PATHS} | {k.lower() + 's' for k in qualify.CLUSTER_PATHS}
        # Each rollout still reads its manager role by name for the rules digest it records.
        reads = [c for c in cluster.commands if c[0] == 'kubectl' and c[6] == 'get' and c[7].lower() in kinds
                 and not c[8].startswith('-') and c[8] != NS + '-manager-role']
        self.assertEqual(reads, [])
        lists = [c for c in cluster.commands if c[0] == 'kubectl' and c[6:8] == ['get', qualify.CLUSTER_LIST]]
        self.assertLessEqual(len(lists), 5, 'install, adoption, two retirements and the final check')
        self.assertEqual(self.evidence(q)['cleanup']['clusterObjects'], len(q.ledger['created']))

    def test_a_rollout_ends_only_once_its_webhook_answers(self):
        """sweep-4fb644c0 a07-merge: tide apply right after a Ready rollout failed closed with connection refused."""
        q, cluster = self.qualification('webhook-starting')
        q.prepare()
        for admission, dispatch in ((False, False), (True, True)):
            with self.subTest(admission=admission):
                rollout = q.switch(admission, dispatch)
                self.assertGreaterEqual(cluster.now, cluster.serving_at)
                self.assertEqual(rollout['webhook'], dict(removed=qualify.REMOVED_TOPOLOGY,
                                                          stages='allowed' if admission else 'stage admission is disabled'))
        manifest = q.write('probe.json', qualify.shared.raw(qualify.stage_project(target(), 'after-rollout')))
        q.command('tide apply', q.tide_args('apply', '-f', str(manifest)))

    def test_a_failed_command_names_its_redacted_stderr(self):
        q, _ = self.qualification()
        q.processes, secret = qualify.Runner(), b'0123456789abcdef'
        q.secrets.append(secret)
        script = 'echo "token $1 failed calling webhook: connect: connection refused" >&2; exit 1'
        with self.assertRaises(qualify.Failure) as caught:
            q.call('tide apply', ['sh', '-c', script, 'sh', secret.decode()])
        self.assertEqual(str(caught.exception),
                         'tide apply: direct process nonzero exit: token [REDACTED] failed calling webhook: connect: connection refused')

    def test_existing_cluster_object_is_never_adopted(self):
        q, cluster = self.qualification()
        cluster.add(dict(kind='ClusterRole', metadata=dict(name=NS + '-manager-role')))
        self.assertEqual(q.run(), 'FAIL')
        self.assertIn('already exists', self.evidence(q)['error'])
        self.assertEqual(list(cluster.objects), [('ClusterRole', NS + '-manager-role')])


class MismatchTests(unittest.TestCase):
    def test_differences_name_each_changed_leaf(self):
        before = dict(a=1, b=dict(c='x', d=[1, 2]), e=[1], gone=True)
        after = dict(a=1, b=dict(c='y', d=[1, 3]), e=[1, 2], new=None)
        self.assertEqual(qualify.differences(before, after), [
            dict(path='b.c', before='x', after='y'), dict(path='b.d[1]', before=2, after=3),
            dict(path='e', before=[1], after=[1, 2]), dict(path='gone', before=True, after='<absent>'),
            dict(path='new', before='<absent>', after=None)])

    def test_a_mismatch_keeps_bounded_values(self):
        big = 'x' * qualify.VALUE_LIMIT
        with self.assertRaisesRegex(qualify.Mismatch, 'changed') as raised:
            qualify.same('changed', dict(v=big), dict(v=big + 'y'))
        record = raised.exception.record
        self.assertEqual(set(record['before']), {'sha256', 'bytes'})
        self.assertEqual(record['differenceCount'], 1)
        self.assertEqual(set(record['differences'][0]['after']), {'sha256', 'bytes'})
        self.assertIsNone(qualify.same('equal', [1], [1]))


class ConditionTests(unittest.TestCase):
    def test_an_absent_object_has_no_condition(self):
        # A poll can run before the object it waits for exists; it reads as not ready.
        self.assertEqual(qualify.condition(None, 'Ready'), {})
        ready = dict(type='Ready', status='True', reason='Accepted')
        self.assertEqual(qualify.condition(dict(status=dict(conditions=[ready])), 'Ready'), ready)
        self.assertEqual(qualify.condition(dict(metadata={}), 'Ready'), {})


class InputTests(unittest.TestCase):
    def test_default_is_inert_and_execution_needs_every_identity(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            self.assertEqual(qualify.main([]), 0)
        self.assertEqual(json.loads(out.getvalue())['mode'], 'INERT')
        with self.assertRaisesRegex(qualify.Failure, '--kubeconfig.*--node-uid.*--tide'):
            qualify.main(['execute'])

    def test_workbench_hold_needs_execute_and_an_existing_absolute_directory(self):
        images = [a for role, ref in target().images.items() for a in ('--image', f'{role}={ref}')]
        base = ['--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture', '--node-uid', NODE, '--namespace', NS,
                '--tide', '/fixture/tide', '--root', '/fixture/absent-root', *images]
        with tempfile.TemporaryDirectory() as directory:
            for mode, hold in (('execute', 'relative'), ('execute', directory + '/absent'), ('cleanup', directory)):
                with self.subTest(mode=mode, hold=hold), self.assertRaisesRegex(qualify.Failure, 'workbench-hold'):
                    qualify.main([mode, *base, '--workbench-hold', hold])

    def test_target_rejects_ambient_or_mutable_identity(self):
        unpinned = dict(target().images, manager='docker.io/library/tide:latest')
        missing = {k: v for k, v in target().images.items() if k != 'stub'}
        for change in (dict(kubeconfig='config'), dict(context=''), dict(node_uid='node'), dict(namespace='default'),
                       dict(namespace='tide-' + 'a' * 25), dict(images=unpinned), dict(images=missing), dict(tide='tide')):
            with self.subTest(change=list(change)), self.assertRaises(qualify.Failure):
                target(**change)

    def test_evidence_refuses_credentials(self):
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, Cluster())
            q.secrets.append(b'private-value')
            for value in ('private-value', qualify.base64.b64encode(b'private-value').decode()):
                with self.assertRaisesRegex(qualify.Failure, 'credential'):
                    q.save('FAIL', error=value)
            self.assertFalse(list(pathlib.Path(directory).iterdir()))


class ChartTests(unittest.TestCase):
    """The real chart and the real post-renderer, for every switch combination."""

    def test_overlay_changes_only_what_the_operator_owns(self):
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory)
            q.write('overlay.json', json.dumps(dict(namespace=NS, caBundle='Y2E=')).encode())
            for admission in (False, True):
                for dispatch in (False, True):
                    with self.subTest(admission=admission, dispatch=dispatch):
                        q.write('values.json', json.dumps(qualify.chart_values(q.target, admission, dispatch)).encode())
                        plain = qualify.Runner().call(['helm', 'template', NS, str(qualify.REPO / 'charts/tide'),
                                                       '-n', NS, '--values', directory + '/values.json'])
                        self.compare(list(qualify.yaml_documents(plain)), list(qualify.yaml_documents(q.helm('template'))), admission, dispatch)

    def compare(self, plain, adapted, admission, dispatch):
        def index(documents):
            return {(d['kind'], d['metadata']['name']): d for d in documents if d and d['kind'] != 'Secret'}
        before, after = index(plain), index(adapted)
        self.assertEqual({k[0] for k in set(before) - set(after)}, {'Certificate', 'Issuer'})
        changed = {k for k in after if after[k] != before[k]}
        self.assertEqual({k[0] for k in changed}, {'Deployment', 'MutatingWebhookConfiguration', 'ValidatingWebhookConfiguration'})
        deployments = [after[k] for k in changed if k[0] == 'Deployment']
        for value in deployments:
            for probed, plain_container in zip(value['spec']['template']['spec']['containers'],
                                               before['Deployment', value['metadata']['name']]['spec']['template']['spec']['containers']):
                if 'readinessProbe' in plain_container:
                    self.assertEqual(probed['readinessProbe'], dict(plain_container['readinessProbe'], **qualify.READINESS))
                    probed['readinessProbe'] = plain_container['readinessProbe']
        (deployment,) = [d for d in deployments if d['metadata']['labels'].get('control-plane') == 'controller-manager']
        container = deployment['spec']['template']['spec']['containers'][0]
        registry = container['env'].pop()
        for value in deployments:
            self.assertEqual(value, before['Deployment', value['metadata']['name']])
        self.assertEqual(registry['name'], 'TIDE_INFERENCE_ENDPOINTS')
        self.assertEqual(container['image'], target().images['manager'])
        self.assertIn(f'--stage-admission-enabled={str(admission).lower()}', container['args'])
        self.assertIn(f'--stage-dispatch-enabled={str(dispatch).lower()}', container['args'])
        self.assertFalse([a for a in container['args'] if a.startswith('--verify-levels-json')])
        hooks = [h for k in changed if 'Webhook' in k[0] for h in after[k]['webhooks']]
        self.assertTrue(all(h['namespaceSelector']['matchLabels'] == {'kubernetes.io/metadata.name': NS} for h in hooks))
        images = {c['image'] for d in after.values() if d['kind'] == 'Deployment' for c in d['spec']['template']['spec']['containers']}
        self.assertTrue(all('@sha256:' in i for i in images), images)

    def test_a_release_without_the_dashboard_renders_no_dashboard_and_names_fewer_cluster_objects(self):
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory)
            q.write('overlay.json', json.dumps(dict(namespace=NS, caBundle='Y2E=')).encode())
            rendered = {}
            for dashboard in (True, False):
                q.write('values.json', json.dumps(qualify.chart_values(q.target, True, True, dashboard)).encode())
                rendered[dashboard] = {(d['kind'], d['metadata']['name']) for d in qualify.yaml_documents(q.helm('template')) if d}
            self.assertTrue(any('dashboard' in name for _, name in rendered[True] - rendered[False]))
            self.assertFalse([k for k in rendered[False] if 'dashboard' in k[1]])
            self.assertLessEqual(rendered[False], rendered[True])

    def test_fixture_pods_leave_without_a_grace_period(self):
        for value in qualify.support_resources(target()):
            if value['kind'] == 'Deployment':
                self.assertEqual(value['spec']['template']['spec']['terminationGracePeriodSeconds'], qualify.FIXTURE_GRACE_SECONDS)

    def test_support_fixtures_use_only_requested_images(self):
        values = qualify.support_resources(target())
        text = json.dumps(values)
        self.assertNotIn(qualify.shared.NAMESPACES[0], text)
        for pin in qualify.shared.PINS.values():
            self.assertNotIn(pin, text)

    def test_the_removed_topology_probe_differs_from_a_stage_project_only_in_topology(self):
        # Stage inputs without Stage topology fail CEL validation before the webhook could answer.
        probe, stage = qualify.removed_topology(target()), qualify.stage_project(target(), 'probe-removed-topology')
        self.assertFalse({'topologyMode', 'stageDefaults', 'stageLimits', 'stageRootManifest'} & set(probe['spec']))
        self.assertEqual(probe['spec'], {k: v for k, v in stage['spec'].items() if k in probe['spec']})
        self.assertEqual(set(stage['spec']) - set(probe['spec']), {'topologyMode', 'stageDefaults'})

    def test_a_fixture_layer_adds_files_and_changes_only_the_entry_point(self):
        layered, reviewed = qualify.fixture_layer(target(), {'layer.py': 'print(1)\n'}, 'layer.py'), qualify.support_resources(target())
        changed = [(a['kind'], a['metadata']['name']) for a, b in zip(layered, reviewed) if a != b]
        self.assertEqual(changed, [('ConfigMap', 'stage-inference-fixture'), ('Deployment', 'inference')])
        config = next(v for v in layered if v['kind'] == 'ConfigMap')
        original = next(v for v in reviewed if v['kind'] == 'ConfigMap')
        self.assertEqual(config['data'], dict(original['data'], **{'layer.py': 'print(1)\n'}))
        inference = next(v for v in layered if v['kind'] == 'Deployment' and v['metadata']['name'] == 'inference')
        self.assertEqual(inference['spec']['template']['spec']['containers'][0]['command'], ['python', '/script/layer.py'])
        for files, entry in (({'server.py': 'x'}, 'server.py'), ({'layer.py': 'x'}, 'other.py')):
            with self.subTest(files=files, entry=entry), self.assertRaises(qualify.Failure):
                qualify.fixture_layer(target(), files, entry)


class WaitTests(unittest.TestCase):
    def test_every_wait_records_its_label_duration_and_result(self):
        cluster = Cluster()
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, cluster, cluster.sleep)
            answers = iter([None, None, 'ready'])
            self.assertEqual(q.wait('ready thing', lambda: next(answers), 60), 'ready')
            with self.assertRaisesRegex(qualify.Failure, 'timed out: never'):
                q.wait('never', lambda: None, 10)
            waits = [(e['label'], e['seconds'], e['result']) for e in q.events if e['step'] == 'wait']
            self.assertEqual(waits, [('ready thing', 4.0, 'met'), ('never', 10.0, 'timed out')])

    def test_one_quiet_window_judges_every_key_on_its_own_observations(self):
        cluster = Cluster()
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, cluster, cluster.sleep)
            samples = []

            def sample():
                samples.append(cluster.now)
                return cluster.now

            def missing(_):
                raise qualify.Failure('gone')
            observed = q.quiet_many('three keys', sample, dict(
                steady=lambda now: 'same', late=lambda now: 'before' if now < 30 else 'after',
                early=lambda now: now >= 5, gone=missing), 45)
            self.assertEqual(observed, dict(steady=('same', False), late=('before', True), early=(False, True), gone=(None, True)))
            self.assertEqual(samples, [float(t) for t in range(0, 50, 5)])
            quiet = [e for e in q.events if e['step'] == 'quiet']
            self.assertEqual([(e['label'], e['seconds'], e['changed']) for e in quiet], [('three keys', 45.0, ['early', 'gone', 'late'])])

    def test_a_watched_change_ends_the_pause_before_the_poll(self):
        cluster = Cluster()
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, cluster, cluster.sleep)
            q.changes = qualify.Changes(None, ())
            reads = []

            def check():
                reads.append(cluster.now)
                q.changes.changed()
                return len(reads) == 3 and 'ready'
            self.assertEqual(q.wait('changing thing', check, 60), 'ready')
            # Each change ends the pause at once, but never before the read gap; without one a wait polls (see above).
            self.assertEqual(reads, [0, qualify.READ_GAP_SECONDS, 2 * qualify.READ_GAP_SECONDS])
            self.assertLess(qualify.READ_GAP_SECONDS, qualify.POLL_SECONDS)

    def test_changes_count_every_watch_event_and_reopen_an_ended_stream(self):
        opened = []

        class Stream:
            def __init__(self):
                self.stdout, self.ended = io.BytesIO(b'{"type":"ADDED"}\n{"type":"MODIFIED"}\n'), False

            def poll(self):
                return 0

            def wait(self):
                return 0

            def terminate(self):
                self.ended = True

        def open_stream(path):
            opened.append(path)
            return Stream()
        changes = qualify.Changes(open_stream, ['/api/v1/namespaces/x/pods'], retry=.01).start()
        try:
            self.assertGreaterEqual(changes.wait(0, 5), 1)
            deadline = threading.Event()
            while changes.count < 4 and not deadline.wait(.01):
                pass
            self.assertGreaterEqual(changes.count, 4)
            self.assertGreaterEqual(len(opened), 2, 'an ended watch is opened again')
        finally:
            changes.stop()
        self.assertTrue(all(not t.is_alive() for t in changes.threads))

    def test_a_live_run_watches_every_collection_its_waits_read(self):
        paths = qualify.watch_paths(NS)
        for plural in ('projects', 'stages', 'tasks', 'jobs', 'pods'):
            self.assertTrue([p for p in paths if p.endswith('/namespaces/' + NS + '/' + plural)], plural)
        self.assertIn('/api/v1/namespaces?fieldSelector=metadata.name%3D' + NS, paths)
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, Cluster(), Cluster().sleep)
            q.follow_changes()
            self.assertIsNone(q.changes, 'offline controls never start a watch')

    def test_only_a_live_run_announces_its_teardown(self):
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, Cluster(), Cluster().sleep)
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                q.announce_teardown()
                q.live = True
                q.announce_teardown()
            self.assertEqual([json.loads(line) for line in out.getvalue().splitlines()], [dict(phase='teardown', namespace=NS)])

    def test_seats_open_and_close_the_fixture_seats(self):
        cluster = Cluster()
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, cluster, cluster.sleep)
            q.seats(planner=False, check=True)
            self.assertEqual([(hold, released) for _, hold, released, _ in cluster.gate_log], [('planner.seat', False), ('check.seat', True)])

    def test_quiet_windows_are_a_bounded_parameter(self):
        parser = qualify.argparse.ArgumentParser()
        qualify.add_quiet_argument(parser, 45)
        self.assertEqual(parser.parse_args([]).quiet_seconds, 45)
        self.assertEqual(parser.parse_args(['--quiet-seconds', '5']).quiet_seconds, 5)
        for value in ('-1', '601', 'soon'):
            with self.subTest(value=value), contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                parser.parse_args(['--quiet-seconds', value])


class CommandTests(unittest.TestCase):
    def test_a_refused_command_records_its_exit_and_a_bounded_redacted_tail(self):
        secret = b'0123456789abcdef' * 4

        class Shell(qualify.Runner):
            def call(self, args, **kwargs):
                assert args[:2] == ['sh', '-c'] and 'EXIT=' in args[2] and args[4:] == ['/fixture/tide', 'apply'] and kwargs['allow_nonzero']
                return b'x' * 4000 + b'\ntoken ' + secret + b'\nError: webhook unreachable\nEXIT=3\n'
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, Shell())
            q.secrets.append(secret)
            with self.assertRaisesRegex(qualify.CommandFailed, 'tide apply: exit 3: Error: webhook unreachable'):
                q.command('tide apply', ['/fixture/tide', 'apply'])
            refused = next(e for e in q.events if e['step'] == 'command-failed')
            self.assertEqual((refused['label'], refused['exit']), ('tide apply', 3))
            self.assertEqual(len(refused['outputTail'].encode()), qualify.COMMAND_TAIL)
            self.assertTrue(refused['outputTail'].endswith('token [REDACTED]\nError: webhook unreachable'))
            self.assertNotIn(secret.decode()[8:], json.dumps(refused))

    def test_a_tide_command_names_exactly_one_namespace(self):
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, qualify.Runner())
        common = ['/fixture/tide', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture']
        self.assertEqual(q.tide_args('watch', 'p'), [*common, '--namespace', NS, 'watch', 'p'])
        # A command the product printed runs as printed.
        printed = ('resume', 'p', '--namespace', 'printed', '--billing', '--project-uid', 'u')
        self.assertEqual(q.tide_args(*printed), [*common, *printed])


class ConcurrencyTests(unittest.TestCase):
    """Procedures may run in threads that share one Runner and one evidence directory."""

    def in_thread(self, work):
        result = {}

        def body():
            try:
                result['value'] = work()
            except BaseException as error:
                result['error'] = error
        thread = threading.Thread(target=body)
        thread.start()
        thread.join(10)
        if 'error' in result:
            raise result['error']
        return result.get('value')

    def test_each_thread_keeps_its_own_deadline(self):
        runner, entered, leave, seen = qualify.Runner(), threading.Event(), threading.Event(), {}
        outer = runner.clock() + 3600

        def narrow():
            seen['start'] = runner.deadline
            with runner.scope(runner.clock() + 60):
                entered.set()
                leave.wait(10)
        with runner.scope(outer):
            thread = threading.Thread(target=narrow)
            thread.start()
            entered.wait(10)
            # Another thread's narrower scope neither shortens nor, on exit, replaces this one.
            self.assertEqual(runner.deadline, outer)
            leave.set()
            thread.join(10)
            self.assertEqual(runner.deadline, outer)
        self.assertIsNone(seen['start'])

    def test_halt_ends_every_bounded_wait(self):
        runner = qualify.Runner()
        runner.halt.set()
        with self.assertRaisesRegex(qualify.Failure, 'stopped'):
            runner.check()
        with self.assertRaisesRegex(qualify.Failure, 'stopped'):
            runner.call(['true'])
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, runner, lambda seconds: None)
            with self.assertRaisesRegex(qualify.Stopped, '^stopped$'):
                q.wait('never', lambda: None, 60)

    def test_a_worker_thread_can_stop_an_overdue_child(self):
        runner = qualify.Runner()
        with runner.scope(runner.clock() + 30):
            def overdue():
                with self.assertRaises(qualify.Failure):
                    runner.call(['sleep', '60'], seconds=CLOSURE_BUDGET)
                return runner.receipts[-1]['actualWaitExit']
            self.assertIsNotNone(self.in_thread(overdue))

    def test_concurrent_evidence_writes_stay_whole(self):
        with tempfile.TemporaryDirectory() as directory:
            q = qualify.Qualification(target(), directory, qualify.Runner(), lambda seconds: None)
            threads = [threading.Thread(target=lambda n=n: [q.event('step', n=n, i=i) for i in range(40)]) for n in range(6)]
            for thread in threads:
                thread.start()
            for thread in threads:
                thread.join(30)
            evidence = json.loads((pathlib.Path(directory) / 'evidence.json').read_text())
            self.assertEqual(len(evidence['events']), 240)
            self.assertEqual(len(q.events), 240)

    def test_endpoint_slots_follow_the_overlay(self):
        default = json.loads(qualify.registry(NS))[0]
        widened = json.loads(qualify.registry(NS, 8))[0]
        self.assertEqual(widened.pop('maxConcurrent'), 8)
        self.assertEqual(list(widened), [k for k in default if k != 'maxConcurrent'])
        self.assertEqual(list(json.loads(qualify.registry(NS, 8))[0]), list(default))
        manager = dict(apiVersion='apps/v1', kind='Deployment', metadata=dict(name='m', labels={'control-plane': 'controller-manager'}),
                       spec=dict(template=dict(spec=dict(containers=[dict(name='manager', env=[])]))))
        hook = dict(apiVersion='admissionregistration.k8s.io/v1', kind='ValidatingWebhookConfiguration', metadata=dict(name='h'),
                    webhooks=[dict(clientConfig={})])
        for slots, expected in ((None, default['maxConcurrent']), (8, 8)):
            rendered = qualify.adapt([copy.deepcopy(manager), copy.deepcopy(hook)], NS, 'Y2E=', slots)
            env = rendered[0]['spec']['template']['spec']['containers'][0]['env'][0]
            self.assertEqual(json.loads(env['value'])[0]['maxConcurrent'], expected)


if __name__ == '__main__':
    unittest.main()
