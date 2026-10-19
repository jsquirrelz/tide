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
 def preflight(self):self.action('preflight')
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
