# Retaining Stage receipts without finished Pods

Stage execution publishes its accepted inputs, outputs and settlements through
TIDE's protected Git history. The original Kubernetes Job also retains the
accounting acknowledgement and the Pod's termination evidence. A finished
worker consumes API and network-controller resources even after it has stopped
using CPU. Remove it after the outcome is durable.

## Preview and apply

Run against one explicit namespace. The default minimum age is one hour.
Start with the preview. Save any desired container logs first. TIDE retains
termination messages and image identities, not full stdout and stderr.

    tide compact --context CONTEXT -n NAMESPACE --older-than 1h --limit 100
    tide compact --context CONTEXT -n NAMESPACE --older-than 1h --limit 100 --apply

A pass considers the complete live Pod inventory. It skips non-Stage Jobs,
running workers, conflicting ownership, duplicate workers and finalized Pods.
It requires an original terminal Job with one counted result, no TTL, the
original Stage or Task UID and the exact dispatch charge acknowledgement.
Current executions also need a settled output. Earlier attempts keep their
Job identity and historical charge. Never use a Job TTL for this cleanup.

The writer stores a bounded, SHA-256 checked record in the original Job's
`tideproject.k8s/worker-receipt-v1` annotation. It includes the Job binding,
Pod UID, phase, container identities and termination records. It omits the
Pod spec, arbitrary annotations, mounts and environment. Restrict Job reads
as for worker evidence. The digest detects corruption, not a malicious writer.
The Job and Git history keep their existing lifetime and access policies.
The terminal receipt reader checks the original identity and can use this
record when the Pod is gone. A copy cannot turn a failure into acceptance.

A fresh API read must return the same evidence before deletion by Pod UID
and resource version. A changed Pod, missing receipt, concurrent update or
failed write leaves the worker for inspection. A retry can finish an
interrupted pass. An already absent Pod cannot be reconstructed by this tool.

## Automatic retention

Opt in per installation. Bind only the Pod delete verb in the selected
namespace to the manager service account. The example below assumes the
default local TIDE names. Inspect the target namespace and service account
before applying it. The default cluster role gains no permissions.

    kubectl --context CONTEXT apply -f docs/worker-retention-rbac.yaml

Add these two environment variables to the manager deployment together.

    TIDE_WORKER_POD_NAMESPACE=tide-system
    TIDE_WORKER_POD_RETENTION=1h

The duration must be at least ten minutes. A namespace-scoped manager must
select its watched namespace. Every five minutes the leader processes up to
50 eligible workers. Monitor `checked finished worker Pods` and
`could not compact worker receipts` in manager logs. For the initial
backlog use the CLI with a reviewed limit. To stop cleanup, remove both
variables then revoke the separate RoleBinding and Role. Retain the Jobs.
