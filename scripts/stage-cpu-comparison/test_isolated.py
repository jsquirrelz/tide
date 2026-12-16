import copy
import json
import os
import pathlib
import runpy
import shutil
import tempfile
import unittest
from unittest.mock import patch

import isolated
import run


class IsolatedControls(unittest.TestCase):
    def test_stream_must_grow_on_the_original_executor(self):
        fixture = isolated.HERE.parent.parent / 'test/qualification/stagecpu/testdata/full-positive/snapshot.json'
        snapshot = json.loads(fixture.read_bytes())
        self.assertIsNone(isolated.live_source(snapshot))
        task = snapshot['tasks'][0]
        execution = task['status']['stageExecution']
        del execution['finishedAt']
        role = next(r for r in snapshot['roles'] if r['JobUID'] == execution['jobUID'])
        pod = next(p for p in snapshot['pods'] if p['metadata']['uid'] == role['PodUID'])
        pod['status']['phase'] = 'Running'
        self.assertIsNone(isolated.live_source(snapshot))
        pod['metadata']['ownerReferences'][0]['controller'] = True
        states = pod['status']['containerStatuses']
        states.append(dict(name='push', state={'running': {'startedAt': 'now'}}))
        self.assertIsNone(isolated.live_source(snapshot))
        next(c for c in states if c['name'] == 'subagent')['state'] = {'running': {'startedAt': 'now'}}
        fields = isolated.live_source(snapshot)
        self.assertEqual(fields['container'], 'subagent')
        self.assertEqual(fields['podUid'], role['PodUID'])
        # Only the gated diagnostic has a designated inspection executor.
        gated = copy.deepcopy(snapshot)
        gated['project']['spec']['outcomePrompt'] = 'PARALLEL_GATED_ROOT'
        self.assertEqual(isolated.live_source(gated), fields)
        gated['tasks'][0]['spec']['stageRef']['childKey'] = 'third'
        self.assertIsNone(isolated.live_source(gated))
        gated['project']['spec']['outcomePrompt'] = 'PARALLEL_LEAF'
        self.assertEqual(isolated.live_source(gated), fields)
        start = role['Started']
        first = dict(lines=1, frames=1, time=start + .2, last=start, width=1440, scrollWidth=1440)
        last = dict(first, lines=2, frames=2, time=start + .6, last=start + .5)
        evidence = dict(first=first, last=last, exceptions=0, mutations=0, httpErrors=[])
        visit = dict(fields=fields, evidence=evidence)
        self.assertTrue(isolated.matches_stream(visit, snapshot['roles']))
        for fault in (dict(last=None), dict(last=first), dict(last=dict(last, frames=1)),
                      dict(last=dict(last, last=start)), dict(httpErrors=[409]), dict(mutations=1)):
            self.assertFalse(isolated.matches_stream(dict(visit, evidence=dict(evidence, **fault)), snapshot['roles']))
        for key in ('uid', 'jobUid', 'podUid'):
            stale = dict(fields, **{key: 'recreated'})
            self.assertFalse(isolated.matches_stream(dict(visit, fields=stale), snapshot['roles']))
        self.assertFalse(isolated.matches_stream(visit, [dict(role, Finished=start)]))

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.data = pathlib.Path(self.tmp.name)
        shutil.copytree(isolated.HERE / 'testdata', self.data / 'testdata')
        self.binding = json.loads((self.data / 'testdata/causal-source-binding.json').read_text())
        self.target = dict(context='kind-tide-isolated-uix-control',
                           kubeconfig=str(self.data / 'kubeconfig'),
                           node='tide-isolated-uix-control-control-plane',
                           nodeUID='01234567-0123-0123-0123-0123456789ab',
                           containerID='a'*64, startedAt='2026-10-20T03:00:00.123Z',
                           memoryBytes=6*1024**3, cpu=4,
                           namespaces=['stage-isolated-uix-control-a', 'stage-isolated-uix-control-b'],
                           projects=['repository-a02-isolated-uix-control-a', 'repository-a02-isolated-uix-control-b'],
                           applicationSource=self.binding['applicationSource'],
                           managerImage=self.binding['managerImage'], managerConfigID='sha256:'+'b'*64,
                           dataDirectory=str(self.data))

    def test_different_depth_is_explicit_and_joins_both_branches(self):
        self.target['topology'] = 'different-depth'
        module = isolated.bind_module(self.target, self.binding)
        self.assertTrue(module.DIFFERENT_DEPTH)
        self.assertEqual(run.project(0)['spec']['outcomePrompt'], 'PARALLEL_ROOT')
        server = runpy.run_path(str(self.data / 'testdata/parent-reviewed-server.py'))
        emit = server['parallel_emission']
        root = emit(module.project(0)['spec']['outcomePrompt'])['manifest']
        children = {v['childKey']: v['spec'] for v in root['children']}
        self.assertEqual(set(children), {'deep', 'shallow', 'join'})
        self.assertEqual(children['join']['executionDependencies'],
                         [dict(childKey=k, evidence='accepted') for k in ('deep', 'shallow')])
        for branch, key, depth in [('deep', 'third', 4), ('shallow', 'first', 2), ('join', 'second', 2)]:
            spec = children[branch]
            for level in range(2, depth+1):
                manifest = emit(spec['goal'])['manifest']
                self.assertEqual(len(manifest['children']), 1)
                child = manifest['children'][0]
                spec = child['spec']
                self.assertEqual(manifest['childMode'], 'tasks' if level == depth else 'stages')
            self.assertEqual(child['childKey'], key)
            self.assertEqual(spec['declaredOutputPaths'], [key + '.txt'])
        # Only the shallow fixture has extra repository inspection rounds.
        for goal in ('PARALLEL_LEAF', 'PARALLEL_DEPTH_FIRST', 'PARALLEL_DEPTH_THIRD', 'PARALLEL_DEPENDENT'):
            plan = emit(goal)
            for prompt in plan['taskPrompts'].values():
                self.assertEqual('INSPECT_WORKTREE' in prompt, goal == 'PARALLEL_DEPTH_FIRST')
        steps = server['inspection_steps']('first')
        writes = [args for tool, args in steps if tool == 'write_file']
        self.assertEqual(writes, [dict(path='first.txt', content='fixture first')])
        self.assertEqual(steps[-1], ('git_read', {'git_args': 'status --short'}))
        self.target['topology'] = 'unknown'
        with self.assertRaises(run.Failure):
            isolated.bind_module(self.target, self.binding)

    def test_gated_depth_holds_only_the_two_independent_task_plans(self):
        self.target['topology'] = 'different-depth-gated'
        module = isolated.bind_module(self.target, self.binding)
        self.assertTrue(module.DIFFERENT_DEPTH)
        emit = runpy.run_path(str(self.data / 'testdata/parent-reviewed-server.py'))['parallel_emission']

        def children(goal):
            return {c['childKey']: c['spec'] for c in emit(goal)['manifest']['children']}

        root = children(module.project(0)['spec']['outcomePrompt'])
        original = children('PARALLEL_DEPTH_ROOT')
        self.assertEqual(root['join'], original['join'])
        self.assertNotIn('approval', original['shallow']['policy'])
        inner = children(root['deep']['goal'])['inner']
        for stage in (root['deep'], inner):
            self.assertNotIn('approval', stage['policy'])
        leaf = children(inner['goal'])['leaf']
        for stage, key in ((root['shallow'], 'first'), (leaf, 'third')):
            self.assertEqual(stage['policy']['approval'], {'mode': 'required'})
            self.assertNotIn('executionDependencies', stage)
            self.assertNotIn('planningPrerequisites', stage)
            self.assertEqual(children(stage['goal']), children('PARALLEL_DEPTH_' + key.upper()))
        self.assertEqual(run.project(0)['spec']['outcomePrompt'], 'PARALLEL_ROOT')

    def test_nested_same_depth_repeats_root_policy_and_joins_two_tasks(self):
        target = dict(self.target, topology='same-depth-nested')
        module = isolated.bind_module(target, self.binding)
        self.assertFalse(module.DIFFERENT_DEPTH)
        project = module.project(0)['spec']
        self.assertEqual(project['outcomePrompt'], 'PARALLEL_NESTED_ROOT')
        server = runpy.run_path(str(self.data / 'testdata/parent-reviewed-server.py'))
        emit = server['nested_emission']
        goal = project['outcomePrompt']
        for key in ('inner', 'deeper', 'leaf'):
            manifest = emit(goal)['manifest']
            self.assertEqual(manifest['childMode'], 'stages')
            child, = manifest['children']
            self.assertEqual(child['childKey'], key)
            self.assertEqual(child['spec']['policy'], project['stageDefaults'])
            goal = child['spec']['goal']
        plan = emit(goal)
        self.assertEqual(plan['manifest']['childMode'], 'tasks')
        tasks = {c['childKey']: c['spec'] for c in plan['manifest']['children']}
        self.assertEqual(set(tasks), {'first', 'third', 'second'})
        for key, spec in tasks.items():
            path = key + '.txt'
            self.assertEqual(spec['declaredOutputPaths'], [path])
            self.assertEqual(spec['verification']['requiredArtifacts'], [path])
            self.assertEqual(spec['verification']['gateCommand'], f'test "$(cat {path})" = "fixture {key}"')
            prompt = plan['taskPrompts'][spec['promptPath']]
            self.assertEqual('INSPECT_WORKTREE' in prompt, key != 'second')
            if key != 'second':
                self.assertNotIn('executionDependencies', spec)
                steps = server['inspection_steps'](key)
                self.assertEqual([args for tool, args in steps if tool == 'write_file'],
                                 [dict(path=path, content='fixture ' + key)])
        self.assertEqual(tasks['second']['executionDependencies'],
                         [dict(childKey=k, evidence='accepted') for k in ('first', 'third')])
        self.assertEqual(tasks['second']['verification']['commands'],
                         [tasks[k]['verification']['gateCommand'] for k in ('first', 'third')])
        self.assertEqual(isolated.bind_module(self.target, self.binding).project(0)['spec']['outcomePrompt'],
                         'PARALLEL_ROOT')

    def test_wrong_target_binding_and_quota_refuse(self):
        for key, value in [('context', run.CONTEXT), ('cpu', 2), ('memoryBytes', run.MEMORY),
                           ('containerID', 'wrong'), ('node', run.NODE),
                           ('managerImage', 'docker.io/library/tide-candidate-manager@sha256:'+'f'*64),
                           ('applicationSource', 'f'*40), ('projects', ['duplicate', 'duplicate'])]:
            with self.subTest(key=key):
                target = copy.deepcopy(self.target)
                target[key] = value
                with self.assertRaises(run.Failure):
                    isolated.validate_target(target, self.binding)

    def test_cold_start_waits_for_output_without_retrying_a_failed_visit(self):
        module = isolated.bind_module(self.target, self.binding)
        module.WORKBENCH = dict(dashboardPort=9090, debugPort=9222)
        root = self.data / 'run'
        root.mkdir(mode=0o700)
        backend = isolated.backend_type(module)(root, self.data / 'audit')
        fields = dict(namespace=module.NAMESPACES[0], pod='worker', container='subagent')
        deadline = backend.clock() + 100
        with (patch.object(isolated, 'live_source', return_value=fields),
              patch.object(module.KubernetesBackend, 'native', return_value={'pass': False}) as native,
              patch.object(backend, 'retain') as retain,
              patch.object(backend, 'kubectl', side_effect=[b'', b'x']) as logs,
              patch.object(backend.processes, 'call', return_value=b'{"httpErrors":[503]}') as browser):
            self.assertFalse(backend.native(0, {'roles': []}, 0, deadline)['liveStream'])
            self.assertIsNone(backend.visit)
            logs.assert_called_once_with('logs', '-n', fields['namespace'], 'worker',
                                         '-c', 'subagent', '--tail=1', '--limit-bytes=1', seconds=8)
            browser.assert_not_called()
            retain.assert_not_called()
            for sequence in (1, 2):
                self.assertFalse(backend.native(0, {'roles': []}, sequence, deadline)['liveStream'])
            self.assertEqual(backend.visit['sequence'], 1)
            self.assertEqual(backend.visit['evidence'], dict(httpErrors=[503]))
            self.assertEqual(native.call_count, 3)
            self.assertEqual(logs.call_count, 2)
            browser.assert_called_once()
            retain.assert_called_once()

    def test_live_dashboard_uses_reviewed_image_and_read_only_chart_permissions(self):
        target = dict(self.target, topology='different-depth', workbench=dict(
            dashboardPort=9090, debugPort=9222,
            image='docker.io/library/tide-candidate-dashboard@sha256:'+'c'*64,
            configID='sha256:'+'d'*64))
        module = isolated.bind_module(target, self.binding)
        objects = module.resources(0)
        def spec(name):
            return next(o['spec']['template']['spec'] for o in objects
                        if o['kind'] == 'Deployment' and o['metadata']['name'] == name)
        dashboard = spec('dashboard')
        identity = dashboard['serviceAccountName']
        self.assertNotEqual(identity, spec('manager')['serviceAccountName'])
        self.assertEqual(dashboard['containers'][0]['image'], target['workbench']['image'])
        self.assertTrue(dashboard['containers'][0]['volumeMounts'][0]['readOnly'])
        bindings = [o for o in objects if o['kind'] == 'RoleBinding'
                    and any(s['name'] == identity for s in o['subjects'])]
        self.assertEqual(len(bindings), 1)
        rules = next(o['rules'] for o in objects if o['kind'] == 'Role'
                     and o['metadata']['name'] == bindings[0]['roleRef']['name'])
        self.assertEqual({v for r in rules for v in r['verbs']}, {'get', 'list', 'watch'})
        self.assertTrue(any('pods/log' in r['resources'] for r in rules))
        args = spec('manager')['containers'][0]['args']
        self.assertNotIn('--development-stage-runtime', args)
        self.assertIn('--stage-dispatch-enabled=true', args)
        self.assertIn('--stage-admission-enabled=true', args)
        root = self.data / 'run'
        root.mkdir(mode=0o700)
        backend = isolated.backend_type(module)(root, self.data / 'audit')
        backend.identities[0] = 'namespace-uid'
        state = dict(ready=True, state={'running': {'startedAt': 'now'}}, imageID=run.image('dashboard'))
        pod = dict(metadata=dict(uid='dashboard-uid', labels={'app': 'dashboard'}), spec=dashboard,
                   status=dict(phase='Running', containerStatuses=[state]))
        with backend.bound(backend.clock()+10):
            def authenticate():
                backend.authenticate_pod(0, [pod], 'dashboard', target['workbench']['configID'])
            with self.assertRaises(module.Failure):
                authenticate()
            state['imageID'] = module.image('dashboard')
            dashboard['serviceAccountName'] = 'tide-cpu'
            with self.assertRaises(module.Failure):
                authenticate()
            dashboard['serviceAccountName'] = identity
            authenticate()
        receipt = json.loads((root / 'dashboard-authentication-0.json').read_text())
        self.assertEqual(receipt['actualImageID'], target['workbench']['image'])
        for key, invalid in [('image', 'dashboard:latest'), ('configID', 'unknown'),
                             ('debugPort', 9090), ('dashboardPort', 0)]:
            broken = copy.deepcopy(target)
            broken['workbench'][key] = invalid
            with self.assertRaises(run.Failure):
                isolated.validate_target(broken, self.binding)

    def test_binding_and_fixture_mutations_refuse(self):
        for name in ['causal-source-binding.json', 'current-project-spec.json']:
            path = self.data / 'testdata' / name
            original = path.read_bytes()
            path.write_text('{}')
            with self.assertRaises(run.Failure):
                isolated.bind_module(self.target, self.binding)
            path.write_bytes(original)

    def test_legacy_module_stays_exact_and_only_explicit_targets_change(self):
        before = (run.CONTEXT, run.CONTAINER, copy.deepcopy(run.PINS), run.resources(0))
        module = isolated.bind_module(self.target, self.binding)
        self.assertEqual(module.CONTAINER, self.target['containerID'])
        actual = module.resources(0)
        manager = next(v for v in actual if v['kind'] == 'Deployment' and v['metadata']['name'] == 'manager')
        self.assertEqual(manager['spec']['template']['spec']['containers'][0]['args'][-1], '--zap-log-level=debug')
        restored = module.project(0)['spec']
        original = json.loads((isolated.HERE / 'testdata/current-project-spec.json').read_text())
        restored['targetRepo'] = original['targetRepo']
        restored['git']['repoURL'] = original['git']['repoURL']
        self.assertEqual(restored, original)
        self.assertEqual((run.CONTEXT, run.CONTAINER, run.PINS, run.resources(0)), before)

    def test_isolated_support_images_must_be_complete_and_role_bound(self):
        pins = copy.deepcopy(run.PINS)
        support = {role: dict(image=f'docker.io/library/tide-candidate-{role}@sha256:'+'c'*64,
                              configID='sha256:'+'d'*64)
                   for role in ('worker', 'push', 'credproxy', 'reporter', 'git-http')}
        self.target['supportImages'] = support
        module = isolated.bind_module(self.target, self.binding)
        self.assertEqual(module.project(0)['spec']['subagent']['image'], support['worker']['image'])
        for role, pin in support.items():
            self.assertEqual(module.image(role), pin['image'])
        self.assertEqual(run.PINS, pins)
        for invalid in ({}, dict(support, manager=support['push']), dict(support, push=support['worker']),
                        dict(support, worker=dict(support['worker'], image='worker:latest')),
                        dict(support, worker=dict(support['worker'], configID=''))):
            with self.assertRaises(run.Failure):
                isolated.bind_module(dict(self.target, supportImages=invalid), self.binding)

    def test_real_backend_duplicate_admission_and_wrong_node_refuse(self):
        module = isolated.bind_module(self.target, self.binding)
        root = self.data / 'run'
        root.mkdir(mode=0o700)
        backend = isolated.backend_type(module)(root, self.data / 'audit')
        backend.admitted.add(0)
        with self.assertRaises(module.Failure):
            backend.admit(0)
        with patch.object(backend, 'get', return_value={'metadata': {'uid': 'wrong'}}):
            with self.assertRaises(module.Failure):
                backend.verify_identity()

    def test_one_window_original_deadline_and_verified_rollback(self):
        class Backend:
            now = 10
            admissions = 0
            def clock(self): return self.now
            def preflight(self): pass
            def setup(self, index, seconds):
                self.assertions = (index, seconds)
            def window(self, index, deadline):
                self.admissions += 1
                self.deadline = deadline
                return dict({'pass': True}, collectionComplete=True, originalDeadline=deadline)
            def rollback(self, seconds): self.rolled = seconds
        backend = Backend()
        self.assertEqual(isolated.experiment(backend)['state'], 'PASS')
        self.assertEqual((backend.assertions, backend.admissions, backend.deadline, backend.rolled), ((0, 300), 1, 2410, 60))
        backend.window = lambda index, deadline: {'pass': True, 'collectionComplete': True,
                                                   'originalDeadline': deadline, 'liveStream': False}
        self.assertEqual(isolated.experiment(backend)['state'], 'FAIL')
        backend.window = lambda *args: {'pass': False, 'collectionComplete': False}
        self.assertEqual(isolated.experiment(backend)['state'], 'FAIL')
        backend.rollback = lambda *args: (_ for _ in ()).throw(run.Failure('rollback failed'))
        self.assertEqual(isolated.experiment(backend)['rollback'], 'FAILED')

    def test_depth_audit_waits_for_current_acceptance_in_the_same_snapshot(self):
        for topology in (None, 'same-depth', 'same-depth-nested', 'different-depth', 'different-depth-gated'):
            with self.subTest(topology=topology):
                self.check_current_acceptance(topology)

    def check_current_acceptance(self, topology):
        target = self.target if topology is None else dict(self.target, topology=topology)
        module = isolated.bind_module(target, self.binding)
        root = self.data / (topology or 'default')
        root.mkdir(mode=0o700)
        backend = isolated.backend_type(module)(root, self.data / 'audit')

        def accepted(kind, reason):
            condition = dict(type=kind, status='True', reason=reason, observedGeneration=2)
            return dict(metadata=dict(generation=2), status=dict(conditions=[condition]))

        snapshot = dict(project=accepted('StageReady', 'StageProjectAccepted'),
                        stages=[accepted('Ready', 'StageAccepted') for _ in range(6 if module.DIFFERENT_DEPTH else 4)],
                        tasks=[accepted('StageReady', 'TaskAccepted') for _ in range(3)])
        raw = {'pass': True, 'authority': True}
        with patch.object(module.KubernetesBackend, 'native', return_value=raw):
            for group, field, value in [('project', 'reason', 'StageProjectAcceptanceUnverified'),
                                        ('stages', 'status', 'False'), ('tasks', 'observedGeneration', 1),
                                        ('stages', 'type', 'StageReady')]:
                with self.subTest(group=group, field=field):
                    pending = copy.deepcopy(snapshot)
                    obj = pending[group] if group == 'project' else pending[group][-1]
                    obj['status']['conditions'][0][field] = value
                    observed = backend.native(0, pending, 40, 2400)
                    self.assertFalse(observed['pass'])
                    self.assertFalse(observed['apiAccepted'])
                    self.assertEqual(raw, {'pass': True, 'authority': True})
            observed = backend.native(0, snapshot, 41, 2400)
            self.assertTrue(observed['pass'])
            self.assertTrue(observed['apiAccepted'])
            raw['pass'] = False
            self.assertFalse(backend.native(0, snapshot, 42, 2400)['pass'])

    def test_capacity_refusals_have_safe_diagnostics_and_never_retry(self):
        module = isolated.bind_module(self.target, self.binding)
        root = self.data / 'run'
        root.mkdir(mode=0o700)
        backend = isolated.backend_type(module)(root, self.data / 'audit')
        with patch.object(backend, 'preflight'), patch.object(backend, 'setup'), \
             patch.object(backend, 'window') as window, patch.object(backend, 'rollback') as rollback:
            for failure, code in [(module.Failure('host free floor/margin'), 'host-capacity'),
                                  (module.Refusal('host floor plus margin refused before write'), 'host-capacity'),
                                  (module.Failure('capacity floor/margin: /var/log'), 'guest-capacity'),
                                  (module.Refusal('artifact budget refused before write'), 'artifact-budget'),
                                  (module.Failure('host free floor/margin: private data'), None)]:
                window.reset_mock()
                rollback.reset_mock()
                window.side_effect = failure
                result = isolated.experiment(backend)
                self.assertEqual(result['state'], 'FAIL')
                self.assertEqual(result.get('errorCode'), code)
                self.assertNotIn('private data', json.dumps(result))
                window.assert_called_once()
                rollback.assert_called_once_with(60)

    def test_setup_authenticates_actual_ready_manager_before_admission(self):
        module = isolated.bind_module(self.target, self.binding)
        root = self.data / 'run'
        root.mkdir(mode=0o700)
        backend = isolated.backend_type(module)(root, self.data / 'audit')
        backend.identities[0] = 'namespace-uid'
        pod = dict(metadata=dict(uid='new-pod-uid', labels={'app': 'manager'}),
                   spec=dict(containers=[dict(image=module.image('manager'))]),
                   status=dict(phase='Running', containerStatuses=[dict(ready=True,
                               state={'running': {'startedAt': 'actual'}}, imageID='wrong')]))
        with patch.object(module.KubernetesBackend, '_setup'), patch.object(backend, 'get', return_value={'items': [pod]}):
            with backend.bound(backend.clock()+10):
                with self.assertRaises(module.Failure):
                    backend._setup(0, backend.clock()+8)
                self.assertFalse(backend.admitted)
                pod['status']['containerStatuses'][0]['imageID'] = module.image('manager')
                backend._setup(0, backend.clock()+8)
        receipt = json.loads((root / 'manager-authentication-0.json').read_text())
        self.assertEqual(receipt['podUID'], 'new-pod-uid')
        self.assertTrue(receipt['ready'])

    @unittest.skipUnless(os.environ.get('TIDE_ISOLATED_AUDIT'), 'requires the explicitly built bound reader')
    def test_bound_reader_real_collector_and_cli_replay(self):
        import test_runtime
        audit = os.environ['TIDE_ISOLATED_AUDIT']
        binding = json.loads(run.Processes().call([audit, '--expected-source-binding'], seconds=8, limit=16384))
        self.target.update(applicationSource=binding['applicationSource'], managerImage=binding['managerImage'])
        (self.data / 'testdata/causal-source-binding.json').write_bytes(run.raw(binding))
        module = isolated.bind_module(self.target, binding)
        # Reuse the existing genuine native fixture producer, retained history,
        # finance/stale-prerequisite controls, CAS reconstruction and CLI replay.
        # Fixture namespace substitution is confined to that offline test.
        env = {'TIDE_TEST_AUDIT': audit, 'TIDE_TEST_PROOF': os.environ.get('TIDE_ISOLATED_PROOF', '')}
        with patch.object(test_runtime, 'run', module), patch.dict(os.environ, env):
            test_runtime.ConcreteBackendIntegration.test_full_native_pipe_collector_and_audit_positive_then_stale_ref_negative(self)


if __name__ == '__main__':
    unittest.main()
