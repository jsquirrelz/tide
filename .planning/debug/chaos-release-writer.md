---
status: investigating
finding: F-93
created: 2026-09-13
updated: 2026-09-13
integration_gate: BLOCKED
---

## Current focus

Capture the chaos-resume release-writer Job's terminal condition and its Pod's
exit status before cleanup. Do not infer DeadlineExceeded solely from timing.
No product or harness timeout change has been made for this failure.

## Observed failure

`/tmp/tide-testint-18.log`: MAKE_EXIT=2; Layer A 62/62; heavy controller and all
plain Go/Helm contract tests passed; Kind 36/37, zero skipped. Sole failed spec:
`chaos_resume_test.go:456`, waiting 120s for `chaos-resume-release-writer` to have
a True JobComplete condition. The test never reached its post-release Task
completion assertions. Its restart identity/attempt/completed-set/DAG assertions
had already passed.

The rebuilt F-92 manager image was independently verified in the running Pod:
`sha256:91199cd6396f4bab6bdebb82e458e185a2e8e686bbdb6aee9905bceebe054f3a`.
F-92's own live cap case passed (max 2, cap 2, drain 0, no stranded Tasks),
as did panels, tournaments and all-level filters. That does not make lap 18 green.

## Evidence

Export root:
`/var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T/kind-logs-tide-test/spec-1789337658150600000`

- Release-writer Pod UID: `56f8806e-44f7-42bb-96dd-add1d752b3fc`.
- Helper container ID: `9d695b73d536b73d52c52e735e85fb927813a03f33cc95cafce64c181a70825a`.
- Pod created 22:11:59Z. Containerd repeatedly timed out obtaining sandbox and
  container state. StartContainer returned at 22:12:39.875Z; container exit event
  at 22:12:40.390Z (the log does not print an explicit exit_status field).
- Kubelet reported Pod startup at 22:12:47Z as 48.074s. Unrelated credproxy
  readiness execs also timed out during the same period.
- Kubernetes Job controller logged a resource-version conflict adding uncounted
  Pods to the helper Job's status at 22:13:01Z. This alone is not a root cause.
- The helper has ActiveDeadlineSeconds=60, TTLSecondsAfterFinished=60; the
  observer waits 120s. The spec deletes the namespace BEFORE exportKindLogs.
  Live inspection after failure found the namespace's resources already gone;
  the export contained no helper container log. The terminal Job condition was
  not retained.
- Node disk was 94% used during image loading, but Node Ready=True and
  DiskPressure=False. No runtime eviction/OOM event was established. Do not
  attribute the failure to disk pressure from utilization alone.
- Only the current Go/Kind test runner was found during the later process check.
  This does not prove the historical absence of another runner.

## Next experiment

One heavy run at a time. Use the dedicated Kind cluster and the already-built
image set; inspect Makefile and installed commands before starting it. The lap-18
suite deleted its cluster on exit.

Run the existing chaos spec in isolation with no retries and capture a read-only
Job/Pod status watch BEFORE it creates its namespace. Record Job condition type,
status, reason, timestamps, and Pod termination reason/exitCode. Do not print
container environment or Secret data. Prefer preserving evidence externally
over changing the test's deadline before the failure mechanism is known.

The late lap-18 watch (`/tmp/tide-verifier-cap-job-status-watch.log`) demonstrates
the capture shape but began AFTER this failure, so it cannot supply its missing
condition. It is stopped. A successful rerun is diagnostic evidence, not grounds
to erase this failure or call its cause resolved.
