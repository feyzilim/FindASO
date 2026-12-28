# FindASO | Hetzner capacity and cost estimates

**English** · [Türkçe](HETZNER-KAPASITE.md)

> Historical planning assumptions. See the [current single-host architecture](README.md) for today's implementation and the [high-volume scenario](FINDASO-ARCHITECTURE-V2.md) for disk planning.

**December 22, 2026 · Go, Rust and PHP Laravel · Preliminary comparison**

The original recommendation was Go, River and PostgreSQL on a CX23 if available. Rust with Axum would also fit. Laravel could start with two queue workers. Initial search and detail collection needed no HTTP server. Disk space was expected to be the first hardware constraint.

This study used the [initial system design](SYSTEM-DESIGN.md) before an implementation or rented server existed. **Measurements** come from published third-party tests. **Budgets** are assumptions for sizing hardware. **Estimates** depend on those assumptions.

## 1. Server and monthly cost

| New European order | Shared vCPU | RAM | NVMe | Traffic | Base | With IPv4 | With IPv4 and server backup |
|---|---:|---:|---:|---:|---:|---:|---:|
| CPX02 Helsinki | 1 AMD | 1 GB | 20 GB | 20 TB | €4.99 | €5.49 | €6.49 |
| CX23 Europe | 2 Intel/AMD | 4 GB | 40 GB | 20 TB | €5.49 | €5.99 | €7.09 |

Monthly caps exclude VAT. Sources include Hetzner's [CPX02](https://www.hetzner.com/cloud/regular-performance/) and [CX23](https://www.hetzner.com/cloud/cost-optimized/) specifications and a [regional net price comparison](https://cloudtally.eu/hetzner-cloud-prices). The [Helsinki discount](https://www.hetzner.com/pressroom/price-reduction-cloud-servers-in-helsinki-now-15-percent-cheaper/) applied to CPX and CCX. CX availability was limited. Check current prices before ordering.

[IPv4](https://docs.hetzner.com/cloud/servers/overview/) added €0.50 per month and [automated backups](https://docs.hetzner.com/cloud/billing/faq/) added 20% of server cost. With both, CX23 cost €0.60 more per month or €7.20 per year. Separate PostgreSQL backups, another host and taxes are excluded.

## 2. Workload and data growth

A watch combines a term, country and language. The model fetches 50 results four times daily per watch. An app appearing for ten terms in the same country and language gets one individual Lookup daily. Target counts are fixed. Discovery and retries add traffic.

| Daily scenario | Watches | Detail targets | Apple calls | Rank rows | Budget used | 30-day growth | 365-day growth |
|---|---:|---:|---:|---:|---:|---:|---:|
| Small pilot | 10 | 500 | 540 | 2,000 | 2.5% | 0.36 GB | 4.3 GB |
| **Initial** | **100** | **5,000** | **5,400** | **20,000** | **25%** | **3.55 GB** | **43.2 GB** |
| Heavy | 500 | 14,000 | 16,000 | 100,000 | 74% | 15.10 GB | 183.7 GB |
| Over capacity | 1,500 | 20,000 | 26,000 | 300,000 target | 120% | Daily target missed | Backlog grows |

[Apple indicated about 20 calls per minute](https://performance-partners.apple.com/search-api). This model uses one every four seconds, or 21,600 daily. Reserving 20% for retries and discovery leaves 17,280 scheduled calls daily. At 100 watches that allows 16,880 detail requests. Demand of 26,000 leaves at least 4,400 calls outstanding each day. Merging work turns this shortfall into missed observations.

### How the initial scenario reaches 43.2 GB

| Component | Daily calculation | Annual space |
|---|---|---:|
| Compressed Search bodies | 400 × 120 KiB | 17.94 GB |
| Compressed Lookup bodies | 5,000 × 6 KiB | 11.21 GB |
| Attempt and run metadata | 5,400 × 0.5 KiB | 1.01 GB |
| Ranks, observations and related indexes | 25,000 × 0.5 KiB average | 4.67 GB |
| Distinct content versions, field changes and indexes | 25,000 × 15% × 6 KiB | 8.41 GB |
| **Total** | **115,700 KiB/day** | **43.24 GB** |

A year produces 7.3 million ranks and 9.125 million app observations. Raw bodies alone occupy 29.15 GB or about 27.15 GiB. GB is decimal and one KiB is 1,024 bytes. The model assumes no deduplication savings on compressed bodies. The new-version percentage is after sharing identical content.

[Extenify's example](https://extenify.app/blog/itunes-lookup-api) measured 431,140 bytes gzipped for a batch of 200 apps. Individual Lookups and searches may differ. Actual growth depends on description length, rating changes and PostgreSQL indexes.

| Same 5,400 calls/day | Search / Lookup | New versions | Annual data | CPX02 threshold day | CX23 threshold day |
|---|---|---:|---:|---:|---:|
| Small bodies, little change | 80 / 4 KiB | 5% | 27.9 GB | 131 | 340 |
| **Central assumption** | **120 / 6 KiB** | **15%** | **43.2 GB** | **84** | **219** |
| Large bodies, frequent changes | 200 / 10 KiB | 40% | 76.7 GB | 48 | 124 |

Reserve 6 GB for the system, logs, WAL and temporary files plus 20% free disk. That leaves 10 GB on CPX02 and 26 GB on CX23 for persistent growth. Plan expansion by the threshold, roughly days 20 and 52 under heavy load. Store backups separately.

**One-year example.** Starting with a 100 GB database volume at [€0.0572 per GB](https://cloudtally.eu/hetzner-cloud-prices) adds €5.72 monthly. Including IPv4 and server backup, CPX02 totals about €12.21 and CX23 €12.81. [Server backups exclude attached volumes](https://docs.hetzner.com/cloud/servers/backups-snapshots/overview/). Price independent PostgreSQL backups and continuous WAL archiving separately.

## 3. CPX02 resource budgets

All options run PostgreSQL locally without Redis, a search engine or a frontend. One fetch and one processing task run concurrently, in one process for Go and Rust or two persistent PHP workers for Laravel. Laravel uses its PostgreSQL-backed [database queue](https://laravel.com/docs/13.x/queues).

### Memory

| Application | Collector | Whole host collecting | Whole host with light API |
|---|---:|---:|---:|
| Go + net/http + River | 40–100 MiB | 400–630 MiB | 420–690 MiB |
| Rust + Axum + River | 25–80 MiB | 385–610 MiB | 400–660 MiB |
| PHP Laravel + database queue | 120–260 MiB | 480–790 MiB | 600–1,010 MiB |

**Planning budgets.** Allow 180–250 MiB for Linux and basic services and 180–280 MiB for PostgreSQL including 128 MiB shared memory and limited connections. Exclude reclaimable file cache. For five short reads per second add 20–60 MiB for Go, 15–50 MiB for Rust or 120–220 MiB for two PHP-FPM children, OPcache and a web server.

Go and Rust include archive compression, JSON parsing, connections and River. PHP estimates draw on [published measurements of eight standard Laravel workers](https://github.com/tevkert/queue-prefork#benchmarks). Dependencies, worker count and payload size affect usage. At the upper end a 1 GB host may kill processes under memory pressure. CX23 reduces this risk, especially for PHP.

### CPU

5,400 calls per day averages **one every 16 seconds**. Assuming 10–100 ms of CPU time per response including database work gives 0.06–0.63% of one core on average. At 16,000 calls it becomes 0.19–1.85%. Network waits consume no processing time in this model. Background services, polling, backups and daily calculations add overhead.

| Indexed API reads | Extra Go CPU | Extra Rust CPU | Extra Laravel PHP-FPM CPU |
|---|---:|---:|---:|
| 5 requests/s | 1–3% | 1–3% | 6–18% |
| 20 requests/s | 4–12% | 4–12% | 24–70% |
| 50 requests/s | 10–30% | 10–30% | 60–175% demand |

100% is one vCPU. At 175%, work arriving in one second needs 1.75 CPU seconds. Excess requests wait or time out.

Similar tests informed budgets of 2–6 ms for Go and Rust and 12–35 ms for PHP-FPM including queries. For example, 20 × 12 ms consumes 240 ms per second or 24% of one core. Go and Rust share a range because actual request costs were unknown. Assume warm indexes serving 50 recent results or current app details. Large history scans and concurrent analytics fall outside this model.

## 4. Queue waits and latency

### A. Collection and queueing

| Event | Expected timing or limit |
|---|---|
| Scheduler detects a new watch | 0–60 s with minute polling. Direct initial enqueue removes the delay. |
| Idle worker detects work | River uses PostgreSQL notifications. The Go client's default minimum fetch interval is 100 ms. A one-second Laravel worker sleep adds 0–1 s, averaging 0.5 s for random arrivals. |
| Last detail request after a search finds 50 new apps | About 3 min 20 s after search starts. Ranking can appear before details finish. |
| 100 simultaneous searches | Last starts after at least 6 min 36 s for searches alone, about 19 min 48 s if both queues stay full and Search gets one in three permits. |
| 100 searches and 5,000 initial details | At least 5 h 40 min. Steady daily requests spread over time. |
| Detecting an Apple change | For uniform checks and random changes, average 3 h for Search and 12 h for daily details. Caching and outages can extend this. |

These estimates use four-second shared spacing. Add final response time, writes and retries. [River notifications](https://pkg.go.dev/github.com/riverqueue/river#Config) and [Laravel worker sleep](https://laravel.com/php/docs/13.x/queues#worker-sleep-duration) behave differently. Notification delivery and worker availability matter.

**One-hour outage.** All three approaches allow 900 calls per hour here. Assume evenly distributed work, one current check per delayed target and continuing arrivals during recovery.

| Daily demand | Delayed in one hour | Spare capacity after new work | Recovery |
|---|---:|---:|---:|
| 540 | ≈23 | ≈878/h | ≈1.5 min |
| 5,400 | 225 | 675/h | 20 min |
| 16,000 | ≈667 | ≈233/h | ≈2 h 51 min |
| 26,000 | ≈1,083 | Deficit | Requires fewer calls or lower frequency |

These are approximate lower bounds without retries or further throttling. Missed historical ranks remain gaps.

### B. Reading stored data

A published study compared a CX23 limited to one core and 961 MiB with an unrestricted CX23. The smaller configuration approximates CPX02 sizing but uses a different CPU. Each target was 50 requests per second for five minutes. p95 is the latency threshold covering 95% of requests. Read it alongside the failure rate.

| Tested application | 1 vCPU, 961 MiB p95 | Failures | 2 vCPU, 4 GB p95 | App share of 2 vCPUs | App RAM including cache |
|---|---:|---:|---:|---:|---:|
| Laravel Go | 15 ms | 0% | 10 ms | 6.5% | 49.4 MiB |
| Laravel Rust | 11 ms | 0% | 7 ms | 3.5% | 48.2 MiB |
| PHP Laravel + PHP-FPM | 4,759 ms | 97.6% | 89 ms | 75.0% | 177.5 MiB |
| PHP Laravel + Octane | 4,995 ms | 66.7% | 63 ms | 63.6% | 223.1 MiB |

See [raw tables, sections 2–4](https://github.com/hzeeshan/laravel-rust-bench/blob/main/results/RESULTS.md) and [test conditions](https://hafiz.dev/blog/laravel-rust-vs-php-benchmark-hetzner). PHP figures came from December 2, Go and Rust from the [December 7 rerun](https://hafiz.dev/blog/laravel-go-vs-laravel-rust-benchmark-hetzner). Separate physical hosts served similar list and detail endpoints with a small MySQL dataset. PHP-FPM used eight workers on the smaller host and sixteen on the larger one. All met the target without errors at 4 GB. CPU percentages are normalized to two cores. The last columns exclude databases and FindASO queues.

### C. Go and Rust library comparison

[A PVRLabs PostgreSQL 18 experiment](https://github.com/PVRLabs/framework-benchmarks/blob/main/framework-benchmarks/evidence/v3-reference/README.md) used the proposed components on a non-Hetzner test VM with one vCPU, 512 MiB RAM, local PostgreSQL, four connections and 100 mixed reads and writes per second for a financial portfolio application.

| Application | p95 | p99 | Peak app RSS | Host CPU including I/O wait |
|---|---:|---:|---:|---:|
| Go net/http | 5.86 ms | 7.52 ms | 15.99 MiB | 30.00% |
| Rust Axum + SQLx | 5.86 ms | 6.97 ms | 6.49 MiB | 32.65% |

Memory methods differ between studies. Rust used about 9.5 MiB less application memory in the second test. CPU and p95 gave little reason to change the Go choice.

## 5. Decision and validation

1. **Lowest-cost collection.** A small Go or Rust pilot on CPX02 was plausible. For Laravel, start without HTTP and watch the two queue workers' memory.
2. **API and MCP.** Prefer CX23 if available, particularly for PHP Laravel. Plan disk expansion for indefinite history on either host.
3. **Largest potential speedup.** Test detail batches of 50 per storefront and language. Complete responses would reduce 5,000 details to 100 calls, taking daily demand from 5,400 to 500. [Apple's Lookup examples](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html) give no guarantee for this app ID batch size. Check missing IDs individually. The baseline excludes batching savings.
4. **Pilot measurements.** Record seven days of actual disk growth, compressed sizes, distinct content share, peak memory and queue age. At 5, 20 and 50 stored reads per second, measure p50, p95, p99, failure rate and latency during backup. Avoid extra Apple calls during load tests.
