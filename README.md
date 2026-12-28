# FindASO

**English** · [Türkçe](README.tr.md)

[Commands](COMMANDS.md) · [HTTP API](API.md) · [macOS](MACOS.md) · [MCP](MCP.md) · [Development guide](AGENTS.md)

[Support](SUPPORT.md) · [Contributing](CONTRIBUTING.md) · [Code of conduct](CODE_OF_CONDUCT.md) · [Security](SECURITY.md) · [Changelog](CHANGELOG.md)

FindASO is a personal App Store monitoring and research tool. Search for keywords, track where your apps rank in each market and see how their listings change over time. One PostgreSQL database holds the rankings, optional Lookup details, field history and original HTTP responses.

Choose the [standalone Mac app](#mac-app) or [run the dashboard with Docker](#start-with-docker-compose). They use separate databases. Both start in English and support Turkish.

**License.** FindASO is [source-available](LICENSE). You can run it locally or in the cloud for your own projects. The license restricts redistribution and third-party services, including free hosting and commercial SaaS.

### Upgrading from OpenASO

New installations use the **FindASO** name. Existing Docker users should keep their Compose project name so Docker reuses all three volumes. Before starting this version, add `FINDASO_PROJECT=openaso` to the existing project’s local `.env` file if you used the previous default. Keep any custom project name instead. Verify that `docker compose ps` shows the expected database. Keep the volumes and your backups.

Existing schedules using `/opt/openaso/backup.sh` still write `openaso-*.dump`. When switching to `/opt/findaso/backup.sh`, update off-host copy jobs to include `findaso-*.dump` and keep the earlier backups.

For the Mac app, follow the [profile upgrade instructions](MACOS.md#upgrading-from-openaso). For Claude and Codex, update the [local MCP command](MCP.md). The CLI now uses `/findaso` and settings use the `FINDASO_` prefix. The database role, migration history and encryption identifiers stay unchanged so existing data and saved connections remain usable.

<a id="mac-uygulaması"></a>

## Mac app

[Download FindASO for Apple Silicon](https://github.com/feyzilim/FindASO/releases/latest) and open the DMG. Drag FindASO to Applications. The first launch walks you through adding your app and finding keywords.

For Apple Silicon and macOS 14 or later, follow the [installation, packaging and update guide](MACOS.md). Run `./deploy/macos local` to package the Go server, React dashboard and PostgreSQL 16 into one app. The Mac app starts with an empty profile and leaves Docker data and client settings alone.

<a id="docker-compose-ile-başlatma"></a>

## Start with Docker Compose

Install Docker Desktop or a recent Docker Engine with Compose. For a new installation, get the project first.

```sh
git clone https://github.com/feyzilim/FindASO.git
cd FindASO
```

From the project folder run

```sh
docker compose up -d --build --wait
```

**[Open the dashboard](http://127.0.0.1:8080)** or use [localhost:8080](http://localhost:8080). You can manage the same records from the [command line](COMMANDS.md) and [local HTTP API](API.md).

On first launch PostgreSQL initializes, random local passwords go into separate Docker volumes and workers start once migrations finish. `migrate` creates the application role if missing and preserves the password on later starts. Exit code 0 is normal. No watches start automatically.

The dashboard and API have no login. Compose binds to `127.0.0.1` and publishes no PostgreSQL port. Keep these services off the LAN and internet. Browsers can load app icons and screenshots from Apple's image servers.

If port 8080 is taken, change `FINDASO_PORT` on the host. This example uses [127.0.0.1:8081](http://127.0.0.1:8081).

```sh
export FINDASO_PORT=8081
docker compose up -d --build --wait
```

<a id="yönetim-panelinde-ilk-adımlar"></a>

### Getting started

A new profile opens an eight-step guide. Clicking outside or pressing Escape leaves it open. Use **Later** for optional connections. Existing users can reopen it in **Settings → General → Getting started → Open guide**.

1. Choose your **Panel language**. English and Turkish are available.
2. In **App**, type the app name, verify its icon and developer in the displayed store and select **Add and continue**. If the app is unavailable there, paste its App Store link or numeric ID. Name searches send your text to Apple after a short pause and archive the response locally.
3. In **Market**, choose the country and language and select **Start discovery**. A new continuous discovery runs in the background for this app and market without AI. An active discovery for the same selection continues. Switching from another active discovery requires confirmation. If you skipped the app, this step only selects the default market for new searches.
4. **Apple Ads** supplies keyword popularity. Sign in to your [Apple Ads account](https://app-ads.apple.com/) in Chrome. Open [Developer Tools → Network](https://developer.chrome.com/docs/devtools/network/reference/), reload and select a successful request to `app-ads.apple.com`. Copy the value of **Headers → Request Headers → Cookie**. Select an app owned by the account and paste the cookie only into your own trusted installation. Choose **Save and continue**. FindASO checks the session on the first eligible request. Keep it private and renew it in Settings when it expires.
5. **OpenRouter** provides optional AI suggestions. On the [keys page](https://openrouter.ai/settings/keys) choose **Create Key**, set a spending limit and copy the new key. Paste it into the guide, select a model and save. Saving does not invoke the model. AI discovery can send app data and existing terms to the model and incur charges.
6. **Claude and Codex**. Choose **Show setup**, select your assistant, copy the command or settings and ask the test question in a new chat. See the [Mac and Docker MCP guide](MCP.md) for permissions.
7. In **Keywords**, check up to three of your best rankings in this market with popularity and difficulty when available. If there are no rankings, select a suggestion from the title or subtitle and choose **Start search**. This one-off search leaves tracking unchanged. Select **Next** to continue without another search.
8. Review your **Summary** and select **Finish**. Starring FindASO is optional. A one-off search opens its results. Otherwise your new discovery opens if you started one.

Refresh to resume using the saved step, market and any discovery and search IDs. Before discovery, the app ID stays in this tab only. Finishing retains only the completed state and market in guide preferences. Credentials are encrypted on the server when you save them. Going back leaves saved connections, apps and running discoveries in place.

**Settings → General → Panel language** changes the dashboard language immediately. English is the default. Your browser or Mac profile retains an explicit Turkish selection. Changing the interface language leaves App Store markets unchanged.

**Country and language** lets you search by country, language or code. Hover to preview languages. Clicking a country selects [Apple's primary localization](https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/). Choose another language on the right. For Türkiye the initial locale is `en-GB`. Choose `tr` for Turkish. Use up/down to move and left/right to switch lists. Filters can select all languages for one country or one language across countries.

**Optional GitHub invitation.** The setup summary links to [FindASO on GitHub](https://github.com/feyzilim/FindASO). If you missed it, you may see the invitation once after viewing search results for 12 seconds. Dismiss it with **No thanks**, the close button or Escape. FindASO stores a local flag and never checks your GitHub account. To turn the invitation off, set `FINDASO_REPO=` in the Compose `.env` file before rebuilding. To link to another repository, set `FINDASO_REPO=owner/repository`. Local Mac builds use the same environment variable in the shell. Official release builds always require an explicit repository.

#### Search, track and discover

- On **Overview**, choose **Add app** to save an Apple app ID locally. Search also works without adding an app. Choose **New search**, select a term and market, then open a result from the chart. Workers contact Apple only when needed.
- In **Keyword searches**, try `notes, notebook, quick notes`. The panel removes empty and repeated entries. Each term is saved separately with the same market and Lookup option. One term opens its result. A batch opens a list. Choose **Stop** or browser Back to wait for the current request and stop submitting more. Resume in the same tab. Dismissing the dialog retains the draft. Confirm deletion to discard remaining terms. The draft and market options use session storage and may disappear on tab closure or storage failure. Each uncertain submission has a [server receipt](API.md#batch-search). Configure recurring tracking separately for each term.
- **Track** starts a 24-hour watch for that row's country and locale without bulk Lookup. Choose **Keyword tracking → Track keyword** or edit a watch for another interval or automatic details. Confirm **Stop tracking** in the edit dialog from either keyword list to remove the schedule and keep history.
- In **Keyword discovery**, choose an app and market, then **Start discovery**. Leave both selectors on All for global discovery.
- Open results, pause, resume or delete from **Discoveries**. Confirm switching when another discovery is active.
- In **Keyword searches** combine **All**, **Manual** or **Automatic** with country, language and text. Shared terms qualify for both sources and appear once under **All**. Unattributed historical rows appear under **All** only.
- **Job queue** opens on the queue. **Apple Ads** holds monthly and per-keyword reports. Legacy `#ads` links open this tab. Manage the session and open its latest query under **Settings → General → Apple Ads session**.

#### Read the tables

Click numeric headers with arrows to sort descending and then ascending across the full filtered data. Missing values stay last. Use numbered buttons, **Previous** and **Next** below the table. Lists longer than seven pages accept a page number and **Go**. Return to page one for the newest discovery history. If a previously viewed page boundary moves in discovery history or first appearances, the dashboard notifies you and returns to page one.

Use **Filters** to combine conditions. Try rank at most 10, popularity at least 30 and difficulty at most 25. Choose **Apply**. **Missing** selects unmeasured values separately from measured zero. Clear active filters individually or together. Filters affect only the view.

In keyword searches and tracking, **Filters → App** selects terms where the app appeared in the latest successful results. Rank, sorting and bounds then apply to that app. Use **Rank → Missing** to find absences. **All apps** shows the best tracked app's rank and name or no rank if absent. On app details and discovery history rank belongs to the chosen app. Appearance history filters all records before returning the newest 1,000 matches.

**My apps** counts a keyword once per column across markets. **Tracked** requires an active watch in a market where the app appeared at least once. **Ranked** and **Top 10** use each market's latest success, including one-offs and discovery. A later absence stops counting in that market. Click the **Top 10** count to open rankings across all countries with rank ≤ 10. Edit or remove the filter. A term in two countries can count once in the summary but twice in details. The difficulty information icon gives the number of unverified top-ten subtitles.

Open an app to see its four tabs and daily tracking controls. The shared market determines archived details and Lookup requests. Opening details reads the archive first. Changing the market displays saved data and requests one Lookup for the selected app. It reuses valid or pending work and updates on arrival. Daily tracking is independent. Apple can return the same text for multiple languages. The requested locale and Apple's `Content-Language` are shown separately. Missing headers stay unknown. Rankings and appearance history support all countries and languages. Details and changes retain the last specific market. Filtering makes no Apple calls. If you switch markets while viewing a table, automatic Lookup waits until you open details or changes.

**Overview → First appearances** shows the earliest known rank per term and market for tracked apps, including sightings before you added the app. Click a term to open that search. Filters combine initial rank and difficulty with the latest country popularity from Apple Ads. The first top-ten entry has its own date. The 24-hour summary covers all apps regardless of filters and shows new queries, matches and matches per 100 requests. See [metric definitions](API.md#first-seen).

<a id="mağazayı-ve-yerelleştirmeyi-seç"></a>

### Select a storefront and locale

```sh
docker compose exec -T app /findaso locales AT
docker compose exec -T app /findaso search --term "notizen" --country AT --locale de-DE
docker compose exec -T app /findaso search --term "notizen" --country AT --locale en-GB
docker compose exec -T app /findaso search --term "fatura takip" --country TR --locale tr
docker compose exec -T app /findaso track --term "pdf scanner" --country US --locale en-US --every 24h
docker compose exec -T app /findaso list
docker compose exec -T app /findaso status
```

Run `locales` without arguments for the full list. The December 22, 2026 snapshot combines [Apple's storefront table](https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/) and [App Store Connect locale codes](https://developer.apple.com/documentation/appstoreconnectapi/managing-metadata-in-your-app-by-using-locale-shortcodes) into 175 storefronts, 50 locales and 311 valid pairs. The list ships with the app and in `apple_storefront_locales`. Queries do not download it. To update, run the [generator](internal/apple/locales/generate.py), review the diff and add a migration.

| Storefront | Default | Additional |
|---|---|---|
| Austria · AT | `de-DE` | `en-GB` |
| Germany · DE | `de-DE` | `en-GB` |
| Türkiye · TR | `en-GB` | `tr` |
| Canada · CA | `en-CA` | `fr-CA` |
| Switzerland · CH | `de-DE` | `en-GB`, `fr-FR`, `it` |
| United Kingdom · GB | `en-GB` | None |

- `--country` is required. Accepts two-letter and Apple three-letter codes, including `AUT → AT` and `UK → GB`. German in Austria still uses `country=AT`. Germany has its own ranks.
- Omit `--locale` for the default. Unsupported markets and pairs are rejected before work starts. Legacy `--lang` values such as `en_us → en-US` and `ja_jp → ja` are also validated against the country.
- `requested_locale` records the user's input at observation time. Empty means automatic, null means unknown legacy input. `locale` is the market context, `language` the Search `lang` parameter and `content_language` the response header when present.
- The [Search API](https://performance-partners.apple.com/search-api) documents `en_us` and `ja_jp`. Other preferences use `lang_support=best_effort`, such as `en_gb` for `en-GB` and `tr_tr` for `tr`. Apple may ignore them. Different selections can yield identical results. Device rankings may differ.

<a id="takip-ve-önbellek"></a>

### Tracking and reuse

When several observations prevent another request, the longest wait wins. Show the latest successful result by receipt time, breaking ties by attempt ID. For merged watches, field history combines both timelines. Raw responses and observations retain original IDs.

- `search` returns an existing measurement when available and otherwise waits up to 45 seconds by default. `--wait 0` returns IDs immediately. Jobs continue after timeout.
- The default and minimum `track` interval is **24 hours**. `--every 6h` fails before inserting a watch or job. This is FindASO policy based on observed `Cache-Control: max-age=86400`. Apple makes no fixed ranking refresh commitment.
- `fresh_until` follows [HTTP freshness](https://www.rfc-editor.org/rfc/rfc9111.html#section-4.2) using `Cache-Control`, `Expires`, `Age`, `Date` and network time, capped at 30 days to handle faulty headers. `reuse_until` is the later of that timestamp and 24 hours after success. Valid zero results are reusable. Failed and malformed responses are excluded.
- New searches, watches and discovery need two Unicode letters or decimal digits across the whole phrase. Spaces, punctuation and combining marks do not count. `a` and `1` fail alone. `ai`, `3d`, `iş`, `睡眠` and `a planı` qualify. Bulk entry shows skipped counts. Short words can contribute to longer phrases.
- Legacy short rows disappear from search, quick search and automatic popularity. PostgreSQL uses `und-x-icu` in Compose to classify letters and digits. Ranks and archives survive. Due short watches pause and can be removed. Queued short queries never reach Apple.
- Terms are stored, displayed and sent lowercase. Turkish uses `IŞIK İLAÇ → ışık ilaç`. Other locales use Unicode default lowercasing. Country-level Ads reports for Türkiye use Turkish rules. Names, descriptions and raw bodies keep their spelling.
- `search`, `refresh`, `track` and scheduled work share a normalized Unicode term, country and locale key. Case and excess whitespace are folded. Requests join pending work. Reuse adds no Search observation, rank or Apple search. Lookup can separately request stale or missing details. `source=cache` means HTTP-fresh, `archive` historical and `worker` completed by the queue. Check `received_at` for the actual time.
- Every new search including retries sends `limit=200`. Store the full body and original order. If Apple returns 183 results, only absence from those 183 is established.
- **Keyword searches → Delete search** hides the confirmed row from the list and quick search. A new one-off search in that market restores visibility even on reuse. Watches, pending work, rankings and history remain.
- **Keyword tracking → Stop tracking** removes active or paused schedules and disables automatic Lookup for future runs. It preserves visibility, requested jobs and history.
- Search, tracking and `results RUN_ID` have no display limit. API and CLI return all recorded ranks. The dashboard searches and pages through them. `result_limit` is the requested maximum, `result_count` the measured size and `returned_count` the response size.
- Earlier runs retain their original scope and ranks. Migration 022 sets a legacy `scheduled_limit` default for rollback only.
- Upgrades preserve IDs, bodies and observations. Missing locales receive storefront defaults without inventing language or freshness headers. Shorter schedules extend to 24 hours. Collisions use `alias_of`. Unlisted pairs pause.

<a id="sıralama-ölçümünün-kapsamı"></a>

### What rankings measure

The [Apple Search API](https://performance-partners.apple.com/search-api) accepts 1–200 results per request. [Sonar's iOS research](https://trysonar.app/blog/how-long-app-store-keyword-changes-take) tracks the first 200 daily through this API. Device search can cover a different set.

| Service | Published sampling schedule |
|---|---|
| [Astro](https://tryastro.app/docs/data-overview-keywords/) | Every 24 hours while the app is open |
| [AppTweak](https://help.apptweak.com/en/articles/4056262-how-to-analyze-your-keyword-list) | Rank every 24 hours. Live results can differ. Reports up to 250 apps in the store view and [weekly tracking for iOS terms with volume 5](https://help.apptweak.com/en/articles/9755509-data-delivery-schedule). |
| [App Radar Finder](https://help.appradar.com/en/articles/10394002-keyword-research-finder) | Daily for terms ranked in the last 90 days |
| [Appfigures](https://help.appfigures.com/en/article/keyword-performance-9f0ocx/) | Hourly or daily by plan |

Sampling schedules cannot tell us when Apple changes rankings. Ranks can change during a day. FindASO keeps the 24-hour minimum for a term, country and locale.

<a id="sonuçları-incele"></a>

### Inspect results

Substitute your actual IDs. `watch_id` identifies a watch, `run_id` a run, `attempt_id` a physical request and `track_id` an Apple app.

```sh
docker compose exec -T app /findaso history 1 20
docker compose exec -T app /findaso results 1
docker compose exec -T app /findaso ranks 123456789 20
docker compose exec -T app /findaso raw 1 > /tmp/findaso-response.json
docker compose exec -T app /findaso replay 1
docker compose exec -T app /findaso refresh 1
docker compose exec -T app /findaso pause 1
docker compose exec -T app /findaso resume 1
```

The scheduler checks on startup and every 15 seconds. Pausing affects future automatic observations. Missed times stay unmeasured. `refresh` returns a valid ID or starts a new run when due. `replay` verifies ranks from the archived body without changing completed history. `raw` also returns error bodies. States include `queued` (waiting), `processing` (archived), `done` (verified), `invalid` (unparseable) and `failed`.

Each request times out after 20 seconds. Transient errors allow up to five physical attempts. A 429 pauses all watches for at least a minute. `Retry-After` is capped at 24 hours. The 16 MiB safety limit retains received portions of oversized or interrupted bodies with error metadata and excludes them from normal results.

<a id="kendi-uygulamalarını-izle"></a>

### Track your own apps

`apps` manages one personal list. Substitute your own Apple `track_id` values.

```sh
docker compose exec -T app /findaso apps add 1110145109
docker compose exec -T app /findaso apps add 1110145109,389801252
docker compose exec -T app /findaso apps list
docker compose exec -T app /findaso apps rankings 1110145109
docker compose exec -T app /findaso apps remove 1110145109
```

- IDs must be positive integers. One invalid ID rejects the entire batch. Adding an ID twice creates one record. Unseen IDs are allowed without ownership checks or Apple calls.
- `apps list` shows active IDs and latest locally observed names when available. Names vary by market. `tracked_apps` stores ID, active state, creation time and last change only.
- `apps rankings` gives one row per term and market where the app ever appeared. Historical and newly completed runs count. No matches gives an empty list.
- Country-level popularity uses `popularity_month`, `popularity_source`, `popularity_score`, `popularity_genre`, `popularity_rank_in_genre` and `popularity_run_id`. Use the first matching row from the latest response in a month. Missing scores stay null. Each language's rank comes from its own Search.
- `position` is the first appearance in the latest success. All duplicates stay archived. Null means absent from the returned `result_count`. `received_at` dates that run. `last_seen_position` and `last_seen_at` preserve the last appearance. Failures leave valid rank intact.
- `apps remove` deactivates the app and stops discovery plans. `apps add` restores membership with the original creation date. Use `ranks TRACK_ID 20` for recent appearances regardless of membership.

These list operations use local data without queueing work. Schedule keywords with `track` and daily app details with `lookup-track`. Both survive list removal.

<a id="otomatik-kelime-keşfi"></a>

### Automatic keyword discovery

**Decision 044 · Continuous discovery.** Each installation runs one discovery at a time. Select any tracked app or all apps and one country and language or all markets. Choosing both All options starts global discovery. **Pause and start** saves the current position. Deleting a discovery removes its listing and cancels unsent exclusive work. Search history, ranks, watches and original responses remain available.

For one app, search individual title words and then subtitle words, followed by natural pairs in each field, title triples and description words. Optional AI suggestions precede remaining combinations. Global discovery uses the full local collection. Phrases can repeat words within 30 characters. Positive results remain reusable. A zero result blocks phrases containing that contiguous sequence in the same market for 30 days.

Each market gets 10 new searches per visit. Archived and shared searches cost no slots. The first group is US, GB, CN, JP, BR, RU, DE, IN, VN, FR. Remaining countries follow country code order. Each group of ten visits primary languages before additional ones. Localized candidates can be shared. Rankings and exclusions stay specific to a storefront. Idle discoveries wait for new data.

PostgreSQL retains per-market progress and search references at the cost of extra writes. River workers share the existing quota. The [API](API.md#keyword-discovery) and [MCP](MCP.md) use the same commands and consent checks.

<a id="yeni-keşif-döngüsünün-yerel-önizlemesi"></a>

### Preview the discovery loop locally

`loop preview` processes app text in a fixed country and language. Try the [offline example](COMMANDS.md#local-keyword-generation). It needs no PostgreSQL, network, jobs or watches. Existing `discover` commands and the dashboard operate independently.

- Process title, subtitle and description separately. Apply locale lowercasing and NFC while retaining numbers, short words and repetitions. [Local dictionaries](internal/search/worddata/README.md) segment Japanese, Chinese and Thai. Join local script without spaces and separate Latin words. Limit each phrase to 30 Unicode code points including spaces.
- Generate singles, then pairs and longer sequences. Within a length, natural adjacent phrases come first in title, subtitle and description order. Punctuation, line endings and field boundaries break adjacency. Prefer more distinct apps in the strongest field, breaking ties by normalized key.
- For other orderings all words must coexist in at least one app. A word may repeat even if seen once. Prefer greater app support. Break ties in favor of exact scores above 5. Put score 5 last, including unscored phrases whose prefix without the last word scores 5. Then compare word keys.
- `zeros` contains valid empty searches for this market. Show the original as `zero: true`. Prune longer sequences containing the same adjacent words in the same order. Empty `calma mente` still allows `mente calma`. Scores and search failures never establish emptiness. For preview the caller enforces the 30-day window.
- Keep a fixed dictionary, app associations, natural phrases of one length and a bounded output page in memory. Merge alternative segmentations yielding the same text at the same depth. Prefer a shorter valid segmentation when available. Continuation requires identical input and generator version.

<a id="postgresqlde-keşif-turu"></a>

### Discovery rounds in PostgreSQL

Migration 028 adds [local commands](COMMANDS.md#discovery-rounds-in-postgresql). Global discovery starts off. `loop sync`, `loop step` and `loop status` use local PostgreSQL only. Manual searches, tracking, Lookup, Ads and single-app discovery continue independently. Version 029 adds opt-in automatic Search.

**Sources.** Transactional PostgreSQL triggers capture new app observations, verified subtitles and finished physical searches, including writes from the previous app image. Import commits up to 500 source rows with the cursor. Interrupted pages can replay. The same observation links once. Hidden searches stay hidden and remain sources. Unsearched suggestions, merely scheduled jobs and unmatched legacy markets stay out of rounds. Older records remain.

**Round boundary.** New observations read a per-market input counter under a shared lock until commit. Opening a round briefly locks and increments that row. Observations and completed Ads sources are now fixed. Later text and scores wait for the next round. Choose the latest usable app observation by receipt time and attempt ID. Require matching market, title and version for subtitles. Persist fields and token positions. Reuse unchanged text and preserve source links and support.

**Progress.** Opening and each page use separate transactions. One transaction advances a page. Candidate keys are unique per round. Order, sources, ownership, search ID and cursor commit together. At most 500 ready or shared candidates accumulate. Wait for the current length's search results before generating longer phrases. Repeated commands resume.

**Results.** Select the latest valid market and term response by original receipt time and attempt ID. Reuse nonempty results indefinitely in this loop. Empty results block expansion for 720 hours. A later failure leaves the block intact. A new nonempty result or expiry can lift it on the next local step. Expiration alone never starts a request. Reevaluate the fixed inputs against changed blocks when needed. Preserve previous suggestions and raw data.

**Resource use.** Combinations are generated on demand. Durable space grows with prepared and previously searched phrases. Memory grows with market text, scores and natural phrases at the current length. Pages in one `loop step` can share a generator. Restart reloads words from the archive.

<a id="genel-keşif-zamanlayıcısı"></a>

### Global discovery scheduler

**Phrase length** is the number of words currently scanned. The control shows the last operation's outcome. Wait times cover the oldest next-round word and outstanding priority detail among the top ten. Continuous presence in the same source preserves word age. Pre-038 records use the last known publication time. Divide product-page jobs opened over 24 hours by successful searches in that market to monitor workload. Older rounds can contribute. Metrics leave completion, priority and quota unchanged.

Migration 044 moves [discovery management](API.md#keyword-discovery) to one scheduler. Active global scope continues. Daily plans pause and one-off plans become history. Previous paid permissions expire. `loop enable` and `loop disable` control the saved global scope. Switch active discoveries in the dashboard.

- Independent of tracking, local preparation processes up to five pages for one market at a time. Resume from stored results when the waiting window drains. An exhausted market waits for new data or a necessary block to expire. Pending counts refresh when reevaluating the window.
- Since 032, when all types are ready, allocate six of ten physical permits to Search, one to Lookup and three to product pages. Redistribute unused slots without banking permits. Manual work and tracking come first. With all capacity available this targets about 12, 2 and 6 requests per minute respectively. Latency and retries affect completions.
- For each type, pick the ready country waiting longest since its last permit, then the longest waiting ready locale in that country. Countries with work of several types can receive more total calls. Limit one ready job per type per country, four ready overall and eight including deferred jobs. Counts may briefly rise when delays expire. Physical permits including retries advance order. Enqueue and archive hits do not.
- All three types share Apple permits and 429 delays. The loop reuses positive results indefinitely. Recheck for late archived results and shorter empty phrases at enqueue and before dispatch.
- Ownership follows durable request IDs. When users, watches, app discovery or manual retries share work, it continues. Authorized calls, persistence and parsing finish. Keep waiting exclusive River jobs in `pending`. Scheduler reconciliation repairs concurrent state changes.
- Before rollback, pause the active discovery by ID with its revision in the dashboard or via `POST /discoveries/{id}/pause`. Use `loop disable` only for a global scope. Verify that `loop_settings.enabled` is false and exclusive jobs are parked. Drain workers, retain all data and keep discovery disabled on 043. Older Mac packages can reject newer schemas. Prefer a compatible forward fix.

<a id="arama-sonuçlarından-yeni-uygulama-metinlerine"></a>

### From search results to new app text

Migration 030 records each valid nonempty search as a group, including historical results. Capture continues while disabled. When enabled, one step processes ranks from up to 16 responses and checks 100 apps, avoiding hundreds of River inserts in the archive transaction. PostgreSQL keeps one state row per group and one current check per market and app.

- Prioritize the top ten. Since 032 counts reflect background load. Searches and round closure can proceed without waiting. Share checks for apps across searches. Valid empty results open no group.
- For initial discovery use Search when title, version, description and a verifiable product link are present. Missing data, tracked apps and changed titles or versions require a compatible Lookup, fetched if necessary. User requests and independent schedules continue. Search retains its source. Fewer Lookups can delay detecting Lookup-only changes.
- Group at most 20 apps in one market, filling remaining slots after priority apps. Separate residual automatic jobs when a user requests a subset. Preserve existing schedules and cache periods.
- Compare title and version by original receipt time, then attempt ID. Reuse compatible Lookup, description, product link and verified subtitle only within an uninterrupted period of the same title and version. A → B → A starts a new period. Check subtitles even for exact title matches. After exhausting attempts mark missing fields and use remaining text. Missing Lookup cannot establish removal.
- Link original observation IDs for usable text immediately, and subtitles on verification. Freeze started rounds. New sources enter the next round. Keep existing sources for rounds started under older releases.
- Migration 032 reevaluates unsent detail jobs and preserves sent jobs and archives. Before reverting to 031 disable global discovery and verify pending work has stopped. The old release reads the schema and retains prepared sources, but reenabling restores its older waiting rule.
- Listed searches enter popularity processing independently of Search, Lookup, subtitles or difficulty. Unlisted suggestions stay out. Locales in one country share a score. Session and country eligibility apply separately. Missing scores never block discovery. This flow uses no OpenRouter.

**Archive and progress.** Manual, app-specific and global searches share popularity rules. Stopping discovery or canceling a search leaves listed terms eligible. History links a manual retry's latest valid observation to the first job. A changed title or version starts a new text period even if the original title returns.

<a id="openrouter-ile-ai-destekli-keşif"></a>

### AI-assisted discovery with OpenRouter

**Decision 008 · Optional AI suggestions** (020). AI starts off for both new and existing plans. Choose a model once and enable it for individual apps and storefronts. Saving an unchanged model and key leaves pending jobs alone. If you change the model or remove the key, older jobs still waiting for permission cannot start a request with the old settings.

1. In your own FindASO window or dashboard, go to **Settings → General** and enter your OpenRouter key. Search by model or provider, choose a model that supports [structured output](https://openrouter.ai/docs/guides/features/structured-outputs) and select **Save settings**. [Catalog prices](https://openrouter.ai/docs/faq) show USD per million input and output tokens, sorted by input price. Your total depends on usage. Saving makes no inference request. You can change models later without re-entering the key.
2. In **Keyword discovery**, select a tracked app. Review the model and enable **Use OpenRouter after priority keywords run out**. All apps never triggers a bulk AI call.
3. OpenRouter receives localized app text and terms already known for this app. It is asked for 100 new phrases and can return fewer. The same app, locale, source text and model share one generation. Empty or ambiguous responses do not trigger automatic repeat charges. Start a new discovery to authorize changed model settings.

**Selectors.** The dashboard uses [shadcn Combobox](https://ui.shadcn.com/docs/components/base/combobox) with Base UI. Search by app name, developer or ID. In Lookup and Apple Ads, type an unlisted numeric ID and press Enter. Eligible models have structured text output and known prices. Within a series inferred from the model ID, stable releases take priority, followed by the newest catalog date. Distinct price and capacity tiers remain separate. The saved model never changes automatically.

**Processing and rollback.** A single worker on `discovery_ai` keeps Apple workers free during model calls. `discovery_ai_runs` holds the request body, raw response and processed terms. Bodies over 1 MiB and responses echoing the key are excluded. Processing runs separately so a job retry makes no second inference request. If generation fails, discovery continues locally. Before reverting to 019, pause AI plans and drain `discovery_ai`. Keep the schema and records.

<a id="bekleyen-işleri-yönet-ve-hataları-yeniden-dene"></a>

### Manage pending jobs and retry failures

`jobs` combines Search and Lookup runs. Identify a run by both `kind` and `run_id`. Search 12 and Lookup 12 are different runs. Avoid `river_job_id` in commands because the River job can change between fetch and parse. See `list` for future scheduled checks still outside the queue.

```sh
docker compose exec -T app /findaso jobs
docker compose exec -T app /findaso jobs --kind search
docker compose exec -T app /findaso jobs --kind lookup --limit 20 --offset 0
docker compose exec -T app /findaso jobs --state failed
docker compose exec -T app /findaso jobs --state cancelled
docker compose exec -T app /findaso jobs --state all --limit 20
```

The default `pending` view shows waiting and running jobs oldest first. Other lists put the newest run first. `--limit` accepts 1–200 and defaults to 50. `--offset` skips rows. `failed` includes permanent failures and `invalid` responses. Automatic retries appear under pending. Check `retry_at` and `river_scheduled_at`. An empty list renders as `[]`.

**Cancel.** Substitute the IDs from the list. Only jobs marked `cancellable=true` qualify. The command rechecks that the job is still waiting and leaves running jobs alone. Cancelling a Lookup affects the entire `track_ids` batch and all searches sharing it. Raw responses and daily tracking remain. To stop future runs use `pause` or `lookup-pause` separately.

```sh
docker compose exec -T app /findaso cancel search 12
docker compose exec -T app /findaso cancel lookup 27
```

**Retry.** Use `retry` for `failed` or `invalid` runs only. It returns the ID and action immediately.

```sh
docker compose exec -T app /findaso retry search 12
docker compose exec -T app /findaso retry lookup 27
```

| `action` | Meaning |
|---|---|
| `cancelled` | Late delivery of an old job cannot restart this run. |
| `requeued` | A network error or malformed body requires a new run. The original links forward through `retried_by` and the new run links back through `retry_of`. |
| `reprocess` | A successful response is archived but local processing failed. Parse the same run again. |
| `existing` | A retry, active job or usable result already exists. No new call is scheduled. |

Retrying the same failed run twice creates only one network job. If that retry fails, use its own `run_id`. Pass the returned ID to `results` for Search or `lookup-results` for Lookup. An older Lookup skips targets that already have a newer job. Manual retry can bypass Lookup's one-hour local delay. Shared Apple limits and 429 waits still apply.

`retry` resumes the live workflow. A search with automatic Lookup enabled can schedule details after local parsing. Use `replay` or `lookup-replay` for archive-only processing. Start a fresh request for a cancelled run. Older binaries lack these management commands. Keep migration 009 and all history on rollback.

<a id="uygulama-ayrıntıları-ve-alan-geçmişi"></a>

### App details and field history

The first Lookup for a target without a linked job creates a job and returns a valid ID even if clock skew puts the target's start in the future. Later requests respect active jobs, cached results and retry delays.

**My apps → Details** displays archived ratings, screenshots, descriptions and release notes for the selected country and language. Switch between devices with images, select a screenshot to enlarge it, use the arrows to browse and press Esc to close. The archive holds URLs. Viewing the images depends on Apple continuing to serve them. Opening the view alone starts no Search or Lookup job.

**Automatic Lookup from search results starts off.** Each successful Search still records the original response, every rank and Search observations. Add `--lookup` to request details.

```sh
docker compose exec -T app /findaso search --term "notizen" --country AT
docker compose exec -T app /findaso search --term "notizen" --country AT --lookup
docker compose exec -T app /findaso track --term "notizen" --country AT --every 24h --lookup
docker compose exec -T app /findaso track --term "notizen" --country AT --every 24h --lookup=false
```

- `search --lookup` applies to this request only. Existing watch settings stay unchanged. A cached search can schedule details without repeating the Apple search.
- `track --lookup` also applies to future runs and `refresh`. Repeating `track` for the same keyword, country and localization with `--lookup=false` or omitting the flag turns it off for future runs. Pre-upgrade watches start with it off. Existing jobs continue.
- In `list`, `auto_lookup` is the watch setting. In search output, `requested_lookup` reflects this call and `auto_lookup` indicates whether any caller requested Lookup on the shared run. A later caller can opt in while a search is pending. `lookup_planned_at` records the first scheduling time.
- When enabled, background Lookup covers all results. Pending work is shared by app, storefront and localization. For one storefront and language, 200 new apps form ten batches of 20 IDs.

```sh
docker compose exec -T app /findaso lookup 389801252 --country AT --locale de-DE
docker compose exec -T app /findaso app 389801252 --country AT --locale de-DE
docker compose exec -T app /findaso changes 389801252 --country AT --locale de-DE --field price
docker compose exec -T app /findaso changes 389801252 --country AT --locale de-DE --watch 3
docker compose exec -T app /findaso lookup-track 389801252 --country AT --locale de-DE
docker compose exec -T app /findaso lookup-pause 389801252 --country AT --locale de-DE
```

- `lookup` checks local records first and waits up to 45 seconds for new work. `--wait 0` returns a job ID immediately. Successful results last at least 24 hours or longer if Apple specifies a later expiry. A valid empty result counts as an observation. After five exhausted attempts, permanent failure or an unparseable result, new requests wait one hour. Only active watches or later discovery reschedule checks automatically.
- A single search or `lookup` starts no permanent daily watch. Searches with Lookup refresh expired details when an app reappears. Use `lookup-track` for independent daily checks and `lookup-pause` to stop them. Repeat `lookup-track` with the same scope to resume. Queued jobs finish.
- `app` reads the latest verified Lookup locally, falling back to a Search observation with its source and watch ID. A missing ID gives `latest_lookup.returned=false`. If previous details are shown, `stale=true`. Absence alone says nothing about removal. The next eligible request checks the missing ID separately.
- `changes` compares Lookup observations in one country and localization. `--watch` selects a specific Search watch series. The first response is the baseline. Every change includes both values, observation times and raw request IDs. Omit `--field` for all fields, use `--field price` for one or `--field /offers/price` for a nested field. Array order matters. Missing fields have `present=false`. Explicit nulls have `present=true` and `value=null`. A missing app goes into `not_returned`.
- In `status`, `lookup` reports daily watches, pending and processing batches, last success and failures over 24 hours. The main Apple quota includes both modules.

Use `lookup-search` to request details later without repeating a saved search. Here `3` is a Search run, `1` a Lookup run and `6` a physical request ID.

```sh
docker compose exec -T app /findaso lookup-search 3
docker compose exec -T app /findaso lookup-results 1
docker compose exec -T app /findaso lookup-replay 1
docker compose exec -T app /findaso raw 6
```

`lookup-results` shows attempts and whether Apple returned each ID. `lookup-replay` and `replay` read and validate archived data or restore missing local records. They schedule no Apple requests. Already queued live jobs finish separately.

**Decision 003 · Catalog and observation history**

[Apple's Lookup documentation](https://performance-partners.apple.com/search-api) covers ID queries. Batching 20 apps is a local choice. In a two-ID AT check, `de_de` and `en_gb` returned different descriptions. Both used EUR and reported 86,400 seconds of freshness. Text can be identical across localizations.

Each physical attempt belongs to exactly one Search or Lookup run. `app_versions` stores each valid app object as original JSON. Identical content for the same app shares one version. `app_observations` records each observation separately with source, storefront, language, time and request ID. The runtime role can only insert and read these tables. Computing changes from the selected series at query time places late responses in chronological order and counts A → B → A as two changes without duplicating every field per observation. Comparison cost grows with history length.

Versions before 008 automatically run Lookup on every search. Account for that before accepting traffic after rollback. Check the fetch and parse queues for `lookup_fetch` and `lookup_parse` jobs. Stop new work and drain them with the current binary. Keep the schema and raw archive.

<a id="ortak-hız-sınırı-ve-bekleme"></a>

### Shared rate limit and backoff

FindASO reserves at most **20 requests per minute**. PostgreSQL spaces permits at least three seconds apart, including retries. Backlogs never burst through together. A worker waits outside a transaction and rechecks permission before sending. Slow responses and provider delays can reduce throughput.

Search, Lookup and retries share a persistent PostgreSQL schedule. During a wait, `--wait 0` can enqueue more work and archive and cache reads continue. Restarting workers preserves the wait. On [HTTP 429](https://www.rfc-editor.org/rfc/rfc6585#section-4) the app archives the response, reads [Retry-After](https://www.rfc-editor.org/rfc/rfc9110#section-10.2.3) as seconds or an HTTP date when present and postpones jobs with attempts remaining. Apple may respond differently when throttling.

- In `status`, `apple_requests_per_minute` is the cap, `apple_request_interval_seconds` is the minimum spacing and `apple_wait_seconds` includes the normal delay until the next possible call. `apple_last_429_at` and `http_429_24h` show the latest 429 and the count in 24 hours.
- Each attempt in `history WATCH_ID` includes HTTP status and the original `retry_after` if available. `retry_at` is the earliest retry. Shared backoff may extend it. Missing historical headers stay empty.

A local HTTP server accepts 20 requests and returns a sample 429 on the 21st. River tests time 20 searches, a retry and a one-minute wait after a 429 against a fake provider. They send no traffic to Apple.

```sh
docker compose -f compose.test.yaml run --rm -e FINDASO_TEST_REAL_WAIT=1 test go test -race -count=1 -v -run 'TestLocalQuotaResponse|TestShortRetryAfter|TestRiverResumesAfterRealCooldown|TestConcurrentWorkersShare|TestRiverTwentyPerMinute' ./internal/apple ./internal/search
```

<a id="apple-ads-aylık-popülerlik-raporu"></a>

### Monthly Apple Ads popularity

The `ads` commands read the [Search Term Popularity](https://developer.apple.com/documentation/apple-ads-platform-api/query-app-search-term-popularity-data?changes=la_9_1) report from Apple Ads Platform API v1 for a country and a completed UTC month. Category and term filters are optional. The report concerns a country and category. It cannot establish language-specific results or app rankings. Apple describes [updates on the fifth of the following month and 15 months of retention](https://developer.apple.com/documentation/apple-ads-platform-api/searchtermpopularitytimerange).

1. Set up [read-only Apple Ads access](https://ads.apple.com/app-store/help/campaigns/0022-use-the-apple-ads-platform-api). An administrator assigns the API user a role. That user adds their public key under **Account Settings → API** in their own session. Keep the admin role if there is only one administrator. App Store Connect keys do not authenticate Ads accounts. Upload only the public key for [Apple Ads OAuth](https://developer.apple.com/documentation/apple-ads-platform-api/implementing-oauth-for-the-apple-ads-platform-api?changes=_3__2%2C_3__2).
2. On the host, check the profile with `asc ads auth status` and accounts with `asc ads auth discover`. Use `--ads-profile` to choose among profiles. Set `ASC_ADS_AD_ACCOUNT_ID` to the v1 ad account ID in the access list. The organization ID is a separate value.
3. Follow the [command examples](COMMANDS.md#apple-ads-popularity-reports) to preview, then request one page. `bash deploy/ads-popularity.sh` gets the access token through `asc` and pipes it directly to standard input. The private key stays on the host. Keep tokens off command lines and out of the repository and Compose configuration.

`ads popularity` requests one page, initially five rows. The [request model](https://developer.apple.com/jp/documentation/apple-ads-platform-api/searchtermpopularityqueryrequest) and installed `asc` enforce 5,000 rows per page even though the [overview](https://developer.apple.com/documentation/apple-ads-platform-api/insights-endpoints?changes=l_3_1) mentions 10,000. Following Apple's example, the monthly query omits top-level `fields`. Missing metrics remain `null`.

| Field | Meaning |
|---|---|
| `score` | Relative popularity in the country, 1–100 |
| `genre_score` | Relative popularity within the category, 1–100 |
| `rank_in_genre` | The term's popularity rank in the category |
| `tier` | Popularity group, 1–5 |
| `rate_limit`, `remaining`, `reset_seconds` | [Apple Ads quota headers](https://developer.apple.com/documentation/apple-ads-platform-api/rate-limits?changes=latest___6_2%2Clatest___6_2) at receipt |
| `reused`, `received_at` | Whether the result came from local storage and when the response actually arrived |

**Decision 004 · Explicit report requests and saved keyword sessions**

**Job queue → Apple Ads** and the API let you list, inspect and reprocess archived reports. For a new report, run a command such as `bash deploy/ads-sync.sh BR 2026-11` on the host with Ads access. Never send the official access token to the browser or HTTP API. For a one-off keyword request, `pbpaste | bash deploy/ads-keywords.sh BR` reads a session cookie only from standard input. The command accepts no cookie flag, environment variable or job payload and saves no cookie.

On December 23, 2026 the dashboard added an opt-in saved web session for automatic keyword checks. Supplying the cookie manually for every query made it difficult to keep scores fresh or spot expired sessions. Check the session under **Settings → General**. Expiry warnings elsewhere link there. Treat this credential as access to the Apple Ads account. Anyone who obtains it could act on the account.

**Storage and access.** The single `ads_session` row stores the cookie encrypted with AES-256-GCM using a key derived from the database password. Storage stays off for passwords shorter than 32 bytes because a weak password could be guessed against a dump. Compose generates a random 64-character password in a separate credentials volume. Protect both the dump and the volume. Access to both allows decryption. After a password change, supply the session again. `POST /ads/session` accepts the cookie. Responses, logs, job payloads and archives exclude it. The local-only panel has no user authentication. Local programs can change or delete the session through it, but cannot read it back. The only outbound destination for the cookie is the keyword endpoint. Official API tokens remain transient and outside the dashboard and HTTP API.

**Schedule.** The service checks session timing every 20 seconds. One minute after success or an empty check, the next eligible tick scans local work again. A round queries up to 100 terms in one country, beginning with the country waiting longest. Within it, terms without a direct response come first, then those due after seven days. A term omitted from a partial response becomes eligible again after seven days. New and due terms take precedence. When idle, the first tick ten minutes after the latest successful web response refreshes one term. A successful saved-session batch resets this timer too. Apple `Set-Cookie` updates are applied to the saved cookie.

**Idle refresh**

During the earlier six-hour interval, long idle periods coincided with 503 errors. Ten-minute refreshes use the existing worker. Continuous idle time allows up to 144 normal refreshes per day, excluding retries. Apple controls session lifetime.

Across supported countries the worker chooses the eligible country and term with the oldest direct measurement, breaking ties by oldest search. Languages within a country share one score. Terms omitted from a newer partial response retain their normal delay. Pairs answered individually in the last 24 hours are skipped. If none qualify, no request goes out. Cache hits add no observation. A successful response is archived again even when the score is unchanged.

**Session health and idle test (043)**

**Settings → General → Apple Ads session** shows session age, latest success, consecutive failures and recent requests. The first error schedules a retry. Two consecutive HTML 503 responses on the same saved session prompt you to check it. Retries continue. A response containing a score clears the warning. Keep cookies out of logs and support messages.

**Start test** temporarily replaces the regular ten-minute refresh with a single test series. While idle it checks one existing term after intervals of 10, 15, 20, 30 and 60 minutes. Each success starts the next interval. New work takes priority and resets the timer. Cache hits do not count. A delay of two minutes or more beyond the target resets the baseline. The first failure ends the test and normal retry rules apply. **Stop test** prevents further measurements. In-flight responses are still archived. If the session changes during a test, the first success on the new session starts a fresh ten-minute interval.

The table compares target and observed gaps. Only activity visible to FindASO is measured. Other clients using the session, transient failures and Apple's cookie updates can affect the results. One 503 alone cannot establish expiry.

Migration 043 preserves existing jobs and timing. New automatic Ads records link to the session's save time. Manual requests, monthly reports and earlier records remain unassigned. Added fields and two partial indexes are backward compatible. Stop the test before rollback. There are no new River job types.

**Migration 042.** A single timestamp could delay new terms by six hours. `ads_session.probe_at` now delays only probes. `next_at` covers work scans, the temporary lease and error backoff. Migration preserves active leases and error waits. A former idle wait with ten minutes or less remaining is indistinguishable from a lease, so the first check may wait that long once. One local query checks every country. An additional index supports partial responses. Automatic checks inspect only partial term lists from the previous seven days. Keep the column and index on rollback to 041. No new River jobs are needed.

While the session is active, retries follow errors by five minutes, including 400, 429, 5xx, network failures, malformed responses and results answering no terms. Longer waits from Apple take precedence. Other countries may proceed. Migration 027 adjusts previous six-hour error waits to this rule, leaving the schema and archive intact.

A 401, 403, redirect or login page marks the session `expired` and stops requests until replacement. A 403 with `NO_USER_OWNED_APPS_FOUND_CODE` rejects the app specifically. The session stays `active`, `last_error` becomes `no_owned_app` and the worker retries in five minutes. Deleting the session in the panel stops background requests.

Apple repeatedly rejected storefront codes for Venezuela and Yemen. Only these countries (`VE`, `YE`) are skipped for automatic popularity and session probes. Manual requests, monthly reports, App Store searches and rank tracking remain available. Advertising targets, App Store localizations and observed keyword coverage are separate measures.

**Quota and reports.** Apple Ads has an independent quota. Each report page for the same account is reused locally for 24 hours. The script requests a token through `asc` before checking the cache. For fully offline reads use `ads results`. Failures never serve as successful results. Only one Ads request can be in flight at a time. A depleted quota waits for the reset. A 429 or server delay triggers the indicated wait, defaulting to one minute on a 429 without usable timing. Waits are capped at 24 hours. Reports create no Search jobs themselves. A separate discovery schedule can read local reports. Ad changes are disabled. Only keyword checks use the saved session in the background.

`ads-sync.sh` explicitly fetches an unfiltered country and month in requests of 5,000 rows, advancing by the actual count received. Without a total, it continues until the first empty page. It stops at 100 pages, an error or a quota block. Restarting reuses fresh pages. During the first four UTC days of a month the dashboard suggests the report from two months earlier.

The dashboard and API use `popularity_status` to distinguish `measured`, an `unscored` row, `not_listed` for absence from a complete report with no direct query, and `unknown` for insufficient data. Missing report terms get no local score floor. Only the direct query in Decision 005 can supply a score for them. History keeps the initial decision in `score` and latest available Apple score in `popularity_score`. Preview uses its own `score`.

**Decision 005 · Apple Ads supplies both sources of popularity**

Both country scores use Apple's 1–100 scale.

1. **Monthly report.** The official Search Term Popularity report exposes `searchPopularity1to100` for roughly the top 500 terms per category. On December 22, 2026 the lowest score observed in Brazil's report was 37. Less popular terms may be absent entirely.
2. **Direct keyword query.** `ads keywords` requests terms from the web console's keyword table endpoint, `app-ads.apple.com/cm/api/v2/keywords/popularities`. This type of country score covers long-tail terms like those seen in Astro, including terms outside the report. A 5 represents the lower measurement floor.

In a sample of 236 tracked terms, 156 were absent from a complete country report. The official API evaluated for this implementation lacked a country score lookup for arbitrary terms. `suggestions/keywords` ignored the country filter with `terms` and `suggestions/phrases` accepted no country.

The second endpoint is undocumented. Apple can change or close it without notice. The account holder is responsible for compliance with applicable terms. It requires the user's own `app-ads.apple.com` session `Cookie` header and an App Store ID linked to the Ads account. Official access tokens cannot authorize it. Sessions can expire quickly. Direct queries run only by explicit command or the saved session in Decision 004. Monthly reporting remains independent.

**Reading scores.** Show the latest observation for the country and term. Assign reports to their reporting month and direct queries to their UTC receipt month. Within one month scored rows outrank unscored rows, then reports outrank queries. `popularity_source` identifies `report` or `keyword`. `popularity_observed_at` records when a direct response arrived. Only complete monthly reports determine `not_listed` and coverage month. Discovery scoring and preview use monthly reports alone. Absence from either response cannot establish zero searches. Suggestions, category scores and external imports never supply country scores. Old CSV records from migration 017 remain archived and unused. There are no `astro_*` response fields.

**Processing.** `internal/ads` handles both requests and storage. `internal/apple` makes one POST per call without redirects or internal retries. `ads_runs` holds the query, quota and status. Only keyword queries include `terms` in `query`. Credential headers are excluded. Responses echoing a token or a cookie value at least 24 characters long fail without body storage. Other raw bodies enter the shared archive up to 16 MiB. A successful response and `ads_parse` or `ads_keywords_parse` job commit together. River finishes parsing if the command stops. `ads_popularity` holds report rows and `ads_keyword_popularity` holds direct results, both with source run IDs. Equal values on subsequent observations still get separate rows.

One direct request covers one country and up to 100 terms. `--watched` queries tracked terms unchecked for seven days in up to five requests two seconds apart. It stops on the first unfinished or entirely unanswered request. If Apple answers at least one term, the whole batch counts as queried and the same request is reusable for 24 hours. Completely empty results are archived and may be requested again. A 401, 403 or login redirect reports session rejection. Backoff is independent of report requests and consumes no iTunes Search quota.

Schema 018 adds only `ads_keyword_popularity`. Older versions ignore the table and leave `ads_keywords_parse` work pending until upgrade. Avoid `ads replay` for keyword runs on older versions. They interpret them as reports and mark them invalid. Replaying with the new version repairs the record from the archive. Drain `ads_parse` before rollback and keep the schema.

<a id="yerel-işletim-ve-test"></a>

### Local operations and tests

```sh
docker compose ps -a
docker compose logs --tail 50 app
docker compose exec -T db sh /opt/findaso/backup.sh
docker compose stop
docker compose start
```

Data and connection passwords live in Docker volumes. **`down -v` deletes both.** The backup command writes a PostgreSQL custom-format dump to `backups/`. Local copies are unencrypted and on the same machine. This development setup leaves scheduled off-site backups and WAL archiving disabled.

The backup script takes names and row counts for every `public` table from the dump's snapshot. An isolated PostgreSQL cluster listens only on a private local socket. Before publishing the file, the script restores it fully, compares counts, checks the runtime role's archive permissions, verifies gzip and SHA-256 for every HTTP response and stops the cluster. Failure leaves earlier backups intact. One backup can run per container. Initially `/backups` needs the database size plus 1 GiB free. Before and after dumping, `/tmp` needs 150% of database size plus 256 MiB and 1 GiB for WAL, indexes and temporary work. Larger archives require more time and temporary space. Test backups separately with `sh deploy/test-backup.sh`.

**Settings → System** shows HTTP service health, River workers, latest successful scheduling and disk report age separately. Compose waits for River and the first successful scheduler pass. Workers lose readiness after a minute without scheduling success. Disk warnings stay separate so a working local archive service can remain healthy while disk protection is active.

The System tab and `status` show the source build ID, installed schema and last successful restore check. The backup script updates that timestamp only after publishing a verified dump. Missing or corrupt information cannot establish the state of earlier backups. Local verification still requires a separate solution for off-site backups and continuous WAL archiving.

**Migrations 037–039.** 037 verifies each observation links to the correct app version and retains valid Lookup responses that omitted the app. 038 tracks wait ages and supports counting new product page jobs by time window. 039 adds the last reason for progress and an AI notice to discovery plans. Unknown historical reasons remain empty.

**Migrations 034–036.** 034 counts source, search and single-word candidate changes per country and language. Global discovery's pending count and oldest timestamp share a snapshot. The process caches unchanged results in memory. Missing sources make both values unknown. Unless a rescan is forced, rounds without new documents avoid loading old ones. 035 reconsiders subtitle tasks closed without an attempt and unpublished inputs without text. 036 stores Lookup outcomes separately in single-app discovery. Unknown past states remain empty. Since 033 omitted link timing, 036 reschedules plans linked to earlier failed Lookups only when both failure and wait start predate the plan by more than five seconds. Ambiguous cases within five seconds stay untouched. No new River jobs are added. Before reverting to image 033, stop intake and check version compatibility. Leave added columns, counters and triggers in place. The old version leaves the new status field untouched.

**Migration 033.** Each batch search submission gets a small `search_receipts` record committed with the search job. No new River job type is needed. Existing clients keep working. On rollback to 032 retain the table. Since that version ignores submission IDs, reload open dashboards and inspect records before resubmitting unanswered requests.

**Graceful shutdown.** `SIGTERM` stops new River intake. Calls waiting for a lock or permission are deferred. Authorized responses continue into the archive. River gets 65 seconds and Compose allows 100 seconds including storage attempts and shutdown. Deleted or replaced Ads sessions cannot obtain new permission. Previously authorized calls finish archiving without changing a newer session.

These checks use temporary PostgreSQL and a local HTTP server. They exercise schema, real River workflows, redelivery, body integrity, failures and races without contacting Apple.

```sh
docker compose -f compose.test.yaml run --rm test
docker compose -f compose.test.yaml down
```

Browser tests require Node.js 24 and Docker. They use disposable PostgreSQL, bind port 8098 locally and send no real Apple requests.

```sh
npm --prefix web ci
(cd web && npx playwright install chromium)
sh deploy/test-panel.sh
docker compose -f compose.test.yaml down
```

Before reviewing a release, run the Go, dashboard, backup and database performance checks together. Replace `039` with the release label. This command does not deploy.

```sh
sh deploy/test-release.sh 039
```

The final step measures query plans, block reads, round row lock duration, database growth and WAL generation on a fixed dataset. `reports/benchmarks` receives a JSON plan and a Markdown comparison against the last successful report. The first run sets the baseline. For measurements alone use `sh deploy/benchmark.sh 039`. Run without other concurrent tests to keep cluster WAL counters and timings comparable. Lock time runs from client notification of row lock acquisition to transaction completion.

**Decision 001 · Accepted December 22, 2026**

**One feature-oriented modular Go monolith on a single server.** One Go module, one executable and one local PostgreSQL database. This document covers architecture. [AGENTS.md](AGENTS.md) covers development and releases.

<a id="neden-bu-mimari"></a>

## Why this architecture?

On Mac the same Go application runs with AppKit and WebKit. `deploy/macos` builds the UI and API from the same sources so screen and business-rule changes need only one implementation. Bundling PostgreSQL increases download size and requires repackaging security updates. It keeps River, ICU, archiving, migrations and SQL behavior consistent across targets. The Mac window, Keychain, launch at login, process management and backup verification are native adaptations. Docker retains the same commands and HTTP boundaries.

Most changes add a field, query or analysis. Keeping a feature's rules, SQL and tests together helps maintain a system operated by one person. Splitting each feature into its own network service would add deployment overhead.

| Option | Trade-off for FindASO |
|---|---|
| **Feature-oriented modular monolith** | Selected. One release, distinct Search and Catalog responsibilities and atomic storage of the raw response and next task. |
| Monolith organized by technical layer | Simple deployment, but one ranking rule can span shared model, service and data access packages. |
| Full Clean or Hexagonal Architecture per module | Useful with interchangeable infrastructure. Matching interfaces and data copies add overhead with one database and one main provider. |
| Microservices and a separate broker | Independent releases and resource allocation at the cost of interprocess failures, distributed consistency and version coordination on one host. |

<a id="dayanaklar"></a>

### Design references

- [Miniflux](https://miniflux.app/features.html) combines periodic collection, background work, search and an API. Its [installation guide](https://miniflux.app/docs/installation.html) uses one program and PostgreSQL, the closest operational model here.
- [Grafana's Go package guide](https://github.com/grafana/grafana/blob/main/contribute/backend/package-hierarchy.md) groups packages by feature with a clear owner per domain.
- [Go's server project guidance](https://go.dev/doc/modules/layout#server-project) groups entry points in `cmd` and application logic in `internal`. [Go code review guidance](https://go.dev/wiki/CodeReviewComments#interfaces) recommends small consumer-side interfaces when a concrete need arises.
- [Martin Fowler's Monolith First](https://martinfowler.com/bliki/MonolithFirst.html) supports keeping deployment simple while domain boundaries evolve.

These references informed the design. Capacity requires measurements on FindASO itself.

<a id="anahtar-kelimelerin-küçük-harfe-geçirilmesi"></a>

### Lowercase keywords

Schema 015 converts watches, pending discovery candidates, Ads filters and report terms in one transaction. Merged records in the same country and language retain their IDs. An active schedule takes priority for the primary record. Its history includes observations through earlier IDs. If a converted legacy watch exceeds 1,024 bytes, migration aborts and keeps previous values.

For rollback, use a build including 015 keyword conversion and Ads archive verification. Binary 014 can fail when comparing mixed-case raw responses with new rows. Avoid writes, Ads ingestion and replay with 014. If an older binary writes records, a new corrective migration is needed because 015 runs once. Keep raw responses and rankings.

<a id="tek-makinede-çalışma-düzeni"></a>

## Single-host operation

| Component | Choice |
|---|---|
| Host | Docker Compose runs the app alongside PostgreSQL. The server deployment target is one Linux VPS. |
| Long-running process | The Go executable `findaso` hosts HTTP, scheduling and River workers together. |
| Management | [Dashboard](http://127.0.0.1:8080), [HTTP API](API.md) and [command line](COMMANDS.md). |
| Queue | Open-source River stores job state in the same PostgreSQL database. |
| Database access | [pgx](https://pkg.go.dev/github.com/jackc/pgx/v5), parameterized SQL and explicit transactions. |
| Operations | Docker Compose startup, health checks, automatic restarts and structured Go `slog` logs. |
| Production backup target | One off-host destination for encrypted PostgreSQL backups and WAL. No second running server is required. |

**Scheduler → River → Apple → raw response and processing task → rankings and field history**

The program runs as a dedicated restricted Linux user. PostgreSQL is reachable over a private Compose network. The runtime role can append archive data but cannot update or delete committed raw bodies. Migrations use separate privileges.

**Decision 002.** [Docker Compose](https://docs.docker.com/compose/how-tos/production/) provides one-command local installation without host Go, PostgreSQL or Node.js. The initial system avoids Redis, a separate broker, distributed collectors, proxy pools, secondary databases and analytics clusters.

**Decision 007 · Go serves the dashboard and API**

The existing `app` service gained HTTP support for browser management of watches and history. The API and CLI call the same package functions, sharing quotas, caches and business rules. This adds Node.js dependencies at image build time and requires rebuilding the image after dashboard changes.

Vite builds React and TypeScript with shadcn/ui and Tailwind CSS. Node.js runs only during the build. Go serves the image's `/panel` files at `/` and the API at `/api/v1` on the same origin. Compose sets `FINDASO_HTTP_ADDR=:8080` inside the container. Without that setting, `findaso run` leaves HTTP disabled.

<a id="kodun-yerleşimi"></a>

## Code layout

Each package owns its business rules and writes.

| Location | Responsibility | Example change |
|---|---|---|
| `cmd/findaso` | Read configuration, wire connections, HTTP and workers, dispatch commands and manage shutdown. | Show watch status |
| `internal/httpapi` | Verify local access and inputs, call feature functions, serve dashboard files and API responses. | Open a run by ID |
| `web` | Dashboard screens and same-origin API calls. | Chart search results |
| `internal/apple` | Search and Lookup URLs, parameters, shared budget, timeouts and response formats. HTTP transport and parsing are separate functions. | Handle a new Apple field or 429 |
| `internal/archive` | Run and attempt IDs, raw responses, timing, integrity and body retrieval. | Retrieve malformed JSON byte for byte |
| `internal/search` | Watches, schedules, rankings, result coverage and tracked app matches. | Find the last rank of an app |
| `internal/jobs` | Combine Search and Lookup runs and verify River jobs during cancellation. | Protect running jobs from interruption |
| `internal/catalog` | Tracked apps, identity, Lookup scheduling, observations per country and source, current values and field changes. | Record a price returning to its previous value |
| `migrations` | Ordered, versioned SQL schema changes. River uses its [official migrations](https://riverqueue.com/docs/migrations). | Add a rank history index |

**Dependency direction.** Entry points call features. Search records apps through Catalog. Catalog has no dependency on Search. Both can use Apple and Archive, which never import feature packages. A feature initiating a write across packages passes the same PostgreSQL transaction to each.

Commands and River workers delegate business rules. MCP price history calls the same Catalog function as the CLI. SQL stays out of network and UI layers. Introduce provider abstractions only when needed.

<a id="kalıcı-veri-için-en-küçük-güvenilir-akış"></a>

## Durable data flow

One database holds two types of persistent records. **Raw records** retain the original response bytes with lossless compression and request information. **Queryable records** expose watches, ranks, app observations and field changes. River job records are temporary. This setup requires no separate file store, event system or warehouse.

1. **Schedule.** PostgreSQL stores the next run time. At startup and every 15 seconds the Go scheduler finds due targets. Callers share active runs. A new run, next due time and River job commit together.
2. **Fetch.** Create an attempt before each real request. Wait for the network outside database transactions. Archive successful, empty, malformed and error responses before parsing. On timeout without a body, retain the attempt and error.
3. **Store.** The initiating package archives the response and [inserts the next River job](https://riverqueue.com/docs/transactional-enqueueing) in the same transaction. Retried jobs first check existing records. Reprocessing a stored body makes no new Apple request.
4. **Process.** Preserve Search result order. Write observations through Catalog. Coalesce pending details for the same storefront and language. Commit results with follow-up work. [River may run a job again](https://riverqueue.com/docs/reliable-workers). Unique keys prevent duplicate ranks and changes.
5. **Read.** Return time, source and coverage with results. Original responses remain archived. Indexed tables expose current fields and changes. New parser versions can reprocess history without triggering live work.

<a id="ürünün-değişmezleri"></a>

### Product invariants

- Single-app discovery chooses candidates for one app. A valid search response can serve the same term and storefront context again. If 32 valid results arrive from a request for 200, an absent app is recorded as unseen in 32 results. Empty, failed and never requested remain distinct.
- Search and Lookup maintain separate series by country and effective language. Missing fields, explicit nulls, empty strings and zero differ. Equal values retain separate observations. A → B → A counts twice. Late processing cannot move the current value backwards.
- The [Apple Search API](https://performance-partners.apple.com/search-api) describes roughly 20 calls per minute. FindASO shares a limit of 20 including retries and applies shared backoff on 429. Country, requested language and sent language are recorded separately. API order may differ from organic device rankings.
- Raw data and history have no routine expiry. Observe source usage and retention terms. Credentials stay out of logs and archives. Critical disk pressure stops new requests.

<a id="tek-sunucunun-sınırı"></a>

## Single-host limits

Host loss can cost all records after the latest recoverable external backup and archived WAL. Interruption between an Apple response and its first durable write can leave an uncertain attempt. Zero data loss cannot be guaranteed.

For production, use [pgBackRest](https://pgbackrest.org/user-guide.html) for weekly full backups, daily differentials and [continuous WAL archiving](https://www.postgresql.org/docs/current/continuous-archiving.html) to separate storage. The app reads only local PostgreSQL. Verify archive integrity and sample rankings during monthly restore drills.

`status` reports the latest successful search, oldest waiting job, 429 count, unprocessed responses and PostgreSQL volume free space. Compose defers new Apple requests if disk data is missing, corrupt, over a minute old or shows less than 1 GiB free. Global discovery pauses history imports, local candidate generation and queue preparation. `loop step` and `loop sync` report errors. Status reads, disabling discovery and archiving responses continue. Enabled discovery resumes from the saved position once disk reporting recovers. Measure actual daily growth in week one. An earlier high-volume scenario estimated 2.9 GB per day. Plan capacity and scan frequency accordingly.

<a id="teslim-süreci"></a>

## Delivery process

English is the primary documentation language. Use the language link at the top of any guide to switch versions. When editing a guide, update the matching Turkish text, examples and links together.

Each release follows **Code → Test → Review → Deploy**.

The earlier [data model](SYSTEM-DESIGN.md), [capacity estimates](HETZNER-CAPACITY.md) and [long-term discovery plan](FINDASO-ARCHITECTURE-V2.md) provide historical context. Their multi-host proposals are outside the initial deployment requirements.

<a id="kelime-zorluğu-v2"></a>

## Keyword difficulty v2

**Keyword searches**, tracking, app rankings and **Discovery → History** show one sortable **Difficulty** score. For terms of similar popularity and relevance to your app, a lower score suggests less competition in the top ten. A dash means the top ten lack ten distinct apps, readable titles or rating counts. Zero ratings is a valid observation.

Difficulty is a FindASO estimate. [Apple describes search signals](https://developer.apple.com/app-store/search/). The weights below are local assumptions. We compare Search API results for a country and language. Device storefronts can differ.

- Metadata match `M` uses the strongest value. Exact title 100, title prefix 95, elsewhere in title 85, subtitle prefix 75, elsewhere in subtitle 65, scattered full coverage 50, otherwise 35 times the fraction of distinct words matched. An exact visible name may indicate a brand. Hidden keywords, competitor downloads, engagement and crashes remain unknown. Age and release date are informational.
- With rating count `n` and star average `s`, `A = min(100, 20 log₁₀(1+n))`, `w = 0.10 n/(n+50)` and `G = A + w × (25(s−1) − A)`. Missing or invalid stars set `w` to zero. Each competitor scores `C = 0.55 M + 0.30 G + 0.15 M G/100`.
- Difficulty is the equally weighted mean of observed `C` values for the top ten, rounded only at the end. An unverified subtitle adds no match points. Later verification can raise the score. Popularity is excluded. The score does not predict a probability of success.
- Migration 025 derives `difficulty_score` per version from saved competitor scores. PostgreSQL computes the field at write time, avoiding JSON parsing during panel refresh. This requires one table rewrite and a `smallint` per version. Earlier bounds and evidence stay archived. No external request is needed.
- Matching uses a separate copy with NFKC, locale-aware lowercase and word boundaries. CJK also checks contiguous phrases of two or more characters. Accents, i/ı, Arabic diacritics and elongation, Japanese kana and a single edit in 5–40 characters only generate candidates. Require eight shared top-ten and two shared top-three apps on each of the latest three distinct UTC days within 90 days, using same-country and same-language searches within one hour. Verified candidates receive 80% weight. Original search and Ads keys stay intact.

<a id="alt-başlık-ve-arşiv"></a>

### Subtitles and the archive

**Fetch missing subtitles** requests public product pages for searches in the last 24 hours, only for top-ten apps that could affect scoring. Apple's HTML may change. Requests use the saved Apple product link. Validation checks the host, storefront, ID, page language, main title and adjacent subtitle. Redirects, language mismatches, invalid pages or missing elements yield unknown. Jobs and the 24-hour cache are shared by app, country, language, title and version. Each new observation retains its time and raw body. Product page time can differ from ranking time.

Migration 024 adds past runs to a local calculation list. Search results and the calculation marker commit together. A single local loop consumes the list, removing the marker and writing the new score version atomically. Calculation failure leaves search archiving available and retries after five minutes. Costs include reading the first eleven records and storing formula inputs. Archive scans make no network requests. Product pages share River's fetch and parse queues, the 20 requests per minute budget and 429 backoff. Later page requests preserve the original search score. Finish `product_subtitle` jobs or pause the relevant queues before rollback.

<a id="geçmişle-doğrulama"></a>

### Validation against history

The [read-only comparison](internal/search/testdata/difficulty-validation.sql) selects baselines for up to 50 Brazilian terms, taking the first valid observation each UTC day. A 28-day window requires at least two follow-ups and at least 27 days of coverage. It reports three outcomes separately. Apps initially ranked 11–50 reach the top ten on two consecutive checks, top-ten apps retain their position on measured days, and apps ranked 2–10 reach first place. The same cohort compares rating strength, a model without subtitles and previous v2 bounds. For entry and retention, `observed_mean` tests the dashboard score. Later page data stays out of earlier observations. Exact name matches only flag possible brands. When `evaluated` is zero the success rate is unknown. This query starts no tracking.

```sh
docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U openaso -d openaso < internal/search/testdata/difficulty-validation.sql
```

<a id="claude-ve-codex-bağlantısı"></a>

## Connect Claude and Codex

**Decision 009 · Local MCP** (041). The [setup, permissions and examples](MCP.md) cover Claude Desktop, Claude Code and Codex. In the running installation directory, `docker compose exec -T app /findaso mcp` uses standard input and output. It requires no extra server, network port or scheduler.

Each client uses one small Go process and up to three PostgreSQL connections. `internal/mcp` validates tool inputs and requests client approval for management operations. Service commands can share an existing pgx transaction. `internal/jobs` stores request receipts and job links atomically with queue work. After disconnection the same request ID retrieves the result. Costs include persistent receipt storage, memory per client and the official Go MCP SDK dependency.
