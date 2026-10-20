import copy
import json
import os
import pathlib
import shutil
import tempfile
import unittest
from unittest.mock import patch

import isolated
import run


class IsolatedControls(unittest.TestCase):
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
        backend.window = lambda *args: {'pass': False, 'collectionComplete': False}
        self.assertEqual(isolated.experiment(backend)['state'], 'FAIL')
        backend.rollback = lambda *args: (_ for _ in ()).throw(run.Failure('rollback failed'))
        self.assertEqual(isolated.experiment(backend)['rollback'], 'FAILED')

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
