# FindASO | Market discovery at scale

**English** · [Türkçe](FINDASO-MIMARI-V2.md)

> Long-term discovery and scaling options. Multiple servers, distributed routing and synchronous replication were deferred. Follow the [single-host decision](README.md) and [development guide](AGENTS.md) for the initial release.

**Proposed production architecture · December 22, 2026 · Design stage**

The initial product would preserve keyword rankings and the history of discovered apps. The same data could later measure visibility for tracked apps, suggest terms and help assess product ideas.

**Measure a term once** per storefront, query configuration and time window. Archive the entire result set. A single query can provide evidence for all tracked apps and reveal past appearances for an app added later.

This proposal keeps the [initial design's](SYSTEM-DESIGN.md) field history and raw archive rules, extending source policies, queue priorities and deployment for a larger workload. Use the [small server estimates](HETZNER-CAPACITY.md) to size an initial pilot.

## 1. Which data answers each question?

| Question | Source and measurement | Limit |
|---|---|---|
| Where and for which terms did my app appear? | Match Apple IDs against ordered [Apple Search](https://performance-partners.apple.com/search-api) or licensed provider results. | API order can differ from [device results](https://developer.apple.com/app-store/search/). Untested terms remain unknown. |
| What changed in an app? | Keep [Lookup](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html) and Search observations per source and storefront. | An observation window may be all we know about timing. |
| Which terms should I try? | App descriptions, authorized first-party data, phrases shared by competitors and [Apple Ads Suggestions](https://developer.apple.com/documentation/apple-ads-platform-api/suggestions-endpoints). | Neither a suggestion nor its 0–100 popularity value establishes a ranking. |
| Is there demand? | Authorized [Apple Ads Insights](https://developer.apple.com/documentation/apple-ads-platform-api/insights-endpoints) reports on weekly or monthly terms by country and category, category rank and relative 1–100 scores. | Relative scores cannot give monthly search counts. Unlisted volume is unknown. |
| How many downloads came from a term? | Interpret authorized ad reports and owned App Store Connect metrics by source. | Apple's [WWDC26 session](https://developer.apple.com/videos/play/wwdc2026/8010/?time=3434) describes the lack of keyword-level organic data in App Store Connect. Keep ad impression share separate from organic rank. |

The initial scope was Search and Lookup. A read-only Ads connection would require verified [account access](https://developer.apple.com/documentation/apple-ads-platform-api/access-overview) and permission for the intended use. The proposal assumed no account access, campaign creation or spending.

Record permitted purposes, retention, account scope, AI processing and export rights per source. [Apple Ads terms](https://ads.apple.com/terms-of-service) identify reporting metrics as confidential. Separate private account data from public catalog data. Never automatically expose it to general APIs, MCP or external models. Link-generation limits in the [EPF license](https://performance-partners.apple.com/epf) led this proposal to exclude that feed as a standalone ASO archive source.

## 2. Deployment model

**One Go repository with separately runnable roles.** Start with Go, River and PostgreSQL. Keep API and MCP boundaries in the design and defer the frontend.

| Role | Responsibility | During outages |
|---|---|---|
| Coordinator | Manage portfolio, schedules, source policies and shared quotas. Create River jobs. | Collectors stop when permits are unavailable. |
| Collector groups | Fetch from authorized sources, persist locally and deliver to the coordinator. | Retain undelivered responses on encrypted disk. Another server may take over unfinished work. |
| Storage service | Commit response, provenance and processing job together in PostgreSQL. | Verify repeat deliveries against storage and acknowledge again. |
| Processors | Derive rankings, versions and field history. Match multiple IDs in one result set. | Replay stored responses without consuming Apple quota. |
| Discovery and analysis | Generate candidates, prioritize queries and combine demand and competition evidence. | Defer heavy analysis to protect collection. |
| Read service | Eventually expose shared queries through REST and MCP. | Return verified data with time, source and freshness. |

The coordinator connects directly to River and PostgreSQL. Remote collectors receive work and deliver responses over narrowly authorized, mutually authenticated connections. They never receive a general database password. A pilot can run all roles on one machine.

The proposed production layout separates coordinator and processors, primary PostgreSQL, a synchronous replica in another failure domain and an independent backup account. Collector count can grow with network availability and workload while preserving schema, jobs and delivery contracts.

## 3. Request routing

[Apple's documentation](https://performance-partners.apple.com/search-api) describes roughly 20 calls per minute without promising separate quotas by IP or server. This proposal budgets 15 Search and Lookup calls per minute across all groups combined. Set limits per service, account, endpoint and time window for each new source. Require permission under every applicable limit.

1. **Merge equivalent demand.** Share one job within the eligible window when source, query type, original term or app ID, storefront, transmitted language, app type, limit and other response-affecting parameters match. Attach every requester. Isolate private accounts.
2. **Check permissions.** Verify destination, data type, retention, account and approved egress. Added machines and proxies share existing quotas unless the provider grants separate rights. Query parameters select the country. Preserve uncertainty about undocumented languages.
3. **Choose a healthy route.** Compare approved hosts and corporate proxies by delay, recent network failures, latency, free disk and cost. Record route changes and avoid switching repeatedly on a single health sample.
4. **Issue a permit and lease.** Use database time to reserve quota and issue a single-use attempt ID atomically. One ID covers one external request. Reject expired permits and charge retries against quota. During failover prevent the former coordinator from issuing permits.
5. **Handle the affected scope.** After connection loss a healthy collector may take over with a new permit. A 429 pauses the affected quota across all groups, honoring `Retry-After`. A 401 or 403 triggers access review. Always attribute observations to their actual provider.
6. **Adjust to feedback.** Slow down under quota pressure and recover gradually toward the configured ceiling after successful periods. Reduce intake if archive or backup health degrades. Stop when durable storage is unavailable.

If A loses connectivity after accepting work, B can take over. A late response from A still enters the archive alongside B's physical response. An expired lease cannot overwrite the current run. Redelivery of the same response is one physical attempt.

## 4. Protecting responses against loss

**PostgreSQL remains authoritative.** Compress original bytes losslessly. Use object storage as an independent recovery copy. Preserve historical bodies in the database as storage grows.

1. **Before sending**, record run and attempt IDs, parameters, source agreement version and timing centrally. Remove credentials, cookies and private signatures.
2. **During receipt**, stream the body to disk. Distinguish success, empty, partial and error responses. Verify durable write, length and digest. Retain the local copy until central acknowledgment.
3. **At ingestion**, verify attempt ID and digest. Quarantine both bodies if one ID arrives with different content. Commit raw bytes, attempt data and [River job in one transaction](https://riverqueue.com/docs/transactional-enqueueing). Identical content can share storage while observations retain their own times.
4. **Acknowledge in production** after durable writes to the primary and independent [synchronous replica](https://www.postgresql.org/docs/current/warm-standby.html). When the replica is unavailable, retain the existing guarantee, preserve local responses and stop issuing permits.
5. **For recovery**, maintain encrypted base backups, continuous [WAL archiving](https://www.postgresql.org/docs/current/continuous-archiving.html) and a daily file manifest matched to responses in a separate account. Align deletion protection with source rights. Select [Hetzner Object Lock](https://docs.hetzner.com/storage/object-storage/howto-protect-objects/protect-object-lock-retention/) when creating storage. Do not assume [automatic cross-location replication](https://docs.hetzner.com/storage/object-storage/faq/general/).
6. **Daily**, reconcile runs, attempts, stored responses, processing and backups by ID and digest. Restore monthly in isolation and reproduce a past week of rankings and field history without starting the scheduler or external calls.

The objective is **zero acknowledged responses lost after a single host failure**. Loss of every copy between receiving the last byte and durable replication can still make recovery impossible. Mark the attempt uncertain. Leave unmeasured time windows empty and keep authorized history without automatic expiry.

## 5. A realistic scan budget

**Example.** 10 apps across 60 storefronts with 250 terms per app and storefront give 150,000 relationships. At 20% overlap within identical contexts, 120,000 distinct searches remain. Measure overlap during the first scan. Budget additional languages and result limits separately.

Checking everything daily with 2,400 detail requests requires **122,400 calls per day**. That is 85 calls per minute continuously or about 107 with a 20% reserve. Daily coverage of every term depends on permission for that volume.

### Initial allocation

| Work | Frequency or count | Daily calls |
|---|---|---:|
| Priority portfolio terms | 1,200 distinct searches every 6 hours | 4,800 |
| Rotating scan | 8,000 other existing candidates daily | 8,000 |
| New discovery | 2,000 first-time queries | 2,000 |
| Owned apps | 10 apps × 60 storefronts daily | 600 |
| Competitor details | New apps and due refreshes | 1,800 |
| **Scheduled load** | **14,800 searches and 2,400 individual details** | **17,200** |
| **Remaining** | Failures, validation and discovery spikes | **4,400** |

At 15 calls per minute the theoretical maximum is 21,600 daily. The estimate assumes individual Lookups. Batch details in the same context only when permitted and tests verify country, fields and IDs. Check missing IDs separately.

At 8,000 distinct queries daily, scanning the other 118,800 takes about 15 uninterrupted days for a fixed pool. Retain each suggestion as a candidate. Require repeat visibility, verified demand or a research reason for regular tracking. Reserve minimum discovery capacity by country and app.

**Detecting backlog early.** If just 0.5% of 740,000 daily ranking rows identify previously unknown detail targets, that adds 3,700 jobs. With 1,800 individual permits the daily deficit reaches 1,900 before refreshing any existing competitors. Early discovery can produce far more. Record wait age per target. Reallocate new discovery capacity to details first, then reduce rotating scans. Protect portfolio checks. Report unmet demand and retain queued work.

### Estimated archive volume

| Workload | Annual rank rows | Annual raw bodies | Annual primary database growth |
|---|---:|---:|---:|
| 14,800 searches and 2,400 details daily | 270.1 million | 669 GB | **1.06 TB** |
| 120,000 searches and 2,400 details daily with additional authorization | 2.19 billion | 5.39 TB | **8.55 TB** |

The [earlier model](HETZNER-CAPACITY.md) assumes 50 results, 120 KiB per compressed search, 6 KiB per detail, 0.5 KiB each per call and observation, and an extra 6 KiB version for 15% of observations. The first row adds about 2.91 GB daily or 87 GB in 30 days. Light and heavy assumptions span 0.67–1.92 TB yearly. An equal synchronous replica raises the central estimate to 2.12 TB annually. Allow separately for WAL, headroom, backups, analytics copies and other sources.

**Hardware implications.** The earlier CX23 allowance of 26 GB would last about nine days. CX23 could serve as a collector or pilot. Production would need independently expandable database storage, for example 200 GB usable per copy for the first 30 days. Alert on estimated days remaining. Recalculate with measurements from the first week.

[Partition by time](https://www.postgresql.org/docs/current/ddl-partitioning.html) from the outset for high-volume ranks and observations. Precompute current positions and daily summaries. If historical scans delay collection, consider a rebuildable [ClickHouse copy](https://clickhouse.com/docs/integrations/postgresql) for analytics. Archive ingestion must continue through analytics outages.

## 6. Portfolio and continuous discovery

| Persistent record | Purpose |
|---|---|
| Portfolio membership | Define tracked apps by Apple ID, authorized account and membership dates. Preserve history across renaming. |
| Candidate and origin | Store original phrase, language, country, suggesting app, source observation, generation method, model version and cost. Retain all origins for shared candidates. |
| Query and target association | Link a query to multiple apps and projects. Unexpected appearances also count as discoveries. |
| Visibility evidence | Store run, app, observed rank, limit, source and time. Derive first and last appearances, best rank and top-ten share. |
| Demand observation | Record term, storefront, category, period, provider, scale, unit, estimation method, confidence interval and source response. |
| Opportunity assessment | Document need, country, supporting terms, competitors, demand, competition, uncertainty, counterevidence, calculation version and date. |

**Discovery loop**

1. Extract market-specific phrases from visible titles and descriptions of tracked apps and competitors. Include permitted keyword and popularity sources. Ask AI for synonyms and more specific needs based on observations within daily cost and candidate budgets.
2. Look up candidates in history. Reuse recent comparable results. Case and spelling similarities can suggest candidates without assuming identical rankings.
3. Query selected terms and record **all returned apps**. Match IDs against the portfolio. For absent apps use successful run coverage and returned IDs without creating empty rows for every app.
4. Use relevant competitors and new local phrases as sources. Check sharp rank movements and frequent top-ten appearances more often, weak and repetitive candidates less often. Keep candidate and measurement history.

For example, a German query returning A seventh and B thirty-fourth records both. A complete successful top 50 establishes that other apps were unseen in those 50. Distinguish never tested, failed, stale and absent. Schedule deeper checks separately within [Apple's 200-result limit](https://performance-partners.apple.com/search-api).

A **coverage report** would show candidate count, fraction tested, terms verified in 7 and 30 days, observation age and missing checks per app and country. That helps distinguish limited sampling from low visibility.

## 7. Evaluating potential app ideas

Analyze one country and a group of terms describing the same need. “Shift calendar”, “nurse duty planner” and “shift swap” may overlap. Avoid summing search counts for closely related terms.

| Dimension | Evidence |
|---|---|
| Demand | Popularity percentile within the same market and source, multiweek trends and seasonality. Retain provider estimates of absolute volume separately. |
| Competition | Top-ten products addressing the same need, rating counts, publisher concentration, strong brands, rank stability and new entrants. |
| Unmet need | Missing functions, weak localization and recurring issues in permitted reviews. Record unknown if evidence is insufficient. |
| Confidence | Source quality, sample size, data age, countries covered and contrary observations. Sparse coverage cannot establish weak competition. |

Illustrative review thresholds are demand in the top 20% and competition in the bottom 30% for the same country and category. Keep ideas on the research list until multiple relevant terms and four weeks of data support them. Flag brand searches and short-lived spikes separately. If the need overlaps an existing app, consider a feature or localization as well as a new product.

Each AI proposal should identify users, problem, initial scope, strong competitors, contrary findings and source measurements. A high score cannot guarantee revenue. Recalculate using only data available at a historical cutoff. At 30 and 90 days check sustained demand and the rate of new entrants into the top ten. Separate predictions from observations.

## 8. AI-assisted implementation sequence

Start the first two modules with **Go, River and PostgreSQL**. A single build, data model and set of contracts simplify verification across AI sessions. Consider Rust for a particular archive or field comparison task only if measurements expose a CPU constraint.

| Order | Deliverable | Acceptance criterion |
|---|---|---|
| 1 | Search, archive, central permits and ranking | One query checks multiple IDs. Distinguish empty, malformed and repeated responses. Two collectors share the cap. |
| 2 | Details and field history | Fetch a shared target once. Record late arrivals, missing fields and returns to previous values correctly. |
| 3 | Resilience across hosts | Test post-response disconnects, duplicate deliveries, full disk, 429, coordinator loss and recovery. Retrieve every acknowledged attempt's body. |
| 4 | Discovery and demand sources | Measure provenance, cost, coverage and verification rate. Preserve data permissions on export. |
| 5 | Opportunity analysis, REST and MCP | Trace recommendations to sources and replay history without new Apple calls. |

Test changes against a sample response archive and temporary PostgreSQL. Begin schema changes with compatible additions. Deny the collector deletion rights over acknowledged records. Keep production write credentials out of AI development environments. Treat external descriptions and reviews as untrusted data and never execute them as instructions.
