#!/bin/sh
# Run from a trusted TIDE checkout. Fixture bytes are never mounted on the host.
set -eu
test "$#" -eq 5 || { echo "usage: qualify.sh EXECUTOR_PIN VERIFIER_PIN FIXTURE_TAR SHA256 COMMAND" >&2; exit 2; }
case "$4" in *[!a-f0-9]*|"") exit 2;; esac
test "${#4}" -eq 64
for pin in "$1" "$2"; do
    printf '%s\n' "$pin" | grep -Eq '^[a-z0-9][a-z0-9._:/-]*@sha256:[a-f0-9]{64}$' || exit 2
done
probe=$(cat "$(dirname "$0")/probe.py")
role=executor
for image in "$1" "$2"; do
    echo "Qualifying $role $image"
    # Same user-namespace requirements as hack/scripts/test-verifier-readonly.sh.
    docker run --rm -i --pull=never --network=none --read-only --user 1000:1000 \
        --cap-drop=ALL --security-opt=no-new-privileges \
        --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
        --tmpfs /tmp:rw,exec,nosuid,nodev,size=1536m --memory 3g --pids-limit 256 --cpus=2 \
        --entrypoint python "$image" -I -B -c "$probe" "$role" "$5" "$4" < "$3"
    role=verifier
done
