#!/bin/sh
set -eu
pg_isready -h 127.0.0.1 -U postgres -d openaso
# Report the free space on PostgreSQL's volume without exposing it to the app.
free=$(df -Pk "$PGDATA" | awk 'NR==2 {print $4}')
test -n "$free"
printf '%s\n' "$free" > /keys/client/free-kib.tmp
mv /keys/client/free-kib.tmp /keys/client/free-kib
