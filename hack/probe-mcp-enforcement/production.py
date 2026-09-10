#!/usr/bin/env python3
"""Two actual gateway/policy paths sharing the production ledger in owned Kind.

Local fixtures only; no inference, public upstream, current kubeconfig or cloud.
Credentials and captures remain in a private temporary evidence directory.
"""
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile
import time
import uuid

import yaml
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from cryptography.x509.oid import ExtendedKeyUsageOID, NameOID
from configuration import (PINS, render_gateway, render_workloads, validate_gateway,
                           validate_gateway_replicas, validate_workloads)
from forward import GATEWAY
from run import ROOT, docker

NODE = 'kindest/node:v1.33.7@sha256:d26ef333bdb2cbe9862a0f7c3803ecc7b4303d8cea8e814b481b09949d353040'
NS = 'mcp-ledger'
POLICY_IMAGE = os.environ.get('TIDE_MCP_POLICY_IMAGE', 'tide-mcp-policy:local')


def command(args, timeout=90, check=True):
    p = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
    if check and p.returncode:
        raise RuntimeError('probe command failed: ' + args[0] + '\n' + p.stderr[-2000:])
    return p.stdout


def main():
    # Fail before creating anything if the reviewed profile or a rendering drifts.
    policy_resources = render_workloads(POLICY_IMAGE)
    validate_workloads(policy_resources, POLICY_IMAGE)
    gateway_configs = {suffix: render_gateway(suffix) for suffix in ('a', 'b')}
    for suffix, config in gateway_configs.items():
        validate_gateway(config, suffix)
    os.umask(0o077)
    evidence = Path(tempfile.mkdtemp(prefix='tide-mcp-production-'))
    name = 'tide-mcp-production-' + uuid.uuid4().hex[:12]
    kubeconfig = evidence / 'kubeconfig'
    records, created = [], False
    def kube(*args, **kwargs):
        return command(['kubectl', '--kubeconfig', str(kubeconfig), '-n', NS, *args], **kwargs)
    def record(check, passed, **extra):
        records.append(dict(check=check, passed=passed, **extra))
        (evidence / 'report.json').write_text(json.dumps({'records':records, 'gate_decision':'BLOCKED'},indent=2))
        print(json.dumps(records[-1]),flush=True)
        if check != "production-enablement":
            assert passed, check
    def apply(items, filename):
        path=evidence/filename
        path.write_text(json.dumps({'apiVersion':'v1','kind':'List','items':items}))
        kube('apply','-f',str(path))
    def obj(kind, resource, **body):
        versions={'Deployment':'apps/v1','RoleBinding':'rbac.authorization.k8s.io/v1'}
        return dict(apiVersion=versions.get(kind,'v1'),kind=kind,metadata={'name':resource,'namespace':NS},**body)
    def deployment(resource, role, image, args, mounts, env=None, account='default', replicas=1, port=None):
        volumes=[{'name':n,'secret':{'secretName':n}} for n in mounts]
        spec={'serviceAccountName':account,'automountServiceAccountToken':account=='policy',
            'securityContext':{'runAsUser':1000,'runAsGroup':1000,'fsGroup':1000,'runAsNonRoot':True,'seccompProfile':{'type':'RuntimeDefault'}},
            'containers':[{'name':resource,'image':image,'imagePullPolicy':'IfNotPresent','args':args,
                'env':env or [],'securityContext':{'allowPrivilegeEscalation':False,'readOnlyRootFilesystem':True,'capabilities':{'drop':['ALL']}},
                'resources':{'requests':{'cpu':'50m','memory':'64Mi'},'limits':{'cpu':'1','memory':'256Mi'}},
                'volumeMounts':[{'name':n,'mountPath':p,'readOnly':True} for n,p in mounts.items()]}],
            'volumes':volumes,'terminationGracePeriodSeconds':5}
        if port: spec['containers'][0]['readinessProbe']={'tcpSocket':{'port':port},'periodSeconds':1}
        return obj('Deployment',resource,spec={'replicas':replicas,'strategy':{'type':'Recreate'},'selector':{'matchLabels':{'app':resource}},
                   'template':{'metadata':{'labels':{'app':resource,'role':role}},'spec':spec}})
    def service(resource, port):
        return obj('Service',resource,spec={'selector':{'app':resource},'ports':[{'port':port,'targetPort':port}]})
    def cert(dns=(), uri=None):
        key=rsa.generate_private_key(public_exponent=65537,key_size=2048)
        sans=[x509.DNSName(n) for n in dns]+([x509.UniformResourceIdentifier(uri)] if uri else [])
        crt=(x509.CertificateBuilder().subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME,'anonymous-fixture')]))
            .issuer_name(ca_name).public_key(key.public_key()).serial_number(x509.random_serial_number())
            .not_valid_before(now-timedelta(minutes=1)).not_valid_after(now+timedelta(days=1))
            .add_extension(x509.BasicConstraints(ca=False,path_length=None),True)
            .add_extension(x509.SubjectAlternativeName(sans),False)
            .add_extension(x509.AuthorityKeyIdentifier.from_issuer_public_key(ca_key.public_key()),False)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.CLIENT_AUTH if uri else ExtendedKeyUsageOID.SERVER_AUTH]),False)
            .sign(ca_key,hashes.SHA256()))
        return {'tls.crt':crt.public_bytes(serialization.Encoding.PEM).decode(),
                'tls.key':key.private_bytes(serialization.Encoding.PEM,serialization.PrivateFormat.PKCS8,serialization.NoEncryption()).decode()}
    def interrupted(*_): raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    now=datetime.now(timezone.utc)
    ca_key=rsa.generate_private_key(public_exponent=65537,key_size=2048)
    ca_name=x509.Name([x509.NameAttribute(NameOID.COMMON_NAME,'anonymous-policy-ca')])
    ca=(x509.CertificateBuilder().subject_name(ca_name).issuer_name(ca_name).public_key(ca_key.public_key())
        .serial_number(x509.random_serial_number()).not_valid_before(now-timedelta(minutes=1)).not_valid_after(now+timedelta(days=1))
        .add_extension(x509.BasicConstraints(ca=True,path_length=0),True)
        .add_extension(x509.KeyUsage(False,False,False,False,False,True,True,False,False),True)
        .add_extension(x509.SubjectKeyIdentifier.from_public_key(ca_key.public_key()),False).sign(ca_key,hashes.SHA256()))
    ca_pem=ca.public_bytes(serialization.Encoding.PEM).decode()
    try:
        assert name not in command(['kind','get','clusters']).splitlines(), 'generated cluster name already exists'
        created=True  # Include partial creation in owned cleanup.
        # Faster quota resync for fresh-CRD fixtures; admission semantics and
        # the object ceiling are unchanged. The quota monitor still discovers
        # newly installed CRDs on its normal schedule.
        kind_config=evidence/'kind.yaml'
        kind_config.write_text(yaml.safe_dump({'kind':'Cluster','apiVersion':'kind.x-k8s.io/v1alpha4',
            'nodes':[{'role':'control-plane','kubeadmConfigPatches':[
                'kind: ClusterConfiguration\ncontrollerManager:\n  extraArgs:\n    resource-quota-sync-period: 10s\n']}]}))
        command(['kind','create','cluster','--name',name,'--image',NODE,'--config',str(kind_config),'--kubeconfig',str(kubeconfig),'--wait','90s'],timeout=150)
        record('owned-kind-created',True)
        for image in [POLICY_IMAGE,'tide-mcp-qualified-client:local']:
            command(['kind','load','docker-image',image,'--name',name],timeout=150)
        kube('apply','-f',str(ROOT.parent.parent/'config/crd/bases/tideproject.k8s_mcpgrants.yaml'))
        kube('create','namespace',NS)
        kube('apply','-f',str(ROOT.parent.parent/'config/mcp/roles.yaml'))
        accounts=[obj('ServiceAccount','registrar'),
            obj('RoleBinding','registrar',roleRef={'apiGroup':'rbac.authorization.k8s.io','kind':'Role','name':'mcp-registrar'},
                subjects=[{'kind':'ServiceAccount','name':'registrar','namespace':NS}])]
        accounts += [item for item in policy_resources if item['kind'] in ('ServiceAccount','RoleBinding')]
        apply(accounts,'accounts.json')
        # A newly installed CRD's object-count quota can initially have unknown
        # status. Wait for the quota controller; never bypass quota admission.
        deadline = time.monotonic() + 450
        while time.monotonic() < deadline:
            quota = json.loads(kube('get','resourcequota','mcp-ledger-count','-o','json'))
            (evidence / 'quota.json').write_text(json.dumps(quota, indent=2))
            if (quota.get('status',{}).get('hard') == quota['spec']['hard']
                    and 'count/mcpgrants.tideproject.k8s' in quota.get('status',{}).get('used',{})):
                break
            time.sleep(1)
        else:
            raise RuntimeError('new CRD quota status did not initialize')
        record('ledger-object-quota-initialized', True)
        for account,verb,resource,expected in [('registrar','create','mcpgrants',True),('registrar','update','mcpgrants/status',False),
            ('policy','get','mcpgrants',True),('policy','update','mcpgrants/status',True),('policy','create','mcpgrants',False),
            ('policy','delete','mcpgrants',False),('collector','delete','mcpgrants',True),('collector','create','mcpgrants',False),
            ('default','get','mcpgrants',False)]:
            target, _, subresource = resource.partition('/')
            options = ['--subresource', subresource] if subresource else []
            got=kube('auth','can-i',verb,target,*options,'--as',f'system:serviceaccount:{NS}:{account}',check=False).strip()=='yes'
            record(f'rbac-{account}-{verb}-{resource}',got==expected)
        registrar=yaml.safe_load(kubeconfig.read_text())
        registrar['users']=[{'name':'registrar','user':{'token':kube('create','token','registrar','--duration=10m').strip()}}]
        for context in registrar['contexts']: context['context']['user']='registrar'
        path=evidence/'registrar.kubeconfig';path.write_text(yaml.safe_dump(registrar))
        command(['go','run','./hack/probe-mcp-enforcement/register',str(evidence),str(path)],timeout=90)
        record('manager-registration-before-signing',True)
        gateway_cert=cert([f'gateway-{s}.{NS}.svc.cluster.local' for s in ('a','b')])
        policy_cert=cert([f'policy-{s}.{NS}.svc.cluster.local' for s in ('a','b')])
        peer_cert=cert(uri='spiffe://tide.invalid/gateway')
        wrong_cert=cert(uri='spiffe://tide.invalid/worker')
        resources=[obj('Secret','source',stringData={'forward_fixture.py':(ROOT/'forward_fixture.py').read_text(),
            'production_client.py':(ROOT/'production_client.py').read_text()}),
            obj('Secret','policy-tls',stringData={**policy_cert,'ca.crt':ca_pem,'public.pem':(evidence/'public.pem').read_text()}),
            obj('Secret','gateway-tls',stringData={**gateway_cert,'ca.crt':ca_pem,'peer.crt':peer_cert['tls.crt'],'peer.key':peer_cert['tls.key'],'jwks.json':(evidence/'jwks.json').read_text()}),
            obj('Secret','caller',stringData={'ca.crt':ca_pem,'grants.json':(evidence/'grants.json').read_text(),**wrong_cert})]
        fixture=deployment('upstream','upstream','tide-mcp-qualified-client:local',['/source/forward_fixture.py'],{'source':'/source'},port=8081)
        spec=fixture['spec']['template']['spec'];spec['containers'][0]['command']=['python']
        spec['volumes'].append({'name':'evidence','emptyDir':{}})
        spec['containers'][0]['volumeMounts'].append({'name':'evidence','mountPath':'/evidence'})
        resources += [fixture,service('upstream',8081)]
        resources += [item for item in policy_resources if item['kind'] in ('Deployment','Service')]
        for suffix in ('a','b'):
            config = gateway_configs[suffix]
            validate_gateway(config, suffix)
            resources += [obj('Secret','config-'+suffix,stringData={'config.json':json.dumps(config)}),
                deployment('gateway-'+suffix,'gateway',GATEWAY,['-f','/config/config.json'],{'gateway-tls':'/secrets','config-'+suffix:'/config'},port=8443),service('gateway-'+suffix,8443)]
        caller=deployment('caller','caller','tide-mcp-qualified-client:local',['-c','import signal; signal.pause()'],{'source':'/source','caller':'/secrets'})
        caller['spec']['template']['spec']['containers'][0]['command']=['python']
        resources.append(caller)
        validate_workloads(policy_resources, POLICY_IMAGE)
        validate_gateway_replicas([item for item in resources if item['kind']=='Deployment'
                                  and item['metadata']['name'].startswith('gateway-')])
        (evidence/'configuration.json').write_text(json.dumps({'pins':PINS,'gatewayReplicas':2,
            'requestsPerGateway':16,'policyReplicas':2},indent=2))
        record('checked-configuration-and-replica-allocation',True)
        apply(resources,'runtime.json')
        for deployment_name in ('upstream','policy-a','policy-b','gateway-a','gateway-b','caller'):
            kube('rollout','status','deployment/'+deployment_name,'--timeout=90s',timeout=100)
        record('runtime-pods-ready',True)
        for action in ('ready','mtls','base','restarted','revoked','outage'):
            if action=='restarted':
                kube('rollout','restart','deployment','-l','role=policy')
                for suffix in ('a','b'):kube('rollout','status','deployment/policy-'+suffix,'--timeout=60s',timeout=70)
            if action=='revoked':
                data=json.loads((evidence/'grants.json').read_text())
                entry=json.loads(kube('get','mcpgrant',data['names']['revoked'],'-o','json'))
                entry['status']={'spent':0,'revoked':True}
                path=evidence/'revoked.json';path.write_text(json.dumps(entry))
                kube('replace','--raw',f'/apis/tideproject.k8s/v1alpha3/namespaces/{NS}/mcpgrants/{entry["metadata"]["name"]}/status','-f',str(path))
            if action=='outage':
                kube('scale','deployment/policy-a','--replicas=0')
                kube('wait','--for=delete','pod','-l','app=policy-a','--timeout=30s',timeout=40)
            result=json.loads(kube('exec','deployment/caller','--','python','/source/production_client.py',action,timeout=90))
            record(action,result['passed'],**{k:v for k,v in result.items() if k not in ('check','passed')})
        capture=kube('exec','deployment/upstream','--','cat','/evidence/capture.jsonl')
        (evidence/'capture.jsonl').write_text(capture)
        calls=[json.loads(line) for line in capture.splitlines()]
        record('exact-upstream-forward-count',len(calls)==4,count=len(calls))
        record('only-approved-arguments-forwarded',sorted(r['params']['arguments']['key'] for r in calls)==['after-restart','burst','burst','positive'])
        clean=True
        for row in calls:
            headers={k.lower():v for k,v in row['headers'].items()}
            clean &= headers.get('authorization')=='Bearer anonymous-fixture' and headers.get('x-tenant')=='approved' and 'cookie' not in headers and 'x-unlisted-scope' not in headers
        record('worker-token-and-scope-not-forwarded',bool(clean))
        # Seed only retention metadata with the fixture admin. These are not
        # signed grants and cannot authorize a call. Preserve live ledger state.
        before = {item['metadata']['name']: item for item in
                  json.loads(kube('get','mcpgrants','-o','json'))['items']}
        collector_now = datetime.now(timezone.utc)
        sentinels = []
        for resource, age in [('collector-old',20),('collector-recent',5)]:
            expiry = collector_now - timedelta(minutes=age)
            stamp = lambda value: value.strftime('%Y-%m-%dT%H:%M:%SZ')
            sentinels.append(dict(apiVersion='tideproject.k8s/v1alpha3',kind='MCPGrant',
                metadata={'name':resource,'namespace':NS},spec={'issuer':'https://issuer.invalid',
                'snapshot':'{}','digest':'a'*64,'limit':2,'issuedAt':stamp(expiry-timedelta(minutes=1)),
                'expiresAt':stamp(expiry)}))
        apply(sentinels,'collector-sentinels.json')
        # Exercise the scheduler as well as the actual collect subcommand. Do
        # not create a manual Job: CronJob Forbid does not serialize manual Jobs.
        cron = next(item for item in policy_resources if item['kind']=='CronJob')
        apply([cron],'collector.json')
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            status = json.loads(kube('get','cronjob','mcp-collector','-o','json'))
            if status.get('status',{}).get('lastSuccessfulTime'):
                break
            time.sleep(1)
        else:
            raise RuntimeError('scheduled collector did not complete')
        after = {item['metadata']['name']: item for item in
                 json.loads(kube('get','mcpgrants','-o','json'))['items']}
        record('collector-deleted-expired-only', 'collector-old' not in after and 'collector-recent' in after)
        record('collector-preserved-existing-ledger', all(name in after and
            all(after[name].get(field)==entry.get(field) for field in ('spec','status'))
            for name,entry in before.items()))
        jobs = json.loads(kube('get','jobs','-o','json'))['items']
        logs = [kube('logs','job/'+job['metadata']['name']) for job in jobs
                if any(ref['uid']==status['metadata']['uid'] for ref in job['metadata'].get('ownerReferences',[]))
                and job.get('status',{}).get('succeeded')==1]
        (evidence/'collector.log').write_text('\n'.join(logs))
        record('scheduled-collector-command-completed', any('collected expired MCP grants count=1' in log for log in logs))
        (evidence/'images.json').write_text(json.dumps({'gateway':GATEWAY,'kind':NODE,
            'policy':docker('image','inspect',POLICY_IMAGE,'--format','{{.Id}}')},indent=2))
        record('production-enablement',False,scope='M0-M3 still open; no Cilium, manager/Job, restore or public upstream in this component run')
    finally:
        if created:
            for app in ('policy-a','policy-b','gateway-a','gateway-b','upstream','caller'):
                try:(evidence/(app+'.log')).write_text(kube('logs','-l','app='+app,'--all-containers=true','--tail=200',check=False,timeout=15))
                except (RuntimeError,subprocess.TimeoutExpired):pass
            command(['kind','delete','cluster','--name',name],timeout=90)
            record('owned-kind-removed', name not in command(['kind','get','clusters']).splitlines())
        print('Local evidence: '+str(evidence),flush=True)

if __name__=='__main__':
    main()
