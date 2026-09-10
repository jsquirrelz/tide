# Bounded coding acceptance ($25 cap)

The large sample asks the current LangGraph runtime to build a standalone Go task-summary command under `examples/acceptance/task-summary/`, with input validation, table-driven tests and runnable examples. It does not change TIDE's provider implementation or require a Docker daemon inside the worker.

Run the offline configuration check first:

```bash
bash hack/scripts/acceptance-v1.sh --check
```

`make acceptance-v1` performs a paid run and can push a per-run branch to the repository configured in `project.yaml`. Use it only with explicit authorization for that repository and spend. It requires `ANTHROPIC_API_KEY` and `GH_PAT`; the runner provisions separate `anthropic-creds` and `tide-secrets` Secrets. The Project's cap is 2500 cents and is never bypassed by the runner. Reaching the cap is a failed acceptance run.

The runner creates a dedicated Kind cluster using the pinned node image, a private temporary kubeconfig and namespace-local workspace/signing/reporter/push resources. It builds all nine release images from the checkout by default, using the chart appVersion. `TIDE_IMAGE_SOURCE=registry` tests published images instead. The selected image source must be included when interpreting evidence.

Worker nodes must satisfy the [command isolation requirements](../../../docs/command-isolation.md). The startup check stops before model calls if namespace sandboxing is unavailable. The Kind smoke path uses the stub and does not prove the real runtime's compatibility.

A run records controller logs and resource state under `.acceptance-runs/`, then runs the historical structural acceptance verifier. That verifier checks orchestration, branch, budget and job evidence; independently inspect and execute the generated example's tests before accepting coding quality. This revised workload has not yet had a paid end-to-end run.

For a zero-model-cost installation check, use `make acceptance-v1-smoke` (verified locally through Project completion and ten successful Jobs). The script leaves its dedicated cluster available for inspection; delete that named cluster explicitly when finished. The operator's existing kubeconfig/context is never changed.
