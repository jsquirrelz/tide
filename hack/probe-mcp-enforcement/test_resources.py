"""Regression checks for evidence that could otherwise report false success."""
from copy import deepcopy
import json
from pathlib import Path
import tempfile
import unittest

from resources import check_capture, run
from workloads import restart


def fixture():
    request = lambda key: {'key': key, 'status': 200, 'completed': True}
    client = {'single': {'requests': [request('slow-single-'+str(index)) for index in range(2)]},
              'aggregate': [{'target': target, 'requests': [request(f'slow-{target}-{index}-0')]}
                            for index, target in enumerate(('a', 'a', 'b', 'b'))]}
    keys = ['positive', 'burst', 'burst', 'after-restart', 'before-recovery', 'before-recovery', 'after-recovery', 'after-recovery',
            'slow-single-0', 'slow-single-1', 'slow-a-0-0', 'slow-a-1-0', 'slow-b-2-0', 'slow-b-3-0', 'large', 'deadline', 'upstream-error', 'resource-positive']
    rows = [{'params': {'arguments': {'key': key}}, 'active': 1,
             'headers': {'authorization': 'Bearer anonymous-fixture', 'x-tenant': 'approved'}} for key in keys]
    return rows, client


class ResourceEvidenceTests(unittest.TestCase):
    def test_timeout_is_not_proof_of_no_forward_or_no_debit(self):
        rows, client = fixture()
        client['single']['requests'][0].update(status=504, completed=False)
        evidence = check_capture(rows, client, 6)
        self.assertEqual(evidence['timedOutForwards'], 1)
        self.assertEqual(evidence['resourceCompleted'], 5)
        rows = [row for row in rows if row['params']['arguments']['key'] != 'slow-single-0']
        self.assertEqual(check_capture(rows, client, 6)['unforwardedDebits'], 1)
        with self.assertRaisesRegex(AssertionError, 'exceeded durable admissions'):
            check_capture(rows, client, 4)

    def test_exact_positive_capture(self):
        rows, client = fixture()
        self.assertEqual(check_capture(rows, client, 6)['upstreamCalls'], 18)

    def test_missing_duplicate_or_unexpected_forward_fails(self):
        rows, client = fixture()
        for changed in (rows[:-1], rows+[deepcopy(rows[-1])], rows+[deepcopy(rows[0])]):
            with self.subTest(length=len(changed)), self.assertRaises(AssertionError):
                check_capture(changed, client, 6)

    def test_false_client_success_or_concurrency_claim_fails(self):
        rows, client = fixture()
        client['aggregate'][0]['requests'][0]['completed'] = False
        with self.assertRaises(AssertionError):
            check_capture(rows, client, 6)
        for key, active in (('slow-single-0', 17), ('slow-a-0-0', 33)):
            rows, client = fixture()
            next(row for row in rows if row['params']['arguments']['key'] == key)['active'] = active
            with self.subTest(key=key), self.assertRaises(AssertionError):
                check_capture(rows, client, 6)

    def test_old_authority_and_oversized_input_must_never_forward(self):
        for key in ('old-signing-key', 'old-connection', 'direct', 'unexpected', 'x'*25000):
            rows, client = fixture()
            rows[0]['params']['arguments']['key'] = key
            with self.subTest(key=key[:20]), self.assertRaises(AssertionError):
                check_capture(rows, client, 6)

    def test_scope_and_credential_disclosure_fails(self):
        for headers in ({'authorization': 'Bearer worker'}, {'cookie': 'private'}, {'x-unlisted-scope': 'private'}, {'x-tenant': 'untrusted'}):
            rows, client = fixture()
            rows[0]['headers'].update(headers)
            with self.subTest(headers=headers), self.assertRaises(AssertionError):
                check_capture(rows, client, 6)

    def test_background_client_failure_propagates(self):
        pods = [{'metadata': {'uid': str(index)}, 'spec': {'nodeName': 'owned-fixture',
            'containers': [{'resources': {'limits': {'cpu': '1', 'memory': '256Mi'}}}]}} for index in range(4)]
        def kube(*args, **kwargs):
            if args[0] == 'exec':
                raise RuntimeError('injected client failure')
            return json.dumps({'items': pods} if args[1] == 'pods' else {'pods': []})
        records = []
        with tempfile.TemporaryDirectory() as directory, self.assertRaisesRegex(RuntimeError, 'injected client failure'):
            run(kube, lambda *args, **kwargs: records.append(args), Path(directory))
        self.assertEqual(records, [])

    def test_restart_requires_new_pods_and_explicit_deployment_names(self):
        for no_op in (False, True):
            versions = {'policy-a': 1, 'policy-b': 1}
            selected = []
            def kube(*args, **kwargs):
                if args[0] == 'get':
                    name = args[3].removeprefix('app=')
                    return json.dumps({'items': [{'metadata': {'uid': name+str(versions[name])}}]})
                self.assertTrue(args[2].startswith('deployment/'))
                self.assertNotIn('-l', args)
                if args[1] == 'restart':
                    name = args[2].removeprefix('deployment/')
                    selected.append(name)
                    if not no_op:
                        versions[name] += 1
                return ''
            with self.subTest(no_op=no_op):
                if no_op:
                    with self.assertRaisesRegex(AssertionError, 'did not replace every Pod'):
                        restart(kube, ['policy-a', 'policy-b'])
                else:
                    self.assertEqual(restart(kube, ['policy-a', 'policy-b']), {'replacedPods': 2})
                self.assertEqual(selected, ['policy-a', 'policy-b'])


if __name__ == '__main__':
    unittest.main()
