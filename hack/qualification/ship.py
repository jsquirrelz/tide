"""Plan, bake and pin the qualification shipping images.

  ship.py plan OUT   hash each role's inputs in OUT/source; a role whose hash
                     names a stored pin is reused, every other role is built
  ship.py bake OUT   print the bake definition for the roles the plan builds
  ship.py pin OUT    pin each built archive to its linux/amd64 manifest digest,
                     store it under its input hash, link reused pins, and write
                     OUT/ship.json

A role's input hash covers everything its image is made from: its Dockerfile
(base images are pinned there by digest), .dockerignore, the build settings
below, and either the Go source of every main-module package its binary
imports (with go.mod and go.sum, which pin every other module) or the files
under its declared directories. Over-inclusion only costs a rebuild; an input
that is missed would reuse a stale image, so a hash that cannot be computed
builds the role and stores nothing.
"""
import concurrent.futures, hashlib, io, json, os, pathlib, shutil, subprocess, sys, tarfile, time

# role, Dockerfile, Go main package or None, extra input directories
ROLES = [
    ('manager', 'Dockerfile', './cmd/manager', ()),
    ('credproxy', 'images/credproxy/Dockerfile', './cmd/credproxy', ()),
    ('push', 'images/tide-push/Dockerfile', './cmd/tide-push', ()),
    ('reporter', 'images/tide-reporter/Dockerfile', './cmd/tide-reporter', ()),
    ('import', 'images/tide-import/Dockerfile', './cmd/tide-import', ()),
    ('stub', 'images/stub-subagent/Dockerfile', './cmd/stub-subagent', ()),
    ('git-http', 'images/tide-git-http-server/Dockerfile', None, ('images/tide-git-http-server',)),
    ('dashboard', 'Dockerfile.dashboard', './cmd/dashboard', ('dashboard/web',)),
    ('worker', 'cmd/tide-langgraph-verifier/Dockerfile', None, ('cmd/tide-langgraph-verifier',)),
]
PLATFORM = 'linux/amd64'
# A fixed epoch makes the image config of a fully cached rebuild identical, so
# a reused pin and a rebuild of the same inputs name the same digest.
SOURCE_DATE_EPOCH = '0'
SPEC = json.dumps(dict(version=1, platform=PLATFORM, epoch=SOURCE_DATE_EPOCH), sort_keys=True)
GO_ENV = dict(GOOS='linux', GOARCH='amd64', CGO_ENABLED='0', GOFLAGS='-mod=readonly', GOWORK='off')
KEEP_PER_ROLE = 3


def sha(data):
    return hashlib.sha256(data).hexdigest()


def tree_files(src, rel):
    root = src / rel
    if not root.is_dir():
        raise FileNotFoundError(rel)
    return sorted(str(p.relative_to(src)) for p in root.rglob('*') if p.is_file() or p.is_symlink())


def go_files(src, main, run=subprocess.run):
    """Source files of every main-module package the binary imports, as Docker sees them."""
    out = run(['go', 'list', '-deps', '-json=ImportPath,Dir,GoFiles,CgoFiles,SFiles,EmbedFiles,Standard,Module', main],
              cwd=src, env={**os.environ, **GO_ENV}, capture_output=True, text=True, check=True).stdout
    files, decoder, i = [], json.JSONDecoder(), 0
    while i < len(out):
        if out[i].isspace():
            i += 1
            continue
        pkg, i = decoder.raw_decode(out, i)
        module = pkg.get('Module') or {}
        if pkg.get('Standard'):
            continue
        if not module.get('Main'):
            replace = module.get('Replace') or {}
            if not replace.get('Path', '').startswith(('.', '/')):
                continue  # a versioned module, pinned by go.sum
        d = pathlib.Path(pkg['Dir'])
        for f in pkg.get('GoFiles', []) + pkg.get('CgoFiles', []) + pkg.get('SFiles', []) + pkg.get('EmbedFiles', []):
            files.append(str((d / f).resolve().relative_to(src.resolve())))
    return sorted(set(files))


def role_inputs(src, dockerfile, main, dirs, run=subprocess.run):
    files = [dockerfile, '.dockerignore']
    if main:
        files += ['go.mod', 'go.sum', *go_files(src, main, run)]
    for d in dirs:
        files += tree_files(src, d)
    return sorted(set(files))


def input_hash(src, files):
    h = hashlib.sha256(SPEC.encode() + b'\n')
    for f in files:
        p = src / f
        data = os.readlink(p).encode() if p.is_symlink() else p.read_bytes()
        h.update(f'{f}\0{sha(data)}\n'.encode())
    return h.hexdigest()


def state_dir():
    return pathlib.Path(os.environ.get('TIDE_SHIP_STATE') or pathlib.Path.home() / '.cache/tide-ship')


def plan(out, run=subprocess.run, force=()):
    src, store, roles = out / 'source', state_dir(), {}

    def hashed(spec):
        role, dockerfile, main, dirs = spec
        try:
            return input_hash(src, role_inputs(src, dockerfile, main, dirs, run))
        except (OSError, ValueError, subprocess.CalledProcessError) as e:
            print(f'{role}: inputs unreadable, building without storing: {getattr(e, "stderr", None) or e}', file=sys.stderr)
            return None

    with concurrent.futures.ThreadPoolExecutor() as pool:
        digests = list(pool.map(hashed, ROLES))
    for (role, *_), digest in zip(ROLES, digests):
        stored = store / role / digest if digest else None
        reuse = bool(stored and (stored / 'pin.json').is_file() and (stored / 'image.oci.tar').is_file()
                     and role not in force and 'all' not in force)
        roles[role] = dict(inputHash=digest, reuse=reuse)
    rev = (out / 'REV').read_text().strip()
    (out / 'plan.json').write_text(json.dumps(dict(rev=rev, roles=roles), indent=1, sort_keys=True))
    for role, r in roles.items():
        print(role, 'reuse' if r['reuse'] else 'build', (r['inputHash'] or 'unhashed')[:12])
    return roles


def bake(out):
    p = json.loads((out / 'plan.json').read_text())
    dockerfiles = {role: df for role, df, _, _ in ROLES}
    targets = {}
    for role, r in p['roles'].items():
        if r['reuse']:
            continue
        targets[role] = dict(context='source', dockerfile=dockerfiles[role], platforms=[PLATFORM],
                             args=dict(SOURCE_DATE_EPOCH=SOURCE_DATE_EPOCH),
                             output=[f'type=oci,dest=build/{role}.oci.tar,name=docker.io/library/tide-candidate-{role}:{p["rev"][:12]}'])
    return dict(group=dict(default=dict(targets=sorted(targets))), target=targets)


def pin_archive(archive, dest, role):
    """Write dest as an OCI layout naming only the linux/amd64 manifest by digest; return (image, configID)."""
    with tarfile.open(archive) as t:
        def read(d):
            b = t.extractfile('blobs/' + d.replace(':', '/')).read()
            if 'sha256:' + sha(b) != d:
                raise ValueError(f'{role}: blob {d} does not match its digest')
            return b
        top, = json.load(t.extractfile('index.json'))['manifests']
        if 'index' in top['mediaType']:
            top, = [m for m in json.loads(read(top['digest']))['manifests']
                    if m.get('platform', {}).get('os') == 'linux' and m['platform'].get('architecture') == 'amd64']
        manifest = json.loads(read(top['digest']))
        config = json.loads(read(manifest['config']['digest']))
        if (config['os'], config['architecture']) != ('linux', 'amd64'):
            raise ValueError(f'{role}: image is not linux/amd64')
        image = f"docker.io/library/tide-candidate-{role}@{top['digest']}"
        keep = {top['digest'], manifest['config']['digest'], *(l['digest'] for l in manifest['layers'])}
        index = dict(schemaVersion=2, mediaType='application/vnd.oci.image.index.v1+json',
                     manifests=[dict(mediaType=top['mediaType'], digest=top['digest'], size=top['size'],
                                     platform=dict(architecture='amd64', os='linux'),
                                     annotations={'io.containerd.image.name': image, 'org.opencontainers.image.ref.name': image})])
        with tarfile.open(dest, 'x') as o:
            for name, data in [('oci-layout', b'{"imageLayoutVersion":"1.0.0"}'), ('index.json', json.dumps(index).encode())]:
                i = tarfile.TarInfo(name); i.size = len(data); o.addfile(i, io.BytesIO(data))
            for d in sorted(keep):
                data = read(d); i = tarfile.TarInfo('blobs/' + d.replace(':', '/')); i.size = len(data); o.addfile(i, io.BytesIO(data))
    return image, manifest['config']['digest']


def verify_pinned(archive, image, config_id):
    """Re-read a stored pin: its single manifest is the pinned digest and every blob matches its digest."""
    with tarfile.open(archive) as t:
        top, = json.load(t.extractfile('index.json'))['manifests']
        digests = {m.name[len('blobs/'):].replace('/', ':', 1): m for m in t.getmembers() if m.name.startswith('blobs/')}
        for d, m in digests.items():
            if 'sha256:' + sha(t.extractfile(m).read()) != d:
                raise ValueError(f'{archive}: blob {d} does not match its digest')
        manifest = json.loads(t.extractfile(digests[top['digest']]).read())
    if image.split('@')[1] != top['digest'] or manifest['config']['digest'] != config_id:
        raise ValueError(f'{archive}: stored pin does not name {image}')


def link(src, dest):
    try:
        os.link(src, dest)
    except OSError:
        shutil.copyfile(src, dest)


def pin(out):
    p, store = json.loads((out / 'plan.json').read_text()), state_dir()
    (out / 'pins').mkdir(exist_ok=True)
    result = {}
    for role, r in p['roles'].items():
        digest = r['inputHash']
        stored = store / role / digest if digest else None
        if r['reuse']:
            meta = json.loads((stored / 'pin.json').read_text())
            verify_pinned(stored / 'image.oci.tar', meta['image'], meta['configID'])
            os.utime(stored / 'pin.json')
        else:
            built = out / 'build' / f'{role}.oci.tar'
            if stored:
                tmp = store / role / f'.{digest}.{os.getpid()}'
                shutil.rmtree(tmp, ignore_errors=True); tmp.mkdir(parents=True)
                image, config_id = pin_archive(built, tmp / 'image.oci.tar', role)
                meta = dict(image=image, configID=config_id, inputHash=digest, builtFrom=p['rev'],
                            builtAt=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()))
                (tmp / 'pin.json').write_text(json.dumps(meta, sort_keys=True))
                shutil.rmtree(stored, ignore_errors=True); tmp.rename(stored)
            else:
                image, config_id = pin_archive(built, out / 'pins' / f'{role}.oci.tar', role)
                meta = dict(image=image, configID=config_id, inputHash=None, builtFrom=p['rev'])
            built.unlink()
        if stored:
            link(stored / 'image.oci.tar', out / 'pins' / f'{role}.oci.tar')
        with (out / 'pins' / f'{role}.pin').open('x') as f:
            json.dump(dict(image=meta['image'], configID=meta['configID']), f, sort_keys=True)
        result[role] = dict(image=meta['image'], configID=meta['configID'], inputHash=digest,
                            builtFrom=meta['builtFrom'], reused=r['reuse'])
        print(role, 'reused' if r['reuse'] else 'built', meta['image'].split('@')[1], 'from', meta['builtFrom'][:12])
    (out / 'ship.json').write_text(json.dumps(dict(rev=p['rev'], roles=result), indent=1, sort_keys=True))
    prune(store)
    return result


def prune(store, keep=KEEP_PER_ROLE):
    """Keep the most recently built or reused pins of each role."""
    for role, *_ in ROLES:
        entries = [d for d in (store / role).glob('*') if (d / 'pin.json').is_file()] if (store / role).is_dir() else []
        for d in sorted(entries, key=lambda d: (d / 'pin.json').stat().st_mtime, reverse=True)[keep:]:
            shutil.rmtree(d)


def main(argv):
    if len(argv) != 3 or argv[1] not in ('plan', 'bake', 'pin'):
        sys.exit(__doc__)
    out = pathlib.Path(argv[2]).resolve()
    if argv[1] == 'plan':
        plan(out, force=set(filter(None, os.environ.get('TIDE_SHIP_FORCE', '').split(','))))
    elif argv[1] == 'bake':
        print(json.dumps(bake(out), indent=1, sort_keys=True))
    else:
        pin(out)


if __name__ == '__main__':
    main(sys.argv)
