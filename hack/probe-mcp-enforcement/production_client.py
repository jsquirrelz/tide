"""Anonymous raw callers inside an owned Kind cluster. No model or paid API."""
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import ssl
import sys
import time
import urllib.error
import urllib.request

DATA = json.loads(Path('/secrets/grants.json').read_text())

def request(grant, method, params, target='a', authenticated=True, token=None):
    tls = ssl.create_default_context(cafile='/secrets/ca.crt')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=tls))
    headers={'Content-Type':'application/json',
            'Accept':'application/json, text/event-stream','MCP-Protocol-Version':'2025-11-25',
            'X-Tenant':'untrusted','X-Unlisted-Scope':'untrusted','Cookie':'untrusted=scope'}
    if authenticated: headers['Authorization']='Bearer '+(token or DATA['tokens'][grant])
    message = urllib.request.Request(f'https://gateway-{target}.mcp-ledger.svc.cluster.local:8443/mcp',
        data=json.dumps({'jsonrpc':'2.0','id':1,'method':method,'params':params}).encode(), headers=headers)
    try:
        response=opener.open(message,timeout=12)
    except urllib.error.HTTPError as error:
        response=error
    with response:
        raw=response.read(65537)
        assert len(raw)<=65536
        if raw.startswith((b'event:',b'data:')):
            raw=next(line[5:].strip() for line in raw.splitlines() if line.startswith(b'data:'))
        try: body=json.loads(raw)
        except ValueError: body={}
        return response.status, body


def call(grant, key='fact', target='a', params=None, authenticated=True, token=None):
    status, body = request(grant, 'tools/call', params or {'name':'docs_read','arguments':{'key':key}}, target, authenticated, token)
    return status==200 and 'result' in body and not body['result'].get('isError',False)

action=sys.argv[1]
if action=='ready':
    # Retry only this positive, non-debiting discovery readiness check. The
    # subsequent admission assertions must pass once, with no harness retries.
    for target in ('a','b'):
        deadline=time.monotonic()+25
        while time.monotonic()<deadline:
            try:
                status, body=request('normal','tools/list',{},target)
                if status==200 and [tool['name'] for tool in body.get('result',{}).get('tools',[])]==['docs_read']:
                    break
            except (urllib.error.URLError, TimeoutError):
                pass
            time.sleep(0.5)
        else: raise AssertionError('authenticated gateway discovery not ready')
    print(json.dumps({'check':'ready','passed':True,'gateways':2}))
elif action=='policy-ready':
    # Discovery does not invoke a tools/call-only processor. Require the actual
    # adapter's denial of invalid arguments; this never debits or forwards.
    for target in ('a','b'):
        deadline=time.monotonic()+25
        while time.monotonic()<deadline:
            status, body=request('normal','tools/call',{'name':'docs_read','arguments':{'key':42}},target)
            if status==200 and 'MCP admission denied' in json.dumps(body):
                break
            time.sleep(0.5)
        else:
            raise AssertionError('gateway-to-policy readiness failed: '+json.dumps(body))
    print(json.dumps({'check':'policy-ready','passed':True,'gateways':2}))
elif action=='mtls':
    import grpc
    from forward_fixture import Request
    message=Request(service_names=['docs'],method='tools/call',mcp_request=b'{"name":"read","arguments":{"key":"fact"}}',
        headers=[{'key':'authorization','value':('Bearer '+DATA['tokens']['normal']).encode()}]).SerializeToString()
    root=Path('/secrets/ca.crt').read_bytes()
    # This certificate chains to the same CA but has the worker URI, not the
    # configured gateway URI. TLS succeeds; application identity must deny it.
    credential=grpc.ssl_channel_credentials(root_certificates=root,private_key=Path('/secrets/tls.key').read_bytes(),
        certificate_chain=Path('/secrets/tls.crt').read_bytes())
    with grpc.secure_channel('policy-b.mcp-ledger.svc.cluster.local:9443',credential) as channel:
        result=channel.unary_unary('/agentgateway.dev.ext_mcp.ExtMcp/CheckRequest')(message,timeout=5)
        assert result.startswith(b'\x1a'), 'wrong service URI received pass'
    with grpc.secure_channel('policy-b.mcp-ledger.svc.cluster.local:9443',grpc.ssl_channel_credentials(root)) as channel:
        try:
            channel.unary_unary('/agentgateway.dev.ext_mcp.ExtMcp/CheckRequest')(message,timeout=3)
            raise AssertionError('missing client certificate accepted')
        except grpc.RpcError:
            pass
    print(json.dumps({'check':'mtls','passed':True}))
elif action=='base':
    assert not call('normal',authenticated=False), 'missing gateway bearer accepted'
    assert not call('normal',42), 'invalid argument forwarded'
    assert not call('normal',params={'name':'docs_read','arguments':{'key':'fact','extra':True}}), 'extra argument forwarded'
    assert not call('missing'), 'missing registration created by invocation'
    assert call('normal','positive'), 'positive control failed'
    with ThreadPoolExecutor(max_workers=32) as pool:
        results=list(pool.map(lambda n:call('burst','burst',target='a' if n%2==0 else 'b'),range(32)))
    assert sum(results)==2, 'shared finite budget failed'
    print(json.dumps({'check':'base','passed':True,'attempts':32,'admitted':sum(results)}))
elif action=='restarted':
    assert not call('burst',target='a') and not call('burst',target='b'), 'restart refilled grant'
    assert call('normal','after-restart',target='b'), 'remaining admission failed after restart'
    print(json.dumps({'check':'restarted','passed':True}))
elif action=='revoked':
    assert not call('revoked',target='a') and not call('revoked',target='b'), 'revoked grant passed'
    print(json.dumps({'check':'revoked','passed':True}))
elif action=='outage':
    assert not call('outage'), 'unavailable policy failed open'
    print(json.dumps({'check':'outage','passed':True}))
elif action=='exhaust-recovery':
    assert call('recovery','before-recovery',target='b')
    assert call('recovery','before-recovery',target='b')
    assert not call('recovery',target='b')
    print(json.dumps({'check':'exhaust-recovery','passed':True}))
elif action=='rotated':
    import base64
    import grpc
    from forward_fixture import Request
    old = DATA['oldTokens']['recovery']
    claims=json.loads(base64.urlsafe_b64decode(old.split('.')[1]+'==='))
    assert claims['nbf'] < time.time() < claims['exp']-2, 'old JWT expired before rotation test'
    for target in ('a','b'):
        assert not call('recovery', 'old-signing-key', target=target, token=old)
    def direct(token, certificate):
        root=Path('/secrets/ca.crt').read_bytes()
        credentials=grpc.ssl_channel_credentials(root_certificates=root,
            private_key=Path('/secrets/'+certificate+'.key').read_bytes(),
            certificate_chain=Path('/secrets/'+certificate+'.crt').read_bytes())
        message=Request(service_names=['docs'],method='tools/call',mcp_request=b'{"name":"read","arguments":{"key":"direct"}}',
            headers=[{'key':'authorization','value':('Bearer '+token).encode()}]).SerializeToString()
        with grpc.secure_channel('policy-b.mcp-ledger.svc.cluster.local:9443',credentials) as channel:
            return channel.unary_unary('/agentgateway.dev.ext_mcp.ExtMcp/CheckRequest')(message,timeout=4)
    # New mTLS identity bypasses gateway JWT verification: the adapter itself
    # must reject the still-unexpired old signing authority.
    assert direct(old,'peer').startswith(b'\x1a'), 'adapter trusted old signing key'
    try:
        direct(DATA['tokens']['recovery'],'old-peer')
        raise AssertionError('old same-URI gateway certificate accepted')
    except grpc.RpcError as error:
        assert error.code() == grpc.StatusCode.UNAVAILABLE, 'unexpected old-client failure'
    assert direct(DATA['tokens']['recovery'],'peer') == b'\x0a\x00', 'new adapter authority positive control failed'
    assert call('normal','after-recovery',target='a')
    assert call('normal','after-recovery',target='b')
    print(json.dumps({'check':'rotated','passed':True,'details':{'oldJWTGatewaysDenied':2,
        'oldJWTAdapterDenied':True,'oldClientSameURIDenied':True,'newClientAdapterPassed':True,'newGatewayCalls':2}}))
else:
    raise ValueError('unknown probe action')
