"""Offline protocol/process controls; no Kubernetes, Docker or credentials."""
import importlib.util,io,json,os,pathlib,sys,tempfile,time,unittest
import run
from phase_evidence import Store,Refusal
from test_phase_evidence import archive,metadata

class Fake:
 def __init__(self,fault=None):self.events=[];self.now=100.;self.cpu=2;self.fault=fault;self.admits=[]
 def clock(self):return self.now
 def action(self,name,*args):
  self.events.append((name,*args))
  if self.fault==name:raise run.Failure(name)
 def verify(self,cpu):self.action('verify',cpu);assert cpu==self.cpu
 def verify_identity(self):self.action('identity')
 def capacity(self):self.action('capacity')
 def preflight(self):self.verify(2);self.capacity();self.action('preflight')
 def window(self,i,deadline):self.admit(i);return self.observe(i,deadline)
 def rollback(self,seconds):self.verify_identity();self.quota(2);self.verify(2)
 def quota(self,cpu):self.action('quota',cpu);self.cpu=cpu
 def quiet(self,ns,seconds):self.action('quiet',ns,seconds);return self.fault!='active'
 def setup(self,i,seconds):self.action('setup',i,seconds)
 def admit(self,i):self.action('admit',i);self.admits.append(i)
 def observe(self,i,deadline):
  self.action('observe',i,deadline);self.now=deadline+(1 if self.fault=='late' else -1)
  return {'pass':self.fault!='audit','deadline':deadline}
class RuntimeTests(unittest.TestCase):
 def test_complete_serial_protocol_and_rollback(self):
  f=Fake();r=run.Experiment(f).run();self.assertEqual(r['state'],'PASS');self.assertEqual(f.admits,[0,1]);self.assertEqual(f.cpu,2);self.assertEqual([e[1] for e in f.events if e[0]=='quota'],[4,2])
 def test_failures_never_re_admit_or_extend(self):
  for fault in ['preflight','setup','admit','observe','active','late','audit']:
   with self.subTest(fault=fault):
    f=Fake(fault);r=run.Experiment(f).run();self.assertEqual(r['state'],'FAIL');self.assertEqual(f.cpu,2);self.assertLessEqual(f.admits.count(0),1);self.assertEqual(f.admits.count(1),0)
 def test_rollback_failure_is_failure(self):
  f=Fake('identity');r=run.Experiment(f).run();self.assertEqual(r['state'],'FAIL');self.assertEqual(r['rollback'],'FAILED')
 def test_plan_is_inert_and_workload_diff_is_exact(self):
  p=run.plan();self.assertEqual(p['mode'],'INERT');self.assertEqual(len(p['images']),7);self.assertEqual(p['windowsSeconds'],[2400,2400]);a=run.project(0)['spec'];b=run.project(1)['spec'];a['targetRepo']=b['targetRepo'];a['git']['repoURL']=b['git']['repoURL'];self.assertEqual(a,b)
 def test_actual_pipe_exact_bytes_and_wait(self):
  with tempfile.TemporaryDirectory() as d:
   raw=archive();path=pathlib.Path(d)/'input';path.write_bytes(raw);storepath=pathlib.Path(d)/'store';storepath.mkdir(mode=0o700);store=Store(storepath);process=run.Processes()
   m=process.archive([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(path)],store,metadata(),2)
   out=io.BytesIO();store.reconstruct(m,out);self.assertEqual(out.getvalue(),raw);self.assertEqual(process.receipts[-1]['actualWaitExit'],0)
 def test_actual_stalled_pipe_terminated_and_waited(self):
  with tempfile.TemporaryDirectory() as d:
   process=run.Processes();store=Store(d)
   with self.assertRaises(Refusal):process.archive([sys.executable,'-c','import time;time.sleep(10)'],store,metadata(),.05)
   self.assertIsNotNone(process.receipts[-1]['actualWaitExit']);self.assertFalse(list(store.manifests.iterdir()))
 def test_actual_output_bound_and_nonzero_retained(self):
  process=run.Processes()
  for args in [[sys.executable,'-c','print("x"*1024)'],[sys.executable,'-c','raise SystemExit(7)']]:
   with self.assertRaises(run.Failure):process.call(args,seconds=2,limit=10)
  self.assertEqual(len(process.receipts),2);self.assertEqual(process.receipts[-1]['actualWaitExit'],7)

class AdditionalProcessControls(unittest.TestCase):
 def test_blocked_stdin_is_finite_and_waited(self):
  p=run.Processes();start=time.monotonic()
  with self.assertRaises(run.Failure):p.call([sys.executable,'-c','import time;time.sleep(10)'],seconds=.08,input_bytes=b'x'*1048576)
  self.assertLess(time.monotonic()-start,1);self.assertIsNotNone(p.receipts[-1]['actualWaitExit'])
 def test_guarded_spool_and_receiver_whole_byte_identity(self):
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);source=root/'source';source.write_bytes(archive());store=Store(root);p=run.Processes();out=root/'spool'
   identity=p.spool([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(source)],store,out,seconds=2)
   fd=os.open(out,os.O_RDONLY)
   try:m=store.receive_fd(fd,metadata(),seconds=2)
   finally:os.close(fd)
   self.assertEqual(identity['sha256'],m['archiveSHA256']);self.assertEqual(identity['bytes'],m['archiveBytes']);self.assertEqual(p.receipts[-1]['actualWaitExit'],0)
 def test_spool_growth_refuses_before_excess_write(self):
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);store=Store(root);p=run.Processes();out=root/'spool'
   with self.assertRaises(Refusal):p.spool([sys.executable,'-c','import sys;sys.stdout.buffer.write(b"x"*100000)'],store,out,seconds=2,limit=1024)
   self.assertLessEqual(out.stat().st_size,1024);self.assertIsNotNone(p.receipts[-1]['actualWaitExit'])
 def test_unapproved_execute_is_inert(self):
  with self.assertRaises(run.Failure):run.main(['execute'])
 def test_complete_resource_identities_and_no_secret_payloads(self):
  for i in range(2):
   values=run.resources(i);self.assertTrue(all(v.get('metadata',{}).get('namespace')==run.NAMESPACES[i] for v in values[1:]));self.assertFalse(any(v['kind']=='Secret' for v in values));deploys=[v for v in values if v['kind']=='Deployment'];self.assertEqual({v['metadata']['name'] for v in deploys},{'repo','inference','manager','dashboard'})
   manager=next(v for v in deploys if v['metadata']['name']=='manager');container=manager['spec']['template']['spec']['containers'][0];self.assertIn('--budget-reserve-per-dispatch-cents=10',container['args']);self.assertIn('--webhook-cert-path=/webhook',container['args'])

class ProducerOwnershipRegressions(unittest.TestCase):
 def setUp(self):
  from unittest.mock import patch
  self.children=[];original=run.subprocess.Popen
  def spawn(*a,**kw):
   p=original(*a,**kw);self.children.append(p);return p
  self.patch=patch.object(run.subprocess,'Popen',spawn);self.patch.start();self.addCleanup(self.patch.stop);self.addCleanup(self.cleanup_children)
 def cleanup_children(self):
  for p in self.children:
   if p.poll() is None:p.kill()
   p.wait(timeout=1)
   if p.stdout:p.stdout.close()
 def test_initial_guard_refusal_retires_and_waits_producer(self):
  class Refusing:
   def guard(self,n):raise Refusal('synthetic initial refusal')
  p=run.Processes()
  with tempfile.TemporaryDirectory() as d:
   with self.assertRaises(Refusal):p.spool([sys.executable,'-c','import time;time.sleep(10)'],Refusing(),pathlib.Path(d)/'out',seconds=.3)
  self.assertEqual(len(p.receipts),1);self.assertIsNotNone(p.receipts[0]['actualWaitExit'])
 def test_initial_guard_interrupt_retires_and_waits_producer(self):
  class Interrupting:
   def guard(self,n):raise KeyboardInterrupt()
  p=run.Processes()
  with tempfile.TemporaryDirectory() as d:
   with self.assertRaises(KeyboardInterrupt):p.spool([sys.executable,'-c','import time;time.sleep(10)'],Interrupting(),pathlib.Path(d)/'out',seconds=.3)
  self.assertEqual(len(p.receipts),1);self.assertIsNotNone(p.receipts[0]['actualWaitExit'])
 def test_absolute_deadline_is_shared_and_never_renewed(self):
  p=run.Processes();start=time.monotonic()
  with p.scope(start+.6):
   p.call([sys.executable,'-c','import time;time.sleep(.08)'],seconds=30)
   with self.assertRaises(run.Failure):p.call([sys.executable,'-c','import time;time.sleep(10)'],seconds=30)
  self.assertLess(time.monotonic()-start,.8);self.assertTrue(all(x['actualWaitExit'] is not None for x in p.receipts))

class ConcreteBackendIntegration(unittest.TestCase):
 """Real collector/parser/receiver/native CLI; transport alone is synthetic."""
 def test_actual_setup_render_and_deadline_propagation(self):
  class Transport(run.Processes):
   def __init__(self):super().__init__();self.created=[];self.bounds=[]
   def call(self,args,seconds=30,input_bytes=None,**kw):
    self.check();self.bounds.append(self.deadline)
    if 'create' in args:self.created.append(json.loads(input_bytes));return b'{}'
    if 'get' in args:return run.raw(dict(metadata=dict(uid='synthetic-fresh-namespace-uid')))
    return b''
  class Backend(run.KubernetesBackend):
   def capacity(self):self.processes.check()
   def secrets(self,index,deadline):self.asserted_secret_deadline=deadline;return b'SYNTHETIC_PUBLIC_CA'
  with tempfile.TemporaryDirectory() as d:
   transport=Transport();b=Backend(d,__file__,transport);b.setup(0,300)
   self.assertEqual(len(set(transport.bounds)),1);self.assertIsNotNone(transport.bounds[0]);self.assertEqual(transport.bounds[0],b.asserted_secret_deadline)
   hooks=[v for v in transport.created if v['kind'].endswith('WebhookConfiguration')];self.assertEqual(len(hooks),2)
   for configuration in hooks:
    for h in configuration['webhooks']:
     self.assertEqual(h['namespaceSelector']['matchLabels'],{'kubernetes.io/metadata.name':run.NAMESPACES[0]});self.assertEqual(h['clientConfig']['service']['name'],'manager-webhook')
   ns=transport.created[0];self.assertEqual(ns['metadata']['labels']['webhooks'],'enabled')
   svc=next(v for v in transport.created if v['kind']=='Service' and v['metadata']['name']=='manager-webhook');self.assertEqual(svc['spec']['ports'],[dict(port=443,targetPort=9443)])
 def test_webhook_matching_fails_closed(self):
  labels=run.resources(0)[0]['metadata']['labels']
  self.assertTrue(run.selector_matches({},labels));self.assertTrue(run.selector_matches({'matchLabels':{'webhooks':'enabled'}},labels));self.assertFalse(run.selector_matches({'matchLabels':{'kubernetes.io/metadata.name':'retained'}},labels))
  self.assertFalse(run.selector_matches({'matchExpressions':[dict(key='webhooks',operator='NotIn',values=['enabled'])]},labels))
  with self.assertRaises(run.Failure):run.selector_matches({'matchExpressions':[dict(key='x',operator='Unknown')]},labels)
 def test_snapshot_refuses_distinct_cuts_and_retains_prior_observations(self):
  class Transport(run.Processes):
   def __init__(self):super().__init__();self.mismatch=True;self.second=False
   def call(self,args,**kw):
    rv='42';cuts=[dict(resource=k,version='43' if self.mismatch and k=='tasks' else rv,requestedVersion='' if k=='projects' else rv) for k in ['projects','stages','tasks','jobs','pods']]
    return run.raw(dict(project=dict(metadata=dict(name=run.PROJECTS[0],namespace=run.NAMESPACES[0],uid='project')),stages=[],tasks=[],jobs=[] if self.second else [dict(metadata=dict(uid='original-job',name='job',namespace=run.NAMESPACES[0]))],pods=[],listVersion=rv,cuts=cuts))
  with tempfile.TemporaryDirectory() as d:
   t=Transport();b=run.KubernetesBackend(d,__file__,t)
   with b.bound(b.clock()+10):
    with self.assertRaises(run.Failure):b.snapshot(0,1)
    self.assertFalse(list(pathlib.Path(d).glob('snapshot-*')))
    t.mismatch=False;b.snapshot(0,1);t.second=True;s2=b.snapshot(0,2)
    self.assertEqual(s2['jobs'][0]['metadata']['uid'],'original-job');self.assertEqual(json.loads((pathlib.Path(d)/'snapshot-0-2.json').read_text())['jobs'],[])
    self.assertIn('original-job',json.loads((pathlib.Path(d)/'history-0-2.json').read_text())['jobs'])
 @unittest.skipUnless(os.environ.get('TIDE_TEST_AUDIT'),'requires explicitly built current-tree audit')
 def test_full_native_pipe_collector_and_audit_positive_then_stale_ref_negative(self):
  import copy,gzip,tarfile
  from unittest.mock import patch
  fixture=pathlib.Path(__file__).resolve().parents[2]/'test/qualification/stagecpu/testdata/full-positive'
  original=json.loads((fixture/'snapshot.json').read_text());namespace=original['project']['metadata']['namespace'];project=original['project']['metadata']['name']
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);source=root/'source';source.mkdir(mode=0o700)
   with tarfile.open(fixture/'repo.tar.gz') as archive:archive.extractall(source,filter='data')
   tarpath=root/'source.tar';tarpath.write_bytes(gzip.decompress((fixture/'repo.tar.gz').read_bytes()))
   class Transport(run.Processes):
    def __init__(self):super().__init__();self.stale=False
    def call(self,args,**kw):
     if '--capture' in args:
      v=copy.deepcopy(original);rv='900';v['cuts']=[dict(resource=k,version=rv,requestedVersion='' if k=='projects' else rv,serverDate='Mon, 19 Oct 2026 12:00:00 GMT',projectionSHA256='synthetic') for k in ['projects','stages','tasks','jobs','pods']];v['listVersion']=rv
      payload=root/'capture.json';payload.write_bytes(run.raw(v))
      return super().call([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(payload)],**kw)
     if args[0]=='kubectl':return super().call(['git','--git-dir='+str(source/'repo.git'),'for-each-ref','--format=%(refname) %(objectname)'],**kw)
     result=super().call(args,**kw)
     if self.stale and args[0]=='git' and ':task-input.json' in args[-1]:
      value=json.loads(result)
      if value.get('prerequisites'):value['prerequisites'][0]['acceptance']['commit']='a'*40
      return run.raw(value)
     return result
    def spool(self,args,store,path,*a,**kw):return super().spool([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(tarpath)],store,path,*a,**kw)
   receiving=root/'receiving';receiving.mkdir(mode=0o700);transport=Transport();b=run.KubernetesBackend(receiving,os.environ['TIDE_TEST_AUDIT'],transport)
   with patch.object(run,'NAMESPACES',(namespace,namespace)),patch.object(run,'PROJECTS',(project,project)),b.bound(b.clock()+180):
    snapshot=b.snapshot(0,1);result=b.native(0,snapshot,1,b.clock()+100)
    self.assertTrue(result['pass'],result);self.assertEqual(result['roleCounts'],dict(planner=4,executor=3,taskcheck=3,outcome=4));self.assertEqual((result['costCents'],result['tokens']),(152,28));self.assertFalse(result['publicationWallClockAvailable'])
    transport.stale=True;snapshot=b.snapshot(0,2);negative=b.native(0,snapshot,2,b.clock()+90);self.assertFalse(negative['pass']);self.assertFalse(negative['temporal'])
   self.assertTrue(all(r['actualWaitExit'] is not None for r in transport.receipts));self.assertGreater(len(transport.receipts),30)
   manifest_paths=list((receiving/'manifests').iterdir());self.assertEqual(len(manifest_paths),2)
   byteproof=[]
   for path in manifest_paths:
    manifest=json.loads(path.read_text());sequence=manifest['phase']['snapshotSequence'];self.assertEqual(manifest['phase']['apiSnapshotSHA256'],run.sha((receiving/('phase-snapshot-0-'+str(sequence)+'.json')).read_bytes()));self.assertEqual(manifest['phase']['referenceBeforeSHA256'],run.sha((receiving/('reference-before-0-'+str(sequence)+'.txt')).read_bytes()));self.assertEqual(manifest['phase']['referenceAfterSHA256'],run.sha((receiving/('reference-after-0-'+str(sequence)+'.txt')).read_bytes()));out=io.BytesIO();b.store.reconstruct(manifest,out);self.assertEqual(out.getvalue(),tarpath.read_bytes());byteproof.append(dict(phaseID=manifest['phaseID'],manifestSHA256=run.sha(path.read_bytes()),archiveSHA256=manifest['archiveSHA256'],archiveBytes=manifest['archiveBytes'],members=len(manifest['members']),reconstructedByteEquality=True))
   proof=dict(positive=result,staleAcceptanceNegative=negative,archiveProofs=byteproof,processes=transport.receipts,auditSHA256=run.sha(pathlib.Path(os.environ['TIDE_TEST_AUDIT']).read_bytes()),snapshotSHA256=run.sha((fixture/'snapshot.json').read_bytes()),fixtureSHA256=run.sha((fixture/'repo.tar.gz').read_bytes()),transport='synthetic; real bounded local producers, Git, receiver, role parsing, serialization, ordinary CLI')
   if os.environ.get('TIDE_TEST_PROOF'):
    destination=pathlib.Path(os.environ['TIDE_TEST_PROOF']);destination.write_bytes(run.raw(proof));destination.chmod(0o600)

class AbsoluteBackendBounds(unittest.TestCase):
 def test_all_constituents_share_one_deadline(self):
  class Transport(run.Processes):
   def __init__(self):super().__init__();self.now=time.monotonic();self.bounds=[];self.actions=[]
   def clock(self):return self.now
   def call(self,args,**kw):
    self.check();self.bounds.append(self.deadline);self.actions.append(args)
    self.now+=20
    if 'inspect' in args and '{{json .HostConfig}}' in args:return run.raw(dict(Memory=run.MEMORY,NanoCpus=2*10**9))
    if 'inspect' in args:return (run.CONTAINER+' true false '+run.STARTED_AT).encode()
    if 'node' in args:return run.raw(dict(metadata=dict(uid=run.NODE_UID)))
    return run.raw(dict(items=[]))
  for operation in ['rollback','quiet']:
   with self.subTest(operation=operation),tempfile.TemporaryDirectory() as d:
    t=Transport();b=run.KubernetesBackend(d,__file__,t);start=t.now
    with self.assertRaises(run.Failure):
     if operation=='rollback':b.rollback(60)
     else:b.quiet(run.NAMESPACES[0],60)
    self.assertEqual(t.now-start,60);self.assertEqual(len(set(t.bounds)),1);self.assertFalse(any('update' in a for a in t.actions))
 def test_container_restart_cannot_match_reviewed_identity(self):
  class Transport(run.Processes):
   def call(self,args,**kw):
    if 'node' in args:return run.raw(dict(metadata=dict(uid=run.NODE_UID)))
    if '{{json .HostConfig}}' in args:return run.raw(dict(Memory=run.MEMORY,NanoCpus=2*10**9))
    return (run.CONTAINER+' true false DIFFERENT_STARTED_AT').encode()
  with tempfile.TemporaryDirectory() as d:
   b=run.KubernetesBackend(d,__file__,Transport())
   with b.bound(b.clock()+10),self.assertRaises(run.Failure):b.verify_identity()

class LiveProducerInterruptControl(unittest.TestCase):
 def test_interrupt_during_blocked_producer_actually_waits(self):
  import signal,threading
  with tempfile.TemporaryDirectory() as d:
   process=run.Processes();store=Store(d);timer=threading.Timer(.15,lambda:os.kill(os.getpid(),signal.SIGINT))
   timer.start()
   try:
    with self.assertRaises(KeyboardInterrupt):process.spool([sys.executable,'-c','import time;time.sleep(10)'],store,pathlib.Path(d)/'raw',seconds=.8)
   finally:timer.cancel();timer.join(timeout=1)
   self.assertEqual(len(process.receipts),1);self.assertIsNotNone(process.receipts[0]['actualWaitExit']);self.assertEqual(process.receipts[0]['waitState'],'observed');self.assertFalse(list(store.manifests.iterdir()))
