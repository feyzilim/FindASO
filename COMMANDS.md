# FindASO commands and tests

**English** · [Türkçe](KOMUTLAR.md)

Copy individual blocks as needed. Start with service checks and local reads. Searches and watches can make external requests. Tracking commands persist changes.

## Example IDs

The examples use `notizen` in Austria with `de-DE`. Substitute the IDs returned by your own installation.

| Field | Example | Identifies |
|---|---:|---|
| `watch_id` | 4 | Keyword definition and tracking history |
| `run_id` | 3 | One Search observation |
| `track_id` | 1110145109 | Apple's Notes app |
| `lookup_run_id` | 1 | Lookup group |
| `attempt_id` | 3 and 6 | Raw Search and Lookup HTTP responses respectively |

## Options

- `--country` selects a storefront. Omit `--locale` for its default. For `search` and `track` you may use the legacy `--lang` instead. Never supply both.
- `search` returns every result on completion. `track` normally returns job IDs. Read all ranks with `results RUN_ID`. A discovery round accepts a count or `--unlimited`. Ads reports accept 1–5,000 rows per page.
- `--wait` allows up to 2 minutes. The defaults are 45 seconds for `search` and `lookup` and zero for `track`. Jobs can continue after timeout. Search does not wait for details.
- Only `track` supports `--every`. Use whole seconds between 24 and 8,760 hours, for example `48h`. Longer provider freshness periods take precedence.
- Search and Lookup share 20 requests per minute. Valid responses are reused for at least 24 hours. Archiving and ranking continue with `--lookup` off.
- `requested_lookup` describes this request. `auto_lookup` describes the shared observation or, in `list`, the saved watch setting. States include `queued` (waiting), `processing` (archived and being processed), `done` (success), `invalid` (parse failed) and `failed` (unsuccessful).

## Startup and status

### 1. Enter the project directory

Open Terminal and replace the example path with your project folder. Use the same terminal tab for the remaining commands.

```bash
cd /path/to/findaso
```

### 2. Check services

Expect `healthy` for `app` and `db`. The single-run `migrate` service normally shows `Exited (0)`. Skip the rebuild if the current version is already up.

```bash
docker compose ps -a
```

### 3. Install or rebuild and start

Run when needed. This prepares PostgreSQL, applies migrations and starts the scheduler and workers. Due watches may send requests.

```bash
docker compose up -d --build --wait
```

Open [127.0.0.1:8080](http://127.0.0.1:8080) or [localhost:8080](http://localhost:8080). If busy, run `export FINDASO_PORT=8081` in the same shell, repeat startup and open [127.0.0.1:8081](http://127.0.0.1:8081).

The dashboard and [HTTP API](API.md) have no login. Keep access local. Read the dashboard summary with

```bash
curl -sS "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/dashboard"
```

### 4. List commands

See the commands and syntax for this build. `--help` and `-h` also work.

```bash
docker compose exec -T app /findaso help
```

### 5. Check database connectivity

Verifies the connection and shared rate record. `health` is silent on success. The shell prints `OK` only on success.

```bash
docker compose exec -T app /findaso health && echo OK
```

### 6. Check jobs and throughput

`queued` counts waiting searches and `processing` counts archived searches being processed. The `lookup` section counts detail groups. Check `apple_wait_seconds` for the shared delay and `http_429_24h` for throttling over 24 hours.

```bash
docker compose exec -T app /findaso status
```

`build_id` identifies the source, `schema_version` the applied schema and `restore_verified_at` the last successful local restore check. If missing, inspect `restore_verification`.

Read first matches for tracked apps and new matches per 100 requests over 24 hours.

```bash
curl -sS "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/dashboard/first-seen?limit=10&sort=-received_at"
```

### 7. List storefronts and languages

Reads the local list without calling Apple.

```bash
docker compose exec -T app /findaso locales
```

### 8. Inspect a storefront

`AT` defaults to `de-DE` and supports `en-GB`. Substitute `TR` or `US` to inspect another country.

```bash
docker compose exec -T app /findaso locales AT
```

## Start with local records

### 9. List searches and watches

Includes one-off searches. `active` reports schedule status, `auto_lookup` automatic details and `last_run_id` the latest run.

```bash
docker compose exec -T app /findaso list
```

### 10. Inspect watch history

Read the last 20 runs of watch 4 with HTTP attempts. The count is optional and accepts 1–1,000.

```bash
docker compose exec -T app /findaso history 4 20
```

### 11. Read a saved search

Show every rank for run 3. The example recorded four.

```bash
docker compose exec -T app /findaso results 3
```

### 12. Count saved ranks

Count apps in the full local result.

```bash
docker compose exec -T app /findaso results 3 | jq '.results | length'
```

### 13. Find an app's ranks

List recent appearances by Apple app ID. Languages have separate rows even in one country. The default count is 20, range 1–1,000.

```bash
docker compose exec -T app /findaso ranks 1110145109 20
```

### 14. Inspect a Lookup group

Group 1 includes `state`, `attempts` and `apps[].returned`. An omitted ID does not prove removal from the store.

```bash
docker compose exec -T app /findaso lookup-results 1
```

### 15. Read stored app details

`app` returns the latest verified Lookup or labeled Search data when available. It never triggers a request.

```bash
docker compose exec -T app /findaso app 1110145109 --country AT --locale de-DE
```

### 16. Compare the English listing

Keep Austria and change only the locale.

```bash
docker compose exec -T app /findaso app 1110145109 --country AT --locale en-GB
```

### 17. Inspect all field changes

Compare Lookup observations for one market. The first is the baseline. `observations: 1` with `changes: []` is expected.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE
```

### 18. Inspect price history

`before` and `after` are the old and new values. `previous_at` and `observed_at` bound the observation interval.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE --field price
```

### 19. Inspect version history

Replace `version` with `trackName`, `description`, `releaseNotes` or `averageUserRating` or `userRatingCount`. Nested fields accept JSON Pointer syntax.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE --field version
```

### 20. Compare Search observations

`--watch 4` restricts comparisons to that keyword's Search series. The default series is Lookup.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE --watch 4 --field trackName
```

### 21. View a raw Search response

`raw` takes an HTTP attempt ID. Use the Search `attempt_id`, here 3. Output can be large.

```bash
docker compose exec -T app /findaso raw 3
```

### 22. Save raw Lookup data

Here 6 is the Lookup `attempt_id`. This creates a unique temporary file on the host Mac and prints its path.

```bash
dosya=$(mktemp /tmp/findaso-lookup-6.XXXXXX) && docker compose exec -T app /findaso raw 6 > "$dosya" && echo "$dosya"
```

## Replay archived responses

### 23. Verify or complete local Search processing

Checks saved ranks and completes missing local processing. No new Apple requests or automatic Lookup jobs are scheduled.

```bash
docker compose exec -T app /findaso replay 3
```

### 24. Verify or complete local Lookup processing

Reprocess group 1 from its stored body without contacting Apple.

```bash
docker compose exec -T app /findaso lookup-replay 1
```

## Search and optional Lookup

### 25. Run a one-off search

Reuse valid data or request 200 results from Apple and return every received rank. Automatic Lookup defaults to off.

```bash
docker compose exec -T app /findaso search --term "notizen" --country AT --locale de-DE
```

### 26. Include app details

`--lookup` schedules missing details for all results and shares valid and pending work. This choice leaves saved watch settings unchanged.

```bash
docker compose exec -T app /findaso search --term "notizen" --country AT --locale de-DE --lookup
```

### 27. Try another language

Use English in the same country. Results may be identical.

```bash
docker compose exec -T app /findaso search --term "notizen" --country AT --locale en-GB
```

### 28. Submit a Turkish search without waiting

`--wait 0` returns IDs immediately. Read `results` with the returned `run_id`. Use `--locale tr` for Turkish in Türkiye.

```bash
docker compose exec -T app /findaso search --term "fatura takip" --country TR --locale tr --wait 0
```

### 29. Add Lookup to an earlier search

Inspect all results of run 3 without searching again. Missing or expired details can trigger requests. Pass returned `lookup_run_id` values to `lookup-results`.

```bash
docker compose exec -T app /findaso lookup-search 3
```

### 30. Fetch app details

`lookup` reuses valid data or starts a request and waits 45 seconds by default. For local reads use `app`.

```bash
docker compose exec -T app /findaso lookup 1110145109 --country AT --locale de-DE
```

### 31. Request details asynchronously

Use the immediately returned `lookup_run_id` with `lookup-results`.

```bash
docker compose exec -T app /findaso lookup 1110145109 --country AT --locale de-DE --wait 0
```

## Scheduled tracking

Choose **Keyword tracking → Track keyword** in the dashboard for recurring observations. You can view all saved results for one-off and recurring searches.

### 32. Start daily keyword tracking

Repeat every 24 hours with Lookup off. This example uses `watch_id=4`. Check your output before changing it.

```bash
docker compose exec -T app /findaso track --term "notizen" --country AT --locale de-DE --every 24h
```

### 33. Enable automatic Lookup

Collect details for existing results and future runs on this watch. `refresh` respects the saved option.

```bash
docker compose exec -T app /findaso track --term "notizen" --country AT --locale de-DE --every 24h --lookup
```

### 34. Turn off automatic Lookup

Keyword tracking and previously requested jobs continue. Future runs stop scheduling details. Running `track` without `--lookup` has the same effect.

```bash
docker compose exec -T app /findaso track --term "notizen" --country AT --locale de-DE --every 24h --lookup=false
```

### 35. Request a refresh

For watch 4 return the current run or schedule a new one if expired. Refresh respects the cache.

```bash
docker compose exec -T app /findaso refresh 4
```

### 36. Pause keyword tracking

Requires an existing schedule created with `track`. Preserves history and stops future automatic runs.

```bash
docker compose exec -T app /findaso pause 4
```

### 37. Resume keyword tracking

Restores the interval and Lookup preference. Overdue watches can run immediately. Use `pause 4` again after testing if needed.

```bash
docker compose exec -T app /findaso resume 4
```

#### Remove a schedule

Choose **Keyword tracking → Stop tracking** for an active or paused schedule. With the [local API](API.md#search-and-keyword-tracking), check `list` and replace 4 with your `watch_id`.

```bash
curl -sS -X DELETE "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/watches/4" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' -d '{}'
```

This removes future scheduled searches and associated automatic Lookup. The definition, history and requested jobs remain. Recreate with `track`. Removing an absent schedule returns 404.

### 38. Start or resume independent app tracking

Check daily even when the app has no keyword rank. This schedule is independent of `track --lookup`.

```bash
docker compose exec -T app /findaso lookup-track 1110145109 --country AT --locale de-DE
```

### 39. Pause independent app tracking

Pause the schedule for that ID, country and language. Resume with `lookup-track`. Keyword watches with Lookup can still request details.

```bash
docker compose exec -T app /findaso lookup-pause 1110145109 --country AT --locale de-DE
```

## Docker, backups and automated tests

### 40. Inspect application logs

Read 50 lines or replace `--tail 50` with `-f` to follow. Ctrl+C stops following only.

```bash
docker compose logs --tail 50 app
```

### 41. Create a local backup

Restores to temporary PostgreSQL and checks table names, row counts, archive grants and all HTTP bodies. On success it prints a new path under `backups/` and preserves previous files. Backups stay on this machine. Reserve database size plus 1 GiB on `/backups` and 150% of database size plus 1.25 GiB on `/tmp`. One backup can run per container at a time.

```bash
docker compose exec -T db sh /opt/findaso/backup.sh
```

### 42. Run automated tests

Run formatting, build, vet, normal and race checks with temporary PostgreSQL and no live Apple traffic.

```bash
docker compose -f compose.test.yaml run --rm test
```

### 43. Test throttling in real time

A fake provider exercises rate limits and 429 delays in about a minute.

```bash
docker compose -f compose.test.yaml run --rm -e FINDASO_TEST_REAL_WAIT=1 test go test -race -count=1 -v -run 'TestRiverTwentyPerMinute|TestRiverResumesAfterRealCooldown|TestConcurrentWorkersShare' ./internal/search
```

### 44. Stop only the test environment

`compose.test.yaml` selects the separate test project. Main services stay up.

```bash
docker compose -f compose.test.yaml down
```

### 45. Restart application workers

Restart the app and scheduler while PostgreSQL keeps running.

```bash
docker compose restart app
```

### 46. Stop temporarily

Stops the app and database. Schedules wait for restart. Volumes persist.

```bash
docker compose stop
```

### 47. Restart stopped services

Uses existing images. Compose automatically invokes `run`. Avoid a second worker process.

```bash
docker compose up -d --wait
```

### 48. Apply migrations during maintenance

Normal startup runs `migrate` automatically. Only start the privileged migration service separately for maintenance, after backing up and stopping workers.

```bash
docker compose run --rm migrate
```

## Pending jobs, cancellation and manual retries

Choose `kind` and `run_id` together. Replace 12 and 27 below with your own run IDs. Commands do not use `river_job_id`.

### 49. List pending jobs

Includes Search, Lookup and running jobs. Empty queues return `[]`. Cancel only rows with `cancellable=true`.

```bash
docker compose exec -T app /findaso jobs
```

### 50. Show Search jobs

Inspect the term, country, locale and automatic Lookup preference.

```bash
docker compose exec -T app /findaso jobs --kind search
```

### 51. Show Lookup jobs

`track_ids` lists all IDs in the group. Use `--offset 20` for the next page.

```bash
docker compose exec -T app /findaso jobs --kind lookup --limit 20 --offset 0
```

### 52. Cancel a queued search

Cancel this run only. Future keyword tracking continues.

```bash
docker compose exec -T app /findaso cancel search 12
```

### 53. Cancel a queued Lookup group

Affects every app in the shared group. Independent schedules remain active.

```bash
docker compose exec -T app /findaso cancel lookup 27
```

### 54. Show cancellations

Inspect cancellation time and earlier attempts.

```bash
docker compose exec -T app /findaso jobs --state cancelled
```

### 55. List failed jobs

Includes malformed responses, error text and `retried_by` when present. For jobs waiting on automatic retry use `jobs`.

```bash
docker compose exec -T app /findaso jobs --state failed
```

### 56. Retry a failed search

A network or parsing failure can create another run. Interrupted processing with a complete archived body resumes locally. The previous Lookup preference applies.

```bash
docker compose exec -T app /findaso retry search 12
```

### 57. Retry failed Lookup

Retries apps without a newer replacement request under the shared quota and 429 delay.

```bash
docker compose exec -T app /findaso retry lookup 27
```

### 58. Inspect the last 20 runs

Includes successes. Follow `retry_of` on a new run and `retried_by` on its predecessor. If the retry fails use its new ID.

```bash
docker compose exec -T app /findaso jobs --state all --limit 20
```

## Tracked apps

Replace `track_id` in these five local examples with your numeric Apple app IDs. These commands use no Apple quota.

### 59. Add an app

Works before any appearance in search results. Repeating reactivates an inactive record.

```bash
docker compose exec -T app /findaso apps add 1110145109
```

### 60. Add multiple apps

Use comma-separated IDs. Duplicates count once. An invalid ID leaves the list unchanged.

```bash
docker compose exec -T app /findaso apps add 1110145109,389801252
```

### 61. List tracked apps

See active IDs, creation and last status-change dates. `name` appears when known locally.

```bash
docker compose exec -T app /findaso apps list
```

### 62. Find an app's keywords

Returns the latest successful run for each term, country and locale where the tracked app has ever appeared. `position=null` means it was absent from the latest `result_count` results. For its previous appearance see `last_seen_position` and `last_seen_at`. An unseen tracked app returns an empty list. Use `apps add` for unlisted IDs. This never starts searches.

```bash
docker compose exec -T app /findaso apps rankings 1110145109
```

### 63. Remove an app from tracking

Deactivates the record while preserving the archive and keyword history. Separate `track` and `lookup-track` schedules continue.

```bash
docker compose exec -T app /findaso apps remove 1110145109
```

## Apple Ads popularity reports

Inspect or replay saved reports in **Job queue → Apple Ads**. Run new requests on the host with Ads access configured.

### 64. Preview a monthly query locally

Choose a completed month with `--month`. This example previews November 2026 in the US without contacting Apple.

```bash
docker compose exec -T app /findaso ads preview --country US --month 2026-11 --limit 5
```

### 65. Check Ads access on the host

List local profiles, then read account permissions from Apple. Add `--ads-profile "Profile name"` to the second command if needed. See [setup and permissions](README.md#monthly-apple-ads-popularity).

```bash
asc ads auth status --output json
```

```bash
asc ads auth discover --output json
```

### 66. Choose an ad account

Enter the numeric `adAccountId` of an authorized v1 account in Terminal. With multiple profiles, first run `export ASC_ADS_PROFILE="Profile name"`.

```bash
printf 'Apple Ads adAccountId > '
read -r ASC_ADS_AD_ACCOUNT_ID
export ASC_ADS_AD_ACCOUNT_ID
```

### 67. Request five rows

Run on the host. The helper passes the token from `asc` directly to Docker. Keep it out of the clipboard and terminal output.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --limit 5
```

### 68. Filter by category or term

Each request fetches one page of up to 5,000 rows. Advance with `--offset`. An empty result cannot establish that nobody searched for a term.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --genre PRODUCTIVITY_UTILITIES --limit 20 --offset 0
```

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --term "pdf scanner"
```

### 69. Read the last 20 reports and quota

Quota reflects the response time. `null` means the header was unavailable. `ads_run_id` identifies the report and `attempt_id` the HTTP archive.

```bash
docker compose exec -T app /findaso ads list
```

### 70. Read or verify an archived report

Replace 1 with your `ads_run_id`. Both commands work locally. Use `raw ATTEMPT_ID` for the original response.

```bash
docker compose exec -T app /findaso ads results 1
```

```bash
docker compose exec -T app /findaso ads replay 1
```

### 71. Select a FindASO profile

This block selects an account only if the profile has exactly one v1 account. For multiple accounts use step 66. It prints no private key or token.

```bash
export ASC_ADS_PROFILE=FindASO
ASC_ADS_AD_ACCOUNT_ID=$(asc ads auth discover --ads-profile "$ASC_ADS_PROFILE" --output json | jq -er 'if (.accounts | length) == 1 then .accounts[0].ad_account_id else error("Select an ad account") end')
export ASC_ADS_AD_ACCOUNT_ID
```

### 72. Fetch every page for a country and month

After selecting a profile and account, use this helper with `jq` installed. It detects completion from a total or empty response and creates no ads.

```bash
bash deploy/ads-sync.sh BR 2026-11
```

To inspect pages individually, adjust month and country below. On December 22, 2026 the US and Türkiye returned 5,000 rows on page one and 2,500 and 1,952 respectively on page two. Other markets or months can differ. Each page is saved separately. `jq` shortens terminal output only.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --limit 5000 | jq 'del(.rows)'
```

Continue after a full page. Apple omitted the total in these observations. `total_count=null` means unknown.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --limit 5000 --offset 5000 | jq 'del(.rows)'
```

Monthly reports cover approximately the top 500 terms per category. Use per-keyword requests for terms outside that set.

### Save an Apple Ads session in the dashboard

1. Sign in to your own account at [Apple Ads](https://app-ads.apple.com). In the browser's Network tab, copy the `Cookie` request header value from a request to that host.
2. In **Settings → General → Apple Ads session**, enter the Apple app ID and the value, then choose **Save session**. The first-run guide also offers this step.
3. With eligible keywords and no active provider delay, the first batch runs within a minute. Look for the last successful query time. Without eligible terms the session remains untested.

Popularity work begins independently of search results and continues when discovery stops. Temporary failures set the next check five minutes ahead unless Apple requires longer. Automatic keyword and session checks skip Venezuela (VE) and Yemen (YE) after repeated invalid-storefront responses. Manual requests remain available.

An expired session shows a red state and reason, a warning on other pages and a marker beside **Settings**. Open the last request under **Job queue → Apple Ads**. Replace the cookie in Settings. Deleting the session stops background requests and preserves scores. Check status with

```bash
curl -sS "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/ads/session"
```

### Retrieve popularity for tracked terms

The following one-off method reads the Apple Ads web console's keyword table without storing the session. This undocumented endpoint requires your own web session. An official access token alone will not work. See [Decision 005](README.md#monthly-apple-ads-popularity).

1. Set the App Store ID of an app owned by the ad account. The ID supplies request context. The scores apply to the market.

```bash
export ASC_ADS_APP_ID=1234567890
```

2. Sign in at [Apple Ads](https://app-ads.apple.com) and copy the `Cookie` request header value from a request to that host in the Network tab. Keep it out of files, command lines and chat.
3. Request tracked terms in a country that have not been checked in seven days. This includes monthly report terms. The latest observation wins. The command sends at most five requests of up to 100 terms each.

```bash
pbpaste | bash deploy/ads-keywords.sh BR
```

Use `--term` for up to 100 specific terms per command.

```bash
pbpaste | bash deploy/ads-keywords.sh BR --term "bloco de notas" --term notas
```

For more terms or earlier refresh use `--watched --batches 10 --max-age 24h`. `--max-age 0` selects all tracked terms. If any term received an answer, the same request can reuse the local record for 24 hours. A group without any answers can be retried.

Each request appears as `kind=keywords` in `ads list`. Read it with `ads results ADS_RUN_ID`. A 401, 403 or redirect signals expiry. For `does not own app`, the session works but the account lacks ownership. Check `ASC_ADS_APP_ID` and the account shown at the top right, sign in again and copy a fresh cookie. `state=invalid` indicates an unexpected format. After fixing the parser, use `ads replay ADS_RUN_ID` to process the archive. The panel labels daily Apple Ads scores and treats 5 as the measurement floor.

## Local keyword generation

Try the first stage offline. This sample creates no jobs, watches or Apple requests. It produces 22 candidates. Removing `zeros` yields 363 and returns the first 100.

```bash
docker compose exec -T app /findaso loop preview <<'JSON'
{
  "country": "BR",
  "locale": "pt-BR",
  "apps": [
    {"track_id": 7, "title": "Calma mente", "subtitle": "Saúde", "description": ""}
  ],
  "zeros": ["saúde", "calma mente"],
  "scores": {"mente": 5}
}
JSON
```

Supply up to 1 MiB of UTF-8 JSON for one market, with unique positive `track_id` values. Omit the locale for the storefront default. Optional `scores` contains local scores. Use null or omit missing scores. `zeros` lists phrases whose last valid search returned no apps less than 30 days ago. The caller checks dates and reads the database.

This two-page example uses Python 3 on the host to read the cursor.

```bash
payload='{"country":"BR","locale":"pt-BR","apps":[{"track_id":7,"title":"Calma mente","subtitle":"Saúde"}]}'
first=$(printf '%s\n' "$payload" | docker compose exec -T app /findaso loop preview --batch 3)
printf '%s\n' "$first"
cursor=$(printf '%s\n' "$first" | python3 -c 'import sys,json; print(json.load(sys.stdin)["cursor"])')
printf '%s\n' "$payload" | docker compose exec -T app /findaso loop preview --batch 3 --cursor "$cursor"
```

- `--batch` selects 1–500 candidates per page (default 100). `--steps` sets 1–5,000 visits (default 5,000). The 100 ms target is checked between visits. Dictionary loading, indexing and JSON encoding can take longer.
- Stop on `done=true`. If `cursor` exists, repeat with **identical input** even after an empty page. The index is rebuilt each call. A changed source, score or zero list invalidates the position.
- `source`, `words` and `origins` describe the source, tokens and natural matches by app, field and zero-based word position. `support` counts distinct apps in the strongest matching field for natural phrases or apps able to produce the selected combination. `apps` includes all valid splits of the same length producing that query.
- `inspected` counts natural phrases and prefixes. `pruned_zero`, `too_long` and `disjoint` count blocked, overlength and no-common-app branches. One step can skip multiple branches. Counters reset per page. A `zero` remains visible but stops expansion.

## Control global discovery

In **Keyword discovery**, leave both selectors on All to start global discovery. Select a country and language to narrow scope. Enter a seed for an empty market. Use **Pause and start** to confirm switching and preserve progress.

**Start or resume.** This may send live Lookup and product page requests for historical and new results and Search requests for new candidates. It completes unfinished imports and persists across restarts.

```bash
docker compose exec -T app /findaso loop enable
```

**Read settings and progress in Brazil.** `enabled` is the global switch, `target` the saved scope and `in_scope` whether this market is included. Country and locale in the status command select only the displayed round.

```bash
docker compose exec -T app /findaso loop status --country BR --locale pt-BR --limit 20
```

`oldest_word_age_seconds` and `oldest_first10_age_seconds` measure waiting time. `new_page_jobs_per_search_24h` measures new page jobs per successful search in 24 hours. A zero denominator yields null.

**Stop global discovery.** Previously authorized requests finish. Manual searches, watches, shared jobs and Ads continue independently. Candidate and queue order survive.

```bash
docker compose exec -T app /findaso loop disable
```

## Discovery rounds in PostgreSQL

These commands use the local archive and preparation queue without directly contacting Apple. Keep global discovery off for offline testing.

**1. Link history.** Run after installation or migration 028. Each page scans up to 500 source rows. Repeat while `done=false` to resume. New sources link automatically on insertion.

```bash
docker compose exec -T app /findaso loop sync --pages 1000
```

**2. Advance Brazil's local round.** Country is required. Omit `--locale` for its default. Each invocation covers one market with `--pages` from 1 to 1,000 and `--batch` from 1 to 100. This example stops after 10 steps.

```bash
docker compose exec -T app /findaso loop step --country BR --locale pt-BR --pages 10 --batch 100
```

**3. Inspect status and the first 20 rows.** This is read-only. Omit `--limit` for a summary. Pass `next_after` as `--after` on the next page. Restart at page one if the round changes.

```bash
docker compose exec -T app /findaso loop status --country BR --locale pt-BR --limit 20
```

| Field or state | Meaning |
| --- | --- |
| `enabled: false` | Automatic scanning off. Local commands remain available. |
| `synced` | Historical import status |
| `incoming` | New source or required expired block for the next round |
| `idle` | No round opened in this market |
| `apps` | Processing app text and subtitles |
| `history` | Linking previous searches |
| `generate` | Preparing a bounded candidate batch |
| `complete` | Round finished. Run `step` when new sources arrive. |
| `pending_groups` | Searches awaiting first-ten checks, including import |
| `pending_background` | Distinct apps awaiting background details |
| `oldest_pending_at` | Start of oldest pending app check |
| `missing_lookups` / `missing_subtitles` | Checked apps without confirmed details or subtitles |
| `pending_first10` | Distinct priority apps waiting. They do not block search or round completion. |
| `wait_reason=results` | Waiting for this length's results before advancing |
| `wait_reason=recheck` | Reevaluating a shorter search |
| `wait_reason=window` | 500-candidate buffer full |
| `ready` | Local candidate with no valid archived result |
| `shared` | Waiting on search. `owner=loop` is exclusive, `owner=shared` shared. |
| `reused` | Reusing a nonempty archived result |
| `zero` | Valid empty result until `retry_at` |
| `expired` | Reconsider an old empty result only if needed |
| `deferred` | Block changed. Requeue if eligible. |
| `failed` | Failed observation, no evidence of zero results |

Repeat `step` if `wait_reason` is empty. For `results` or `window`, wait for results before trying again. Automatic mode searches ready candidates. With discovery disabled, local steps use existing results.

## Automatic keyword discovery

Pass **exactly one Apple app ID** via `--app` on every `discover` command. The examples use Apple Notes. Replace `1110145109` with the `track_id` of your app from `apps list`. Missing, zero, negative, comma-separated or repeated IDs are rejected. New discovery requires an active tracked app.

```bash
docker compose exec -T app /findaso apps list
```

Use `--limit` or `--unlimited` with preview. Continuous discovery reserves 10 new searches per visit to each market.

### 73. Preview suggestions for one app

No jobs are created. `missing_title=true` signals missing local Lookup data. The first scan fetches the selected app's title and description. `has_description=true` means a usable description. Local Ads data is optional.

```bash
docker compose exec -T app /findaso discover preview --app 1110145109 --country US --locale en-US --limit 10
```

Preview all eligible candidates in Brazil. The dashboard preview shows the first 100 at most.

```bash
docker compose exec -T app /findaso discover preview --app 1110145109 --country BR --locale pt-BR --unlimited
```

For Türkiye, filter the first 50 suggestions to description sources with `jq`. Phrases also present in the title count as title matches.

```bash
docker compose exec -T app /findaso discover preview --app 1110145109 --country TR --locale tr --limit 50 \
  | jq '.candidates[] | select(.reason == "description" or .reason == "description_ads") | {term, reason, score}'
```

### 74. List continuous discoveries

`discover once` and `discover enable` are retired. The [start example](API.md#keyword-discovery) covers one app or all apps.

```bash
curl -sS 'http://127.0.0.1:8080/api/v1/discoveries?limit=20&offset=0'
```

### 75. Per-app history

History takes `--limit` from 1 to 1,000 (default 10), `--offset` starting at 0 and no `--unlimited`. The dashboard shows 50 rows per page.

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country US --locale en-US --limit 50
```

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country TR --locale tr --limit 50
```

Read the newest 50 observations in Brazil and the next 50 separately.

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country BR --locale pt-BR --limit 50 --offset 0
```

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country BR --locale pt-BR --limit 50 --offset 50
```

`track_id` identifies the target. A missing `position` on success means the target was absent from returned results. `score` is country popularity or null. `ads_month` and `ads_run_id` identify the source report.

| `reason` | Source |
|---|---|
| `title` | App title |
| `title_ads` | Title and local Ads report |
| `description` | Description for this country and language |
| `description_ads` | Description and local Ads report |
| `related_ads` | Ads query sharing a meaningful title word |

### 76. Pause and resume

Use **Keyword discovery → Discoveries** to pause, resume or delete. The [API](API.md#keyword-discovery) takes the same discovery ID and current revision. `discover disable` only applies to legacy plans.
