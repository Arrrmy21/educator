#!/usr/bin/env bash
# Deletes every user's lesson progress, for repeatable load-test runs. LOCAL USE ONLY:
# it empties tables in the compose stack's databases.
#
# Clears user_progress (core_db) and lesson_completions (content_db), Content's copy of
# the lesson.completed events. Users, courses and enrollments stay. Run it between load
# tests, not during one: completions still in Core's outbox would refill
# lesson_completions afterwards.
#
# psql runs inside the postgres container with that container's own credentials, so
# this script never reads .env.
set -euo pipefail

cd "$(dirname "$0")/.."

run_sql() {
  docker compose exec -T postgres sh -c 'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$1" -c "$2"' -- "$1" "$2"
}

run_sql core_db 'TRUNCATE user_progress'
run_sql content_db 'TRUNCATE lesson_completions'
echo "Progress of all users deleted."
