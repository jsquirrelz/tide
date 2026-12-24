"""Offline controls. Git is real. kubectl, helm, openssl and the tide CLI are fakes; no cluster is contacted."""
import calendar
import contextlib
import copy
import hashlib
import io
import json
import pathlib
import tempfile
import time
import unittest
import unittest.mock

import yaml

import admission
import fixture_server

base = admission.base
NODE = '11111111-2222-3333-4444-555555555555'
NS = 'tide-offline'
TIDE = '/fixture/tide'
ROLE = NS + '-manager-role'
# The reviewed fixture endpoint's slots, unless the overlay widens them.
REVIEWED_ENDPOINT_SLOTS = 3
# adm-4 (fba98141): planner Jobs ran 100-240 s, and the fourteen limit roots
# appeared within 13 s, all requesting planners before the first slot was granted.
LIVE_PLANNER_SECONDS = 150
LIVE_REQUEST_SECONDS = 30
ACCOUNT = NS + '-controller-manager'
EPOCH = calendar.timegm((2026, 12, 19, 0, 0, 0))
STAMP = '%Y-%m-%dT%H:%M:%SZ'


def target():
    images = {role: f'docker.io/library/tide-candidate-{role}@sha256:{index:064x}' for index, role in enumerate(base.ROLES, 1)}
    return base.Target('/fixture/kubeconfig', 'fixture', NODE, NS, images, TIDE)


def digest_name(kind, *parts):
    project_uid, parent_uid, revision, key = parts
    return admission.expected_task_name(project_uid, parent_uid, revision, key).replace('task-', kind + '-', 1)


def stamp(seconds):
    return time.strftime(STAMP, time.gmtime(EPOCH + int(seconds)))


def log_line(name, error):
    return json.dumps(dict(level='error', msg='Reconciler error', name=name, namespace=NS, error=error))


class Cluster(base.Runner):
    """A deterministic cluster and manager with virtual time. Each fault corrupts one behaviour."""

    def __init__(self, repository, *faults):
        super().__init__()
        self.real, self.repository, self.faults = base.Runner(), repository, set(faults)
        self.now, self.count, self.commands, self.objects, self.born = 0., 0, [], {}, {}
        self.flags, self.node, self.logs, self.plans, self.deleted = None, NODE, [], {}, []
        self.blobs, self.patched = {}, []
        self.slots = REVIEWED_ENDPOINT_SLOTS
        # Log lines are (virtual time, text); an in-place container restart keeps the old ones as --previous.
        self.previous_logs, self.restarted_in_place = None, False

    # -- clock and identity

    def clock(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds

    def uid(self):
        self.count += 1
        return f'00000000-0000-0000-0000-{self.count:012d}'

    def touch(self, value):
        self.count += 1
        value['metadata']['resourceVersion'] = str(self.count)

    def add(self, value):
        value = copy.deepcopy(value)
        key = value['kind'], value['metadata']['name']
        if key in self.objects:
            raise base.Failure(f'{key} already exists')
        value['metadata'].update(uid=self.uid(), generation=1, creationTimestamp=stamp(self.now))
        value.setdefault('status', {})
        self.touch(value)
        self.objects[key] = value
        self.born[value['metadata']['uid']] = self.now
        return value

    def items(self, kind):
        return [v for (k, _), v in self.objects.items() if k == kind]

    def by_uid(self, uid):
        return next((v for v in self.objects.values() if v['metadata']['uid'] == uid), None)

    def log(self, name, error):
        if 'refusal-without-name' in self.faults and 'cannot depend on itself' in error:
            self.logs += [(self.now, log_line('', error)), (self.now, log_line(name, 'retrying'))]
            return
        if 'container-restart-after-refusal' in self.faults and 'cannot depend on itself' in error:
            # The restarted container never repeats the refusal: only --previous holds it.
            if not self.restarted_in_place:
                self.logs.append((self.now, log_line(name, error)))
                self.previous_logs, self.logs, self.restarted_in_place = self.logs, [], True
                self.manager_pod()['status']['containerStatuses'] = [dict(name='manager', restartCount=1)]
            return
        self.logs.append((self.now, log_line(name, error)))

    # -- manager

    def manager_pod(self):
        return next((v for v in self.items('Pod') if v['metadata'].get('labels', {}).get('control-plane')), None)

    def start_manager(self, restarted=False):
        old = self.manager_pod()
        if old:
            del self.objects['Pod', old['metadata']['name']]
        if 'long-log' in self.faults and old is None:
            # Logged before any Project exists, and alone longer than the driver's read bound.
            self.logs = [(self.now, 'x' * (admission.base.MANAGER_LOG_LIMIT + 1))]
        else:
            self.logs = []
        self.previous_logs = None
        admission_on, dispatch_on = self.flags
        args = [f'--stage-admission-enabled={str(admission_on).lower()}', f'--stage-dispatch-enabled={str(dispatch_on).lower()}']
        self.add(dict(kind='Pod', metadata=dict(name=f'manager-{self.count}', labels={'control-plane': 'controller-manager'}),
                      spec=dict(serviceAccountName=ACCOUNT, containers=[dict(name='manager', args=args, image=target().images['manager'])]),
                      status=dict(conditions=[dict(type='Ready', status='True')])))
        if restarted:
            self.after_restart()

    def after_restart(self):
        for stage in self.items('Stage'):
            status = stage['status']
            pending, admitted = status.get('pendingRevision'), status.get('admittedRevision')
            if 'replan-after-restart' in self.faults and pending and not admitted:
                self.job(admission.PLANNER_PREFIX + 'again-' + stage['metadata']['uid'], stage)
            if 'duplicate-child-after-restart' in self.faults and pending and not admitted and self.children(stage):
                first = self.children(stage)[0]
                duplicate = copy.deepcopy(first)
                duplicate['metadata'] = dict(name=first['metadata']['name'] + '-dup', ownerReferences=first['metadata']['ownerReferences'])
                self.add(duplicate)
            if 'reseal-after-restart' in self.faults and admitted:
                admitted['seal'] = hashlib.sha256(admitted['seal'].encode()).hexdigest()
                self.touch(stage)

    def allowed(self, resource):
        role = self.objects.get(('ClusterRole', ROLE))
        return bool(role) and any(resource in r.get('resources', []) for r in role['rules'])

    # -- controller model

    def advance(self):
        if self.flags is None:
            return
        for project in self.items('Project'):
            if project['spec'].get('topologyMode') == 'stages':
                self.project_step(project)
        self.waiting = []
        for stage in list(self.items('Stage')):
            if ('Stage', stage['metadata']['name']) in self.objects:
                self.stage_step(stage)
        # The live endpoint grants a freed slot to whichever waiter polls first,
        # in no order. Newest first is the order that starves the oldest waiter.
        for stage in sorted(reversed(self.waiting), key=lambda s: self.born[s['metadata']['uid']], reverse=True):
            if self.planning() < self.slots:
                self.start_planner(stage)

    def planning(self):
        return sum(1 for s in self.items('Stage') if (s['status'].get('plannerExecution') or {}).get('settled') is False)

    def start_planner(self, stage):
        status, uid = stage['status'], stage['metadata']['uid']
        revision = status.get('repairRevision', 1)
        job = self.job(f'{admission.PLANNER_PREFIX}{revision}-{uid}', stage)
        status['plannerExecution'] = dict(id=job['metadata']['name'], jobUID=job['metadata']['uid'], revision=revision, at=self.now, settled=False)
        self.touch(stage)

    def project_step(self, project):
        status, name = project['status'], project['metadata']['name']
        if not status.get('git') and self.now - self.born[project['metadata']['uid']] >= 5:
            status['git'] = dict(cloneComplete=True, baseSHA=project['spec']['git']['baseRef'], branchName='tide/run')
        if status.get('stageRootAdmission'):
            return
        ready = (status.get('conditions') or [{}])[0]
        if not (self.flags[0] and ready.get('reason') == admission.ROOT_REFUSED):
            reason = 'RootAdmissionPending' if self.flags[0] else 'StageRuntimeUnavailable'
            status['conditions'] = [dict(type='StageReady', status='False', reason=reason, message='')]
        if self.flags[0] and status.get('git'):
            error = self.admit_root(project)
            # The manager publishes and logs a refusal once, then holds it.
            if error and status['conditions'][0]['reason'] != admission.ROOT_REFUSED:
                status['conditions'] = [dict(type='StageReady', status='False', reason=admission.ROOT_REFUSED, message='Root manifest refused: ' + error)]
                self.touch(project)
                self.log(name, error)

    def read_blobs(self, location):
        """Read this manifest and every other applied Project's unread one from the repository in one process."""
        wanted = sorted({location} | {p['spec']['stageRootManifest']['commit'] + ':' + p['spec']['stageRootManifest']['path']
                                      for p in self.items('Project') if 'stageRootManifest' in p['spec']} - set(self.blobs))
        output = self.real.call(['git', '--git-dir', self.repository, 'cat-file', '--batch'],
                                input_bytes=''.join(w + '\n' for w in wanted).encode())
        for name in wanted:
            header, _, output = output.partition(b'\n')
            _, kind, size = (header.split() + [b'', b''])[:3]
            if kind != b'blob':
                raise base.Failure(f'git cat-file: {name}: {header.decode()}')
            self.blobs[name], output = output[:int(size)], output[int(size) + 1:]

    def admit_root(self, project):
        ref, limits, status = project['spec']['stageRootManifest'], project['spec'].get('stageLimits') or {}, project['status']
        location = ref['commit'] + ':' + ref['path']
        if location not in self.blobs:
            self.read_blobs(location)
        raw = self.blobs[location]
        if len(raw) > limits.get('maxManifestBytes', 262144):
            return 'manifest blob exceeds configured byte limit'
        manifest = json.loads(raw)
        children, most = manifest['children'], limits.get('maxChildren', 16)
        if len(children) > most:
            return f'child manifest requires an array of at most {most} children'
        keys = [c['childKey'] for c in children]
        duplicate = len(set(keys)) != len(keys)
        if duplicate and 'decode-records-pending' not in self.faults:
            return 'invalid or duplicate manifest child key'
        if not status.get('stageRootPending'):
            status['stageRootPending'] = dict(key=dict(revision=1, planDigest=hashlib.sha256(raw).hexdigest()))
            self.touch(project)
        if duplicate:
            return 'invalid or duplicate manifest child key'
        for c in children:
            for d in c['spec'].get('executionDependencies', []):
                if d['childKey'] == c['childKey']:
                    return 'child cannot depend on itself'
                if d['childKey'] not in keys:
                    return f'unresolved manifest child key "{d["childKey"]}"'
        deps = {c['childKey']: [d['childKey'] for d in c['spec'].get('executionDependencies', [])] for c in children}
        if any(self.reaches(deps, d, k) for k in deps for d in deps[k]):
            return 'project dependency barrier cycle: cycle detected'
        puid, pending = project['metadata']['uid'], status['stageRootPending']
        made = {}
        for c in children:
            spec = dict(projectRef=self.ref(project), parentRef=self.ref(project), title=c['spec']['title'], goal=c['spec']['goal'],
                        parentAdmission=dict(revision=1, planDigest=pending['key']['planDigest'], childKey=c['childKey']))
            if 'policy' in c['spec']:
                spec['policy'] = c['spec']['policy']
            made[c['childKey']] = self.add(dict(apiVersion=base.TIDE_API, kind='Stage', spec=spec, metadata=dict(
                name=digest_name('stage', puid, puid, 1, c['childKey']), ownerReferences=[self.owner(project)])))
        for key, deps_of in deps.items():
            if deps_of:
                made[key]['spec']['executionDependencies'] = [dict(target=self.ref(made[d]), revision=1, evidence='accepted') for d in deps_of]
        status['stageRootAdmission'] = dict(pending, seal='root-' + pending['key']['planDigest'], admittedAt=str(self.now))
        status['conditions'] = [dict(type='StageReady', status='False', reason='RootStagesPending', message='')]
        self.touch(project)

    @staticmethod
    def reaches(deps, start, goal, seen=()):
        return start == goal or start not in seen and any(Cluster.reaches(deps, n, goal, seen + (start,)) for n in deps.get(start, []))

    @staticmethod
    def ref(value):
        return dict(kind=value['kind'], name=value['metadata']['name'], uid=value['metadata']['uid'])

    @staticmethod
    def owner(value):
        return dict(apiVersion=base.TIDE_API, kind=value['kind'], name=value['metadata']['name'], uid=value['metadata']['uid'], controller=True)

    def job(self, name, owner):
        project_uid = owner['spec']['projectRef']['uid']
        return self.add(dict(kind='Job', metadata=dict(name=name, ownerReferences=[self.owner(owner)],
                                                         labels={'tideproject.k8s/project-uid': project_uid})))

    def children(self, stage):
        uid = stage['metadata']['uid']
        return [v for v in self.items('Stage') if v['spec']['parentRef']['uid'] == uid] + \
            [t for t in self.items('Task') if (t['spec'].get('stageRef') or {}).get('uid') == uid]

    def project_of(self, value):
        return self.by_uid(value['spec']['projectRef']['uid'])

    def stage_step(self, stage):
        admission_on, dispatch_on = self.flags
        project, status, uid = self.project_of(stage), stage['status'], stage['metadata']['uid']
        planner = status.get('plannerExecution')
        if not planner or planner['revision'] < status.get('repairRevision', 0):
            if dispatch_on and 'live-planner-pace' in self.faults:
                if self.now - self.born[uid] >= LIVE_REQUEST_SECONDS:
                    self.waiting.append(stage)
            elif dispatch_on and self.planning() < self.slots:
                self.start_planner(stage)
            return
        if not planner.get('settled'):
            if self.now - planner['at'] >= (LIVE_PLANNER_SECONDS if 'live-planner-pace' in self.faults else 3):
                self.publish(stage, project, planner['revision'])
            return
        pending, admitted = status.get('pendingRevision'), status.get('admittedRevision')
        if pending and (not admitted or admitted['key'] != pending['key']):
            mode = ((stage['spec'].get('policy') or {}).get('approval') or {}).get('mode') or \
                project['spec']['stageDefaults']['approval']['mode']
            approval = status.get('approval') or {}
            if mode == 'required' and approval.get('key') != pending['key']:
                if (status.get('conditions') or [{}])[0].get('reason') != 'ApprovalRequired':
                    status['conditions'] = [dict(type='Ready', status='False', reason='ApprovalRequired', message='')]
                    self.touch(stage)
                return
            if admission_on:
                error = self.materialize(stage, project)
                reason = error and self.bound(error)
                unpublished = 'collision-unpublished' if reason == admission.A04_FOREIGN_REASON else 'capacity-unpublished'
                if reason and unpublished not in self.faults:
                    self.park(stage, reason, error)
                elif error:
                    self.log(stage['metadata']['name'], error)
            return
        if not admitted or not dispatch_on:
            return
        for child in self.children(stage):
            owned = [j['metadata']['name'] for j in self.items('Job') if j['metadata']['ownerReferences'][0]['uid'] == child['metadata']['uid']]
            if child['kind'] == 'Task' and not owned:
                self.job('tide-stage-task-' + child['metadata']['uid'], child)
            elif child['kind'] == 'Task' and not [n for n in owned if n.startswith('tide-stage-check-')]:
                # The live executor finishes and its independent check Job follows, owned by the same Task.
                self.job('tide-stage-check-' + child['metadata']['uid'], child)
            elif child['kind'] == 'Task' and 'duplicate-check' in self.faults and len(owned) == 2:
                self.job('tide-stage-check-duplicate-' + child['metadata']['uid'], child)
        plan = self.plans[uid, admitted['key']['revision']]
        repairs = project['spec']['stageDefaults']['verification'].get('maxRepairAttempts', 0)
        if not plan['manifest']['children'] and admitted['key']['revision'] == 1 and repairs and not status.get('repairRevision') \
                and fixture_server.outcome(self.subject(plan))['verdict'] == 'REPAIRABLE':
            status['repairRevision'] = 2
            status['verificationExecution'] = dict(targetRevision=1, settled=True)
            status['conditions'] = [dict(type='Ready', status='False', reason='StageRepairRequested', message='')]
            self.touch(stage)

    @staticmethod
    def bound(error):
        """The reason an exhausted Project-wide bound or a squatted child parks under; other refusals stay errors."""
        if error.startswith('project active capacity exceeded'):
            return 'ProjectCapacityExceeded'
        if error.startswith('expanded Project dependency graph exceeds'):
            return 'ProjectGraphEdgeLimitExceeded'
        if error.startswith('pending child identity or ownership collision: '):
            return admission.A04_FOREIGN_REASON
        return None

    def park(self, stage, reason, error):
        """Publish the hold as Waiting once; a parked reconcile logs nothing."""
        conditions = stage['status'].setdefault('conditions', [])
        want = dict(type='Waiting', status='True', reason=reason, message=error)
        if want not in conditions:
            conditions[:] = [c for c in conditions if c['type'] != 'Waiting'] + [want]
            self.touch(stage)

    @staticmethod
    def subject(plan):
        return dict(subject=dict(scope=dict(priorPlan=dict(acceptance=plan['acceptance'], noWork=plan.get('noWork')))))

    def publish(self, stage, project, revision):
        pinned = dict(scope=dict(goal=stage['spec']['goal'], projectRef=stage['spec']['projectRef']), targetRevision=revision,
                      baseCommit=project['status']['git']['baseSHA'], repair=dict(findings=['missing first.txt'] if revision > 1 else []))
        plan = fixture_server.emission(pinned)
        digest = hashlib.sha256(json.dumps(plan, sort_keys=True).encode()).hexdigest()
        self.plans[stage['metadata']['uid'], revision] = plan
        stage['spec']['plan'] = dict(revision=revision, digest=digest, childMode=plan['manifest']['childMode'])
        stage['status']['pendingRevision'] = dict(key=dict(revision=revision, planDigest=digest), childMode=plan['manifest']['childMode'])
        if revision == stage['status'].get('repairRevision'):
            # A repair revision replaces the admission; the evaluated seal stays in the retained evaluator input.
            stage['status']['admittedRevision'] = None
        stage['status']['plannerExecution']['settled'] = True
        stage['metadata']['generation'] += 1
        self.touch(stage)

    def members(self, project_uid):
        return [s for s in self.items('Stage') if s['spec']['projectRef']['uid'] == project_uid] + \
            [t for t in self.items('Task') if (t['spec'].get('projectRef') or {}).get('uid') == project_uid]

    def desired(self, stage, project, pending):
        plan = self.plans[stage['metadata']['uid'], pending['key']['revision']]
        kind = 'Task' if plan['manifest']['childMode'] == 'tasks' else 'Stage'
        result = []
        for c in plan['manifest']['children']:
            name = digest_name(kind.lower(), project['metadata']['uid'], stage['metadata']['uid'], pending['key']['revision'], c['childKey'])
            if kind == 'Task':
                spec = dict(c['spec'], projectRef=self.ref(project), stageRef=dict(
                    name=stage['metadata']['name'], uid=stage['metadata']['uid'], childKey=c['childKey'], **pending['key']))
            else:
                spec = dict(c['spec'], projectRef=self.ref(project), parentRef=self.ref(stage),
                            parentAdmission=dict(childKey=c['childKey'], **pending['key']))
            result.append(dict(apiVersion=base.TIDE_API, kind=kind, spec=spec,
                               metadata=dict(name=name, ownerReferences=[self.owner(stage)])))
        return result

    def materialize(self, stage, project):
        pending, puid = stage['status']['pendingRevision'], project['metadata']['uid']
        wanted = self.desired(stage, project, pending)
        missing = [w for w in wanted if (w['kind'], w['metadata']['name']) not in self.objects]
        error = self.capacity(project, missing)
        if error and 'over-limit-admitted' not in self.faults:
            if 'partial-over-limit' in self.faults and missing:
                self.add(missing[0])
            return error
        for value in wanted:
            existing = self.objects.get((value['kind'], value['metadata']['name']))
            if existing:
                if existing['metadata'].get('ownerReferences') != value['metadata']['ownerReferences']:
                    if 'adopt-foreign' in self.faults:
                        existing['metadata']['ownerReferences'] = value['metadata']['ownerReferences']
                        self.touch(existing)
                    if 'label-foreign' in self.faults:
                        existing['metadata'].setdefault('labels', {})['tideproject.k8s/stage-uid'] = stage['metadata']['uid']
                        self.touch(existing)
                    return (f'pending child identity or ownership collision: {existing["kind"]} {existing["metadata"]["name"]} '
                            f'UID {existing["metadata"]["uid"]} is not controller-owned by Stage {stage["metadata"]["name"]} '
                            f'UID {stage["metadata"]["uid"]}')
                continue
            quota = self.objects.get(('ResourceQuota', admission.QUOTA))
            if value['kind'] == 'Task' and quota:
                used, hard = len(self.items('Task')), int(quota['spec']['hard']['count/tasks.tideproject.k8s'])
                if used >= hard:
                    return (f'tasks.tideproject.k8s "{value["metadata"]["name"]}" is forbidden: exceeded quota: {admission.QUOTA}, '
                            f'requested: count/tasks.tideproject.k8s=1, used: count/tasks.tideproject.k8s={used}, '
                            f'limited: count/tasks.tideproject.k8s={hard}')
            self.add(value)
        if not self.allowed('stages/status') and 'rbac-ignored' not in self.faults:
            return f'stages.tideproject.k8s "{stage["metadata"]["name"]}" is forbidden: cannot patch resource "stages/status"'
        stage['status']['admittedRevision'] = dict(pending, seal=hashlib.sha256(json.dumps(
            sorted(c['metadata']['uid'] for c in self.children(stage))).encode()).hexdigest(), admittedAt=str(self.now))
        stage['status']['conditions'] = [dict(type='Ready', status='False', reason='StageAcceptancePending', message='')]
        self.touch(stage)
        return None

    def capacity(self, project, missing):
        limits, uid = project['spec'].get('stageLimits') or {}, project['metadata']['uid']
        members = self.members(uid) + missing
        stages, tasks = sum(m['kind'] == 'Stage' for m in members), sum(m['kind'] == 'Task' for m in members)
        most_stages, most_tasks = limits.get('maxActiveStages', 64), limits.get('maxActiveTasks', 256)
        if stages > most_stages or tasks > most_tasks:
            return f'project active capacity exceeded: Stages {stages}/{most_stages}, Tasks {tasks}/{most_tasks}'
        hypothetical = dict(Stage=[m for m in members if m['kind'] == 'Stage'], Task=[m for m in members if m['kind'] == 'Task'])
        for value in hypothetical['Stage'] + hypothetical['Task']:
            value['metadata'].setdefault('uid', 'proposed-' + value['metadata']['name'])
        if admission.expanded_edges(hypothetical, uid) > limits.get('maxExpandedEdges', 4096):
            return 'expanded Project dependency graph exceeds configured edge limit'
        return None

    # -- command surface

    def call(self, args, seconds=30, input_bytes=None, limit=64 * 1024**2, allow_nonzero=False):
        self.check()
        self.commands.append(args)
        self.now += .1
        if args[0] == 'git':
            return self.real.call(args, 60, input_bytes, limit, allow_nonzero)
        if args[0] == 'sh':
            inner = args[4:]
            code, output = self.run(inner, input_bytes)
            if args[2].startswith('exec'):
                return output
            return output + f'\nEXIT={code}\n'.encode()
        code, output = self.run(args, input_bytes)
        if code and not allow_nonzero:
            raise base.Failure('direct process nonzero exit')
        if len(output) > limit:
            raise base.Failure('direct output bound')
        return output

    def run(self, args, input_bytes):
        if args[0] == 'openssl':
            for flag in ('-keyout', '-out'):
                pathlib.Path(args[args.index(flag) + 1]).write_bytes(b'fixture ' + flag.encode())
            return 0, b''
        if args[0] == 'helm':
            return self.helm(args)
        if args[0] == TIDE:
            return self.tide(args[args.index('--namespace') + 2:])
        assert args[:5] == ['kubectl', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture'] and \
            args[5].startswith('--request-timeout='), args
        self.advance()
        return self.kubectl(args[6:], input_bytes)

    def helm(self, args):
        if 'tide-crds' in args:
            return 0, yaml.safe_dump(dict(kind='CustomResourceDefinition', metadata=dict(name='stages.tideproject.k8s'),
                                          spec=dict(versions=[dict(schema=dict(openAPIV3Schema=dict(type='object')))]))).encode()
        if 'template' in args:
            return 0, yaml.safe_dump_all(self.rendered()).encode()
        values = json.loads(pathlib.Path(args[args.index('--values') + 1]).read_text())
        self.flags = values['stageAdmissionEnabled'], values['stageDispatchEnabled']
        overlay = json.loads(pathlib.Path(args[len(args) - 1 - args[::-1].index('--post-renderer-args') + 1]).read_text())
        self.slots = overlay.get('maxConcurrent', REVIEWED_ENDPOINT_SLOTS)
        for value in self.rendered():
            if (value['kind'], value['metadata']['name']) not in self.objects:
                value['metadata']['annotations'] = {'meta.helm.sh/release-name': NS, 'meta.helm.sh/release-namespace': NS}
                self.add(value)
        self.start_manager()
        return 0, b''

    def rendered(self):
        rules = [dict(apiGroups=['tideproject.k8s'], resources=['plans/status', 'stages/status', 'tasks/status'], verbs=['get', 'patch', 'update']),
                 dict(apiGroups=['tideproject.k8s'], resources=['stages', 'tasks'], verbs=['*'])]
        return [dict(kind='ClusterRole', metadata=dict(name=ROLE), rules=rules),
                dict(kind='ClusterRoleBinding', metadata=dict(name=NS + '-manager-rolebinding')),
                dict(kind='ValidatingWebhookConfiguration', metadata=dict(name=NS + '-validating'), webhooks=[]),
                dict(kind='Deployment', metadata=dict(name=NS + '-controller-manager'))]

    def tide(self, args):
        if args[0] == 'apply':
            manifest = json.loads(pathlib.Path(args[args.index('-f') + 1]).read_text())
            if manifest['spec'].get('topologyMode') == 'stages' and not self.flags[0]:
                return 1, b'Error: stage admission is disabled'
            if 'apply-unreachable' in self.faults and manifest['metadata']['name'] == 'a05':
                return 1, b'W1219 retrying\n' * 300 + b'Error: Internal error occurred: failed calling webhook: connection refused\n'
            self.add(manifest)
            return 0, b''
        assert args[0] == 'approve', args
        if not args[1].startswith('stage/'):
            return self.candidates(args[1])
        flags = dict(zip(args[2::2], args[3::2]))
        stage = self.objects.get(('Stage', args[1][6:]))
        assert '--resource-version' not in flags, 'status writes move the resourceVersion; it must not fence an approval'
        stale_generation = str(stage['metadata']['generation']) != flags['--generation'] and 'stale-generation-admits' not in self.faults
        if stage['metadata']['uid'] != flags['--expected-uid'] or stale_generation or stage['spec']['projectRef']['uid'] != flags['--project-uid']:
            return 1, b'Error: tide: Stage snapshot or Project identity changed; inspect again'
        key = dict(revision=int(flags['--revision']), planDigest=flags['--digest'])
        plan, pending = stage['spec'].get('plan') or {}, stage['status'].get('pendingRevision') or {}
        if 'stale-approval-admits' not in self.faults and (
                (plan.get('revision'), plan.get('digest')) != (key['revision'], key['planDigest']) or pending.get('key') != key):
            return 1, b'Error: tide: Stage has no matching pending revision and reviewed artifact; inspect again'
        stage['status']['approval'] = dict(key=key, actor=flags['--actor'])
        self.touch(stage)
        return 0, f'Recorded approval for {NS}/{args[1]} revision {key["revision"]} ({key["planDigest"]}); admission and dispatch checks remain pending.'.encode()

    def candidates(self, name):
        project = self.objects[('Project', name)]
        lines = []
        for stage in self.items('Stage'):
            plan, pending = stage['spec'].get('plan'), stage['status'].get('pendingRevision')
            if stage['spec']['projectRef']['uid'] != project['metadata']['uid'] or not plan or not pending:
                continue
            if (stage['status'].get('admittedRevision') or {}).get('key') == pending['key'] or (stage['status'].get('approval') or {}).get('key') == pending['key']:
                continue
            lines.append((stage, f"stage/{stage['metadata']['name']} revision {plan['revision']} digest {plan['digest']} "
                                 f"UID {stage['metadata']['uid']} generation {stage['metadata']['generation']}"))
        if 'ambiguous-approves' in self.faults and lines:
            stage = lines[0][0]
            stage['status']['approval'] = dict(key=stage['status']['pendingRevision']['key'], actor='ambiguous')
            self.touch(stage)
            return 0, b'Recorded approval'
        detail = 'Pending Stage snapshots (inspect before approving):\n  ' + '\n  '.join(sorted(line for _, line in lines))
        return 1, ('Error: tide: Stage approval requires an explicit stage/name and revision/identity flags. ' + detail).encode()

    def kubectl(self, args, input_bytes):
        verb = args[0]
        if verb == 'create':
            return self.create(args, json.loads(input_bytes))
        if verb == 'patch':
            return self.patch(args)
        if verb == 'delete':
            return self.delete(args, json.loads(input_bytes))
        if verb == 'exec':
            return self.exec(args, input_bytes)
        if verb == 'logs':
            pod = self.manager_pod()
            if not pod or args[3] != pod['metadata']['name'] or 'logs-refused' in self.faults:
                return 1, b'Error from server (NotFound): pods not found'
            lines = self.logs
            if '--previous' in args:
                if self.previous_logs is None:
                    return 1, b'previous terminated container "manager" not found'
                lines = self.previous_logs
            since = next((a.split('=', 1)[1] for a in args if a.startswith('--since-time=')), None)
            start = calendar.timegm(time.strptime(since, STAMP)) - EPOCH if since else float('-inf')
            return 0, '\n'.join(line for at, line in lines if at >= start).encode()
        if verb == 'auth':
            allowed = self.allowed('stages/status') or 'rbac-ignored' in self.faults
            return (0, b'yes') if allowed else (1, b'no')
        assert verb == 'get', args
        return 0, self.read(args[1:])

    def refuse(self, webhook, message):
        return 1, f'Error from server (Forbidden): admission webhook "{webhook}" denied the request: {message}'.encode()

    def create(self, args, value):
        dry = '--dry-run=server' in args
        if dry and value['kind'] == 'Project':
            if value['spec'].get('topologyMode') != 'stages':
                return self.refuse('vproject-v1alpha3.kb.io', 'spec.topologyMode must be "stages": the Milestone/Phase/Plan/Wave hierarchy was removed')
            return (1, b'denied: stage admission is disabled') if not self.flags[0] else (0, b'project.tideproject.k8s/x created (server dry run)')
        if value['kind'] == 'Stage':
            project = self.objects.get(('Project', value['spec']['projectRef']['name']))
            if not project or project['metadata']['uid'] != value['spec']['projectRef']['uid']:
                return self.refuse('vstage-v1alpha3.kb.io', 'project identity changed')
            if project['status'].get('stageRootAdmission'):
                return self.refuse('vstage-v1alpha3.kb.io', 'cannot add a child to a sealed Stage batch')
        if value['kind'] == 'Task' and value['spec'].get('stageRef'):
            parent = self.objects[('Stage', value['spec']['stageRef']['name'])]
            if (parent['status'].get('admittedRevision') or {}).get('key', {}).get('revision', 0) >= value['spec']['stageRef']['revision']:
                return self.refuse('vtask-v1alpha3.kb.io', 'cannot add a Task to a sealed Stage batch')
        if dry:
            return 0, b'created (server dry run)'
        return 0, json.dumps(self.add(value)).encode()

    def patch(self, args):
        kind, name = args[1], args[2]
        body = json.loads(args[args.index('-p') + 1])
        if kind == 'task' and '--type=json' in args:
            return self.patch_json(self.objects.get(('Task', name)), body)
        if kind in ('stage', 'task'):
            assert '--dry-run=server' in args and '--type=merge' in args
            if kind == 'stage' and 'webhook-allows-sealed-goal' not in self.faults:
                return self.refuse('vstage-v1alpha3.kb.io', 'sealed Stage proposal is immutable')
            if kind == 'task':
                return self.refuse('vtask-v1alpha3.kb.io', 'admitted task proposal is immutable; rescope its parent Stage')
            return 0, b'patched (server dry run)'
        value = self.objects[{'clusterrole': 'ClusterRole', 'resourcequota': 'ResourceQuota'}[kind], name]
        test, replace = body
        assert test == dict(op='test', path='/metadata/uid', value=value['metadata']['uid'])
        field = replace['path'].strip('/').split('/')
        target = value
        for part in field[:-1]:
            target = target[part]
        target[field[-1]] = replace['value']
        self.touch(value)
        return 0, b''

    def patch_json(self, value, body):
        """RFC 6902 test and remove; one failed test refuses the whole patch, as the API server does."""
        if value is None:
            return 1, b'Error from server (NotFound): tasks.tideproject.k8s not found'
        for op in body:
            *parents, last = op['path'].strip('/').split('/')
            holder = value
            for part in parents:
                holder = holder[int(part)] if isinstance(holder, list) else holder.get(part, {})
            key = int(last) if isinstance(holder, list) else last
            if op['op'] == 'test' and (holder[key] if isinstance(holder, list) and key < len(holder) else
                                       None if isinstance(holder, list) else holder.get(key)) != op['value']:
                return 1, b'The request is invalid: the server rejected our request due to an error in our request'
        for op in body:
            if op['op'] == 'remove':
                *parents, last = op['path'].strip('/').split('/')
                holder = value
                for part in parents:
                    holder = holder[part]
                holder.pop(int(last))
        self.patched.append((value['kind'], value['metadata']['name'], body))
        self.touch(value)
        self.settle(value)
        return 0, b''

    def settle(self, value):
        """A deleting object without finalizers goes; a terminating namespace goes once it holds nothing."""
        meta = value['metadata']
        if meta.get('deletionTimestamp') and not meta.get('finalizers'):
            del self.objects[value['kind'], meta['name']]
        namespace = self.objects.get(('Namespace', NS))
        if namespace and namespace['metadata'].get('deletionTimestamp') and \
                not [k for k in self.objects if k[0] not in base.CLUSTER_PATHS and k[0] != 'Namespace']:
            del self.objects['Namespace', NS]

    def delete(self, args, options):
        value = self.by_uid(options['preconditions']['uid'])
        path = args[args.index('--raw') + 1]
        assert value and path.endswith('/' + value['metadata']['name']), path
        self.deleted.append((value['kind'], value['metadata']['name']))
        if value['metadata'].get('finalizers'):
            value['metadata'].setdefault('deletionTimestamp', str(self.now))
            return 0, b''
        del self.objects[value['kind'], value['metadata']['name']]
        if value['kind'] == 'Pod':
            self.start_manager(restarted=True)
        if value['kind'] == 'Project':
            # The garbage collector follows ownerReferences, so an unowned Task naming the Project stays.
            for member in [m for m in self.members(value['metadata']['uid']) if m['metadata'].get('ownerReferences')]:
                for job in [j for j in self.items('Job') if j['metadata']['ownerReferences'][0]['uid'] == member['metadata']['uid']]:
                    del self.objects['Job', job['metadata']['name']]
                del self.objects[member['kind'], member['metadata']['name']]
        if value['kind'] == 'Namespace':
            # A finalizer nobody removes keeps its object, and the namespace Terminating.
            held = {k: v for k, v in self.objects.items() if k[0] not in base.CLUSTER_PATHS and v['metadata'].get('finalizers')}
            for v in held.values():
                v['metadata'].setdefault('deletionTimestamp', str(self.now))
            self.objects = {k: v for k, v in self.objects.items() if k[0] in base.CLUSTER_PATHS or k in held}
            if held:
                value['metadata']['deletionTimestamp'] = str(self.now)
                self.objects['Namespace', NS] = value
        return 0, b''

    def exec(self, args, input_bytes):
        command = args[args.index('--') + 1:]
        if 'bundle' in command:
            return 0, self.real.call(['git', '--git-dir', self.repository, 'bundle', 'create', '-', 'main'])
        if 'rev-parse' in command:
            return 0, self.real.call(['git', '--git-dir', self.repository, 'rev-parse', 'main'])
        with tempfile.NamedTemporaryFile(suffix='.bundle') as bundle:
            bundle.write(input_bytes)
            bundle.flush()
            self.real.call(['git', '--git-dir', self.repository, 'fetch', '-q', bundle.name, 'main:main'])
        return 0, b''

    def read(self, args):
        kind = args[0]
        name = args[1] if len(args) > 1 and not args[1].startswith('-') else None
        if kind == 'nodes':
            return json.dumps(dict(items=[dict(metadata=dict(uid=self.node))])).encode()
        if kind == 'customresourcedefinition':
            return json.dumps(yaml.safe_load(self.helm(['helm', 'template', 'tide-crds'])[1])).encode()
        if kind == base.CLUSTER_LIST:
            return json.dumps(dict(items=[v for (k, _), v in self.objects.items() if k in base.CLUSTER_PATHS])).encode()
        if kind.endswith('webhookconfigurations'):
            return json.dumps(dict(items=[])).encode()
        if kind == 'projects,stages,tasks,jobs,pods':
            wanted = ('Project', 'Stage', 'Task', 'Job', 'Pod')
            return json.dumps(dict(items=[v for (k, _), v in self.objects.items() if k in wanted])).encode()
        if kind == 'pods':
            return json.dumps(dict(items=[self.manager_pod()])).encode()
        if kind == 'projects':
            return json.dumps(dict(items=self.items('Project'))).encode()
        if kind == 'deployment':
            value = self.objects.get(('Deployment', name))
            return json.dumps(dict(value, status=dict(availableReplicas=1))).encode() if value else b''
        value = next((v for (k, n), v in self.objects.items() if k.lower() == kind.lower() and n == name), None)
        return json.dumps(value).encode() if value else b''


class ChildJobRoleTests(unittest.TestCase):
    def test_a_duplicate_executor_or_unexpected_job_stays_visible(self):
        def job(name, uid):
            return dict(metadata=dict(name=name, uid=uid, ownerReferences=[dict(uid='child')]))
        snapshot = dict(Job=[job('tide-stage-task-a', 'e1'), job('tide-stage-task-b', 'e2'), job('tide-stage-check-a', 'c1'),
                             job('tide-push-a', 'p1'), dict(metadata=dict(name='tide-stage-task-x', uid='x', ownerReferences=[dict(uid='other')]))])
        self.assertEqual(admission.job_roles(snapshot, 'child'), dict(executor=['e1', 'e2'], check=['c1'], other=['p1']))


class CheckJobTests(unittest.TestCase):
    """Admission d01db1c5: beta was accepted at 20:23:32 while alpha's first check ran, so alpha was checked again."""

    def incident(self):
        def stamped(second):
            return f'2026-12-24T20:23:{second:02d}Z'

        def task(uid, attempt, job, reason):
            return dict(kind='Task', metadata=dict(name=uid, uid=uid), spec=dict(stageRef=dict(uid='replay')), status=dict(
                stageExecution=dict(finishedAt=stamped(17)), stageCheckExecution=dict(attempt=attempt, jobName='tide-stage-check-' + job),
                conditions=[dict(type='StageReady', reason=reason, lastTransitionTime=stamped(32))]))

        def job(name, owner, created, completed=None):
            return dict(metadata=dict(name='tide-stage-check-' + name, uid=name, creationTimestamp=stamped(created),
                                      ownerReferences=[dict(uid=owner)]),
                        status=dict(completionTime=stamped(completed)) if completed else {})
        return dict(Stage=[], Task=[task('alpha', 2, 'a2', 'TaskAcceptancePending'), task('beta', 1, 'b1', 'TaskAccepted')],
                    Job=[job('a2', 'alpha', 37), job('b1', 'beta', 22, 31), job('a1', 'alpha', 26, 35)])

    def explained(self, snapshot):
        return admission.checks_explained(snapshot, dict(metadata=dict(uid='replay')))

    def test_a_recheck_after_a_sibling_moved_the_base_is_explained(self):
        self.assertEqual(self.explained(self.incident()), dict(alpha=True, beta=True))

    def test_any_other_second_check_is_a_duplicate(self):
        def sibling_pending(s):
            s['Task'][1]['status']['conditions'][0]['reason'] = 'TaskAcceptancePending'

        def sibling_accepted_before_the_executor_finished(s):
            s['Task'][1]['status']['conditions'][0]['lastTransitionTime'] = '2026-12-24T20:23:16Z'

        def sibling_accepted_after_the_second_check(s):
            s['Task'][1]['status']['conditions'][0]['lastTransitionTime'] = '2026-12-24T20:23:38Z'

        def same_attempt(s):
            s['Task'][0]['status']['stageCheckExecution']['attempt'] = 1

        def not_the_current_job(s):
            s['Task'][0]['status']['stageCheckExecution']['jobName'] = 'tide-stage-check-a1'

        def overlapping(s):
            s['Job'][2]['status']['completionTime'] = '2026-12-24T20:23:39Z'

        def first_still_running(s):
            s['Job'][2]['status'] = {}
        for change in (sibling_pending, sibling_accepted_before_the_executor_finished, sibling_accepted_after_the_second_check,
                       same_attempt, not_the_current_job, overlapping, first_still_running):
            with self.subTest(change=change.__name__):
                snapshot = self.incident()
                change(snapshot)
                self.assertEqual(self.explained(snapshot), dict(alpha=False, beta=True))


class Fixture(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        # Each qualification clones the seed and never writes it, so every test shares one.
        directory = tempfile.TemporaryDirectory()
        cls.addClassCleanup(directory.cleanup)
        seed = pathlib.Path(directory.name) / 'seed'
        seed.mkdir()
        (seed / 'README.md').write_bytes(admission.FIXTURE_README)
        git = ['git', '-C', str(seed), '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false']
        real = base.Runner()
        for args in (['init', '-q', '-b', 'main'], ['add', '.'], ['commit', '-qm', 'fixture']):
            real.call(git + args)
        cls.seed = seed

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = pathlib.Path(directory.name)

    def qualification(self, *faults, name='root', procedures=admission.PROCEDURES):
        repository = self.directory / (name + '.git')
        base.Runner().call(['git', 'clone', '-q', '--bare', str(self.seed), str(repository)])
        cluster = Cluster(str(repository), *faults)
        root = self.directory / name
        root.mkdir(mode=0o700)
        return admission.Admission(target(), root, cluster, cluster.sleep, procedures=procedures), cluster

    def evidence(self, q):
        return json.loads((q.root / 'evidence.json').read_text())

    def results(self, q):
        return {r['id']: r['result'] for r in self.evidence(q)['checks']}


class ProtocolTests(Fixture):
    def test_complete_protocol_records_every_check(self):
        q, cluster = self.qualification()
        state = q.run()
        evidence = self.evidence(q)
        self.assertEqual(state, 'PASS', [e for e in evidence['events'] if e['step'] == 'procedure-failed'])
        self.assertEqual([r['id'] for r in evidence['checks']], list(admission.CHECKS))
        self.assertEqual({r['result'] for r in evidence['checks']}, {'PASS'})
        self.assertEqual(evidence['cleanup']['state'], 'removed')
        self.assertEqual(cluster.objects, {})
        # Cleanup waits on the last procedure's Projects, so only the earlier retirements are awaited.
        self.assertEqual([e['awaited'] for e in evidence['events'] if e['step'] == 'retired'], [True, True, False])
        restarts = [e for e in evidence['events'] if e['step'] == 'restart']
        self.assertEqual([e['label'] for e in restarts], ['after-first-child', 'before-seal', 'after-seal'])
        self.assertTrue(all(e['before'] != e['after'] for e in restarts))
        retained = b''.join(p.read_bytes() for p in q.root.rglob('*') if p.is_file())
        self.assertFalse([s for s in q.secrets if s in retained])

    def test_every_contested_root_plans_within_its_wait_at_live_planner_pace(self):
        # adm-4: fourteen root planners shared three slots granted in no order;
        # stages-exact/x waited eight minutes behind later Projects' roots.
        q, cluster = self.qualification('live-planner-pace', procedures=('A03',))
        q.run()
        failed = [e for e in self.evidence(q)['events'] if e['step'] == 'procedure-failed']
        self.assertEqual(failed, [])
        self.assertEqual({r for c, r in self.results(q).items() if c.startswith('A03.limit.')}, {'PASS'})
        roots = sum(len(v[0]['children']) for v in admission.LIMITS.values()) * 2
        self.assertGreaterEqual(cluster.slots, roots)

    def test_contested_batches_are_both_eligible_before_admission_returns(self):
        q, cluster = self.qualification()
        q.run()
        contested = next(e for e in self.evidence(q)['events'] if e['step'] == 'contested-admission')
        self.assertEqual(set(contested['approvals'].values()), {0})
        self.assertFalse([k for k, v in contested['beforeEnable'].items() if v])
        self.assertEqual((contested['disabled']['admission'], contested['enabled']['admission']), (False, True))
        checks = {r['id']: r for r in self.evidence(q)['checks']}
        self.assertEqual(checks['A03.limit.edges.exact']['observed']['observed']['edges'], 4)
        self.assertEqual(len(checks['A03.limit.tasks.over']['observed']['winners']), 1)

    # Each product defect fails its check, and later procedures still run. One test per procedure, so the
    # fifteen whole runs spread over the driver test shards.
    def test_each_a03_product_defect_fails_its_check_and_later_procedures_still_run(self):
        self.assert_defects({
            'decode-records-pending': 'A03.invalid-root.duplicate-key',
            'over-limit-admitted': 'A03.limit.stages.over',
            'partial-over-limit': 'A03.limit.stages.over',
            'capacity-unpublished': 'A03.limit.stages.over',
            'webhook-allows-sealed-goal': 'A03.api.sealed-goal'})

    def test_each_a04_product_defect_fails_its_check_and_later_procedures_still_run(self):
        self.assert_defects({
            'replan-after-restart': 'A04.restart-after-first-child',
            'duplicate-child-after-restart': 'A04.restart-after-first-child',
            'rbac-ignored': 'A04.before-seal',
            'reseal-after-restart': 'A04.restart-after-seal',
            'duplicate-check': 'A04.restart-after-seal'})

    def test_each_a04_foreign_child_defect_fails_its_check_and_later_procedures_still_run(self):
        self.assert_defects({
            'adopt-foreign': 'A04.foreign-child-refused',
            'label-foreign': 'A04.foreign-child-refused',
            'collision-unpublished': 'A04.foreign-child-refused'})

    def test_each_a05_product_defect_fails_its_check_and_later_procedures_still_run(self):
        self.assert_defects({
            'stale-approval-admits': 'A05.stale-r1',
            'stale-generation-admits': 'A05.stale-version',
            'ambiguous-approves': 'A05.ambiguous'})

    def assert_defects(self, faults):
        for fault, check in faults.items():
            with self.subTest(fault=fault):
                q, cluster = self.qualification(fault, name=fault)
                self.assertEqual(q.run(), 'FAIL')
                results = self.results(q)
                self.assertEqual(results[check], 'FAIL')
                self.assertEqual(sorted(results), sorted(admission.CHECKS))
                procedure = check.split('.')[0]
                self.assertEqual({v for k, v in results.items() if not k.startswith(procedure)}, {'PASS'})
                self.assertEqual(cluster.objects, {})

    def test_a_selected_procedure_runs_and_is_judged_alone(self):
        for procedure in admission.PROCEDURES:
            with self.subTest(procedure=procedure):
                q, cluster = self.qualification(name=procedure, procedures=(procedure,))
                self.assertEqual(q.run(), 'PASS')
                evidence = self.evidence(q)
                self.assertEqual([r['id'] for r in evidence['checks']], [c for c in admission.CHECKS if c.startswith(procedure + '.')])
                self.assertEqual({r['result'] for r in evidence['checks']}, {'PASS'})
                self.assertEqual(bool([e for e in evidence['events'] if e['step'] == 'restart']), procedure == 'A04')
                self.assertEqual([e['step'] for e in evidence['events'] if e['step'] in ('procedure-failed', 'retired')], ['retired'])
                self.assertNotIn('retired Projects', [e.get('label') for e in evidence['events'] if e['step'] == 'wait'])
                self.assertEqual(cluster.objects, {})

    def test_each_a03_group_shares_one_quiet_window(self):
        q, cluster = self.qualification()
        self.assertEqual(q.run(), 'PASS')
        quiet = [e for e in self.evidence(q)['events'] if e['step'] == 'quiet']
        self.assertEqual([(e['label'], e['changed']) for e in quiet], [('invalid roots', []), ('contested admissions', [])])
        self.assertTrue(all(admission.QUIET_SECONDS <= e['seconds'] < 2 * admission.QUIET_SECONDS for e in quiet))

    def test_a_change_during_the_shared_window_fails_only_its_own_check(self):
        def seal_pending(cluster):
            project = next(v for v in cluster.items('Project') if v['metadata']['name'] == 'neg-cycle')
            project['status']['stageRootPending']['seal'] = 'late'

        def reseal_winner(cluster):
            stage = next(v for v in cluster.items('Stage') if v['spec']['projectRef']['name'] == 'tasks-exact'
                         and v['spec']['parentAdmission']['childKey'] == 'x')
            stage['status']['admittedRevision']['seal'] = 'late'
        for waited, drift, check, group in (('refusal of neg-cycle', seal_pending, 'A03.invalid-root.cycle', 'A03.invalid-root.'),
                                            ('contested admission of tasks-exact', reseal_winner, 'A03.limit.tasks.exact', 'A03.limit.')):
            with self.subTest(check=check):
                q, cluster = self.qualification(name=check)
                sleep = q.sleep

                def drifting(seconds, waited=waited, drift=drift, q=q, cluster=cluster):
                    # Quiet windows tick every five seconds; waits every two.
                    if seconds == 5 and not drifting.done and any(
                            e['step'] == 'wait' and e['label'] == waited and e['result'] == 'met' for e in q.events):
                        drift(cluster)
                        drifting.done = True
                    sleep(seconds)
                drifting.done = False
                q.sleep = drifting
                self.assertEqual(q.run(), 'FAIL')
                results = self.results(q)
                self.assertEqual(results[check], 'FAIL')
                self.assertEqual({v for k, v in results.items() if k.startswith(group) and k != check}, {'PASS'})
                self.assertTrue(next(r for r in self.evidence(q)['checks'] if r['id'] == check)['observed']['changed'])

    def test_denied_rbac_is_restored_after_a_failed_procedure(self):
        q, cluster = self.qualification('duplicate-child-after-restart')
        rules = copy.deepcopy(cluster.rendered()[0]['rules'])
        original = q.cleanup
        observed = []

        def cleanup():
            observed.append(copy.deepcopy(cluster.objects[('ClusterRole', ROLE)]['rules']))
            return original()
        q.cleanup = cleanup
        self.assertEqual(q.run(), 'FAIL')
        self.assertEqual(observed, [rules])

    def foreign_task(self, cluster):
        return next((v for v in cluster.items('Task') if admission.FOREIGN_TASK_FINALIZER in v['metadata'].get('finalizers', [])), None)

    def test_cleanup_retires_the_foreign_task_after_a_later_procedure_fails(self):
        q, cluster = self.qualification('stale-approval-admits', procedures=('A04', 'A05'))
        uids = []
        original = q.cleanup

        def cleanup():
            uids.append(self.foreign_task(cluster)['metadata']['uid'])
            return original()
        q.cleanup = cleanup
        self.assertEqual(q.run(), 'FAIL')
        self.assertEqual(self.results(q)['A05.stale-r1'], 'FAIL')
        self.assertEqual(self.evidence(q)['cleanup']['state'], 'removed')
        self.assertEqual(cluster.objects, {})
        # The only finalizer edit is the driver's own, bound to the UID it created.
        self.assertEqual([body for _, _, body in cluster.patched][0][:2], [
            dict(op='test', path='/metadata/uid', value=uids[0]),
            dict(op='test', path='/metadata/finalizers/0', value=admission.FOREIGN_TASK_FINALIZER)])
        self.assertEqual(len(cluster.patched), 1)

    def test_resumed_cleanup_retires_the_foreign_task_from_the_ledger(self):
        q, cluster = self.qualification(procedures=('A04',))
        q.cleanup = lambda: dict(state='deferred')
        q.run()
        self.assertIsNotNone(self.foreign_task(cluster))
        resumed = admission.Admission(target(), q.root, cluster, cluster.sleep)
        resumed.ledger = json.loads((q.root / 'created.json').read_text())
        self.assertEqual(resumed.cleanup()['state'], 'removed')
        self.assertEqual(cluster.objects, {})

    def test_cleanup_never_touches_a_replaced_foreign_task(self):
        q, cluster = self.qualification(procedures=('A04',))
        q.cleanup = lambda: dict(state='deferred')
        q.run()
        foreign = self.foreign_task(cluster)
        foreign['metadata']['uid'] = 'someone-else'
        resumed = admission.Admission(target(), q.root, cluster, cluster.sleep)
        resumed.ledger = json.loads((q.root / 'created.json').read_text())
        with self.assertRaisesRegex(base.Failure, 'namespace removal'):
            resumed.cleanup()
        self.assertEqual(cluster.patched, [])
        self.assertEqual(foreign['metadata']['finalizers'], [admission.FOREIGN_TASK_FINALIZER])

    def test_a_refused_cli_command_records_its_exit_and_output_tail(self):
        q, cluster = self.qualification('apply-unreachable', procedures=('A05',))
        self.assertEqual(q.run(), 'FAIL')
        events = self.evidence(q)['events']
        refused = next(e for e in events if e['step'] == 'command-failed')
        self.assertEqual((refused['label'], refused['exit']), ('tide apply', 1))
        self.assertLessEqual(len(refused['outputTail'].encode()), base.COMMAND_TAIL)
        self.assertTrue(refused['outputTail'].endswith('failed calling webhook: connection refused'))
        failed = next(e for e in events if e['step'] == 'procedure-failed')
        self.assertIn('tide apply: exit 1: Error: Internal error occurred', failed['error'])

    def test_unobserved_steps_fail_closed(self):
        q, cluster = self.qualification()
        cluster.node = 'another-node'
        self.assertEqual(q.run(), 'FAIL')
        evidence = self.evidence(q)
        self.assertIn('identity differs', evidence['error'])
        self.assertEqual({r['result'] for r in evidence['checks']}, {'FAIL'})
        self.assertEqual({r['observed'] for r in evidence['checks']}, {'not observed'})
        self.assertEqual([c for c in cluster.commands if 'get' not in c], [])


class RetentionTests(Fixture):
    """A failed procedure keeps its evidence before cleanup or a later procedure can remove it."""

    def events(self, q, *steps):
        return [e for e in self.evidence(q)['events'] if e['step'] in steps]

    def test_a_failed_procedure_keeps_its_manager_log_and_objects_before_its_projects_are_retired(self):
        q, cluster = self.qualification('decode-records-pending')
        self.assertEqual(q.run(), 'FAIL')
        self.assertEqual(self.results(q)['A03.invalid-root.duplicate-key'], 'FAIL')
        log = (q.root / 'A03-manager.log').read_text().splitlines()
        self.assertTrue([line for line in log if 'invalid or duplicate manifest child key' in line and 'neg-duplicate-key' in line])
        objects = json.loads((q.root / 'A03-objects.json').read_text())
        self.assertEqual(sorted(objects), ['Job', 'Project', 'Stage', 'Task'])
        project = next(p for p in objects['Project'] if p['metadata']['name'] == 'neg-duplicate-key')
        self.assertEqual(admission.condition(project, 'StageReady')['reason'], admission.ROOT_REFUSED)
        steps = [(e['step'], e.get('procedure')) for e in self.events(q, 'procedure-failed', 'preserved', 'retired')
                 if e.get('procedure') == 'A03' or 'neg-duplicate-key' in e.get('projects', [])]
        self.assertEqual(steps, [('procedure-failed', 'A03'), ('preserved', 'A03'), ('retired', None)])
        self.assertEqual(sorted(p.name for p in q.root.glob('A0[45]-*')), [])

    def test_a_preservation_failure_is_recorded_and_never_replaces_the_procedure_failure(self):
        q, cluster = self.qualification('decode-records-pending', procedures=('A03', 'A05'))
        event = q.event

        def failing(step, **fields):
            if step == 'procedure-failed':
                cluster.faults.add('logs-refused')
            return event(step, **fields)
        q.event = failing
        self.assertEqual(q.run(), 'FAIL')
        failed = self.events(q, 'procedure-failed')
        self.assertEqual([(e['procedure'], e['error']) for e in failed], [('A03', 'CheckFailed: A03.invalid-root.duplicate-key')])
        self.assertEqual({e['procedure'] for e in self.events(q, 'preserve-failed')}, {'A03'})
        self.assertFalse((q.root / 'A03-manager.log').exists())
        self.assertTrue((q.root / 'A03-objects.json').exists())
        self.assertEqual({v for k, v in self.results(q).items() if k.startswith('A05.')}, {'PASS'})

    def test_each_restart_keeps_the_outgoing_manager_log(self):
        q, cluster = self.qualification(procedures=('A04',))
        self.assertEqual(q.run(), 'PASS')
        restarts = self.events(q, 'restart')
        self.assertEqual(len(restarts), 3)
        logs = [(q.root / f"manager-{e['before']}.log").read_text() for e in restarts]
        self.assertIn('exceeded quota: ' + admission.QUOTA, logs[0])
        self.assertIn('cannot patch resource', logs[1])

    def test_a_refusal_logged_before_an_in_place_container_restart_is_found(self):
        q, cluster = self.qualification('container-restart-after-refusal', procedures=('A03',))
        self.assertEqual(q.run(), 'PASS', self.events(q, 'procedure-failed'))
        self.assertTrue(cluster.restarted_in_place)
        reason = next(r for r in self.evidence(q)['checks'] if r['id'] == 'A03.invalid-root.self')['observed']['reason']
        self.assertTrue(all('child cannot depend on itself' in line and 'neg-self' in line for line in reason) and reason)
        # The rollout that switches admission off keeps the outgoing Pod's log and its previous container's.
        contested = self.events(q, 'contested-admission')[0]
        outgoing = contested['disabled']['previousManagerPodUID']
        self.assertIn('child cannot depend on itself', (q.root / f'manager-{outgoing}-previous.log').read_text())
        self.assertTrue((q.root / f"manager-{contested['enabled']['previousManagerPodUID']}.log").exists())

    def test_a_refusal_is_found_when_the_whole_manager_log_exceeds_the_read_bound(self):
        q, cluster = self.qualification('long-log', procedures=('A03',))
        self.assertEqual(q.run(), 'PASS', self.events(q, 'procedure-failed'))
        # A log over the bound is not kept at the rollout, and the loss is recorded.
        self.assertTrue(self.events(q, 'manager-log-lost'))

    def test_a_refusal_counts_only_with_its_project_on_the_same_line(self):
        q, cluster = self.qualification('refusal-without-name', procedures=('A03',))
        self.assertEqual(q.run(), 'FAIL')
        self.assertEqual(self.results(q)['A03.invalid-root.self'], 'FAIL')
        self.assertIn('timed out: refusal of neg-self', self.events(q, 'procedure-failed')[0]['error'])


class ViewTests(unittest.TestCase):
    def test_child_names_match_the_go_derivation(self):
        # Pinned from internal/stage pendingChildName for the same tuple.
        self.assertEqual(admission.expected_task_name('11111111-2222-3333-4444-555555555555',
                                                      'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee', 1, 'solo'),
                         'task-ac88b82701adbf6c8ad8996f5ef3bfc55c156cddfd81f023bb9f')

    def test_status_denial_removes_only_the_named_subresource(self):
        rules = [dict(resources=['plans/status', 'stages/status'], verbs=['patch']), dict(resources=['stages/status'], verbs=['update']),
                 dict(resources=['stages'], verbs=['*'])]
        self.assertEqual(admission.deny_status(rules, 'stages/status'),
                         [dict(resources=['plans/status'], verbs=['patch']), dict(resources=['stages'], verbs=['*'])])
        self.assertEqual(rules[0]['resources'], ['plans/status', 'stages/status'])

    def test_expanded_edges_follow_leaves_of_accepted_targets(self):
        def stage(uid, parent, deps=()):
            return dict(kind='Stage', metadata=dict(uid=uid), spec=dict(projectRef=dict(uid='p'), parentRef=dict(uid=parent),
                        executionDependencies=[dict(target=dict(uid=d), evidence='accepted') for d in deps]))

        def task(uid, parent):
            return dict(kind='Task', metadata=dict(uid=uid), spec=dict(projectRef=dict(uid='p'), stageRef=dict(uid=parent)))
        snapshot = dict(Stage=[stage('x', 'p'), stage('y', 'p'), stage('z', 'p', ('x', 'y'))], Task=[])
        self.assertEqual(admission.expanded_edges(snapshot, 'p'), 2)
        snapshot['Task'] = [task('x1', 'x'), task('x2', 'x'), task('y1', 'y')]
        self.assertEqual(admission.expanded_edges(snapshot, 'p'), 3)

    def test_project_manifest_pins_the_root_commit_and_limits(self):
        fixture = dict(path='roots/a.json', commit='a' * 40, sha256='b' * 64, sourceUID=admission.FIXTURE_SOURCE)
        value = admission.project_manifest(target(), 'neg-a', fixture, dict(maxChildren=2), 'required', 1)
        spec = value['spec']
        self.assertEqual((spec['git']['baseRef'], spec['stageRootManifest']), (fixture['commit'], fixture))
        self.assertEqual((spec['stageLimits'], spec['stageDefaults']['approval'], spec['topologyMode']),
                         (dict(maxChildren=2), dict(mode='required'), 'stages'))
        self.assertEqual(spec['stageDefaults']['verification']['maxRepairAttempts'], 1)
        self.assertEqual(spec['subagent']['image'], target().images['worker'])

    def test_fixture_resources_replace_only_the_planner(self):
        items = admission.fixture_resources(target())
        config = next(v for v in items if v['metadata']['name'] == 'stage-inference-fixture')
        self.assertEqual(config['data']['server.py'], (admission.HERE / 'fixture_server.py').read_text())
        self.assertEqual(config['data']['launcher.py'], (base.HERE.parent / 'stage-cpu-comparison/testdata/parent-reviewed-auth-launcher.py').read_text())
        self.assertEqual(len(items), len(base.support_resources(target())))


class FixtureServerTests(unittest.TestCase):
    def pinned(self, goal, revision=1, findings=()):
        return dict(scope=dict(goal=goal, projectRef=dict(uid='p')), targetRevision=revision, baseCommit='c' * 40,
                    repair=dict(findings=list(findings)))

    def test_every_root_goal_has_a_valid_emission(self):
        goals = {c['spec']['goal'] for m in [admission.A04_ROOTS, admission.A05_ROOTS] + [v[0] for v in admission.LIMITS.values()]
                 for c in m['children']} | {'A03_HOLD'}
        for goal in sorted(goals):
            with self.subTest(goal=goal):
                value = fixture_server.emission(self.pinned(goal))
                manifest = value['manifest']
                self.assertEqual(manifest['manifestVersion'], 1)
                self.assertEqual(bool(manifest['children']), not value.get('noWork'))
                for child in manifest['children']:
                    if manifest['childMode'] == 'tasks':
                        self.assertIn(child['spec']['promptPath'], value['taskPrompts'])
                        self.assertEqual(child['spec']['declaredOutputPaths'], child['spec']['filesTouched'])

    def test_limit_batches_have_the_sizes_the_driver_expects(self):
        for name, (manifest, _, _, per_batch, _) in admission.LIMITS.items():
            with self.subTest(limit=name):
                goal = next(c['spec']['goal'] for c in manifest['children'] if c['childKey'] == 'x')
                self.assertEqual(len(fixture_server.emission(self.pinned(goal))['manifest']['children']), per_batch)

    def test_gated_goal_claims_no_work_then_repairs(self):
        first = fixture_server.emission(self.pinned('A05_GATED'))
        self.assertEqual(first['noWork']['evidenceRefs'][0]['sha256'], hashlib.sha256(admission.FIXTURE_README).hexdigest())
        self.assertEqual(fixture_server.outcome(dict(subject=dict(scope=dict(priorPlan=first))))['verdict'], 'REPAIRABLE')
        second = fixture_server.emission(self.pinned('A05_GATED', 2, ['missing first.txt']))
        self.assertEqual([c['childKey'] for c in second['manifest']['children']], ['first'])
        self.assertEqual(fixture_server.outcome(dict(subject=dict(scope=dict(priorPlan=second))))['verdict'], 'APPROVED')
        with self.assertRaises(ValueError):
            fixture_server.emission(self.pinned('UNKNOWN'))

    def test_executor_writes_the_file_its_prompt_names(self):
        value = fixture_server.emission(self.pinned('A03_PAIR:x'))
        prompt = value['taskPrompts']['tasks/x-2.md']
        body = dict(tools=[], messages=[dict(role='user', content=prompt)])
        self.assertEqual(fixture_server.respond(body), ('write_file', dict(path='x-2.txt', content='fixture x-2')))
        gate = value['manifest']['children'][1]['spec']['verification']['gateCommand']
        self.assertEqual(gate, 'test "$(cat x-2.txt)" = "fixture x-2"')
        body['messages'].append(dict(role='tool', content='ok'))
        self.assertIsNone(fixture_server.respond(body))

    def test_server_binds_one_fresh_credential(self):
        self.assertEqual((admission.HERE / 'fixture_server.py').read_text().count('__FRESH_INFERENCE_AUTHORIZATION__'), 1)


class InputTests(unittest.TestCase):
    def test_default_is_inert_and_execution_needs_every_identity(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            self.assertEqual(admission.main([]), 0)
        plan = json.loads(out.getvalue())
        self.assertEqual((plan['mode'], plan['checks']), ('INERT', list(admission.CHECKS)))
        with self.assertRaisesRegex(base.Failure, '--kubeconfig.*--node-uid.*--tide'):
            admission.main(['execute'])

    def test_procedure_selects_the_planned_checks(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            self.assertEqual(admission.main(['--procedure', 'A05', '--procedure', 'A03']), 0)
        plan = json.loads(out.getvalue())
        self.assertEqual(plan['procedures'], ['A03', 'A05'])
        self.assertEqual(plan['checks'], [c for c in admission.CHECKS if not c.startswith('A04.')])
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
            admission.main(['--procedure', 'A06'])
        selected = []
        with tempfile.TemporaryDirectory() as directory, contextlib.redirect_stdout(io.StringIO()), \
                unittest.mock.patch.object(admission.Admission, 'run', lambda q: selected.append(q.procedures) or 'PASS'):
            images = [f'{role}={ref}' for role, ref in target().images.items()]
            self.assertEqual(admission.main(['execute', '--procedure', 'A05', '--kubeconfig', '/fixture/kubeconfig', '--context', 'fixture',
                                             '--node-uid', NODE, '--namespace', NS, '--tide', TIDE, '--root', directory + '/run',
                                             *(a for i in images for a in ('--image', i))]), 0)
        self.assertEqual(selected, [('A05',)])

    def test_checks_are_unique(self):
        self.assertEqual(len(set(admission.CHECKS)), len(admission.CHECKS))


if __name__ == '__main__':
    unittest.main()
