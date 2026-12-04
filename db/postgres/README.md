# Postgres migrations

- Files: `NNNN_name.sql` (zero-padded, sequential, never edit an applied file; add a new one).
- Dev: compose mounts this dir into `/docker-entrypoint-initdb.d` (runs once on empty volume; `docker compose down -v` to re-init).
- Tables with user/tenant data MUST `ENABLE` + `FORCE ROW LEVEL SECURITY` with policies on `current_app_user()`.
- App connects as `app_user` (non-owner, NOBYPASSRLS) and runs `SET LOCAL app.user_id = '<uuid>'` per transaction.
- Change the `app_user` password (`change_me`) outside local dev.
- Note: `users` RLS is self-only, so signup/login lookups by email need a SECURITY DEFINER function or a dedicated policy added in a later migration.
