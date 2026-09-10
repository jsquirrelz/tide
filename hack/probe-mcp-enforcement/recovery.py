"""Owned-fixture cold recovery drill, not a general cluster recovery command."""
import base64
from copy import deepcopy
from datetime import datetime, timedelta, timezone
import json
import subprocess
import time

import yaml
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from cryptography.x509.oid import ExtendedKeyUsageOID, NameOID
from workloads import restart

NS = 'mcp-ledger'


class Authority:
    def __init__(self):
        self.now = datetime.now(timezone.utc)
        self.key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        self.name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, 'anonymous-policy-ca')])
        cert = (x509.CertificateBuilder().subject_name(self.name).issuer_name(self.name).public_key(self.key.public_key())
            .serial_number(x509.random_serial_number()).not_valid_before(self.now-timedelta(minutes=1)).not_valid_after(self.now+timedelta(days=1))
            .add_extension(x509.BasicConstraints(ca=True, path_length=0), True)
            .add_extension(x509.KeyUsage(False, False, False, False, False, True, True, False, False), True)
            .add_extension(x509.SubjectKeyIdentifier.from_public_key(self.key.public_key()), False).sign(self.key, hashes.SHA256()))
        self.pem = cert.public_bytes(serialization.Encoding.PEM).decode()

    def cert(self, dns=(), uri=None):
        key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        sans = [x509.DNSName(name) for name in dns] + ([x509.UniformResourceIdentifier(uri)] if uri else [])
        cert = (x509.CertificateBuilder().subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, 'anonymous-fixture')]))
            .issuer_name(self.name).public_key(key.public_key()).serial_number(x509.random_serial_number())
            .not_valid_before(self.now-timedelta(minutes=1)).not_valid_after(self.now+timedelta(days=1))
            .add_extension(x509.BasicConstraints(ca=False, path_length=None), True)
            .add_extension(x509.SubjectAlternativeName(sans), False)
            .add_extension(x509.AuthorityKeyIdentifier.from_issuer_public_key(self.key.public_key()), False)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.CLIENT_AUTH if uri else ExtendedKeyUsageOID.SERVER_AUTH]), False)
            .sign(self.key, hashes.SHA256()))
        return {'tls.crt': cert.public_bytes(serialization.Encoding.PEM).decode(),
                'tls.key': key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()).decode()}


def unexpired(token, now=None):
    """Negative controls must test still-usable authority, not natural expiry."""
    claims = json.loads(base64.urlsafe_b64decode(token.split('.')[1] + '==='))
    return claims['nbf'] < (now or time.time()) < claims['exp'] - 2


def run(kube, command, apply, record, evidence, kubeconfig, accounts, resources, snapshot, old_peer):
    old_grants = json.loads((evidence/'grants.json').read_text())
    # Keep an authenticated HTTP/2 connection alive across actual Pod removal.
    held_log = evidence/'held-connection.jsonl'
    held_error = evidence/'held-connection.log'
    with held_log.open('w') as output, held_error.open('w') as errors:
        held = subprocess.Popen(['kubectl', '--kubeconfig', str(kubeconfig), '-n', NS,
            'exec', '-i', 'deployment/caller', '--', 'python', '/source/resource_client.py', 'hold'],
            stdin=subprocess.PIPE, stdout=output, stderr=errors, text=True)
        try:
            deadline = time.monotonic()+20
            while time.monotonic() < deadline:
                if held_log.read_text().strip():
                    assert json.loads(held_log.read_text().splitlines()[0]) == {'ready': True}
                    break
                if held.poll() is not None:
                    raise RuntimeError('held connection failed before recovery')
                time.sleep(0.2)
            else:
                raise RuntimeError('held connection never ready')
            result = json.loads(kube('exec', 'deployment/caller', '--', 'python', '/source/production_client.py', 'exhaust-recovery'))
            record('recovery-positive-and-exhaustion', result['passed'])
            original = json.loads(kube('get', 'mcpgrant', snapshot['metadata']['name'], '-o', 'json'))
            record('recovery-ledger-spent-before-fence', original['status']['spent'] == 2)
            # This is the test's trusted external coordinator. Production must
            # keep the equivalent fence outside any state being restored.
            kube('delete', 'rolebinding', 'registrar')
            kube('delete', 'serviceaccount', 'registrar')
            paths = ['deployment/'+name for name in ('gateway-a', 'gateway-b', 'policy-a', 'policy-b')]
            kube('scale', *paths, '--replicas=0')
            kube('wait', '--for=delete', 'pod', '-l', 'role in (gateway,policy)', '--timeout=45s', timeout=50)
            record('recovery-forwarding-processes-removed', not json.loads(kube('get', 'pods', '-l', 'role in (gateway,policy)', '-o', 'json'))['items'])
            probe = deepcopy(snapshot)
            probe['metadata'] = {'name': 'stale-registrar-probe', 'namespace': NS}
            probe.pop('status', None)
            path = evidence/'stale-create.json'; path.write_text(json.dumps(probe))
            stale = ['kubectl', '--kubeconfig', str(evidence/'registrar.kubeconfig'), '-n', NS]
            def denied_credential():
                # Send the actual Create to the known resource URL; schema/API
                # discovery can fail first and is not registration evidence.
                result = subprocess.run([*stale, 'create', '--raw', '/apis/tideproject.k8s/v1alpha3/namespaces/'+NS+'/mcpgrants',
                    '-f', str(path), '--request-timeout=5s'], capture_output=True, text=True, timeout=10)
                with (evidence/'stale-registrar.log').open('a') as log:
                    log.write(json.dumps({'returncode': result.returncode, 'stdout': result.stdout, 'stderr': result.stderr})+'\n')
                # Distinguish authorization failure from unavailable API/quota.
                return result.returncode != 0 and (any(word in result.stderr for word in ('Unauthorized', 'logged in')) or
                    'cannot create resource "mcpgrants"' in result.stderr)
            record('recovery-old-registrar-denied-while-fenced', denied_credential())
            # Recreate the exact older registration. This intentionally models
            # rollback of spent state, without calling it an etcd restore.
            restored = deepcopy(snapshot)
            restored['metadata'] = {'name': snapshot['metadata']['name'], 'namespace': NS}
            restored.pop('status', None)
            kube('delete', 'mcpgrant', snapshot['metadata']['name'])
            apply([restored], 'logical-restore.json')
            actual = json.loads(kube('get', 'mcpgrant', snapshot['metadata']['name'], '-o', 'json'))
            record('logical-rollback-recreated-unspent-capacity', actual['spec'] == original['spec'] and actual.get('status', {}).get('spent', 0) == 0 and actual['metadata']['uid'] != original['metadata']['uid'])
            authority = Authority()
            peer = authority.cert(uri='spiffe://tide.invalid/gateway')
            # A new UID invalidates the old TokenRequest credential even after
            # the same account name is rebound. Real snapshot restores can undo
            # this deletion too: recreate identities AFTER restoring state.
            apply([item for item in accounts if item['metadata']['name'] == 'registrar'], 'new-registrar.json')
            record('recovery-old-registrar-denied-after-rebind', denied_credential())
            config = yaml.safe_load(kubeconfig.read_text())
            config['users'] = [{'name': 'registrar', 'user': {'token': kube('create', 'token', 'registrar', '--duration=10m').strip()}}]
            for context in config['contexts']:
                context['context']['user'] = 'registrar'
            newdir = evidence/'recovered'; newdir.mkdir()
            newconfig = newdir/'registrar.kubeconfig'; newconfig.write_text(yaml.safe_dump(config))
            command(['go', 'run', './hack/probe-mcp-enforcement/register', str(newdir), str(newconfig), 'recovered'], timeout=90)
            fresh_grants = json.loads((newdir/'grants.json').read_text())
            fresh_grants['oldTokens'] = old_grants['tokens']
            fresh_grants['oldNames'] = old_grants['names']
            replacements = {
                'policy-tls': {**authority.cert([f'policy-{s}.{NS}.svc.cluster.local' for s in ('a', 'b')]), 'ca.crt': authority.pem, 'public.pem': (newdir/'public.pem').read_text()},
                'gateway-tls': {**authority.cert([f'gateway-{s}.{NS}.svc.cluster.local' for s in ('a', 'b')]), 'ca.crt': authority.pem,
                    'peer.crt': peer['tls.crt'], 'peer.key': peer['tls.key'], 'jwks.json': (newdir/'jwks.json').read_text()},
                'caller': {'ca.crt': authority.pem, 'grants.json': json.dumps(fresh_grants), **authority.cert(uri='spiffe://tide.invalid/worker'),
                    'peer.crt': peer['tls.crt'], 'peer.key': peer['tls.key'], 'old-peer.crt': old_peer['tls.crt'], 'old-peer.key': old_peer['tls.key']}}
            secrets = []
            for item in resources:
                if item['kind'] == 'Secret' and item['metadata']['name'] in replacements:
                    item = deepcopy(item)
                    item['stringData'] = replacements[item['metadata']['name']]
                    secrets.append(item)
            assert len(secrets) == 3
            apply(secrets, 'rotated-trust.json')
            kube('scale', *paths, '--replicas=1')
            for role in ('policy-a', 'policy-b', 'gateway-a', 'gateway-b'):
                kube('rollout', 'status', 'deployment/'+role, '--timeout=60s', timeout=70)
            # Finish the held connection test before restarting its caller Pod.
            held.communicate('resume\n', timeout=10)
            rows = [json.loads(line) for line in held_log.read_text().splitlines()]
            record('recovery-old-http2-connection-denied', held.returncode == 0 and rows[-1].get('passed') is True,
                   outcome=rows[-1].get('outcome'))
            restart(kube, ['caller'])
            result = json.loads(kube('exec', 'deployment/caller', '--', 'python', '/source/production_client.py', 'ready', timeout=65))
            record('recovery-fresh-authenticated-discovery', result['passed'])
            result = json.loads(kube('exec', 'deployment/caller', '--', 'python', '/source/production_client.py', 'policy-ready', timeout=90))
            record('recovery-policy-path-ready', result['passed'])
            record('recovery-old-token-still-unexpired', unexpired(old_grants['tokens']['recovery']))
            result = json.loads(kube('exec', 'deployment/caller', '--', 'python', '/source/production_client.py', 'rotated', timeout=50))
            record('recovery-trust-replacement', result['passed'], **result.get('details', {}))
            actual = json.loads(kube('get', 'mcpgrant', snapshot['metadata']['name'], '-o', 'json'))
            record('recovery-old-capacity-remains-unspent', actual.get('status', {}).get('spent', 0) == 0)
            record('recovery-old-registrar-remains-denied', denied_credential())
            return fresh_grants
        finally:
            if held.poll() is None:
                held.kill()
                held.communicate(timeout=10)
