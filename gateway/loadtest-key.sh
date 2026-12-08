#!/bin/sh
# Writes /etc/nginx/loadtest-key.conf at container start (run by the nginx image's
# entrypoint from /docker-entrypoint.d/). With LOADTEST_KEY set, requests that send
# X-Loadtest-Key with exactly that value skip the gateway's auth rate limit, so one
# k6 machine can log in thousands of students. Without it, nothing is exempt.
#
# Never set LOADTEST_KEY in production: anyone with the key can bypass the login limit.
set -eu

conf=/etc/nginx/loadtest-key.conf
key="${LOADTEST_KEY:-}"

if [ -z "$key" ]; then
    printf 'map "" $loadtest_exempt {\n    default 0;\n}\n' > "$conf"
    exit 0
fi

# Checked here so a short or unsafe key cannot weaken the limit or break nginx.conf
# quoting; any other character could also let the value escape the map entry.
case "$key" in
    *[!A-Za-z0-9_-]*)
        echo "loadtest-key.sh: LOADTEST_KEY may contain only A-Z a-z 0-9 _ -" >&2
        exit 1 ;;
esac
if [ "${#key}" -lt 32 ] || [ "${#key}" -gt 100 ]; then
    echo "loadtest-key.sh: LOADTEST_KEY must be 32 to 100 characters" >&2
    exit 1
fi

printf 'map $http_x_loadtest_key $loadtest_exempt {\n    default 0;\n    "%s" 1;\n}\n' "$key" > "$conf"
echo "loadtest-key.sh: load-test key set; requests with it skip the auth rate limit" >&2
