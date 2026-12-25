#!/usr/bin/env python3
"""Live A06/A07 and billing-halt failure qualification through the shipping chart and the `tide` CLI.

Import and the default command are inert. `execute` needs an explicit cluster
identity and refuses to run when it does not match. No model is called: every
role talks to the reviewed deterministic endpoint from ../stage-cpu-comparison,
extended by fault_server.py in this directory. Faults are real: a Job deleted
by UID, the manager Pod deleted by UID, rules removed from and restored to the
manager ClusterRole this run installed, a transport reset and a provider's
out-of-credit response by the fixture. See README.md.
"""
import argparse
import base64
import calendar
import contextlib
import hashlib
import importlib.util
import json
import pathlib
import re
import secrets
import signal
import sys
import threading
import time
import traceback

# The shared packages are content addressed, so importing them must leave no trace.
sys.dont_write_bytecode = True
HERE = pathlib.Path(__file__).resolve().parent
_spec = importlib.util.spec_from_file_location('rollback_qualify', HERE.parent / 'stage-rollback-qualification/qualify.py')
base = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(base)
shared = base.shared
_spec = importlib.util.spec_from_file_location('failure_fixture', HERE / 'fault_server.py')
fixture = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(fixture)

Failure, Unavailable = base.Failure, base.Unavailable
ROLES = base.ROLES
# The exclusive procedures' budgets are about 2-3x what each wait took in a passing run with 45 s
# Stage steps. The concurrent waits' budgets and the run deadline are derived from MEASURED below.
# A wait that names its Project also fails once that Project's work stops changing for STALL_SECONDS (base.progress).
FIRST_CHECK_SECONDS = 360  # apply, planner, executors, then a check Pod runs: about three steps
STEP_SECONDS = 180  # one Job or one reconcile, across at most one manager restart
OUTCOME_SECONDS = 240  # one check or evaluation, then the acceptance or outcome it decides
# A released check exits in seconds. A lost release ends after 4 held rounds of 45 s.
HELD_EXIT_SECONDS = 180
SETTLE_SECONDS = 240
STALL_SECONDS = base.STALL_SECONDS
ROLLOUT_SECONDS = 180
# Longer than the controllers' 30 second poll, so a suppressed write had at
# least one complete opportunity to appear. Bound to that backstop:
# --quiet-seconds shrinks it once no controller relies on a periodic requeue.
QUIET_SECONDS = 40
TOURNAMENT = dict(enabled=True, n=2, panel=dict(k=2, seats=[dict(lens='scope'), dict(lens='risk')],
                                                reduce=dict(strategy='dominance', minSuccess=1)))
# Each tournament round is N candidates, N*K seats and one merge.
ROUND_JOBS = TOURNAMENT['n'] * (1 + TOURNAMENT['panel']['k']) + 1
DEFAULT_INFRASTRUCTURE_ATTEMPTS = 3
# A06 and A07-accept each withdraw a manager status permission that every other
# Project's progress needs, so each runs alone. billing-halt runs alone too: its quiet window
# counts Jobs, and another procedure's restart would reach into it. The rest run together.
EXCLUSIVE = ('a06', 'a07-accept', 'billing-halt')
# Concurrent procedures share the fixture endpoint. Its reviewed 3 slots would
# queue their Jobs behind held fault windows.
ENDPOINT_SLOTS = 8
# Measured on failure-1 (87f2057a) from Job timestamps, condition times and events. Every budget
# and hold span below is derived from this one table; see README.md Budgets.
MEASURED = dict(
    B=30,  # apply -> first planner Job (20-28 s)
    S=140,  # Job created -> next dependent Job created, maximum of 13 samples
    S_median=84,
    A=61,  # check or outcome complete -> acceptance, maximum
    G=110,  # executor exit -> dependent check Job created, under concurrency
    C=47,  # unheld check created -> complete
    X=10,  # released hold -> exit
    R=110,  # what one manager restart adds to a straddling step (133 and 194 s against a median 84 s)
    T=644,  # a tournament round: 7 x S_median + (S - S_median)
    O_alone=13,  # last child accepted -> outcome Job created, one Project alone
    O_contended=310,  # the same under four Projects: DEFECT-DERIVED (outcome dispatch starvation)
    F=112,  # final accounting
    P0=580,  # preflight -> the concurrent start
    restart=19,  # manager Pod deleted -> new Pod Ready and leading (13-19 s)
    # Hard bounds, added unscaled: one restart from its turn to the new Pod leading, and the turn
    # wait, in which the two other restarting procedures can each restart first.
    RESTART_SECONDS=120,
    TURN_SECONDS=240,
)
RESTART_SECONDS, TURN_SECONDS = MEASURED['RESTART_SECONDS'], MEASURED['TURN_SECONDS']
POLL_SECONDS = 4
TURN_SLICE_SECONDS = 1
# How many requests each hold holds: a check's rounds and its verdict, an executor's reads, its write
# and its final reply. The last one is the hold's own end; the rounds before it each run out by themselves.
HELD_REQUESTS = {**{k + '.check': t.check_rounds + 1 for k, t in fixture.TASKS.items() if t.check_hold},
                 **{k + '.executor': t.executor_reads + 2 for k, t in fixture.TASKS.items() if t.executor_hold}}
# Each concurrent-group hold lasts 17 held requests of the fixture's 45 s.
HOLD_LIFETIME_SECONDS = 17 * fixture.HOLD_SECONDS
# A receipt read retries against the current manager Pod for this long, then fails closed.
RECEIPT_SECONDS = 120
LEASE = 'tide-controller-leader.tideproject.k8s'
_M = MEASURED
# Span from a hold's first held request to its release, or for right.check to the restart's delete.
HOLD_SPANS = {
    'left.executor': _M['S'] + 2 * _M['R'] + 30,
    'early.executor': _M['S'] + 3 * _M['R'] + 30,
    'late.check': _M['X'] + _M['G'] + _M['C'] + _M['A'] + 3 * _M['R'],
    'right.check': POLL_SECONDS + _M['X'] + _M['G'] + _M['C'] + _M['A'] + 2 * _M['R'] + TURN_SECONDS + POLL_SECONDS,
}


def ceil30(value):
    return int(-(-value // 30) * 30)


# Contradictions and the stall bound decide every wait; these budgets only end work that keeps
# moving but never finishes. Each is ceil30(1.5 x the sum of its components at their measured
# maxima). The R terms are the other procedures' restarts that can land inside the wait (K), plus
# one for the first wait after the procedure's own restart.
OUTCOME_POLICIES = {'alone': 'O_alone', 'contended-defect': 'O_contended'}
# Where a07-relay restarts is the human's decision, named on every live run. Only option A is implemented:
# restart at retry-prepared with a recorded subPoint. Option B (a relay.check hold and a second, pre-bind
# restart case) would need its own hold, restart case and budgets before it could be named here.
RELAY_OPTIONS = ('A',)
K = {'a07-relay': 2, 'a07-merge': 2, 'a07-stale': 3, 'a07-repair': 2, 'billing-halt': 0}


def restarts(procedure, *components, own=False):
    """A wait's components and the R of every restart that can land inside it."""
    return components + ('R',) * (K[procedure] + own)


COMPONENTS = {
    ('a07-relay', 'relay retry'): restarts('a07-relay', 'B', 'S', 'S', 'S'),
    ('a07-relay', 'relay acceptance'): restarts('a07-relay', 'S', 'A', own=True),
    ('a07-relay', 'Project acceptance'): restarts('a07-relay', 'O', 'S', 'A'),
    ('a07-relay', 'quiet a07-relay'): restarts('a07-relay', 'S'),
    ('a07-merge', 'first sibling acceptance'): restarts('a07-merge', 'B', 'S', 'S', 'S', 'S', 'X', 'A'),
    ('a07-merge', 'integration conflict'): restarts('a07-merge', 'X', 'S', own=True),
    ('a07-merge', 'quiet a07-merge'): restarts('a07-merge', 'S'),
    ('a07-stale', 'early acceptance'): restarts('a07-stale', 'B', 'S', 'S', 'S', 'S', 'X', 'A'),
    ('a07-stale', 'stale base'): restarts('a07-stale', 'X', 'S'),
    ('a07-stale', 'quiet a07-stale'): restarts('a07-stale', 'S'),
    ('a07-repair', 'tournament repair'): restarts('a07-repair', 'B', 'S', 'S', 'S', 'S', 'T', 'A', 'A', 'O', 'S'),
    ('a07-repair', 'repair acceptance'): restarts('a07-repair', 'T', 'S', 'S', 'S', 'A', 'A', 'O', own=True),
    ('a07-repair', 'repair exhaustion'): restarts('a07-repair', 'O', 'S', 'A'),
    ('a07-repair', 'quiet a07-repair'): restarts('a07-repair', 'S'),
    ('billing-halt', 'billing fault window'): restarts('billing-halt', 'B', 'S', 'S', 'S'),
    ('billing-halt', 'held work acceptance'): restarts('billing-halt', 'S', 'S', 'S', 'A'),
}
# Each procedure's own path, every restart counted once (its own and K others), then final accounting.
PATHS = {
    'a07-repair': ('B', 'S', 'S', 'S', 'S', 'T', 'A', 'A', 'O', 'S', 'T', 'S', 'S', 'S', 'A', 'A', 'O', 'O', 'S', 'A', 'S', 'R', 'R', 'R', 'F'),
    'a07-relay': ('B', 'S', 'S', 'S', 'S', 'A', 'O', 'S', 'A', 'S', 'R', 'R', 'R', 'F'),
    'a07-merge': ('B', 'S', 'S', 'S', 'S', 'X', 'A', 'X', 'S', 'S', 'R', 'R', 'R', 'F'),
    'a07-stale': ('B', 'S', 'S', 'S', 'S', 'X', 'A', 'X', 'S', 'S', 'R', 'R', 'R', 'F'),
    'billing-halt': ('B', 'S', 'S', 'S', 'X', 'A', 'X', 'A', 'S', 'S', 'S', 'S', 'A', 'F'),
}
RESTARTING = ('a07-relay', 'a07-merge', 'a07-repair')
# What each wait took in failure-1, which every concurrent budget must exceed by half.
MEASURED_WAITS = {('a07-relay', 'relay retry'): 256, ('a07-merge', 'first sibling acceptance'): 456,
                  ('a07-stale', 'early acceptance'): 443, ('a07-relay', 'relay acceptance'): 46,
                  ('a07-stale', 'stale base'): 36, ('a07-repair', 'repair exhaustion'): 380}
# An outcome dispatched later than this after its last child's acceptance is reported (4 x O_alone, rounded up).
OUTCOME_LATENCY_SECONDS = 60


def measured(names, policy):
    values = dict(MEASURED, O=MEASURED[OUTCOME_POLICIES[policy]])
    return sum(values[n] for n in names)


def budget(procedure, label, policy='alone'):
    return ceil30(1.5 * measured(COMPONENTS[procedure, label], policy))


def critical_path(procedure, policy='alone'):
    return 1.5 * measured(PATHS[procedure], policy) + (TURN_SECONDS + RESTART_SECONDS if procedure in RESTARTING else 0)


def total_seconds(policy='alone', procedures=()):
    """The run deadline: preflight to the concurrent start, then repair's critical path and one full restart bound.

    P0 was measured before billing-halt existed, so a run that selects it adds that procedure's own path.
    """
    alone = critical_path('billing-halt', policy) if 'billing-halt' in procedures else 0
    return ceil30(MEASURED['P0'] + alone + critical_path('a07-repair', policy))


TOTAL_SECONDS = total_seconds()
# Which procedure owns each fixture hold. Teardown and the run-end release touch only these.
HOLDS = {
    'a06': ('blocked.check', 'sibling.executor', 'unknown.executor'),
    'a07-accept': ('gate.check',),
    'a07-merge': ('left.executor', 'right.check'),
    'a07-stale': ('early.executor', 'late.check'),
    'a07-relay': (),
    'a07-repair': (),
    'billing-halt': ('alpha.executor', 'beta.executor', 'gamma.executor'),
}
# What each concurrent hold's release waits on, as its procedure's snapshot shows it: an unheld
# executor settled, an unheld check started or settled, a Task accepted, or the procedure's own
# restart. No release waits on held work or on another procedure.
RELEASE_AFTER = {
    'left.executor': ('right.executor', 'right.check-start'),
    'early.executor': ('late.executor', 'late.check-start'),
    'late.check': ('early.check', 'early.acceptance'),
    'right.check': ('left.acceptance', 'restart'),
}
PREREQUISITE_HOLDS = ('task acceptance receipt absent', 'accepted Task requires authoritative observed execution')
RECEIPT_FILES = {'stage-planner-settlements': 'planner-settlement.json', 'stage-outcome-settlements': 'outcome-settlement.json',
                 'task-settlements': 'settlement.json', 'task-check-settlements': 'check-settlement.json'}
RESOLUTION = 'tideproject.k8s/stage-verify-resolution'
BILLING_RESUMED_AT = 'tideproject.k8s/billing-resumed-at'
# How a Task reports that an ancestor Stage's executor limit is full, and that the Project halt holds it.
CAPACITY_FULL = 'executor concurrency is full'
BILLING_HOLD = 'BillingHalt execution hold'
# The marks credproxy and the worker each leave when the fixture's plain provider response crosses them.
CREDPROXY_CONTAINER = 'tide-credproxy'
CREDPROXY_MARK = 'billing-halt: /openai billing/quota exhaustion detected at credproxy (status=429)'
WORKER_MARK = 'billing-halt:'

PROCEDURES = {
    'a06': ('a06-failure', 'FAILURE_A06_ROOT', None, (
        'unknown-executor', 'status-denied', 'restart-while-denied', 'rbac-restored', 'blocked-hold', 'sibling-progress',
        'stale-resume-refused', 'exact-resume', 'sibling-accepted', 'failed-executor', 'dependent-held',
        'blocked-unaccepted', 'no-duplicate-executions', 'exact-settlement')),
    'a07-relay': ('a07-relay', 'FAILURE_A07_RELAY_ROOT', None, (
        'retry-prepared', 'restart', 'retry-accepted', 'fault-injected', 'no-duplicate-executions', 'exact-settlement')),
    'a07-repair': ('a07-repair', 'FAILURE_A07_REPAIR_ROOT', None, (
        'repairable', 'restart', 'repair-accepted', 'bounded-exhaustion', 'tournament-rounds', 'no-duplicate-executions',
        'exact-settlement')),
    'a07-merge': ('a07-merge', 'FAILURE_A07_MERGE_ROOT', None, (
        'one-accepted', 'restart', 'conflict-held', 'no-duplicate-executions', 'exact-settlement')),
    'a07-stale': ('a07-stale', 'FAILURE_A07_STALE_ROOT', 1, (
        'early-accepted', 'stale-base-recheck', 'no-duplicate-executions', 'exact-settlement')),
    'a07-accept': ('a07-accept', 'FAILURE_A07_ACCEPT_ROOT', None, (
        'status-denied', 'restart-while-denied', 'rbac-restored', 'accepted-once', 'project-accepted',
        'no-duplicate-executions', 'exact-settlement')),
    'billing-halt': ('billing-halt', 'FAILURE_BILLING_ROOT', None, (
        'work-in-flight', 'billing-halted', 'provider-exhausted', 'running-settled', 'quiet-while-halted', 'wrong-uid-refused',
        'exact-resume', 'held-work-completed', 'exhausted-attempt-final', 'no-duplicate-executions', 'exact-settlement')),
}


# ----------------------------------------------------------- contradictions
#
# A wait fails at once when its own Project shows a state from which its success can no
# longer follow. Only status of the wait's own Project's objects and the driver's own
# records are read, never a manager log. A rule is a condition rule (selector, key,
# condition types, reasons) or a state rule ('state', label, test(snapshot, uid, ctx)).

TASK_TYPES = ('StageReady', 'StageCheckReady')
# Each of these leaves a Task or Stage short of the success its wait expects.
U = ('TaskExecutorFailed', 'TaskExecutorUnknown', 'TaskCheckUnknown', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskIntegrationIncomplete',
     'TaskIntegrationRecheckExhausted', 'TaskCheckRepairable', 'StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairExhausted',
     'StageRepairApprovalRequired', 'StageRepairDisabled', 'StageVerificationBlocked')
TOUR, BOUND = 'FAILURE_A07_TOUR', 'FAILURE_A07_BOUND'
LANE = 'FAILURE_BILLING_LANE'
LANE_TASKS = tuple(fixture.GOALS[LANE][1])


def on_task(key, *reasons):
    return ('task', key, TASK_TYPES, reasons)


def on_stage(goal, *reasons):
    return ('stage', goal, ('Ready',), reasons)


def on_root(*reasons):
    return ('root', None, ('Ready',), reasons)


def when(label, test):
    return ('state', label, test)


def check_of(s, uid, key):
    return execution(task_named(s, uid, key), 'stageCheckExecution')


def work_of(s, uid, key):
    return execution(task_named(s, uid, key), 'stageExecution')


def settled(e):
    return identity(e) if e and e.get('settled') is True else None


def accepted_on_first(s, uid, key):
    e = check_of(s, uid, key)
    return identity(e) if task_accepted(task_named(s, uid, key)) and e and e['attempt'] == 1 else None


def owned_jobs(s, uid):
    return {j['metadata']['uid'] for j in project_jobs(s, dict(metadata=dict(uid=uid)))}


def started_since(s, uid, c):
    """Executions and Jobs of the Project that did not exist when the driver switched the provider off."""
    b = c['billing']
    if 'jobs' not in b:
        return None
    found = dict(executions=sorted(set(base.executions(s, uid)) - set(b['executions'])), jobs=sorted(owned_jobs(s, uid) - set(b['jobs'])))
    return found if any(found.values()) else None


def halt_lifted(s, uid, c):
    halt = next((status_of(p, 'BillingHalt') for p in s['Project'] if p['metadata']['uid'] == uid), {})
    return halt if c['billing'].get('halted') and halt.get('status') != 'True' else None


def ended_badly(s, uid, keys):
    """The first of these Tasks whose executor settled without completing."""
    return next((dict(task=k, **e) for k in keys for e in [settled(work_of(s, uid, k))] if e and e['state'] != 'Completed'), None)


def refused_again(s, uid, c):
    key = c['billing']['exhausted']
    e = work_of(s, uid, key)
    return identity(e) if e and e['id'] != c['billing']['before']['id'] or task_accepted(task_named(s, uid, key)) else None


def admitted_first(stage):
    return stage_accepted(stage) and stage['status'].get('admittedRevision', {}).get('key', {}).get('revision') == 1


# Every wait; a wait missing here runs without contradictions and a test fails.
GLOBAL = (('project', None, ('StageAdmissionEnabled', 'StageDispatchEnabled'), ('DisabledByManager',)),
          ('project', None, ('StageReady',), ('StageRuntimeUnavailable',)),
          ('stages', None, ('Ready',), ('StageAdmissionDisabled', 'StageDispatchDisabled')),
          ('tasks', None, TASK_TYPES, ('StageDispatchDisabled',)))
NOT_UNKNOWN = tuple(r for r in U if r != 'TaskExecutorUnknown')
# One lane Task's executor is expected to fail, and which one is known only at run time; the state rules name the others.
LANE_STOPPED = tuple(on_task(k, *(r for r in U if r != 'TaskExecutorFailed')) for k in LANE_TASKS)
BILLING_HALTED = ('project', None, ('BillingHalt',), ('CreditBalanceTooLow',))
NOTHING_STARTS = when('work started after the provider was switched off', started_since)
HALT_STANDS = when('the billing halt ended before the resume', halt_lifted)
CONTRADICTIONS = {
    ('a06', 'A06 fault windows'): (
        on_task('blocked', *U), on_task('sibling', *U), on_task('dependent', *U), on_task('unknown', *NOT_UNKNOWN),
        when('unknown reports TaskExecutorUnknown before its Job was deleted',
             lambda s, uid, c: c['unknown'] is None and is_reason(task_named(s, uid, 'unknown'), 'StageReady', 'False', 'TaskExecutorUnknown')
             and identity(work_of(s, uid, 'unknown'))),
        when('the unknown executor settled before the driver deleted its Job',
             lambda s, uid, c: c['unknown'] is None and settled(work_of(s, uid, 'unknown'))),
        when('the sibling executor settled before the denial', lambda s, uid, c: c['denial'] is None and settled(work_of(s, uid, 'sibling'))),
        when('the blocked check settled before the denial', lambda s, uid, c: c['denial'] is None and settled(check_of(s, uid, 'blocked')))),
    ('a06', 'blocked check exit'): (
        when('the blocked check Job failed without a terminated agent container',
             lambda s, uid, c: next((dict(jobUID=j['metadata']['uid'], failed=j['status']['failed']) for j in s['Job']
                                     if j['metadata']['uid'] == c['denial']['check']['jobUID'] and j.get('status', {}).get('failed')
                                     and not terminated(s, j['metadata']['uid'])), None)),),
    ('a06', 'pre-restart'): (),
    ('a06', 'verification hold'): (
        on_task('blocked', 'TaskAccepted', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskIntegrationIncomplete'),
        when('the blocked check settled Failed or Unknown',
             lambda s, uid, c: (lambda e: e if e and e['state'] in ('Failed', 'Unknown') else None)(settled(check_of(s, uid, 'blocked'))))),
    ('a06', 'sibling executor'): (
        on_task('sibling', 'TaskExecutorFailed', 'TaskExecutorUnknown'),
        when('the sibling execution differs from the one running at the denial',
             lambda s, uid, c: (lambda e: identity(e) if e and (e['id'], e.get('jobUID')) != (c['denial']['sibling']['id'], c['denial']['sibling']['jobUID'])
                                else None)(work_of(s, uid, 'sibling')))),
    ('a06', 'verification release'): (
        on_task('blocked', 'TaskAccepted'), on_root('StageAccepted'), ('project', None, ('StageReady',), ('StageProjectAccepted',))),
    ('a06', 'sibling acceptance'): (on_task('sibling', *U),),
    ('a06', 'quiet a06-failure'): (),
    ('a07-accept', 'gate check'): (
        on_task('gate', 'TaskAccepted', *U),
        when('the gate check settled before the denial', lambda s, uid, c: settled(check_of(s, uid, 'gate')))),
    ('a07-accept', 'gate check exit'): (
        on_task('gate', 'TaskInfrastructureRetry', *U),
        when('the gate check differs from the one denied', lambda s, uid, c: (lambda e: identity(e) if e and e['id'] != c['before']['id'] else None)(
            check_of(s, uid, 'gate')))),
    ('a07-accept', 'pre-restart'): (),
    ('a07-accept', 'gate acceptance'): (
        on_task('gate', 'TaskInfrastructureRetry', *U),
        when('the gate check differs from the one denied', lambda s, uid, c: (lambda e: identity(e) if e and e['id'] != c['before']['id'] else None)(
            check_of(s, uid, 'gate')))),
    ('a07-accept', 'Project acceptance'): (
        on_root('StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairExhausted', 'StageRepairRequested'), on_task('gate', *U)),
    ('a07-accept', 'root acceptance'): (
        on_root('StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairExhausted', 'StageRepairRequested'), on_task('gate', *U)),
    ('a07-accept', 'quiet a07-accept'): (),
    ('a07-relay', 'relay retry'): (
        on_task('relay', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskIntegrationIncomplete', 'TaskExecutorFailed', 'TaskExecutorUnknown'),
        when('relay was accepted by check attempt 1', lambda s, uid, c: accepted_on_first(s, uid, 'relay'))),
    ('a07-relay', 'pre-restart'): (
        on_task('relay', 'TaskAccepted', *U),
        when('a second relay check settled', lambda s, uid, c: (lambda e: e if e and e['attempt'] >= 2 else None)(settled(check_of(s, uid, 'relay')))),
        when('relay reached check attempt 3', lambda s, uid, c: (lambda e: identity(e) if e and e['attempt'] >= 3 else None)(check_of(s, uid, 'relay')))),
    ('a07-relay', 'relay acceptance'): (
        on_task('relay', *U),
        when('relay reached check attempt 3', lambda s, uid, c: (lambda e: identity(e) if e and e['attempt'] >= 3 else None)(check_of(s, uid, 'relay')))),
    ('a07-relay', 'Project acceptance'): (on_root('StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairExhausted', 'StageRepairRequested'),),
    ('a07-relay', 'quiet a07-relay'): (),
    ('a07-merge', 'first sibling acceptance'): (
        on_task('left', *U), on_task('right', *U),
        when('right was accepted or its check settled before right.check was released',
             lambda s, uid, c: 'right.check' not in c['released'] and (
                 task_accepted(task_named(s, uid, 'right')) and status_of(task_named(s, uid, 'right'), 'StageReady')
                 or settled(check_of(s, uid, 'right'))))),
    ('a07-merge', 'pre-restart'): (
        on_task('right', 'TaskAccepted', 'TaskIntegrationIncomplete'),
        when('left is not accepted', lambda s, uid, c: None if task_accepted(task_named(s, uid, 'left')) else status_of(task_named(s, uid, 'left'), 'StageReady')),
        when("right's check settled", lambda s, uid, c: settled(check_of(s, uid, 'right')))),
    ('a07-merge', 'integration conflict'): (
        on_task('right', 'TaskAccepted', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskIntegrationRecheckExhausted',
                'TaskExecutorFailed', 'TaskExecutorUnknown'),
        when('left is no longer accepted', lambda s, uid, c: None if task_accepted(task_named(s, uid, 'left')) else status_of(task_named(s, uid, 'left'), 'StageReady'))),
    ('a07-merge', 'quiet a07-merge'): (),
    ('a07-stale', 'early acceptance'): (
        on_task('early', *U), on_task('late', 'TaskAccepted'),
        when("late's first check settled before early was accepted",
             lambda s, uid, c: (lambda e: e if e and e['attempt'] == 1 and not task_accepted(task_named(s, uid, 'early')) else None)(
                 settled(check_of(s, uid, 'late'))))),
    ('a07-stale', 'stale base'): (
        on_task('late', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskExecutorFailed', 'TaskExecutorUnknown'),
        when('late was accepted by check attempt 1', lambda s, uid, c: accepted_on_first(s, uid, 'late'))),
    ('a07-stale', 'quiet a07-stale'): (),
    ('a07-repair', 'tournament repair'): (
        on_stage(TOUR, 'StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairExhausted', 'StageRepairApprovalRequired', 'StageRepairDisabled'),
        on_task('draft', 'TaskExecutorFailed', 'TaskExecutorUnknown', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskIntegrationIncomplete',
                'TaskIntegrationRecheckExhausted', 'TaskCheckRepairable'),
        when('the tournament Stage was accepted at revision 1',
             lambda s, uid, c: admitted_first(stage_goal(s, uid, TOUR)) and status_of(stage_goal(s, uid, TOUR), 'Ready'))),
    ('a07-repair', 'pre-restart'): (
        on_stage(TOUR, 'StageAccepted', 'StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairExhausted', 'StageRepairApprovalRequired',
                 'StageRepairDisabled'),
        on_task('draft', 'TaskExecutorFailed', 'TaskExecutorUnknown', 'TaskCheckFailed', 'TaskInfrastructureExhausted', 'TaskIntegrationIncomplete',
                'TaskIntegrationRecheckExhausted', 'TaskCheckRepairable'),
        when('a revision 2 evaluation settled', lambda s, uid, c: (lambda e: e if e and execution(stage_goal(s, uid, TOUR), 'verificationExecution').get(
            'targetRevision') == 2 else None)(settled(execution(stage_goal(s, uid, TOUR), 'verificationExecution'))))),
    ('a07-repair', 'repair acceptance'): (
        on_stage(TOUR, 'StageRepairExhausted', 'StageOutcomeFailed', 'StageOutcomeUnknown', 'StageRepairApprovalRequired'), on_task('final', *U),
        when('the tournament Stage was accepted at revision 1',
             lambda s, uid, c: admitted_first(stage_goal(s, uid, TOUR)) and status_of(stage_goal(s, uid, TOUR), 'Ready'))),
    ('a07-repair', 'repair exhaustion'): (
        on_stage(BOUND, 'StageAccepted', 'StageRepairRequested', 'StageRepairPlanning', 'StageOutcomeFailed', 'StageOutcomeUnknown'),
        on_task('bounded', *U),
        when('a bound repair planner targets a later revision',
             lambda s, uid, c: (lambda p: identity(p) if p and p.get('targetRevision', 1) > 1 else None)(
                 execution(stage_goal(s, uid, BOUND), 'plannerExecution')))),
    ('a07-repair', 'quiet a07-repair'): (),
    ('billing-halt', 'billing fault window'): tuple(on_task(k, *U) for k in LANE_TASKS) + (
        BILLING_HALTED,
        when('a lane executor settled before the provider was switched off',
             lambda s, uid, c: next((e for k in LANE_TASKS for e in [settled(work_of(s, uid, k))] if e), None))),
    ('billing-halt', 'billing halt'): LANE_STOPPED + (
        NOTHING_STARTS,
        when('the refused executor settled without failing',
             lambda s, uid, c: (lambda e: e if e and e['state'] != 'Failed' else None)(settled(work_of(s, uid, c['billing']['exhausted'])))),
        when('the running executor settled before its release',
             lambda s, uid, c: settled(work_of(s, uid, c['billing']['running'])))),
    ('billing-halt', 'running settlement'): LANE_STOPPED + (
        NOTHING_STARTS, HALT_STANDS,
        when('the running executor settled without completing', lambda s, uid, c: ended_badly(s, uid, [c['billing']['running']]))),
    ('billing-halt', 'billing holds'): (NOTHING_STARTS, HALT_STANDS),
    ('billing-halt', 'billing release'): (),
    ('billing-halt', 'held work acceptance'): LANE_STOPPED + (
        BILLING_HALTED,
        when('independent work failed after the resume',
             lambda s, uid, c: ended_badly(s, uid, [c['billing']['running'], c['billing']['queued']])),
        when('the refused attempt was retried or accepted', refused_again)),
    ('billing-halt', 'quiet billing-halt'): (),
}
# A planner that settled Unknown never redispatches, so its Stage can never publish a revision. Every wait but the
# settlement waits fails on it; those still read its charge.
STOPPED = (('stages', None, ('Ready',), ('StagePlannerUnknown',)),
           when('a Stage planner settled Unknown', lambda s, uid, c: next(
               (dict(stage=v['metadata']['name'], goal=v['spec'].get('goal'), **identity(e)) for v in s['Stage'] if belongs(v, uid)
                for e in [settled(execution(v, 'plannerExecution'))] if e and e['state'] == 'Unknown'), None)))
CONTRADICTIONS = {k: rules if k[1].startswith('quiet ') else rules + STOPPED for k, rules in CONTRADICTIONS.items()}
# Reasons a wait meets on its way to success; none of them fails it. Recorded, not asserted.
EXPECTED = {
    ('a06', 'A06 fault windows'): (('task', 'failed', 'StageReady', 'TaskExecutorFailed'), ('task', 'unknown', 'StageReady', 'TaskExecutorUnknown'),
                                   ('task', 'dependent', 'StageDispatchReady', 'StageDispatchHeld'),
                                   ('task', 'dependent', 'StageReady', 'StageRuntimeUnavailable')),
    ('a07-relay', 'relay retry'): (('task', 'relay', 'StageCheckReady', 'TaskInfrastructureRetry'),),
    ('a07-merge', 'integration conflict'): (('task', 'right', 'StageCheckReady', 'StageCheckHeld'),
                                            ('task', 'right', 'StageCheckReady', 'TaskInfrastructureRetry')),
    ('a07-stale', 'stale base'): (('task', 'late', 'StageCheckReady', 'TaskIntegrationRecheckExhausted'),
                                  ('task', 'late', 'StageCheckReady', 'StageCheckHeld')),
    ('a07-repair', 'tournament repair'): (('stage', TOUR, 'Ready', 'StageRepairHeld'),),
    ('a07-repair', 'repair acceptance'): (('stage', TOUR, 'Ready', 'StageRepairPlanning'), ('stage', TOUR, 'Ready', 'StageRepairRequested')),
    ('billing-halt', 'billing halt'): (('task', 'alpha', 'StageReady', 'TaskExecutorFailed'),),
    ('billing-halt', 'running settlement'): (('task', 'alpha', 'StageReady', 'TaskExecutorFailed'),),
    ('billing-halt', 'held work acceptance'): (('task', 'alpha', 'StageReady', 'TaskExecutorFailed'),),
}
# Transient holds that never fail a wait; the stall bound still covers each.
NEVER = ('StageCheckHeld', 'StageRepairHeld', 'OutcomeIntentHeld', 'StageDispatchHeld', 'TaskAcceptancePending', 'StagePlanPending',
         'RootStagesPending', 'StageAcceptanceUnverified', 'StageProjectAcceptanceUnverified')


class Contradiction(Failure):
    def __init__(self, label, observed):
        super().__init__(f'contradiction: {label}: {observed["object"]} {observed["type"]} {observed["reason"]}')
        self.observed = observed


def selected(snapshot, uid, selector, key):
    if selector == 'task':
        found = task_named(snapshot, uid, key)
        return [found] if found else []
    if selector == 'stage':
        found = stage_goal(snapshot, uid, key)
        return [found] if found else []
    if selector == 'root':
        found = root_stage(snapshot, uid)
        return [found] if found else []
    if selector == 'project':
        return [p for p in snapshot['Project'] if p['metadata']['uid'] == uid]
    return [v for v in snapshot['Task' if selector == 'tasks' else 'Stage'] if belongs(v, uid)]


def contradiction(snapshot, uid, rules, ctx):
    """The first rule the snapshot shows, global rules first, as the object, type, reason and message that show it."""
    for rule in GLOBAL + tuple(rules):
        if rule[0] == 'state':
            found = rule[2](snapshot, uid, ctx)
            if found:
                return dict(object='driver', type='state', status='', reason=rule[1], message=json.dumps(found, sort_keys=True)[:300],
                            lastTransitionTime='')
            continue
        selector, key, types, reasons = rule
        for value in selected(snapshot, uid, selector, key):
            for c in value.get('status', {}).get('conditions', []):
                if c.get('type') in types and c.get('reason') in reasons:
                    where = dict(childKey=(value['spec'].get('stageRef') or {}).get('childKey')) if value['kind'] == 'Task' else \
                        dict(goal=value['spec'].get('goal')) if value['kind'] == 'Stage' else {}
                    return dict(object=value['kind'] + '/' + value['metadata']['name'], **where,
                                **{k: c.get(k, '') for k in ('type', 'status', 'reason', 'message', 'lastTransitionTime')})
    return None


# ---------------------------------------------------------------- manifests

def overlay(namespace, ca):
    return dict(namespace=namespace, caBundle=ca, maxConcurrent=ENDPOINT_SLOTS)


def chart_values(target):
    values = base.chart_values(target, True, True, dashboard=False)
    values['subagent']['tournament'] = dict(levels=dict(stage=TOURNAMENT))
    return values


def support_resources(target):
    """The reviewed fixtures, with the inference Deployment serving fault_server.py instead of the plain launcher."""
    return base.fixture_layer(target, {'fault_server.py': (HERE / 'fault_server.py').read_text()}, 'fault_server.py')


def failure_project(target, name, goal, infrastructure_attempts=None):
    spec = json.loads((HERE.parent / 'stage-cpu-comparison/testdata/current-project-spec.json').read_text())
    url = base.repository_url(target.namespace)
    # The procedures observe one executor attempt and what its Task reports.
    spec.update(outcomePrompt=goal, targetRepo=url, budget=dict(absoluteCapCents=2000), maxAttemptsPerTask=1)
    spec['git'] = dict(repoURL=url, credsSecretRef='git-fixture', baseRef='main')
    spec['subagent']['image'] = target.images['worker']
    # Stage outcome commands pass on the fixture base. Quality comes from the verdicts.
    spec['stageDefaults']['verification'].update(commands=['test -f README.md'], requiredArtifacts=['README.md'],
                                                 budgetCents=40, maxDuration='45m', maxRepairAttempts=0)
    if infrastructure_attempts is not None:
        spec['stageDefaults']['integration']['maxInfrastructureAttempts'] = infrastructure_attempts
    return base.tide_object('Project', name, target.namespace, spec)


# ------------------------------------------------------------- observations

condition, belongs, project_view, live_pod = base.condition, base.belongs, base.project_view, base.live_pod


def status_of(value, kind):
    c = condition(value, kind)
    return {k: c.get(k, '') for k in ('status', 'reason', 'message')}


def is_reason(value, kind, status, reason):
    c = condition(value, kind)
    return c.get('status') == status and c.get('reason') == reason


def task_accepted(task):
    return is_reason(task, 'StageReady', 'True', 'TaskAccepted')


def stage_accepted(stage):
    return is_reason(stage, 'Ready', 'True', 'StageAccepted')


def project_accepted(project):
    return is_reason(project, 'StageReady', 'True', 'StageProjectAccepted')


def members(snapshot, uid):
    return [v for v in snapshot['Stage'] + snapshot['Task'] if belongs(v, uid)]


def task_named(snapshot, uid, key):
    found = [t for t in snapshot['Task'] if belongs(t, uid) and (t['spec'].get('stageRef') or {}).get('childKey') == key]
    if len(found) > 1:
        raise Failure('more than one Task carries child key ' + key)
    return found[0] if found else None


def stage_goal(snapshot, uid, goal):
    found = [s for s in snapshot['Stage'] if belongs(s, uid) and s['spec'].get('goal') == goal]
    if len(found) > 1:
        raise Failure('more than one Stage carries goal ' + goal)
    return found[0] if found else None


def root_stage(snapshot, uid):
    return next((s for s in snapshot['Stage'] if belongs(s, uid) and s['spec']['parentRef']['kind'] == 'Project'), None)


def execution(value, slot):
    return (value or {}).get('status', {}).get(slot) or None


def identity(e):
    return e and {k: e.get(k) for k in ('id', 'jobUID', 'attempt', 'state', 'settled', 'settledCostCents')}


def terminated(snapshot, job_uid):
    """The agent container's exit, read from the Pod of one exact Job."""
    for pod in snapshot['Pod']:
        if not job_uid or not any(o['uid'] == job_uid for o in pod['metadata'].get('ownerReferences', [])):
            continue
        for container in pod.get('status', {}).get('containerStatuses', []):
            state = container.get('state', {}).get('terminated')
            if container['name'] == 'subagent' and state:
                return dict(podUID=pod['metadata']['uid'], exitCode=state.get('exitCode'), finishedAt=state.get('finishedAt'))
    return None


def worker_stub(snapshot, job_uid):
    """The worker's termination message from the Pod of one exact Job, which carries its failure reason."""
    for pod in snapshot['Pod']:
        if not job_uid or not any(o['uid'] == job_uid for o in pod['metadata'].get('ownerReferences', [])):
            continue
        for container in pod.get('status', {}).get('containerStatuses', []):
            message = container.get('state', {}).get('terminated', {}).get('message')
            if container['name'] == 'subagent' and message:
                try:
                    stub = json.loads(message)
                except ValueError:
                    return None
                return dict(pod=pod['metadata']['name'], exitCode=stub.get('exitCode'), reason=stub.get('reason', ''),
                            terminalReason=stub.get('terminalReason', '')) if isinstance(stub, dict) else None
    return None


def project_jobs(snapshot, project):
    owners = {project['metadata']['uid']} | {v['metadata']['uid'] for v in members(snapshot, project['metadata']['uid'])}
    return [j for j in snapshot['Job'] if any(o['uid'] in owners for o in j['metadata'].get('ownerReferences', []))]


def quiet(snapshot, project):
    """Every current paid execution has settled and no owned Job still runs."""
    current = base.executions(snapshot, project['metadata']['uid'])
    if any(not e['settled'] for e in current.values()) or project_view(project)['pendingUsage']:
        return False
    return not any(j.get('status', {}).get('active') for j in project_jobs(snapshot, project))


def parse_receipts(text):
    """Read the manager's settlement archive listing: `@@receipt ref object` blocks and `@@ref` lines."""
    receipts, refs, current, lines = [], [], None, []
    for line in text.splitlines():
        if line.startswith('@@receipt '):
            if current is not None:
                raise Failure('receipt archive listing is truncated')
            current, lines = line.split(' ')[1:3], []
        elif line == '@@end':
            if current is None:
                raise Failure('receipt archive listing is malformed')
            record = json.loads('\n'.join(lines))
            kind = current[0].split('/')[2]
            owner = record.get('task') or record.get('stage')
            if not isinstance(owner, dict) or not isinstance(record.get('execution'), dict):
                raise Failure('settlement receipt lacks its owner or execution')
            receipts.append(dict(ref=current[0], object=current[1], kind=kind, owner=owner, execution=record['execution']))
            current = None
        elif current is not None:
            lines.append(line)
        elif line.startswith('@@ref '):
            refs.append(line.split(' ')[1])
        elif line.strip():
            raise Failure('unexpected receipt archive output')
    if current is not None:
        raise Failure('receipt archive listing is truncated')
    return receipts, refs


def owner_prefix(kind, uid):
    return f'refs/tide/{kind}/{hashlib.sha256(uid.encode()).hexdigest()}/'


def duplicates(receipts):
    """Execution identity is single use: one receipt per ID and per Job."""
    ids = [r['execution'].get('id') for r in receipts]
    jobs = [r['execution'].get('jobUID') for r in receipts if r['execution'].get('jobUID')]
    executors = {}
    for r in receipts:
        if r['kind'] == 'task-settlements':
            executors[r['owner']['uid']] = executors.get(r['owner']['uid'], 0) + 1
    return dict(receipts=len(receipts), duplicateIDs=sorted({i for i in ids if ids.count(i) > 1 or not i}),
                duplicateJobUIDs=sorted({j for j in jobs if jobs.count(j) > 1}),
                tasksWithRepeatedExecutor=sorted(uid for uid, n in executors.items() if n > 1))


def settlement(snapshot, project, receipts):
    """Exact accounting: archived receipts are known, unique, sum to the Project charge and match current status."""
    view = project_view(project)
    errors = []
    if any(r['execution'].get('settled') is not True or type(r['execution'].get('settledCostCents')) is not int
           or r['execution']['settledCostCents'] < 0 for r in receipts):
        errors.append('a receipt lacks an exact settled charge')
    archived = {r['execution'].get('id'): r['execution'].get('settledCostCents') for r in receipts}
    total = sum(c for c in archived.values() if type(c) is int)
    current = base.executions(snapshot, project['metadata']['uid'])
    for identity_, e in current.items():
        if not e['settled']:
            errors.append('unsettled ' + identity_)
        elif archived.get(identity_) != e['cents']:
            errors.append('status differs from archive for ' + identity_)
    if total != view['costSpentCents']:
        errors.append(f'archived {total} cents, Project {view["costSpentCents"]}')
    if view['pendingUsage']:
        errors.append('Project usage is pending')
    return dict(archivedCents=total, costSpentCents=view['costSpentCents'], tokensSpent=view['tokensSpent'],
                unknownCostDispatches=view['unknownCostDispatches'], pendingUsage=view['pendingUsage'],
                currentExecutions=len(current), errors=errors)


def without_resource(rules, resource):
    """Remove exactly one resource from exactly one rule. Every other rule stays byte identical."""
    result, removed = [], 0
    for rule in rules:
        if resource in rule.get('resources', []):
            removed += 1
            rule = dict(rule, resources=[r for r in rule['resources'] if r != resource])
            if not rule['resources']:
                continue
        result.append(rule)
    if removed != 1:
        raise Failure(f'manager role grants {resource} in {removed} rules, expected exactly one')
    return result


def resume_args(task, project_uid):
    e = task['status']['stageCheckExecution']
    parent = e['parent']
    return ['resume', 'task/' + task['metadata']['name'], '--project-uid', project_uid, '--expected-uid', task['metadata']['uid'],
            '--stage-uid', parent['uid'], '--revision', str(parent['revision']), '--digest', parent['planDigest'],
            '--execution-id', e['id']]


def advertised_resume(message):
    """The exact command a blocked verification tells its operator to run."""
    match = re.search(r'tide resume (\S+) --namespace (\S+) (.*)$', message or '')
    if not match:
        return None
    return dict(address=match.group(1), namespace=match.group(2), flags=match.group(3).split(' '))


def advertised_billing(message):
    """The execution a billing halt names and the exact command it tells the operator to run."""
    match = re.search(r' in execution (\S+)\. .* then run: (tide resume \S+ --namespace \S+ --billing --project-uid \S+)$', message or '')
    return match and dict(execution=match.group(1), command=match.group(2).split(' '))


def job_pod(snapshot, job_uid):
    """The UID and start time of the Pod one Job owns, whatever its state."""
    pod = next((p for p in snapshot['Pod'] if job_uid and any(o['uid'] == job_uid for o in p['metadata'].get('ownerReferences', []))), None)
    return pod and dict(uid=pod['metadata']['uid'], startTime=pod.get('status', {}).get('startTime'))


def sub_point(snapshot, e):
    """Where a prepared retry stands: not yet bound to a Job, bound without a running Pod, or running."""
    if not e or e['attempt'] < 2 or not e.get('jobUID'):
        return 'pre-bind'
    return 'in-flight' if live_pod(snapshot, e['jobUID']) else 'bound-no-pod'


def timestamp(text):
    return calendar.timegm(time.strptime(text, '%Y-%m-%dT%H:%M:%SZ')) if text else None


# ---------------------------------------------------------------- execution

class Qualification(base.Qualification):
    # No procedure reads the dashboard; chart_values leaves it out.
    runs_dashboard = False

    def __init__(self, target, root, processes=None, sleep=time.sleep, procedures=None, outcome_budget='alone',
                 relay_option=None):
        super().__init__(target, root, processes or base.Runner(), sleep)
        self.quiet_seconds = QUIET_SECONDS
        self.procedures = list(procedures or PROCEDURES)
        self.decisions = dict(relay=relay_option)
        # Fail closed by default: until outcome dispatch starvation is fixed, a wait that includes O is expected to fail.
        self.policy, self.total = outcome_budget, total_seconds(outcome_budget, self.procedures)
        self.slow_outcomes = []
        self.checks, self.denials, self.project_uids = [], [], {}
        # self.seen also holds each thread's procedure and its contradiction context.
        # Restarts take turns, so each deletes exactly the Pod it read. The holder names who a waiter waits on.
        self.manager_lock, self.lock_holder = threading.Lock(), None
        # Every hold the driver released, which contradictions and teardown read.
        self.released = set()
        # Projects a failed procedure deleted, which outcome-dispatch latency attribution reads.
        self.teardowns = []

    # -- check records

    def record(self, procedure, name, ok, assertion, /, **observed):
        if name not in PROCEDURES[procedure][3]:
            raise Failure('undeclared check ' + procedure + '.' + name)
        if any(c['procedure'] == procedure and c['name'] == name for c in self.checks):
            raise Failure('check recorded twice: ' + procedure + '.' + name)
        # The time lets each check be placed against the manager restarts other procedures made.
        self.checks.append(dict(procedure=procedure, name=name, state='PASS' if ok else 'FAIL', assertion=assertion,
                                at=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()), observed=observed))
        self.save('RUNNING')
        if not ok:
            raise Failure(f'{procedure}.{name} failed')

    def observe(self, procedure, name, assertion, label, check, seconds, moving=None):
        """Wait for an observation. Timing out or stalling records the check as unobservable, which is a failure."""
        try:
            return self.wait(label, check, seconds, moving)
        except Contradiction as error:
            self.record(procedure, name, False, assertion, unobservable=str(error)[:300], contradiction=error.observed)
        except Failure as error:
            self.record(procedure, name, False, assertion, unobservable=str(error)[:300])

    def begin(self, procedure):
        """This thread now runs one procedure: its waits read that procedure's contradictions."""
        self.seen.procedure, self.seen.ctx = procedure, {}
        return procedure

    def context(self):
        """What the current procedure's contradiction rules read besides the snapshot."""
        return dict(getattr(self.seen, 'ctx', None) or {}, released=set(self.released))

    def against(self, label):
        """The current procedure's Project and its contradiction rules for one wait, if the wait is declared."""
        procedure = getattr(self.seen, 'procedure', None)
        rules, uid = CONTRADICTIONS.get((procedure, label)), self.project_uids.get(procedure)
        return (uid, rules) if rules is not None and uid else None

    def wait(self, label, check, seconds, moving=None):
        """The base wait, failing at once on a contradiction its own Project shows (see CONTRADICTIONS).

        With a Project UID it also fails once that Project's work stops changing (base.Qualification.stalling).
        """
        outer, start = self.processes.deadline, self.processes.clock()
        try:
            return self.watch(label, check, seconds, moving)
        except (Contradiction, base.Stopped):
            raise
        except Failure as error:
            if outer is not None and outer < start + seconds and self.processes.clock() >= outer and str(error).startswith('timed out'):
                raise Failure(f'{label} timed out at the run deadline (backstop {seconds} s)') from error
            raise

    def watch(self, label, check, seconds, moving):
        against = self.against(label)
        if against is None:
            return super().wait(label, check, seconds, moving)

        def watched():
            value = check()
            observed = getattr(self.seen, 'snapshot', None)
            if observed is not None:
                found = contradiction(observed, against[0], against[1], self.context())
                if found:
                    raise Contradiction(label, found)
            return value
        return super().wait(label, watched, seconds, moving)

    def snapshot(self):
        value = self.list_objects()
        self.seen.snapshot = value
        return value

    def list_objects(self):
        return super().snapshot()

    def complete(self):
        """Every declared check, in declaration order. Anything not observed is a failure."""
        result = []
        for procedure in self.procedures:
            for name in PROCEDURES[procedure][3]:
                found = next((c for c in self.checks if c['procedure'] == procedure and c['name'] == name), None)
                result.append(found or dict(procedure=procedure, name=name, state='FAIL', assertion='not reached',
                                            observed=dict(unobservable='the procedure stopped before this check')))
        return result

    def save(self, state, **fields):
        return super().save(state, checks=self.checks, budgetPolicy=budget_policy(self.policy),
                            decisions=self.decisions, outcomeDispatchLatency=self.slow_outcomes, **fields)

    def budget(self, procedure, label):
        return budget(procedure, label, self.policy)

    def outcome_latency(self, procedure, wait, stage):
        """Seconds from the stage's last child acceptance to its outcome Job's creation, both API server times."""
        s = getattr(self.seen, 'snapshot', None)
        e = execution(stage, 'verificationExecution')
        if not s or not stage or not e:
            return None
        children = [t for t in s['Task'] if (t['spec'].get('stageRef') or {}).get('uid') == stage['metadata']['uid']]
        accepted = [condition(t, 'StageReady').get('lastTransitionTime') for t in children if task_accepted(t)]
        created = next((j['metadata'].get('creationTimestamp') for j in s['Job'] if j['metadata']['uid'] == e.get('jobUID')), None)
        if not accepted or not created:
            return None
        start, end = max(accepted), created
        seconds = timestamp(end) - timestamp(start)
        if seconds > OUTCOME_LATENCY_SECONDS:
            # Both ends are API server times, so only an event's API server time is compared with them.
            # An event without one is listed apart rather than placed by the driver's clock.
            events = [v for v in list(self.events) if v['step'] in ('teardown-delete', 'manager-restart')]
            overlapping = [dict(step=v['step'], apiAt=v['apiAt'], procedure=v.get('procedure')) for v in events
                           if v.get('apiAt') and timestamp(start) <= timestamp(v['apiAt']) <= timestamp(end)]
            unplaced = [dict(step=v['step'], at=v.get('at'), procedure=v.get('procedure')) for v in events if not v.get('apiAt')]
            found = dict(procedure=procedure, wait=wait, seconds=seconds, acceptedAt=start, outcomeJobCreatedAt=end,
                         holdReason=status_of(stage, 'OutcomeIntentReady')['reason'], overlapping=overlapping, unplaced=unplaced)
            self.slow_outcomes.append(found)
            self.event('outcome-dispatch-latency', **found)
        return seconds

    # -- installation

    def prepare(self):
        ns = self.target.namespace
        self.ledger['run'] = secrets.token_hex(8)
        self.save_ledger()
        namespace = self.create(dict(apiVersion='v1', kind='Namespace', metadata=dict(name=ns, labels={base.RUN_LABEL: self.ledger['run']})))
        self.ledger['namespace'] = namespace['metadata']['uid']
        self.save_ledger()
        inference, webhook = self.certificate('inference'), self.certificate(ns + '-webhook-service')
        self.ca = base64.b64encode(webhook[0]).decode()
        self.write('overlay.json', shared.raw(overlay(ns, self.ca)))

        def token():
            value = secrets.token_hex(32).encode()
            self.secrets.append(value)
            return value
        for name, data in {
                'tide-signing-key': {'TIDE_SIGNING_KEY': token()}, 'inference-key': {'api-key': token()},
                'inference-ca': {'ca.crt': inference[0]}, 'inference-tls': {'tls.crt': inference[0], 'tls.key': inference[1]},
                'webhook-server-cert': {'tls.crt': webhook[0], 'tls.key': webhook[1]},
                'git-fixture': {'username': b'fixture', 'password': token()}}.items():
            self.create(dict(apiVersion='v1', kind='Secret', metadata=dict(name=name, namespace=ns),
                             data={k: base64.b64encode(v).decode() for k, v in data.items()}))
        for value in support_resources(self.target):
            self.create(value)
        self.write('values.json', shared.raw(chart_values(self.target)))
        self.expect_cluster_objects()

    def install(self):
        """Install the shipping chart with both Stage switches and the Stage tournament panel."""
        self.verify_identity()
        self.write('values.json', shared.raw(chart_values(self.target)))
        self.helm('upgrade', '--install', seconds=ROLLOUT_SECONDS)
        self.switches = (True, True)
        self.adopt()
        pod = self.wait('manager rollout', self.manager, 300)
        container = next(c for c in pod['spec']['containers'] if c['name'] == 'manager')
        if container['image'] != self.target.images['manager']:
            raise Failure('manager image differs from its digest')
        for flag in ('--stage-admission-enabled=true', '--stage-dispatch-enabled=true'):
            if flag not in container['args']:
                raise Failure('manager runs without ' + flag)
        levels = [json.loads(a.split('=', 1)[1]) for a in container['args'] if a.startswith('--tournament-levels-json=')]
        if len(levels) != 1 or levels[0].get('stage') != TOURNAMENT:
            raise Failure('manager runs without the Stage tournament panel')

        def inference():
            value = self.get('deployment', 'inference', '-n', self.target.namespace)
            return value if value and value.get('status', {}).get('availableReplicas') == 1 else None
        fixture = self.wait('fault fixture', inference, 300)
        # A Ready manager can still refuse every write until its webhook serves.
        webhook = self.probe(True)
        role = self.role()
        self.event('installed', managerPodUID=pod['metadata']['uid'], managerRoleUID=role['metadata']['uid'], webhook=webhook,
                   managerRulesSHA256=shared.sha(shared.raw(role['rules'])), tournament=levels[0]['stage'],
                   faultFixtureSHA256=shared.sha((HERE / 'fault_server.py').read_bytes()),
                   inferenceDeploymentUID=fixture['metadata']['uid'])

    # -- faults

    def role(self):
        name = self.target.namespace + '-manager-role'
        value = self.get('clusterrole', name)
        owned = next((v for v in self.ledger['created'] if v['kind'] == 'ClusterRole' and v['name'] == name), None)
        if not value or not owned or value['metadata']['uid'] != owned['uid']:
            raise Failure('manager ClusterRole is not the one this run installed')
        return value

    def replace_rules(self, role, rules):
        metadata = {k: v for k, v in role['metadata'].items() if k != 'managedFields'}
        # resourceVersion stays, so a concurrent change to the role fails this write.
        value = dict(apiVersion=role['apiVersion'], kind=role['kind'], metadata=metadata, rules=rules)
        # kubectl strips managedFields from its output unless asked; deny reads the write time from them.
        return json.loads(self.kubectl('replace', '-f', '-', '-o', 'json', '--show-managed-fields', input_bytes=shared.raw(value)))

    def can_i(self, verb, resource):
        """kubectl reads kind/x as a named object, so a subresource must be reviewed through --subresource."""
        account = self.wait('current manager', self.manager, ROLLOUT_SECONDS)['spec']['serviceAccountName']
        kind, _, subresource = resource.partition('/')
        review = [kind, '--subresource', subresource] if subresource else [kind]
        output = self.processes.call(self.kubectl_args(
            'auth', 'can-i', verb, *review, '-n', self.target.namespace,
            '--as', f'system:serviceaccount:{self.target.namespace}:{account}'), allow_nonzero=True).decode().strip()
        if output not in ('yes', 'no'):
            raise Unavailable('authorization review gave no answer')
        return output

    def deny(self, resource):
        """Withdraw one status permission from the manager. The original rules stay in memory for restore."""
        role = self.role()
        original = role['rules']
        self.denials.append(dict(uid=role['metadata']['uid'], rules=original, resource=resource))
        updated = self.replace_rules(role, without_resource(original, resource))
        times = [m.get('time') for m in updated['metadata'].get('managedFields', []) if m.get('time')]
        answer = {verb: self.wait('authorization review', lambda verb=verb: self.can_i(verb, resource), 60) for verb in ('patch', 'update')}
        return dict(resource=resource, roleUID=role['metadata']['uid'], originalRulesSHA256=shared.sha(shared.raw(original)),
                    deniedRulesSHA256=shared.sha(shared.raw(updated['rules'])), deniedAt=max(times) if times else '',
                    canI=answer)

    def restore(self):
        """Return the manager role to its exact original rules."""
        result = []
        while self.denials:
            denial = self.denials[-1]
            role = self.role()
            if role['metadata']['uid'] != denial['uid']:
                raise Failure('manager ClusterRole was replaced')
            restored = self.replace_rules(role, denial['rules'])
            self.denials.pop()
            answer = {verb: self.wait('authorization review', lambda verb=verb: self.can_i(verb, denial['resource']), 60)
                      for verb in ('patch', 'update')}
            result.append(dict(resource=denial['resource'], rulesSHA256=shared.sha(shared.raw(restored['rules'])),
                               originalRulesSHA256=shared.sha(shared.raw(denial['rules'])), canI=answer))
        return result

    def lease(self):
        return self.get('leases.coordination.k8s.io', LEASE, '-n', self.target.namespace)

    def restart_manager(self, procedure, check, assertion, still_valid):
        """Delete the manager Pod by UID once its turn comes and the state it restarts in still holds.

        The turn is bounded by TURN_SECONDS and names who holds it. Under the turn, one raw
        snapshot and the Lease are read, and `still_valid(snapshot, lease)` returns whether the
        procedure is still at its restart point and the evidence of that point. The restart is
        complete when a new Pod is Ready, holds the Lease and the Lease's transitions have moved:
        every value is the API server's, so no clock is compared with another. Any failure is
        recorded on the procedure's own restart check.
        """
        def failed(error, **observed):
            self.record(procedure, check, False, assertion, error=error, **observed)
        clock, deadline = self.processes.clock, self.processes.deadline
        asked = clock()
        # Another thread's turn can end between two reads of the holder, so each use reads it once.
        holder = self.lock_holder
        arrival = holder and dict(holder)
        bound = TURN_SECONDS if deadline is None else max(0, min(TURN_SECONDS, deadline - asked))
        # The turn is taken in short slices, so a halted run never restarts the manager once its turn comes.
        while not self.manager_lock.acquire(timeout=max(0, min(TURN_SLICE_SECONDS, asked + bound - clock()))):
            if self.processes.halt.is_set():
                raise base.Stopped('stopped')
            if clock() >= asked + bound:
                holder = self.lock_holder
                failed(f'restart turn not obtained within {TURN_SECONDS} s' if bound == TURN_SECONDS
                       else f'restart turn timed out at the run deadline (bound {TURN_SECONDS} s)',
                       lockHolder=holder and dict(holder, heldSeconds=round(clock() - holder['since'], 1)),
                       turnWaitSeconds=round(clock() - asked, 1))
        turn = clock()
        self.lock_holder = dict(procedure=procedure, since=turn)
        # One bound from the turn to the new Pod leading, so a holder keeps the turn at most RESTART_SECONDS.
        at_deadline = deadline is not None and deadline < turn + RESTART_SECONDS
        try:
            with self.processes.scope(turn + RESTART_SECONDS):
                try:
                    snapshot, lease = self.list_objects(), self.wait('manager lease', self.lease, RESTART_SECONDS)
                    previous = self.wait('current manager', self.manager, RESTART_SECONDS)
                except base.Stopped:
                    raise
                except Failure as error:
                    failed(f'manager state not read within {RESTART_SECONDS} s', cause=str(error)[:300])
                uid, rules = self.project_uids.get(procedure), CONTRADICTIONS.get((procedure, 'pre-restart'))
                found = uid and rules is not None and contradiction(snapshot, uid, rules, self.context())
                try:
                    valid, evidence = still_valid(snapshot, lease)
                except base.Stopped:
                    raise
                except Failure as error:
                    valid, evidence = False, dict(error=str(error)[:300])
                if found or not valid:
                    failed('pre-restart state lost before the restart', preRestart=evidence, contradiction=found or None,
                           lockHolderAtArrival=arrival, turnWaitSeconds=round(turn - asked, 1))
                spec = lease.get('spec', {})
                before = dict(holderIdentity=spec.get('holderIdentity', ''), leaseTransitions=spec.get('leaseTransitions', 0),
                              resourceVersion=lease['metadata'].get('resourceVersion'))
                unexpected = not before['holderIdentity'].startswith(previous['metadata']['name'] + '_')
                start, last = clock(), {}
                try:
                    current, lease = self.rotate_manager(previous, before, last)
                except base.Stopped:
                    raise
                except Failure as error:
                    failed(f'manager restart timed out at the run deadline (bound {RESTART_SECONDS} s)' if at_deadline
                           else f'manager restart not complete within {RESTART_SECONDS} s',
                           last=last, previousPodUID=previous['metadata']['uid'], leaseBefore=before, cause=str(error)[:300])
        finally:
            self.lock_holder = None
            self.manager_lock.release()
        spec = lease['spec']
        # The new Pod's creation is the restart's API server time, which outcome-dispatch attribution compares.
        result = dict(previousPodUID=previous['metadata']['uid'], podUID=current['metadata']['uid'], leaseHolder=spec['holderIdentity'],
                      apiAt=current['metadata'].get('creationTimestamp'),
                      leaseTransitionsBefore=before['leaseTransitions'], leaseTransitionsAfter=spec.get('leaseTransitions', 0),
                      leaseAcquireTime=spec.get('acquireTime'), turnWaitSeconds=round(turn - asked, 1),
                      restartSeconds=round(clock() - start, 1), lockHolderAtArrival=arrival, preRestart=evidence)
        if unexpected:
            result['leaseHolderUnexpected'] = before['holderIdentity']
        self.event('manager-restart', procedure=procedure, **result)
        return result

    def rotate_manager(self, previous, before, last):
        """Keep the outgoing Pod's log, delete the Pod by UID and wait until a new Pod leads."""
        ns, name, uid = self.target.namespace, previous['metadata']['name'], previous['metadata']['uid']
        try:
            self.write(f'manager-{uid}.log', self.kubectl('logs', '-n', ns, name, '-c', 'manager', '--tail=-1', limit=32 * 1024**2))
        except Failure as error:
            self.event('manager-log-lost', podUID=uid, error=str(error)[:300])
        self.delete(f'/api/v1/namespaces/{ns}/pods/{name}', uid)

        def leading():
            pod, lease = self.manager(), self.lease()
            spec = (lease or {}).get('spec', {})
            last.update(podUID=pod and pod['metadata']['uid'], ready=bool(pod), leaseHolder=spec.get('holderIdentity'),
                        leaseTransitions=spec.get('leaseTransitions', 0))
            if pod and pod['metadata']['uid'] != uid and (spec.get('holderIdentity') or '').startswith(pod['metadata']['name'] + '_') \
                    and spec.get('leaseTransitions', 0) > before['leaseTransitions']:
                return pod, lease
            return None
        return self.wait('manager restart', leading, ROLLOUT_SECONDS)

    def delete_job(self, job):
        ns = self.target.namespace
        self.delete(f'/apis/batch/v1/namespaces/{ns}/jobs/{job["metadata"]["name"]}', job['metadata']['uid'])
        return dict(job=job['metadata']['name'], jobUID=job['metadata']['uid'])

    def release(self, name, reason='driver', procedure=None):
        """Open one fixture hold. A lost release would only end at the fixture's own bound, so a failed exec is retried."""
        self.in_fixture('fixture release ' + name, fixture.release_command(name))
        self.released.add(name)
        self.event('fixture-release', hold=name, reason=reason, procedure=procedure or getattr(self.seen, 'procedure', None))

    def in_fixture(self, label, command):
        def attempt():
            try:
                self.kubectl('exec', '-n', self.target.namespace, 'deployment/inference', '--', *command)
            except Failure as error:
                raise Unavailable(str(error)) from error
            return True
        self.wait(label, attempt, 60)

    def provider(self, task, exhausted):
        """Switch one Task's provider to its out-of-credit response, or back to normal answers."""
        switch = task + '.exhausted'
        self.in_fixture('fixture provider ' + switch, (fixture.release_command if exhausted else fixture.close_command)(switch))
        self.event('fixture-provider', task=task, exhausted=exhausted)

    def credproxy_marks(self, pod):
        """The billing classifications the credproxy container of one dispatch Pod logged."""
        def read():
            try:
                return [self.kubectl('logs', '-n', self.target.namespace, pod, '-c', CREDPROXY_CONTAINER, '--tail=-1',
                                     limit=8 * 1024**2).decode()]
            except base.Stopped:
                raise
            except Failure as error:
                raise Unavailable(str(error)) from error
        log = self.wait('credproxy log', read, 60)[0]
        return [CREDPROXY_MARK for line in log.splitlines() if line.endswith(CREDPROXY_MARK)]

    def fixture_lines(self, kind):
        output = self.kubectl('logs', '-n', self.target.namespace, 'deployment/inference', '--tail=-1', limit=8 * 1024**2).decode()
        events = []
        for line in output.splitlines():
            try:
                value = json.loads(line)
            except ValueError:
                continue
            if isinstance(value, dict) and value.get('event') == kind:
                events.append(value)
        return events

    def fault_events(self):
        return self.fixture_lines('fixture-fault')

    def hold_lines(self):
        return self.fixture_lines('fixture-hold')

    def hold_watermark(self, name):
        """The last request number one hold has logged, read when the driver reaches it."""
        try:
            return max([v.get('seq', 0) for v in self.hold_lines() if v.get('hold') == name] or [0])
        except Failure as error:
            self.event('hold-watermark-unread', hold=name, error=str(error)[:300])
            return None

    def hold_state(self, name, watermark):
        """Whether the hold itself ran out (expired) or was answered by the release.

        Every held request ends by itself after HOLD_SECONDS and the next is held again, so a round
        running out after the watermark is routine and only counted. The hold ran out only when its
        final request, the one that ends its work, answered unreleased.
        """
        final = HELD_REQUESTS[name]
        if watermark is None:
            return dict(hold=name, state='unread', watermark=None, finalRequest=final)
        try:
            lines = [v for v in self.hold_lines() if v.get('hold') == name]
        except Failure as error:
            return dict(hold=name, state='unread', watermark=watermark, finalRequest=final, error=str(error)[:300])
        later = [v for v in lines if v.get('seq', 0) > watermark]
        # The final request is read whenever it came, so a hold that ran out before the arrival is expired too.
        ran_out = any(v.get('seq') == final and v.get('released') is False for v in lines)
        return dict(hold=name, state='expired' if ran_out else 'released', watermark=watermark, finalRequest=final,
                    expiredCount=sum(v.get('released') is False for v in later),
                    releasedCount=sum(v.get('released') is True for v in later))

    # -- observations

    def receipts(self, project_uid):
        """Every settlement receipt and other TIDE reference in the Project's native repository."""
        if not re.fullmatch(r'[0-9a-f-]{36}', project_uid):
            raise Failure('Project UID is malformed')
        cases = ''.join(f'refs/tide/{kind}/*) file={file} ;; ' for kind, file in RECEIPT_FILES.items())
        script = ('set -eu; cd "/workspaces/$1/workspace/repo.git"; '
                  "git for-each-ref --format='%(refname) %(objectname)' refs/tide/ | while read -r ref obj; do "
                  f'case "$ref" in {cases}*) echo "@@ref $ref $obj"; continue ;; esac; '
                  'echo "@@receipt $ref $obj"; git show "$obj:$file"; echo; echo "@@end"; done')

        def read():
            """The repository is on the Projects volume, so any current Pod answers; a Pod rotated mid-read does not count."""
            pod = self.manager()
            if not pod:
                return None
            try:
                output = self.kubectl('exec', '-n', self.target.namespace, pod['metadata']['name'], '-c', 'manager', '--',
                                      'sh', '-c', script, 'sh', project_uid, limit=32 * 1024**2)
            except base.Stopped:
                raise
            except Failure as error:
                raise Unavailable(str(error)) from error
            after = self.manager()
            return [output.decode()] if after and after['metadata']['uid'] == pod['metadata']['uid'] else None
        return parse_receipts(self.wait('receipt read', read, RECEIPT_SECONDS)[0])

    def tide(self, *args):
        """Run the CLI and keep its exit status and combined output."""
        output = self.processes.call(['sh', '-c', '"$@" 2>&1; printf "\\nexit=%s\\n" "$?"', 'sh', *self.tide_args(*args)],
                                     allow_nonzero=True, limit=65536).decode()
        body, _, status = output.rstrip('\n').rpartition('\nexit=')
        if not status.isdigit():
            raise Failure('tide exit status was not observed')
        return int(status), body.strip()[-2000:]

    def apply(self, procedure):
        name, goal, attempts, _ = PROCEDURES[procedure]
        manifest = self.write(name + '.json', shared.raw(failure_project(self.target, name, goal, attempts)))
        self.call('tide apply', self.tide_args('apply', '-f', str(manifest)))
        uid = self.project(name)['metadata']['uid']
        self.project_uids[procedure] = uid
        return name, uid

    def unchanged(self, label, read, seconds=None):
        """Sample one value until the quiet period ends. Any change ends the observation."""
        seconds = self.quiet_seconds if seconds is None else seconds
        first, samples, end = read(), 1, self.processes.clock() + seconds
        while self.processes.clock() < end:
            self.processes.check()
            self.sleep(min(5, end - self.processes.clock()))
            samples += 1
            if read() != first:
                return dict(unchanged=False, samples=samples, label=label)
        return dict(unchanged=True, samples=samples, seconds=seconds, sha256=shared.sha(shared.raw(first)), label=label)

    def final_accounting(self, procedure, name, expect_project=None):
        """Wait for quiet work, then check execution identity and exact settlement against the archive."""
        seconds = self.budget(procedure, 'quiet ' + name) if (procedure, 'quiet ' + name) in COMPONENTS else SETTLE_SECONDS
        snapshot = self.observe(procedure, 'exact-settlement', 'all work settles', 'quiet ' + name,
                                lambda: (lambda s: s if quiet(s, self.project(name, s)) else None)(self.snapshot()),
                                seconds, self.project_uids[procedure])
        project = self.project(name, snapshot)
        receipts, refs = self.receipts(project['metadata']['uid'])
        found = duplicates(receipts)
        self.record(procedure, 'no-duplicate-executions', not (found['duplicateIDs'] or found['duplicateJobUIDs']
                                                               or found['tasksWithRepeatedExecutor']),
                    'each execution ID and Job UID appears in one receipt, and no Task ran its executor twice', **found)
        result = settlement(snapshot, project, receipts)
        self.record(procedure, 'exact-settlement', not result['errors'],
                    'archived receipts sum to the Project charge, nothing is pending, and current status matches each receipt', **result)
        return snapshot, receipts, refs

    # -- A06

    def a06(self):
        P = self.begin('a06')
        name, uid = self.apply(P)
        state = self.seen.ctx
        state.update(unknown=None, denial=None)

        def faults():
            """Delete the slow executor's Job, then deny Project status while the blocked check and the sibling both run."""
            s = self.snapshot()
            unknown = task_named(s, uid, 'unknown')
            e = execution(unknown, 'stageExecution')
            job = e and next((j for j in s['Job'] if j['metadata']['uid'] == e.get('jobUID')), None)
            if state['unknown'] is None and job and live_pod(s, e.get('jobUID')):
                state['unknown'] = dict(execution=identity(e), deleted=self.delete_job(job))
                self.event('a06-unknown', **state['unknown'])
            blocked, sibling = task_named(s, uid, 'blocked'), task_named(s, uid, 'sibling')
            check, work = execution(blocked, 'stageCheckExecution'), execution(sibling, 'stageExecution')
            if state['denial'] is None and check and work and live_pod(s, check.get('jobUID')) and live_pod(s, work.get('jobUID')):
                rbac = self.deny('projects/status')
                # Read after the denial is in force, so no permitted write can follow it.
                state['denial'] = dict(check=identity(check), sibling=identity(work), project=self.project(name)['status'], rbac=rbac)
                self.event('a06-denied', check=state['denial']['check'], sibling=state['denial']['sibling'],
                           rbac=state['denial']['rbac'])
                # Both now finish while the denial holds.
                self.release('blocked.check')
                self.release('sibling.executor')
            return state['unknown'] is not None and state['denial'] is not None
        self.wait('A06 fault windows', faults, FIRST_CHECK_SECONDS, uid)
        denial = state['denial']

        # The check finishes while its result cannot reach the Project.
        def check_exited():
            s = self.snapshot()
            return terminated(s, denial['check']['jobUID'])
        exited = self.wait('blocked check exit', check_exited, HELD_EXIT_SECONDS)
        quiet_denied = self.unchanged('Project status while denied', lambda: self.project(name)['status'])
        self.record(P, 'status-denied', denial['rbac']['canI'] == dict(patch='no', update='no') and quiet_denied['unchanged'],
                    'the manager may not patch or update projects/status, and the Project status stays unchanged after the blocked check exits',
                    rbac=denial['rbac'], checkExit=exited, quiet=quiet_denied)
        assertion = 'a new manager Pod starts while the denial holds, and the Project status still matches the pre-denial status'

        def still_denied(s, lease):
            rules = shared.sha(shared.raw(self.role()['rules']))
            evidence = dict(denied=[d['resource'] for d in self.denials], rulesSHA256=rules,
                            projectStatusUnchanged=self.project(name, s)['status'] == denial['project'])
            return ('projects/status' in evidence['denied'] and rules == denial['rbac']['deniedRulesSHA256']
                    and evidence['projectStatusUnchanged']), evidence
        restart = self.restart_manager(P, 'restart-while-denied', assertion, still_denied)
        quiet_restarted = self.unchanged('Project status after restart', lambda: self.project(name)['status'])
        self.record(P, 'restart-while-denied', quiet_restarted['unchanged'] and self.project(name)['status'] == denial['project'],
                    assertion, restart=restart, quiet=quiet_restarted)
        restored = self.restore()
        self.record(P, 'rbac-restored', len(restored) == 1 and restored[0]['rulesSHA256'] == restored[0]['originalRulesSHA256']
                    and restored[0]['canI'] == dict(patch='yes', update='yes'),
                    'the manager role returns to its exact original rules and may write projects/status again', restored=restored)

        def halted():
            s = self.snapshot()
            project, blocked = self.project(name, s), task_named(s, uid, 'blocked')
            local = status_of(blocked, 'VerifyHalt')
            if local['status'] == 'True' and is_reason(project, 'VerifyHalt', 'True', 'StageVerificationBlocked'):
                return s
            return None
        s = self.observe(P, 'blocked-hold', 'the blocked verdict halts the Task and the Project', 'verification hold', halted, STEP_SECONDS)
        project, blocked = self.project(name, s), task_named(s, uid, 'blocked')
        local, held = status_of(blocked, 'VerifyHalt'), status_of(project, 'VerifyHalt')
        exact = resume_args(blocked, uid)
        advertised = advertised_resume(held['message'])
        self.record(P, 'blocked-hold', local['reason'] == 'StageVerificationBlocked' and held['message'] == local['message']
                    and status_of(project, 'StageReady')['reason'] == 'StageVerificationBlocked'
                    and identity(execution(blocked, 'stageCheckExecution'))['id'] == denial['check']['id']
                    and advertised == dict(address=exact[1], namespace=self.target.namespace, flags=exact[2:]),
                    'Task and Project VerifyHalt are True with StageVerificationBlocked on the same check, and the advertised resume command is exact',
                    task=local, project=held, projectReady=status_of(project, 'StageReady'), advertised=advertised, check=identity(execution(blocked, 'stageCheckExecution')))

        def sibling_done():
            s = self.snapshot()
            sibling = task_named(s, uid, 'sibling')
            e = execution(sibling, 'stageExecution')
            exit_ = terminated(s, denial['sibling']['jobUID'])
            return (e, exit_) if e and e.get('settled') is True and exit_ else None
        e, exit_ = self.observe(P, 'sibling-progress', 'the sibling executor finishes and settles', 'sibling executor', sibling_done, STEP_SECONDS)
        finished, denied = timestamp(exit_['finishedAt']), timestamp(denial['rbac']['deniedAt'])
        self.record(P, 'sibling-progress', e['id'] == denial['sibling']['id'] and e.get('jobUID') == denial['sibling']['jobUID']
                    and e['state'] == 'Completed' and exit_['exitCode'] == 0 and finished is not None and denied is not None and finished > denied,
                    'the sibling executor that was running at the denial exits 0 after it, then settles Completed with the same execution and Job',
                    before=denial['sibling'], after=identity(e), exit=exit_, deniedAt=denial['rbac']['deniedAt'])

        stale = list(exact)
        stale[-1] = execution(blocked, 'stageExecution')['id']
        code, output = self.tide(*stale)
        after = self.project(name)
        self.record(P, 'stale-resume-refused', code != 0 and status_of(after, 'VerifyHalt') == held
                    and RESOLUTION not in after['metadata'].get('annotations', {}),
                    'resume naming another execution exits nonzero and leaves the Project hold and annotations untouched',
                    exit=code, output=output, projectHalt=status_of(after, 'VerifyHalt'))
        code, output = self.tide(*exact)
        self.event('a06-resume', exit=code, output=output[:2000])

        def resolved():
            s = self.snapshot()
            project, task = self.project(name, s), task_named(s, uid, 'blocked')
            if is_reason(task, 'VerifyHalt', 'False', 'StageVerificationResolved') and is_reason(project, 'VerifyHalt', 'False', 'StageVerificationResolved'):
                return s
            return None
        s = self.observe(P, 'exact-resume', 'exact resume releases both holds', 'verification release', resolved, STEP_SECONDS)
        project = self.project(name, s)
        self.record(P, 'exact-resume', code == 0 and 'released task/' in output
                    and project['metadata'].get('annotations', {}).get(RESOLUTION) == exact[-1],
                    'the exact command exits 0, both holds become StageVerificationResolved and the Project records the released execution',
                    exit=code, output=output, task=status_of(task_named(s, uid, 'blocked'), 'VerifyHalt'),
                    project=status_of(project, 'VerifyHalt'), resolution=project['metadata'].get('annotations', {}).get(RESOLUTION))

        s = self.observe(P, 'sibling-accepted', 'the sibling is accepted after resume', 'sibling acceptance',
                         lambda: (lambda s: s if task_accepted(task_named(s, uid, 'sibling')) else None)(self.snapshot()), OUTCOME_SECONDS)
        sibling = task_named(s, uid, 'sibling')
        self.record(P, 'sibling-accepted', True, 'the independent sibling reaches TaskAccepted',
                    ready=status_of(sibling, 'StageReady'), check=identity(execution(sibling, 'stageCheckExecution')))

        snapshot, receipts, _ = self.final_accounting(P, name)
        failed = task_named(snapshot, uid, 'failed')
        e = execution(failed, 'stageExecution')
        ready = status_of(failed, 'StageReady')
        self.record(P, 'failed-executor', ready['status'] == 'False' and ready['reason'] == 'TaskExecutorFailed'
                    and 'failed with blocked' in ready['message'] and bool(e) and e['state'] == 'Failed' and e.get('settled') is True,
                    'the out-of-scope executor settles Failed and its Task reports TaskExecutorFailed with the worker reason',
                    ready=ready, execution=identity(e))
        unknown = task_named(snapshot, uid, 'unknown')
        e, ready = execution(unknown, 'stageExecution'), status_of(unknown, 'StageReady')
        archived = [r['execution'] for r in receipts if r['kind'] == 'task-settlements' and r['owner'].get('uid') == unknown['metadata']['uid']]
        self.record(P, 'unknown-executor', ready['status'] == 'False' and ready['reason'] == 'TaskExecutorUnknown' and bool(e)
                    and e['state'] == 'Unknown' and e.get('settled') is True and e['id'] == state['unknown']['execution']['id']
                    and len(archived) == 1 and archived[0]['id'] == e['id'],
                    'the executor whose Job was deleted settles Unknown once and its Task reports TaskExecutorUnknown',
                    injected=state['unknown'], ready=ready, execution=identity(e), receipts=len(archived))
        dependent = task_named(snapshot, uid, 'dependent')
        held_ = status_of(dependent, 'StageDispatchReady')
        jobs = [j['metadata']['name'] for j in project_jobs(snapshot, self.project(name, snapshot))
                if any(o['uid'] == dependent['metadata']['uid'] for o in j['metadata'].get('ownerReferences', []))]
        self.record(P, 'dependent-held', not execution(dependent, 'stageExecution') and not jobs and held_['status'] == 'False'
                    and held_['reason'] == 'StageDispatchHeld' and any(m in held_['message'] for m in PREREQUISITE_HOLDS),
                    'the dependent of the failed Task never dispatches and holds on its missing prerequisite acceptance',
                    dispatch=held_, ready=status_of(dependent, 'StageReady'), jobs=jobs)
        blocked, root, project = task_named(snapshot, uid, 'blocked'), root_stage(snapshot, uid), self.project(name, snapshot)
        self.record(P, 'blocked-unaccepted', not task_accepted(blocked) and not stage_accepted(root) and not project_accepted(project),
                    'releasing the hold grants no acceptance to the blocked Task, the root Stage or the Project',
                    blocked=status_of(blocked, 'StageReady'), root=status_of(root, 'Ready'), project=status_of(project, 'StageReady'))

    # -- A07

    def a07_relay(self):
        P = self.begin('a07-relay')
        name, uid = self.apply(P)
        first, attempts = {}, {}

        def retry():
            s = self.snapshot()
            task = task_named(s, uid, 'relay')
            e = execution(task, 'stageCheckExecution')
            if e and e['attempt'] == 1 and e.get('jobUID'):
                first.setdefault('check', identity(e))
                first['executorID'] = e['executorID']
                attempts[1] = {k: e.get(k) for k in ('id', 'jobUID', 'finishedAt', 'state')}
            if first and e and (e['attempt'] >= 2 or status_of(task, 'StageCheckReady')['reason'] == 'TaskInfrastructureRetry'):
                return s, task
            return None
        s, task = self.observe(P, 'retry-prepared', 'a transport failure prepares a second check', 'relay retry', retry,
                               self.budget(P, 'relay retry'), uid)
        self.record(P, 'retry-prepared', True, 'the reset check is followed by TaskInfrastructureRetry or a second check attempt',
                    first=first, current=identity(execution(task, 'stageCheckExecution')), condition=status_of(task, 'StageCheckReady'))
        assertion = 'the manager restarts during the retry'

        def retrying(s, lease):
            """Attempt 1 failed and a second attempt is prepared, but has not settled and nothing accepted the Task."""
            task = task_named(s, uid, 'relay')
            e = execution(task, 'stageCheckExecution')
            evidence = dict(attempt1=attempts.get(1), subPoint=sub_point(s, e))
            if e and e['attempt'] >= 2:
                evidence['attempt2'] = {k: e.get(k) for k in ('id', 'jobUID', 'dispatchStartedAt')}
                found = live_pod(s, e.get('jobUID')) and job_pod(s, e['jobUID'])
                if found:
                    evidence['pod'] = found
            prepared = bool(e) and (e['attempt'] >= 2 or status_of(task, 'StageCheckReady')['reason'] == 'TaskInfrastructureRetry')
            settled = bool(e) and e['attempt'] >= 2 and e.get('settled') is True
            return prepared and not settled and e['attempt'] < 3 and not task_accepted(task), evidence
        self.record(P, 'restart', True, assertion, **self.restart_manager(P, 'restart', assertion, retrying))
        s = self.observe(P, 'retry-accepted', 'the retried check accepts the Task', 'relay acceptance',
                         lambda: (lambda s: s if task_accepted(task_named(s, uid, 'relay')) else None)(self.snapshot()),
                         self.budget(P, 'relay acceptance'))
        e = execution(task_named(s, uid, 'relay'), 'stageCheckExecution')
        self.record(P, 'retry-accepted', e['attempt'] == 2 and e['executorID'] == first['executorID']
                    and e['id'] != first['check']['id'] and e.get('jobUID') not in (None, first['check']['jobUID'])
                    and e['attempt'] <= DEFAULT_INFRASTRUCTURE_ATTEMPTS,
                    'the Task is accepted by check attempt 2 of the same executor, with a new check identity and Job',
                    first=first, accepted=identity(e))
        events = [v for v in self.fault_events() if v.get('kind') == 'transport-reset']
        self.wait('Project acceptance', lambda: project_accepted(self.project(name)), self.budget(P, 'Project acceptance'))
        latency = self.outcome_latency(P, 'Project acceptance', root_stage(self.seen.snapshot, uid))
        snapshot, receipts, _ = self.final_accounting(P, name)
        relay = task_named(snapshot, uid, 'relay')
        checks = sorted((r['execution'] for r in receipts if r['kind'] == 'task-check-settlements'
                         and r['owner'].get('uid') == relay['metadata']['uid']), key=lambda e: e['attempt'])
        self.record(P, 'fault-injected', events == [dict(event='fixture-fault', kind='transport-reset', task='relay')]
                    and [c['attempt'] for c in checks] == [1, 2] and checks[0]['state'] == 'Failed' and checks[1]['state'] == 'Completed',
                    'the fixture reset exactly one relay check, whose receipt settled Failed before the accepted retry',
                    events=events, checks=[identity(c) for c in checks], outcomeDispatchLatency=latency)

    def a07_repair(self):
        P = self.begin('a07-repair')
        name, uid = self.apply(P)

        def repairing():
            s = self.snapshot()
            tour = stage_goal(s, uid, 'FAILURE_A07_TOUR')
            planner = execution(tour, 'plannerExecution')
            ready = status_of(tour, 'Ready')
            if ready['reason'] in ('StageRepairRequested', 'StageRepairPlanning') or (planner and planner['targetRevision'] == 2):
                return tour
            return None
        tour = self.observe(P, 'repairable', 'the tournament Stage requests repair', 'tournament repair', repairing,
                            self.budget(P, 'tournament repair'), uid)
        self.record(P, 'repairable', True, 'the first outcome is REPAIRABLE and a repair planner targets revision 2',
                    outcomeDispatchLatency=self.outcome_latency(P, 'tournament repair', tour),
                    ready=status_of(tour, 'Ready'), verification=identity(execution(tour, 'verificationExecution')),
                    planner=dict(identity(execution(tour, 'plannerExecution')) or {}, targetRevision=(execution(tour, 'plannerExecution') or {}).get('targetRevision')))
        assertion = 'the manager restarts during repair'

        def repairing_still(s, lease):
            tour = stage_goal(s, uid, 'FAILURE_A07_TOUR')
            planner, verification = execution(tour, 'plannerExecution'), execution(tour, 'verificationExecution')
            ready = status_of(tour, 'Ready')
            requested = ready['reason'] in ('StageRepairRequested', 'StageRepairPlanning') or bool(planner and planner['targetRevision'] == 2)
            evaluated = bool(verification and verification.get('targetRevision') == 2 and verification.get('settled'))
            return requested and not stage_accepted(tour) and not evaluated, dict(ready=ready, planner=identity(planner),
                                                                                   verification=identity(verification))
        self.record(P, 'restart', True, assertion, **self.restart_manager(P, 'restart', assertion, repairing_still))
        s = self.observe(P, 'repair-accepted', 'the repaired Stage is accepted', 'repair acceptance',
                         lambda: (lambda s: s if stage_accepted(stage_goal(s, uid, 'FAILURE_A07_TOUR')) else None)(self.snapshot()),
                         self.budget(P, 'repair acceptance'), uid)
        tour = stage_goal(s, uid, 'FAILURE_A07_TOUR')
        admitted = tour['status'].get('admittedRevision', {}).get('key', {}).get('revision')
        verification = execution(tour, 'verificationExecution')
        self.record(P, 'repair-accepted', admitted == 2 and verification['attempt'] == 2 and verification['targetRevision'] == 2,
                    'the tournament Stage is accepted on admitted revision 2 by its second evaluation',
                    admittedRevision=admitted, verification=dict(identity(verification), targetRevision=verification['targetRevision']),
                    ready=status_of(tour, 'Ready'), outcomeDispatchLatency=self.outcome_latency(P, 'repair acceptance', tour))
        s = self.observe(P, 'bounded-exhaustion', 'the bounded Stage exhausts repair', 'repair exhaustion',
                         lambda: (lambda s: s if status_of(stage_goal(s, uid, 'FAILURE_A07_BOUND'), 'Ready')['reason'] == 'StageRepairExhausted' else None)(self.snapshot()),
                         self.budget(P, 'repair exhaustion'), uid)
        latency = self.outcome_latency(P, 'repair exhaustion', stage_goal(s, uid, BOUND))
        snapshot, receipts, _ = self.final_accounting(P, name)
        tour, bound = stage_goal(snapshot, uid, 'FAILURE_A07_TOUR'), stage_goal(snapshot, uid, 'FAILURE_A07_BOUND')

        def owned(kind, stage):
            return [r['execution'] for r in receipts if r['kind'] == kind and r['owner'].get('uid') == stage['metadata']['uid']]
        rounds = {}
        for e in owned('stage-planner-settlements', tour):
            rounds[e['targetRevision']] = rounds.get(e['targetRevision'], 0) + 1
        outcomes = sorted(e['attempt'] for e in owned('stage-outcome-settlements', tour))
        self.record(P, 'tournament-rounds', rounds == {1: ROUND_JOBS, 2: ROUND_JOBS} and outcomes == [1, 2],
                    f'each tournament revision settles {ROUND_JOBS} planning Jobs and the Stage settles two evaluations',
                    plannerReceiptsByRevision={str(k): v for k, v in sorted(rounds.items())}, outcomeAttempts=outcomes)
        bounded_outcomes = owned('stage-outcome-settlements', bound)
        repairs = [e for e in owned('stage-planner-settlements', bound) if e['targetRevision'] > 1]
        ready = status_of(bound, 'Ready')
        self.record(P, 'bounded-exhaustion', ready['status'] == 'False' and len(bounded_outcomes) == 1 and not repairs
                    and not stage_accepted(bound),
                    'with zero repairs allowed, one REPAIRABLE evaluation ends in StageRepairExhausted and no repair planner',
                    ready=ready, outcomes=[identity(e) for e in bounded_outcomes], repairPlanners=len(repairs), outcomeDispatchLatency=latency)

    def a07_merge(self):
        P = self.begin('a07-merge')
        name, uid = self.apply(P)
        opened = set()

        def first():
            """Left executes only once right's check runs, so right's check starts on the base without left."""
            s = self.snapshot()
            right = execution(task_named(s, uid, 'right'), 'stageCheckExecution')
            if not opened and right and live_pod(s, right.get('jobUID')):
                self.release('left.executor')
                opened.add('left.executor')
            accepted = [k for k in ('left', 'right') if task_accepted(task_named(s, uid, k))]
            return accepted or None
        accepted = self.observe(P, 'one-accepted', 'one sibling is accepted', 'first sibling acceptance', first,
                                self.budget(P, 'first sibling acceptance'), uid)
        self.record(P, 'one-accepted', len(accepted) == 1, 'exactly one of the two siblings writing the same line is accepted first',
                    accepted=accepted)
        # Right's check is held until after the restart, so left is the only sibling that can be accepted first.
        winner, loser = 'left', 'right'
        assertion = 'the manager restarts between the acceptance and the conflicting integration'

        def conflict_pending(s, lease):
            left, right = task_named(s, uid, 'left'), task_named(s, uid, 'right')
            check = execution(right, 'stageCheckExecution')
            evidence = dict(left=status_of(left, 'StageReady'), right=status_of(right, 'StageCheckReady'), check=identity(check),
                            checkPod=check and live_pod(s, check.get('jobUID')))
            return (task_accepted(left) and not task_accepted(right) and bool(evidence['checkPod']) and check.get('settled') is not True
                    and evidence['right']['reason'] != 'TaskIntegrationIncomplete'), evidence
        watermark = self.hold_watermark('right.check')
        self.record(P, 'restart', True, assertion, **self.restart_manager(P, 'restart', assertion, conflict_pending))
        self.release('right.check')
        # The hold may run out after the delete; that is reported, while the re-read proved the restart point.
        hold_state = self.hold_state('right.check', watermark)
        self.observe(P, 'conflict-held', 'the other sibling stops at integration', 'integration conflict',
                     lambda: status_of(task_named(self.snapshot(), uid, loser), 'StageCheckReady')['reason'] == 'TaskIntegrationIncomplete',
                     self.budget(P, 'integration conflict'))
        held = self.unchanged('conflicted Task', lambda: (lambda t: (task_accepted(t), status_of(t, 'StageCheckReady')['reason']))(
            task_named(self.snapshot(), uid, loser)))
        snapshot = self.snapshot()
        task = task_named(snapshot, uid, loser)
        self.record(P, 'conflict-held', held['unchanged'] and not task_accepted(task) and task_accepted(task_named(snapshot, uid, winner))
                    and status_of(task, 'StageCheckReady')['reason'] == 'TaskIntegrationIncomplete',
                    'the conflicting sibling reports TaskIntegrationIncomplete and stays unaccepted while the first stays accepted',
                    task=loser, check=status_of(task, 'StageCheckReady'), ready=status_of(task, 'StageReady'),
                    execution=identity(execution(task, 'stageCheckExecution')), quiet=held, holdState=hold_state)
        self.final_accounting(P, name)

    def a07_stale(self):
        """Record, without asserting a policy, whether a stale-base recheck consumes an infrastructure attempt."""
        P = self.begin('a07-stale')
        name, uid = self.apply(P)
        seen = {}

        def accepted_early():
            s = self.snapshot()
            late = execution(task_named(s, uid, 'late'), 'stageCheckExecution')
            if late and late['attempt'] == 1 and 'late' not in seen:
                seen['late'] = dict(identity(late), requestedAt=late['requestedAt'], executorID=late['executorID'])
            # The fast sibling executes only once the slow check runs on the base without it.
            if 'early' not in seen and late and late['attempt'] == 1 and live_pod(s, late.get('jobUID')):
                self.release('early.executor')
                seen['early'] = True
            early = task_named(s, uid, 'early')
            return early if task_accepted(early) else None
        early = self.observe(P, 'early-accepted', 'the fast sibling is accepted', 'early acceptance', accepted_early,
                             self.budget(P, 'early acceptance'), uid)
        accepted_at = condition(early, 'StageReady').get('lastTransitionTime', '')
        self.record(P, 'early-accepted', True, 'the fast sibling reaches TaskAccepted', acceptedAt=accepted_at)
        self.release('late.check')

        def resolved():
            s = self.snapshot()
            late = task_named(s, uid, 'late')
            e = execution(late, 'stageCheckExecution')
            if e and e['attempt'] == 1 and 'late' not in seen:
                seen['late'] = dict(identity(e), requestedAt=e['requestedAt'], executorID=e['executorID'])
            reason = status_of(late, 'StageCheckReady')['reason']
            if reason == 'TaskIntegrationRecheckExhausted' or (e and e['attempt'] >= 2) or task_accepted(late):
                return late
            return None
        late = self.observe(P, 'stale-base-recheck', 'the slow sibling meets the moved base', 'stale base', resolved, self.budget(P, 'stale base'))
        e = execution(late, 'stageCheckExecution')
        check = status_of(late, 'StageCheckReady')
        first = seen.get('late')
        stale = bool(first) and timestamp(first['requestedAt']) is not None and timestamp(accepted_at) is not None \
            and timestamp(first['requestedAt']) <= timestamp(accepted_at)
        refused = check['reason'] == 'TaskIntegrationRecheckExhausted'
        rechecked = e['attempt'] >= 2
        self.record(P, 'stale-base-recheck', stale and (refused or rechecked),
                    'the slow check began before the fast sibling integrated, and the moved base either produced a second check or was refused',
                    maxInfrastructureAttempts=PROCEDURES[P][2], firstCheck=first, earlyAcceptedAt=accepted_at,
                    current=identity(e), condition=check, accepted=task_accepted(late),
                    consumesInfrastructureAttempt=refused if (refused or rechecked) else 'unobserved')
        self.final_accounting(P, name)

    def a07_accept(self):
        P = self.begin('a07-accept')
        name, uid = self.apply(P)

        def running():
            s = self.snapshot()
            task = task_named(s, uid, 'gate')
            e = execution(task, 'stageCheckExecution')
            return (task, e) if e and live_pod(s, e.get('jobUID')) else None
        task, check = self.wait('gate check', running, FIRST_CHECK_SECONDS, uid)
        before = self.seen.ctx['before'] = identity(check)
        rbac = self.deny('tasks/status')
        self.release('gate.check')
        exited = self.wait('gate check exit', lambda: terminated(self.snapshot(), before['jobUID']), HELD_EXIT_SECONDS)

        def task_status():
            return task_named(self.snapshot(), uid, 'gate')['status']
        frozen = task_status()
        quiet_denied = self.unchanged('Task status while denied', task_status)
        self.record(P, 'status-denied', rbac['canI'] == dict(patch='no', update='no') and quiet_denied['unchanged']
                    and not task_accepted(task_named(self.snapshot(), uid, 'gate')),
                    'with tasks/status withdrawn, the finished check cannot record completion or acceptance',
                    rbac=rbac, checkExit=exited, quiet=quiet_denied)
        assertion = 'a new manager Pod starts while the denial holds and the Task status stays frozen'

        def still_denied(s, lease):
            gate = task_named(s, uid, 'gate')
            rules = shared.sha(shared.raw(self.role()['rules']))
            evidence = dict(denied=[d['resource'] for d in self.denials], rulesSHA256=rules, statusFrozen=gate['status'] == frozen,
                            check=identity(execution(gate, 'stageCheckExecution')))
            return ('tasks/status' in evidence['denied'] and rules == rbac['deniedRulesSHA256'] and evidence['statusFrozen']
                    and (evidence['check'] or {}).get('id') == before['id']), evidence
        restart = self.restart_manager(P, 'restart-while-denied', assertion, still_denied)
        quiet_restarted = self.unchanged('Task status after restart', task_status)
        self.record(P, 'restart-while-denied', quiet_restarted['unchanged'] and task_status() == frozen,
                    assertion, restart=restart, quiet=quiet_restarted)
        restored = self.restore()
        self.record(P, 'rbac-restored', len(restored) == 1 and restored[0]['rulesSHA256'] == restored[0]['originalRulesSHA256']
                    and restored[0]['canI'] == dict(patch='yes', update='yes'),
                    'the manager role returns to its exact original rules', restored=restored)
        s = self.observe(P, 'accepted-once', 'the Task is accepted after restore', 'gate acceptance',
                         lambda: (lambda s: s if task_accepted(task_named(s, uid, 'gate')) else None)(self.snapshot()), STEP_SECONDS)
        task = task_named(s, uid, 'gate')
        after = identity(execution(task, 'stageCheckExecution'))
        receipts, refs = self.receipts(uid)
        checks = [r for r in receipts if r['kind'] == 'task-check-settlements' and r['owner'].get('uid') == task['metadata']['uid']]
        acceptances = [r for r in refs if r.startswith(owner_prefix('task-acceptances', task['metadata']['uid']))]
        self.record(P, 'accepted-once', after['id'] == before['id'] and after['jobUID'] == before['jobUID'] and len(checks) == 1
                    and len(acceptances) == 1,
                    'the original check completes the acceptance, with one check receipt and one acceptance reference',
                    before=before, after=after, checkReceipts=len(checks), acceptanceRefs=acceptances)
        s = self.observe(P, 'project-accepted', 'the Project is accepted', 'Project acceptance',
                         lambda: (lambda s: s if project_accepted(self.project(name, s)) else None)(self.snapshot()), OUTCOME_SECONDS)
        if s is None:
            return
        # The Project proves its roots from retained evidence, not from their Ready conditions, so a root re-verifying
        # after a transient StageAcceptanceUnverified may trail it; one snapshot must show both accepted.
        s = self.observe(P, 'project-accepted', 'the root Stage and the Project are accepted', 'root acceptance',
                         lambda: (lambda s: s if project_accepted(self.project(name, s)) and stage_accepted(root_stage(s, uid)) else None)(
                             self.snapshot()), STEP_SECONDS)
        if s is None:
            return
        self.record(P, 'project-accepted', stage_accepted(root_stage(s, uid)),
                    'the root Stage and the Project are accepted after the interrupted acceptance',
                    root=status_of(root_stage(s, uid), 'Ready'), project=status_of(self.project(name, s), 'StageReady'))
        self.final_accounting(P, name)

    # -- provider billing halt

    def billing_halt(self):
        """One provider refuses for lack of credit while a second Task runs and a third waits for its slot."""
        P = self.begin('billing-halt')
        name, uid = self.apply(P)
        state = self.seen.ctx['billing'] = {}

        def window():
            """Two lane executors run and the third Task has only the lane's executor limit between it and dispatch."""
            s = self.snapshot()
            lane, tasks = stage_goal(s, uid, LANE), {k: task_named(s, uid, k) for k in LANE_TASKS}
            live = [k for k in LANE_TASKS if live_pod(s, (execution(tasks[k], 'stageExecution') or {}).get('jobUID'))]
            full = lane and dict(status='False', reason='StageDispatchHeld', message=f'ancestor Stage {lane["metadata"]["name"]} {CAPACITY_FULL}')
            waiting = [k for k in LANE_TASKS if not execution(tasks[k], 'stageExecution') and status_of(tasks[k], 'StageDispatchReady') == full]
            return (s, live, waiting) if len(live) == 2 and len(waiting) == 1 else None
        s, (exhausted, running), (queued,) = self.observe(
            P, 'work-in-flight', 'two lane executors run while the third Task waits for a slot', 'billing fault window', window,
            self.budget(P, 'billing fault window'), uid)
        before = {k: identity(work_of(s, uid, k)) for k in (exhausted, running)}
        # Everything the Project owns now. Until the resume, any other execution or Job started under the halt.
        state.update(exhausted=exhausted, running=running, queued=queued, before=before[exhausted],
                     executions=sorted(base.executions(s, uid)), jobs=sorted(owned_jobs(s, uid)))
        self.record(P, 'work-in-flight', not any(e['settled'] for e in before.values()),
                    'two independent executors run unsettled, and a third independent Task has no execution and is held only by the executor limit',
                    exhausted=dict(task=exhausted, execution=before[exhausted]), running=dict(task=running, execution=before[running]),
                    queued=dict(task=queued, dispatch=status_of(task_named(s, uid, queued), 'StageDispatchReady')),
                    executions=state['executions'], jobs=state['jobs'])

        self.provider(exhausted, exhausted=True)
        self.release(exhausted + '.executor')

        def crossing(s):
            """What each process the refusal crossed says about it: the fixture, that Pod's credproxy and its worker."""
            stub = worker_stub(s, before[exhausted]['jobUID'])
            return dict(refusals=[v for v in self.fault_events() if v.get('kind') == 'credit-exhausted'],
                        credproxy=self.credproxy_marks(stub['pod']) if stub else [], worker=stub)

        def halted():
            s = self.snapshot()
            return s if status_of(self.project(name, s), 'BillingHalt')['status'] == 'True' else None
        try:
            s = self.observe(P, 'billing-halted', 'the Project halts on exhausted credit', 'billing halt', halted, OUTCOME_SECONDS)
        except Failure:
            # Teardown removes the Pod, so keep where the signal was lost first.
            with contextlib.suppress(Failure):
                self.event('billing-halt-missing', **crossing(self.snapshot()))
            raise
        state['halted'] = True
        halt = status_of(self.project(name, s), 'BillingHalt')
        advertised = advertised_billing(halt['message'])
        in_flight = work_of(s, uid, running)
        self.record(P, 'billing-halted', halt['reason'] == 'CreditBalanceTooLow'
                    and advertised == dict(execution=before[exhausted]['id'], command=['tide', 'resume', name, '--namespace', self.target.namespace, '--billing', '--project-uid', uid])
                    and in_flight['id'] == before[running]['id'] and not in_flight.get('settled') and bool(live_pod(s, before[running]['jobUID'])),
                    'BillingHalt is True with CreditBalanceTooLow, names the refused execution and the resume command with this Project UID, '
                    'and the other executor still runs',
                    halt=halt, advertised=advertised, running=identity(in_flight))
        seen = crossing(s)
        stub = seen['worker']
        requests = self.hold_watermark(exhausted + '.executor')
        self.record(P, 'provider-exhausted', seen['refusals'] == [dict(event='fixture-fault', kind='credit-exhausted', task=exhausted)]
                    and seen['credproxy'] == [CREDPROXY_MARK] and stub['exitCode'] == 1 and stub['reason'].startswith(WORKER_MARK),
                    'the fixture refused one request, the credproxy of that Pod classified it, and the worker reported the billing marker',
                    **seen, requests=requests)

        self.release(running + '.executor')

        def accounted():
            """The refused and the running executor both settled, and the archive agrees with the Project charge."""
            s = self.snapshot()
            project = self.project(name, s)
            if not quiet(s, project):
                return None
            receipts, _ = self.receipts(uid)
            result = settlement(s, project, receipts)
            return None if result['errors'] else (s, receipts, result)
        s, receipts, result = self.observe(P, 'running-settled', 'the running executor settles its charge under the halt',
                                           'running settlement', accounted, SETTLE_SECONDS)
        after, refused = identity(work_of(s, uid, running)), identity(work_of(s, uid, exhausted))
        archived = [r['execution'] for r in receipts if r['kind'] == 'task-settlements'
                    and r['owner'].get('uid') == task_named(s, uid, running)['metadata']['uid']]
        self.record(P, 'running-settled', after['state'] == 'Completed' and after['settled'] is True
                    and (after['id'], after['jobUID']) == (before[running]['id'], before[running]['jobUID'])
                    and type(after['settledCostCents']) is int and [(e['id'], e['settledCostCents']) for e in archived] == [(after['id'], after['settledCostCents'])]
                    and refused['state'] == 'Failed' and refused['settled'] is True
                    and status_of(self.project(name, s), 'BillingHalt') == halt,
                    'the executor running at the halt completes as the same execution and archives its own charge while the halt stands',
                    before=before[running], after=after, refused=refused, settlement=result)

        def held():
            """Both kinds of held work name the halt, so the quiet window is not merely idle."""
            s = self.snapshot()
            check, dispatch = status_of(task_named(s, uid, running), 'StageCheckReady'), status_of(task_named(s, uid, queued), 'StageDispatchReady')
            expected = f'Project {name} has {BILLING_HOLD}'
            return dict(check=check, dispatch=dispatch) if check['reason'] == 'StageCheckHeld' and dispatch['reason'] == 'StageDispatchHeld' \
                and expected in check['message'] and expected in dispatch['message'] else None
        holds = self.observe(P, 'quiet-while-halted', 'the settled Task check and the queued executor are held by the halt', 'billing holds', held, STEP_SECONDS)

        def dispatched():
            s = self.snapshot()
            return dict(started=started_since(s, uid, self.context()), halt=status_of(self.project(name, s), 'BillingHalt'))
        still = self.unchanged('dispatch under the billing halt', dispatched)
        final = dispatched()
        self.record(P, 'quiet-while-halted', still['unchanged'] and final == dict(started=None, halt=halt),
                    'with a check and an executor ready and held by the halt, no Stage, Task, check or outcome Job or execution starts',
                    holds=holds, quiet=still, final=final)

        # A real UID of this run that is not the Project's.
        wrong = stage_goal(self.snapshot(), uid, LANE)['metadata']['uid']
        code, output = self.tide('resume', name, '--billing', '--project-uid', wrong)
        after = self.project(name)
        self.record(P, 'wrong-uid-refused', code != 0 and f'is {uid}, which is not incarnation {wrong}' in output
                    and status_of(after, 'BillingHalt') == halt and BILLING_RESUMED_AT not in after['metadata'].get('annotations', {}),
                    'resume naming another UID exits nonzero for that reason and leaves the halt and the annotations untouched',
                    wrongUID=wrong, exit=code, output=output, halt=status_of(after, 'BillingHalt'))

        # The refused Task would now succeed, so only the product keeps it from being retried.
        self.provider(exhausted, exhausted=False)
        self.release(queued + '.executor')
        code, output = self.tide(*advertised['command'][1:])
        self.event('billing-resume', exit=code, output=output[:2000])

        def resumed():
            project = self.project(name)
            return project if is_reason(project, 'BillingHalt', 'False', 'BillingResumed') else None
        project = self.observe(P, 'exact-resume', 'the advertised command releases the halt', 'billing release', resumed, STEP_SECONDS)
        stamp = project['metadata'].get('annotations', {}).get(BILLING_RESUMED_AT)
        self.record(P, 'exact-resume', code == 0 and 'released the billing hold' in output and bool(stamp),
                    'the command from the condition message exits 0, BillingHalt becomes False with BillingResumed and the resume time is stamped',
                    command=advertised['command'], exit=code, output=output, halt=status_of(project, 'BillingHalt'), resumedAt=stamp)

        s = self.observe(P, 'held-work-completed', 'the held work dispatches and is accepted', 'held work acceptance',
                         lambda: (lambda s: s if all(task_accepted(task_named(s, uid, k)) for k in (running, queued)) else None)(self.snapshot()),
                         self.budget(P, 'held work acceptance'), uid)
        new = {'check of ' + running: check_of(s, uid, running), 'executor of ' + queued: work_of(s, uid, queued), 'check of ' + queued: check_of(s, uid, queued)}
        self.record(P, 'held-work-completed', work_of(s, uid, running)['id'] == before[running]['id']
                    and all(e and e['state'] == 'Completed' and e['id'] not in state['executions'] and e.get('jobUID')
                            and e['jobUID'] not in state['jobs'] for e in new.values()),
                    'the held check and the queued Task start only after the resume, complete, and both independent Tasks are accepted',
                    executor=identity(work_of(s, uid, running)), started={k: identity(e) for k, e in new.items()})

        snapshot, receipts, refs = self.final_accounting(P, name)
        task, project = task_named(snapshot, uid, exhausted), self.project(name, snapshot)
        owner, e, ready = task['metadata']['uid'], work_of(snapshot, uid, exhausted), status_of(task, 'StageReady')
        attempts = [(r['kind'], r['execution'].get('id')) for r in receipts if r['owner'].get('uid') == owner]
        jobs = sorted(j['metadata']['uid'] for j in project_jobs(snapshot, project) if any(o['uid'] == owner for o in j['metadata']['ownerReferences']))
        acceptances = [r for r in refs if r.startswith(owner_prefix('task-acceptances', owner))]
        refusals = [v for v in self.fault_events() if v.get('kind') == 'credit-exhausted']
        later = self.hold_watermark(exhausted + '.executor')
        self.record(P, 'exhausted-attempt-final', e['id'] == before[exhausted]['id'] and e['state'] == 'Failed' and e['attempt'] == before[exhausted]['attempt']
                    and attempts == [('task-settlements', e['id'])] and set(jobs) <= {e['jobUID']} and not acceptances
                    and not execution(task, 'stageCheckExecution') and (ready['status'], ready['reason']) == ('False', 'TaskExecutorFailed')
                    and len(refusals) == 1 and requests is not None and later == requests
                    and not stage_accepted(stage_goal(snapshot, uid, LANE)) and not stage_accepted(root_stage(snapshot, uid))
                    and not project_accepted(project) and is_reason(project, 'BillingHalt', 'False', 'BillingResumed'),
                    'the refused attempt stays the Task\'s only one, sends no further request, and neither it, its Stages nor the Project is accepted',
                    execution=identity(e), ready=ready, receipts=attempts, jobs=jobs, acceptanceRefs=acceptances, refusals=refusals,
                    requests=dict(atHalt=requests, final=later), lane=status_of(stage_goal(snapshot, uid, LANE), 'Ready'),
                    root=status_of(root_stage(snapshot, uid), 'Ready'), project=status_of(project, 'StageReady'))

    # -- protocol

    def execute(self):
        with self.processes.scope(self.processes.clock() + self.total):
            self.preflight()
            self.prepare()
            self.install()
            for procedure in self.procedures:
                if procedure in EXCLUSIVE:
                    self.attempt(procedure)
            self.together([p for p in self.procedures if p not in EXCLUSIVE])

    def attempt(self, procedure):
        """Run one procedure. Its failure ends it alone; a changed cluster identity ends the run."""
        self.begin(procedure)
        try:
            getattr(self, procedure.replace('-', '_'))()
        except Failure as error:
            fields = dict(contradiction=error.observed) if isinstance(error, Contradiction) else {}
            self.event('procedure-failed', procedure=procedure, error=str(error)[:500], **fields)
            self.preserve(procedure)
            # A halted run removes every Project in cleanup; tearing down now could only fail on the halt.
            if not isinstance(error, base.Stopped):
                self.teardown(procedure)
        except Exception as error:
            # A driver defect ends this procedure only; the location makes it actionable.
            frame = traceback.extract_tb(error.__traceback__)[-1]
            self.event('procedure-failed', procedure=procedure, error=f'{type(error).__name__}: {error}'[:500],
                       where=f'{pathlib.Path(frame.filename).name}:{frame.lineno} in {frame.name}')
            self.preserve(procedure)
            self.teardown(procedure)
        finally:
            if self.denials:
                self.event('restored', procedure=procedure, rules=self.restore())
        self.verify_identity()

    def together(self, procedures):
        """Run procedures in threads under this thread's deadline. Anything that would end the run halts them all first.

        Completion is read from events, not Thread.join: an interrupt inside join can leave a finished thread joinable only at the bound.
        """
        deadline, errors = self.processes.deadline, []
        done = [threading.Event() for _ in procedures]

        def run(procedure, finished):
            try:
                with self.processes.scope(deadline):
                    self.attempt(procedure)
            except BaseException as error:
                errors.append(error)
                self.processes.halt.set()
            finally:
                finished.set()
        threads = [threading.Thread(target=run, args=(p, e), name=p, daemon=True) for p, e in zip(procedures, done)]
        try:
            for thread in threads:
                thread.start()
            for finished in done:
                while not finished.wait(.2):
                    pass
        except BaseException:
            self.processes.halt.set()
            # Every command a procedure runs is bounded, so each thread sees the halt soon.
            end = time.monotonic() + 120
            for thread, finished in zip(threads, done):
                if thread.ident is not None:
                    finished.wait(max(0, end - time.monotonic()))
            raise
        if errors:
            raise errors[0]

    def teardown(self, procedure):
        """Delete a failed procedure's own Project by UID, then open its own unreleased holds.

        A deleting Project creates, binds and starts no further Job, check or acceptance, so the
        holds then only end Pods whose Jobs are going. Never takes the manager turn.
        """
        uid = self.project_uids.get(procedure)
        if not uid:
            return
        ns, name = self.target.namespace, PROCEDURES[procedure][0]
        try:
            self.delete(f'/apis/{base.TIDE_API}/namespaces/{ns}/projects/{name}', uid)
        except Failure as error:
            self.event('teardown-failed', procedure=procedure, error=str(error)[:300])
            return
        record = dict(procedure=procedure, project=name, uid=uid, at=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()),
                      apiAt=self.deleted_at(name, uid))
        self.teardowns.append(record)
        self.event('teardown-delete', **{k: v for k, v in record.items() if k != 'at'})
        self.open_holds([procedure], 'teardown', 'teardown-release-failed')

    def deleted_at(self, name, uid):
        """The API server's deletion time of a Project its accounting finalizer still keeps, if it can be read."""
        try:
            value = self.get('projects', name, '-n', self.target.namespace)
        except Failure as error:
            self.event('teardown-time-unread', project=name, error=str(error)[:300])
            return None
        metadata = (value or {}).get('metadata', {})
        return metadata.get('deletionTimestamp') if metadata.get('uid') == uid else None

    def open_holds(self, procedures, reason, failed):
        for procedure in procedures:
            for hold in HOLDS[procedure]:
                if hold in self.released:
                    continue
                try:
                    self.release(hold, reason=reason, procedure=procedure)
                except Failure as error:
                    # The hold still ends by itself within HOLD_LIFETIME_SECONDS, sooner once its Job is deleted.
                    self.event(failed, hold=hold, procedure=procedure, error=str(error)[:300])

    def release_at_run_end(self):
        """Open every hold still closed, but only on the cluster and namespace this run created."""
        if not self.ledger['namespace']:
            return
        try:
            with self.processes.scope(self.processes.clock() + 300):
                self.verify_identity()
                self.open_holds(self.procedures, 'run-end', 'run-end-release-failed')
        except BaseException as error:
            self.event('run-end-release-skipped', error=str(error)[:300])

    def run(self):
        state, fields = 'FAIL', {}
        try:
            self.execute()
        except BaseException as error:
            fields['error'] = f'{type(error).__name__}: {error}'[:500]
        finally:
            # Every procedure thread has stopped; restore, diagnosis and cleanup run again.
            self.processes.halt.clear()
            self.release_at_run_end()
            # A denied role would keep cleanup from settling the Projects.
            try:
                if self.denials:
                    with self.processes.scope(self.processes.clock() + 120):
                        fields['restored'] = self.restore()
            except BaseException as error:
                fields['restored'] = dict(state='INCOMPLETE', error=f'{type(error).__name__}: {error}'[:500])
            failed = 'error' in fields or any(c['state'] != 'PASS' for c in self.complete())
            if self.ledger['namespace'] and failed:
                try:
                    with self.processes.scope(self.processes.clock() + 30):
                        fields['diagnosis'] = self.diagnose()
                except Exception as failure:
                    fields['diagnosis'] = type(failure).__name__
            try:
                fields['cleanup'] = self.cleanup()
            except BaseException as error:
                fields['cleanup'] = dict(state='INCOMPLETE', error=f'{type(error).__name__}: {error}'[:500])
        checks = self.complete()
        if 'error' not in fields and not self.denials and fields.get('cleanup', {}).get('state') == 'removed' \
                and checks and all(c['state'] == 'PASS' for c in checks):
            state = 'PASS'
        self.checks = checks
        self.save(state, **fields)
        return state


def budget_policy(policy):
    reason = ('fail closed: waits that include outcome dispatch use the single-Project measurement' if policy == 'alone'
              else 'opted in: the contended outcome dispatch measured under the starvation defect')
    return dict(outcome=policy, O=MEASURED[OUTCOME_POLICIES[policy]], reason=reason)


def plan(policy='alone'):
    return dict(mode='INERT', liveActions='NOT RUN', roles=list(ROLES), totalSeconds=total_seconds(policy, PROCEDURES), budgetPolicy=budget_policy(policy),
                budgets={f'{p}/{w}': budget(p, w, policy) for p, w in COMPONENTS},
                procedures={k: dict(project=v[0], goal=v[1], maxInfrastructureAttempts=v[2], checks=list(v[3])) for k, v in PROCEDURES.items()},
                tournament=TOURNAMENT, roundJobs=ROUND_JOBS,
                sourceSHA256={p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in (HERE / 'failure.py', HERE / 'fault_server.py')})


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('mode', nargs='?', choices=['plan', 'execute', 'cleanup'], default='plan')
    parser.add_argument('--kubeconfig')
    parser.add_argument('--context')
    parser.add_argument('--node-uid')
    parser.add_argument('--namespace')
    parser.add_argument('--image', action='append', default=[], metavar='ROLE=REF@sha256:DIGEST')
    parser.add_argument('--tide', help='absolute path of the tide CLI built from this checkout')
    parser.add_argument('--root', help='fresh evidence directory, or the retained one for cleanup')
    parser.add_argument('--procedure', action='append', choices=list(PROCEDURES), help='run only these procedures (default: all)')
    parser.add_argument('--outcome-budget', choices=list(OUTCOME_POLICIES), default='alone',
                        help='outcome dispatch measurement in budgets: alone (fail closed, default) or contended-defect (opt in)')
    parser.add_argument('--relay-option', choices=list(RELAY_OPTIONS),
                        help="the human's choice of where a07-relay restarts; required to execute (README, Decisions)")
    base.add_quiet_argument(parser, QUIET_SECONDS)
    args = parser.parse_args(argv)
    if args.mode == 'plan':
        print(json.dumps(plan(args.outcome_budget), indent=1))
        return 0
    required = ('kubeconfig', 'context', 'node_uid', 'namespace', 'image', 'tide', 'root')
    if not all(getattr(args, name) for name in required):
        raise Failure('missing explicit arguments: ' + ', '.join('--' + n.replace('_', '-') for n in required if not getattr(args, n)))
    if args.mode == 'execute' and not args.relay_option:
        raise Failure("--relay-option is the human's decision and must be named to execute")
    if any('=' not in value for value in args.image) or len({v.split('=', 1)[0] for v in args.image}) != len(args.image):
        raise Failure('each --image must name one distinct role')
    target = base.Target(args.kubeconfig, args.context, args.node_uid, args.namespace,
                         dict(value.split('=', 1) for value in args.image), args.tide)
    root = pathlib.Path(args.root).resolve()
    if args.mode == 'execute':
        root.mkdir(mode=0o700)
    qualification = Qualification(target, root, procedures=args.procedure, outcome_budget=args.outcome_budget,
                                  relay_option=args.relay_option)
    qualification.quiet_seconds = args.quiet_seconds

    def interrupt(*_):
        raise KeyboardInterrupt()
    previous = signal.signal(signal.SIGTERM, interrupt)
    try:
        if args.mode == 'cleanup':
            qualification.ledger = json.loads((root / 'created.json').read_text())
            result = qualification.cleanup()
            qualification.write('cleanup.json', shared.raw(result))
            print(json.dumps(result))
            return 0
        qualification.live = True
        state = qualification.run()
    finally:
        signal.signal(signal.SIGTERM, previous)
        qualification.stop_following()
    print(json.dumps(dict(state=state, evidence=str(root / 'evidence.json'))))
    return 0 if state == 'PASS' else 1


if __name__ == '__main__':
    raise SystemExit(main())
