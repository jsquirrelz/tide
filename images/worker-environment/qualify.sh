#!/bin/sh
# Run from a trusted TIDE checkout. Fixture bytes are never mounted on the host.
set -eu
test "$#" -eq 5 || test "$#" -eq 8 || { echo "usage: qualify.sh EXECUTOR_PIN VERIFIER_PIN FIXTURE_TAR SHA256 COMMAND [EXECUTOR_SECONDS FINISH_SECONDS VERIFIER_SECONDS]" >&2; exit 2; }
case "$4" in *[!a-f0-9]*|"") exit 2;; esac
test "${#4}" -eq 64
for pin in "$1" "$2"; do
    printf '%s\n' "$pin" | grep -Eq '^[a-z0-9][a-z0-9._:/-]*@sha256:[a-f0-9]{64}$' || exit 2
done
probe=$(cat "$(dirname "$0")/probe.py")
executor=$1 verifier=$2 fixture=$3 sha=$4 command=$5
shift 5
for number in "$@"; do
    case "$number" in *[!0-9]*|"") exit 2;; esac
done
if test "$#" -eq 3; then
    test "$1" -gt 0 && test "$2" -lt "$1" && test "$3" -gt 0 || exit 2
    verify_seconds=$3
    set -- "$1" "$2"
    echo "Testing declared checks with the supplied dispatch clocks"
fi
role=executor
for image in "$executor" "$verifier"; do
    echo "Qualifying $role $image"
    # Same user-namespace requirements as hack/scripts/test-verifier-readonly.sh.
    docker run --rm -i --pull=never --network=none --read-only --user 1000:1000 \
        --cap-drop=ALL --security-opt=no-new-privileges \
        --security-opt seccomp=unconfined --security-opt apparmor=unconfined \
        --tmpfs /tmp:rw,exec,nosuid,nodev,size=1536m --memory 3g --pids-limit 256 --cpus=2 \
        --entrypoint python "$image" -I -B -c "$probe" "$role" "$command" "$sha" "$@" < "$fixture"
    if test "$#" -eq 2; then set -- "$verify_seconds" 0; fi
    role=verifier
done
