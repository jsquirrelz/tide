"""Observe actual Pod replacement; Pod labels do not select Deployments."""
import json


def pod_uids(kube, name):
    pods = json.loads(kube('get', 'pods', '-l', 'app='+name, '-o', 'json'))['items']
    return {pod['metadata']['uid'] for pod in pods}


def restart(kube, names):
    before = {name: pod_uids(kube, name) for name in names}
    assert all(len(uids) == 1 for uids in before.values()), 'restart requires one existing Pod per path'
    for name in names:
        kube('rollout', 'restart', 'deployment/'+name)
        kube('rollout', 'status', 'deployment/'+name, '--timeout=60s', timeout=70)
    after = {name: pod_uids(kube, name) for name in names}
    assert all(len(after[name]) == 1 and before[name].isdisjoint(after[name]) for name in names), 'restart did not replace every Pod'
    return {'replacedPods': len(names)}
