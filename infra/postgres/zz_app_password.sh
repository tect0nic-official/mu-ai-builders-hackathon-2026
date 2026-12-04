#!/bin/sh
# Runs after the SQL migrations on first init: replace the dev placeholder app_user password.
set -e
[ -n "$APP_USER_PASSWORD" ] || exit 0
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v pw="$APP_USER_PASSWORD" <<'SQL'
ALTER ROLE app_user PASSWORD :'pw';
SQL
