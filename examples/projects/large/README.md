# Bounded coding acceptance ($25 cap)

The large sample asks the current LangGraph runtime to build a standalone Go task-summary command under `examples/acceptance/task-summary/`, with input validation, table-driven tests and runnable examples. It does not change TIDE's provider implementation or require a Docker daemon inside the worker.

Its former runner, `make acceptance-v1`, waited for the removed hierarchy's `status.phase=Complete` and was deleted with it. No Stage acceptance runner replaces it yet. A paid run of this workload needs explicit authorization for the target repository and spend; the Project's cap is 2500 cents and must never be bypassed. Reaching the cap is a failed acceptance run.

Worker nodes must satisfy the [command isolation requirements](../../../docs/command-isolation.md). The startup check stops before model calls if namespace sandboxing is unavailable. The Kind smoke path uses the stub and does not prove the real runtime's compatibility.

For a zero-model-cost installation check, apply the [small sample](../small/README.md).
