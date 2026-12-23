"""Private raw-tar receiver; import starts no work. Free checks are not reservations.

Private single-owner directory required. flock serializes cooperating publications.
Limits below remain canonical; smaller constructor limits are offline test controls.
"""
import contextlib, fcntl, hashlib, io, json, math, os, pathlib, re, select, stat, tarfile, tempfile, time
HOST_FLOOR=7516192768; MARGIN=625229824
MAX_ARCHIVE=2*1024**3; MAX_CAPTURES=128; MAX_MEMBERS=100000; MAX_EXPANDED=2*1024**3
PROTOTYPE_BUDGET=64*1024**2; BLOCK=4096; METADATA=8192
PHASE_FIELDS={'ownerKind','ownerUID','slot','phase','executionID','jobUID','snapshotSequence','apiSnapshotSHA256','referenceBeforeSHA256','referenceAfterSHA256','captureStartedUTC','captureFinishedUTC','catalogStableDuringExport'}
def digest(b):return hashlib.sha256(b).hexdigest()
def canonical(o):return json.dumps(o,sort_keys=True,separators=(',',':'),allow_nan=False).encode()
class Refusal(Exception):
 def __init__(self,message,receipt=None):super().__init__(message);self.receipt=receipt or {'state':'FAIL','reason':message,'acceptanceClaim':False}
def regular_bytes(path,expected_size=None):
 fd=os.open(str(path),os.O_RDONLY|os.O_NOFOLLOW)
 try:
  s=os.fstat(fd)
  if not stat.S_ISREG(s.st_mode) or (expected_size is not None and s.st_size!=expected_size):raise Refusal('nonregular or wrong-size stored file')
  with os.fdopen(fd,'rb',closefd=False) as f:return f.read()
 finally:os.close(fd)
def inventory(root,check=lambda:None):
 total=0
 for base,dirs,files in os.walk(root,followlinks=False):
  check()
  total+=BLOCK
  for name in dirs+files:
   check()
   s=os.lstat(os.path.join(base,name))
   if not stat.S_ISDIR(s.st_mode):total+=max(BLOCK,math.ceil(s.st_size/BLOCK)*BLOCK,s.st_blocks*512)
 return total
class ChunkReader(io.RawIOBase):
 def __init__(self,store,chunks):self.store=store;self.chunks=iter(chunks);self.current=b'';self.position=0
 def readable(self):return True
 def read(self,n=-1):
  if n<0:raise Refusal('unbounded archive read forbidden')
  result=bytearray()
  while len(result)<n:
   if self.position==len(self.current):
    try:c=next(self.chunks)
    except StopIteration:break
    self.store.check_time();self.current=self.store.chunk(c);self.position=0
   count=min(n-len(result),len(self.current)-self.position);result+=self.current[self.position:self.position+count];self.position+=count
  return bytes(result)
class Store:
 def __init__(self,root,chunk_size=262144,archive_limit=MAX_ARCHIVE,capture_limit=MAX_CAPTURES,member_limit=MAX_MEMBERS,expanded_limit=MAX_EXPANDED,budget_limit=PROTOTYPE_BUDGET,budget_root=None,free_bytes=None,writer=os.write,deadline=None,cancelled=lambda:False,hook=lambda stage:None):
  given=pathlib.Path(root)
  if given.is_symlink():raise Refusal('symlink store')
  self.root=given.resolve();self.budget_root=pathlib.Path(budget_root if budget_root is not None else root).resolve();self.bytes_written=0;self.writer=writer;self.free_bytes=None;self.deadline=deadline;self.cancelled=cancelled;self.hook=hook;self.active=False
  if not self.root.is_dir() or self.root.stat().st_uid!=os.getuid() or self.root.stat().st_mode & 0o077:raise Refusal('store must be owned0700 directory')
  if self.budget_root not in [self.root]+list(self.root.parents):raise Refusal('store outside private packet budget surface')
  self.budget_limit=budget_limit;self.chunks=self.root/'chunks';self.manifests=self.root/'manifests';self.temps=self.root/'partial'
  for d in [self.chunks,self.manifests,self.temps]:
   if not d.exists():self.guard(METADATA);d.mkdir(mode=0o700)
   if d.is_symlink() or not d.is_dir() or d.stat().st_mode & 0o077:raise Refusal('unsafe store directory')
  self.guard(METADATA);fd=os.open(str(self.root/'lock'),os.O_RDWR|os.O_CREAT|os.O_NOFOLLOW,0o600);os.close(fd)
  if not 0<chunk_size<=1048576:raise Refusal('chunk bound')
  for value,maximum in [(archive_limit,MAX_ARCHIVE),(capture_limit,MAX_CAPTURES),(member_limit,MAX_MEMBERS),(expanded_limit,MAX_EXPANDED),(budget_limit,MAX_ARCHIVE*MAX_CAPTURES)]:
   if not 0<value<=maximum:raise Refusal('limit may not exceed canonical bound')
  self.chunk_size=chunk_size;self.archive_limit=archive_limit;self.capture_limit=capture_limit;self.member_limit=member_limit;self.expanded_limit=expanded_limit;self.budget_limit=budget_limit;self.free_bytes=free_bytes;self.active=True
 def check_time(self):
  if self.cancelled() or (self.deadline is not None and time.monotonic()>=self.deadline):raise Refusal('cancelled or deadline expired')
 def safe_dirs(self):
  for d in [self.root,self.chunks,self.manifests,self.temps]:
   if d.is_symlink() or not d.is_dir():raise Refusal('store directory changed')
 def guard_space(self,n):
  allocated=math.ceil(n/BLOCK)*BLOCK+METADATA;s=os.statvfs(self.root);actual=s.f_bavail*s.f_frsize;free=min(actual,self.free_bytes()) if self.free_bytes else actual
  if free-allocated<HOST_FLOOR+MARGIN:raise Refusal('host floor plus margin refused before write')
 def guard(self,n):
  check=self.check_time if self.active else lambda:None;check();self.guard_space(n)
  allocated=math.ceil(n/BLOCK)*BLOCK+METADATA
  if inventory(self.budget_root,check)+allocated>self.budget_limit:raise Refusal('artifact budget refused before write')
 @contextlib.contextmanager
 def serialized(self):
  fd=os.open(str(self.root/'lock'),os.O_RDWR|os.O_NOFOLLOW)
  acquired=False;limit=min(self.deadline if self.deadline is not None else math.inf,time.monotonic()+60)
  try:
   while not acquired:
    self.check_time()
    if time.monotonic()>=limit:raise Refusal('lock acquisition deadline expired')
    try:fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB);acquired=True
    except (BlockingIOError,InterruptedError):time.sleep(min(.01,max(0,limit-time.monotonic())))
   yield
  finally:
   if acquired:fcntl.flock(fd,fcntl.LOCK_UN)
   os.close(fd)
 def chunk(self,c):
  self.safe_dirs()
  if set(c)!={'sha256','bytes'} or not re.fullmatch('[0-9a-f]{64}',c['sha256']) or not isinstance(c['bytes'],int) or not 0<c['bytes']<=self.chunk_size:raise Refusal('invalid chunk reference')
  b=regular_bytes(self.chunks/c['sha256'],c['bytes'])
  if len(b)!=c['bytes'] or digest(b)!=c['sha256']:raise Refusal('corrupt chunk')
  return b
 def put(self,data,destination,stage):
  self.safe_dirs()
  self.guard(len(data));fd,name=tempfile.mkstemp(prefix='owned-',dir=str(self.temps));identity=os.fstat(fd);total=0
  try:
   os.fchmod(fd,0o600)
   while total<len(data):
    self.check_time();self.guard(len(data)-total);n=self.writer(fd,memoryview(data)[total:])
    if not isinstance(n,int) or not 0<n<=len(data)-total:raise Refusal('no valid write progress')
    total+=n;self.bytes_written+=n
   os.fsync(fd)
   if regular_bytes(name)!=data:raise Refusal('temporary write verification failed')
   self.hook(stage+'-before-publish');self.check_time();self.guard(METADATA)
   try:os.link(name,str(destination),follow_symlinks=False)
   except FileExistsError:
    if stage!='chunk' or regular_bytes(destination)!=data:raise Refusal('published destination exists or differs')
   self.hook(stage+'-after-publish')
  finally:
   os.close(fd);s=os.lstat(name)
   if (s.st_dev,s.st_ino)==(identity.st_dev,identity.st_ino):os.unlink(name)
 def phase(self,p):
  if set(p)!=PHASE_FIELDS:raise Refusal('phase metadata fields incomplete')
  if p['ownerKind'] not in ['Stage','Task'] or not all(isinstance(p[k],str) and p[k] for k in ['ownerUID','slot','phase','executionID']):raise Refusal('phase identity invalid')
  if not isinstance(p['snapshotSequence'],int) or p['snapshotSequence']<1:raise Refusal('snapshot identity invalid')
  if p['jobUID'] is not None and (not isinstance(p['jobUID'],str) or not p['jobUID']):raise Refusal('JobUID invalid')
  if not all(isinstance(p[k],str) and re.fullmatch('[0-9a-f]{64}',p[k]) for k in ['apiSnapshotSHA256','referenceBeforeSHA256','referenceAfterSHA256']):raise Refusal('phase hashes invalid')
  if type(p['catalogStableDuringExport']) is not bool or p['catalogStableDuringExport']!=(p['referenceBeforeSHA256']==p['referenceAfterSHA256']):raise Refusal('reference stability inconsistent')
  if not all(isinstance(p[k],(float,int)) and math.isfinite(p[k]) for k in ['captureStartedUTC','captureFinishedUTC']) or p['captureFinishedUTC']<p['captureStartedUTC']:raise Refusal('phase clock invalid')
  return digest(canonical(p))
 def members(self,chunks,archive_bytes):
  if archive_bytes<1024 or archive_bytes%512:raise Refusal('truncated raw tar alignment')
  rows=[];expanded=0;seen=set()
  with tarfile.open(fileobj=ChunkReader(self,chunks),mode='r|') as t:
   for m in t:
    self.check_time();p=pathlib.PurePosixPath(m.name)
    if p.is_absolute() or '..' in p.parts or not (m.name=='repo.git' or m.name.startswith('repo.git/')) or not (m.isdir() or m.isfile()) or m.name in seen:raise Refusal('unsafe or duplicate native member')
    seen.add(m.name);expanded+=m.size
    if len(seen)>self.member_limit or expanded>self.expanded_limit:raise Refusal('member/expanded canonical bound')
    h=hashlib.sha256()
    if m.isfile():
     f=t.extractfile(m);read=0
     while True:
      b=f.read(65536)
      if not b:break
      h.update(b);read+=len(b);self.check_time()
     if read!=m.size:raise Refusal('truncated member')
    rows.append({'name':m.name,'type':'directory' if m.isdir() else 'file','bytes':m.size,'sha256':h.hexdigest() if m.isfile() else None})
  tail=b''
  for c in chunks:tail=(tail+self.chunk(c))[-1024:]
  if tail!=bytes(1024):raise Refusal('missing raw tar end padding')
  return rows
 def receive(self,stream,phase):
  count=0;chunks=[];h=hashlib.sha256();before=self.bytes_written;m=None;ident=None
  try:
   ident=self.phase(phase)
   with self.serialized():
    if (self.manifests/(ident+'.json')).exists():raise Refusal('phase already recorded')
    if len(list(self.manifests.glob('*.json')))>=self.capture_limit:raise Refusal('canonical phase capture bound')
    while True:
     self.check_time();want=min(self.chunk_size,self.archive_limit-count+1);pending=bytearray()
     while len(pending)<want:
      self.check_time();part=stream.read(want-len(pending))
      if not isinstance(part,bytes) or len(part)>want-len(pending):raise Refusal('reader violated bounded raw read')
      if not part:break
      pending+=part
     b=bytes(pending)
     if not b:break
     if len(b)>self.chunk_size or count+len(b)>self.archive_limit:raise Refusal('archive allowance refused before write')
     self.guard((len(chunks)+1)*128+len(canonical(phase))+4096)
     c={'sha256':digest(b),'bytes':len(b)};path=self.chunks/c['sha256']
     if path.exists() or path.is_symlink():self.chunk(c)
     else:self.put(b,path,'chunk')
     chunks.append(c);h.update(b);count+=len(b)
    members=self.members(chunks,count)
    m={'version':1,'state':'complete','acceptanceClaim':False,'phaseID':ident,'phase':phase,'chunks':chunks,'archiveBytes':count,'archiveSHA256':h.hexdigest(),'members':members,'sourceCatalogInstantEquivalenceClaim':False}
    self.hook('manifest-before-write');self.put(canonical(m),self.manifests/(ident+'.json'),'manifest');return m
  except (Exception,KeyboardInterrupt) as e:
   published=False
   if m is not None:
    try:published=regular_bytes(self.manifests/(ident+'.json'),len(canonical(m)))==canonical(m)
    except (OSError,Refusal):pass
   raise Refusal(str(e),{'state':'complete-but-caller-interrupted' if published else 'partial' if self.bytes_written>before else 'FAIL','reason':str(e),'archiveBytesReceived':count,'physicalWriteProgress':self.bytes_written-before,'completeManifestPublished':published,'newUnreferencedChunksRetained':True,'acceptanceClaim':False}) from e
 def receive_fd(self,fd,phase,seconds=30):
  """Finite POSIX pipe adapter; owns neither source fd nor producing process.

  Arbitrary receive(stream) callbacks must provide bounded reads themselves. This
  adapter polls readiness and cancellation; caller must also bound/retire producer.
  """
  if not 0<seconds<=60:raise Refusal('fd read bound must be at most60s')
  old=self.deadline;deadline=min(old,time.monotonic()+seconds) if old is not None else time.monotonic()+seconds;self.deadline=deadline
  store=self
  class Source:
   def read(_,n):
    while True:
     store.check_time()
     if select.select([fd],[],[],min(.05,max(0,deadline-time.monotonic())))[0]:return os.read(fd,n)
  try:return self.receive(Source(),phase)
  finally:self.deadline=old
 def verified(self,m):
  if m.get('state')!='complete' or m.get('acceptanceClaim') is not False or m.get('phaseID')!=self.phase(m['phase']):raise Refusal('manifest identity invalid')
  if not 0<m['archiveBytes']<=self.archive_limit or len(m['chunks'])>self.archive_limit+1:raise Refusal('manifest archive bound')
  h=hashlib.sha256();count=0
  for c in m['chunks']:b=self.chunk(c);h.update(b);count+=len(b)
  if count!=m['archiveBytes'] or h.hexdigest()!=m['archiveSHA256']:raise Refusal('whole archive/order mismatch')
  if self.members(m['chunks'],count)!=m['members']:raise Refusal('member census/hash mismatch')
 def reconstruct(self,m,out):
  try:
   if not isinstance(out,io.BytesIO) and getattr(out,'_guarded_store',None) is not self:raise Refusal('filesystem reconstruction must use reconstruct_file')
   self.verified(m)
   for c in m['chunks']:
    b=self.chunk(c);offset=0
    while offset<len(b):
     self.check_time();n=out.write(b[offset:])
     if not isinstance(n,int) or not 0<n<=len(b)-offset:raise Refusal('output short-write made no progress')
     offset+=n
  except (Exception,KeyboardInterrupt) as e:raise Refusal(str(e)) from e
 def reconstruct_file(self,m,destination):
  self.safe_dirs()
  destination=pathlib.Path(destination)
  if destination.absolute().resolve().parent!=self.root or destination.exists() or destination.is_symlink():raise Refusal('unsafe/existing reconstruction destination')
  try:self.verified(m)
  except Exception as e:raise Refusal(str(e)) from e
  self.guard(m['archiveBytes']);fd,name=tempfile.mkstemp(prefix='owned-',dir=str(self.temps));identity=os.fstat(fd)
  try:
   class Sink:
    _guarded_store=self
    def write(_,b):
     self.guard(len(b));n=self.writer(fd,b)
     if isinstance(n,int) and n>0:self.bytes_written+=n
     return n
   self.reconstruct(m,Sink());os.fsync(fd);self.guard(METADATA);os.link(name,str(destination),follow_symlinks=False)
  except (Exception,KeyboardInterrupt) as e:raise Refusal(str(e)) from e
  finally:
   os.close(fd);s=os.lstat(name)
   if (s.st_dev,s.st_ino)==(identity.st_dev,identity.st_ino):os.unlink(name)
