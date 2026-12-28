#!/bin/sh
set -eu
# Each consumer gets only its own read-only credential volume.
for name in admin client; do
    key=/keys/$name/password
    if [ ! -s "$key" ]; then
        if [ -s "$PGDATA/PG_VERSION" ]; then
            echo "Missing $name credentials for existing database, refusing to rotate." >&2
            exit 1
        fi
        umask 077
        head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$key.tmp"
        test "$(wc -c < "$key.tmp")" -eq 64
        chmod 0444 "$key.tmp"
        mv "$key.tmp" "$key"
    fi
done
exec docker-entrypoint.sh postgres
