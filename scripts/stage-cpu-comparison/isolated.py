#!/usr/bin/env python3
"""One finite admission diagnostic on an explicitly bound isolated target.

Import and the default command are inert. The retained-cluster module and its
authorization are never modified. A fresh module copy reuses its bounded
capture, history, CAS, exact cuts, finance and canonical audit implementation.
"""
import argparse
import copy
import hashlib
import json
import pathlib
import re
import signal
import types

import run as legacy

HERE = pathlib.Path(__file__).resolve().parent
DEPTH_RUNS = ('different-depth', 'different-depth-gated')


def package_hashes():
    return {str(p.relative_to(HERE)): legacy.sha(p.read_bytes())
            for p in sorted(HERE.rglob('*'))
            if p.is_file() and '__pycache__' not in p.parts}


def reader_flags():
    """Compile the exact seven file digests without changing the retained replay reader."""
    canonical = json.loads((HERE / 'testdata/causal-source-binding.json').read_bytes())
    package = 'github.com/jsquirrelz/tide/test/qualification/stagecpu/nativeaudit'
    flags = []
    for path in sorted(canonical['files']):
        first, *rest = pathlib.Path(path).stem.split('_')
        variable = first + ''.join(word.title() for word in rest) + 'SHA'
        flags.append(f'-X {package}.{variable}={legacy.sha((HERE.parent.parent / path).read_bytes())}')
    return ' '.join(flags)


def validate_target(target, binding):
    keys = {'context', 'kubeconfig', 'node', 'nodeUID', 'containerID',
            'startedAt', 'memoryBytes', 'cpu', 'namespaces', 'projects',
            'applicationSource', 'managerImage', 'managerConfigID', 'dataDirectory'}
    if (not isinstance(target, dict) or set(target) - {'topology', 'workbench', 'supportImages'} != keys or
            target.get('topology', 'same-depth') not in ('same-depth', 'same-depth-nested', *DEPTH_RUNS)):
        raise legacy.Failure('isolated target schema differs')
    if 'supportImages' in target:
        support = target['supportImages']
        if not isinstance(support, dict) or set(support) != set(legacy.PINS) - {'manager', 'dashboard'}:
            raise legacy.Failure('incomplete isolated support images')
        for role, pin in support.items():
            if (not isinstance(pin, dict) or set(pin) != {'image', 'configID'} or
                    not re.fullmatch(r'docker\.io/library/tide-candidate-'+role+r'@sha256:[0-9a-f]{64}', str(pin['image'])) or
                    not re.fullmatch(r'sha256:[0-9a-f]{64}', str(pin['configID']))):
                raise legacy.Failure('invalid isolated image binding: '+role)
    if 'workbench' in target:
        ports = target['workbench']
        if (not isinstance(ports, dict) or set(ports) != {'debugPort', 'dashboardPort', 'image', 'configID'} or
                any(type(ports[k]) is not int or not 0 < ports[k] < 65536 for k in ('debugPort', 'dashboardPort')) or
                ports['debugPort'] == ports['dashboardPort'] or
                not re.fullmatch(r'docker\.io/library/tide-candidate-dashboard@sha256:[0-9a-f]{64}', str(ports['image'])) or
                not re.fullmatch(r'sha256:[0-9a-f]{64}', str(ports['configID']))):
            raise legacy.Failure('private workbench ports and immutable dashboard identity required')
    if target['cpu'] != 4 or target['memoryBytes'] != 6 * 1024**3:
        raise legacy.Failure('isolated quota differs')
    if not target['context'].startswith('kind-tide-isolated-uix-') or target['node'] != target['context'][5:] + '-control-plane':
        raise legacy.Failure('isolated node/context differs')
    for key, pattern in [('nodeUID', r'[0-9a-f-]{36}'),
                         ('containerID', r'[0-9a-f]{64}'),
                         ('applicationSource', r'[0-9a-f]{40}'),
                         ('managerImage', r'docker\.io/library/tide-candidate-manager@sha256:[0-9a-f]{64}'),
                         ('managerConfigID', r'sha256:[0-9a-f]{64}'),
                         ('startedAt', r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+Z')]:
        if not isinstance(target[key], str) or not re.fullmatch(pattern, target[key]):
            raise legacy.Failure('isolated identity invalid: ' + key)
    for key in ['kubeconfig', 'dataDirectory']:
        path = pathlib.Path(target[key])
        if not path.is_absolute() or path.is_symlink() or '..' in path.parts:
            raise legacy.Failure('isolated path invalid')
    for key, prefix in [('namespaces', 'stage-isolated-uix-'), ('projects', 'repository-a02-isolated-uix-')]:
        values = target[key]
        if not isinstance(values, list) or len(values) != 2 or len(set(values)) != 2 or any(not isinstance(v, str) or not re.fullmatch(prefix + r'[a-z0-9-]+', v) or len(v) > 63 for v in values):
            raise legacy.Failure('isolated fixture identities differ')
    canonical = json.loads((HERE / 'testdata/causal-source-binding.json').read_text())
    current_files = {path: legacy.sha((HERE.parent.parent / path).read_bytes()) for path in canonical['files']}
    # Historical offline replay carries its original binding. Live execution
    # independently verifies every compiled digest against the checkout.
    if (set(binding) != set(canonical) or binding['files'] not in (canonical['files'], current_files) or
            binding['applicationSource'] != target['applicationSource'] or
            binding['managerImage'] != target['managerImage']):
        raise legacy.Failure('compiled reader/source/image binding differs')
    return copy.deepcopy(target)


def dashboard_rules():
    """Use the shipped permissions, limited to this fixture namespace."""
    import yaml
    chart = HERE.parent.parent / 'charts/tide'
    rendered = legacy.Processes().call(
        ['helm', 'template', 'isolated', str(chart), '--set', 'dashboard.enabled=true',
         '--show-only', 'templates/dashboard-rbac.yaml'], seconds=15, limit=131072)
    roles = [o for o in yaml.safe_load_all(rendered) if o and o['kind'] == 'ClusterRole']
    if (len(roles) != 1 or not roles[0].get('rules') or
            any(not set(rule['verbs']) <= {'get', 'list', 'watch'} for rule in roles[0]['rules'])):
        raise legacy.Failure('expected one read-only dashboard role')
    return roles[0]['rules']


def bind_module(target, binding):
    target = validate_target(target, binding)
    data = pathlib.Path(target['dataDirectory'])
    if json.loads((data / 'testdata/causal-source-binding.json').read_text()) != binding:
        raise legacy.Failure('isolated native binding file differs')
    expected = {p.name: p.read_bytes() for p in (HERE / 'testdata').iterdir() if p.is_file() and p.name != 'causal-source-binding.json'}
    if {p.name: p.read_bytes() for p in (data / 'testdata').iterdir() if p.is_file() and p.name != 'causal-source-binding.json'} != expected:
        raise legacy.Failure('isolated fixture payload differs')
    module = types.ModuleType('tide_isolated_runtime')
    module.__file__ = str(HERE / 'run.py')
    exec(compile((HERE / 'run.py').read_bytes(), module.__file__, 'exec'), module.__dict__)
    module.HERE = data
    module.DIFFERENT_DEPTH = target.get('topology') in DEPTH_RUNS
    module.WORKBENCH = target.get('workbench')
    for key, constant in [('context', 'CONTEXT'), ('kubeconfig', 'KUBECONFIG'),
                          ('node', 'NODE'), ('nodeUID', 'NODE_UID'),
                          ('containerID', 'CONTAINER'), ('startedAt', 'STARTED_AT'),
                          ('memoryBytes', 'MEMORY'), ('namespaces', 'NAMESPACES'),
                          ('projects', 'PROJECTS')]:
        setattr(module, constant, copy.deepcopy(target[key]))
    module.PINS['manager'] = target['managerImage'].split('@sha256:')[1]
    module.ISOLATED_MANAGER_CONFIG_ID = target['managerConfigID']
    module.SUPPORT_IMAGES = target.get('supportImages', {})
    for role, pin in module.SUPPORT_IMAGES.items():
        module.PINS[role] = pin['image'].split('@sha256:')[1]
    prompt = {'different-depth-gated': 'PARALLEL_GATED_ROOT',
              'same-depth-nested': 'PARALLEL_NESTED_ROOT'}.get(target.get('topology'))
    if module.SUPPORT_IMAGES or prompt:
        original_project = module.project

        def project(index):
            value = original_project(index)
            if module.SUPPORT_IMAGES:
                value['spec']['subagent']['image'] = module.image('worker')
            if prompt:
                value['spec']['outcomePrompt'] = prompt
            return value

        module.project = project
    if module.WORKBENCH:
        module.PINS['dashboard'] = module.WORKBENCH['image'].split('@sha256:')[1]
        module.DASHBOARD_RULES = dashboard_rules()
    original_resources = module.resources

    def resources(index):
        values = original_resources(index)
        manager = next(v for v in values if v['kind'] == 'Deployment' and v['metadata']['name'] == 'manager')
        args = manager['spec']['template']['spec']['containers'][0]['args']
        if module.WORKBENCH:
            args.remove('--development-stage-runtime')
            args.extend(['--stage-admission-enabled=true', '--stage-dispatch-enabled=true'])
            dashboard = next(v['spec']['template']['spec'] for v in values
                             if v['kind'] == 'Deployment' and v['metadata']['name'] == 'dashboard')
            name, ns = 'tide-dashboard', module.NAMESPACES[index]
            dashboard['serviceAccountName'] = name
            dashboard['containers'][0]['volumeMounts'][0]['readOnly'] = True
            group = 'rbac.authorization.k8s.io'
            metadata = dict(namespace=ns, name=name)
            values[1:1] = [
                dict(apiVersion='v1', kind='ServiceAccount', metadata=metadata),
                dict(apiVersion=group+'/v1', kind='Role', metadata=metadata, rules=module.DASHBOARD_RULES),
                dict(apiVersion=group+'/v1', kind='RoleBinding', metadata=metadata,
                     roleRef=dict(apiGroup=group, kind='Role', name=name),
                     subjects=[dict(kind='ServiceAccount', name=name, namespace=ns)])]
        args.append('--zap-log-level=debug')
        return values

    module.resources = resources
    return module


def live_source(snapshot):
    """Bind a browser visit to a currently running executor from the API capture."""
    project = snapshot['project']['metadata']
    gated = snapshot['project'].get('spec', {}).get('outcomePrompt') == 'PARALLEL_GATED_ROOT'
    for task in snapshot.get('tasks') or []:
        # Preselect the worktree inspection branch before the single visit.
        # API list order can otherwise select the short write-only branch.
        if gated and task.get('spec', {}).get('stageRef', {}).get('childKey') != 'first':
            continue
        execution = task.get('status', {}).get('stageExecution') or {}
        job = execution.get('jobUID')
        if not job or execution.get('finishedAt') or execution.get('ownerUID') != task['metadata']['uid']:
            continue
        for pod in snapshot.get('pods') or []:
            meta = pod['metadata']
            if pod.get('status', {}).get('phase') != 'Running' or meta['namespace'] != project['namespace']:
                continue
            executors = [c for c in pod['status'].get('containerStatuses', []) if c['name'] == 'subagent']
            if len(executors) != 1 or not executors[0].get('state', {}).get('running', {}).get('startedAt'):
                continue
            if any(o.get('kind') == 'Job' and o.get('uid') == job and o.get('name') == execution['jobName']
                   and o.get('controller') is True for o in meta.get('ownerReferences', [])):
                return dict(project=project['name'], projectUid=project['uid'], namespace=project['namespace'],
                            kind='Task', resource=task['metadata']['name'], uid=execution['ownerUID'],
                            job=execution['jobName'], jobUid=job, pod=meta['name'], podUid=meta['uid'],
                            container='subagent')


def matches_stream(visit, roles):
    if not visit:
        return False
    fields, evidence = visit['fields'], visit['evidence']
    first, last = evidence.get('first'), evidence.get('last')
    if (fields.get('container') != 'subagent' or not first or not last or
            evidence['exceptions'] or evidence['mutations'] or evidence['httpErrors'] or
            not (0 < first['lines'] < last['lines'] <= 1000 and 0 < first['frames'] < last['frames'] and
                 first['last'] <= first['time'] < last['last'] <= last['time']) or
            any(v['width'] != v['scrollWidth'] for v in (first, last))):
        return False
    # Pod timestamps have second precision. Require the first sample while
    # the real container ran and the new log timestamp within its final second.
    return any(r['Kind'] == 'executor' and r['OwnerUID'] == fields['uid'] and r['JobUID'] == fields['jobUid']
               and r['PodUID'] == fields['podUid'] and r['Started'] <= first['last'] <= first['time'] < r['Finished']
               and last['last'] < r['Finished'] + 1 for r in roles)


def current_acceptance(snapshot):
    """Native receipts can precede the API observations for this same cut."""
    def accepted(resource, kind, reason):
        generation = resource['metadata']['generation']
        conditions = [c for c in resource.get('status', {}).get('conditions', []) if c['type'] == kind]
        return (len(conditions) == 1 and conditions[0]['status'] == 'True' and
                conditions[0]['reason'] == reason and conditions[0].get('observedGeneration') == generation)

    return (accepted(snapshot['project'], 'StageReady', 'StageProjectAccepted') and
            all(accepted(s, 'Ready', 'StageAccepted') for s in snapshot['stages']) and
            all(accepted(t, 'StageReady', 'TaskAccepted') for t in snapshot['tasks']))


def backend_type(module):
    class IsolatedBackend(module.KubernetesBackend):
        visit = None

        def stream_started(self, fields):
            # Running includes cold interpreter startup. Use one discarded
            # byte only to schedule the single browser visit. Proof still
            # requires live DOM and SSE growth on the exact native interval.
            return bool(self.kubectl('logs', '-n', fields['namespace'], fields['pod'],
                                     '-c', fields['container'], '--tail=1', '--limit-bytes=1', seconds=8))

        def native(self, index, snapshot, sequence, deadline, phase='bounded-observation'):
            if module.WORKBENCH and phase == 'bounded-observation' and not self.visit and deadline - self.clock() > 45:
                fields = live_source(snapshot)
                if fields:
                    request = module.raw(dict(module.WORKBENCH, fields=fields))
                    try:
                        evidence = None
                        if self.stream_started(fields):
                            evidence = json.loads(self.processes.call(
                                ['node', str(HERE / 'workbench.mjs')], input_bytes=request, seconds=35, limit=16384))
                            if not isinstance(evidence, dict):
                                raise ValueError('invalid workbench observation')
                    except (module.Failure, ValueError) as error:
                        # Retain browser failure independently. Native history
                        # and finance must still complete in the original window.
                        evidence = {'errorType': type(error).__name__}
                    if evidence is not None:
                        self.visit = dict(fields=fields, evidence=evidence, sequence=sequence, finishedAt=self.clock())
                        self.retain('workbench-' + str(index) + '.json', module.raw(self.visit))
            result = super().native(index, snapshot, sequence, deadline, phase)
            if result['pass']:
                # Keep the original native report. The enclosing observer can
                # wait for convergence only within its existing deadline.
                ready = current_acceptance(snapshot)
                result = {**result, 'apiAccepted': ready, 'pass': ready}
            if module.WORKBENCH:
                result['liveStream'] = matches_stream(self.visit, snapshot['roles'])
            return result

        def _preflight(self):
            self.verify(4)
            self.capacity()
            for ns in module.NAMESPACES:
                if json.loads(self.kubectl('get', 'namespace', ns, '--ignore-not-found', '-o', 'json') or b'null') is not None:
                    raise module.Failure('fresh namespace already exists')
            for kind in ['mutatingwebhookconfigurations', 'validatingwebhookconfigurations']:
                for configuration in self.get(kind)['items']:
                    for hook in configuration.get('webhooks', []):
                        relevant = any(any(g in ['*', 'tideproject.k8s'] for g in rule.get('apiGroups', [])) and any(r in ['*', '*/*', 'projects', 'projects/*', 'stages', 'stages/*', 'tasks', 'tasks/*'] for r in rule.get('resources', [])) for rule in hook.get('rules', []))
                        if relevant and any(module.selector_matches(hook.get('namespaceSelector', {}), module.resources(i)[0]['metadata']['labels']) for i in range(2)):
                            raise module.Failure('admission configuration matches fresh namespace')
            for role in module.PINS:
                image = json.loads(self.processes.call(['docker', 'exec', module.CONTAINER, 'crictl', 'inspecti', module.image(role)], seconds=20))
                if not any('@sha256:' + module.PINS[role] in v for v in image.get('status', {}).get('repoDigests', [])):
                    raise module.Failure('current CRI digest missing')
                if role == 'manager' and image['status']['id'] != module.ISOLATED_MANAGER_CONFIG_ID:
                    raise module.Failure('manager config identity differs')
                if role == 'dashboard' and module.WORKBENCH and image['status']['id'] != module.WORKBENCH['configID']:
                    raise module.Failure('dashboard config identity differs')
                if role in module.SUPPORT_IMAGES and image['status']['id'] != module.SUPPORT_IMAGES[role]['configID']:
                    raise module.Failure(role+' config identity differs')
            if not self.audit.is_file():
                raise module.Failure('built native audit missing')

        def _setup(self, index, deadline):
            super()._setup(index, deadline)
            pods = self.get('pods', module.NAMESPACES[index])['items']
            self.authenticate_pod(index, pods, 'manager', module.ISOLATED_MANAGER_CONFIG_ID)
            if module.WORKBENCH:
                self.authenticate_pod(index, pods, 'dashboard', module.WORKBENCH['configID'])

        def authenticate_pod(self, index, pods, role, config_id):
            candidates = [v for v in pods if v['metadata'].get('labels', {}).get('app') == role]
            if len(candidates) != 1:
                raise module.Failure('new '+role+' Pod identity ambiguous')
            pod = candidates[0]
            containers = pod['spec']['containers']
            states = pod.get('status', {}).get('containerStatuses', [])
            expected = module.image(role)
            allowed_ids = {expected, config_id, expected.split('@')[0]+'@'+config_id}
            if role == 'dashboard' and (pod['spec'].get('serviceAccountName') != 'tide-dashboard' or
                    not any(v.get('mountPath') == '/workspaces' and v.get('readOnly') is True
                            for c in containers for v in c.get('volumeMounts', []))):
                raise module.Failure('read-only dashboard identity differs')
            if (len(containers) != 1 or containers[0]['image'] != expected or
                    len(states) != 1 or states[0].get('ready') is not True or
                    not states[0].get('state', {}).get('running') or
                    states[0].get('imageID') not in allowed_ids or
                    pod.get('status', {}).get('phase') != 'Running' or not pod['metadata'].get('uid')):
                raise module.Failure('new ready '+role+' image identity differs')
            self.retain(role+'-authentication-' + str(index) + '.json', module.raw(dict(
                namespaceUID=self.identities[index], podUID=pod['metadata']['uid'],
                expectedImage=expected, actualImageID=states[0]['imageID'], ready=True)))

        def rollback(self, seconds):
            # No CPU mutation is made in this single-window diagnostic.
            with self.bound(self.clock() + seconds):
                self.verify(4)

    return IsolatedBackend


def capacity_error_code(error):
    # The bound runtime has its own Failure class. Only expose known,
    # fixed messages, including when storage prevents the final receipt.
    if len(error.args) != 1 or not isinstance(error.args[0], str):
        return None
    message = error.args[0]
    if message in ('host free floor/margin', 'host floor plus margin refused before write'):
        return 'host-capacity'
    if message in ('capacity floor/margin: /', 'capacity floor/margin: /var/local-path-provisioner',
                   'capacity floor/margin: /var/log'):
        return 'guest-capacity'
    if message == 'artifact budget refused before write':
        return 'artifact-budget'
    return None


def experiment(backend):
    result = dict(state='FAIL', windows=[], requirementsCompleted=[], fullGoalComplete=False)
    try:
        backend.preflight()
        backend.setup(0, 300)
        deadline = backend.clock() + 2400
        outcome = backend.window(0, deadline)
        result['windows'].append(outcome)
        if (backend.clock() > deadline or outcome.get('collectionComplete') is not True or
                outcome.get('originalDeadline') != deadline or type(outcome.get('pass')) is not bool or
                (not outcome['pass'] and outcome.get('observerBudgetExhausted') is not True)):
            raise legacy.Failure('original window incomplete or deadline violated')
        result['state'] = 'PASS' if outcome['pass'] and outcome.get('liveStream', True) else 'FAIL'
    except BaseException as error:
        result['errorType'] = type(error).__name__
        code = capacity_error_code(error)
        if code:
            result['errorCode'] = code
    finally:
        try:
            backend.rollback(60)
            result['rollback'] = 'verified4CPU6GiB'
        except BaseException as error:
            result.update(state='FAIL', rollback='FAILED', rollbackErrorType=type(error).__name__)
    return result


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('mode', nargs='?', choices=['plan', 'reader-flags', 'execute'], default='plan')
    for key in ['target', 'authorization', 'qualification', 'audit', 'root']:
        parser.add_argument('--' + key)
    args = parser.parse_args(argv)
    if args.mode == 'reader-flags':
        print(reader_flags())
        return 0
    if args.mode == 'plan':
        print(json.dumps(dict(mode='INERT', setupSeconds=300, observerSeconds=2400,
                              cpu=4, memoryBytes=6*1024**3, packageHashes=package_hashes())))
        return 0
    if not all(getattr(args, key) for key in ['target', 'authorization', 'qualification', 'audit', 'root']):
        raise legacy.Failure('explicit isolated execution inputs required')
    target = json.loads(pathlib.Path(args.target).read_bytes())
    audit = pathlib.Path(args.audit).resolve()
    processes = legacy.Processes()
    binding = json.loads(processes.call([str(audit), '--expected-source-binding'], seconds=8, limit=16384))
    validate_target(target, binding)
    if target.get('topology') in DEPTH_RUNS and 'workbench' not in target:
        raise legacy.Failure('different-depth execution requires a live workbench observer')
    repo = HERE.parent.parent
    for path, digest in binding['files'].items():
        if hashlib.sha256((repo / path).read_bytes()).hexdigest() != digest:
            raise legacy.Failure('canonical source file changed')
    expected = dict(approved=True, target=target, packageHashes=package_hashes(),
                    auditSHA256=legacy.sha(audit.read_bytes()), causalSource=binding,
                    setupSeconds=300, observerSeconds=2400, admissions=1,
                    artifactBudgetBytes=2*1024**3)
    module = bind_module(target, binding)
    if module.WORKBENCH:
        expected['dashboardRulesSHA256'] = legacy.sha(legacy.raw(module.DASHBOARD_RULES))
    if json.loads(pathlib.Path(args.authorization).read_bytes()) != expected:
        raise legacy.Failure('authorization differs from exact isolated inputs')
    qualification = json.loads(pathlib.Path(args.qualification).read_bytes())
    if (qualification.get('packageHashes') != expected['packageHashes'] or
            qualification.get('auditSHA256') != expected['auditSHA256'] or
            any(qualification.get(k) is not True for k in ['fullNativePositive', 'materialNegatives', 'runtimeBackendOffline', 'isolatedControls'])):
        raise legacy.Failure('isolated source qualification incomplete')
    root = pathlib.Path(args.root)
    if root.exists():
        raise legacy.Failure('execution root must be fresh')
    root.mkdir(mode=0o700)
    backend = backend_type(module)(root, audit)

    def interrupt(*unused):
        raise KeyboardInterrupt()

    old = signal.signal(signal.SIGTERM, interrupt)
    try:
        result = experiment(backend)
    finally:
        signal.signal(signal.SIGTERM, old)
    try:
        backend.retain('terminal-result.json', module.raw(result))
        backend.retain('processes.json', module.raw(backend.processes.receipts))
    except module.Refusal as error:
        result['finalReceiptPersisted'] = False
        code = capacity_error_code(error)
        if code:
            result['finalReceiptErrorCode'] = code
    print(json.dumps(result, sort_keys=True))
    return 0 if result['state'] == 'PASS' else 1


if __name__ == '__main__':
    raise SystemExit(main())
