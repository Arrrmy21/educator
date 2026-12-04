#!/bin/sh
# Creates each service's database if it does not exist yet. Run by the db-init service
# on every `docker compose up`, so a database added later also appears on an existing
# volume (postgres init scripts run only when the volume is first created).
# Connection settings come from PGHOST / PGUSER / PGPASSWORD; names from DATABASES.
set -eu

for db in $DATABASES; do
  # Assigned first, so a failing check stops the script (set -e) instead of looking like "missing".
  found=$(psql -v ON_ERROR_STOP=1 -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname = '$db'")
  if [ "$found" = 1 ]; then
    echo "database $db exists"
  else
    psql -v ON_ERROR_STOP=1 -d postgres -c "CREATE DATABASE \"$db\""
  fi
done
