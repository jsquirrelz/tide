"""Offline controls: test byte limits are smaller than unchanged canonical limits."""
import contextlib, fcntl, io, json, os, pathlib, signal, tarfile, tempfile, time, unittest
from phase_evidence import Store, Refusal, HOST_FLOOR, MARGIN, MAX_ARCHIVE, MAX_CAPTURES, MAX_MEMBERS, MAX_EXPANDED

PACK=pathlib.Path(tempfile.gettempdir())
def archive(payload=b'catalog\nrefs/heads/main\n'+b'x'*1300, name='repo.git/objects/ab/object', kind=None):
 out=io.BytesIO()
 with tarfile.open(fileobj=out,mode='w',format=tarfile.USTAR_FORMAT) as t:
  d=tarfile.TarInfo('repo.git');d.type=tarfile.DIRTYPE;t.addfile(d)
  f=tarfile.TarInfo(name);f.size=len(payload)
  if kind is not None:f.type=kind;f.linkname='elsewhere';f.size=0
  t.addfile(f,io.BytesIO(payload))
 return out.getvalue()
def metadata(sequence=1):
 return dict(ownerKind='Task',ownerUID='11111111-1111-1111-1111-111111111111',slot='stageExecution',phase='suspended-Job',executionID='execution-1',jobUID='22222222-2222-2222-2222-222222222222',snapshotSequence=sequence,apiSnapshotSHA256='a'*64,referenceBeforeSHA256='b'*64,referenceAfterSHA256='b'*64,captureStartedUTC=100.,captureFinishedUTC=101.,catalogStableDuringExport=True)
class GuardDiscrimination(unittest.TestCase):
 def test_oversize_is_rejected_before_disallowed_chunk_write(self):
  with tempfile.TemporaryDirectory(dir=PACK) as root:
   s=Store(root,chunk_size=1024,archive_limit=1024)
   with self.assertRaises(Refusal):s.receive(io.BytesIO(b'a'*2048),metadata())
   self.assertLessEqual(s.bytes_written,1024)
   self.assertFalse(list(s.manifests.glob('*.json')))

class ReceiverTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory(dir=PACK);self.addCleanup(self.tmp.cleanup);self.root=pathlib.Path(self.tmp.name)
 def store(self,**kw):return Store(self.root,chunk_size=1024,**kw)
 @contextlib.contextmanager
 def outer_lock_watchdog(self):
  def expired(*args):raise TimeoutError('outer0.4s watchdog: lock acquisition exceeded receiver bound')
  old=signal.signal(signal.SIGALRM,expired);signal.setitimer(signal.ITIMER_REAL,.4)
  try:yield
  finally:signal.setitimer(signal.ITIMER_REAL,0);signal.signal(signal.SIGALRM,old)
 def held_lock_refusal(self,cancelled=False):
  s=self.store(cancelled=lambda:cancelled);held=os.open(str(s.root/'lock'),os.O_RDWR);read,write=os.pipe()
  try:
   fcntl.flock(held,fcntl.LOCK_EX|fcntl.LOCK_NB);before=time.monotonic()
   with self.outer_lock_watchdog():
    with self.assertRaises(Refusal):s.receive_fd(read,metadata(),seconds=.04)
   elapsed=time.monotonic()-before
   self.assertLess(elapsed,.2,'receiver lock wait ignored deadline/cancellation')
   self.assertEqual(s.bytes_written,0);self.assertFalse(list(s.manifests.iterdir()));self.assertFalse(list(s.chunks.iterdir()))
   other=os.open(str(s.root/'lock'),os.O_RDWR)
   try:
    with self.assertRaises(BlockingIOError):fcntl.flock(other,fcntl.LOCK_EX|fcntl.LOCK_NB)
   finally:os.close(other)
  finally:os.close(read);os.close(write);fcntl.flock(held,fcntl.LOCK_UN);os.close(held)
  # Once the actual owner's lock releases, subsequent publication still works.
  s.cancelled=lambda:False;s.receive(io.BytesIO(archive()),metadata())
 def test_held_independent_lock_honors_receiver_deadline(self):self.held_lock_refusal()
 def test_held_independent_lock_honors_cancellation(self):self.held_lock_refusal(cancelled=True)
 def test_canonical_constants_unchanged(self):self.assertEqual((MAX_ARCHIVE,MAX_CAPTURES,MAX_MEMBERS,MAX_EXPANDED),(2*1024**3,128,100000,2*1024**3))
 def test_exact_archive_boundary_and_padding_roundtrip(self):
  raw=archive();s=self.store(archive_limit=len(raw));m=s.receive(io.BytesIO(raw),metadata());out=io.BytesIO();s.reconstruct(m,out);self.assertEqual(out.getvalue(),raw);self.assertFalse(m['acceptanceClaim']);self.assertEqual(m['archiveBytes'],len(raw))
 def test_short_reads_preserve_bytes(self):
  class Short(io.BytesIO):
   def read(self,n=-1):return super().read(min(n,31))
  raw=archive();s=self.store();m=s.receive(Short(raw),metadata());out=io.BytesIO();s.reconstruct(m,out);self.assertEqual(out.getvalue(),raw);normal=s.receive(io.BytesIO(raw),metadata(2));self.assertEqual(m['chunks'],normal['chunks'])
 def test_short_writes_preserve_bytes(self):
  def short(fd,data):return os.write(fd,data[:17])
  raw=archive();s=self.store(writer=short);m=s.receive(io.BytesIO(raw),metadata());out=io.BytesIO();s.reconstruct(m,out);self.assertEqual(out.getvalue(),raw)
 def test_zero_write_is_failure(self):
  s=self.store(writer=lambda fd,data:0)
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertFalse(list(s.manifests.glob('*.json')));self.assertFalse(list(s.temps.iterdir()))
 def test_free_drop_between_chunks(self):
  state={'writes':0}
  def write(fd,b):state['writes']+=1;return os.write(fd,b)
  s=self.store(writer=write,free_bytes=lambda:10**12 if state['writes']<1 else HOST_FLOOR+MARGIN)
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertEqual(s.bytes_written,1024);self.assertFalse(list(s.manifests.iterdir()))
 def test_floor_refusal_before_first_write(self):
  s=self.store(free_bytes=lambda:HOST_FLOOR+MARGIN)
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertEqual(s.bytes_written,0)
 def test_budget_refusal_before_first_write(self):
  with self.assertRaises(Refusal):self.store(budget_limit=1)
  self.assertFalse((self.root/'chunks').exists())
 def test_timeout_and_cancellation(self):
  for args in [dict(deadline=0),dict(cancelled=lambda:True)]:
   s=self.store(**args)
   with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
   self.assertFalse(list(s.manifests.iterdir()))
 def test_read_error_retains_partial_state(self):
  class Error(io.BytesIO):
   def read(self,n):
    if self.tell():raise OSError('injected read error')
    return super().read(n)
  s=self.store()
  with self.assertRaises(Refusal) as error:s.receive(Error(archive()),metadata())
  self.assertEqual(error.exception.receipt['state'],'partial');self.assertEqual(s.bytes_written,1024);self.assertFalse(list(s.manifests.iterdir()))
 def test_enospc_after_partial_write_no_complete(self):
  count=[0]
  def fail(fd,b):
   if count[0]:raise OSError(28,'injected ENOSPC')
   count[0]+=1;return os.write(fd,b[:13])
  s=self.store(writer=fail)
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertEqual(s.bytes_written,13);self.assertFalse(list(s.manifests.iterdir()));self.assertFalse(list(s.temps.iterdir()))
 def test_truncated_tar_rejected(self):
  s=self.store()
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()[:700]),metadata())
  self.assertFalse(list(s.manifests.iterdir()))
 def test_path_and_link_members_rejected(self):
  for name,kind in [('../escape',None),('/absolute',None),('repo.git/link',tarfile.SYMTYPE),('other/file',None)]:
   with self.assertRaises(Refusal):self.store().receive(io.BytesIO(archive(name=name,kind=kind)),metadata())
 def test_member_and_expanded_limits(self):
  for args in [dict(member_limit=1),dict(expanded_limit=10)]:
   with self.assertRaises(Refusal):self.store(**args).receive(io.BytesIO(archive()),metadata())
 def test_duplicate_member_rejected(self):
  raw=io.BytesIO()
  with tarfile.open(fileobj=raw,mode='w') as t:
   for x in range(2):
    f=tarfile.TarInfo('repo.git/a');f.size=1;t.addfile(f,io.BytesIO(b'a'))
  with self.assertRaises(Refusal):self.store().receive(io.BytesIO(raw.getvalue()),metadata())
 def test_dedup_separate_phase_identity(self):
  raw=archive();s=self.store();first=s.receive(io.BytesIO(raw),metadata());n=len(list(s.chunks.iterdir()));second=s.receive(io.BytesIO(raw),metadata(2));self.assertEqual(len(list(s.chunks.iterdir())),n);self.assertEqual(first['chunks'],second['chunks']);self.assertNotEqual(first['phaseID'],second['phaseID']);self.assertEqual(len(list(s.manifests.iterdir())),2)
 def test_capture_limit_not_role_maximum(self):
  s=self.store(capture_limit=1);s.receive(io.BytesIO(archive()),metadata())
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata(2))
 def test_duplicate_phase_not_overwritten(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata())
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertEqual(json.loads((s.manifests/(m['phaseID']+'.json')).read_text()),m)
 def test_atomic_manifest_interrupt_retains_referenced_chunks(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata());before={f.name:f.read_bytes() for f in s.chunks.iterdir()}
  def fail(stage):
   if stage=='manifest-before-publish':raise InterruptedError('injected interruption')
  s.hook=fail
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive(b'new bytes')),metadata(2))
  self.assertEqual(len(list(s.manifests.iterdir())),1);self.assertFalse(list(s.temps.iterdir()))
  for name,b in before.items():self.assertEqual((s.chunks/name).read_bytes(),b)
  out=io.BytesIO();s.reconstruct(m,out);self.assertEqual(out.getvalue(),archive())
 def test_missing_corrupt_reordered_chunks_reject(self):
  for mutation in ['missing','corrupt','reorder']:
   with tempfile.TemporaryDirectory(dir=PACK) as root:
    s=Store(root,chunk_size=1024);m=s.receive(io.BytesIO(archive()),metadata())
    if mutation=='missing':(s.chunks/m['chunks'][0]['sha256']).unlink()
    elif mutation=='corrupt':(s.chunks/m['chunks'][0]['sha256']).write_bytes(b'bad')
    else:m['chunks']=list(reversed(m['chunks']))
    with self.assertRaises(Refusal):s.reconstruct(m,io.BytesIO())
 def test_symlink_chunk_and_destination_rejected(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata());f=s.chunks/m['chunks'][0]['sha256'];raw=f.read_bytes();f.unlink();target=self.root/'unowned';target.write_bytes(raw);f.symlink_to(target)
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata(2))
  self.assertEqual(target.read_bytes(),raw)
  dest=self.root/'destination';dest.symlink_to(target)
  with self.assertRaises(Refusal):s.reconstruct_file(m,dest)
 def test_metadata_required_and_hash_identity(self):
  s=self.store();bad=metadata();bad.pop('executionID')
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),bad)
  self.assertEqual(s.bytes_written,0)
 def test_metadata_write_capacity_is_guarded(self):
  s=self.store();s.hook=lambda stage:setattr(s,'free_bytes',lambda:HOST_FLOOR+MARGIN) if stage=='manifest-before-write' else None
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertFalse(list(s.manifests.iterdir()));self.assertFalse(list(s.temps.iterdir()))
 def test_reconstruction_capacity_before_write(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata());s.free_bytes=lambda:HOST_FLOOR+MARGIN
  with self.assertRaises(Refusal):s.reconstruct_file(m,self.root/'rehydrated.tar')
  self.assertFalse((self.root/'rehydrated.tar').exists())
 def test_reconstruction_file_exact_and_partial_writes(self):
  s=self.store(writer=lambda fd,b:os.write(fd,b[:23]));raw=archive();m=s.receive(io.BytesIO(raw),metadata());out=self.root/'rehydrated.tar';s.reconstruct_file(m,out);self.assertEqual(out.read_bytes(),raw);self.assertEqual(out.stat().st_mode & 511,384)
 def test_plain_file_output_cannot_bypass_capacity_adapter(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata());out=self.root/'unguarded.tar'
  with out.open('wb') as f:
   with self.assertRaises(Refusal):s.reconstruct(m,f)
  self.assertEqual(out.stat().st_size,0)
 def test_real_pipe_timeout_and_eof(self):
  s=self.store();read,write=os.pipe();start=time.monotonic()
  try:
   with self.assertRaises(Refusal):s.receive_fd(read,metadata(),seconds=.04)
   self.assertLess(time.monotonic()-start,1);self.assertFalse(list(s.manifests.iterdir()));os.close(write);write=None
   with self.assertRaises(Refusal):s.receive_fd(read,metadata(),seconds=.1)
  finally:
   os.close(read)
   if write is not None:os.close(write)
 def test_after_publication_interruption_reports_actual_complete_state(self):
  def fail(stage):
   if stage=='manifest-after-publish':raise InterruptedError('after atomic link')
  s=self.store(hook=fail)
  with self.assertRaises(Refusal) as error:s.receive(io.BytesIO(archive()),metadata())
  self.assertTrue(error.exception.receipt['completeManifestPublished']);self.assertEqual(error.exception.receipt['state'],'complete-but-caller-interrupted');self.assertFalse(error.exception.receipt['acceptanceClaim'])
  self.assertEqual(len(list(s.manifests.iterdir())),1)
 def test_existing_wrong_size_chunk_rejects_before_unbounded_read(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata());f=s.chunks/m['chunks'][0]['sha256'];f.write_bytes(b'bad')
  with self.assertRaises(Refusal):s.reconstruct_file(m,self.root/'out.tar')
  self.assertFalse((self.root/'out.tar').exists())
 def test_changed_chunk_directory_symlink_rejects(self):
  s=self.store();s.chunks.rmdir();other=self.root/'other';other.mkdir();s.chunks.symlink_to(other,target_is_directory=True)
  with self.assertRaises(Refusal):s.receive(io.BytesIO(archive()),metadata())
  self.assertFalse(list(other.iterdir()))
 def test_member_hashes_and_manifest_tamper_rejected(self):
  s=self.store();m=s.receive(io.BytesIO(archive()),metadata());self.assertTrue(all('sha256' in x for x in m['members'] if x['type']=='file'));m['phase']['ownerUID']='33333333-3333-3333-3333-333333333333'
  with self.assertRaises(Refusal):s.reconstruct(m,io.BytesIO())

if __name__=='__main__':unittest.main(verbosity=2)

class BudgetParameterTests(unittest.TestCase):
 def test_owned_explicit_budget_root(self):
  with tempfile.TemporaryDirectory() as parent:
   root=pathlib.Path(parent)/'capture';root.mkdir(mode=0o700)
   s=Store(root,budget_root=parent,budget_limit=128*1024**2)
   self.assertEqual(s.budget_root,pathlib.Path(parent).resolve())
   self.assertEqual(s.budget_limit,128*1024**2)
 def test_outside_explicit_budget_root_refuses(self):
  with tempfile.TemporaryDirectory() as a,tempfile.TemporaryDirectory() as b:
   with self.assertRaises(Refusal):Store(a,budget_root=b)
