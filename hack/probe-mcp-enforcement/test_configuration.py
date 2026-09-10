"""Known-dangerous configuration regressions; no cluster or third-party packages."""
from copy import deepcopy
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import configuration as config


def route(document):
    return document['binds'][0]['listeners'][0]['routes'][0]


class ConfigurationTests(unittest.TestCase):
    def test_gateway_contract(self):
        for suffix in ('a', 'b'):
            document = config.render_gateway(suffix)
            config.validate_gateway(document, suffix)
            self.assertEqual(document['frontendPolicies']['http']['maxConcurrentRequests'], 16)
            self.assertEqual(len(document['binds']), 1)
            listener = document['binds'][0]['listeners'][0]
            self.assertEqual(listener['protocol'], 'HTTPS')
            self.assertEqual(len(listener['routes']), 1)
            policies = route(document)['policies']
            jwt = policies['jwtAuth']
            self.assertEqual(jwt['mode'], 'strict')
            self.assertIs(jwt['preserveToken'], True)
            self.assertEqual(jwt['jwtValidationOptions']['requiredClaims'], ['iss', 'aud', 'sub', 'exp', 'nbf'])
            expression = policies['authorization']['rules'][0]
            for required in ('timestamp(int(jwt.nbf)) <= request.startTime',
                             'timestamp(int(jwt.exp)) > request.startTime',
                             'jwt.gateway == "tools"', 'jwt.revision == "v1"',
                             'jwt.namespace == "fixture"', 'jwt.project == "fixture"',
                             'jwt.role == "executor"', 'size(jwt.grant) == 64', 'jwt.dispatch == jwt.jti'):
                self.assertIn(required, expression)
            self.assertEqual(policies['mcpAuthorization']['rules'],
                             ['mcp.tool.target == "docs" && mcp.tool.name == "read" && "docs_read" in jwt.tools'])
            processors = policies['mcpGuardrails']['processors']
            self.assertEqual(len(processors), 1)
            processor = processors[0]
            self.assertEqual(processor['failureMode'], 'failClosed')
            self.assertEqual(processor['methods'], {'tools/call': 'request'})
            self.assertEqual(processor['requestHeaders'], {'allowed': ['authorization']})
            self.assertEqual(processor['policies']['backendTLS'], {
                'root': '/secrets/ca.crt', 'cert': '/secrets/peer.crt', 'key': '/secrets/peer.key',
                'hostname': f'policy-{suffix}.mcp-ledger.svc.cluster.local'})
            self.assertEqual(policies['retry'], {'attempts': 1, 'codes': []})
            self.assertEqual(policies['timeout'], {'requestTimeout': '5s', 'backendRequestTimeout': '5s'})
            self.assertEqual(policies['buffer'], {
                'request': {'maxBytes': 24576, 'failureMode': 'failClosed'},
                'response': {'maxBytes': 4096, 'failureMode': 'failClosed'}})
            targets = route(document)['backends'][0]['mcp']['targets']
            self.assertEqual(len(targets), 1)
            self.assertEqual(targets[0]['name'], 'docs')
            headers = json.loads(targets[0]['policies']['transformations']['request']['replace'])
            self.assertEqual(headers, {'content-type': 'application/json', 'accept': 'application/json, text/event-stream',
                                      'authorization': 'Bearer anonymous-fixture', 'x-tenant': 'approved',
                                      'mcp-protocol-version': '2025-11-25'})

    def test_dangerous_gateway_mutations_rejected(self):
        mutations = {
            'stripped bearer': lambda p: p['jwtAuth'].update(preserveToken=False),
            'optional authentication': lambda p: p['jwtAuth'].update(mode='optional'),
            'time and scope bypass': lambda p: p.update(authorization={'rules': ['true']}),
            'ignored custom required claim': lambda p: p['jwtAuth']['jwtValidationOptions']['requiredClaims'].append('project'),
            'tool bypass': lambda p: p.update(mcpAuthorization={'rules': ['true']}),
            'later mutator': lambda p: p['mcpGuardrails']['processors'].append({'kind': 'remote', 'host': 'other:9000'}),
            'fail open': lambda p: p['mcpGuardrails']['processors'][0].update(failureMode='failOpen'),
            'response hook': lambda p: p['mcpGuardrails']['processors'][0].update(methods={'tools/call': 'response'}),
            'no policy bearer': lambda p: p['mcpGuardrails']['processors'][0].update(requestHeaders={'allowed': []}),
            'wrong authority': lambda p: p['mcpGuardrails']['processors'][0].update(host='other:9443'),
            'no mTLS': lambda p: p['mcpGuardrails']['processors'][0].pop('policies'),
            'insecure mTLS': lambda p: p['mcpGuardrails']['processors'][0]['policies']['backendTLS'].update(insecure=True),
            'automatic retries': lambda p: p['retry'].update(attempts=2),
            'missing deadline': lambda p: p.pop('timeout'),
            'unbounded bytes': lambda p: p.pop('buffer'),
            'larger response': lambda p: p['buffer']['response'].update(maxBytes=65536),
            'unknown policy': lambda p: p.update(unknown=True),
        }
        for name, mutate in mutations.items():
            with self.subTest(name=name):
                document = config.render_gateway('a')
                mutate(route(document)['policies'])
                with self.assertRaises(ValueError):
                    config.validate_gateway(document, 'a')

    def test_route_and_backend_mutations_rejected(self):
        for name in ('extra route', 'extra backend', 'wrong tool', 'header passthrough', 'unbounded requests'):
            with self.subTest(name=name):
                document = config.render_gateway('a')
                target = route(document)['backends'][0]['mcp']['targets'][0]
                if name == 'extra route':
                    document['binds'][0]['listeners'][0]['routes'].append(deepcopy(route(document)))
                elif name == 'extra backend':
                    route(document)['backends'].append({'host': 'unapproved:80'})
                elif name == 'wrong tool':
                    target['name'] = 'write'
                elif name == 'header passthrough':
                    target['policies']['transformations']['request'] = {'set': {'x-tenant': 'approved'}}
                else:
                    document.pop('frontendPolicies')
                with self.assertRaises(ValueError):
                    config.validate_gateway(document, 'a')
        with self.assertRaises(ValueError):
            config.validate_gateway(config.render_gateway('a'), 'b')

    def test_lifecycle_contract(self):
        items = config.render_workloads('tide-mcp-policy:local')
        config.validate_workloads(items, 'tide-mcp-policy:local')
        policies = [item for item in items if item['kind'] == 'Deployment']
        self.assertEqual(len(policies), 2)
        self.assertEqual(sum(item['spec']['replicas'] for item in policies), 2)
        for item in policies:
            self.assertEqual(item['spec']['strategy'], {'type': 'Recreate'})
            pod = item['spec']['template']['spec']
            self.assertEqual(pod['serviceAccountName'], 'policy')
            self.assertEqual(pod['securityContext']['seccompProfile'], {'type': 'RuntimeDefault'})
            self.assertEqual(pod['containers'][0]['resources']['limits'], {'cpu': '1', 'memory': '256Mi'})
        cron = next(item for item in items if item['kind'] == 'CronJob')['spec']
        self.assertEqual(cron['concurrencyPolicy'], 'Forbid')
        self.assertEqual(cron['startingDeadlineSeconds'], 30)
        job = cron['jobTemplate']['spec']
        self.assertEqual((job['activeDeadlineSeconds'], job['backoffLimit'], job['ttlSecondsAfterFinished']), (45, 0, 120))
        pod = job['template']['spec']
        self.assertEqual(pod['serviceAccountName'], 'collector')
        self.assertEqual(pod['restartPolicy'], 'Never')
        self.assertNotIn('volumes', pod)
        container = pod['containers'][0]
        self.assertEqual(container['args'], ['collect'])
        self.assertEqual(container['env'], [{'name': 'TIDE_MCP_LEDGER_NAMESPACE', 'value': 'mcp-ledger'}])
        self.assertEqual(container['resources']['limits'], {'cpu': '500m', 'memory': '128Mi'})
        self.assertEqual(container['securityContext'], {'allowPrivilegeEscalation': False,
                         'readOnlyRootFilesystem': True, 'capabilities': {'drop': ['ALL']}})

    def test_lifecycle_mutations_rejected(self):
        for name in ('replicas', 'surge', 'default identity', 'wrong binding', 'unbounded job', 'concurrent collector', 'collector secret'):
            with self.subTest(name=name):
                items = config.render_workloads('tide-mcp-policy:local')
                policy = next(item for item in items if item['kind'] == 'Deployment')['spec']
                cron = next(item for item in items if item['kind'] == 'CronJob')['spec']
                if name == 'replicas': policy['replicas'] = 3
                elif name == 'surge': policy.pop('strategy')
                elif name == 'default identity': policy['template']['spec']['serviceAccountName'] = 'default'
                elif name == 'wrong binding':
                    next(item for item in items if item['kind'] == 'RoleBinding')['roleRef']['name'] = 'mcp-registrar'
                elif name == 'unbounded job': cron['jobTemplate']['spec'].pop('activeDeadlineSeconds')
                elif name == 'concurrent collector': cron['concurrencyPolicy'] = 'Allow'
                else: cron['jobTemplate']['spec']['template']['spec']['volumes'] = [{'name': 'issuer', 'secret': {'secretName': 'issuer'}}]
                with self.assertRaises(ValueError):
                    config.validate_workloads(items, 'tide-mcp-policy:local')

    def test_gateway_replica_allocation(self):
        deployments = [{'metadata': {'name': 'gateway-' + suffix}, 'spec': {'replicas': 1, 'strategy': {'type': 'Recreate'}}}
                       for suffix in ('a', 'b')]
        config.validate_gateway_replicas(deployments)
        for replacement in (True, 2, 0):
            with self.subTest(replacement=replacement), self.assertRaises(ValueError):
                changed = deepcopy(deployments)
                changed[0]['spec']['replicas'] = replacement
                config.validate_gateway_replicas(changed)
        for changed in (deployments[:1], deployments * 2, [deployments[0]] * 2):
            with self.assertRaises(ValueError): config.validate_gateway_replicas(changed)
        deployments[0]['spec'].pop('strategy')
        with self.assertRaises(ValueError): config.validate_gateway_replicas(deployments)

    def test_json_boundary(self):
        for raw in (b'', b'{"x":1,"x":2}', b'{"x":{"a":1,"a":2}}', b'NaN', b'Infinity', b'{}{}',
                    b'\xff', b'[' * 10000, b' ' * (config.MAX_BYTES + 1)):
            with self.subTest(raw=raw[:32]), self.assertRaises(ValueError): config.parse(raw)
        self.assertEqual(config.parse(b'{"a":[1,true,null]}'), {'a': [1, True, None]})
        self.assertFalse(config.equal({'a': True}, {'a': 1}))
        self.assertFalse(config.equal(float('nan'), float('nan')))

    def test_changed_profile_requires_review(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(config, 'PROFILE', Path(directory)):
            Path(directory, 'gateway.json').write_text('{}')
            with self.assertRaisesRegex(ValueError, 'review pin and requalify'): config.load('gateway.json')

    def test_substitutions_are_narrow(self):
        for suffix in ('../a', 'production', ''):
            with self.assertRaises(ValueError): config.render_gateway(suffix)
        for image in ('', 'image', 'https://example.invalid/image', 'image:tag\n', True):
            with self.assertRaises(ValueError): config.render_workloads(image)
        with self.assertRaises(ValueError): config.load('../gateway.json')


if __name__ == '__main__':
    unittest.main()
