# FindASO local HTTP API

**English** · [Türkçe](API.tr.md)

<a id="findaso-yerel-http-apisi"></a>

After [Docker setup](README.md#start-with-docker-compose), the [dashboard](http://127.0.0.1:8080) and API run in the same Go process. Compose publishes only to `127.0.0.1`. You can also use `localhost`. There is no login on this port. Keep it off public and shared networks.

`term` is lowercase for searches, watches, discovery and Ads reports. Examples include Turkish `IŞIK → ışık` and Brazilian Portuguese `PSICÓLOGO → psicólogo`. Raw HTTP responses and app titles retain their original spelling.

<a id="i̇lk-istek"></a>

## First request

Run the examples in the same terminal. Set `FINDASO_PORT` to the value used at startup if you changed the port.

```sh
api="http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1"
curl -sS "$api/dashboard"
```

This reads only local records. An empty installation returns

```json
{
  "counts": {"apps": 0, "searches": 0, "keywords": 0, "ranks": 0, "ads": 0, "countries": 0},
  "countries": [],
  "recent": [],
  "apps": [],
  "lookup_targets": []
}
```

<a id="arama-başlat-ve-sonucunu-oku"></a>

## Run a search and read the result

For POST and DELETE send `X-FindASO: 1` and `Content-Type: application/json`. Send `{}` for actions without fields. Browser requests must use the dashboard's protocol, host and port.

This one-off search uses Turkish in Türkiye. It may contact Apple if no valid response or pending work exists. Search, Lookup and retries share 20 requests per minute.

```sh
curl -sS "$api/searches" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' \
  -d '{"term":"fatura takip","country":"TR","locale":"tr","lookup":false}'
```

The API returns a run ID before results are ready.

```json
{"requested_lookup":false,"auto_lookup":false,"watch_id":4,"run_id":12,"source":"queued"}
```

`source=queued` means waiting or processing. `cache` and `archive` refer to stored runs. Substitute your own `run_id` and `watch_id` below.

```sh
curl -sS "$api/searches/12"
curl -sS "$api/watches/4/history?limit=5"
```

Repeat the first read later while `state` is `queued` or `processing`. On `done`, `result_count` is the measured count, `returned_count` the response count and `results` the full ranking. Keep `failed`, `invalid` and `cancelled` distinct from zero results.

Each `icon` is the HTTPS icon URL captured during the search or null. It never triggers a Lookup.

Verify a successful run against its archived body without contacting Apple.

```sh
curl -sS "$api/searches/12/replay" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' -d '{}'
```

<a id="yollar-ve-alanlar"></a>

## Routes and fields

Prefix routes with `/api/v1`. IDs in braces are positive integers. Use GET query parameters and POST JSON objects. Where a market is required supply `country`. Omit `locale` for the storefront default.

<a id="genel-bakış"></a>

### Dashboard

| Method and path | Response |
|---|---|
| `GET /dashboard` | Counters, successful searches by country, last 100 successes, tracked apps and active daily Lookup schedules |
| `GET /dashboard/first-seen` | First appearances of tracked apps and 24-hour yield. `track_id` filters the table only. |
| `GET /status` | Queues, last success, 429 count, shared delay and disk status |
| `GET /locales` | Storefronts, default and additional locales |

In `GET /status`, `live` means HTTP responds. `workers.river_started_at` is the current River instance's start time and `workers.last_schedule_at` the last successful scheduling cycle. `workers.ready` requires a started instance and success within one minute. `disk_report_age_seconds` is null when the file timestamp is unknown. `disk_paused` delays new external calls and local global-discovery generation. Scheduling and processing already received responses continue.

`build_id` is the SHA-256 digest of app sources included in the image or null for an untagged local binary. `schema_version` is the three-digit latest migration. `restore_verified_at` is the UTC time of the last completed local restore check. `restore_verification` can be `verified`, `missing` (no record), `invalid` (corrupt) or `unavailable` (inaccessible). The last three return a null timestamp. This reports only local verification.

`counts.keywords` deduplicates words across countries and languages. `counts.ads` counts report rows. The former `best_*` app fields have been removed. Each counter below counts a `keyword_key` at most once across markets and returns zero without matches.

| Field on `apps[]` | Words counted |
|---|---|
| `tracked_keywords` | Active recurring watch and at least one appearance in the same market |
| `ranked_keywords` | App present in the latest successful search in at least one market |
| `top_10_keywords` | App ranked 1–10 in at least one of those searches |

Receipt time determines order. A valid empty result clears that market's previous rank. Pending and failed jobs leave it unchanged. One-off and discovery searches count. Stopping a watch preserves rankings.

`apps[].keywords` still counts historical term, country and locale combinations with an appearance. `market_country` and `market_locale` identify the displayed listing's source or are both null.

<a id="i̇lk-kez-bulundu"></a>

<a id="ilk-kez-bulundu"></a>

### First seen

```sh
curl -sS "$api/dashboard/first-seen?limit=10&offset=0&sort=-received_at"
```

Accepts the rank, popularity and difficulty filters from `/watches`. They apply to first rank, current popularity and initial difficulty respectively. `total` is the filtered count before pagination. The 24-hour summary stays unchanged.

`items` contains first matches for currently tracked apps across successful history. Different countries or effective locales count separately. Merged searches use the canonical ID. `run_id` links to the first match, `received_at` and `position` give its time and rank and `first_top10_at` gives the first top-ten appearance or null. `popularity_score` is the latest country score. `difficulty_score` belongs to the first search. Unknown scores stay null.

`limit` accepts 1–100 (default 10), `offset` starts at 0. Sort by `received_at`, `position`, `first_top10_at`, `popularity_score` or `difficulty_score`. Prefix `sort` with a minus for descending order. Default is `-received_at`.

`stats` covers 24 hours ending at `as_of`. `new_keywords` counts first successful term-market searches including valid empty results. `matches` counts first app appearances. `top10` counts first entries in ranks 1–10. An app moving from 11 to 6 on the same day can contribute to both. `requests` counts recorded Search, Lookup and product-page attempts under the shared quota, including failures and retries. It excludes Ads, AI, cache hits and local replay. `matches_per_100` and `top10_per_100` are null without physical requests and may exceed 100 because one request can find several apps.

<a id="arama-ve-kelime-takibi"></a>

### Search and keyword tracking

| Method and path | Fields and behavior |
|---|---|
| `POST /searches` | Require `term` and `country`. Optional `locale`, `lookup` (default false) and `every_hours` |
| `GET /search-receipts/{key}` | Check one submission without waiting for completion |
| `GET /searches/{run_id}` | Status and full saved ranking |
| `POST /searches/{run_id}/lookup` | Request details for every app in a successful result |
| `POST /searches/{run_id}/subtitles` | Send `{}` for missing top-ten subtitles that may affect the score. Returns `queued` and `shared`. Requires success within 24 hours. Older runs return 409. |
| `POST /searches/{run_id}/replay` | Reprocess the archive or verify a completed run |
| `GET /watches` | Definitions including one-offs, tracking state, latest run ID and `hidden_from_searches` |
| `GET /watches/{watch_id}/history` | Runs and HTTP attempts. `limit` 1–1,000, default 50 |
| `POST /watches/{watch_id}/refresh` | Reuse a valid run or request another |
| `POST /watches/{watch_id}/pause` | Pause recurring tracking |
| `POST /watches/{watch_id}/resume` | Resume recurring tracking |
| `DELETE /watches/{watch_id}` | Remove an active or paused schedule and disable automatic Lookup |
| `DELETE /watches/{watch_id}/listing` | Hide this term, country and language from the search list and quick search only |

Dashboard **Track** sends the row's `term`, `country` and `locale` with `every_hours=24`, `lookup=false` and `start_only=true`. Optional `start_only` protects an existing active or paused schedule by returning 409. It is invalid on one-off searches. `interval_seconds` in search results, rankings and appearance history reflects the current schedule. Zero means no tracking.

Omit `every_hours` or send 0 for a one-off. An integer from 24 to 8,760 starts or updates tracking. Remove `limit` from `POST /searches` and `GET /searches/{run_id}`. New searches request 200 results. `lookup=true` requests details for all returned apps.

<a id="toplu-arama"></a>

### Batch search

Search and tracking require at least two Unicode letters or decimal digits in `term`. Spaces, punctuation and combining marks do not count. Invalid terms return 400. List filters accept one character.

The dashboard splits comma-separated terms, deduplicates, skips short terms and sends a separate `POST /searches` per term. For one-offs an optional `Idempotency-Key` header accepts a fresh UUIDv4. Retry with the same key, lowercase term, country, effective locale and Lookup option. Concurrent duplicates return the original receipt. Even cancellation of the original job cannot cause a second job under the same key. Use a new ID for another intent. Changed content returns 409. Invalid or repeated headers or keys on recurring watches return 400.

After a lost response check `GET /search-receipts/{key}`. `found=true` includes `term`, `country`, `locale`, `lookup` and `run_id`. Read results via `GET /searches/{run_id}`. With `found=false` the initial transaction may still be running. Retry with the same key. Without a key normal caching and shared-job rules apply.

<a id="arama-geçmişi"></a>

### Search history

`scheduled_at` is the planned time. `received_at` is the measurement time. Null `attempts[].status` means no recorded response yet. Zero means a network failure before HTTP status. A status with `error_message` may indicate an incomplete body. The dashboard uses fixed descriptions. Download a recorded attempt via `GET /raw/{attempt_id}`.

`DELETE /watches/{watch_id}/listing` returns `hidden_from_searches=true` on repeated calls. Missing or merged IDs return 404. The row remains in `GET /watches`. Tracking, jobs, rankings and archives survive. A new one-off `POST /searches` for the same term and market restores visibility even on reuse.

**Difficulty** appears as `difficulty_score` in searches, watches, rankings, discovery history and at the root of `GET /searches/{run_id}`. This sortable integer from 0 to 100 is the rounded unweighted mean of observed competition among the top ten. Lower means less competition. Insufficient or pending data returns null. Compatibility fields follow.

In search details, `scoring` signals pending local work, `subtitle_window` the enrichment window and `subtitle_jobs` the total, pending and unverified page counts. `difficulty` starts null, then contains bounds, the first 11 `rivals`, `titles`, `covered`, `distinct`, `signal` and `excluding` results without the target. `formula` and `scored_at` identify version and time. Null `rivals[].subtitle` means unknown, empty string means verified empty. `subtitle_at` dates the observation and `subtitle_attempt` links to the raw body. Poll while `scoring` or `subtitle_jobs.pending` indicates work.

Lists expose numeric `difficulty`, `difficulty_max`, `top1_difficulty` and `top1_max` directly. Details nest them under `difficulty`. All four are null with insufficient data. `GET /apps/{id}/rankings` adds `excluding_self` for top-ten apps. `opportunity` uses current popularity and stays null for missing scores. See [difficulty v2](README.md#keyword-difficulty-v2).

To remove tracking look up the correct `watch_id` with `GET /watches`. Replace 4 below.

```sh
curl -sS -X DELETE "$api/watches/4" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' -d '{}'
```

`GET /watches` retains the definition with `interval_seconds=0`, `active=false`, `auto_lookup=false` and `next_at=null`. Queued runs, requested Lookups and history remain. A missing or removed schedule or merged ID returns 404. To track again, post the same term and market to `/searches` with `every_hours`.

<a id="filtreli-kelime-aramaları"></a>

### Filtered keyword searches

Without parameters `GET /watches` returns the legacy array. With query parameters it returns a page such as `{"total":0,"items":[]}`.

```bash
curl -sS "$api/watches?view=search&source=automatic&country=BR&locale=pt-BR&q=notas&sort=-popularity_score&limit=20&offset=0"
```

| Parameter | Behavior |
| --- | --- |
| `view` | Default `search`. `tracking` includes scheduled rows even if hidden. `quick` gives compact rows with observations only. Search and quick exclude hidden and legacy single-character rows. |
| `source` | `all`, `manual` or `automatic`. Automatic combines app and global discovery. |
| `country`, `locale` | Either or both. The pair must be supported. |
| `track_id` | Positive Apple ID of a tracked app. Restrict to appearances in the latest successful search. Use `unknown_rank=true` for absences. |
| `min_rank`, `max_rank` | Integer 1–200 |
| `min_popularity`, `max_popularity` | Integer 0–100. 5 is a measured score. |
| `min_difficulty`, `max_difficulty` | Integer 0–100 |
| `unknown_rank`, `unknown_popularity`, `unknown_difficulty` | Default false. True selects missing values only and excludes bounds on the same metric. |
| `q`, `exact` | Substring or exact term with country and locale. Mutually exclusive. At most 1,024 bytes each. |
| `sort` | `watch_id`, `position`, `popularity_score`, `difficulty_score`, `interval_seconds` or `next_at`. Prefix with `-` for descending. Default `-watch_id`. Larger IDs break ties. Missing values last. |
| `limit`, `offset` | 1–100 rows, default 20. Offset defaults to 0. Sort before paging. |

Combine inclusive bounds before pagination. A minimum cannot exceed its maximum. Numeric bounds exclude missing values. Example request is `GET /watches?view=search&max_rank=10&min_popularity=30&max_difficulty=25&sort=-popularity_score`.

In full rows `position` is the best rank among currently tracked apps in the latest successful response for that market. Selecting `track_id` uses that app for display, sorting and filtering. `rank_app_name` and string `rank_app_id` identify it. All three are null without a match. Pending or failed work cannot change this rank. `difficulty_missing_subtitles` counts top-ten apps without verified subtitles at scoring time. Confirmed empty subtitles count as known.

`sources` may contain multiple values among `manual`, `app` and `loop`. Legacy rows without evidence have an empty list and appear only under `all`. Each row appears once. `total` counts all matches except in quick search, where it counts this page. `view=tracking` with `exact` returns a compact form row.

<a id="genel-keşif"></a>

### Global discovery

```bash
curl -sS "$api/discovery-loop?country=BR&locale=pt-BR"
```

`GET /discovery-loop` reads local progress. Defaults are `US` and the selected storefront's default locale. `enabled` is the global switch, `target` the saved selection and `in_scope` whether the displayed market is included, even when disabled. When enabled, other markets report `wait_reason=outside_target`. `needs_seed` means initial import finished with no app data in a single targeted market. GET leaves the target unchanged. `generation` is the market round, `word_count` current phrase length, `stage` the processing phase, `wait_reason` the reason for waiting and `updated_at` the last change.

- `searched` counts unique terms with physical attempts, `reused` archived candidates, `zero` empty results and `failed` unsuccessful observations. Counts can overlap.
- `pending_first10`, `pending_background` and `pending_groups` describe outstanding details and groups. Since 032 they proceed independently of search and round completion. `missing_lookups` and `missing_subtitles` count missing details. `oldest_pending_at` dates the oldest pending check.
- `next_round_words` counts distinct new words ready for the next round or returns null for insufficient legacy data. `oldest_word_at` dates the oldest waiting word when known.
- `oldest_word_age_seconds` and `oldest_first10_age_seconds` measure the longest known wait for words and priority details. Null means none pending or unknown age. Pre-038 words use the last available publication time.
- `completed_searches_24h` counts successful searches in this market. `new_page_jobs_24h` counts unique product-page jobs created by global discovery. `new_page_jobs_per_search_24h` divides the latter by the former and returns null without searches. Jobs may belong to older rounds, so the ratio measures recent workload.

`POST /discovery-loop` controls the saved global scope with `enabled`. If provided, `target` must match the active scope. Use `/discoveries` to switch.

Stop global discovery with

```bash
curl -sS "$api/discovery-loop" -H 'X-FindASO: 1' -H 'Content-Type: application/json' --data '{"enabled":false}'
```

<a id="uygulamalar-lookup-ve-geçmiş"></a>

### Apps, Lookup and history

| Method and path | Fields and behavior |
|---|---|
| `POST /apps/find` | `{"name":"Notes","country":"AT","locale":"en-GB"}` App Store name search in the chosen market. Returns an array of apps with a decimal string `track_id`, `name`, `artist` and optional `icon`. Shares the Apple quota, archives responses and reuses successful results for at least 24 hours. A separate POST to `/apps` confirms the selection. |
| `GET /apps` | Active personal list |
| `POST /apps` | `{"ids":[1110145109,389801252]}` adds or reactivates apps |
| `DELETE /apps/{track_id}` | Deactivate and stop discovery plans. History and independent watches remain. |
| `GET /apps/{track_id}/rankings` | Tracked app's latest rank and available popularity by keyword and market |
| `GET /apps/{track_id}/ranks` | Appearance history regardless of membership. Apply `country`, `locale`, `q` and the rank, popularity and difficulty filters from `/watches` to all history. Latest matches first. `limit` 1–1,000, default 50. |
| `GET /apps/{track_id}/detail` | Latest stored Lookup for the market, falling back to a Search observation |
| `GET /apps/{track_id}/changes` | Market Lookup history. Use `watch` for a Search series and `field` for a field. |
| `POST /apps/{track_id}/lookup/once` | One detail request for this market |
| `POST /apps/{track_id}/lookup/track` | Start or resume daily details |
| `POST /apps/{track_id}/lookup/pause` | Pause daily details |
| `GET /lookups/{lookup_run_id}` | Group status, attempts and returned app IDs |
| `POST /lookups/{lookup_run_id}/replay` | Replay or verify from archive |

`track_id` is Apple's app ID. `position=null` indicates absence from the latest successful results and cannot establish store removal.

Read price changes from German Lookup records in Austria.

```sh
curl -sS "$api/apps/1110145109/changes?country=AT&locale=de-DE&field=price"
```

<a id="kelime-keşfi"></a>

### Keyword discovery

One discovery can be active per installation. `GET /discoveries?limit=20&offset=0` lists records. `GET /discoveries/{id}` reads one record. Both return `items` and `total`. Filter by `app_id`, `min_progress`, `max_progress`, `min_results` and `max_results`. Sort by `progress` or `results`. `GET /discoveries/{id}/results` supports pagination, keyword filters and sorting by `position`, `popularity_score`, `difficulty_score` or `received_at`. Prefix a sort key with a minus sign for descending order.

On `POST /discoveries` omit `app_id` for all apps or omit both `country` and `locale` for all markets. Legacy `once` and `enable` return a migration error. This example starts continuous discovery for a tracked app. Replace the Apple Notes ID (`1110145109`) with your app’s ID before running the request.

```bash
rid=$(uuidgen | tr '[:upper:]' '[:lower:]')
curl -sS "$api/discoveries" -H 'X-FindASO: 1' -H 'Content-Type: application/json' \
  --data "{\"request_id\":\"$rid\",\"app_id\":1110145109,\"country\":\"BR\",\"locale\":\"pt-BR\"}"
```

Send `request_id` and the current `revision` in the body of `POST /discoveries/{id}/pause`, `POST /discoveries/{id}/resume` and `DELETE /discoveries/{id}`. Use a new UUID for each command and reuse it on retry. After a 409, reload the list. Only after confirmation, include the active record’s `stop_id` and `stop_revision` in the start or resume command. Deletion preserves searches and their history.

#### Legacy app records

| Method and path | Fields and behavior |
|---|---|
| `GET /apps/{track_id}/keyword-suggestions?country=BR&locale=pt-BR` | Local app name (`name`) and up to three suggestions each from the title (`title`) and subtitle (`subtitle`). Missing terms return empty arrays. No external requests. |
| `GET /apps/{track_id}/discovery/list` | All plans for this app |
| `GET /apps/{track_id}/discovery/preview` | Local candidates. `limit` 1–2,147,483,647, default 10 |
| `GET /apps/{track_id}/discovery/history` | The rank, popularity and difficulty filters from `/watches` plus `min_discovery`, `max_discovery` (0–100) and `unknown_discovery`. Rank belongs to this app. Latest first. `limit` 1–1,000, default 10. `offset` starts at 0. For stable pages while scanning use the last `run_id` as `before` instead of `offset`. |
| `POST /apps/{track_id}/discovery/disable` | Disable a legacy plan. Use discovery IDs to control continuous discovery. |

In `history`, `run_id` and `original_state` refer to the first job. `result_run_id` is the latest valid observation in that chain or the last attempt if none succeeded. `state`, `scheduled_at`, `position` and `result_count` refer to this latter job. Only valid measurements have `received_at`. Default ordering uses this time or `discovered_at` when absent. Use the original `run_id` for `before`.

For numbered pages on `GET /jobs` and `GET /apps/{track_id}/discovery/history` pass `paged=true` for `{"total":123,"items":[...]}`. The filtered total remains even if the offset yields empty items. False or omitted preserves the array.

For discovery history use `offset=(page-1)×limit`. In default chronological order you can pass the first row's `run_id` as an inclusive `anchor` on subsequent requests to exclude newer rows from totals and pages. Refresh page one without it to see new results. Pending jobs may move on completion. The dashboard requests the previous boundary row when paging chronologically and reopens page one if the boundary or count changes. An anchor excludes custom sorting. Numbered pages exclude `before`.

Optional `sort` accepts `discovery_score`, `popularity_score`, `difficulty_score`, `difficulty`, `top1_difficulty`, `opportunity`, `position`, `received_at` or `scheduled_at`. Use a minus for descending, for example `sort=-popularity_score`. Missing values come last. Sort before paging. Use `offset` with custom sorting and reserve `before` for default chronological order. Changing observations can shift sorted pages.

Preview and per-app history remain available from the local archive.

```sh
curl -sS "$api/apps/1110145109/discovery/list"
curl -sS "$api/apps/1110145109/discovery/history?country=BR&locale=pt-BR&limit=50&offset=0"
```

<a id="openrouter-ayarları-ve-ai-önerileri"></a>

### OpenRouter settings and AI suggestions

| Method and path | Fields and behavior |
|---|---|
| `GET /settings/openrouter` | `storage`, `configured` and `model`. A saved key does not verify access. The key is never returned. |
| `GET /settings/openrouter/models` | One text model per series with `id`, `name`, `input_usd_per_million` and `output_usd_per_million` in USD per million tokens. Sorted by input then output price. No key sent. |
| `POST /settings/openrouter` | Initially require `model` in `provider/model` format and `api_key`. Omit the key to change only the model. |
| `DELETE /settings/openrouter` | Remove the key and turn off `use_ai` in plans. Preserve existing candidates and archive. |
| `POST /apps/{track_id}/discovery/ai` | Supply `country` and optional `locale`. Given a local Lookup title, enqueue generation or reuse a job. No rank scan. |
| `GET /apps/{track_id}/discovery/preview?country=BR&locale=pt-BR&ai=true` | Read saved suggestions and available `ai` status without calling a model |

For continuous discovery, enable `ai=true` only for one tracked app. The model may charge for usage. Supply the settings `revision` as `ai_revision`. Changed credentials or model invalidate the previous permission.

`ai.state` can be `disabled`, `none`, `queued`, `fetching`, `processing`, `done` or `failed`. Poll preview while active. `count` is the number of new terms accepted during processing, at most 100. Exclusions cover the app's known queries, candidates and prior suggestions across all markets plus local predictions for the target. Preview also excludes subsequently scanned words. After success it shows only new AI candidates. Use `ai=true&limit=100` for the full preview. `error` gives the failure code. Plans fall back to local discovery on model errors. Candidate `sources` includes `ai:provider/model #job_id` for provenance.

<a id="popülerlik-kaynağı"></a>

### Popularity source

In keywords, rankings and discovery history `popularity_score` is the country-level Apple Ads score from 1 to 100.

| `popularity_source` | Meaning |
|---|---|
| `report` | Monthly Search Term Popularity `searchPopularity1to100`. `popularity_month` is the report month. |
| `keyword` | Direct Apple Ads observation. `popularity_observed_at` is receipt time and `popularity_month` its UTC month. 5 is the measurement floor. |
| `null` | No stored observation |

Use the latest observation, preferring reports within a month. Resolve `popularity_run_id` with `GET /ads/{ads_run_id}`. Missing scores stay null. `popularity_status` can be `measured`, `unscored`, `not_listed` or `unknown`. Only complete monthly reports establish `not_listed` and `popularity_coverage_month`. Discovery preview uses monthly data only in `score` and `ads_month`. Historical `score` keeps the discovery-time value. `discovery_score` ranks suggestions. Legacy `astro_*` fields were removed.

<a id="i̇şler-apple-ads-ve-arşiv"></a>

### Jobs, Apple Ads and archive

| Method and path | Fields and behavior |
|---|---|
| `GET /jobs` | Inclusive `min_attempts` and `max_attempts` filter HTTP attempts before paging, integers 0–2,147,483,647. `kind` accepts `all` (default), `search` or `lookup`. `state` accepts `pending` (default), `failed`, `cancelled` or `all`. `limit` 1–200, default 50. Offset starts at zero. Sort by `http_attempts`, `run_id` or `scheduled_at`. Prefix with a minus for descending, e.g. `sort=-http_attempts`. |
| `POST /jobs/{kind}/{run_id}/cancel` | Cancel if `cancellable=true`. Affects all apps in a Lookup group. |
| `POST /jobs/{kind}/{run_id}/retry` | Retry a failed job. May contact Apple. |
| `GET /ads` | Latest 20 records with quota at receipt. `kind` is `report` or `keywords`. |
| `GET /ads/{ads_run_id}` | Report and rows. For `keywords`, `query.terms` holds requested terms. Rows contain `country`, `term`, `score` and `observed_at`. |
| `POST /ads/{ads_run_id}/replay` | Verify or reprocess the archived report |
| `GET /ads/session` | `state` is `none`, `active` or `expired`. `storage=false` means no session storage. Includes `app_id`, `saved_at`, `checked_at` (last success), `expired_at`, `next_at`, `last_run_id` and `last_error` codes such as `http_401`, `sign_in_page`, `no_owned_app`, `no_answer`, `invalid`, `network`, `busy`, `failed` and `unreadable`. Never returns a cookie. |
| `POST /ads/session` | Replace the encrypted session with `app_id` and `cookie` (request header value for `app-ads.apple.com`, about 30,000 bytes maximum within the body limit). Returns status. With eligible terms the first check runs within a minute. Otherwise the session may be active with null `checked_at` and still untested. |
| `DELETE /ads/session` | Delete the session and stop background requests. Keep recorded scores. |
| `POST /ads/session/measurement` | Start an idle test with `{"enabled":true}` or stop it with `{"enabled":false}`. Repeating start preserves progress. Requires an active session and returns status. |
| `GET /raw/{attempt_id}` | Download original HTTP body. Treat the file as untrusted. |

For cancellation and retry pair `kind` (`search` or `lookup`) with `run_id`. `river_job_id` identifies the underlying queue record.

Session `health` can be `none`, `active`, `retry`, `suspected` or `expired`. Two consecutive HTML 503s give `suspected` while `state` stays active. `age_seconds` counts time since saving, `failures` consecutive failures and `html_503s` the trailing consecutive HTML 503 count. MCP `system_status` exposes `ads_session_health` and `ads_session_failures`.

`measurement_minutes` is the next target minute, zero when off. `measurement_started_at` dates the last test. `history` deduplicates the latest six calls and five timed checks for this session. Rows include `run_id`, `started_at`, `http_status`, `row_count`, numeric `terms`, `probe`, `measurement_minutes` (null outside a target) and `gap_seconds` since previous success (null if none). Exclude error retries when assessing idle time.

`next_at` is the next local popularity check. New listed terms can enter immediately, independently of discovery. Without ordinary pending work, the first eligible cycle 10 minutes after the last successful web response refreshes one term, oldest direct score first. Skip terms answered individually within 24 hours. History shows `probe=true` and `measurement_minutes=null`. Active idle tests override this interval.

Errors on an active session defer `next_at` by five minutes or a longer Apple delay. Automatic keyword and session checks skip VE and YE. Both remain available manually.

Use `deploy/ads-popularity.sh` on the [configured host](COMMANDS.md#apple-ads-popularity-reports) for new Ads reports and `deploy/ads-keywords.sh` for per-term queries. Keep Apple credentials and access tokens out of the API. Supply a session cookie only through `POST /ads/session`.

<a id="hatalar"></a>

## Errors

Success returns HTTP 200 and JSON or `application/octet-stream` for raw downloads. Errors include `error`. The dashboard translates known validation messages into the selected language. The HTTP response can contain Turkish text regardless of that preference. Use status codes for control flow.

| HTTP | Meaning |
|---|---|
| 400 | Invalid ID or value, unknown or duplicate field |
| 403 | Local access check failed or missing `X-FindASO` |
| 404 / 405 | Missing route or record / unsupported method |
| 409 | Job state, tracking interval or current plan prevents this operation |
| 413 / 415 | Body exceeds 32 KiB / non-JSON content type |
| 500 / 504 | Server error / timeout |
