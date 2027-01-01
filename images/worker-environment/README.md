# Project-defined environments for Stage work

The Project owner defines the operating system requirements, compiler and
dependency versions, wrappers and offline acceptance fixture. TIDE uses the
same reviewed tool payload for the executor, Task check and Stage outcome
check. A tool payload is executable code. Review the payload and both final
images before authorizing them. Keep the worker entrypoint, Python packages,
Git and sandbox under operator control.

## Build and qualify

1. Provide a compatible, digest-pinned tool image containing a self-contained
   `/opt/tide/environment/` tree. Put entrypoints in `bin/`. Use wrappers for
   private environment variables. The command sandbox prepends this fixed
   directory to PATH when present. It retains the private temporary directory,
   empty proc mount and restricted environment. Provide no secrets, privileged
   helpers or links outside the payload.
2. From a trusted TIDE checkout, build each role from its approved base. The
   Dockerfile copies only the tool prefix and the trusted sandbox module.
   Pin every input by digest. An operator can use the same final worker image
   for both roles when it supports both entrypoints.

       docker build --network=none -f images/worker-environment/Dockerfile \
         --build-arg TIDE_WORKER="$BASE_PIN" --build-arg TOOL_IMAGE="$TOOL_PIN" \
         -t "$CANDIDATE" .

3. Resolve the final digests, load them into the qualification runtime and
   run a disposable, self-contained project fixture. Pass a tar archive with
   files at its root, its SHA-256 and the exact command. Keep the fixture
   outside the TIDE checkout. Each role receives a fresh copy with no network,
   no model calls, no running Project and no credentials. The executor uses
   its command tool. The independent gate runs in a separate staged copy.
   By default each probe starts a 600-second test dispatch clock. The normal 120-second
   executor command ceiling and the verifier's model time reserve apply.
   Project budgets and runtime policy stay unchanged.

       images/worker-environment/qualify.sh "$EXECUTOR_PIN" "$VERIFIER_PIN" \
         "$PROBE_TAR" "$PROBE_SHA256" "$PROBE_COMMAND"

   For a command declared by the Task plan, append the existing executor
   wall clock, finish reserve and independent verifier wall clock in seconds.
   This exercises the executor's first declared gate and the verifier's
   out-of-band check in independent staged copies. The worker computes its
   usual time reserves. Supply the effective dispatch settings, including
   any Task overrides. This mode only proves the declared path. Model-chosen
   commands remain subject to the 120-second ceiling.

       images/worker-environment/qualify.sh "$EXECUTOR_PIN" "$VERIFIER_PIN" \
         "$PROBE_TAR" "$PROBE_SHA256" "$PROBE_COMMAND" \
         "$EXECUTOR_SECONDS" "$FINISH_SECONDS" "$VERIFIER_SECONDS"

   Require success from both roles. Retain the input and output digests and
   the qualification log privately. A qualification pass cannot satisfy a
   Task check or Stage acceptance criterion.

## Select an approved pair

The operator sets the Helm value `workerEnvironments` (manager environment
variable `TIDE_WORKER_ENVIRONMENTS`) to one space-separated pair per line.
Use immutable registry references throughout. The pair order is executor,
then independent verifier. Deploy this configuration to every manager replica
before creating the Project.

    workerEnvironments: |
      registry.example/author@sha256:<executor-digest> registry.example/check@sha256:<verifier-digest>

The Project owner selects that exact pair on a **new** Stage Project.

    metadata:
      annotations:
        tideproject.k8s/verification-image: registry.example/check@sha256:<verifier-digest>
    spec:
      subagent:
        image: registry.example/author@sha256:<executor-digest>

Remove conflicting per-level or Task image overrides. An unregistered pair
or conflicting override holds work. Other Projects keep their existing
selection when the annotation is absent. Existing provider, model, caps,
accounting, permissions and review controls remain in force. The selected
image is recorded in each role's immutable input. Keep the images and
registration available for historical work and verification. To upgrade,
register a new pair and select it on the next Project.
