#!/usr/bin/env python3
"""Live A18/A19 qualification through the shipping chart and the `tide` CLI.

Import and the default command are inert. `execute` needs an explicit cluster
identity and refuses to run when it does not match. No model is called: Stage
work uses the reviewed deterministic endpoint from ../stage-cpu-comparison,
served through the flow hold layer, and legacy work uses the shipping
stub-subagent image. See README.md.
"""
import argparse
import base64
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import secrets
import select
import signal
import subprocess
import sys
import threading
import time

HERE = pathlib.Path(__file__).resolve().parent
REPO = HERE.parent.parent
# The shared package is content addressed, so importing it must leave no trace.
sys.dont_write_bytecode = True
sys.path.insert(0, str(HERE.parent / 'stage-cpu-comparison'))
import run as shared  # noqa: E402

_spec = importlib.util.spec_from_file_location('qualification_fixture_holds', HERE.parent / 'stage-qualification-failure/fault_server.py')
fixture = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(fixture)

Failure = shared.Failure


class Unavailable(Failure):
    """An observation could not be read. Only a bounded wait may try it again."""


class Stopped(Failure):
    """The run was halted. A wait reports this, not its own timeout."""


class CommandFailed(Failure):
    """A command that had to succeed refused. Its exit status and output tail are recorded as evidence."""


class Mismatch(Failure):
    """An observation differs from its record. The evidence keeps both sides and each changed field."""

    def __init__(self, message, before, after):
        super().__init__(message)
        changed = differences(before, after)
        self.record = dict(before=bounded(before), after=bounded(after), differenceCount=len(changed),
                           differences=[{**d, 'before': bounded(d['before']), 'after': bounded(d['after'])}
                                        for d in changed[:DIFFERENCE_LIMIT]])


ABSENT = '<absent>'


def differences(before, after, path=''):
    """Each changed leaf by its dotted path. Lists of one length compare by index; a missing key is ABSENT."""
    if isinstance(before, dict) and isinstance(after, dict):
        result = []
        for key in sorted(set(before) | set(after), key=str):
            result += differences(before.get(key, ABSENT), after.get(key, ABSENT), f'{path}.{key}' if path else str(key))
        return result
    if isinstance(before, list) and isinstance(after, list) and len(before) == len(after):
        return [d for i, (b, a) in enumerate(zip(before, after)) for d in differences(b, a, f'{path}[{i}]')]
    return [] if before == after else [dict(path=path, before=before, after=after)]


def bounded(value):
    """A value small enough to keep, or else its digest and size."""
    data = shared.raw(value)
    return value if len(data) < VALUE_LIMIT else dict(sha256=shared.sha(data), bytes=len(data))


def same(message, before, after):
    """Fail with both sides and their differences when an observation no longer matches its record."""
    if before != after:
        raise Mismatch(message, before, after)


ROLES = ('manager', 'dashboard', 'worker', 'credproxy', 'push', 'reporter', 'import', 'stub', 'git-http')
# The first configuration carries the import. Each one interrupts a fresh
# executor, since a settled one proves nothing about recovery.
CONFIGURATIONS = (('admission-off', False, True), ('dispatch-off', True, False), ('both-off', False, False))
SOURCE, RUNNING, IMPORTED = 'legacy-source', 'legacy-running', 'stage-imported'
HOLDS = tuple(f'legacy-hold-{n}' for n in range(1, len(CONFIGURATIONS) + 2))
SLOTS = ('plannerExecution', 'verificationExecution', 'stageExecution', 'stageCheckExecution')
TOTAL_SECONDS = 5400
STEP_SECONDS = 600
ROLLOUT_SECONDS = 120
# Bound of one manager log read; a longer output fails the read rather than losing its head.
MANAGER_LOG_LIMIT = 32 * 1024**2
# Longer than the controllers' 30 second poll, so a suppressed dispatch had
# at least one complete opportunity to appear. Bound to that backstop: it can
# shrink (--quiet-seconds) once no controller relies on a periodic requeue.
QUIET_SECONDS = 40
# A wait reads again on the first watched change in its namespace, or after
# POLL_SECONDS without one, and never sooner than READ_GAP_SECONDS after its last read.
POLL_SECONDS = 2
READ_GAP_SECONDS = .5
# Cleanup's Project accounting and namespace removal each wait at most CLEANUP_WAIT_SECONDS, and
# CLEANUP_SECONDS holds both whole with the reads and deletes around them. The cluster-scoped
# retirement after the namespace is gone has its own deadline: sweep-4fb644c0 A04's two waits took
# 265 of a shared 300 s and left the next list read 19 s, which it missed.
CLEANUP_WAIT_SECONDS = 180
CLEANUP_SECONDS = 2 * CLEANUP_WAIT_SECONDS + 60
# A cleanup read gets this long per attempt and this many attempts, so one late answer from a loaded
# API server costs a retry rather than the cleanup.
CLEANUP_READ_SECONDS = 60
CLEANUP_READ_ATTEMPTS = 3
# A wait that names its Project also fails once that Project's work shows no change
# for STALL_SECONDS: over three 45 s steps, and over one manager restart.
STALL_SECONDS = 150
# Declared holds that wait on capacity or a Lease shared with every other Project in the namespace.
SHARED_HOLDS = ('ExecutorCapacityFull', 'StageExecutorCapacityFull', 'VerifierCapacityFull', 'EndpointCapacityExhausted', 'LeaseContended')
# A held legacy executor's wall-clock cap.
HOLD_WALL_SECONDS = 3600
# The opt-in workbench hold, and the part of the held executor's cap it leaves
# for the rest of the run: it ends early rather than outlive that executor.
HOLD_SECONDS = 2400
HOLD_MARGIN_SECONDS = 600
EVIDENCE_LIMIT = 512 * 1024
# Bytes of combined output a refused command keeps in the evidence.
COMMAND_TAIL = 2000
# What a mismatch keeps: serialized bytes per value, and changed fields.
VALUE_LIMIT = 4096
DIFFERENCE_LIMIT = 50
CLUSTER_PATHS = {
    'ClusterRole': '/apis/rbac.authorization.k8s.io/v1/clusterroles/',
    'ClusterRoleBinding': '/apis/rbac.authorization.k8s.io/v1/clusterrolebindings/',
    'MutatingWebhookConfiguration': '/apis/admissionregistration.k8s.io/v1/mutatingwebhookconfigurations/',
    'ValidatingWebhookConfiguration': '/apis/admissionregistration.k8s.io/v1/validatingwebhookconfigurations/',
}
# One list read of every kind in CLUSTER_PATHS. A release renders 30-odd cluster-scoped
# objects; reading each by name cost one kubectl process per object at install,
# adoption and cleanup (about 1.5 s each on a loaded host).
CLUSTER_LIST = 'clusterroles,clusterrolebindings,mutatingwebhookconfigurations,validatingwebhookconfigurations'
# A fixture Pod has nothing to drain: its namespace goes without the default 30 s grace.
FIXTURE_GRACE_SECONDS = 1
# The overlay's readiness probe: the chart's 30 s unready tolerance (3 x 10 s), read every second,
# so a rollout is observed Ready within a second of it being ready rather than on a 10 s tick.
READINESS = dict(initialDelaySeconds=0, periodSeconds=1, failureThreshold=30)
TIDE_API = 'tideproject.k8s/v1alpha3'
RUN_LABEL = 'tide-qualification-run'


class Target:
    """Explicit cluster and image identity. Nothing falls back to ambient state."""

    def __init__(self, kubeconfig, context, node_uid, namespace, images, tide):
        self.kubeconfig, self.context, self.node_uid = str(kubeconfig), context, node_uid
        self.namespace, self.images, self.tide = namespace, dict(images), str(tide)
        if not pathlib.Path(self.kubeconfig).is_absolute() or not pathlib.Path(self.tide).is_absolute():
            raise Failure('kubeconfig and tide must be absolute paths')
        if not context:
            raise Failure('context is required')
        if not re.fullmatch(r'[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}', node_uid):
            raise Failure('node UID is malformed')
        # The release reuses this name, and the chart shortens names that
        # already contain its own.
        if not re.fullmatch(r'tide-[a-z0-9]([a-z0-9-]{0,22}[a-z0-9])?', namespace):
            raise Failure('namespace must match tide-<name> with at most 24 characters after the prefix')
        if set(self.images) != set(ROLES):
            raise Failure('images must bind exactly: ' + ', '.join(ROLES))
        for role, ref in self.images.items():
            if not re.fullmatch(r'[a-z0-9][a-z0-9./_:-]*@sha256:[0-9a-f]{64}', ref):
                raise Failure('image must be pinned by digest: ' + role)

    def public(self):
        return dict(context=self.context, nodeUID=self.node_uid, namespace=self.namespace, images=self.images)


# ---------------------------------------------------------------- manifests

def chart_image(ref):
    """The chart joins repository and tag with a colon, so a split digest stays pinned."""
    repository, digest = ref.rsplit(':', 1)
    return dict(repository=repository, tag=digest)


def chart_values(target, admission, dispatch, dashboard=True):
    """dashboard=False leaves out the dashboard Deployment, Service and RBAC: only a driver that reads it pays for its Pod."""
    image = {role: chart_image(ref) for role, ref in target.images.items()}
    return dict(
        stageAdmissionEnabled=admission, stageDispatchEnabled=dispatch,
        controllerManager=dict(manager=dict(image=image['manager'], env=dict(watchNamespace=target.namespace))),
        dashboard=dict(enabled=dashboard, image=image['dashboard']),
        images=dict(credProxy=image['credproxy'], tidePush=image['push'], tideReporter=image['reporter'],
                    tideImport=image['import'], stubSubagent=image['stub'],
                    tideLanggraph=image['worker'], tideLanggraphVerifier=image['worker']),
        # Legacy verification would call a paid provider. Stage verification
        # follows each Project's own policy instead of these levels.
        subagent=dict(defaults=dict(image=target.images['stub']),
                      verify=dict(posture='disabled')),
        budget=dict(reservePerDispatchCents=10),
        workspaces=dict(pvc=dict(size='1Gi', accessModes=['ReadWriteOnce'])))


def registry(namespace, max_concurrent=None):
    # The manager computes the digest and rejects one supplied by an operator.
    endpoint = {k: v for k, v in shared.endpoint(namespace).items() if k != 'digest'}
    if max_concurrent is not None:
        # Replacing the value keeps the canonical field order.
        endpoint['maxConcurrent'] = max_concurrent
    return json.dumps([endpoint], separators=(',', ':'))


def adapt(documents, namespace, ca, max_concurrent=None):
    """Apply the operator overlay the chart leaves open, and nothing else but READINESS on each probed container."""
    result, manager, hooks = [], 0, 0
    for value in documents:
        if not value:
            continue
        if value['apiVersion'].startswith('cert-manager.io/'):
            continue
        if value['kind'] in ('MutatingWebhookConfiguration', 'ValidatingWebhookConfiguration'):
            value['metadata'].get('annotations', {}).pop('cert-manager.io/inject-ca-from', None)
            for hook in value['webhooks']:
                hook['namespaceSelector'] = dict(matchLabels={'kubernetes.io/metadata.name': namespace})
                hook['clientConfig']['caBundle'] = ca
                hooks += 1
        if value['kind'] == 'Deployment':
            for c in value['spec']['template']['spec']['containers']:
                if 'readinessProbe' in c:
                    c['readinessProbe'].update(READINESS)
        if value['kind'] == 'Deployment' and value['metadata']['labels'].get('control-plane') == 'controller-manager':
            container = next(c for c in value['spec']['template']['spec']['containers'] if c['name'] == 'manager')
            container['env'].append(dict(name='TIDE_INFERENCE_ENDPOINTS', value=registry(namespace, max_concurrent)))
            manager += 1
        result.append(value)
    if manager != 1 or not hooks:
        raise Failure('chart render lacks the expected manager or webhooks')
    return result


def post_render(path):
    import yaml
    settings = json.loads(pathlib.Path(path).read_text())
    documents = adapt(yaml.safe_load_all(sys.stdin), settings['namespace'], settings['caBundle'], settings.get('maxConcurrent'))
    yaml.safe_dump_all(documents, sys.stdout, sort_keys=False)


def support_resources(target):
    """The reviewed repository and inference fixtures, bound to this namespace and these images."""
    namespaces = shared.NAMESPACES
    shared.NAMESPACES = (target.namespace, target.namespace)
    try:
        items = shared.resources(0)
    finally:
        shared.NAMESPACES = namespaces
    wanted = {('PersistentVolumeClaim', 'fixture-repo'), ('ConfigMap', 'stage-inference-fixture'),
              ('Deployment', 'repo'), ('Deployment', 'inference'), ('Service', 'repo'), ('Service', 'inference')}
    result = [v for v in items if (v['kind'], v['metadata']['name']) in wanted]
    if len(result) != len(wanted):
        raise Failure('shared fixture resources changed')
    for value in result:
        if value['kind'] != 'Deployment':
            continue
        spec = value['spec']['template']['spec']
        spec['serviceAccountName'] = 'default'
        spec['automountServiceAccountToken'] = False
        spec['terminationGracePeriodSeconds'] = FIXTURE_GRACE_SECONDS
        role = 'git-http' if value['metadata']['name'] == 'repo' else 'worker'
        for container in spec['containers'] + spec.get('initContainers', []):
            container.update(image=target.images[role], imagePullPolicy='IfNotPresent')
    return result


def fixture_layer(target, files, entry):
    """The reviewed fixtures, with files beside the reviewed endpoint and one of them serving inference.

    A layer adds files and replaces the launcher; it never replaces a reviewed file.
    """
    if entry not in files:
        raise Failure('fixture layer entry point is not one of its files')
    result = support_resources(target)
    config = next(v for v in result if v['kind'] == 'ConfigMap' and v['metadata']['name'] == 'stage-inference-fixture')
    if set(files) & set(config['data']):
        raise Failure('fixture layer would replace a reviewed fixture file')
    config['data'].update(files)
    inference = next(v for v in result if v['kind'] == 'Deployment' and v['metadata']['name'] == 'inference')
    container = inference['spec']['template']['spec']['containers'][0]
    if container.get('command') != ['python', '/script/launcher.py']:
        raise Failure('shared inference launcher changed')
    container['command'] = ['python', '/script/' + entry]
    return result


def hold_fixture_files():
    """The hold layer beside the reviewed endpoint. Its flow_server.py makes each executor request wait on a
    driver-released hold where the reviewed endpoint sleeps a fixed 12 or 17 seconds."""
    return {'fault_server.py': pathlib.Path(fixture.__file__).read_text(),
            'flow_server.py': (HERE.parent / 'stage-qualification-flow/flow_server.py').read_text()}


def repository_url(namespace):
    return f'http://repo.{namespace}.svc:8080/repo.git'


def tide_object(kind, name, namespace, spec, **labels):
    metadata = dict(name=name, namespace=namespace)
    if labels:
        metadata['labels'] = {'tideproject.k8s/' + k.replace('_', '-'): v for k, v in labels.items()}
    return dict(apiVersion=TIDE_API, kind=kind, metadata=metadata, spec=spec)


def stage_project(target, name, review=None):
    """One Stage with one Task. Its executor inspects through the inspect.executor hold, so it outlasts a rollout."""
    spec = json.loads((HERE.parent / 'stage-cpu-comparison/testdata/current-project-spec.json').read_text())
    url = repository_url(target.namespace)
    spec.update(outcomePrompt='PARALLEL_DEPTH_FIRST', targetRepo=url)
    spec['git'] = dict(repoURL=url, credsSecretRef='git-fixture', baseRef='main')
    spec['subagent']['image'] = target.images['worker']
    spec['stageDefaults']['verification'].update(
        commands=['test "$(cat first.txt)" = "fixture first"'], requiredArtifacts=['first.txt'])
    if review is not None:
        del spec['git']['baseRef']
        spec['stageRootManifest'] = review
    return tide_object('Project', name, target.namespace, spec)


def legacy_source(target):
    """A pre-Stage manifest: no topologyMode, completed by the stub cascade."""
    url = repository_url(target.namespace)
    return tide_object('Project', SOURCE, target.namespace, dict(
        schemaRevision='v1alpha3', targetRepo=url, git=dict(repoURL=url, credsSecretRef='git-fixture', baseRef='main'),
        budget=dict(absoluteCapCents=500), subagent=dict(image=target.images['stub'], model='stub'),
        gates=dict(milestone='auto', phase='auto', plan='auto', task='auto', pauseBetweenWaves=False)))


def legacy_running(target):
    """A legacy hierarchy whose executors each wait for their own release file."""
    ns = target.namespace
    project = legacy_source(target)
    project['metadata']['name'] = RUNNING
    del project['spec']['git']
    result = [project,
              tide_object('Milestone', RUNNING, ns, dict(projectRef=RUNNING)),
              tide_object('Phase', RUNNING, ns, dict(milestoneRef=RUNNING)),
              tide_object('Plan', RUNNING, ns, dict(phaseRef=RUNNING), project=RUNNING)]
    for index, name in enumerate(HOLDS):
        result.append(tide_object('Task', name, ns, dict(
            planRef=RUNNING, promptPath=f'children/{name}.json', dependsOn=list(HOLDS[index - 1:index]) if index else [],
            filesTouched=[name + '.txt'], declaredOutputPaths=[name + '.txt'],
            dev=dict(testMode='wait-for-signal'), caps=dict(wallClockSeconds=HOLD_WALL_SECONDS)),
            project=RUNNING, wave_index=str(index)))
    return result


# ------------------------------------------------------------- observations

def watch_paths(namespace):
    """Every collection a wait reads, as API watch paths. A change to any of them ends a wait's pause."""
    return ([f'/apis/{TIDE_API}/namespaces/{namespace}/{plural}' for plural in ('projects', 'stages', 'tasks')]
            + [f'/apis/batch/v1/namespaces/{namespace}/jobs', f'/api/v1/namespaces/{namespace}/pods',
               f'/api/v1/namespaces?fieldSelector=metadata.name%3D{namespace}'])


class Changes:
    """Counts watch events in one namespace, so a waiting reader wakes the moment something changes.

    Each path is followed by one streaming command, opened again whenever it ends.
    A count says only that something changed: every reader still reads the objects itself.
    """

    def __init__(self, open_stream, paths, retry=1):
        self.open_stream, self.paths, self.retry = open_stream, tuple(paths), retry
        self.count, self.condition = 0, threading.Condition()
        self.stopped, self.streams, self.threads = threading.Event(), [], []

    def start(self):
        for path in self.paths:
            thread = threading.Thread(target=self.follow, args=(path,), name='watch ' + path, daemon=True)
            thread.start()
            self.threads.append(thread)
        return self

    def changed(self):
        with self.condition:
            self.count += 1
            self.condition.notify_all()

    def wait(self, seen, seconds):
        """Until the count differs from seen, at most seconds. Returns the count."""
        with self.condition:
            self.condition.wait_for(lambda: self.count != seen or self.stopped.is_set(), max(0, seconds))
            return self.count

    def follow(self, path):
        while not self.stopped.is_set():
            try:
                stream = self.open_stream(path)
            except OSError:
                self.stopped.wait(self.retry)
                continue
            with self.condition:
                self.streams.append(stream)
                # A stream opened while stop() ran is ended here, so none outlives its follower.
                if self.stopped.is_set():
                    stream.terminate()
            try:
                for _ in iter(stream.stdout.readline, b''):
                    self.changed()
            finally:
                with self.condition:
                    self.streams.remove(stream)
                if stream.poll() is None:
                    stream.terminate()
                stream.wait()
                stream.stdout.close()
            self.stopped.wait(self.retry)

    def stop(self):
        self.stopped.set()
        with self.condition:
            streams = list(self.streams)
            self.condition.notify_all()
        for stream in streams:
            if stream.poll() is None:
                stream.terminate()
        for thread in self.threads:
            thread.join(5)


def condition(value, kind):
    """An absent object, such as one a poll is still waiting for, has no condition."""
    return next((c for c in (value or {}).get('status', {}).get('conditions', []) if c['type'] == kind), {})


def belongs(value, project_uid):
    ref = value['spec'].get('projectRef')
    return isinstance(ref, dict) and ref.get('uid') == project_uid


def executions(snapshot, project_uid):
    """Every current paid Stage execution of one Project, keyed by its execution ID."""
    result = {}
    for value in (v for v in snapshot['Stage'] + snapshot['Task'] if belongs(v, project_uid)):
        for slot in SLOTS:
            e = value.get('status', {}).get(slot)
            if e:
                result[e['id']] = dict(
                    owner=value['kind'] + '/' + value['metadata']['name'], slot=slot, jobUID=e.get('jobUID', ''),
                    state=e['state'], settled=e.get('settled', False), cents=e.get('settledCostCents'),
                    started=bool(e.get('dispatchStartedAt')))
    return result


def progress(snapshot, uid):
    """What changes whenever a Project's work moves: its executions, its Jobs, their Pods and its conditions.

    An execution moves through its attempt, request, reservation, dispatch, Job binding, state and
    settlement; a Job through its creation and counts; a Pod through its creation, phase and every
    container's state. A Job counts when one of the Project's objects owns it or one of its executions
    names it. While the Project declares a hold on shared capacity, every Job and Pod in the namespace
    counts too: the occupants it waits on belong to other Projects, and a frozen namespace still stalls.
    """
    owned = [p for p in snapshot['Project'] if p['metadata']['uid'] == uid] + \
        [v for v in snapshot['Stage'] + snapshot['Task'] if belongs(v, uid)]
    owners = {v['metadata']['uid'] for v in owned}
    sharing = any(c.get('type') == 'Waiting' and c.get('status') == 'True' and c.get('reason') in SHARED_HOLDS
                  for v in owned for c in v.get('status', {}).get('conditions', []))
    receipts = [e for v in owned for e in (v.get('status', {}).get(slot) for slot in SLOTS) if e]
    named = {e.get('jobUID') for e in receipts} - {None, ''}
    jobs = [j for j in snapshot['Job'] if sharing or j['metadata']['uid'] in named
            or any(o['uid'] in owners for o in j['metadata'].get('ownerReferences', []))]
    job_uids = {j['metadata']['uid'] for j in jobs}

    def states(pod, kind):
        return sorted(s for c in pod.get('status', {}).get(kind, []) for s in c.get('state', {}))
    return shared.sha(shared.raw(dict(
        executions=sorted([e['id'], e.get('attempt', 0), e['state'], e.get('requestedAt', ''), bool(e.get('reservation')),
                           bool(e.get('dispatchStartedAt')), e.get('jobUID', ''), e.get('settled', False)] for e in receipts),
        jobs=sorted([j['metadata']['uid']] + [j.get('status', {}).get(k, 0) for k in ('active', 'ready', 'succeeded', 'failed')] for j in jobs),
        pods=sorted([p['metadata']['uid'], p.get('status', {}).get('phase', ''), states(p, 'initContainerStatuses'), states(p, 'containerStatuses')]
                    for p in snapshot['Pod'] if any(o['uid'] in job_uids for o in p['metadata'].get('ownerReferences', []))),
        conditions=sorted([v['kind'], v['metadata']['name'], c.get('type', ''), c.get('status', ''), c.get('reason', '')]
                          for v in owned for c in v.get('status', {}).get('conditions', [])))))


def project_view(value):
    status = value.get('status', {})
    spend, git = status.get('budget', {}), status.get('git', {})
    names = ('StageReady', 'StageAdmissionEnabled', 'StageDispatchEnabled', 'BoundaryPushed')
    return dict(
        uid=value['metadata']['uid'], topologyMode=value['spec'].get('topologyMode', ''), phase=status.get('phase', ''),
        specSHA256=shared.sha(shared.raw(value['spec'])), costSpentCents=spend.get('costSpentCents', 0),
        tokensSpent=spend.get('tokensSpent', 0), unknownCostDispatches=spend.get('unknownCostDispatches', 0),
        pendingUsage=bool(spend.get('pendingUsage')), baseSHA=git.get('baseSHA', ''),
        lastPushedSHA=git.get('lastPushedSHA', ''),
        conditions={n: {k: condition(value, n).get(k, '') for k in ('status', 'reason', 'message')} for n in names})


def live_pod(snapshot, job_uid):
    """The Pod of one Job whose agent container runs in this exact observation."""
    for pod in snapshot['Pod']:
        if not job_uid or not any(o['uid'] == job_uid for o in pod['metadata'].get('ownerReferences', [])):
            continue
        for container in pod.get('status', {}).get('containerStatuses', []):
            started = container.get('state', {}).get('running', {}).get('startedAt')
            if container['name'] == 'subagent' and started:
                return dict(podUID=pod['metadata']['uid'], containerID=container.get('containerID', ''), startedAt=started)
    return None


def legacy_job(snapshot, task_name):
    task = next((t for t in snapshot['Task'] if t['metadata']['name'] == task_name), None)
    if task is None:
        return None
    return next((j for j in snapshot['Job'] if j['metadata'].get('labels', {}).get('tideproject.k8s/role') == 'executor'
                 and any(o['uid'] == task['metadata']['uid'] for o in j['metadata'].get('ownerReferences', []))), None)


def settlement(snapshot, project):
    """Exact accounting: settled receipts are known, unique and sum to the Project charge."""
    view, roles = project_view(project), executions(snapshot, project['metadata']['uid'])
    settled = [e for e in roles.values() if e['settled']]
    if any(type(e['cents']) is not int or e['state'] != 'Completed' for e in settled):
        raise Failure('a settled execution lacks its exact known charge')
    if sum(e['cents'] for e in settled) != view['costSpentCents'] or view['unknownCostDispatches'] or view['pendingUsage']:
        return None
    return dict(costSpentCents=view['costSpentCents'], executions=roles)


def restarts(pod):
    """In-place restarts of a Pod's manager container; only `kubectl logs --previous` still holds the last one's log."""
    return next((c.get('restartCount', 0) for c in pod.get('status', {}).get('containerStatuses', []) if c.get('name') == 'manager'), 0)


def gates(admission, dispatch):
    return {'StageAdmissionEnabled': admission, 'StageDispatchEnabled': dispatch}


def gates_match(project, admission, dispatch):
    for name, enabled in gates(admission, dispatch).items():
        c = condition(project, name)
        if (c.get('status'), c.get('reason')) != (('True', 'EnabledByManager') if enabled else ('False', 'DisabledByManager')) \
                or c.get('observedGeneration') != project['metadata']['generation']:
            return False
    return True


# ---------------------------------------------------------------- execution

class Runner(shared.Processes):
    """Deadlines are per thread, so concurrent procedures each keep their own scopes.

    A new thread starts without a deadline and must open its own scope. Setting
    `halt` ends every bounded wait at its next check.
    """

    def __init__(self):
        self.local, self.halt = threading.local(), threading.Event()
        super().__init__()

    @property
    def deadline(self):
        return getattr(self.local, 'deadline', None)

    @deadline.setter
    def deadline(self, value):
        self.local.deadline = value

    def check(self):
        if self.halt.is_set():
            raise Stopped('stopped')
        super().check()

    def limits(self, seconds):
        self.check()
        return super().limits(seconds)

    def stop(self, p, hard):
        """Only the main thread may install signal handlers; other threads stop their child without them."""
        if threading.current_thread() is threading.main_thread():
            return super().stop(p, hard)
        if p.poll() is not None:
            p.wait()
            return
        p.terminate()
        try:
            p.wait(timeout=max(0, (hard - self.clock()) / 2))
        except subprocess.TimeoutExpired:
            p.kill()
            try:
                p.wait(timeout=max(0, hard - self.clock()))
            except subprocess.TimeoutExpired:
                raise Failure('child wait UNKNOWN at absolute closure deadline')

    def first_line(self, args, seconds):
        """Read one line from a command that streams until it is stopped."""
        start = self.clock()
        hard, work = self.limits(seconds)
        p, data, state = None, b'', 'FAIL'
        try:
            p = subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
            while b'\n' not in data:
                left = work - self.clock()
                if left <= 0 or len(data) > 65536:
                    raise Failure('no complete line before the bound')
                if select.select([p.stdout], [], [], min(.05, left))[0]:
                    chunk = os.read(p.stdout.fileno(), 4096)
                    if not chunk:
                        raise Failure('command ended without a line')
                    data += chunk
            state = 'PASS'
            return data.split(b'\n', 1)[0].decode()
        finally:
            if p is not None:
                self.finish(p, hard, start, state)


class Qualification:
    # Whether the release runs the dashboard. A driver that never reads it sets False.
    runs_dashboard = True

    def __init__(self, target, root, processes=None, sleep=time.sleep, pause=None):
        self.target, self.root, self.processes, self.sleep = target, pathlib.Path(root), processes or Runner(), sleep
        self.pause = pause and pathlib.Path(pause)
        self.secrets, self.events, self.ca = [], [], ''
        self.held_since = None
        self.switches = None
        self.quiet_seconds = QUIET_SECONDS
        # A live run follows its namespace's changes and announces its teardown; offline controls do neither.
        self.live, self.changes = False, None
        # Evidence is written from concurrent procedures through one temporary name.
        self.lock = threading.RLock()
        # The last snapshot each thread read, which a stall check compares.
        self.seen = threading.local()
        self.ledger = dict(run=None, namespace=None, expected=[], created=[])

    # -- commands

    def call(self, label, args, **kwargs):
        """Run a command that must succeed. A refusal names its label and its redacted stderr tail."""
        try:
            return self.processes.call(args, **kwargs)
        except Failure as error:
            raise Failure(f'{label}: ' + self.redacted(str(error).encode()).decode(errors='replace')) from error

    def redacted(self, data):
        """Every credential this run holds, raw or base64, replaced. Redact before cutting, so no part survives a bound."""
        for value in self.secrets:
            data = data.replace(value, b'[REDACTED]').replace(base64.b64encode(value), b'[REDACTED]')
        return data

    def status_of(self, args, input_bytes=None):
        """Exit status and combined output of one command that may refuse."""
        output = self.processes.call(['sh', '-c', '"$@" 2>&1; printf "\\nEXIT=%s\\n" "$?"', 'sh', *args],
                                     input_bytes=input_bytes, allow_nonzero=True, limit=262144).decode(errors='replace')
        body, _, code = output.rstrip('\n').rpartition('\nEXIT=')
        if not code.isdigit():
            raise Failure('command status was not observed')
        return int(code), body.strip()

    def command(self, label, args, input_bytes=None):
        """Run a command that must succeed. A refusal records its exit status and its redacted output tail."""
        code, output = self.status_of(args, input_bytes)
        if not code:
            return output
        tail = self.redacted(output.encode())[-COMMAND_TAIL:].decode(errors='replace')
        self.event('command-failed', label=label, exit=code, outputTail=tail)
        last = tail.splitlines()[-1][:300] if tail.strip() else 'no output'
        raise CommandFailed(f'{label}: exit {code}: {last}')

    def kubectl_args(self, *args, request_seconds=25):
        return ['kubectl', '--kubeconfig', self.target.kubeconfig, '--context', self.target.context,
                f'--request-timeout={request_seconds}s', *args]

    def kubectl(self, *args, **kwargs):
        """One kubectl command. A request may take up to 5 s less than the command's own seconds (default 30)."""
        request = dict(request_seconds=kwargs['seconds'] - 5) if 'seconds' in kwargs else {}
        try:
            return self.call('kubectl ' + args[0], self.kubectl_args(*args, **request), **kwargs)
        except Failure as error:
            if args[0] == 'get':
                raise Unavailable(str(error)) from error
            raise

    def get(self, *args, **kwargs):
        data = self.kubectl('get', *args, '--ignore-not-found', '-o', 'json', **kwargs)
        return json.loads(data) if data.strip() else None

    def items(self, *args, **kwargs):
        """List read; kubectl prints nothing for an empty list with --ignore-not-found."""
        value = self.get(*args, **kwargs)
        return [] if value is None else value['items']

    def patient(self, label, read):
        """A cleanup read: CLEANUP_READ_ATTEMPTS attempts of CLEANUP_READ_SECONDS each, every retry recorded.

        read takes the seconds of one attempt. Only an unanswered read is retried, never a wrong answer.
        """
        for attempt in range(1, CLEANUP_READ_ATTEMPTS + 1):
            try:
                return read(CLEANUP_READ_SECONDS)
            except Unavailable as error:
                self.event('cleanup-read-retry', label=label, attempt=attempt, error=str(error)[:300])
                if attempt == CLEANUP_READ_ATTEMPTS:
                    raise

    def tide_args(self, *args):
        return [self.target.tide, '--kubeconfig', self.target.kubeconfig, '--context', self.target.context,
                '--namespace', self.target.namespace, *args]

    def helm(self, action, *args, **kwargs):
        return self.call('helm ' + action, [
            'helm', '--kubeconfig', self.target.kubeconfig, '--kube-context', self.target.context, action,
            self.target.namespace, str(REPO / 'charts/tide'), '--namespace', self.target.namespace,
            '--values', str(self.root / 'values.json'), '--post-renderer', str(HERE / 'qualify.py'),
            '--post-renderer-args', 'post-render', '--post-renderer-args', str(self.root / 'overlay.json'), *args], **kwargs)

    def write(self, name, data):
        path = self.root / name
        temporary = self.root / (name + '.tmp')
        with self.lock:
            temporary.write_bytes(data)
            temporary.chmod(0o600)
            temporary.replace(path)
        return path

    def event(self, step, **fields):
        self.events.append(dict(step=step, at=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), **fields))
        self.save('RUNNING')

    def save(self, state, **fields):
        # One lock around reading and writing, so the newest state is the one written last.
        with self.lock:
            data = shared.raw(dict(state=state, target=self.target.public(), events=self.events, **fields))
            if len(data) > EVIDENCE_LIMIT:
                raise Failure('evidence exceeds its bound')
            for value in self.secrets:
                if value in data or base64.b64encode(value) in data:
                    raise Failure('evidence would retain a credential')
            return self.write('evidence.json', data)

    def save_ledger(self):
        self.write('created.json', shared.raw(self.ledger))

    def wait(self, label, check, seconds=STEP_SECONDS, moving=None):
        """Read one observation against one absolute deadline. A false result never extends it.

        The next read follows the first watched change after this one began (see await_change).
        With `moving`, a Project UID, it also fails once that Project's work (progress) shows no
        change for STALL_SECONDS. Progress never extends the deadline; it only keeps the earlier
        stall bound from ending the wait.
        Each wait is recorded with its label, its duration and how it ended.
        """
        if moving is not None:
            check = self.stalling(label, check, moving)
        started, result = self.processes.clock(), 'error'
        try:
            with self.processes.scope(started + seconds):
                while True:
                    seen, read = self.changes and self.changes.count, self.processes.clock()
                    try:
                        value = check()
                        if value:
                            result = 'met'
                            return value
                    except Unavailable:
                        pass
                    self.await_change(seen, read)
                    try:
                        self.processes.check()
                    except Stopped:
                        result = 'stopped'
                        raise
                    except Failure as error:
                        result = 'timed out'
                        raise Failure('timed out: ' + label) from error
        finally:
            self.event('wait', label=label, seconds=round(self.processes.clock() - started, 1), result=result)

    def stalling(self, label, check, uid):
        """check, failing once the Project's progress in this thread's last snapshot stops changing for STALL_SECONDS."""
        last = dict(token=None, at=self.processes.clock())

        def watched():
            value = check()
            if value:
                return value
            observed = getattr(self.seen, 'snapshot', None)
            token, now = observed and progress(observed, uid), self.processes.clock()
            if token != last['token']:
                last.update(token=token, at=now)
            elif now - last['at'] >= STALL_SECONDS:
                raise Failure(f'stalled: {label}: no change in the Project\'s Jobs, Pods, executions or conditions for {STALL_SECONDS} s')
            return None
        return watched

    def await_change(self, seen, read):
        """Until the first watched change after count seen, at most POLL_SECONDS and at least READ_GAP_SECONDS after read."""
        if self.changes is None:
            self.sleep(POLL_SECONDS)
            return
        self.changes.wait(seen, POLL_SECONDS - (self.processes.clock() - read))
        gap = READ_GAP_SECONDS - (self.processes.clock() - read)
        if gap > 0:
            self.sleep(gap)

    def follow_changes(self):
        """Wake waits on this namespace's changes. Only a live run follows them; offline waits keep POLL_SECONDS."""
        if not self.live or self.changes is not None:
            return

        def open_stream(path):
            separator = '&' if '?' in path else '?'
            return subprocess.Popen(['kubectl', '--kubeconfig', self.target.kubeconfig, '--context', self.target.context,
                                     'get', '--raw', f'{path}{separator}watch=1&timeoutSeconds=300'],
                                    stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.changes = Changes(open_stream, watch_paths(self.target.namespace)).start()

    def stop_following(self):
        if self.changes is not None:
            self.changes.stop()

    def announce_teardown(self):
        """Tell a sweep that only teardown remains, so the next shard can take this run's lane."""
        if self.live:
            print(json.dumps(dict(phase='teardown', namespace=self.target.namespace)), flush=True)

    def quiet_many(self, label, sample, observers, seconds):
        """Observe every key through one shared quiet window, one sample per tick.

        Returns each key's first observation and whether it ever differed. A
        key whose observer fails counts as changed; the others are unaffected.
        """
        started, first, changed = self.processes.clock(), {}, set()

        def look(key, value):
            try:
                return observers[key](value)
            except Failure:
                changed.add(key)
        value = sample()
        for key in observers:
            first[key] = look(key, value)
        while self.processes.clock() < started + seconds:
            self.processes.check()
            self.sleep(5)
            value = sample()
            for key in observers:
                if key not in changed and look(key, value) != first[key]:
                    changed.add(key)
        self.event('quiet', label=label, seconds=round(self.processes.clock() - started, 1), changed=sorted(changed))
        return {key: (first[key], key in changed) for key in observers}

    # -- identity

    def verify_identity(self):
        nodes = self.items('nodes')
        if [n['metadata']['uid'] for n in nodes] != [self.target.node_uid]:
            raise Failure('cluster node identity differs from the requested target')
        if self.ledger['namespace']:
            current = self.get('namespace', self.target.namespace)
            if not current or current['metadata']['uid'] != self.ledger['namespace']:
                raise Failure('namespace was replaced')

    def preflight(self):
        import yaml
        self.verify_identity()
        self.follow_changes()
        if self.get('namespace', self.target.namespace):
            raise Failure('namespace already exists')
        crds = {c['metadata']['name']: c for c in yaml.safe_load_all(
            self.call('helm template', ['helm', 'template', 'tide-crds', str(REPO / 'charts/tide-crds')])) if c}
        for name, wanted in crds.items():
            current = self.get('customresourcedefinition', name)
            same('installed CRD differs from this checkout: ' + name, wanted['spec']['versions'][0]['schema'],
                 current and current['spec']['versions'][0]['schema'])
        labels = {'kubernetes.io/metadata.name': self.target.namespace}
        for kind in ('mutatingwebhookconfigurations', 'validatingwebhookconfigurations'):
            for configuration in self.items(kind):
                for hook in configuration.get('webhooks', []):
                    groups = {g for rule in hook.get('rules', []) for g in rule.get('apiGroups', [])}
                    if groups & {'*', 'tideproject.k8s'} and shared.selector_matches(hook.get('namespaceSelector', {}), labels):
                        raise Failure('another TIDE admission webhook selects this namespace: ' + configuration['metadata']['name'])
        self.event('preflight', crds=len(crds))

    # -- installation

    def create(self, value):
        return json.loads(self.kubectl('create', '-f', '-', '-o', 'json', input_bytes=shared.raw(value)))

    def prepare(self):
        ns = self.target.namespace
        # A lost create response must not orphan the namespace.
        self.ledger['run'] = secrets.token_hex(8)
        self.save_ledger()
        namespace = self.create(dict(apiVersion='v1', kind='Namespace', metadata=dict(name=ns, labels={RUN_LABEL: self.ledger['run']})))
        self.ledger['namespace'] = namespace['metadata']['uid']
        self.save_ledger()
        inference, webhook = self.certificate('inference'), self.certificate(ns + '-webhook-service')
        self.ca = base64.b64encode(webhook[0]).decode()
        self.write('overlay.json', shared.raw(dict(namespace=ns, caBundle=self.ca)))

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
        for value in self.support_resources():
            self.create(value)
        self.write('values.json', shared.raw(chart_values(self.target, False, False, self.runs_dashboard)))
        self.expect_cluster_objects()

    def support_resources(self):
        return fixture_layer(self.target, hold_fixture_files(), 'flow_server.py')

    def gates(self, **states):
        """Release (True) or close (False) each named executor hold in the fixture. Every hold starts closed.

        A lost exec is retried; a hold left closed still ends each request at the fixture's own bound.
        """
        self.toggle('executor', states)

    def seats(self, **states):
        """Open (True) or close (False) the planner, outcome or check seat. Every seat starts open.

        A closed seat keeps that role's work in flight until the driver has acted on it.
        """
        self.toggle('seat', states)

    def toggle(self, kind, states):
        for name, released in states.items():
            hold = name + '.' + kind
            command = fixture.release_command(hold) if released else fixture.close_command(hold)

            def attempt():
                try:
                    self.kubectl('exec', '-n', self.target.namespace, 'deployment/inference', '--', *command)
                except Failure as error:
                    raise Unavailable(str(error)) from error
                return True
            self.wait('fixture gate ' + hold, attempt, ROLLOUT_SECONDS)
            self.event('fixture-gate', hold=hold, released=released)

    def certificate(self, service):
        name = f'{service}.{self.target.namespace}.svc'
        cert, key = self.root / (service + '.crt'), self.root / (service + '.key')
        try:
            self.call('openssl', ['openssl', 'req', '-x509', '-nodes', '-newkey', 'rsa:2048', '-days', '1',
                                  '-keyout', str(key), '-out', str(cert), '-subj', '/CN=' + service,
                                  '-addext', f'subjectAltName=DNS:{name},DNS:{name}.cluster.local'])
            result = cert.read_bytes(), key.read_bytes()
            self.secrets.append(result[1])
            return result
        finally:
            key.unlink(missing_ok=True)

    def cluster_objects(self):
        """Every object of a kind in CLUSTER_PATHS, by (kind, name), from one patient list read of every release's objects."""
        value = self.patient('cluster objects', lambda seconds: self.get(CLUSTER_LIST, seconds=seconds))
        return {} if value is None else {(v['kind'], v['metadata']['name']): v for v in value['items']}

    def expect_cluster_objects(self):
        """Name every cluster-scoped object before Helm runs, and prove that none exists yet."""
        import yaml
        rendered = [v for v in yaml.safe_load_all(self.helm('template')) if v]
        expected = [(v['kind'], v['metadata']['name']) for v in rendered if v['kind'] in CLUSTER_PATHS]
        if not expected or any(v['kind'].startswith('Cluster') and v['kind'] not in CLUSTER_PATHS for v in rendered):
            raise Failure('chart renders an unknown cluster-scoped kind')
        present = self.cluster_objects()
        for kind, name in expected:
            if (kind, name) in present:
                raise Failure(f'cluster-scoped object already exists: {kind}/{name}')
        self.ledger['expected'] = expected
        self.save_ledger()

    def adopt(self):
        """Record the UID of each expected object that this exact release owns."""
        known = {(v['kind'], v['name']) for v in self.ledger['created']}
        if all(tuple(e) in known for e in self.ledger['expected']):
            return
        present = self.cluster_objects()
        for kind, name in self.ledger['expected']:
            if (kind, name) in known:
                continue
            value = present.get((kind, name))
            if value is None:
                continue
            notes = value['metadata'].get('annotations', {})
            if notes.get('meta.helm.sh/release-name') != self.target.namespace \
                    or notes.get('meta.helm.sh/release-namespace') != self.target.namespace:
                raise Failure(f'{kind}/{name} belongs to another release')
            self.ledger['created'].append(dict(kind=kind, name=name, uid=value['metadata']['uid']))
        self.save_ledger()

    def manager(self):
        pods = self.items('pods', '-n', self.target.namespace, '-l', 'control-plane=controller-manager')
        if len(pods) != 1 or pods[0]['metadata'].get('deletionTimestamp'):
            return None
        ready = any(c['type'] == 'Ready' and c['status'] == 'True' for c in pods[0].get('status', {}).get('conditions', []))
        return pods[0] if ready else None

    def switch(self, admission, dispatch):
        """Roll the release to one configuration and prove that its manager Pod is new and its webhook answers.

        A Ready manager Pod does not mean its webhook serves: the API server can still
        refuse every write with `connection refused` (sweep-4fb644c0 a07-merge), so the
        rollout ends only once the webhook answers both topologies (see probe).
        """
        self.verify_identity()
        previous = None
        if self.switches is not None:
            if self.switches == (admission, dispatch):
                return None
            previous = self.wait('current manager', self.manager, ROLLOUT_SECONDS)
        self.write('values.json', shared.raw(chart_values(self.target, admission, dispatch, self.runs_dashboard)))
        self.helm('upgrade', '--install', seconds=ROLLOUT_SECONDS)
        self.switches = (admission, dispatch)
        self.adopt()

        def rotated():
            pod = self.manager()
            return pod if pod and (previous is None or pod['metadata']['uid'] != previous['metadata']['uid']) else None
        pod = self.wait('manager rollout', rotated, 300 if previous is None else ROLLOUT_SECONDS)
        container = next(c for c in pod['spec']['containers'] if c['name'] == 'manager')
        for flag, enabled in (('admission', admission), ('dispatch', dispatch)):
            if f'--stage-{flag}-enabled={str(enabled).lower()}' not in container['args']:
                raise Failure('manager runs without the requested switch: ' + flag)
        if container['image'] != self.target.images['manager']:
            raise Failure('manager image differs from its digest')
        webhook = self.probe(admission)
        role = self.get('clusterrole', self.target.namespace + '-manager-role')
        return dict(admission=admission, dispatch=dispatch, managerPodUID=pod['metadata']['uid'],
                    previousManagerPodUID=previous and previous['metadata']['uid'],
                    managerRoleUID=role['metadata']['uid'], managerRulesSHA256=shared.sha(shared.raw(role['rules'])), webhook=webhook)

    # -- observations

    def snapshot(self):
        items = json.loads(self.kubectl('get', 'projects,stages,tasks,jobs,pods', '-n', self.target.namespace,
                                        '-o', 'json'))['items']
        value = {kind: [v for v in items if v['kind'] == kind] for kind in ('Project', 'Stage', 'Task', 'Job', 'Pod')}
        self.seen.snapshot = value
        return value

    def project(self, name, snapshot=None):
        items = (snapshot or self.snapshot())['Project']
        value = next((p for p in items if p['metadata']['name'] == name), None)
        if value is None:
            raise Failure('Project is absent: ' + name)
        return value

    def probe(self, admission):
        """Ask the live webhook about both topologies without persisting either Project."""
        result = {}
        legacy = legacy_source(self.target)
        for topology, value in (('stages', stage_project(self.target, 'probe')), ('legacy', legacy)):
            value['metadata']['name'] = 'probe-' + topology
            result[topology] = self.wait('admission webhook', lambda value=value: self.answer(value), 60)
        same('webhook differs from the admission switch',
             dict(legacy='allowed', stages='allowed' if admission else 'stage admission is disabled'), result)
        return result

    def answer(self, value):
        """Permission or the exact hold. A webhook that is still starting gives neither."""
        output = self.processes.call(
            ['sh', '-c', 'exec "$@" 2>&1', 'sh', *self.kubectl_args('create', '--dry-run=server', '-f', '-')],
            input_bytes=shared.raw(value), allow_nonzero=True, limit=65536).decode()
        if ' created (server dry run)' in output:
            return 'allowed'
        return 'stage admission is disabled' if 'stage admission is disabled' in output else None

    def watch(self, name, admission, dispatch):
        def matching():
            try:
                line = self.processes.first_line(self.tide_args('watch', name), 20)
            except Failure as error:
                raise Unavailable(str(error)) from error
            expected = [f'{flag}={"True(EnabledByManager)" if on else "False(DisabledByManager)"}'
                        for flag, on in (('admission', admission), ('dispatch', dispatch))]
            return line if 'topology=stages' in line and all(v in line for v in expected) else None
        return self.wait('tide watch capability line', matching, 60)

    def dashboard(self, names):
        path = f'/api/v1/namespaces/{self.target.namespace}/services/{self.target.namespace}-dashboard:80/proxy/api/v1'
        listed = {p['name']: p for p in json.loads(
            self.kubectl('get', '--raw', f'{path}/projects?namespace={self.target.namespace}'))}
        same('dashboard lost a Project or its topology', names,
             {name: listed.get(name, {}).get('topologyMode') for name in names})
        return {name: dict(uid=listed[name]['uid'], topologyMode=topology) for name, topology in names.items()}

    # -- legacy work

    def release(self, name):
        """Let one executor finish. Its own container owns the envelope directory, the manager does not."""
        snapshot = self.snapshot()
        task = next(t for t in snapshot['Task'] if t['metadata']['name'] == name)
        job = legacy_job(snapshot, name)
        pod = next(p for p in snapshot['Pod'] if any(
            o['uid'] == job['metadata']['uid'] for o in p['metadata'].get('ownerReferences', [])))
        self.kubectl('exec', '-n', self.target.namespace, pod['metadata']['name'], '-c', 'subagent', '--',
                     'sh', '-c', ': > "/workspace/envelopes/$1/release"', 'sh', task['metadata']['uid'])

    def hold(self, name):
        def running():
            snapshot = self.snapshot()
            job = legacy_job(snapshot, name)
            pod = job and live_pod(snapshot, job['metadata']['uid'])
            return pod and dict(pod, jobUID=job['metadata']['uid'])
        return self.wait('legacy executor ' + name, running)

    def legacy_settled(self, name, before):
        """The released legacy Task succeeds and its Project alone takes the charge."""
        def done():
            snapshot = self.snapshot()
            task = next(t for t in snapshot['Task'] if t['metadata']['name'] == name)
            view = project_view(self.project(RUNNING, snapshot))
            if task.get('status', {}).get('phase') == 'Failed':
                raise Failure('legacy executor failed: ' + name)
            return view if task.get('status', {}).get('phase') == 'Succeeded' \
                and view['costSpentCents'] > before['costSpentCents'] else None
        return self.wait('legacy settlement ' + name, done)

    def start_legacy(self):
        manifest = self.write('legacy-source.json', shared.raw(legacy_source(self.target)))
        self.command('tide apply', self.tide_args('apply', '-f', str(manifest)))

        # Complete is the legacy succession roll-up. The boundary push starts after it and
        # records lastPushedSHA, so the source is final only once that push has landed.
        def complete():
            view = project_view(self.project(SOURCE))
            pushed = view['conditions']['BoundaryPushed']['status'] == 'True' and view['lastPushedSHA']
            return view if view['phase'] == 'Complete' and view['baseSHA'] and view['costSpentCents'] and pushed else None
        source = self.wait('legacy source completion', complete)
        for value in legacy_running(self.target):
            self.create(value)
        self.event('legacy', source=source, hold=self.hold(HOLDS[0]))
        return source

    # -- import

    def import_project(self, source):
        """Commit a review of the legacy result, inspect it through the CLI, then create exactly it."""
        ns, repository = self.target.namespace, self.root / 'review'
        repo = 'deployment/repo'

        def git(*args):
            return self.call('git', ['git', '-C', str(repository), '-c', 'user.name=Fixture', '-c',
                                     'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false',
                                     '-c', 'core.hooksPath=/dev/null', *args]).decode().strip()
        bundle = self.kubectl('exec', '-n', ns, repo, '--', 'git', '--git-dir=/srv/git/repo.git', 'bundle', 'create',
                              '-', 'main', limit=1024**2)
        self.write('seed.bundle', bundle)
        self.call('git clone', ['git', 'clone', '-q', '-b', 'main', str(self.root / 'seed.bundle'), str(repository)])
        same('legacy source does not name the fixture commit', source['baseSHA'], git('rev-parse', 'HEAD'))

        def artifact(path, commit):
            content = self.call('git', ['git', '-C', str(repository), 'show', commit + ':' + path])
            return dict(path=path, commit=commit, sha256=shared.sha(content), sourceUID=source['uid'])

        def commit(path, value):
            (repository / path).write_bytes(shared.raw(value))
            git('add', path)
            git('commit', '-qm', 'qualification: ' + path)
            return artifact(path, git('rev-parse', 'HEAD'))
        retained = artifact('README.md', source['baseSHA'])
        roots = commit('roots.json', dict(manifestVersion=1, childMode='stages', children=[
            dict(childKey='first', spec=dict(title='Imported outcome', goal='PARALLEL_DEPTH_FIRST'))]))
        review = commit('review.json', dict(
            apiVersion='tide.stage-import/v1', sourceProject=dict(namespace=ns, name=SOURCE, uid=source['uid']),
            sourceCommit=source['baseSHA'], artifacts=[retained], rootProposals=[roots],
            target=dict(namespace=ns, name=IMPORTED, goal='PARALLEL_DEPTH_FIRST'),
            mapping=[dict(source=retained, targetChildKey='first', use='context')]))
        git('bundle', 'create', str(self.root / 'review.bundle'), 'main')
        self.kubectl('exec', '-i', '-n', ns, repo, '--', 'sh', '-c',
                     'cat > /tmp/review.bundle && git --git-dir=/srv/git/repo.git fetch -q /tmp/review.bundle main:main',
                     input_bytes=(self.root / 'review.bundle').read_bytes())
        manifest = self.write('imported.json', shared.raw(stage_project(self.target, IMPORTED, review)))
        command = self.tide_args('stage-import', '-f', str(manifest), '--repository', str(repository))
        proposal = json.loads(self.call('tide stage-import review', command))
        if self.get('project', IMPORTED, '-n', ns):
            raise Failure('review created the destination')
        same('review lost its provenance', dict(sourceUID=source['uid'], contextRefs=[retained]),
             dict(sourceUID=proposal['provenance']['sourceProject']['uid'],
                  contextRefs=proposal['roots']['children'][0]['spec']['contextRefs']))
        digest = proposal['reviewSHA256']
        wrong = self.processes.call(command + ['--create', '0' * 64], allow_nonzero=True)
        if wrong or self.get('project', IMPORTED, '-n', ns):
            raise Failure('an unreviewed digest created the destination')
        self.call('tide stage-import create', command + ['--create', digest])
        created = project_view(self.project(IMPORTED))
        if created['uid'] == source['uid'] or created['costSpentCents'] or created['tokensSpent']:
            raise Failure('imported Project inherited identity or spend')
        self.event('import', reviewSHA256=digest, artifact=retained, source=source['uid'], target=created)
        return retained

    # -- one configuration

    def executor(self, name):
        """Wait for the Stage executor and the held legacy executor in one observation."""
        def overlap():
            snapshot = self.snapshot()
            uid = self.project(name, snapshot)['metadata']['uid']
            for identity, e in executions(snapshot, uid).items():
                pod = e['slot'] == 'stageExecution' and live_pod(snapshot, e['jobUID'])
                if pod:
                    return snapshot, dict(pod, id=identity, jobUID=e['jobUID'])
            return None
        return self.wait('Stage executor ' + name, overlap)

    def configuration(self, label, admission, dispatch, hold, following):
        name = IMPORTED if label == CONFIGURATIONS[0][0] else 'stage-' + label
        # The inspecting executor waits on the driver from before its Project exists until this configuration is observed.
        self.gates(inspect=False)
        if name != IMPORTED:
            manifest = self.write(name + '.json', shared.raw(stage_project(self.target, name)))
            self.command('tide apply', self.tide_args('apply', '-f', str(manifest)))
        legacy = self.hold(hold)
        snapshot, work = self.executor(name)
        both = live_pod(snapshot, legacy['jobUID'])
        if not both:
            raise Failure('legacy and Stage executors did not overlap')
        overlap = dict(legacy=legacy, stage=work)
        before = project_view(self.project(RUNNING, snapshot))
        stage_before = project_view(self.project(name, snapshot))
        rollout = self.switch(admission, dispatch)
        after = self.snapshot()
        same('Stage executor did not span the manager restart', {k: work[k] for k in ('podUID', 'containerID', 'startedAt')},
             live_pod(after, work['jobUID']))
        held = self.wait('capability conditions', lambda: (lambda s: s if gates_match(
            self.project(name, s), admission, dispatch) else None)(self.snapshot()), 120)
        capability = project_view(self.project(name, held))['conditions']
        surfaces = dict(webhook=self.probe(admission), watch=self.watch(name, admission, dispatch))

        # Legacy work both finishes and starts while this configuration holds.
        self.release(hold)
        legacy_after = self.legacy_settled(hold, before)
        next_hold = self.hold(following)
        self.held_since = self.processes.clock()
        self.gates(inspect=True)

        def settled():
            s = self.snapshot()
            e = executions(s, self.project(name, s)['metadata']['uid']).get(work['id'])
            same('Stage execution identity changed after restart', work['jobUID'], (e or {}).get('jobUID'))
            return (s, settlement(s, self.project(name, s))) if e['settled'] else None
        def exact():
            found = settled()
            return found and found[1] and found
        snapshot, charge = self.wait('exact Stage settlement', exact)
        reason = None
        if not dispatch:
            reason = self.hold_dispatch(name)
        self.event('configuration', name=label, project=name, overlap=overlap, rollout=rollout, conditions=capability,
                   surfaces=surfaces, stageBefore=stage_before, settlement=charge, taskHold=reason,
                   legacy=dict(before=before, after=legacy_after, next=next_hold))
        restored = self.switch(True, True)

        def accepted():
            s = self.snapshot()
            value = self.project(name, s)
            c = condition(value, 'StageReady')
            if (c.get('status'), c.get('reason')) != ('True', 'StageProjectAccepted'):
                return None
            final = settlement(s, value)
            return final and all(e['settled'] for e in final['executions'].values()) and (value, final)
        value, final = self.wait('Stage acceptance ' + name, accepted)
        same('restored dispatch changed the settled execution', charge['executions'][work['id']], final['executions'][work['id']])
        self.event('restored', name=label, rollout=restored, project=project_view(value), settlement=final)

    def hold_dispatch(self, name):
        """With dispatch off, no Job starts and the Task names the switch as its reason."""
        def task():
            s = self.snapshot()
            uid = self.project(name, s)['metadata']['uid']
            for t in s['Task']:
                if belongs(t, uid):
                    c = condition(t, 'StageReady')
                    if c.get('reason') == 'StageDispatchDisabled':
                        return s, {k: c[k] for k in ('status', 'reason', 'message')}
            return None
        snapshot, reason = self.wait('Task dispatch hold', task, 120)

        def jobs(s):
            uid = self.project(name, s)['metadata']['uid']
            owners = {v['metadata']['uid'] for v in s['Stage'] + s['Task'] if belongs(v, uid)}
            return sorted(j['metadata']['uid'] for j in s['Job'] if j['metadata']['name'].startswith('tide-stage-')
                          and any(o['uid'] in owners for o in j['metadata'].get('ownerReferences', [])))
        first, end = jobs(snapshot), self.processes.clock() + self.quiet_seconds
        while self.processes.clock() < end:
            self.processes.check()
            self.sleep(min(5, end - self.processes.clock()))
            same('a Stage Job started while dispatch was disabled', first, jobs(self.snapshot()))
        return dict(condition=reason, jobUIDs=first, quietSeconds=self.quiet_seconds)

    # -- protocol

    def execute(self):
        with self.processes.scope(self.processes.clock() + TOTAL_SECONDS + (HOLD_SECONDS if self.pause else 0)):
            self.preflight()
            self.prepare()
            self.event('installed', rollout=self.switch(False, False),
                       fixtureSHA256={name: shared.sha(text.encode()) for name, text in hold_fixture_files().items()})
            # Only the inspecting executor waits on the driver; any other executor answers at once.
            self.gates(plain=True)
            source = self.start_legacy()
            self.event('enabled', rollout=self.switch(True, True))
            retained = self.import_project(source)
            for index, (label, admission, dispatch) in enumerate(CONFIGURATIONS):
                self.configuration(label, admission, dispatch, HOLDS[index], HOLDS[index + 1])
            self.finish(source, retained)

    def workbench_hold(self):
        """Opt-in pause for the workbench browser procedures, before the last legacy release.

        The last legacy executor is held and every Stage Project has settled. The
        hold ends when the operator creates `resume` in the hold directory, after
        HOLD_SECONDS, or HOLD_MARGIN_SECONDS before the held executor's cap. It
        never decides the verdict, but the held executor must outlive it.
        """
        if self.pause is None:
            return
        held = self.hold(HOLDS[-1])
        projects = {p['metadata']['name']: p['metadata']['uid'] for p in self.snapshot()['Project']}
        started, result = self.processes.clock(), 'expired'
        until = min(started + HOLD_SECONDS, self.held_since + HOLD_WALL_SECONDS - HOLD_MARGIN_SECONDS)
        temporary = self.pause / 'holding.json.tmp'
        temporary.write_bytes(shared.raw(dict(namespace=self.target.namespace, projects=projects, seconds=round(until - started),
                                              heldExecutor=dict(held, task=HOLDS[-1]), resume=str(self.pause / 'resume'))))
        temporary.replace(self.pause / 'holding.json')
        while self.processes.clock() < until:
            self.processes.check()
            if (self.pause / 'resume').exists():
                result = 'resumed'
                break
            self.sleep(5)
        self.event('workbench-hold', seconds=round(self.processes.clock() - started, 1), result=result, projects=projects, heldExecutor=held)
        same('held legacy executor did not span the workbench hold', {k: held[k] for k in ('podUID', 'containerID', 'startedAt')},
             live_pod(self.snapshot(), held['jobUID']))

    def finish(self, source, retained):
        self.workbench_hold()
        before = project_view(self.project(RUNNING))
        self.release(HOLDS[-1])
        running = self.legacy_settled(HOLDS[-1], before)
        snapshot = self.snapshot()
        same('qualification changed the legacy source Project', source, project_view(self.project(SOURCE, snapshot)))
        uid = self.project(IMPORTED, snapshot)['metadata']['uid']
        root = next(s for s in snapshot['Stage'] if s['spec']['projectRef']['uid'] == uid and s['spec']['parentRef']['kind'] == 'Project')
        same('imported root lost its retained provenance', [retained], root['spec'].get('contextRefs'))
        identities = [i for p in snapshot['Project'] for i in executions(snapshot, p['metadata']['uid'])]
        if len(identities) != len(set(identities)):
            raise Failure('Projects share an execution identity')
        names = {SOURCE: 'legacy', RUNNING: 'legacy', IMPORTED: 'stages'}
        self.event('finished', legacyRunning=running, legacySource=source, stageExecutions=len(identities),
                   dashboard=self.dashboard(names))

    def manager_log(self, pod, *args):
        return self.kubectl('logs', '-n', self.target.namespace, pod['metadata']['name'], '-c', 'manager', '--tail=-1', *args,
                            limit=MANAGER_LOG_LIMIT)

    def preserve(self, procedure):
        """Keep a failed procedure's manager logs and its Projects, Stages, Tasks and Jobs with their status.

        Runs before anything restarts the manager or removes the namespace. Each part is kept on
        its own; a part that cannot be read is recorded as preserve-failed and never replaces the
        procedure's own failure.
        """
        ns, kept = self.target.namespace, []

        def keep(name, read):
            try:
                self.write(name, read())
                kept.append(name)
            except Exception as error:
                self.event('preserve-failed', procedure=procedure, file=name, error=f'{type(error).__name__}: {error}'[:300])
        try:
            pods = self.items('pods', '-n', ns, '-l', 'control-plane=controller-manager')
        except Exception as error:
            pods = []
            self.event('preserve-failed', procedure=procedure, file=procedure + '-manager.log', error=f'{type(error).__name__}: {error}'[:300])
        for pod in pods:
            prefix = procedure + '-manager' + ('' if len(pods) == 1 else '-' + pod['metadata']['uid'])
            keep(prefix + '.log', lambda pod=pod: self.manager_log(pod))
            if restarts(pod):
                keep(prefix + '-previous.log', lambda pod=pod: self.manager_log(pod, '--previous'))

        def objects():
            s = self.snapshot()
            return shared.raw({k: s[k] for k in ('Project', 'Stage', 'Task', 'Job')})
        keep(procedure + '-objects.json', objects)
        self.event('preserved', procedure=procedure, files=kept)

    def diagnose(self):
        """Keep a bounded account of a failure before its namespace is removed."""
        s = self.snapshot()
        return dict(
            projects={p['metadata']['name']: project_view(p) for p in s['Project'][:10]},
            conditions={f"{v['kind']}/{v['metadata']['name']}": [
                {k: str(c.get(k, ''))[:300] for k in ('type', 'status', 'reason', 'message')}
                for c in v.get('status', {}).get('conditions', [])][:12] for v in (s['Stage'] + s['Task'])[:20]},
            pods={p['metadata']['name']: p.get('status', {}).get('phase', '') for p in s['Pod'][:60]})

    # -- cleanup

    def delete(self, path, uid):
        """The API server rejects this deletion if the name now belongs to another object."""
        options = dict(apiVersion='v1', kind='DeleteOptions', preconditions=dict(uid=uid), propagationPolicy='Background')
        self.kubectl('delete', '--raw', path, '-f', '-', input_bytes=shared.raw(options))

    def cleanup(self):
        """Retire Projects while their manager can still settle them, then everything recorded by UID."""
        if not self.ledger['run']:
            return dict(state='nothing created')
        self.announce_teardown()
        ns = self.target.namespace
        with self.processes.scope(self.processes.clock() + CLEANUP_SECONDS):
            nodes = self.patient('nodes', lambda seconds: self.items('nodes', seconds=seconds))
            if [n['metadata']['uid'] for n in nodes] != [self.target.node_uid]:
                raise Failure('cluster node identity differs, nothing was removed')
            current = self.patient('namespace', lambda seconds: self.get('namespace', ns, seconds=seconds))
            if current and not self.ledger['namespace'] and current['metadata'].get('labels', {}).get(RUN_LABEL) == self.ledger['run']:
                self.ledger['namespace'] = current['metadata']['uid']
            self.adopt()
            if current and current['metadata']['uid'] != self.ledger['namespace']:
                raise Failure('namespace was replaced, nothing was removed')
            if current:
                self.retire_owned()
                for value in self.items('projects', '-n', ns):
                    if not value['metadata'].get('deletionTimestamp'):
                        self.delete(f"/apis/{TIDE_API}/namespaces/{ns}/projects/{value['metadata']['name']}", value['metadata']['uid'])
                # A finalizer protects unsettled usage. Removing one by hand would
                # discard that accounting, so an overdue Project keeps everything.
                self.wait('Project accounting cleanup', lambda: not self.items('projects', '-n', ns), CLEANUP_WAIT_SECONDS)
            webhooks = [v for v in self.ledger['created'] if v['kind'].endswith('WebhookConfiguration')]
            self.retire_all(webhooks)
            if current:
                self.delete('/api/v1/namespaces/' + ns, self.ledger['namespace'])
                self.wait('namespace removal', lambda: not self.get('namespace', ns), CLEANUP_WAIT_SECONDS)
        # Two patient reads: the retirement's list and the final check.
        with self.processes.scope(self.processes.clock() + 2 * CLEANUP_READ_ATTEMPTS * CLEANUP_READ_SECONDS):
            self.retire_all([v for v in self.ledger['created'] if v not in webhooks])
            present = self.cluster_objects()
            remaining = [v for v in self.ledger['created']
                         if present.get((v['kind'], v['name']), {}).get('metadata', {}).get('uid') == v['uid']]
            if remaining:
                raise Failure('cluster-scoped objects remain')
        return dict(state='removed', namespaceUID=self.ledger['namespace'], clusterObjects=len(self.ledger['created']))

    def retire_owned(self):
        """Remove namespaced objects whose finalizers only this driver owns. The kit creates none."""

    def retire_all(self, values):
        """Delete each recorded object that still has its recorded UID: one list read, then one delete per object."""
        if not values:
            return
        present = self.cluster_objects()
        for value in values:
            current = present.get((value['kind'], value['name']))
            if current and current['metadata']['uid'] == value['uid']:
                self.delete(CLUSTER_PATHS[value['kind']] + value['name'], value['uid'])

    def run(self):
        state, fields = 'FAIL', {}
        try:
            self.execute()
            state = 'PASS'
        except BaseException as error:
            fields['error'] = f'{type(error).__name__}: {error}'[:500]
            cause = error
            while cause is not None and not isinstance(cause, Mismatch):
                cause = cause.__cause__
            if cause is not None:
                fields['mismatch'] = cause.record
            if self.ledger['namespace']:
                # Cleanup removes the namespace: its manager log and objects are kept first.
                try:
                    with self.processes.scope(self.processes.clock() + 60):
                        self.preserve('run')
                except Exception as failure:
                    self.event('preserve-failed', procedure='run', error=f'{type(failure).__name__}: {failure}'[:300])
                try:
                    with self.processes.scope(self.processes.clock() + 30):
                        fields['diagnosis'] = self.diagnose()
                except Exception as failure:
                    fields['diagnosis'] = type(failure).__name__
        finally:
            try:
                fields['cleanup'] = self.cleanup()
            except BaseException as error:
                state = 'FAIL'
                fields['cleanup'] = dict(state='INCOMPLETE', error=f'{type(error).__name__}: {error}'[:500])
        self.save(state, **fields)
        return state


def plan():
    return dict(mode='INERT', liveActions='NOT RUN', roles=list(ROLES), totalSeconds=TOTAL_SECONDS, workbenchHoldSeconds=HOLD_SECONDS,
                configurations=[dict(name=n, admission=a, dispatch=d) for n, a, d in CONFIGURATIONS],
                legacyHolds=list(HOLDS), sourceSHA256=hashlib.sha256(pathlib.Path(__file__).read_bytes()).hexdigest())


def add_quiet_argument(parser, default=QUIET_SECONDS):
    """Every driver's quiet windows outlast the controllers' periodic requeue; each shrinks with this flag once that backstop is gone."""
    def seconds(text):
        value = float(text)
        if not 0 <= value <= 600:
            raise argparse.ArgumentTypeError('quiet seconds must be between 0 and 600')
        return value
    parser.add_argument('--quiet-seconds', type=seconds, default=default,
                        help=f'length of every quiet window, which outlasts the controllers\' 30 s requeue (default {default})')


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('mode', nargs='?', choices=['plan', 'execute', 'cleanup', 'post-render'], default='plan')
    parser.add_argument('settings', nargs='?', help='overlay file, only for the Helm post-renderer')
    parser.add_argument('--kubeconfig')
    parser.add_argument('--context')
    parser.add_argument('--node-uid')
    parser.add_argument('--namespace')
    parser.add_argument('--image', action='append', default=[], metavar='ROLE=REF@sha256:DIGEST')
    parser.add_argument('--tide', help='absolute path of the tide CLI built from this checkout')
    parser.add_argument('--root', help='fresh evidence directory, or the retained one for cleanup')
    parser.add_argument('--workbench-hold', metavar='DIR', help='existing absolute directory: pause before the last legacy release until DIR/resume exists')
    add_quiet_argument(parser)
    args = parser.parse_args(argv)
    if args.mode == 'post-render':
        post_render(args.settings)
        return 0
    if args.mode == 'plan':
        print(json.dumps(plan(), indent=1))
        return 0
    required = ('kubeconfig', 'context', 'node_uid', 'namespace', 'image', 'tide', 'root')
    if not all(getattr(args, name) for name in required):
        raise Failure('missing explicit arguments: ' + ', '.join('--' + n.replace('_', '-') for n in required if not getattr(args, n)))
    if any('=' not in value for value in args.image) or len({v.split('=', 1)[0] for v in args.image}) != len(args.image):
        raise Failure('each --image must name one distinct role')
    target = Target(args.kubeconfig, args.context, args.node_uid, args.namespace,
                    dict(value.split('=', 1) for value in args.image), args.tide)
    root = pathlib.Path(args.root).resolve()
    pause = args.workbench_hold and pathlib.Path(args.workbench_hold)
    if pause and (args.mode != 'execute' or not pause.is_absolute() or not pause.is_dir()):
        raise Failure('--workbench-hold needs execute and an existing absolute directory')
    if args.mode == 'execute':
        root.mkdir(mode=0o700)
    qualification = Qualification(target, root, pause=pause)
    qualification.quiet_seconds = args.quiet_seconds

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
        qualification.live = True
        state = qualification.run()
    finally:
        signal.signal(signal.SIGTERM, previous)
        qualification.stop_following()
    print(json.dumps(dict(state=state, evidence=str(root / 'evidence.json'))))
    return 0 if state == 'PASS' else 1


if __name__ == '__main__':
    raise SystemExit(main())
