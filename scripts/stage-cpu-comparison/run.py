#!/usr/bin/env python3
"""Fresh CPU comparison preparation. Import and default invocation are inert.

Execution requires a separately reviewed authorization file binding the exact
package hashes, namespaces, node/container identity and temporary shared quota.
No credentials are accepted in arguments or retained in command receipts.
"""
import argparse
import contextlib
import base64
import copy
import hashlib
import io
import json
import os
import pathlib
import select
import shutil
import signal
import stat
import subprocess
import tarfile
import tempfile
import time

from phase_evidence import Store, Refusal, HOST_FLOOR, MARGIN, BLOCK, METADATA

HERE = pathlib.Path(__file__).resolve().parent
CONTEXT = 'kind-tide-host-backed-20261007'
KUBECONFIG = '/tmp/tide-current-cluster-recovery-20261019/retained-cluster-kubeconfig'
NODE = 'tide-host-backed-20261007-control-plane'
NODE_UID = 'f0dd12c1-4bfb-4e5a-b1d2-044371ca72fa'
STARTED_AT = '2026-10-12T12:32:37.953619338Z'
CONTAINER = '22c589d35a039a6ff26fb71e63da4362a10711b2df3d1834aae1eeffeaacfca4'
MEMORY = 3221225472
NAMESPACES = ('stage-cpu-baseline-7q1-20261019', 'stage-cpu-comparison-7q1-20261019')
PROJECTS = ('repository-a02-cpu-baseline-7q1-20261019', 'repository-a02-cpu-comparison-7q1-20261019')
SETUP_SECONDS = 300
DIFFERENT_DEPTH = False
OBSERVER_SECONDS = 2400
ROLLBACK_SECONDS = 60
GUEST_FLOOR = 625229824
ARTIFACT_BUDGET = 2 * 1024**3
PINS = {
 'manager':'8b2a46ccb019cccb7521cfd367c2be26582c99987f9ad2761055d6955ba72a09',
 'dashboard':'6f6e62cac610f49cb849ab0765bfd528c05af0da62b8eb35e87faafd3ec89d8e',
 'worker':'91dae2f6488428bc0261a792620637e75026bd7922d4c725fa8d5cb6918ea481',
 'credproxy':'20468c7be588561366bca7added7fb98e367608a2194987ede08e006f99ed404',
 'push':'b77b811a61144db216cf32ae2ff17ab26f1e35552b1f38ba15a9dba737d643dc',
 'reporter':'ad4f4dd493baace87ac0096c25329c261c1771bdaa33436f5d217e761fb1eebd',
 'git-http':'c5acdc66e776381ee47a7fde7c92e14a1a6db86c597d841768db6dd66fecad22'}
def image(role):return 'docker.io/library/tide-candidate-'+role+'@sha256:'+PINS[role]
def raw(value):return json.dumps(value,separators=(',',':'),sort_keys=True,allow_nan=False).encode()
def sha(value):return hashlib.sha256(value).hexdigest()
# What a failed call keeps of its command's stderr, and how much of that its message names.
STDERR_TAIL=4096
STDERR_MESSAGE=300
class Failure(Exception):pass
class PendingEvidence(Failure):pass
class TransientCapture(PendingEvidence):pass

def validate_audit_result(value):
 flags=['pass','authority','history','finance','temporal','terminalDisposition']
 if not isinstance(value,dict) or any(type(value.get(k)) is not bool for k in flags):raise Failure('bounded native audit result incomplete')
 if any(type(value.get(k)) is not int or value[k]<0 for k in ['costCents','tokens']):raise Failure('native numeric totals incomplete')
 if not isinstance(value.get('errors'),list) or not isinstance(value.get('roleCounts'),dict) or any(type(n) is not int or n<0 for n in value['roleCounts'].values()):raise Failure('native audit coverage incomplete')
 if value['pass'] and (not all(value[k] for k in ['authority','history','finance','temporal']) or value['errors']):raise Failure('native acceptance result inconsistent')
 if value['terminalDisposition'] and not (value['history'] and value['finance']):raise Failure('native terminal disposition lacks history/accounting')

def terminal_receipt(e):
 return isinstance(e,dict) and e.get('state') in ['Completed','Failed'] and e.get('settled') is True and type(e.get('settledCostCents')) is int and bool(e.get('finishedAt'))

def unresolved_admission(pending,admitted):
 if pending is None:return False
 if not isinstance(admitted,dict) or not admitted.get('seal') or not admitted.get('admittedAt'):return True
 return pending!={k:v for k,v in admitted.items() if k not in ['seal','admittedAt']}

def candidate_quiet(snapshot):
 # A cheap necessary check only. Canonical native disposition is authoritative.
 status=snapshot.get('project',{}).get('status',{})
 if unresolved_admission(status.get('stageRootPending'),status.get('stageRootAdmission')) or status.get('budget',{}).get('pendingUsage') or len(snapshot.get('stages',[]))<4 or len(snapshot.get('tasks',[]))<3:return False
 for stage in snapshot['stages']:
  s=stage.get('status',{})
  if unresolved_admission(s.get('pendingRevision'),s.get('admittedRevision')) or not s.get('admittedRevision',{}).get('seal') or not all(terminal_receipt(s.get(k)) for k in ['plannerExecution','verificationExecution']):return False
 for task in snapshot['tasks']:
  if not all(terminal_receipt(task.get('status',{}).get(k)) for k in ['stageExecution','stageCheckExecution']):return False
 for job in snapshot.get('jobs',[]):
  if not any(c.get('type') in ['Complete','Failed'] and c.get('status')=='True' for c in job.get('status',{}).get('conditions',[])):return False
 for pod in snapshot.get('pods',[]):
  if any(o.get('kind')=='Job' for o in pod['metadata'].get('ownerReferences',[])) and pod.get('status',{}).get('phase') not in ['Succeeded','Failed']:return False
 return True

def current_identities(snapshot):
 result={}
 for kind in ['project','stages','tasks','jobs','pods']:
  objects=[snapshot[kind]] if kind=='project' else snapshot[kind]
  values=[(v['metadata'].get('uid'),v['metadata'].get('resourceVersion')) for v in objects]
  if any(not uid or not rv for uid,rv in values) or len({uid for uid,rv in values})!=len(values):raise Failure('quiet identity fence missing or duplicated')
  result[kind]=sorted(values)
 return result

def extraction_budget(members,unit=BLOCK):
 """Bound every file allocation, created ancestor and metadata operation."""
 directories={pathlib.PurePosixPath('.')};files={}
 for member in members:
  name=pathlib.PurePosixPath(member['name'])
  if member['type']=='directory':directories.add(name)
  elif member['type']=='file':files[name]=member
  else:raise Refusal('unsupported validated extraction member')
  directories.update(name.parents)
 overhead=unit+((METADATA+unit-1)//unit)*unit
 limit=overhead*(len(directories)+len(files))+sum(((v['bytes']+unit-1)//unit)*unit for v in files.values())
 return limit,directories,files

def package_hashes():
 return {str(p.relative_to(HERE)):sha(p.read_bytes()) for p in sorted(HERE.rglob('*')) if p.is_file() and '__pycache__' not in p.parts}

def project(index):
 spec=json.loads((HERE/'testdata/current-project-spec.json').read_text())
 if DIFFERENT_DEPTH:spec['outcomePrompt']='PARALLEL_DEPTH_ROOT'
 for key in ['targetRepo']:
  spec[key]='http://repo.'+NAMESPACES[index]+'.svc:8080/repo.git'
 spec['git']['repoURL']=spec['targetRepo']
 return {'apiVersion':'tideproject.k8s/v1alpha3','kind':'Project','metadata':{'name':PROJECTS[index],'namespace':NAMESPACES[index]},'spec':spec}

def endpoint(namespace):
 # Field order matches dispatch.InferenceEndpoint's canonical Go JSON.
 e=dict(name='fixture-parallel',namespaces=[namespace],protocol='openai-chat',baseURL='https://inference.'+namespace+'.svc:9443/api/parallel/v1',model='fixture-coder',revision='fixture-r1',secretName='inference-key',secretKey='api-key',caSecretName='inference-ca',maxConcurrent=3,reserveCents=10,usageMode='fixed',inputCentsPerMillion=20,outputCentsPerMillion=40)
 e['digest']=sha(json.dumps(e,separators=(',',':'),ensure_ascii=False).encode())
 return e

def resources(index):
 ns=NAMESPACES[index]
 def obj(kind,name,**fields):return dict(apiVersion='v1',kind=kind,metadata=dict(name=name,namespace=ns),**fields)
 def deploy(name,role,container,volumes=None,init=None):
  container=dict(container,name=name,image=image(role),imagePullPolicy='Never')
  spec=dict(serviceAccountName='tide-cpu',securityContext=dict(fsGroup=1000),containers=[container],volumes=volumes or [])
  if init:spec['initContainers']=init
  return dict(apiVersion='apps/v1',kind='Deployment',metadata=dict(name=name,namespace=ns),spec=dict(replicas=1,selector=dict(matchLabels={'app':name}),template=dict(metadata=dict(labels={'app':name}),spec=spec)))
 def mount(name,path):return dict(name=name,mountPath=path)
 def ref(name,key):return dict(valueFrom=dict(secretKeyRef=dict(name=name,key=key)))
 config='plannerConcurrency: 1\nexecutorConcurrency: 2\n'
 items=[dict(apiVersion='v1',kind='Namespace',metadata=dict(name=ns,labels={'kubernetes.io/metadata.name':ns,'webhooks':'enabled'})),obj('ServiceAccount','tide-cpu'),
 obj('ServiceAccount','tide-subagent',automountServiceAccountToken=True),obj('ServiceAccount','tide-push',automountServiceAccountToken=True),
 dict(apiVersion='rbac.authorization.k8s.io/v1',kind='Role',metadata=dict(name='tide-cpu',namespace=ns),rules=[dict(apiGroups=['tideproject.k8s'],resources=['*'],verbs=['*']),dict(apiGroups=[''],resources=['pods','pods/log','secrets','configmaps','persistentvolumeclaims','events','serviceaccounts'],verbs=['get','list','watch','create','update','patch','delete']),dict(apiGroups=['batch'],resources=['jobs'],verbs=['*']),dict(apiGroups=['coordination.k8s.io'],resources=['leases'],verbs=['*'])]),
 dict(apiVersion='rbac.authorization.k8s.io/v1',kind='RoleBinding',metadata=dict(name='tide-cpu',namespace=ns),roleRef=dict(apiGroup='rbac.authorization.k8s.io',kind='Role',name='tide-cpu'),subjects=[dict(kind='ServiceAccount',name='tide-cpu',namespace=ns)]),
 obj('PersistentVolumeClaim','tide-projects',spec=dict(accessModes=['ReadWriteOnce'],resources=dict(requests=dict(storage='1Gi')))),
 obj('PersistentVolumeClaim','fixture-repo',spec=dict(accessModes=['ReadWriteOnce'],resources=dict(requests=dict(storage='1Gi')))),
 obj('ConfigMap','tide-config',data={'config.yaml':config}),
 obj('ConfigMap','stage-inference-fixture',data={'server.py':(HERE/'testdata/parent-reviewed-server.py').read_text(),'launcher.py':(HERE/'testdata/parent-reviewed-auth-launcher.py').read_text()})]
 workspace=dict(name='workspaces',persistentVolumeClaim=dict(claimName='tide-projects'))
 registry_profile={k:v for k,v in endpoint(ns).items() if k!='digest'}
 env=[dict(name='TIDE_SIGNING_KEY',**ref('tide-signing-key','TIDE_SIGNING_KEY')),dict(name='TIDE_INFERENCE_ENDPOINTS',value=json.dumps([registry_profile],separators=(',',':'))),dict(name='TIDE_PUSH_IMAGE',value=image('push')),dict(name='TIDE_REPORTER_IMAGE',value=image('reporter')),dict(name='TIDE_VERIFIER_IMAGE',value=image('worker')),dict(name='TIDE_WORKSPACES_PVC_NAME',value='tide-projects')]
 items.append(deploy('manager','manager',dict(command=['/manager'],args=['--config=/etc/tide/config.yaml','--watch-namespace='+ns,'--development-stage-runtime','--leader-elect=true','--budget-reserve-per-dispatch-cents=10','--credproxy-image='+image('credproxy'),'--subagent-image='+image('worker'),'--webhook-cert-path=/webhook'],env=env,volumeMounts=[mount('workspaces','/workspaces'),mount('config','/etc/tide'),mount('webhook','/webhook')],readinessProbe=dict(httpGet=dict(path='/readyz',port=8081))),[workspace,dict(name='config',configMap=dict(name='tide-config')),dict(name='webhook',secret=dict(secretName='manager-webhook-tls'))]))
 items.append(deploy('dashboard','dashboard',dict(command=['/dashboard'],args=['--watch-namespace='+ns,'--stage-workspace-root=/workspaces'],volumeMounts=[mount('workspaces','/workspaces')]),[workspace]))
 items.append(deploy('inference','worker',dict(command=['python','/script/launcher.py'],env=[dict(name='FIXTURE_API_KEY',**ref('inference-key','api-key'))],volumeMounts=[mount('script','/script'),mount('tls','/tls')]),[dict(name='script',configMap=dict(name='stage-inference-fixture')),dict(name='tls',secret=dict(secretName='inference-tls'))]))
 seed='set -eu; if [ -d /srv/git/repo.git ]; then exit 1; fi; git init -b main /tmp/seed; cd /tmp/seed; git config user.name Fixture; git config user.email fixture@example.invalid; printf "# CPU fixture\\n" > README.md; git add README.md; git commit -m fixture; git clone --bare . /srv/git/repo.git; git --git-dir=/srv/git/repo.git config http.receivepack true'
 items.append(deploy('repo','git-http',dict(volumeMounts=[mount('repo','/srv/git')]),[dict(name='repo',persistentVolumeClaim=dict(claimName='fixture-repo'))],[dict(name='seed',image=image('git-http'),imagePullPolicy='Never',command=['sh','-c',seed],volumeMounts=[mount('repo','/srv/git')])]))
 for name,port in [('repo',8080),('inference',9443),('dashboard',8080),('manager-webhook',9443)]:items.append(obj('Service',name,spec=dict(selector={'app':'manager' if name=='manager-webhook' else name},ports=[dict(port=443 if name=='manager-webhook' else port,targetPort=port)])))
 return items

def webhook_resources(index,ca):
 ns=NAMESPACES[index];result=[]
 for kind,verb,types in [('MutatingWebhookConfiguration','mutate',['stage','task']),('ValidatingWebhookConfiguration','validate',['project','stage','task'])]:
  hooks=[]
  for typ in types:
   hooks.append(dict(name=verb+'-'+typ+'.'+ns+'.tide.invalid',admissionReviewVersions=['v1'],sideEffects='None',failurePolicy='Fail',timeoutSeconds=10,namespaceSelector=dict(matchLabels={'kubernetes.io/metadata.name':ns}),clientConfig=dict(caBundle=base64.b64encode(ca).decode(),service=dict(name='manager-webhook',namespace=ns,path='/'+verb+'-tideproject-k8s-v1alpha3-'+typ,port=443)),rules=[dict(apiGroups=['tideproject.k8s'],apiVersions=['v1alpha3'],operations=['CREATE','UPDATE'],resources=[typ+'s'],scope='Namespaced')]))
  result.append(dict(apiVersion='admissionregistration.k8s.io/v1',kind=kind,metadata=dict(name=ns+'-'+verb),webhooks=hooks))
 return result

def selector_matches(selector,labels):
 if any(labels.get(k)!=v for k,v in selector.get('matchLabels',{}).items()):return False
 for term in selector.get('matchExpressions',[]):
  key=term['key'];op=term['operator'];values=term.get('values',[])
  if op=='In' and labels.get(key) not in values:return False
  if op=='NotIn' and key in labels and labels[key] in values:return False
  if op=='Exists' and key not in labels:return False
  if op=='DoesNotExist' and key in labels:return False
  if op not in ['In','NotIn','Exists','DoesNotExist']:raise Failure('unknown webhook selector')
 return True

def plan():
 return dict(mode='INERT',liveActions='NOT RUN',namespaces=list(NAMESPACES),projects=list(PROJECTS),windowsSeconds=[2400,2400],setupSeconds=300,rollbackSeconds=60,cpu=[2,4,2],memoryBytes=MEMORY,nodeUID=NODE_UID,containerID=CONTAINER,artifactBudgetBytes=ARTIFACT_BUDGET,hostFloorBytes=HOST_FLOOR,marginBytes=MARGIN,guestFloorBytes=GUEST_FLOOR,canonicalApplicationSource='5b972c981429de8b5cb904f9347d212550d7b624',images={k:image(k) for k in PINS},resources=[resources(0),resources(1)],webhookRecipes=[webhook_resources(0,b'EXECUTION_ONLY_FRESH_CA'),webhook_resources(1,b'EXECUTION_ONLY_FRESH_CA')],admissions=[project(0),project(1)],packageHashes=package_hashes(),fullGoalComplete=False,requirementsCompleted=[])

class Processes:
 """One absolute caller budget includes work, termination and actual wait."""
 def __init__(self):self.receipts=[];self.deadline=None
 def clock(self):return time.monotonic()
 @contextlib.contextmanager
 def scope(self,deadline):
  old=self.deadline;self.deadline=min(old,deadline) if old is not None else deadline
  try:
   self.check();yield
  finally:self.deadline=old
 def check(self):
  if self.deadline is not None and self.clock()>=self.deadline:raise Failure('absolute operation deadline')
 def limits(self,seconds):
  now=self.clock();hard=min(now+seconds,self.deadline) if self.deadline is not None else now+seconds
  if hard<=now:raise Failure('absolute process deadline before spawn')
  return hard,hard-min(.5,(hard-now)/4)
 def stop(self,p,hard):
  if p.poll() is not None:p.wait();return
  # Do not let a second ordinary signal bypass ownership cleanup.
  handlers={}
  try:
   for sig in [signal.SIGINT,signal.SIGTERM]:
    handlers[sig]=signal.signal(sig,lambda *unused:None)
   p.terminate()
   try:p.wait(timeout=max(0,(hard-self.clock())/2))
   except subprocess.TimeoutExpired:
    p.kill()
    try:p.wait(timeout=max(0,hard-self.clock()))
    except subprocess.TimeoutExpired:raise Failure('child wait UNKNOWN at absolute closure deadline')
  finally:
   for sig,handler in handlers.items():signal.signal(sig,handler)
 def finish(self,p,hard,start,state):
  try:self.stop(p,hard)
  finally:
   if p.stdout:p.stdout.close()
   if p.stderr:p.stderr.close()
   if p.stdin is not None and not p.stdin.closed:p.stdin.close()
   self.receipts.append(dict(pid=p.pid,actualWaitExit=p.returncode,seconds=self.clock()-start,state=state,waitState='observed' if p.returncode is not None else 'UNKNOWN',absoluteDeadline=hard,descendantExits='UNKNOWN'))
 def call(self,args,seconds=30,input_bytes=None,limit=64*1024**2,allow_nonzero=False,json_output=False):
  # A refusal names the last STDERR_MESSAGE characters of the STDERR_TAIL bytes kept of the command's stderr.
  # json_output refuses stdout that is not JSON, naming the exit status, so a reader's own refusal is never a bare parse error.
  start=self.clock();hard,work=self.limits(seconds);p=None;result=bytearray();errors=bytearray();state='FAIL'
  def said(text):
   tail=' '.join(bytes(errors).decode(errors='replace').split())[-STDERR_MESSAGE:]
   return text+': '+tail if tail else text
  try:
   p=subprocess.Popen(args,stdin=subprocess.PIPE if input_bytes is not None else subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE)
   if input_bytes is not None:
    if len(input_bytes)>1024**2:raise Failure('bounded command input exceeds1MiB')
    os.set_blocking(p.stdin.fileno(),False);view=memoryview(input_bytes)
    while view:
     left=work-self.clock()
     if left<=0:raise Failure('direct stdin deadline')
     _,writable,_=select.select([],[p.stdin],[],min(.05,left))
     if writable:
      try:n=os.write(p.stdin.fileno(),view[:65536]);view=view[n:]
      except BlockingIOError:continue
    p.stdin.close()
   # stderr is read beside stdout, so a chatty child never blocks on a full pipe. Only stdout's end ends the read;
   # what stderr holds once the child has exited is drained without waiting on a descendant that keeps it open.
   def read(f):
    data=os.read(f.fileno(),65536 if f is p.stderr else min(65536,limit+1-len(result)))
    if f is p.stderr:errors.extend(data);del errors[:-STDERR_TAIL]
    else:
     result.extend(data)
     if len(result)>limit:raise Failure('direct output bound')
    return bool(data)
   streams=[p.stdout,p.stderr]
   while p.stdout in streams:
    left=work-self.clock()
    if left<=0:raise Failure(said('direct process work deadline'))
    for f in select.select(streams,[],[],min(.05,left))[0]:
     if not read(f):streams.remove(f)
   try:status=p.wait(timeout=max(0,work-self.clock()))
   except subprocess.TimeoutExpired:raise Failure(said('direct process work deadline'))
   while p.stderr in streams and self.clock()<work and select.select([p.stderr],[],[],0)[0] and read(p.stderr):pass
   if status and not allow_nonzero:raise Failure(said('direct process nonzero exit'))
   if json_output:
    try:json.loads(result)
    except ValueError:raise Failure(said('direct process output is not JSON (exit '+str(status)+')')) from None
   state='PASS' if status==0 else 'FAIL';return bytes(result)
  finally:
   if p is not None:self.finish(p,hard,start,state)
 def archive(self,args,store,metadata,seconds=30):
  start=self.clock();hard,work=self.limits(seconds);p=None;state='FAIL'
  try:
   p=subprocess.Popen(args,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
   manifest=store.receive_fd(p.stdout.fileno(),metadata,seconds=max(.001,work-self.clock()))
   status=p.wait(timeout=max(0,work-self.clock()))
   if status:raise Failure('archive producer nonzero exit')
   state='PASS';return manifest
  finally:
   if p is not None:self.finish(p,hard,start,state)
 def spool(self,args,store,path,seconds=30,limit=2*1024**3):
  start=self.clock();hard,work=self.limits(seconds);p=None;fd=None;state='FAIL';count=0;digest=hashlib.sha256()
  try:
   p=subprocess.Popen(args,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
   store.guard(8192)
   fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
   while True:
    store.check_time();remaining=work-self.clock()
    if remaining<=0:raise Failure('raw producer work deadline')
    if not select.select([p.stdout],[],[],min(.05,remaining))[0]:continue
    data=os.read(p.stdout.fileno(),min(65536,limit-count+1))
    if not data:break
    if count+len(data)>limit:raise Refusal('raw producer archive bound before write')
    view=memoryview(data)
    while view:
     if self.clock()>=work:raise Failure('raw producer write deadline')
     store.guard(len(view));n=os.write(fd,view)
     if n<=0:raise Failure('raw producer write made no progress')
     view=view[n:]
    digest.update(data);count+=len(data)
   status=p.wait(timeout=max(0,work-self.clock()))
   # A producer can deliver bytes and still lose its exit status. Keep the raw
   # bytes, never accept them, and resample only within the original deadline.
   if status:raise TransientCapture('raw producer nonzero exit')
   state='PASS';return dict(bytes=count,sha256=digest.hexdigest())
  finally:
   if fd is not None:os.close(fd)
   if p is not None:self.finish(p,hard,start,state)

class Experiment:
 """Finite serial protocol, injected backend exercised by offline action fakes."""
 def __init__(self,backend):self.backend=backend;self.events=[]
 def run(self):
  b=self.backend;result=dict(state='FAIL',windows=[],runtimeQuota='execution only',requirementsCompleted=[],fullGoalComplete=False)
  try:
   b.preflight()
   for index,cpu in enumerate([2,4]):
    if index:
     if not b.quiet(NAMESPACES[0],60):raise Failure('baseline owned work not terminal; comparison prohibited')
     b.quota(4)
    b.setup(index,SETUP_SECONDS)
    # Exactly one admission and a single immutable original deadline.
    started=b.clock();deadline=started+OBSERVER_SECONDS
    outcome=b.window(index,deadline)
    result['windows'].append(outcome)
    if b.clock()>deadline or outcome.get('collectionComplete') is not True or outcome.get('originalDeadline')!=deadline or type(outcome.get('pass')) is not bool:raise Failure('original window collection incomplete or deadline violated')
    if not outcome['pass'] and outcome.get('observerBudgetExhausted') is not True:raise Failure('early audit failure cannot end the original observer')
   result['state']='PASS' if all(w['pass'] for w in result['windows']) else 'FAIL'
  except BaseException as error:
   result['errorType']=type(error).__name__
  finally:
   try:b.rollback(ROLLBACK_SECONDS);result['rollback']='verified2CPU3GiB'
   except BaseException as error:result['state']='FAIL';result['rollback']='FAILED';result['rollbackErrorType']=type(error).__name__
  return result


class KubernetesBackend:
 """Explicit execution implementation. Construction launches no process."""
 def __init__(self,root,audit,processes=None):
  self.root=pathlib.Path(root).resolve();self.audit=pathlib.Path(audit).resolve();self.processes=processes or Processes();self.started={};self.identities={};self.admitted=set();self.project_uids={};self.last={};self.saved_jobs={};self.saved_pods={};self.sequences={};self.archive_stores={}
  if not self.root.is_dir() or self.root.stat().st_mode&0o077:raise Failure('execution root must be owned0700')
  self.store=Store(self.root,budget_root=self.root,budget_limit=ARTIFACT_BUDGET)
 def clock(self):return self.processes.clock()
 def archive_store(self,index,phase):
  if index not in [0,1] or phase not in ['bounded-observation','post-window-quiet']:raise Failure('invalid archive window scope')
  if self.store.deadline is None:raise Failure('archive scope requires original absolute deadline')
  key=('window-' if phase=='bounded-observation' else 'quiet-')+str(index)
  if key not in self.archive_stores:
   self.store.guard(8*(BLOCK+METADATA));directory=self.root/('archive-'+key);directory.mkdir(mode=0o700)
   self.archive_stores[key]=Store(directory,budget_root=self.root,budget_limit=ARTIFACT_BUDGET,deadline=self.store.deadline)
  scoped=self.archive_stores[key];scoped.deadline=min(scoped.deadline,self.store.deadline);scoped.check_time();return scoped
 @contextlib.contextmanager
 def bound(self,deadline):
  old=self.store.deadline;work=deadline-min(.5,max(0,deadline-self.clock())/4)
  self.store.deadline=min(old,work) if old is not None else work
  try:
   with self.processes.scope(deadline):
    self.store.check_time();yield;self.store.check_time()
  finally:self.store.deadline=old
 def window(self,index,deadline):
  with self.bound(deadline):self.admit(index);return self.observe(index,deadline)
 def rollback(self,seconds):
  with self.bound(self.clock()+seconds):self.verify_identity();self.quota(2);self.verify(2)
 def kubectl(self,*args,seconds=30,input_bytes=None):return self.processes.call(['kubectl','--kubeconfig',KUBECONFIG,'--context',CONTEXT,'--request-timeout=25s',*args],seconds=seconds,input_bytes=input_bytes)
 def get(self,kind,namespace=None,name=None):
  args=['get',kind]
  if name:args.append(name)
  if namespace:args+=['-n',namespace]
  if self.processes.deadline is None:raise Failure('backend read requires absolute caller deadline')
  return json.loads(self.kubectl(*args,'-o','json'))
 def retain(self,name,data):
  destination=self.root/name
  if destination.exists():raise Failure('evidence identity already exists')
  self.store.check_time();self.store.put(data,destination,'receipt');return destination
 def verify_identity(self):
  node=self.get('node',name=NODE)
  if node['metadata']['uid']!=NODE_UID:raise Failure('node UID changed')
  projected=json.loads(self.processes.call(['docker','inspect','--format','{{json .HostConfig}}',CONTAINER]))
  identity=self.processes.call(['docker','inspect','--format','{{.Id}} {{.State.Running}} {{.State.Paused}} {{.State.StartedAt}}',CONTAINER]).decode().strip()
  if identity!=CONTAINER+' true false '+STARTED_AT or projected['Memory']!=MEMORY:raise Failure('container identity/state/memory changed')
  return projected
 def verify(self,cpu):
  state=self.verify_identity()
  if state['NanoCpus']!=cpu*10**9:raise Failure('actual CPU quota differs')
 def quota(self,cpu):
  if cpu not in [2,4]:raise Failure('quota outside exact reviewed scope')
  with self.bound(self.clock()+ROLLBACK_SECONDS):
   if cpu==4:self.verify(2)
   else:self.verify_identity()
   self.processes.call(['docker','update','--cpus',str(cpu),CONTAINER],seconds=ROLLBACK_SECONDS);self.verify(cpu)
 def capacity(self):
  with self.bound(self.clock()+30):return self._capacity()
 def _capacity(self):
  free=shutil.disk_usage(self.root).free
  if free<HOST_FLOOR+MARGIN+65536:raise Failure('host free floor/margin')
  #754 recovered / as overlay on the VM backing filesystem; /var and PVC
  # were a distinct loop0 surface. Check each; never sum their free bytes.
  available=[]
  for path in ['/','/var/local-path-provisioner','/var/log']:
   lines=self.processes.call(['docker','exec',CONTAINER,'df','-Pk',path],seconds=8).decode().splitlines()
   if len(lines)!=2 or len(lines[1].split())<6:raise Failure('capacity surface unavailable: '+path)
   fields=lines[1].split();free_bytes=int(fields[3])*1024
   if free_bytes<GUEST_FLOOR+MARGIN:raise Failure('capacity floor/margin: '+path)
   available.append(dict(path=path,filesystem=fields[0],mountedOn=fields[-1],freeBytes=free_bytes))
  # Overlay is a measured view, not a separately additive capacity guarantee.
  return dict(hostFreeBytes=free,vmBackingSurface=available[0],nodeNativeLogSurfaces=available[1:],guestMinimumFreeBytes=min(v['freeBytes'] for v in available),cacheAccessible=False)
 def preflight(self):
  with self.bound(self.clock()+SETUP_SECONDS):return self._preflight()
 def _preflight(self):
  self.verify(2);self.capacity()
  for ns in NAMESPACES:
   result=json.loads(self.kubectl('get','namespace',ns,'--ignore-not-found','-o','json') or b'null')
   if result is not None:raise Failure('fresh namespace already exists')
  # Existing configurations may still call retained managers. Never modify
  # them or presume that a new scoped configuration disables old admission.
  for kind in ['mutatingwebhookconfigurations','validatingwebhookconfigurations']:
   for configuration in self.get(kind)['items']:
    for hook in configuration.get('webhooks',[]):
     relevant=any(any(g in ['*','tideproject.k8s'] for g in rule.get('apiGroups',[])) and any(r in ['*','*/*','projects','projects/*','stages','stages/*','tasks','tasks/*'] for r in rule.get('resources',[])) for rule in hook.get('rules',[]))
     if relevant and any(selector_matches(hook.get('namespaceSelector',{}),resources(i)[0]['metadata']['labels']) for i in range(2)):raise Failure('retained admission configuration matches fresh namespace; separate reviewed correction required')
  for role in PINS:
   current=json.loads(self.processes.call(['docker','exec',CONTAINER,'crictl','inspecti',image(role)],seconds=20))
   if not any('@sha256:'+PINS[role] in v for v in current.get('status',{}).get('repoDigests',[])):raise Failure('current CRI digest missing')
  if not self.audit.is_file():raise Failure('built native audit missing')
 def create(self,value):
  self.kubectl('create','-f','-',input_bytes=raw(value))
 def secrets(self,index,deadline):
  # Only called during separately authorized execution. No original key reuse.
  import secrets
  namespace=NAMESPACES[index];directory=self.root/('tls-'+str(index));directory.mkdir(mode=0o700)
  def certificate(service):
   cert=directory/(service+'.crt');key=directory/(service+'.key')
   self.store.guard(65536)
   self.processes.call(['openssl','req','-x509','-nodes','-newkey','rsa:2048','-days','1','-keyout',str(key),'-out',str(cert),'-subj','/CN='+service+'.'+namespace+'.svc','-addext','subjectAltName=DNS:'+service+'.'+namespace+'.svc,DNS:'+service+'.'+namespace+'.svc.cluster.local'],seconds=30)
   os.chmod(key,0o600);os.chmod(cert,0o600)
   return cert.read_bytes(),key.read_bytes(),key
  cert,key,key_path=certificate('inference');manager_cert,manager_key,manager_path=certificate('manager-webhook')
  try:
   values=[('tide-signing-key',{'TIDE_SIGNING_KEY':secrets.token_hex(32).encode()}),('inference-key',{'api-key':secrets.token_hex(32).encode()}),('inference-ca',{'ca.crt':cert}),('inference-tls',{'tls.crt':cert,'tls.key':key}),('manager-webhook-tls',{'tls.crt':manager_cert,'tls.key':manager_key}),('git-fixture',{'username':b'fixture','password':secrets.token_hex(32).encode()})]
   for name,data in values:self.create(dict(apiVersion='v1',kind='Secret',metadata=dict(name=name,namespace=namespace),data={k:base64.b64encode(v).decode() for k,v in data.items()}))
  finally:
   key_path.unlink(missing_ok=True);manager_path.unlink(missing_ok=True)
  return manager_cert
 def setup(self,index,seconds):
  deadline=self.clock()+seconds
  with self.bound(deadline):return self._setup(index,deadline)
 def _setup(self,index,deadline):
  if index in self.started:raise Failure('setup retry prohibited')
  self.started[index]=self.clock();self.capacity();items=resources(index)
  self.create(items[0]);self.identities[index]=self.get('namespace',name=NAMESPACES[index])['metadata']['uid'];ca=self.secrets(index,deadline)
  for value in items[1:]:
   if self.clock()>=deadline:raise Failure('original setup deadline')
   self.create(value)
  for name in ['repo','inference','manager','dashboard']:
   remaining=deadline-self.clock()
   if remaining<=0:raise Failure('setup readiness deadline')
   self.kubectl('rollout','status','deployment/'+name,'-n',NAMESPACES[index],'--timeout='+str(int(remaining))+'s',seconds=remaining)
  for configuration in webhook_resources(index,ca):self.create(configuration)
  self.retain('setup-'+str(index)+'.json',raw(dict(namespace=NAMESPACES[index],namespaceUID=self.identities[index],resourcesSHA256=sha(raw(items)),projectSHA256=sha(raw(project(index))))))
 def admit(self,index):
  if index in self.admitted:raise Failure('one admission only')
  self.admitted.add(index)
  if self.get('namespace',name=NAMESPACES[index])['metadata']['uid']!=self.identities[index]:raise Failure('namespace replaced before admission')
  self.create(project(index))
  created=self.get("project",NAMESPACES[index],PROJECTS[index]);self.project_uids[index]=created["metadata"]["uid"]
 def quiet(self,namespace,seconds):
  end=self.clock()+seconds
  with self.bound(end):return self._quiet(namespace,end)
 def _quiet(self,namespace,end):
  index=NAMESPACES.index(namespace)
  while self.clock()<end:
   sequence=self.next_sequence(index);snapshot=self.snapshot(index,sequence)
   if candidate_quiet(snapshot):
    result=self.native(index,snapshot,sequence,end,phase='post-window-quiet')
    if result['terminalDisposition']:
     final_sequence=self.next_sequence(index);final=self.snapshot(index,final_sequence)
     if current_identities(snapshot)==current_identities(final):
      self.retain('quiet-verified-'+str(index)+'.json',raw(dict(originalWindowUnchanged=True,nativeSequence=sequence,fenceSequence=final_sequence,result=result,finishedAt=self.clock(),deadline=end)))
      return True
   time.sleep(min(1,max(0,end-self.clock())))
  return False
 def next_sequence(self,index):
  sequence=self.sequences.get(index,0)+1;self.sequences[index]=sequence;return sequence
 def snapshot(self,index,sequence):
  namespace=NAMESPACES[index]
  value=json.loads(self.processes.call([str(self.audit),'--capture','--kubeconfig',KUBECONFIG,'--context',CONTEXT,'--namespace',namespace,'--project',PROJECTS[index]],limit=64*1024**2))
  identity=value.get('project',{}).get('metadata',{})
  if identity.get('namespace')!=namespace or identity.get('name')!=PROJECTS[index] or (index in self.project_uids and identity.get('uid')!=self.project_uids[index]):raise Failure('Project identity changed in pinned snapshot')
  cuts=value.get('cuts',[]);rv=value.get('listVersion')
  if [c['resource'] for c in cuts]!=['projects','stages','tasks','jobs','pods'] or not rv or any(c['version']!=rv or (i and c['requestedVersion']!=rv) for i,c in enumerate(cuts)):raise Failure('actual Exact-version API cut proof missing')
  # Persist every original safe observation before adding retained history.
  source=self.retain('snapshot-'+str(index)+'-'+str(sequence)+'.json',raw(value));digest=sha(source.read_bytes())
  for kind,cache in [('jobs',self.saved_jobs),('pods',self.saved_pods)]:
   own=cache.setdefault(index,{})
   for obj in value.get(kind) or []:own[obj['metadata']['uid']]=(obj,dict(snapshot=source.name,sha256=digest,resourceVersion=rv))
   value[kind]=[item[0] for item in own.values()]
  self.retain('history-'+str(index)+'-'+str(sequence)+'.json',raw({kind:{uid:item[1] for uid,item in cache[index].items()} for kind,cache in [('jobs',self.saved_jobs),('pods',self.saved_pods)]}))
  value['catalog']={};value['roles']=[];return value
 def native(self,index,snapshot,sequence,deadline,phase='bounded-observation'):
  root=next((v for v in (snapshot.get('stages') or []) if v['spec']['parentRef']['kind']=='Project'),None)
  if root is None:raise PendingEvidence('root Stage identity not yet available')
  e=root.get('status',{}).get('verificationExecution') or root.get('status',{}).get('plannerExecution')
  if not e:raise PendingEvidence('root native role intent not available')
  namespace=NAMESPACES[index];uid=snapshot['project']['metadata']['uid'];workspace='/workspaces/'+uid+'/workspace'
  before=self.kubectl('exec','-n',namespace,'deployment/manager','--','git','--git-dir='+workspace+'/repo.git','for-each-ref','--format=%(refname) %(objectname)')
  self.retain('reference-before-'+str(index)+'-'+str(sequence)+'.txt',before)
  phase_snapshot=self.retain('phase-snapshot-'+str(index)+'-'+str(sequence)+'.json',raw(snapshot))
  catalog=dict(line.split(' ',1) for line in before.decode().splitlines())
  capture_start=time.time();spool=self.root/('raw-capture-'+str(index)+'-'+str(sequence)+'.tar')
  identity=self.processes.spool(['kubectl','--kubeconfig',KUBECONFIG,'--context',CONTEXT,'--request-timeout=25s','exec','-n',namespace,'deployment/manager','--','tar','cf','-','-C',workspace,'repo.git'],self.store,spool,min(30,max(.001,deadline-self.clock())))
  after=self.kubectl('exec','-n',namespace,'deployment/manager','--','git','--git-dir='+workspace+'/repo.git','for-each-ref','--format=%(refname) %(objectname)')
  self.retain('reference-after-'+str(index)+'-'+str(sequence)+'.txt',after)
  finished=time.time();meta=dict(ownerKind='Stage',ownerUID=root['metadata']['uid'],slot='verificationExecution' if root.get('status',{}).get('verificationExecution') else 'plannerExecution',phase=phase,executionID=e['id'],jobUID=e.get('jobUID'),snapshotSequence=sequence,apiSnapshotSHA256=sha(phase_snapshot.read_bytes()),referenceBeforeSHA256=sha(before),referenceAfterSHA256=sha(after),captureStartedUTC=capture_start,captureFinishedUTC=finished,catalogStableDuringExport=before==after)
  archive_store=self.archive_store(index,phase)
  self.retain('archive-scope-'+str(index)+'-'+str(sequence)+'.json',raw(dict(scope=archive_store.root.name,windowIndex=index,phase=phase,projectUID=uid,captureLimit=archive_store.capture_limit,budgetRoot=str(self.root),sharedArtifactBudgetBytes=ARTIFACT_BUDGET)))
  fd=os.open(spool,os.O_RDONLY|os.O_NOFOLLOW)
  try:manifest=archive_store.receive_fd(fd,meta,seconds=min(30,max(.001,deadline-self.clock())))
  finally:os.close(fd)
  if manifest['archiveSHA256']!=identity['sha256'] or manifest['archiveBytes']!=identity['bytes']:raise Failure('raw producer and retained whole bytes differ')
  self.retain('reference-after-'+str(index)+'-'+str(sequence)+'.json',raw(dict(sha256=sha(after),stable=before==after)))
  if before!=after:raise TransientCapture('native catalog changed during capture')
  # Only captured content is extracted, with per-write guards and safe native
  # paths already authenticated by the receiver. Raw CAS bytes stay retained.
  archive_path=spool
  extraction=self.root/('native-'+str(index)+'-'+str(sequence));allocation=self.extract_native(archive_path,manifest,extraction)
  self.retain('extraction-budget-'+str(index)+'-'+str(sequence)+'.json',raw(allocation))
  repo=extraction/'repo.git'
  head=(repo/'HEAD').read_text().strip();catalog['HEAD']='0'*40 if head.startswith('ref: ') else head
  snapshot['causalSource']=json.loads((HERE/'testdata/causal-source-binding.json').read_text())
  snapshot['catalog']=catalog
  for name,commit in catalog.items():
   kinds={'stage-planner-settlements':('planner','planner-settlement.json','stage'),'stage-outcome-settlements':('outcome','outcome-settlement.json','stage'),'task-settlements':('executor','settlement.json','task'),'task-check-settlements':('taskcheck','check-settlement.json','task')}
   for prefix,(kind,path,owner) in kinds.items():
    if not name.startswith('refs/tide/'+prefix+'/'):continue
    record=json.loads(self.processes.call(['git','--git-dir='+str(repo),'show',commit+':'+path],seconds=min(10,max(.001,deadline-self.clock())),limit=16*1024**2));e=record['execution'];job=e.get('jobUID');matches=[p for p in snapshot['pods'] if any(o.get('kind')=='Job' and o['uid']==job for o in p['metadata'].get('ownerReferences',[]))]
    intervals=[(p,c['state']['terminated']) for p in matches for c in p.get('status',{}).get('containerStatuses',[]) if c.get('state',{}).get('terminated') and c.get('name')=='subagent']
    if not intervals:continue
    pod,interval=intervals[0]
    def timestamp(text):return __import__('datetime').datetime.fromisoformat(text.replace('Z','+00:00')).timestamp()
    role=dict(Kind=kind,OwnerUID=record[owner]['uid'],ID=e['id'],JobUID=job,PodUID=pod['metadata']['uid'],Requested=timestamp(e['requestedAt']),Reserved=timestamp(e['reservation']['reservedAt']),Dispatched=timestamp(e['dispatchStartedAt']),Started=timestamp(interval['startedAt']),Finished=timestamp(interval['finishedAt']))
    # Native prerequisite identities come from the immutable executor input;
    # API accepted identity alone can never replace the canonical audit.
    if kind=='executor':
     inp=json.loads(self.processes.call(['git','--git-dir='+str(repo),'show',e['input']['commit']+':'+e['input']['path']],limit=262144))
     prereqs=[]
     for prerequisite in inp.get('prerequisites',[]):
      ref=prerequisite['acceptance'];target=prerequisite['prerequisite']['target'];objects=snapshot['tasks'] if target['kind']=='Task' else snapshot['stages'];key='stageCheckExecution' if target['kind']=='Task' else 'verificationExecution';accepted=next((o['status'][key] for o in objects if o['metadata']['uid']==target['uid']),None)
      if accepted is None:raise Failure('accepted prerequisite observation missing')
      prereqs.append(dict(OwnerUID=target['uid'],ExecutionID=accepted['id'],Acceptance=ref,IntegratedCommit=prerequisite['integratedCommit']))
     role['Prerequisites']=prereqs
    snapshot['roles'].append(role)
  path=self.retain('audit-input-'+str(index)+'-'+str(sequence)+'.json',raw(snapshot))
  audit_args=[str(self.audit),'--repo',str(repo),'--snapshot',str(path)]
  if DIFFERENT_DEPTH:audit_args.append('--different-depth')
  output=self.processes.call(audit_args,seconds=min(30,max(.001,deadline-self.clock())),limit=1024**2,allow_nonzero=True,json_output=True)
  result=json.loads(output);validate_audit_result(result);self.retain('audit-result-'+str(index)+'-'+str(sequence)+'.json',output)
  self.retire_native(index,sequence,manifest,archive_store)
  return result
 def retire_native(self,index,sequence,manifest,archive_store):
  """Retire verified duplicate working bytes; retain every original CAS phase."""
  if index not in [0,1] or type(sequence) is not int or sequence<1 or manifest['phase']['snapshotSequence']!=sequence:raise Refusal('retirement phase differs')
  self.store.check_time();validate_audit_result(json.loads((self.root/('audit-result-'+str(index)+'-'+str(sequence)+'.json')).read_bytes()))
  manifest_path=archive_store.manifests/(manifest['phaseID']+'.json')
  if json.loads(manifest_path.read_bytes())!=manifest:raise Refusal('retirement manifest not durably retained')
  archive_store.verified(manifest)
  spool=self.root/('raw-capture-'+str(index)+'-'+str(sequence)+'.tar');extraction=self.root/('native-'+str(index)+'-'+str(sequence))
  if extraction.is_symlink() or not extraction.is_dir() or extraction.resolve().parent!=self.root:raise Refusal('retirement working directory changed')
  def fingerprint(path,size,digest):
   self.store.check_time();fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
   try:
    before=os.fstat(fd)
    if not stat.S_ISREG(before.st_mode) or before.st_size!=size:raise Refusal('retirement duplicate size/type differs')
    h=hashlib.sha256()
    while True:
     self.store.check_time();data=os.read(fd,65536)
     if not data:break
     h.update(data)
    after=os.fstat(fd)
    if (before.st_ino,before.st_size,before.st_mtime_ns)!=(after.st_ino,after.st_size,after.st_mtime_ns) or h.hexdigest()!=digest:raise Refusal('retirement duplicate bytes changed')
    return before.st_ino,before.st_size,before.st_mtime_ns
   finally:os.close(fd)
  spool_identity=fingerprint(spool,manifest['archiveBytes'],manifest['archiveSHA256']);expected={v['name']:v for v in manifest['members'] if v['type']=='file'};actual={};actual_directories=set()
  for base,dirs,files in os.walk(extraction,followlinks=False):
   self.store.check_time();actual_directories.add(pathlib.Path(base).relative_to(extraction).as_posix())
   if any((pathlib.Path(base)/name).is_symlink() for name in dirs):raise Refusal('retirement directory symlink')
   for name in files:
    path=pathlib.Path(base)/name;relative=path.relative_to(extraction).as_posix();row=expected.get(relative)
    if row is None:raise Refusal('retirement working copy has unarchived data')
    actual[path]=fingerprint(path,row['bytes'],row['sha256'])
  directories=extraction_budget(manifest['members'])[1]
  if {path.relative_to(extraction).as_posix() for path in actual}!=set(expected) or actual_directories!={str(v) for v in directories}:raise Refusal('retirement working census differs')
  proof=dict(phaseID=manifest['phaseID'],manifest=str(manifest_path),archiveSHA256=manifest['archiveSHA256'],archiveBytes=manifest['archiveBytes'],members=len(manifest['members']),originalCASRetained=True,wholeBytesAndMemberHashesVerified=True,replayable=True)
  self.retain('retirement-intent-'+str(index)+'-'+str(sequence)+'.json',raw(proof))
  for base,dirs,files in os.walk(extraction,topdown=False,followlinks=False):
   for name in files:
    self.store.check_time();path=pathlib.Path(base)/name;s=path.lstat()
    if (s.st_ino,s.st_size,s.st_mtime_ns)!=actual[path]:raise Refusal('retirement working file changed before unlink')
    path.unlink()
   self.store.check_time();pathlib.Path(base).rmdir()
  self.store.check_time();s=spool.lstat()
  if (s.st_ino,s.st_size,s.st_mtime_ns)!=spool_identity:raise Refusal('retirement spool changed before unlink')
  spool.unlink();self.retain('working-retired-'+str(index)+'-'+str(sequence)+'.json',raw(proof))
 def extract_native(self,archive_path,manifest,extraction):
  unit=max(BLOCK,os.statvfs(self.store.root).f_frsize);overhead=unit+((METADATA+unit-1)//unit)*unit
  limit,directories,files=extraction_budget(manifest['members'],unit);self.store.check_time();self.store.guard(limit)
  remaining=limit;created=set();seen=set();actual_bytes=0
  def spend(n):
   nonlocal remaining
   self.store.check_time()
   if n<0 or n>remaining:raise Refusal('validated extraction allowance exhausted before write')
   self.store.guard_space(n);remaining-=n
  def directory(name):
   for part in [*reversed(name.parents),name]:
    if part in created:continue
    if part not in directories:raise Refusal('extraction ancestor outside validated census')
    spend(overhead);(extraction/str(part)).mkdir(mode=0o700);created.add(part)
  directory(pathlib.PurePosixPath('.'))
  with tarfile.open(archive_path,'r:') as archive:
   for member in archive:
    self.store.check_time();name=pathlib.PurePosixPath(member.name)
    if name in seen:raise Refusal('duplicate extraction member')
    seen.add(name)
    if member.isdir():
     if name not in directories:raise Refusal('extraction directory outside validated census')
     directory(name);continue
    row=files.get(name)
    if not member.isfile() or row is None or member.size!=row['bytes']:raise Refusal('extraction file differs from validated census')
    directory(name.parent);spend(overhead);source=archive.extractfile(member)
    fd=os.open(extraction/member.name,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600);written=0;digest=hashlib.sha256()
    try:
     while True:
      data=source.read(65536)
      if not data:break
      if written+len(data)>row['bytes']:raise Refusal('extraction exceeds validated file size')
      growth=((written+len(data)+unit-1)//unit)*unit-((written+unit-1)//unit)*unit;spend(growth);view=memoryview(data)
      while view:
       self.store.check_time();self.store.guard_space(max(len(view),unit));n=os.write(fd,view)
       if not 0<n<=len(view):raise Failure('no extraction write progress')
       view=view[n:]
      digest.update(data);written+=len(data);actual_bytes+=len(data)
     if written!=row['bytes'] or digest.hexdigest()!=row['sha256']:raise Refusal('extracted member bytes differ from validated hash')
    finally:os.close(fd);source.close()
  if seen!={pathlib.PurePosixPath(v['name']) for v in manifest['members']}:raise Refusal('extraction census incomplete')
  self.store.check_time();self.store.guard(0)
  return dict(reservedBytes=limit,chargedBytes=limit-remaining,remainingBytes=remaining,allocationUnitBytes=unit,files=len(files),createdDirectories=len(created),expandedBytes=actual_bytes,memberHashesVerified=True,inventoryRechecked=True,sharedSpaceAtomicReservation=False)
 def observe(self,index,deadline):
  with self.bound(deadline):return self._observe(index,deadline)
 def _observe(self,index,deadline):
  # The original 2400s budget includes closure. Do not start a fresh polling
  # interval in its final20s; retain the last complete audit and its actual cut.
  close_at=self.store.deadline-.05;minimum_reserve=min(20,max(.05,(close_at-self.clock())/4));closure_reserve=minimum_reserve;last_result=None;last_audit_finished=None
  while self.clock()<close_at:
   if last_result is not None and close_at-self.clock()<=closure_reserve:break
   cut_started=self.clock()
   self.capacity();sequence=self.next_sequence(index)
   pressure=self.processes.call(['docker','exec',CONTAINER,'cat','/sys/fs/cgroup/cpu.stat','/sys/fs/cgroup/cpu.pressure','/sys/fs/cgroup/memory.current','/sys/fs/cgroup/memory.events','/proc/pressure/io'],seconds=min(10,max(.001,deadline-self.clock())),limit=65536)
   self.retain('pressure-'+str(index)+'-'+str(sequence)+'.txt',pressure)
   snapshot=self.snapshot(index,sequence)
   try:
    result=self.native(index,snapshot,sequence,deadline)
    last_result=result;last_audit_finished=self.clock()
    if DIFFERENT_DEPTH:
     # A full live cut can exceed the polling interval. Budget the latest
     # complete cut plus half its duration for jitter. This never advances
     # the deadline, replaces an incomplete audit or catches a refusal.
     closure_reserve=max(minimum_reserve,1.5*(last_audit_finished-cut_started))
    if result['pass']:
     return dict(result,collectionComplete=True,observerBudgetExhausted=False,originalDeadline=deadline,collectionFinishedAt=self.clock(),lastAuditFinishedAt=last_audit_finished)
   except TransientCapture:
    # The exact raw archive and both catalogs remain retained, but this
    # concurrent-write sample confers no acceptance. Retry only within the
    # same original deadline; malformed/truncated/unsafe captures still abort.
    pass
   except PendingEvidence:
    # An initial missing native intent is not an audit result. Every raw API
    # observation remains retained; no completed archive/audit is invented.
    if last_result is not None:raise Failure('previously complete native evidence became unavailable')
   time.sleep(min(20,max(0,close_at-self.clock()-(closure_reserve if last_result is not None else 0))))
  if last_result is None:raise Failure('original observer ended without a complete native audit')
  self.store.check_time()
  result=dict(last_result,collectionComplete=True,observerBudgetExhausted=False,originalDeadline=deadline,collectionFinishedAt=self.clock(),lastAuditFinishedAt=last_audit_finished,closureReserveSeconds=closure_reserve)
  self.retain('window-closed-'+str(index)+'.json',raw(result))
  # Write while reserved time remains, then spend the same original work
  # budget without further disk writes. Never advertise exhaustion early.
  time.sleep(max(0,close_at-self.clock()));self.store.check_time()
  return dict(result,observerBudgetExhausted=True,observerFinishedAt=self.clock())

def main(argv=None):
 parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('mode',nargs='?',choices=['plan','validate','execute'],default='plan')
 parser.add_argument('--authorization');parser.add_argument('--qualification');parser.add_argument('--audit');parser.add_argument('--root')
 args=parser.parse_args(argv)
 value=plan()
 if args.mode=='execute':
  if not all([args.authorization,args.qualification,args.audit,args.root]):raise Failure('execution requires exact reviewed authorization, qualification, audit and private root')
  authorization=json.loads(pathlib.Path(args.authorization).read_text());qualification=json.loads(pathlib.Path(args.qualification).read_text());audit=pathlib.Path(args.audit)
  expected=dict(approved=True,packageHashes=package_hashes(),auditSHA256=sha(audit.read_bytes()),nodeUID=NODE_UID,containerID=CONTAINER,memoryBytes=MEMORY,namespaces=list(NAMESPACES),windowsSeconds=[2400,2400],cpu=[2,4,2],sharedNodeAllWorkloads=True)
  if authorization!=expected:raise Failure('authorization does not bind exact package and shared quota scope')
  if qualification.get('packageHashes')!=package_hashes() or qualification.get('auditSHA256')!=expected['auditSHA256'] or qualification.get('fullNativePositive') is not True or qualification.get('materialNegatives') is not True or qualification.get('runtimeBackendOffline') is not True:raise Failure('complete current offline qualification missing')
  root=pathlib.Path(args.root)
  if root.exists():raise Failure('execution root must be fresh')
  root.mkdir(mode=0o700,parents=False);backend=KubernetesBackend(root,audit)
  def interrupt(*unused):raise KeyboardInterrupt()
  old=signal.signal(signal.SIGTERM,interrupt)
  try:result=Experiment(backend).run()
  finally:signal.signal(signal.SIGTERM,old)
  # Receipt writing remains guarded even when shared free space is exhausted;
  # caller retains this bounded terminal output if the final disk write refuses.
  try:backend.retain('terminal-result.json',raw(result));backend.retain('processes.json',raw(backend.processes.receipts))
  except Refusal:result['finalReceiptPersisted']=False
  print(json.dumps(result,sort_keys=True));return 0 if result['state']=='PASS' else 1
 if args.mode=='validate':
  assert len(PINS)==7 and all(len(v)==64 for v in PINS.values())
  original=json.loads((HERE/'testdata/current-project-spec.json').read_text())
  for i in range(2):
   restored=copy.deepcopy(project(i)['spec']);restored['targetRepo']=original['targetRepo'];restored['git']['repoURL']=original['git']['repoURL'];assert restored==original
  value={k:v for k,v in value.items() if k not in ['resources','admissions']};value['validation']='PASS';value['executionReady']=False
 print(json.dumps(value,sort_keys=True));return 0
if __name__=='__main__':raise SystemExit(main())
