"""Offline protocol/process controls; no Kubernetes, Docker or credentials."""
import importlib.util,io,json,os,pathlib,sys,tempfile,time,unittest
import run
from phase_evidence import Store,Refusal
from test_phase_evidence import archive,metadata

# A real-process budget that keeps Processes.limits' full 0.5 s closure reserve, as production budgets do.
# Spawning alone took up to 0.6 s and reaping a killed child up to 0.36 s on a loaded host, so a
# sub-second budget leaves closure a few milliseconds and reports a correctly killed child UNKNOWN.
CLOSURE_BUDGET=2
# A child that finishes its work never reaches this budget, however loaded the host: only its own exit ends the call.
COMPLETION_BUDGET=30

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
  return {'pass':self.fault!='audit' or i==1,'originalDeadline':deadline,'collectionComplete':True,'observerBudgetExhausted':self.fault=='audit' and i==0}
class RuntimeTests(unittest.TestCase):
 def test_native_job_service_accounts_exist_without_api_bindings(self):
  for index in [0,1]:
   with self.subTest(index=index):
    values=run.resources(index);required={'tide-subagent','tide-push'}
    self.assertTrue(required<={v['metadata']['name'] for v in values if v['kind']=='ServiceAccount'})
    subjects={s['name'] for v in values if v['kind']=='RoleBinding' for s in v.get('subjects',[]) if s['kind']=='ServiceAccount'}
    self.assertFalse(required&subjects,'native Job identities must retain zero API verbs')
 def test_initial_native_materialization_waits_before_git_probe(self):
  for stages in [None,[dict(spec=dict(parentRef=dict(kind='Project')),status={})]]:
   with self.subTest(stages=stages):
    backend=object.__new__(run.KubernetesBackend)
    def unexpected(*args,**kwargs):self.fail('initial pending evidence probed a missing Git repository')
    backend.kubectl=unexpected
    snapshot=dict(project=dict(metadata=dict(uid='project-uid')),stages=stages)
    with self.assertRaises(run.PendingEvidence):backend.native(0,snapshot,1,time.monotonic()+10)
 def test_generated_manager_registry_is_operator_input_without_digest(self):
  for index,namespace in enumerate(run.NAMESPACES):
   with self.subTest(namespace=namespace):
    manager=next(v for v in run.resources(index) if v['kind']=='Deployment' and v['metadata']['name']=='manager')
    env=manager['spec']['template']['spec']['containers'][0]['env']
    registry=json.loads(next(v['value'] for v in env if v['name']=='TIDE_INFERENCE_ENDPOINTS'))
    self.assertEqual(len(registry),1)
    profile=registry[0]
    # ParseInferenceEndpoints rejects pre-digested operator input, then uses WithDigest.
    self.assertNotIn('digest',profile)
    canonical=run.endpoint(namespace)
    self.assertEqual(profile,{k:v for k,v in canonical.items() if k!='digest'})
    self.assertEqual(canonical['digest'],run.sha(json.dumps(profile,separators=(',',':'),ensure_ascii=False).encode()))
 def test_complete_serial_protocol_and_rollback(self):
  f=Fake();r=run.Experiment(f).run();self.assertEqual(r['state'],'PASS');self.assertEqual(f.admits,[0,1]);self.assertEqual(f.cpu,2);self.assertEqual([e[1] for e in f.events if e[0]=='quota'],[4,2])
 def test_failures_never_re_admit_or_extend(self):
  for fault in ['preflight','setup','admit','observe','active','late']:
   with self.subTest(fault=fault):
    f=Fake(fault);r=run.Experiment(f).run();self.assertEqual(r['state'],'FAIL');self.assertEqual(f.cpu,2);self.assertLessEqual(f.admits.count(0),1);self.assertEqual(f.admits.count(1),0)
 def test_complete_failed_baseline_quiet_then_fresh_comparison_preserves_fail(self):
  f=Fake('audit');r=run.Experiment(f).run()
  self.assertEqual(r['state'],'FAIL');self.assertEqual(f.admits,[0,1]);self.assertEqual([e[1] for e in f.events if e[0]=='quota'],[4,2]);self.assertEqual(len(r['windows']),2);self.assertEqual([w['pass'] for w in r['windows']],[False,True]);self.assertEqual(f.cpu,2)
 def test_failed_baseline_incomplete_or_early_never_changes_quota(self):
  for field in ['collectionComplete','observerBudgetExhausted']:
   class Incomplete(Fake):
    def observe(self,i,deadline):
     value=super().observe(i,deadline);value[field]=False;return value
   f=Incomplete('audit');r=run.Experiment(f).run();self.assertEqual(r['state'],'FAIL');self.assertEqual(f.admits,[0]);self.assertEqual([e[1] for e in f.events if e[0]=='quota'],[2])
 def test_complete_failed_baseline_active_never_changes_quota(self):
  class Active(Fake):
   def quiet(self,*a):super().quiet(*a);return False
  f=Active('audit');r=run.Experiment(f).run();self.assertEqual(f.admits,[0]);self.assertEqual([e[1] for e in f.events if e[0]=='quota'],[2]);self.assertFalse(r['windows'][0]['pass'])
 def test_rollback_failure_is_failure(self):
  f=Fake('identity');r=run.Experiment(f).run();self.assertEqual(r['state'],'FAIL');self.assertEqual(r['rollback'],'FAILED')
 def test_pins_name_only_shipped_images(self):
  spec=importlib.util.spec_from_file_location('ship',pathlib.Path(__file__).resolve().parents[2]/'hack/qualification/ship.py');ship=importlib.util.module_from_spec(spec);spec.loader.exec_module(ship)
  self.assertEqual(set(run.PINS),{role for role,*_ in ship.ROLES}-{'stub'})
  self.assertNotIn('TIDE_REPORTER_IMAGE',json.dumps(run.resources(0)))
 def test_plan_is_inert_and_workload_diff_is_exact(self):
  p=run.plan();self.assertEqual(p['mode'],'INERT');self.assertEqual(len(p['images']),6);self.assertEqual(p['windowsSeconds'],[2400,2400]);a=run.project(0)['spec'];b=run.project(1)['spec'];a['targetRepo']=b['targetRepo'];a['git']['repoURL']=b['git']['repoURL'];self.assertEqual(a,b)
 def test_actual_pipe_exact_bytes_and_wait(self):
  with tempfile.TemporaryDirectory() as d:
   raw=archive();path=pathlib.Path(d)/'input';path.write_bytes(raw);storepath=pathlib.Path(d)/'store';storepath.mkdir(mode=0o700);store=Store(storepath);process=run.Processes()
   m=process.archive([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(path)],store,metadata(),COMPLETION_BUDGET)
   out=io.BytesIO();store.reconstruct(m,out);self.assertEqual(out.getvalue(),raw);self.assertEqual(process.receipts[-1]['actualWaitExit'],0)
 def test_actual_stalled_pipe_terminated_and_waited(self):
  with tempfile.TemporaryDirectory() as d:
   process=run.Processes();store=Store(d)
   with self.assertRaises(Refusal):process.archive([sys.executable,'-c','import time;time.sleep(10)'],store,metadata(),CLOSURE_BUDGET)
   self.assertIsNotNone(process.receipts[-1]['actualWaitExit']);self.assertFalse(list(store.manifests.iterdir()))
 def test_actual_output_bound_and_nonzero_retained(self):
  process=run.Processes()
  for args in [[sys.executable,'-c','print("x"*1024)'],[sys.executable,'-c','raise SystemExit(7)']]:
   with self.assertRaises(run.Failure):process.call(args,seconds=COMPLETION_BUDGET,limit=10)
  self.assertEqual(len(process.receipts),2);self.assertEqual(process.receipts[-1]['actualWaitExit'],7)

class AdditionalProcessControls(unittest.TestCase):
 def test_blocked_stdin_is_finite_and_waited(self):
  p=run.Processes();start=time.monotonic()
  with self.assertRaises(run.Failure):p.call([sys.executable,'-c','import time;time.sleep(10)'],seconds=CLOSURE_BUDGET,input_bytes=b'x'*1048576)
  self.assertLess(time.monotonic()-start,CLOSURE_BUDGET+1);self.assertIsNotNone(p.receipts[-1]['actualWaitExit'])
 def test_guarded_spool_and_receiver_whole_byte_identity(self):
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);source=root/'source';source.write_bytes(archive());store=Store(root);p=run.Processes();out=root/'spool'
   identity=p.spool([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(source)],store,out,seconds=COMPLETION_BUDGET)
   fd=os.open(out,os.O_RDONLY)
   try:m=store.receive_fd(fd,metadata(),seconds=COMPLETION_BUDGET)
   finally:os.close(fd)
   self.assertEqual(identity['sha256'],m['archiveSHA256']);self.assertEqual(identity['bytes'],m['archiveBytes']);self.assertEqual(p.receipts[-1]['actualWaitExit'],0)
 def test_lost_producer_exit_retries_without_accepting_the_archive(self):
  script='import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read());sys.stdout.flush();sys.exit(1)'
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);source=root/'source';source.write_bytes(archive());store=Store(root);p=run.Processes();out=root/'spool'
   with self.assertRaises(run.TransientCapture):p.spool([sys.executable,'-c',script,str(source)],store,out,seconds=COMPLETION_BUDGET)
   self.assertEqual(out.read_bytes(),source.read_bytes());self.assertEqual(p.receipts[-1]['state'],'FAIL')
   with self.assertRaises(run.Failure) as stalled:p.spool([sys.executable,'-c','import time;time.sleep(10)'],store,root/'stalled',seconds=.5)
   self.assertNotIsInstance(stalled.exception,run.TransientCapture)
 def test_spool_growth_refuses_before_excess_write(self):
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);store=Store(root);p=run.Processes();out=root/'spool'
   with self.assertRaises(Refusal):p.spool([sys.executable,'-c','import sys;sys.stdout.buffer.write(b"x"*100000)'],store,out,seconds=COMPLETION_BUDGET,limit=1024)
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
   with self.assertRaises(Refusal):p.spool([sys.executable,'-c','import time;time.sleep(10)'],Refusing(),pathlib.Path(d)/'out',seconds=CLOSURE_BUDGET)
  self.assertEqual(len(p.receipts),1);self.assertIsNotNone(p.receipts[0]['actualWaitExit'])
 def test_initial_guard_interrupt_retires_and_waits_producer(self):
  class Interrupting:
   def guard(self,n):raise KeyboardInterrupt()
  p=run.Processes()
  with tempfile.TemporaryDirectory() as d:
   with self.assertRaises(KeyboardInterrupt):p.spool([sys.executable,'-c','import time;time.sleep(10)'],Interrupting(),pathlib.Path(d)/'out',seconds=CLOSURE_BUDGET)
  self.assertEqual(len(p.receipts),1);self.assertIsNotNone(p.receipts[0]['actualWaitExit'])
 def test_absolute_deadline_is_shared_and_never_renewed(self):
  p=run.Processes();start=time.monotonic()
  with p.scope(start+CLOSURE_BUDGET):
   p.call([sys.executable,'-c','import time;time.sleep(.08)'],seconds=30)
   with self.assertRaises(run.Failure):p.call([sys.executable,'-c','import time;time.sleep(10)'],seconds=30)
  self.assertLess(time.monotonic()-start,CLOSURE_BUDGET+1);self.assertTrue(all(x['actualWaitExit'] is not None for x in p.receipts))
 def test_a_failure_names_the_bounded_tail_of_its_stderr(self):
  # sweep-4fb644c0 a07-merge kept only 'tide apply: direct process nonzero exit'; the cause was on stderr.
  p=run.Processes();noise='import sys;sys.stderr.write("w"*200000+"\\nError: failing closed: connect: connection refused\\n");sys.stderr.flush();'
  for args,seconds,expected in [([sys.executable,'-c',noise+'raise SystemExit(1)'],5,'nonzero exit'),([sys.executable,'-c',noise+'import time;time.sleep(10)'],1,'work deadline')]:
   with self.subTest(expected=expected),self.assertRaises(run.Failure) as caught:p.call(args,seconds=seconds)
   self.assertRegex(str(caught.exception),expected+': w* ?Error: failing closed: connect: connection refused$');self.assertLessEqual(len(str(caught.exception)),run.STDERR_MESSAGE+40)
  self.assertEqual(p.call([sys.executable,'-c','import sys;sys.stderr.write("e"*200000);print("out")']),b'out\n')
 def test_a_json_reader_names_exit_and_stderr_when_stdout_is_not_json(self):
  # ship-c885b618: the audit refused a stale snapshot on stderr and exit 2; the run kept only a bare JSONDecodeError.
  p=run.Processes();refuse='import sys;sys.stderr.write("invalid bounded typed snapshot\\n");raise SystemExit(2)'
  with self.assertRaises(run.Failure) as caught:p.call([sys.executable,'-c',refuse],allow_nonzero=True,json_output=True)
  self.assertEqual(str(caught.exception),'direct process output is not JSON (exit 2): invalid bounded typed snapshot')
  self.assertEqual(p.call([sys.executable,'-c','print(\'{"pass": false}\');raise SystemExit(1)'],allow_nonzero=True,json_output=True),b'{"pass": false}\n')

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
  import contextlib
  proof_destination=pathlib.Path(os.environ['TIDE_TEST_PROOF']) if os.environ.get('TIDE_TEST_PROOF') else None
  directory=contextlib.nullcontext(tempfile.mkdtemp(prefix='finance-backend-retained-',dir=proof_destination.parent)) if proof_destination else tempfile.TemporaryDirectory()
  with directory as d:
   if proof_destination:
    progress=proof_destination.with_suffix('.progress.json');progress.write_bytes(run.raw(dict(retainedArtifactsRoot=d,state='RUNNING')));progress.chmod(0o600)
   root=pathlib.Path(d);source=root/'source';source.mkdir(mode=0o700)
   with tarfile.open(fixture/'repo.tar.gz') as archive:archive.extractall(source,filter='data')
   tarpath=root/'source.tar';tarpath.write_bytes(gzip.decompress((fixture/'repo.tar.gz').read_bytes()));tarpath.chmod(0o600)
   class Transport(run.Processes):
    def __init__(self):super().__init__();self.stale=False
    def call(self,args,**kw):
     if '--capture' in args:
      v=copy.deepcopy(original);rv='900';v['cuts']=[dict(resource=k,version=rv,requestedVersion='' if k=='projects' else rv,serverDate='Mon, 19 Oct 2026 12:00:00 GMT',projectionSHA256='synthetic') for k in ['projects','stages','tasks','jobs','pods']];v['listVersion']=rv
      for kind in ['project','stages','tasks','jobs','pods']:
       objects=[v[kind]] if kind=='project' else v[kind]
       for n,obj in enumerate(objects):obj['metadata']['resourceVersion']=str(100+n)
      payload=root/'capture.json';payload.write_bytes(run.raw(v));payload.chmod(0o600)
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
   timings=[]
   with patch.object(run,'NAMESPACES',(namespace,namespace)),patch.object(run,'PROJECTS',(project,project)):
    with b.bound(b.clock()+180):
     first=b.clock();snapshot=b.snapshot(0,b.next_sequence(0));result=b.native(0,snapshot,1,b.clock()+100);timings.append(dict(phase='positive',seconds=b.clock()-first))
     self.assertTrue(result['pass'],result);self.assertEqual(result['roleCounts'],dict(planner=4,executor=3,taskcheck=3,outcome=4));self.assertEqual((result['costCents'],result['tokens']),(152,28));self.assertFalse(result['publicationWallClockAvailable'])
     self.assertFalse((receiving/'native-0-1').exists(),'audited working copy must retire after exact CAS preservation')
     self.assertFalse((receiving/'raw-capture-0-1.tar').exists(),'duplicate spool must retire after exact CAS preservation')
     transport.stale=True;first=b.clock();snapshot=b.snapshot(0,b.next_sequence(0));negative=b.native(0,snapshot,2,b.clock()+90);timings.append(dict(phase='stale-negative',seconds=b.clock()-first));self.assertFalse(negative['pass']);self.assertFalse(negative['temporal'])
    # Prior raw archives/CAS/manifests remain present. Exercise the actual
    # backend quiet collector with its original60s absolute bound.
    quiet_start=b.clock()
    try:quiet=b.quiet(namespace,60)
    finally:
     quiet_seconds=b.clock()-quiet_start;timings.append(dict(phase='post-window-quiet',seconds=quiet_seconds))
     if proof_destination:
      progress=proof_destination.with_suffix('.progress.json');progress.write_bytes(run.raw(dict(retainedArtifactsRoot=d,phaseTimings=timings,processes=transport.receipts,state='QUIET_FINISHED_OR_FAILED')));progress.chmod(0o600)
    self.assertTrue(quiet);self.assertLessEqual(quiet_seconds,60)
    quiet_proof=json.loads((receiving/'quiet-verified-0.json').read_text());self.assertTrue(quiet_proof['result']['terminalDisposition']);self.assertFalse(quiet_proof['result']['pass'])
   self.assertTrue(all(r['actualWaitExit'] is not None for r in transport.receipts));self.assertGreater(len(transport.receipts),30)
   manifest_paths=list(receiving.glob('archive-*/manifests/*.json'));self.assertEqual(len(manifest_paths),3)
   byteproof=[]
   for path in manifest_paths:
    manifest=json.loads(path.read_text());sequence=manifest['phase']['snapshotSequence'];self.assertEqual(manifest['phase']['apiSnapshotSHA256'],run.sha((receiving/('phase-snapshot-0-'+str(sequence)+'.json')).read_bytes()));self.assertEqual(manifest['phase']['referenceBeforeSHA256'],run.sha((receiving/('reference-before-0-'+str(sequence)+'.txt')).read_bytes()));self.assertEqual(manifest['phase']['referenceAfterSHA256'],run.sha((receiving/('reference-after-0-'+str(sequence)+'.txt')).read_bytes()));out=io.BytesIO();next(store for store in b.archive_stores.values() if store.manifests==path.parent.resolve()).reconstruct(manifest,out);self.assertEqual(out.getvalue(),tarpath.read_bytes());byteproof.append(dict(manifestPath=str(path),phaseID=manifest['phaseID'],manifestSHA256=run.sha(path.read_bytes()),archiveSHA256=manifest['archiveSHA256'],archiveBytes=manifest['archiveBytes'],members=len(manifest['members']),reconstructedByteEquality=True))
   with b.bound(b.clock()+60):
    first_manifest=next(json.loads(v.read_text()) for v in manifest_paths if json.loads(v.read_text())['phase']['snapshotSequence']==1);store=next(v for v in b.archive_stores.values() if (v.manifests/(first_manifest['phaseID']+'.json')).exists());replay_tar=store.root/'replay.tar';store.reconstruct_file(first_manifest,replay_tar);replay=receiving/'replayed-native';b.extract_native(replay_tar,first_manifest,replay)
    replayed=json.loads(transport.call([os.environ['TIDE_TEST_AUDIT'],'--repo',str(replay/'repo.git'),'--snapshot',str(receiving/'audit-input-0-1.json')],seconds=30))
    self.assertEqual(replayed,result,'ordinary CLI replay after retirement must preserve every audit domain and total')
   proof=dict(retainedArtifactsRoot=d,positive=result,staleAcceptanceNegative=negative,postWindowQuiet=quiet_proof,phaseTimings=timings,quietBoundSeconds=60,archiveProofs=byteproof,processes=transport.receipts,auditSHA256=run.sha(pathlib.Path(os.environ['TIDE_TEST_AUDIT']).read_bytes()),snapshotSHA256=run.sha((fixture/'snapshot.json').read_bytes()),fixtureSHA256=run.sha((fixture/'repo.tar.gz').read_bytes()),transport='synthetic; real bounded local producers, Git, receiver, role parsing, serialization, ordinary CLI')
   if os.environ.get('TIDE_TEST_PROOF'):
    destination=pathlib.Path(os.environ['TIDE_TEST_PROOF']);destination.write_bytes(run.raw(proof));destination.chmod(0o600)

class CollectorConcurrencyControls(unittest.TestCase):
 def test_changed_catalog_is_pending_and_preserves_exact_archive(self):
  class Transport(run.Processes):
   def spool(self,args,store,path,*a,**kw):return super().spool([sys.executable,'-c','import sys;sys.stdout.buffer.write(open(sys.argv[1],"rb").read())',str(source)],store,path,*a,**kw)
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);source=root/'source.tar';blob=archive();source.write_bytes(blob);b=run.KubernetesBackend(root,__file__,Transport());refs=iter([b'refs/heads/main '+b'a'*40+b'\n',b'refs/heads/main '+b'b'*40+b'\n']);b.kubectl=lambda *a,**kw:next(refs)
   snapshot=dict(project=dict(metadata=dict(uid='project-uid')),stages=[dict(metadata=dict(uid='stage-uid'),spec=dict(parentRef=dict(kind='Project')),status=dict(plannerExecution=dict(id='execution',jobUID='job-uid')))],roles=[],pods=[])
   with b.bound(b.clock()+10):
    with self.assertRaisesRegex(run.PendingEvidence,'native catalog changed'):b.native(0,snapshot,1,b.clock()+10)
    store=next(iter(b.archive_stores.values()));manifest=json.loads(next(store.manifests.glob('*.json')).read_text());self.assertFalse(manifest['phase']['catalogStableDuringExport']);out=io.BytesIO();store.reconstruct(manifest,out);self.assertEqual(out.getvalue(),blob)
   self.assertFalse(list(root.glob('audit-result-*')));self.assertTrue((root/'raw-capture-0-1.tar').exists())
 def backend(self,clock,deadline):
  from types import SimpleNamespace
  b=object.__new__(run.KubernetesBackend);b.clock=clock;b.sequences={};b.capacity=lambda:None;b.snapshot=lambda *a:{};b.retain=lambda *a:None;b.processes=SimpleNamespace(call=lambda *a,**kw:b'');b.store=SimpleNamespace(deadline=deadline,check_time=lambda:None);return b
 def test_transient_catalog_after_prior_audit_does_not_renew_or_abort(self):
  from unittest.mock import patch
  now=[0.];calls=[];b=self.backend(lambda:now[0],100.)
  def native(*args):
   calls.append(args)
   if len(calls)==2:raise getattr(run,'TransientCapture',run.PendingEvidence)('native catalog changed during capture')
   return {'pass':len(calls)==3}
  b.native=native
  with patch.object(run.time,'sleep',lambda n:now.__setitem__(0,now[0]+n)):result=b._observe(0,100.)
  self.assertTrue(result['pass']);self.assertEqual(len(calls),3);self.assertEqual(result['originalDeadline'],100.);self.assertLess(now[0],100.)
 def test_slow_closure_uses_original_reserved_time(self):
  start=time.monotonic();deadline=start+.6;b=self.backend(time.monotonic,deadline);b.native=lambda *a:{'pass':False}
  def check():
   if time.monotonic()>=deadline:raise Refusal('original closing deadline')
  b.store.check_time=check
  def retain(name,*a):
   if name.startswith('window-closed-'):time.sleep(.1);check()
  b.retain=retain;result=b._observe(0,deadline)
  self.assertTrue(result['collectionComplete']);self.assertTrue(result['observerBudgetExhausted']);self.assertEqual(result['originalDeadline'],deadline);self.assertLess(time.monotonic(),deadline);self.assertGreater(time.monotonic()-start,.3)

class DerivedRetirementControls(unittest.TestCase):
 def fixture(self):
  temp=tempfile.TemporaryDirectory();self.addCleanup(temp.cleanup);root=pathlib.Path(temp.name);b=run.KubernetesBackend(root,__file__);directory=root/'archive-window-0';directory.mkdir(mode=0o700);store=Store(directory,budget_root=root,budget_limit=run.ARTIFACT_BUDGET);blob=archive();meta=metadata();meta.update(ownerKind='Stage',slot='plannerExecution',phase='bounded-observation');manifest=store.receive(io.BytesIO(blob),meta);spool=root/'raw-capture-0-1.tar';spool.write_bytes(blob);extraction=root/'native-0-1';b.extract_native(spool,manifest,extraction);b.retain('audit-result-0-1.json',run.raw(dict(pass_=False,authority=False,history=False,finance=False,temporal=False,terminalDisposition=False,costCents=0,tokens=0,errors=[],roleCounts={})|{'pass':False}));return b,store,manifest,spool,extraction,blob
 def test_missing_cas_refuses_before_deleting_working_evidence(self):
  b,s,m,spool,extraction,blob=self.fixture();(s.chunks/m['chunks'][0]['sha256']).unlink()
  with self.assertRaises((Refusal,OSError)):b.retire_native(0,1,m,s)
  self.assertTrue(extraction.is_dir());self.assertEqual(spool.read_bytes(),blob)
 def test_unarchived_working_edit_is_preserved(self):
  b,s,m,spool,extraction,blob=self.fixture();note=extraction/'unarchived-note.txt';note.write_text('preserve this edit')
  with self.assertRaises(Refusal):b.retire_native(0,1,m,s)
  self.assertEqual(note.read_text(),'preserve this edit');self.assertEqual(spool.read_bytes(),blob);self.assertTrue((extraction/'repo.git/objects/ab/object').exists())
 def test_cancelled_retirement_preserves_both_copies(self):
  b,s,m,spool,extraction,blob=self.fixture();b.store.cancelled=lambda:True
  with self.assertRaises(Refusal):b.retire_native(0,1,m,s)
  self.assertTrue(extraction.is_dir());self.assertEqual(spool.read_bytes(),blob)

class AbsoluteBackendBounds(unittest.TestCase):
 def test_all_constituents_share_one_deadline(self):
  from unittest.mock import patch
  class Transport(run.Processes):
   def __init__(self):super().__init__();self.now=int(time.monotonic());self.bounds=[];self.actions=[]
   def clock(self):return self.now
   def call(self,args,**kw):
    self.check();self.bounds.append(self.deadline);self.actions.append(args)
    self.now+=20
    if 'inspect' in args and '{{json .HostConfig}}' in args:return run.raw(dict(Memory=run.MEMORY,NanoCpus=2*10**9))
    if 'inspect' in args:return (run.CONTAINER+' true false '+run.STARTED_AT).encode()
    if 'node' in args:return run.raw(dict(metadata=dict(uid=run.NODE_UID)))
    if '--capture' in args:
     return run.raw(dict(project=dict(metadata=dict(name=run.PROJECTS[0],namespace=run.NAMESPACES[0],uid='project')),stages=[],tasks=[],jobs=[],pods=[],listVersion='42',cuts=[dict(resource=k,version='42',requestedVersion='' if k=='projects' else '42') for k in ['projects','stages','tasks','jobs','pods']]))
    return run.raw(dict(items=[]))
  for operation in ['rollback','quiet']:
   # Only the transport's clock bounds the work, so a real pause between reads proves nothing.
   with self.subTest(operation=operation),tempfile.TemporaryDirectory() as d,patch.object(run.time,'sleep',lambda n:None):
    t=Transport();b=run.KubernetesBackend(d,__file__,t);start=t.now
    if operation=='rollback':
     with self.assertRaises(run.Failure):b.rollback(60)
    else:self.assertFalse(b.quiet(run.NAMESPACES[0],60))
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
   # The interrupt is armed once the producer exists, so a slow spawn cannot absorb it.
   check=store.check_time
   def armed():
    if not timer.is_alive():timer.start()
    check()
   store.check_time=armed
   try:
    with self.assertRaises(KeyboardInterrupt):process.spool([sys.executable,'-c','import time;time.sleep(10)'],store,pathlib.Path(d)/'raw',seconds=CLOSURE_BUDGET)
   finally:timer.cancel();timer.join(timeout=1)
   self.assertEqual(len(process.receipts),1);self.assertIsNotNone(process.receipts[0]['actualWaitExit']);self.assertEqual(process.receipts[0]['waitState'],'observed');self.assertFalse(list(store.manifests.iterdir()))

class FailedBaselineObservationControls(unittest.TestCase):
 def backend(self,answers):
  from types import SimpleNamespace
  b=object.__new__(run.KubernetesBackend);b.now=0.;b.clock=lambda:b.now;b.sequences={};b.calls=[];b.retained=[]
  def check():
   if b.now>=59.5:raise Refusal('synthetic absolute receiver deadline')
  b.store=SimpleNamespace(deadline=59.5,check_time=check);b.capacity=lambda:None;b.processes=SimpleNamespace(call=lambda *a,**k:b'bounded synthetic pressure')
  b.snapshot=lambda i,s:{'sequence':s}
  def native(*a,**k):
   b.calls.append(a);b.now+=1
   value=answers[min(len(b.calls)-1,len(answers)-1)]
   if isinstance(value,BaseException):raise value
   return dict(pass_=False,**value)
  b.native=native;b.retain=lambda name,data:b.retained.append((name,data));return b
 def observe(self,b):
  from unittest.mock import patch
  def advance(seconds):b.now+=seconds
  with patch.object(run.time,'sleep',advance):return b._observe(0,60.)
 def test_early_audit_failure_keeps_original_observation_running(self):
  b=self.backend([{'pass':False},{'pass':True}]);value=self.observe(b)
  self.assertEqual(len(b.calls),2);self.assertTrue(value['pass']);self.assertFalse(value['observerBudgetExhausted']);self.assertEqual(value['originalDeadline'],60.)
 def test_slow_capture_reserves_room_for_an_entire_cut_before_polling_again(self):
  from unittest.mock import patch
  b=self.backend([{'pass':False}])
  def snapshot(i,s):
   b.now+=23
   b.store.check_time()
   return {'sequence':s}
  b.snapshot=snapshot
  with patch.object(run,'DIFFERENT_DEPTH',True):
   result=self.observe(b)
  self.assertEqual(len(b.calls),1)
  self.assertFalse(result['pass'])
  self.assertEqual(result['lastAuditFinishedAt'],24.)
  self.assertEqual(result['originalDeadline'],60.)
  self.assertEqual(result['observerFinishedAt'],59.45)
  self.assertTrue(result['observerBudgetExhausted'])
 def test_complete_failed_window_exhausts_budget_with_honest_closure(self):
  b=self.backend([{'pass':False}]);value=self.observe(b)
  self.assertFalse(value['pass']);self.assertTrue(value['collectionComplete']);self.assertTrue(value['observerBudgetExhausted']);self.assertEqual(value['originalDeadline'],60.);self.assertEqual(value['observerFinishedAt'],59.45);self.assertLess(value['collectionFinishedAt'],value['observerFinishedAt']);self.assertLessEqual(value['lastAuditFinishedAt'],value['collectionFinishedAt'])
  closure=json.loads(dict(b.retained)['window-closed-0.json']);self.assertFalse(closure['observerBudgetExhausted']);self.assertEqual(closure['collectionFinishedAt'],value['collectionFinishedAt']);self.assertNotIn('observerFinishedAt',closure)
 def test_missing_or_unsafe_collection_never_becomes_complete_failure(self):
  for answers in [[run.PendingEvidence('not yet')],[run.Failure('unsafe')],[{'pass':False},run.PendingEvidence('lost original')]]:
   with self.subTest(kind=type(answers[-1]).__name__):
    b=self.backend(answers)
    with self.assertRaises(run.Failure):self.observe(b)
    self.assertNotIn('window-closed-0.json',[n for n,d in b.retained])
 def snapshot(self):
  import copy
  path=pathlib.Path(__file__).resolve().parents[2]/'test/qualification/stagecpu/testdata/full-positive/snapshot.json';value=json.loads(path.read_text())
  for kind in ['project','stages','tasks','jobs','pods']:
   objects=[value[kind]] if kind=='project' else value[kind]
   for i,obj in enumerate(objects):obj['metadata']['resourceVersion']=str(100+i)
  return copy.deepcopy(value)
 def test_quiet_candidate_rejects_pending_and_empty_admission_gaps(self):
  import copy
  original=self.snapshot();self.assertTrue(run.candidate_quiet(original))
  for mutate in [lambda s:s.update(tasks=[]),lambda s:s['stages'][0]['status'].update(pendingRevision={'revision':2}),lambda s:s['tasks'][0]['status'].pop('stageExecution'),lambda s:s['tasks'][0]['status']['stageExecution'].update(state='Requested',settled=False),lambda s:s['project']['status'].update(stageRootPending={'revision':2})]:
   value=copy.deepcopy(original);mutate(value);self.assertFalse(run.candidate_quiet(value))
  value=copy.deepcopy(original);value['stages'][0]['status']['verificationExecution']['state']='Failed';self.assertTrue(run.candidate_quiet(value))
 def test_quiet_identity_fence_rejects_missing_and_changed_original_version(self):
  value=self.snapshot();before=run.current_identities(value);value['tasks'][0]['metadata']['resourceVersion']='changed';self.assertNotEqual(before,run.current_identities(value));value['tasks'][0]['metadata'].pop('resourceVersion')
  with self.assertRaises(run.Failure):run.current_identities(value)
 def test_actual_quiet_control_requires_native_disposition_and_fresh_fence(self):
  from unittest.mock import patch
  for disposition in [True,False]:
   b=object.__new__(run.KubernetesBackend);b.now=0.;b.clock=lambda:b.now;b.sequences={};b.snapshot=lambda *a:self.snapshot();phases=[]
   def native(*a,**kw):phases.append(kw['phase']);return {'pass':False,'terminalDisposition':disposition}
   b.native=native;b.retain=lambda *a:None
   def advance(seconds):b.now+=seconds
   with patch.object(run.time,'sleep',advance):quiet=b._quiet(run.NAMESPACES[0],3.)
   self.assertEqual(quiet,disposition);self.assertTrue(phases);self.assertTrue(all(p=='post-window-quiet' for p in phases));self.assertLessEqual(b.now,3.)

class BoundedExtractionControls(unittest.TestCase):
 def fixture(self,payload=b'payload',name='repo.git/HEAD'):
  directory=tempfile.TemporaryDirectory();self.addCleanup(directory.cleanup);root=pathlib.Path(directory.name);receiving=root/'receiving';receiving.mkdir(mode=0o700);b=run.KubernetesBackend(receiving,__file__);data=archive(payload=payload,name=name);source=root/'input.tar';source.write_bytes(data);manifest=b.store.receive(io.BytesIO(data),metadata());return b,source,manifest,receiving/'extraction'
 def test_bound_covers_rounded_files_and_every_ancestor(self):
  rows=[dict(name='repo.git/objects/deep/a',type='file',bytes=4097),dict(name='repo.git/HEAD',type='file',bytes=0)]
  limit,dirs,files=run.extraction_budget(rows);self.assertEqual(len(dirs),4);self.assertEqual(len(files),2);self.assertEqual(limit,6*(run.BLOCK+run.METADATA)+2*run.BLOCK)
 def test_exact_bytes_with_actual_short_writes_and_two_inventory_checks(self):
  from unittest.mock import patch
  payload=b'a'*5000;b,source,manifest,destination=self.fixture(payload);real=os.write
  with patch.object(b.store,'guard',wraps=b.store.guard) as guard,patch.object(run.os,'write',lambda fd,data:real(fd,data[:3])):
   result=b.extract_native(source,manifest,destination)
  self.assertEqual((destination/'repo.git/HEAD').read_bytes(),payload);self.assertEqual(guard.call_count,2);self.assertEqual(guard.call_args_list[-1].args,(0,));self.assertEqual(result['remainingBytes'],0);self.assertTrue(result['memberHashesVerified'])
 def test_allowance_deficit_refuses_before_file_data_write(self):
  from unittest.mock import patch
  b,source,manifest,destination=self.fixture();actual=run.extraction_budget
  def deficient(*a):
   n,dirs,files=actual(*a);return n-1,dirs,files
  with patch.object(run,'extraction_budget',deficient),self.assertRaises(Refusal):b.extract_native(source,manifest,destination)
  self.assertEqual((destination/'repo.git/HEAD').stat().st_size,0)
 def test_dynamic_floor_refuses_next_directory_before_creation(self):
  b,source,manifest,destination=self.fixture();calls=[]
  def free():calls.append(1);return 1<<60 if len(calls)<=2 else run.HOST_FLOOR+run.MARGIN
  b.store.free_bytes=free
  with self.assertRaises(Refusal):b.extract_native(source,manifest,destination)
  self.assertTrue(destination.is_dir());self.assertFalse((destination/'repo.git').exists())
 def test_corrupt_member_cannot_complete_extraction(self):
  b,source,manifest,destination=self.fixture(b'original');source.write_bytes(archive(payload=b'changed!'))
  with self.assertRaises(Refusal):b.extract_native(source,manifest,destination)
  self.assertEqual(len(list(b.store.manifests.iterdir())),1)
 def test_inventory_walk_observes_cancellation_inside_census(self):
  from phase_evidence import inventory
  with tempfile.TemporaryDirectory() as d:
   for i in range(10):(pathlib.Path(d)/str(i)).write_bytes(b'x')
   calls=[]
   def check():
    calls.append(1)
    if len(calls)==4:raise Refusal('synthetic cancellation during inventory')
   with self.assertRaises(Refusal):inventory(d,check)
   self.assertEqual(len(calls),4)

class WindowScopeControls(unittest.TestCase):
 def test_each_observer_has_128_captures_with_one_shared_budget(self):
  from phase_evidence import MAX_ARCHIVE,MAX_CAPTURES,MAX_MEMBERS,MAX_EXPANDED
  with tempfile.TemporaryDirectory() as d:
   b=run.KubernetesBackend(d,__file__)
   with b.bound(b.clock()+45):
    first=b.archive_store(0,'bounded-observation');data=archive(payload=b'synthetic')
    for sequence in range(1,129):first.receive(io.BytesIO(data),metadata(sequence))
    with self.assertRaises(Refusal):first.receive(io.BytesIO(data),metadata(129))
    second=b.archive_store(1,'bounded-observation');second.receive(io.BytesIO(data),metadata())
    quiet=b.archive_store(0,'post-window-quiet');quiet.receive(io.BytesIO(data),metadata())
    self.assertEqual([len(list(v.manifests.glob('*.json'))) for v in [first,second,quiet]],[128,1,1])
    for store in [first,second,quiet]:
     self.assertEqual(store.budget_root,b.root);self.assertEqual(store.budget_limit,2*1024**3)
     self.assertEqual((store.archive_limit,store.capture_limit,store.member_limit,store.expanded_limit),(MAX_ARCHIVE,MAX_CAPTURES,MAX_MEMBERS,MAX_EXPANDED))
 def test_vm_and_node_capacity_are_distinct_guarded_surfaces(self):
  class Transport(run.Processes):
   def __init__(self):super().__init__();self.low=False;self.paths=[]
   def call(self,args,**kw):
    self.check();path=args[-1];self.paths.append(path);free=100 if self.low and path=='/' else 4*1024**2
    return ('Filesystem 1024-blocks Used Available Capacity Mounted on\n'+('overlay' if path=='/' else '/dev/loop0')+' 10000000 1 '+str(free)+' 1% '+path+'\n').encode()
  with tempfile.TemporaryDirectory() as d:
   transport=Transport();b=run.KubernetesBackend(d,__file__,transport);value=b.capacity()
   self.assertEqual(transport.paths,['/','/var/local-path-provisioner','/var/log']);self.assertEqual(value['vmBackingSurface']['filesystem'],'overlay');self.assertEqual(value['nodeNativeLogSurfaces'][0]['filesystem'],'/dev/loop0')
   transport.low=True
   with self.assertRaises(run.Failure):b.capacity()
