# FindASO development rules

**English** · [Türkçe](AGENTS.tr.md)

<a id="findaso-geliştirme-kuralları"></a>

Read the architecture decisions in [README.md](README.md) and the tests in the package you will change first. FindASO is a single-user Go application running on one server with Docker Compose. Older capacity and multi-server documents provide historical context. The user's current instructions take priority.

<a id="mimari-sınırlar"></a>

## Architectural boundaries

- Keep one Go module, one executable, local PostgreSQL, pgx and River. Keep a feature's rules, queries, workers and tests in its package.
- `cmd/findaso` wires configuration and connections. `internal/search` owns search and ranking, `internal/catalog` owns apps and field history, `internal/apple` owns outbound requests and `internal/archive` owns raw records.
- Search can call catalog functions. Catalog must never call search. Write to another package's tables through that package's functions. The caller passes the same database transaction when needed.
- Keep commands and River workers thin. REST and MCP use the same operations. Avoid unnecessary generic repositories, shared helper packages, empty directories, speculative interfaces and new services. Define any required interface in the consuming package.
- Keep changes small and end to end. Preserve user changes. If architecture changes, update the decision in the README with the reason, benefit and cost.

<a id="veri-güvenliği"></a>

## Data safety

- Store original response bodies before parsing. Commit the raw record and processing job together in PostgreSQL. Never hold a transaction open across a network wait.
- Repeating a job cannot duplicate rankings or field changes. Preserve genuine new attempts and observations, including repeated values. Keep archive replay separate from external calls.
- Search, Lookup and retries share the rate limit. Preserve country, language and source context. Absence from results does not imply removal from the store.
- Never purge stored history during routine cleanup. Keep production data out of tests. Keep credentials out of the repository, fixtures and logs. Treat external content as untrusted.

<a id="her-teslimat-için-kod--test--review--deploy"></a>

## Every delivery follows Code → Test → Review → Deploy

<a id="1-kod"></a>

### 1. Code

Identify expected behavior and data loss risks. Implement the smallest working change. Add a versioned migration for schema changes. Maintain compatibility with the previous executable and queued jobs. Keep destructive migrations out of routine releases.

### 2. Test

Run `docker compose -f compose.test.yaml run --rm test` locally. It uses temporary PostgreSQL and combines the Go checks below.

- Once the Go app exists, check formatting with gofmt, then run `go build ./...`, `go vet ./...`, `go test ./...` and the [race detector](https://go.dev/doc/articles/race_detector) with `go test -race ./...` on supported systems. Report any skipped check and why.
- Use local HTTP servers and fixed responses. Default tests must never consume real Apple quota or paid services.
- Verify SQL, migrations and River behavior against isolated, disposable PostgreSQL. Cover a fresh install and an upgrade from a supported previous schema.
- For relevant changes, cover empty and malformed responses, 429, timeouts, late responses, job repetition, interruption after persistence, A → B → A changes and local archive replay.
- If a test fails, return to code. Add a regression test for each new bug.

### 3. Review

Review separately from testing. When possible, give an independent AI session that did not write the change only the diff and acceptance criteria. Otherwise make a fresh review pass and identify it as self-review.

Review changed files for data loss, idempotency, concurrency, incorrect SQL, missing indexes, permissions, secret disclosure, shared quota and rollback. Include location, impact and severity for each finding. Never deploy with unresolved critical or high risks. Repeat tests and review after fixes.

### 4. Deploy

- Deploy the tested and reviewed version when a target and authorization exist. Record the release ID and file digest. If there is no target, describe a local build accurately.
- Before release, check the latest restorable backup, WAL archive, disk space and previous version. Set up and verify backups on first installation. Preserve user data during upgrades. Production requires off-host backups independently of local development.
- [Stop accepting new work](https://riverqueue.com/docs/graceful-shutdown) and wait for running jobs to finish safely. Locally run `docker compose up -d --build --wait` to start the one-shot migration and application. Preserve persistent volumes.
- Verify the running version, database connectivity, scheduler, local processing check and recent job states. Stop new work on unexpected errors. Check schema and pending job compatibility before rollback. Pause queues containing jobs the old release cannot understand and preserve their records. Never rewind the database during a routine rollback.

Report all four stages separately at the end of each delivery. Include behavior changes, tests run, review results and the deployed version or reason deployment did not happen. Never report an unexecuted check as passing.
