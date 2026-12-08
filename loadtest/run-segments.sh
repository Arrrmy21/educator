#!/usr/bin/env bash
# Runs the k6 student scenario split into equal parts (k6 execution segments), so a
# large run can spread over several machines; see loadtest/README.md.
#
#   loadtest/run-segments.sh <parts>          all parts on this machine, in parallel
#   loadtest/run-segments.sh <parts> <part>   only part <part> (1-based), here, in the
#                                             foreground: run one per machine
#
# Settings come from the environment and are passed to k6 by name, never on the
# command line: LT_PASSWORD (required), LOADTEST_KEY, USERS, LESSONS, LOGIN_RATE, SPEED,
# READ_WPM, MAX_READ_SECONDS, BUFFER_SECONDS, MAX_DURATION, BASE_URL. Every part must get
# the same USERS and LOGIN_RATE. Without BASE_URL, k6 joins the local compose network;
# from another machine set BASE_URL=http://<gateway host>:8080/api/v1.
set -euo pipefail

cd "$(dirname "$0")"

parts="${1:-}"
part="${2:-}"
if ! [[ "$parts" =~ ^[1-9][0-9]*$ ]] || { [ -n "$part" ] && ! [[ "$part" =~ ^[1-9][0-9]*$ && "$part" -le "$parts" ]]; }; then
    echo "usage: $0 <parts> [<part>]" >&2
    exit 2
fi
: "${LT_PASSWORD:?set LT_PASSWORD}"

image=grafana/k6:2.4.0
# Git Bash on Windows needs the Windows form of the path for the volume.
scripts="$(cd k6 && (pwd -W 2>/dev/null || pwd))"
network=()
if [ -z "${BASE_URL:-}" ]; then
    network=(--network educator_default)
fi
env=()
for name in LT_PASSWORD LOADTEST_KEY USERS LESSONS LOGIN_RATE SPEED READ_WPM MAX_READ_SECONDS BUFFER_SECONDS MAX_DURATION BASE_URL; do
    if [ -n "${!name:-}" ]; then
        env+=(-e "$name")
    fi
done

run_part() { # <part> [docker run options...]
    local i="$1"
    shift
    MSYS_NO_PATHCONV=1 docker run "$@" "${network[@]}" -v "$scripts:/scripts" "${env[@]}" \
        -e "SLICE=$i/$parts" "$image" run /scripts/student.js
}

if [ -n "$part" ]; then
    run_part "$part" --rm
    exit
fi

for i in $(seq 1 "$parts"); do
    docker rm -f "educator-k6-$i" >/dev/null 2>&1 || true
    run_part "$i" -d --name "educator-k6-$i" >/dev/null
    echo "started part $i/$parts as container educator-k6-$i"
done

failed=0
for i in $(seq 1 "$parts"); do
    code=$(docker wait "educator-k6-$i")
    echo "part $i/$parts finished with exit code $code (results: docker logs educator-k6-$i)"
    [ "$code" = 0 ] || failed=1
done
exit "$failed"
