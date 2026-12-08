#!/usr/bin/env bash
# Creates the load-test students loadtest-000@loadtest.local ... up to N-1 in one SQL
# statement, all with the password LT_PASSWORD; existing ones get that password too.
# LOCAL USE ONLY: it writes to the compose stack's core_db.
#
#   LT_PASSWORD=<test password> loadtest/create-users.sh 10000
#
# Registering 10,000 students through the API takes over 40 minutes at the gateway's
# auth limit, and bcrypt for each. Instead this registers one throwaway account through
# the API, so Core hashes the password with its own settings, copies that hash to all
# N accounts and deletes the throwaway one. The password is never printed or logged.
set -euo pipefail

cd "$(dirname "$0")/.."

n="${1:-}"
if ! [[ "$n" =~ ^[1-9][0-9]*$ ]]; then
    echo "usage: LT_PASSWORD=<password> $0 <number of students>" >&2
    exit 2
fi
: "${LT_PASSWORD:?set LT_PASSWORD, the password the k6 run will use}"
# Kept out of JSON quoting trouble; Core itself requires 8 to 72 bytes.
if [[ "$LT_PASSWORD" == *[\"\]* ]] || (( ${#LT_PASSWORD} < 8 )); then
    echo "LT_PASSWORD must be at least 8 characters, without \" or \\" >&2
    exit 2
fi
api="${API_URL:-http://localhost:8080/api/v1}"

seed="loadtest-seed-$(date +%s)-$RANDOM@loadtest.local"
status=$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
    --data-binary @- "$api/auth/register" <<JSON
{"email": "$seed", "password": "$LT_PASSWORD"}
JSON
)
if [ "$status" != 201 ]; then
    echo "registering the seed account at $api failed with HTTP $status" >&2
    exit 1
fi

# psql variables keep the values out of the SQL text; the seed is deleted in the same
# transaction. lpad would truncate numbers above 999, so pad only to 3 digits.
docker compose exec -T postgres sh -c \
    'psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d core_db -v n="$1" -v seed="$2"' -- "$n" "$seed" <<'SQL'
BEGIN;
INSERT INTO users (email, password_hash)
SELECT format('loadtest-%s@loadtest.local', lpad(i::text, greatest(3, length(i::text)), '0')),
       (SELECT password_hash FROM users WHERE email = :'seed')
FROM generate_series(0, :n - 1) AS i
ON CONFLICT (lower(email)) DO UPDATE SET password_hash = EXCLUDED.password_hash;
DELETE FROM users WHERE email = :'seed';
COMMIT;
SQL
echo "$n load-test students ready (loadtest-000 ... with LT_PASSWORD)."
