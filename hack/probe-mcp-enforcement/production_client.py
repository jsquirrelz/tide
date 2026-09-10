"""Anonymous raw callers inside an owned Kind cluster. No model or paid API."""
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import ssl
import sys
import urllib.error
import urllib.request

DATA = json.loads(Path('/secrets/grants.json').read_text())

def call(grant, key='fact', target='a', params=None, path='mcp'):
    tls = ssl.create_default_context(cafile='/secrets/ca.crt')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=tls))
    request = urllib.request.Request(f'https://gateway-{target}.mcp-ledger.svc.cluster.local:8443/{path}',
        data=json.dumps({'jsonrpc':'2.0','id':1,'method':'tools/call','params':params or {'name':'docs_read','arguments':{'key':key}}}).encode(),
        headers={'Authorization':'Bearer '+DATA['tokens'][grant], 'Content-Type':'application/json',
            'Accept':'application/json, text/event-stream','MCP-Protocol-Version':'2025-11-25',
            'X-Tenant':'untrusted','X-Unlisted-Scope':'untrusted','Cookie':'untrusted=scope'})
    try:
        response=opener.open(request,timeout=12)
    except urllib.error.HTTPError as error:
        response=error
    with response:
        raw=response.read(65537)
        assert len(raw)<=65536
        if raw.startswith((b'event:',b'data:')):
            raw=next(line[5:].strip() for line in raw.splitlines() if line.startswith(b'data:'))
        try: body=json.loads(raw)
        except ValueError: body={}
        return response.status==200 and 'result' in body and not body['result'].get('isError',False)

action=sys.argv[1]
if action=='mtls':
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
    assert not call('normal',path='stripped'), 'missing policy bearer accepted'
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
else:
    raise ValueError('unknown probe action')
