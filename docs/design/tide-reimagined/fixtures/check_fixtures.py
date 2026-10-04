#!/usr/bin/env python3
"""Validate design fixtures, not Kubernetes admission or runtime behavior.

Uses only the standard library. Reports the exact accepted/rejected inventory;
expectations are checked, so a negative case becoming accepted fails the audit.
"""
import json
from pathlib import Path

LIMITS = dict(depth=4, fanout=16, stages=64, tasks=256, declarations=32, edges=4096)


class Invalid(ValueError):
    pass


def require(condition, reason):
    if not condition:
        raise Invalid(reason)


def inspect(fixture):
    require(fixture['fixtureVersion'] == 1, 'FixtureVersion')
    nodes = {n['id']: n for n in fixture['nodes']}
    require(len(nodes) == len(fixture['nodes']), 'DuplicateIdentity')
    project = nodes['project']
    active = {key: n for key, n in nodes.items() if not n.get('superseded')}
    children = {key: [] for key in active}
    for key, n in active.items():
        require(n['namespace'] == project['namespace'], 'CrossNamespace')
        require(n['projectUID'] == project['uid'], 'CrossProject')
        if key == 'project':
            continue
        parent = active.get(n.get('parent'))
        require(parent is not None, 'ParentMissing')
        require(n['parentUID'] == parent['uid'], 'ParentUIDMismatch')
        children[parent['id']].append(key)
    # Ancestor walk independently catches containment cycles before DAG checks.
    depths, policies = {}, {}
    for key, n in active.items():
        chain, seen, cursor = [], set(), key
        while cursor != 'project':
            require(cursor not in seen, 'ContainmentCycle')
            seen.add(cursor)
            chain.append(active[cursor])
            cursor = active[cursor]['parent']
        depths[key] = sum(a['kind'] == 'Stage' for a in chain)
        require(depths[key] <= LIMITS['depth'], 'DepthExceeded')
        policy = {}
        ceilings = []
        for ancestor in [project] + list(reversed(chain)):
            authored = ancestor.get('policy', {})
            policy.update(authored)  # explicit False survives; absence inherits
            if 'executorConcurrency' in authored:
                ceilings.append(authored['executorConcurrency'])
        if ceilings:
            policy['executorConcurrency'] = min(ceilings)
        policies[key] = policy
    require(all(len(kids) <= LIMITS['fanout'] for kids in children.values()), 'FanoutExceeded')
    stages = sum(n['kind'] == 'Stage' for n in active.values())
    tasks = sum(n['kind'] == 'Task' for n in active.values())
    require(stages <= LIMITS['stages'], 'StageLimitExceeded')
    require(tasks <= LIMITS['tasks'], 'TaskLimitExceeded')
    for key, n in active.items():
        kinds = {active[k]['kind'] for k in children[key]}
        if n['kind'] == 'Stage':
            allowed = 'Stage' if n['childMode'] == 'stages' else 'Task'
            require(kinds <= {allowed}, 'ChildModeMismatch')
            if not children[key]:
                no_work = n.get('noWork', {})
                require(bool(no_work.get('reason')) and bool(no_work.get('evidenceRefs')), 'MissingNoWorkOutcome')
        elif n['kind'] == 'Project':
            require(kinds <= ({'Stage'} if n['topologyMode'] == 'stages' else {'Milestone'}), 'TopologyModeMismatch')
        elif n['kind'] in ('Milestone', 'Phase', 'Plan'):
            require(project['topologyMode'] == 'legacy', 'TopologyModeMismatch')
            require(kinds <= {{'Milestone': 'Phase', 'Phase': 'Plan', 'Plan': 'Task'}[n['kind']]}, 'LegacyChildMismatch')
        else:
            require(not kinds, 'TaskHasChildren')
    def descendants(key):
        result = {key}
        for child in children[key]:
            result.update(descendants(child))
        return result

    def leaves(key):
        return {n for n in descendants(key) if not children[n]}

    # Two event types preserve progressive planning: plan-ready is not accepted.
    # Include their causal links when rejecting cycles that cross both graphs.
    prerequisites = {(key, event): set() for key in active for event in ('plan', 'accepted')}
    for key, n in active.items():
        prerequisites[key, 'accepted'].add((key, 'plan'))
        prerequisites[key, 'accepted'].update((c, 'accepted') for c in children[key])
        if key != 'project':
            prerequisites[key, 'plan'].add((n['parent'], 'plan'))
    expanded = {g: set() for g in ('planningPrerequisites', 'executionDependencies')}
    for key, n in active.items():
        for graph in expanded:
            refs = n.get(graph, [])
            require(len(refs) <= LIMITS['declarations'], 'DeclarationLimitExceeded')
            seen = set()
            for ref in refs:
                target = ref['target']
                other = active.get(target['name'])
                require(other is not None, 'DependencyMissing')
                require(other['uid'] == target['uid'] and other['kind'] == target['kind'], 'DependencyUIDMismatch')
                require(ref['revision'] == other.get('revision', 1), 'DependencyRevisionMismatch')
                evidence = ref['evidence']
                require(evidence in ('plan', 'accepted'), 'DependencyEvidenceInvalid')
                require(evidence != 'plan' or other['kind'] == 'Stage', 'DependencyEvidenceInvalid')
                require(graph != 'executionDependencies' or evidence == 'accepted', 'DependencyEvidenceInvalid')
                identity = (target['name'], ref['revision'], evidence)
                require(identity not in seen, 'DuplicateDependency')
                seen.add(identity)
                if graph == 'planningPrerequisites':
                    prerequisites[key, 'plan'].add((target['name'], evidence))
                    targets = {target['name']} if evidence == 'plan' else leaves(target['name'])
                    expanded[graph].update((key, t, evidence) for t in targets)
                else:
                    # An execution gate on a Stage binds its descendants too.
                    for dependent in descendants(key):
                        prerequisites[dependent, 'accepted'].add((target['name'], 'accepted'))
                    expanded[graph].update((a, b) for a in leaves(key) for b in leaves(target['name']))
    edge_counts = {g: len(edges) for g, edges in expanded.items()}
    require(all(count <= LIMITS['edges'] for count in edge_counts.values()), 'EdgeLimitExceeded')
    remaining = set(prerequisites)
    while remaining:
        ready = {key for key in remaining if not (prerequisites[key] & remaining)}
        require(bool(ready), 'DependencyCycle')
        remaining -= ready
    for key, expected in fixture.get('policyExpected', {}).items():
        require(policies[key] == expected, 'PolicyExpectationMismatch')
    return dict(stages=stages, tasks=tasks, maxDepth=max(depths.values()),
                maxFanout=max(map(len, children.values())), edges=edge_counts)


def main():
    results = []
    for path in sorted(Path(__file__).parent.glob('*.json')):
        fixture = json.loads(path.read_text())
        expected = fixture['expected']
        try:
            counts = inspect(fixture)
        except Invalid as error:
            actual = dict(valid=False, reason=str(error))
        else:
            actual = dict(valid=True, **counts)
        matches = all(actual.get(key) == value for key, value in expected.items())
        results.append(dict(fixture=fixture['name'], passed=matches, actual=actual))
    report = dict(contract='stage-contract/1', executed=len(results),
                  passed=sum(r['passed'] for r in results), results=results,
                  coverage='Design topology/policy fixtures only; not API or runtime qualification')
    print(json.dumps(report, indent=2))
    return 0 if results and all(r['passed'] for r in results) else 1


if __name__ == '__main__':
    raise SystemExit(main())
