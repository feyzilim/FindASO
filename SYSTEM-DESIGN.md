# FindASO | App Store monitoring system

**English** · [Türkçe](SISTEM-TASARIMI.md)

> Historical reference for the first data model. Use the [current architecture](README.md) and [development guide](AGENTS.md) for the personal single-host version.

**Initial architecture proposal · Backend only · Design stage**

FindASO would periodically search chosen keywords and record the returned apps in order. Separate tracking by Apple ID would preserve price, version and other changes even after an app dropped out of search results.

**The central decision** was to save Apple's original response in PostgreSQL before processing it. A field discovered a year later could then be extracted from earlier responses without contacting Apple again.

## 1. System overview

| Decision | Choice | Reason |
|---|---|---|
| Language | Go | One executable for API, scheduler and workers with bounded network and database concurrency. |
| Queue | Open-source River | Commit data and its processing task in one PostgreSQL transaction. Retry jobs and merge equivalent pending work. |
| Management and read API | Go `net/http` on a private network | Manage watches and query history without an initial UI. |
| Storage | PostgreSQL and pgx | One system for relationships, original responses, field history, text search and jobs. |
| Recovery | Off-site encrypted backups and continuous WAL archiving | Restore after losing the main server. |

**Management**  
Authorized client → watch definition → durable schedule → River queue

**Collection**  
Search or detail job → shared rate limit → Apple → raw archive → processing queue

**Processing and reads**  
Raw response → rankings and app observations → field history and current view → read API  
New app → detail schedule → Apple Lookup through the shared limit

The pilot would start with a single Go process and PostgreSQL instance, without Redis, Kafka or a separate search engine. A PostgreSQL outage would stop both jobs and collection until archiving resumed. The proposal recommended a second database copy for production.

## 2. What can Apple data measure?

| Need | Proposed behavior |
|---|---|
| Term and country | Send original text, two-letter country and app type through Apple Search. Start with iOS apps and always select the storefront explicitly. |
| Language | Store requested language, sent language and verifiable response language separately. The app's supported languages are their own field. |
| Result count | Initially track 50 results. Apple documented 1–200. Record the requested limit and actual count per run. |
| Rank | Preserve one-based position in the response array as **API rank**. Device results may differ. |
| Details | Use Lookup per distinct app with numeric `trackId` and country context. Assume no batching benefit or guaranteed localization in capacity estimates. |

**Turkish example.** Search “Fatura takip” in TR. At design time Apple documented only `en_us` and `ja_jp` for Search response language. Under the proposed strict policy, a mandatory Turkish response would make the watch unsupported. If storefront-only fallback were allowed, omit language and record the documented `en_us` default without labeling the response Turkish. The same policy would cover other unsupported preferences.

Search results can omit detail fields. Check Lookup fields and localizations in sample countries during implementation. Coverage extends to apps found through watched terms and data the API returns. It cannot establish complete catalog coverage or capture every change between checks.

See the [Apple Search API](https://performance-partners.apple.com/search-api), [Lookup by app ID](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html) and [App Store search overview](https://developer.apple.com/app-store/search/).

## 3. Data model

### 3.1. Persistent records and relationships

| Record | One row represents | Relationship and rule |
|---|---|---|
| **Watch definition** | Keyword, country, preferred language, language policy, app type, result limit and frequency | Keep original text. Query-changing settings create a version so older results retain their meaning. |
| **Run** | One scheduled search or detail check | Unique by target and scheduled time. Separate due, request and response times. |
| **HTTP attempt** | One physical request for a run | Link run, parameters, start and finish, HTTP status, safe headers, error and optional raw body. |
| **Raw body** | Original unprocessed response bytes | Compress losslessly in PostgreSQL. Share identical bodies only after checking digest and byte equality. Keep every attempt. |
| **Search result** | One position in a search run | Unique by run and rank. Link app and observation. Record a new run even for identical ordering. |
| **App** | One Apple `trackId` | History survives changes to name, developer, bundle ID or price. |
| **Detail target** | Schedule per app, country and effective language | Many terms can share a target. Retain each result's connection to its triggered detail run. |
| **App observation** | An app as seen in one response at a given time | Link app, source, storefront, language context, response, array position, observation time, processor and content versions. |
| **Content version** | One distinct set of app data | Keep the complete object as queryable JSONB. Identical content reuses a version across observations. Independent of Apple's release number. |
| **Field change** | One field's transition between observations | Store field path, previous and new values or version references, value states and both observation IDs. |
| **Current view** | Latest known values per app, storefront, language and source | Include source and last seen time per value. Rebuild from history. |

For example, **“fatura takip” → TR run → rank 3 → app 123 → TR detail observations → price history**. Traverse the same chain backwards to find terms for app 123 by ID.

Raw responses, observations and rankings have no automatic expiry. Preserve available error and invalid bodies too. [PostgreSQL's JSON documentation](https://www.postgresql.org/docs/current/datatype-json.html) explains why JSONB alone cannot preserve original key order, whitespace and duplicate keys.

### 3.2. Building field history

Illustrative Lookup observations for one app, country and language follow.

| Observed UTC | Price | Version | Ratings | Changes |
|---|---:|---|---:|---|
| May 1, 09:00 | TRY 49.99 | 2.1 | 120 | Record the baseline. |
| May 2, 09:00 | TRY 49.99 | 2.1 | 120 | Add only the observation. |
| May 3, 09:00 | TRY 29.99 | 2.2 | 123 | Record three changes for price, version and rating count. |
| May 4, 09:00 | TRY 49.99 | 2.2 | 123 | Record the return to the original price. |

May 3 at 09:00 is when the difference was observed. The change window spans the last old and first new observation. Keep Apple's reported release time separately.

- **Track every field.** Apply one rule to names, descriptions, prices, currencies, release notes, ratings, developers, categories, screenshot URLs and future fields. Use paths for nested objects and retain array reordering.
- **Keep sources separate.** Use Lookup in the same country and language for primary history. Compare Search observations within the same watch definition. Missing search text leaves details intact. Read the latest successful Lookup by default, falling back to a labeled Search observation while the first Lookup is pending.
- **Distinguish missing values.** Absence, explicit null, empty string and zero differ. Record disappearing fields and mark retained previous values stale.
- **Preserve chronology.** Insert late observations by receipt time and recalculate neighboring transitions. Older data cannot roll back the current view. Version corrected derived history and leave raw records intact.

### 3.3. Efficient queries

Index watch and time, app and time, and the combination of app, storefront, language, source, field path and time. Use [PostgreSQL pg_trgm](https://www.postgresql.org/docs/current/pgtrgm.html) for partial searches on current names and terms. Test Turkish I, İ, ı and i. Keep normalized text for search separate from the original Apple query.

Use typed columns in the current view for price, currency, version, rating and count. Interpret decimal prices together with currency. Add indexes as workload warrants without indexing every raw document.

## 4. Jobs and recovery

### Job responsibilities

| Job | Trigger | Outcome |
|---|---|---|
| Schedule | Startup and every minute | Find due PostgreSQL targets and commit run, River job and next due time together. |
| Search | Per watch frequency | Store Apple Search response and enqueue processing. |
| Details | First discovery and independent refresh schedule | Merge pending work per app, country and effective language. One Lookup can supply many results. |
| Process | Once raw data is durable | Validate, record ranks and observations, create detail targets and update history and current views. |
| Audit | Periodically and on restart | Find unprocessed responses, stalled runs, missing jobs and unusual waits. |

**Three links to preserve**

1. Commit the run with its job. PostgreSQL holds the schedule. [River periodic jobs](https://riverqueue.com/docs/periodic-jobs) use memory and only wake the scheduler.
2. Open an attempt before calling Apple. Close database transactions while waiting. Commit body, attempt outcome and next job [atomically](https://riverqueue.com/docs/transactional-enqueueing). Restarted jobs check storage first and reuse accepted or pending responses.
3. Commit derived data, detail jobs and processing outcome together. [River may redeliver jobs](https://riverqueue.com/docs/reliable-workers). Keep all attempts and use the first valid response per run. Serialize updates within a series. Observation and field path identify one change. Replaying the same response with the same processor must produce no duplicate ranks or changes.

### Failure policy

| Event | Proposed response |
|---|---|
| Apple 429 | Pause all Apple jobs together, honor `Retry-After` when present and restore speed gradually. |
| Timeout, connection error or 5xx | Use bounded increasing delays with jitter, initially five attempts total. Pause on persistent errors and try a single controlled probe. |
| Invalid parameter | Pause the affected watch and report why. Other targets continue. |
| Malformed JSON, missing body or inconsistent count | Preserve body and error, mark the run invalid and keep the previous successful ranking. Reprocess after parser repair. |
| Valid empty search | Record zero results. An app missing from the top 50 is absent from results, with no inference about removal. |
| Empty Lookup or unexpected ID | Record a storefront miss and recheck. Reject mismatched IDs and retain verified values. |
| Outage | Mark missed checks. Schedule one current check per target. Never backfill historical times with current ranks. |
| Attempts exhausted | Record permanent failure without an automatic new retry series for the same run. Continue at the next ordinary interval. |
| Database unwritable or disk critical | Stop new Apple calls, retry pending response storage within memory limits and retain uncertain attempts visibly after recovery. |

**Guarantee boundary.** Losing the process between receiving a response and its first durable write can make the exact response unrecoverable. Report the pre-existing attempt and observation gaps. Acknowledge success only after durable storage is confirmed.

## 5. Rate and capacity

Apple described [about 20 calls per minute](https://performance-partners.apple.com/search-api) subject to change. The initial proposal allocated **one request every four seconds across the system**. Searches, details, manual refreshes and retries share the next permit time in PostgreSQL. Restarts and more workers preserve the limit.

With both queues full, give one of three permits to Search and two to details. Transfer unused capacity to the other queue. Run the longest-waiting targets first to keep searches moving after large discoveries.

**Planning assumption.** Query each term every six hours. Check discovered apps at the first opportunity and daily thereafter. Ten terms finding the same app in one country and language need one detail schedule. Keep watching apps after they drop out of results.

| Sample daily load | Calculation | Calls |
|---|---|---:|
| Search | 100 terms × 1 country × 1 language × 4 checks | 400 |
| Details | 5,000 distinct app and storefront contexts × 1 refresh | 5,000 |
| Total | Excluding new discoveries and retries | **5,400** |
| Theoretical maximum | 15 calls × 1,440 minutes | **21,600** |
| Planning target | Reserve 20% for discovery and retries | **17,280** |

At 50 results per search this produces **7.3 million rank rows per year**. Even with exclusive capacity, 5,000 initial details take about 5 h 33 min. Show the first ranking immediately and flag pending details.

**Disk estimate.** At an assumed compressed 120 KiB per search and 6 KiB per detail, bodies alone add about 27 GiB yearly. Allow extra for versions, indexes, WAL and backups. Measure byte growth during week one and recalculate 12-month capacity. Partition large observation and rank tables monthly when needed, retaining older partitions.

**Pilot resources.** Start testing with 2 vCPUs, 4 GB RAM and expandable SSD storage. Near queue limits, show the estimated cost of adding a watch and preserve configured frequencies. For sustained growth, evaluate refresh frequency and higher-volume sources Apple permits.

## 6. Proposed security and durability controls

- **Access.** Authenticate the private management API over TLS. Separate read, watch management and archive permissions. Keep PostgreSQL private. See [OWASP REST Security](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html).
- **Outbound requests.** Allow only predefined Apple HTTPS destinations. Reject arbitrary URLs. Limit countries, languages, query length, result count, response size and duration. Check redirects. See [OWASP outbound request guidance](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html).
- **Archive.** Deny runtime changes and deletion of committed raw bodies and verified observations. Preserve domain history during queue cleanup. Exclude credentials, cookies and authorization headers from records and full response bodies from logs. See [PostgreSQL privileges](https://www.postgresql.org/docs/current/ddl-priv.html).
- **Backups.** Keep encrypted, deletion-protected daily base backups and continuous WAL in a separate account. Restore monthly to an empty environment and compare sample body digests and historical queries. See [point-in-time recovery](https://www.postgresql.org/docs/current/continuous-archiving.html).
- **Resilience.** For complete pilot host loss, target at most five minutes of data loss and four hours to recover. Monitor WAL transfer lag and verify targets through drills. For production, an independent [synchronous PostgreSQL replica](https://www.postgresql.org/docs/current/warm-standby.html) could protect acknowledged writes against one host failure. Its unavailability would block writes and pause collection.
- **Retention.** Keep permanent records without automatic expiry. Retain media URLs without downloading files separately. Check planned indefinite retention and reuse against usage and removal provisions in [Apple's promotional content terms](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/index.html) before production.

## 7. Initial acceptance criteria

The API should create, pause, resume and refresh watches. New collection requests should return a run ID. Historical reads should use only PostgreSQL and expose time, source, storefront, language context and freshness.

| Check | Expected result |
|---|---|
| Which apps ranked in yesterday's TR top 50 for this term? | Retrieve the full order, limit and source response for the chosen run. Distinguish missed and empty results. |
| Where did this app improve? | Rank 8 to 3 in comparable runs is a gain of five. A first appearance has no invented prior rank. |
| When did price or description change? | Show old and new values and observation window by country and language, including returns to earlier values. |
| Same app in multiple countries and terms | One app identity, distinct storefront histories and one pending detail job per context. |
| Worker exits after archiving or receives duplicate work | Resume from storage without extra ranks or changes. |
| Apple adds a field | Reprocess the archive and query new and old fields. |
| Throttling or restart | Honor the shared delay without bursting through the backlog. |
| Main database lost | Restore history, schedules and queue from separate backups. Measure actual loss and recovery time. |

Monitor last success age, oldest pending job, missed runs, 429 rate, processing failures, daily disk growth and last successful backup. Alert on late checks even when the process remains healthy.

**Suggested implementation order.** Start with reliable raw storage and restore. Add search and rankings, then detail tracking and field history, followed by management and query APIs. The initial scope can be verified without a UI.
