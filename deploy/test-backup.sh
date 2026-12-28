#!/bin/sh
# Only the script enters this disposable container. No live DB or backup mount.
set -eu
cd "$(dirname "$0")"
docker run --rm -i --network none --entrypoint sh \
    -v "$PWD/backup.sh:/opt/openaso/backup.sh:ro" \
    -v "$PWD/backup.sh:/opt/findaso/backup.sh:ro" postgres:16-alpine -eu <<'TEST'
runner=$(command -v gosu || command -v su-exec)
mkdir /backups /tmp/bin /tmp/source
mkdir -p /keys/client
marker=/keys/client/restore-verified-at
chown postgres /tmp/source
"$runner" postgres initdb -D /tmp/source --no-sync -A trust >/dev/null
"$runner" postgres pg_ctl -D /tmp/source -l /tmp/source/log \
    -o "-F -c listen_addresses='' -k /var/run/postgresql" -w start >/dev/null
trap '"$runner" postgres pg_ctl -D /tmp/source -m immediate -w stop >/dev/null' EXIT
export PGUSER=postgres PGDATABASE=openaso
createdb openaso
body=$(printf 'FindASO' | gzip -c | base64)
empty=$(printf '' | gzip -c | base64)
psql -Xq -v ON_ERROR_STOP=1 <<SQL
CREATE ROLE openaso LOGIN;
CREATE TABLE http_attempts(id bigint PRIMARY KEY);
CREATE TABLE http_responses(attempt_id bigint REFERENCES http_attempts, body_gzip bytea, body_sha256 bytea);
CREATE TABLE search_results(run_id bigint, name text);
CREATE TABLE app_versions(id bigint);
CREATE TABLE app_observations(id bigint);
CREATE TABLE river_job(id bigint);
GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA public TO openaso;
-- The application account has no permission to read migration history.
CREATE TABLE openaso_migrations(filename text);
INSERT INTO openaso_migrations VALUES ('032_loop_efficiency.sql');
CREATE TABLE "A table's ""quoted"" name"(id bigint);
INSERT INTO http_attempts VALUES (1), (2);
INSERT INTO http_responses VALUES
    (1,decode('$body','base64'),sha256('FindASO'::bytea)),
    (2,decode('$empty','base64'),sha256(''::bytea));
INSERT INTO search_results SELECT x, repeat(x::text,42) FROM generate_series(1,9000) x;
SQL

# Inject damage into a new dump while keeping the last good file untouched.
export real_dump=$(command -v pg_dump)
export real_ctl=$(command -v pg_ctl)
export real_df=$(command -v df)
cat >/tmp/bin/df <<'DF'
#!/bin/sh
case "$mode:$2" in
    low_backup:/backups|low_tmp:/tmp) free=1024 ;;
    low_restore:/tmp)
        # After dumping, leave the 1 GiB reserve but only 128 MiB for restore.
        test -s "${part:-}" || exec "$real_df" "$@"
        free=1179648 ;;
    *) exec "$real_df" "$@" ;;
esac
printf 'Filesystem Blocks Used Available\nfake 2000000 0 %s\n' "$free"
DF
cat >/tmp/bin/pg_ctl <<'CTL'
#!/bin/sh
case "${mode:-}:$*" in
    shutdown:*" -m fast stop") exit 1 ;;
esac
exec "$real_ctl" "$@"
CTL
cat >/tmp/bin/pg_dump <<'DUMP'
#!/bin/sh
set -eu
case "$mode" in
    low_backup|low_tmp) exit 1 ;; # preflight must reject these before pg_dump
    overlap)
        mode=second sh /opt/findaso/backup.sh >/tmp/second.out 2>/tmp/second.err
        exit 1 ;;
    missing) exec "$real_dump" --exclude-table-data=public.search_results "$@" ;;
    missing_extra) exec "$real_dump" --exclude-table-data=public.openaso_migrations "$@" ;;
    concurrent) psql -Xq -v ON_ERROR_STOP=1 -c "INSERT INTO river_job VALUES (1)" ;;
esac
"$real_dump" "$@"
case "$mode" in
    cut)
        for file do :; done # the last argument is the output file
        bytes=$(wc -c <"$file")
        head -c "$((bytes*3/4))" "$file" >/tmp/cut
        pg_restore --list /tmp/cut >/dev/null
        cat /tmp/cut >"$file"
        ;;
    failed) exit 1 ;;
esac
DUMP
chmod +x /tmp/bin/pg_dump /tmp/bin/pg_ctl /tmp/bin/df
export PATH="/tmp/bin:$PATH"
script=/opt/findaso/backup.sh
legacy=$(mode=concurrent sh /opt/openaso/backup.sh)
case "$legacy" in /backups/openaso-*.dump) ;; *) exit 1 ;; esac
test -s "$legacy"
grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$' "$marker"
test "$(stat -c %a "$marker")" = 444
first_marker=$(stat -c %i "$marker")
test "$(psql -XqAtc 'SELECT count(*) FROM river_job')" = 1
sha256sum "$legacy" >/tmp/expected
psql -Xq -v ON_ERROR_STOP=1 -c 'CREATE TABLE search_receipts(id bigint);
    GRANT SELECT, INSERT ON search_receipts TO openaso'
good=$(mode=current sh "$script")
case "$good" in /backups/findaso-*.dump) ;; *) exit 1 ;; esac
test -s "$good"
test "$(stat -c %i "$marker")" != "$first_marker"
last_marker=$(stat -c %i "$marker")
sha256sum "$good" "$marker" >>/tmp/expected
assert_clean() {
    test -z "$(find /tmp -maxdepth 1 -name 'findaso-verify.*')"
    test "$(ls -A /backups | wc -l)" -eq 2
    test "$(ls -A /keys/client)" = restore-verified-at
    test "$(stat -c %i "$marker")" = "$last_marker"
    sha256sum -cs /tmp/expected
}
assert_clean
reject() {
    if mode=$1 sh "$script" >/tmp/output 2>/tmp/errors; then
        echo "unexpectedly accepted $1" >&2
        exit 1
    fi
    test ! -s /tmp/output
    grep -Fq "$2" /tmp/errors || { cat /tmp/errors >&2; exit 1; }
    assert_clean
}
reject low_backup 'insufficient space on /backups'
reject low_tmp 'insufficient space on /tmp'
reject low_restore 'insufficient space on /tmp'
reject overlap 'dump failed'
test ! -s /tmp/second.out
grep -Fq 'another backup is running' /tmp/second.err
reject cut 'restore failed'
pg_restore --list /tmp/cut >/dev/null
reject failed 'dump failed'
reject missing 'count mismatch'
reject missing_extra 'count mismatch'
reject shutdown 'verification cluster shutdown failed'
psql -Xq -v ON_ERROR_STOP=1 -c 'REVOKE INSERT ON search_receipts FROM openaso'
reject receipt_insert 'privileges'
psql -Xq -v ON_ERROR_STOP=1 -c 'GRANT INSERT, UPDATE(id) ON search_receipts TO openaso'
reject receipt_update 'privileges'
psql -Xq -v ON_ERROR_STOP=1 -c 'REVOKE UPDATE(id) ON search_receipts FROM openaso'
psql -Xq -v ON_ERROR_STOP=1 -c 'REVOKE SELECT ON river_job FROM openaso'
reject read 'privileges'
psql -Xq -v ON_ERROR_STOP=1 -c 'GRANT SELECT ON river_job TO openaso'
psql -Xq -v ON_ERROR_STOP=1 -c 'GRANT DELETE ON http_responses TO openaso'
reject permissions 'privileges'
psql -Xq -v ON_ERROR_STOP=1 -c "REVOKE DELETE ON http_responses FROM openaso;
    UPDATE http_responses SET body_sha256=sha256('wrong'::bytea) WHERE attempt_id=1"
reject hash 'body verification failed'
psql -Xq -v ON_ERROR_STOP=1 -c "UPDATE http_responses SET body_sha256=sha256('FindASO'::bytea),
    body_gzip=substring(body_gzip FOR octet_length(body_gzip)-2) WHERE attempt_id=1"
reject gzip 'body verification failed'
echo "verified backup and rejected damaged dumps, missing data and invalid grants"
TEST
