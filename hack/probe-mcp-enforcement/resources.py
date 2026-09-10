"""Measure bounded component load; this is not controller capacity evidence."""
from concurrent.futures import ThreadPoolExecutor
import json
import time


def check_capture(rows, client, spent):
    counts = {}
    for row in rows:
        key = row['params']['arguments']['key']
        counts[key] = counts.get(key, 0) + 1
    bursts = [client['single'], *client['aggregate']]
    attempts = [request for burst in bursts for request in burst['requests']]
    keys = {request['key'] for request in attempts}
    assert len(keys) == len(attempts), 'ambiguous resource request identities'
    approved = keys | {'positive', 'burst', 'after-restart', 'before-recovery', 'after-recovery',
                      'large', 'deadline', 'upstream-error', 'resource-positive'}
    assert set(counts) <= approved, 'unexpected upstream arguments'
    assert all(counts.get(key) == count for key, count in {'positive': 1, 'burst': 2, 'after-restart': 1}.items())
    for request in attempts:
        count = counts.get(request['key'], 0)
        assert count <= 1, 'a resource attempt forwarded more than once'
        if request['completed']:
            assert count == 1, 'successful resource request never reached upstream'
        elif request['status'] != 504:
            assert count == 0, 'denied resource request reached upstream'
    slow = [row for row in rows if row['params']['arguments']['key'].startswith('slow')]
    assert len(slow) <= spent <= 64, 'upstream forwards exceeded durable admissions'
    assert slow and max(row['active'] for row in slow) <= 32, 'aggregate upstream concurrency exceeded frontend allocation'
    assert max(row['active'] for row in slow if row['params']['arguments']['key'].startswith('slow-single-')) <= 16
    for key in ('large', 'deadline', 'upstream-error', 'resource-positive'):
        assert counts.get(key, 0) == 1, 'bounds call retried or not forwarded: '+key
    assert all(len(key) < 100 for key in counts), 'oversized input forwarded'
    assert not any(key in counts for key in ('old-signing-key', 'old-connection', 'direct'))
    assert counts.get('before-recovery') == 2 and counts.get('after-recovery') == 2
    expected = 4 + 4 + len(slow) + 4
    assert len(rows) == expected, 'unexpected upstream forward count'
    for row in rows:
        headers = {key.lower(): value for key, value in row['headers'].items()}
        assert headers.get('authorization') == 'Bearer anonymous-fixture'
        assert headers.get('x-tenant') == 'approved'
        assert 'cookie' not in headers and 'x-unlisted-scope' not in headers
    return {'upstreamCalls': len(rows), 'slowPeak': max(row['active'] for row in slow),
            'resourceForwards': len(slow), 'resourceSpent': spent,
            'resourceCompleted': sum(request['completed'] for request in attempts),
            'timedOutForwards': sum(counts.get(request['key'], 0) for request in attempts if request['status'] == 504),
            'unforwardedDebits': spent-len(slow)}


def run(kube, record, evidence):
    selector = 'role in (gateway,policy)'
    before = json.loads(kube('get', 'pods', '-l', selector, '-o', 'json'))['items']
    assert len(before) == 4
    identities = {pod['metadata']['uid'] for pod in before}
    for pod in before:
        assert len(pod['spec']['containers']) == 1
        assert pod['spec']['containers'][0]['resources']['limits'] == {'cpu': '1', 'memory': '256Mi'}
    samples = []
    # Sample the kubelet for the owned node while the checked future executes
    # real calls. Do not query metrics from a default context or another cluster.
    node = before[0]['spec']['nodeName']
    with ThreadPoolExecutor(max_workers=1) as pool:
        future = pool.submit(kube, 'exec', 'deployment/caller', '--', 'python', '/source/resource_client.py', 'resources', timeout=90)
        while True:
            summary = json.loads(kube('get', '--raw', '/api/v1/nodes/'+node+'/proxy/stats/summary', timeout=10))
            sample = {'seconds': time.monotonic(), 'pods': []}
            for pod in summary['pods']:
                if pod['podRef']['uid'] in identities:
                    sample['pods'].append({'uid': pod['podRef']['uid'], 'name': pod['podRef']['name'],
                        'memoryBytes': pod.get('memory', {}).get('workingSetBytes'),
                        'cpuNanoCores': pod.get('cpu', {}).get('usageNanoCores')})
            samples.append(sample)
            if future.done():
                break
            time.sleep(0.5)
        result = json.loads(future.result())
    (evidence/'resource-client.json').write_text(json.dumps(result, indent=2))
    compact = {key: value for key, value in result.items() if key not in ('check', 'passed', 'single', 'aggregate')}
    compact['bursts'] = [{key: value for key, value in burst.items() if key != 'requests'}
                        for burst in [result['single'], *result['aggregate']]]
    record('http2-resource-client', result['passed'], **compact)
    (evidence/'resource-samples.json').write_text(json.dumps(samples, indent=2))
    peaks = {}
    for sample in samples:
        for pod in sample['pods']:
            if pod['memoryBytes'] is not None:
                peaks[pod['uid']] = max(peaks.get(pod['uid'], 0), pod['memoryBytes'])
    after = json.loads(kube('get', 'pods', '-l', selector, '-o', 'json'))['items']
    record('resource-stable-pods-no-restarts', {pod['metadata']['uid'] for pod in after} == identities and
        all(container['restartCount'] == 0 for pod in after for container in pod['status']['containerStatuses']))
    record('resource-sampled-memory-below-container-limits', set(peaks) == identities and all(0 < value < 256*1024*1024 for value in peaks.values()),
           sampledPeakSumBytes=sum(peaks.values()), peakBytes=sorted(peaks.values()), samples=len(samples),
           scope='kubelet working-set samples; not a hard RSS high-watermark or production capacity proof')
    # The timeout case continues remote work for two seconds after gateway
    # return. Let it finish before reading final capture/collector evidence.
    time.sleep(3)
    capture = kube('exec', 'deployment/upstream', '--', 'cat', '/evidence/capture.jsonl')
    (evidence/'capture-complete.jsonl').write_text(capture)
    rows = [json.loads(line) for line in capture.splitlines()]
    entries = json.loads(kube('get', 'mcpgrants', '-o', 'json'))['items']
    grants = json.loads((evidence/'recovered/grants.json').read_text())
    resource = next(entry for entry in entries if entry['metadata']['name'] == grants['names']['resource'])
    (evidence/'resource-ledger.json').write_text(json.dumps(resource, indent=2))
    details = check_capture(rows, result, resource.get('status', {}).get('spent', 0))
    record('resource-and-recovery-exact-upstream-capture', True, **details)
