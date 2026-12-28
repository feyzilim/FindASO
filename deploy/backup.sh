#!/bin/sh
# Runs in the postgres:16-alpine container. Only a freshly made dump is restored.
set -eu -o pipefail
umask 077

fail() { echo "findaso backup: $1" >&2; exit 1; }
# Lock the local socket directory for this container. No stale lockfile survives.
exec 9</var/run/postgresql
flock -n 9 || fail 'another backup is running'
runner=$(command -v gosu || command -v su-exec)
as_postgres() { "$runner" postgres "$@"; }
work=
stage=
stamp=
stop_cluster() {
    # A successful verification always requires an acknowledged shutdown.
    # On errors, initdb may have failed before the server was ever started.
    if [ "$1" = fast ] || [ -s "$work/data/postmaster.pid" ]; then
        as_postgres pg_ctl -D "$work/data" -w -m "$1" stop >/dev/null || return 1
    fi
    as_postgres rm -rf "$work" || return 1
    work=
}
cleanup() {
    status=$?
    trap - EXIT
    trap '' HUP INT TERM
    if [ -n "$work" ]; then stop_cluster immediate || status=1; fi
    if [ -n "$stamp" ]; then rm -f "$stamp" || status=1; fi
    if [ -n "$stage" ]; then
        rm -f "$stage/backup.part" || status=1
        rmdir "$stage" || status=1
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

unset PGHOSTADDR PGSERVICE PGDATA PGOPTIONS
export PGUSER=postgres PGDATABASE=openaso PGHOST=/var/run/postgresql PGPORT=5432
check_space() {
    # KiB. Keep 1 GiB free on both filesystems.
    free=$(df -Pk "$1" | awk 'NR==2 {print $4}')
    test "$free" -ge "$(($2 + 1048576))" || fail "insufficient space on $1"
}
size=$(psql -XqAt -v ON_ERROR_STOP=1 -c 'SELECT (pg_database_size(current_database()) + 1023) / 1024')
# Allow another 50% plus 256 MiB for WAL, index builds and cluster startup.
restore_size=$((size + size / 2 + 262144))
check_space /backups "$size"
check_space /tmp "$restore_size"
stage=$(mktemp -d /backups/.findaso-part.XXXXXX)
export part="$stage/backup.part"
# Include newly introduced tables and tables the app cannot read. Quote names
# for SQL and encode the output name as JSON so even newlines are unambiguous.
counts=$(cat <<'SQL'
SELECT format('SELECT %L, count(*) FROM ONLY %I.%I',
              to_json(tablename::text)::text, schemaname, tablename)
FROM pg_catalog.pg_tables WHERE schemaname='public'
ORDER BY tablename COLLATE "C" \gexec
SQL
)
# Keep one read-only snapshot open until pg_dump and the reference counts finish.
# A background worker can commit new rows without invalidating the comparison.
expected=$(psql -XqAt -v ON_ERROR_STOP=1 <<SQL
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SELECT pg_export_snapshot() AS snap \gset
\setenv FINDASO_SNAPSHOT :snap
\! pg_dump --snapshot="\$FINDASO_SNAPSHOT" -Fc -f "\$part"
\if :SHELL_ERROR
\quit
\endif
$counts
COMMIT;
SQL
)
test -n "$expected" || fail 'dump failed'

# The staging dump and verification cluster may share the same underlying disk.
check_space /tmp "$restore_size"
work=$(as_postgres mktemp -d /tmp/findaso-verify.XXXXXX)
export PGHOST="$work" PGPORT=55432
as_postgres initdb -D "$work/data" --no-sync -A trust >/dev/null
as_postgres pg_ctl -D "$work/data" -l "$work/server.log" -w \
    -o "-F -c listen_addresses='' -k $work -p $PGPORT -c shared_buffers=16MB" start >/dev/null
sql() { as_postgres psql -XqAt -v ON_ERROR_STOP=1 "$@"; }
# pg_dump preserves ACLs, but cluster roles must exist before restoring them.
sql -d postgres -c 'CREATE ROLE openaso LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE' \
    -c 'CREATE DATABASE openaso'
# Keep COPY errors (which may contain row data) out of the caller's logs.
as_postgres pg_restore --exit-on-error -d openaso <"$part" 2>/dev/null || fail 'restore failed'
actual=$(sql <<SQL
$counts
SQL
)
test "$actual" = "$expected" || fail 'count mismatch'
allowed=$(sql -U openaso -c "
    SELECT has_table_privilege('public.river_job','SELECT')
       AND bool_and(has_table_privilege(t,'SELECT')
                AND has_table_privilege(t,'INSERT')
                AND NOT has_any_column_privilege(t,'UPDATE')
                AND NOT has_table_privilege(t,'DELETE,TRUNCATE'))
    FROM unnest(ARRAY['public.http_attempts','public.http_responses','public.search_results',
                      'public.app_versions','public.app_observations','public.search_receipts']) AS archive(t)
    WHERE t <> 'public.search_receipts' OR to_regclass(t) IS NOT NULL")
test "$allowed" = t || fail 'unexpected archive privileges'

# Stream one response at a time. Only base64 data goes to the fixed command's
# stdin. Check gzip's exit code as well as the digest of the original bytes.
sql -U openaso -c "COPY (SELECT encode(body_sha256,'hex'),
    replace(encode(body_gzip,'base64'),chr(10),'') FROM public.http_responses) TO STDOUT" |
    as_postgres awk -v digest="$work/digest" '
        # Some awk versions ignore a failed child on close(). A short gzip
        # trailer can leave all original body bytes on stdout despite failure.
        BEGIN { cmd = "sh -o pipefail -c \"base64 -d | gzip -dc | sha256sum && echo ok\" >" digest }
        NF != 2 { exit 1 }
        {
            print $2 | cmd
            if (close(cmd) != 0 || (getline result < digest) != 1) exit 1
            if ((getline status < digest) != 1 || status != "ok") exit 1
            close(digest)
            if ("x" substr(result,1,64) != "x" $1) exit 1
        }
    ' || fail 'body verification failed'

# Publish atomically on the backup filesystem. A name collision must never
# replace a previous verified backup. The exit trap removes our staging link.
stop_cluster fast || fail 'verification cluster shutdown failed'
marker=/keys/client/restore-verified-at
stamp=$(mktemp "$marker.XXXXXX")
date -u +%Y-%m-%dT%H:%M:%SZ >"$stamp"
chmod 0444 "$stamp"
# Preserve the filename pattern used by existing scheduled copy jobs.
prefix=findaso
if [ "$0" = /opt/openaso/backup.sh ]; then prefix=openaso; fi
dest="/backups/$prefix-$(date -u +%Y%m%dT%H%M%S)-${stage##*.}.dump"
ln -T "$part" "$dest"
# The read-only client volume gets only a UTC timestamp, never a backup path.
# Never report a new success before the verified archive is published.
mv -fT "$stamp" "$marker"
stamp=
printf '%s\n' "$dest"
