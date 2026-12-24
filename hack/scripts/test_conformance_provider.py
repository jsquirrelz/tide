"""Offline checks for the provider conformance driver. No cluster, image or provider is contacted."""

import base64
import json
import pathlib
import re
import tempfile
import unittest

if __package__:
    from . import conformance_provider as cp
else:
    import conformance_provider as cp

PROJECT_UID = '11111111-1111-4111-8111-111111111111'
ROOT_UID = '22222222-2222-4222-8222-222222222222'
TASK_UIDS = ('33333333-3333-4333-8333-333333333333', '44444444-4444-4444-8444-444444444444')
FOREIGN_UID = '55555555-5555-4555-8555-555555555555'
KEY = 'sk-test-never-in-argv'
BRANCH = 'tide/run-conformance-fixture-project-1'


def condition(kind, status, reason):
    return dict(type=kind, status=status, reason=reason)


def ref(uid):
    return dict(kind='Project', name=cp.PROJECT, uid=uid)


def receipt(state='Completed', **fields):
    return dict(id='e-' + state, state=state, output=dict(path='out.json', commit='c' * 40, sha256='0' * 64, sourceUID='x'), **fields)


def snapshot(accepted=True):
    """An accepted two-Task Project, as kubectl returns it."""
    project = dict(kind='Project', metadata=dict(name=cp.PROJECT, uid=PROJECT_UID),
                   status=dict(git=dict(branchName=BRANCH),
                               conditions=[condition('StageReady', 'True' if accepted else 'False',
                                                     'StageProjectAccepted' if accepted else 'StageAcceptancePending')]))
    root = dict(kind='Stage', metadata=dict(name='root', uid=ROOT_UID),
                spec=dict(projectRef=ref(PROJECT_UID), parentRef=ref(PROJECT_UID)),
                status=dict(plannerExecution=receipt(), verificationExecution=receipt(),
                            admittedRevision=dict(seal='s', key=dict(revision=1)),
                            loopStatus=dict(lastEvaluation=dict(decision='APPROVED'))))
    tasks = [dict(kind='Task', metadata=dict(name=f'task-{n}', uid=uid),
                  spec=dict(projectRef=ref(PROJECT_UID), stageRef=dict(kind='Stage', name='root', uid=ROOT_UID, revision=1)),
                  status=dict(stageExecution=receipt(), stageCheckExecution=receipt()))
             for n, uid in enumerate(TASK_UIDS)]
    return dict(project=project, stages=[root], tasks=tasks)


def repository_output(files=None, authors=TASK_UIDS):
    files = dict({'conform.go': 'package main\n\nfunc Conform(name string) string { return "Conformant, " + name + "!" }',
                  'salute.go': 'package main\n\nfunc Salute(name string) string { return "Salutations, " + name + "!" }'},
                 **(files or {}))
    out = ['@@tip ' + 'a' * 40]
    for name, text in files.items():
        out += ['@@file ' + name, *([text] if text else []), '@@end']
    out += ['@@log', 'Merge Task integration', *(f'tide: task {uid} authored' for uid in authors), 'seed']
    return '\n'.join(out) + '\n'


class FakeKube:
    """Answers the driver's kubectl calls from scripted snapshots and records every argument list.
    A None snapshot fails that read."""

    def __init__(self, snapshots, repo=None, project_exists=False, watch=cp.FIXTURE_NAMESPACE):
        self.snapshots, self.repo, self.project_exists, self.watch = list(snapshots), repo, project_exists, watch
        self.calls, self.current = [], None

    def __call__(self, *args, stdin=None, check=True):
        self.calls.append((args, stdin))
        if args[0] == 'cluster-info':
            return 'Kubernetes control plane is running\n'
        if args[0] == 'config':
            return 'kind-conformance\n'
        if args[:2] == ('get', 'deployment'):
            env = [dict(name='WATCH_NAMESPACE', value=self.watch)]
            return json.dumps(dict(items=[dict(metadata=dict(name='tide-controller-manager'), spec=dict(
                template=dict(spec=dict(containers=[dict(name='manager', env=env)]))))]))
        if args[0] == 'get' and '--ignore-not-found' in args:
            if args[1] == 'project':
                return 'project/x\n' if self.project_exists else ''
            return f'{args[1]}/{args[2]}\n'
        if args[:2] == ('get', 'project'):
            if self.snapshots:
                self.current = self.snapshots.pop(0)
            if self.current is None:
                raise RuntimeError('etcdserver: request timed out')
            return json.dumps(self.current['project'])
        if args[:2] == ('get', 'stages'):
            return json.dumps(dict(items=self.current['stages']))
        if args[:2] == ('get', 'tasks'):
            return json.dumps(dict(items=self.current['tasks']))
        if args[0] == 'exec':
            if self.repo is None:
                raise RuntimeError('exec failed')
            return self.repo
        return ''

    def json(self, *args):
        return json.loads(self(*args, '-o', 'json'))


class Environment(unittest.TestCase):
    def setUp(self):
        self.home = pathlib.Path(tempfile.mkdtemp())
        (self.home / '.tide').mkdir()
        (self.home / '.tide' / 'anthropic.key').write_text(KEY + '\n')
        self.routes = cp.ROUTES.read_text()
        self.fixture = cp.FIXTURE.read_text()
        self.env = dict(PROVIDER='anthropic', MODEL='claude-haiku-4-5')

    def configure(self, **env):
        return cp.configure(dict(self.env, **env), self.home, self.routes, self.fixture)


class Offline(Environment):
    def test_key_variable_comes_from_the_credproxy_route_table(self):
        routes = cp.key_variables(self.routes)
        self.assertEqual(routes.get('anthropic'), 'ANTHROPIC_API_KEY')
        self.assertEqual(routes.get('openai'), 'OPENAI_API_KEY')
        added = self.routes + '\nvar exampleRoute = providerRoute{\n\tPrefix:    "/example",\n\tKeyEnvVar: "EXAMPLE_API_KEY",\n}\n'
        self.assertEqual(cp.key_variables(added)['example'], 'EXAMPLE_API_KEY')

    def test_refusals_precede_any_cluster_call(self):
        cases = [dict(PROVIDER=''), dict(MODEL=''), dict(PROVIDER='unrouted'), dict(MODEL='bad model'),
                 dict(PROVIDER='openai'), dict(TIMEOUT_SECS='5'), dict(NAMESPACE='Bad_Namespace'), dict(IMAGE='a b')]
        for case in cases:
            with self.subTest(case=case), self.assertRaises(cp.Refusal):
                self.configure(**case)
        (self.home / '.tide' / 'anthropic.key').write_text('  \n')
        with self.assertRaises(cp.Refusal):
            self.configure()

    def test_uncapped_fixture_is_refused(self):
        self.fixture = re.sub(r'absoluteCapCents: \d+', 'rollingWindowDuration: 24h', self.fixture)
        with self.assertRaisesRegex(cp.Refusal, 'absoluteCapCents'):
            self.configure()

    def test_fixture_is_a_stage_project_with_every_placeholder_substituted(self):
        config = self.configure(NAMESPACE='tide-conformance-b', IMAGE='registry.example/worker@sha256:' + 'f' * 64)
        text = cp.render_project(self.fixture, config)
        self.assertRegex(text, r'(?m)^  topologyMode: stages$')
        self.assertRegex(text, r'(?m)^  namespace: tide-conformance-b$')
        for value in ('vendor: anthropic', 'model: claude-haiku-4-5', 'providerSecretRef: tide-secrets-anthropic',
                      'credsSecretRef: tide-secrets-anthropic', 'image: registry.example/worker@sha256:'):
            self.assertIn(value, text)
        self.assertNotRegex(text, r'__[A-Z_]+__|Milestone|kind: Plan|kind: Phase|gates:')
        for name, declaration in cp.OUTPUTS.items():
            self.assertIn(name, text)
            self.assertIn(declaration, text)

    def test_legs_match_the_go_record_gate(self):
        gate = (cp.REPO / 'pkg/dispatch/vendor_registry_test.go').read_text()
        declared = re.search(r'var conformanceLegs = \[\]string\{(.*?)\}', gate, re.S).group(1)
        self.assertEqual(tuple(re.findall(r'"([^"]+)"', declared)), cp.LEGS)

    def test_secret_carries_the_routed_variable_and_an_empty_git_token(self):
        manifest = json.loads(cp.secret_manifest(self.configure(), KEY))
        self.assertEqual(manifest['metadata'], dict(name='tide-secrets-anthropic', namespace=cp.FIXTURE_NAMESPACE))
        self.assertEqual({k: base64.b64decode(v).decode() for k, v in manifest['data'].items()},
                         dict(ANTHROPIC_API_KEY=KEY, GIT_PAT=''))


class Legs(unittest.TestCase):
    def legs(self, snap, repo=repository_output()):
        view = cp.parse_repository(repo) if repo is not None else None
        return cp.verifier_leg(snap), cp.planner_leg(snap), cp.executor_leg(snap, view, BRANCH)

    def test_accepted_project_passes_every_leg(self):
        for result, detail in self.legs(snapshot()):
            self.assertEqual(result, 'PASS', detail)

    def test_each_verdict_is_conformant_and_an_unparsed_one_is_not(self):
        for decision in cp.VERDICTS:
            snap = snapshot()
            snap['stages'][0]['status']['loopStatus']['lastEvaluation']['decision'] = decision
            self.assertEqual(cp.verifier_leg(snap)[0], 'PASS', decision)
        for decision in (None, 'approved', 'UNKNOWN'):
            snap = snapshot()
            snap['stages'][0]['status']['loopStatus']['lastEvaluation']['decision'] = decision
            self.assertEqual(cp.verifier_leg(snap)[0], 'FAIL', decision)

    def test_verifier_leg_fails_without_a_retained_check_or_outcome(self):
        mutations = {
            'check failed': lambda s: s['tasks'][1]['status'].update(stageCheckExecution=receipt('Failed')),
            'check output missing': lambda s: s['tasks'][0]['status']['stageCheckExecution'].pop('output'),
            'no check ran': lambda s: [t['status'].pop('stageCheckExecution') for t in s['tasks']],
            'outcome unknown': lambda s: s['stages'][0]['status'].update(verificationExecution=receipt('Unknown')),
            'no outcome': lambda s: s['stages'][0]['status'].pop('verificationExecution'),
        }
        for name, mutate in mutations.items():
            snap = snapshot()
            mutate(snap)
            self.assertEqual(cp.verifier_leg(snap)[0], 'FAIL', name)

    def test_planner_leg_needs_an_admitted_proposal_with_a_child(self):
        mutations = {
            'planner failed': lambda s: s['stages'][0]['status'].update(plannerExecution=receipt('Failed')),
            'never sealed': lambda s: s['stages'][0]['status']['admittedRevision'].pop('seal'),
            'no child at the admitted revision': lambda s: [t['spec']['stageRef'].update(revision=2) for t in s['tasks']],
            'children of another Project': lambda s: [t['spec']['projectRef'].update(uid=FOREIGN_UID) for t in s['tasks']],
            'no root': lambda s: s['stages'][0]['spec']['parentRef'].update(kind='Stage'),
        }
        for name, mutate in mutations.items():
            snap = snapshot()
            mutate(snap)
            self.assertEqual(cp.planner_leg(snap)[0], 'FAIL', name)

    def test_executor_leg_reads_both_files_and_two_task_authors(self):
        cases = {
            'missing file': repository_output(files={'salute.go': ''}),
            'wrong function': repository_output(files={'conform.go': 'package main\n\nfunc Conform() string'}),
            'one author': repository_output(authors=TASK_UIDS[:1]),
            'foreign author': repository_output(authors=(TASK_UIDS[0], FOREIGN_UID)),
            'one author twice': repository_output(authors=(TASK_UIDS[0], TASK_UIDS[0])),
            'unreadable': None,
        }
        for name, repo in cases.items():
            self.assertEqual(self.legs(snapshot(), repo)[2][0], 'FAIL', name)
        self.assertEqual(cp.executor_leg(snapshot(), cp.parse_repository(repository_output()), '')[0], 'FAIL')


class Driver(Environment):
    def run_main(self, kube, *argv):
        lines, clock = [], [0.0]

        def sleep(seconds):
            clock[0] += seconds
        status = cp.main(list(argv), env=dict(self.env, TIMEOUT_SECS='60'), home=self.home, kube=kube,
                         out=lines.append, clock=lambda: clock[0], sleep=sleep, today='2026-12-22')
        return status, lines

    def test_accepted_run_writes_a_record_the_go_gate_reads(self):
        pending = snapshot(accepted=False)
        kube = FakeKube([pending, pending, snapshot()], repo=repository_output())
        path = pathlib.Path(tempfile.mkdtemp()) / 'records' / 'anthropic.md'
        status, lines = self.run_main(kube, f'--record={path}')
        self.assertEqual(status, 0, '\n'.join(lines))
        self.assertIn('wait ended: accepted', lines)
        # The parsing pkg/dispatch.TestEnabledVendorsHaveConformanceRecord applies.
        results, leg = {}, None
        for line in path.read_text().splitlines():
            if line.startswith('LEG:'):
                leg = line[4:].strip()
            elif line.startswith('RESULT:') and leg:
                results[leg], leg = line[7:].strip(), None
        self.assertEqual(results, {leg: 'PASS' for leg in cp.LEGS})
        self.assertIn('vendor: anthropic\nmodel: claude-haiku-4-5\ndate: 2026-12-22\ncluster: kind-conformance', path.read_text())

    def test_key_reaches_the_cluster_only_on_stdin_of_a_create(self):
        kube = FakeKube([snapshot()], repo=repository_output())
        self.run_main(kube)
        self.assertFalse([args for args, _ in kube.calls if any(KEY in a for a in args)])
        carriers = [args for args, stdin in kube.calls if stdin and base64.b64encode(KEY.encode()).decode() in stdin]
        self.assertEqual(carriers, [('create', '-f', '-')])
        project = next(stdin for args, stdin in kube.calls if args == ('apply', '-f', '-'))
        self.assertNotIn(KEY, project)

    def test_fail_closed_condition_ends_the_wait_and_fails(self):
        failed = snapshot(accepted=False)
        failed['stages'][0]['status']['conditions'] = [condition('Ready', 'False', 'StageOutcomeFailed')]
        failed['stages'][0]['status']['loopStatus']['lastEvaluation']['decision'] = None
        kube = FakeKube([failed], repo=repository_output())
        status, lines = self.run_main(kube)
        self.assertEqual(status, 1)
        self.assertIn('wait ended: Stage/root Ready=False StageOutcomeFailed', lines)
        reads = [args for args, _ in kube.calls if args[:2] == ('get', 'project') and '--ignore-not-found' not in args]
        self.assertEqual(len(reads), 1)

    def test_a_failed_read_keeps_waiting_on_the_last_snapshot(self):
        pending = snapshot(accepted=False)
        status, lines = self.run_main(FakeKube([pending, None, snapshot()], repo=repository_output()))
        self.assertEqual(status, 0, '\n'.join(lines))
        self.assertTrue(any('snapshot read failed' in line for line in lines), lines)

    def test_timeout_still_records_partial_evidence(self):
        pending = snapshot(accepted=False)
        kube = FakeKube([pending], repo=None)
        status, lines = self.run_main(kube)
        self.assertEqual(status, 1)
        self.assertIn('wait ended: timeout', lines)
        self.assertTrue(any(line.startswith('LEG executor-smoke: FAIL') for line in lines), lines)

    def test_cluster_preconditions_refuse_before_any_write(self):
        for kube, reason in ((FakeKube([], project_exists=True), 'already exists'),
                             (FakeKube([], watch='tide-system'), 'watches')):
            status, lines = self.run_main(kube)
            self.assertEqual(status, 1)
            self.assertTrue(any(reason in line for line in lines), lines)
            self.assertFalse([args for args, _ in kube.calls if args[0] in ('apply', 'create', 'delete')])


if __name__ == '__main__':
    unittest.main()
