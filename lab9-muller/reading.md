# The 25 pull requests to label

## 1134: implement Attentional Factorization Machines

https://github.com/gorse-io/gorse/pull/1134

(no description)

Changed code files:

- cmd/gorse-benchmark/main.go
- common/nn/layers.go
- dataset/dataset.go
- logics/chat.go
- master/tasks.go
- model/ctr/data.go
- model/ctr/evaluator.go
- model/ctr/model.go
- worker/pipeline.go
- worker/worker.go

## 1144: Support disable optimize by set `optimize_period = "0"`

https://github.com/gorse-io/gorse/pull/1144

(no description)

Changed code files:

- config/config.go
- master/tasks.go

## 1145: Delete stale recommendations from cache before setting new ones

https://github.com/gorse-io/gorse/pull/1145

(no description)

Changed code files:

- worker/pipeline.go

## 1148: support RecFlow without ranker node

https://github.com/gorse-io/gorse/pull/1148

(no description)

Changed code files:

- master/rest.go

## 1151: RecFlow: remove fallback node if no recommenders

https://github.com/gorse-io/gorse/pull/1151

(no description)

Changed code files:

- cmd/gorse-benchmark/main.go
- cmd/gorse-in-one/main.go
- cmd/gorse-master/main.go
- common/parallel/parallel.go
- config/config.go
- master/master.go
- master/rest.go
- master/tasks.go
- server/rest.go
- storage/meta/database.go
- storage/meta/sqlite.go
- worker/pipeline.go

## 1153: Fix master store server

https://github.com/gorse-io/gorse/pull/1153

(no description)

Changed code files:

- config/config.go
- master/master.go

## 1156: Refactor recommendation configuration: remove hyperparameter optimiza…

https://github.com/gorse-io/gorse/pull/1156

…tion and fallback settings, update ranker type to 'none'

Changed code files:

- logics/recommend.go

## 1164: Add embedding benchmark tool

https://github.com/gorse-io/gorse/pull/1164

(no description)

Changed code files:

- cmd/gorse-cli/main.go

## 1174: Support Jina reranker API

https://github.com/gorse-io/gorse/pull/1174

(no description)

Changed code files:

- cmd/gorse-cli/main.go
- common/dashscope/client.go
- common/reranker/client.go
- config/config.go
- logics/chat.go
- worker/pipeline.go

## 1194: fix: correct mapsstructure typo to mapstructure in struct tags

https://github.com/gorse-io/gorse/pull/1194

Fixed 3 typos in `storage/data/database.go` where `mapsstructure` was incorrectly used instead of `mapstructure` in struct tags:

- `Item.Comment`: `mapsstructure -> mapstructure`
- `Feedback.Timestamp`: `mapsstructure -> mapstructure`
- `Feedback.Comment`: `mapsstructure -> mapstructure`

These typos prevent proper field mapping when using mapstruct tags.

Changed code files:

- storage/data/database.go

## 1197: Add item-to-item recommendation for hidden items

https://github.com/gorse-io/gorse/pull/1197

(no description)

Changed code files:

- logics/item_to_item.go
- master/tasks.go

## 1203: Fix deadlock in HNSW insert

https://github.com/gorse-io/gorse/pull/1203

(no description)

Changed code files:

- common/ann/hnsw.go

## 1204: chore: apply go fix for modern Go syntax

https://github.com/gorse-io/gorse/pull/1204

- Replace interface{} with any (Go 1.18+)
- Replace reflect.Ptr with reflect.Pointer
- Use for i := range n syntax (Go 1.22+)

52 files changed, 300 insertions(+), 331 deletions(-)

Changed code files:

- common/ann/hnsw.go
- common/copier/copier.go
- common/encoding/encoding.go
- common/floats/mm.go
- common/heap/filter.go
- common/heap/pq.go
- common/jsonutil/json.go
- common/log/log.go
- common/monitor/progress.go
- common/nn/layers.go
- common/nn/optimizers.go
- common/nn/tensor.go
- common/parallel/parallel.go
- common/sizeof/size.go
- common/util/random.go
- config/config.go
- logics/chat.go
- logics/item_to_item.go
- logics/recommend.go
- logics/user_to_user.go
- master/rest.go
- master/tasks.go
- model/cf/evaluator.go
- model/params.go
- server/rest.go
- storage/cache/proxy.go
- storage/cache/redis.go
- storage/data/proxy.go
- storage/vectors/weaviate.go

## 1244: fix: use truncation instead of rounding in ToBF16

https://github.com/gorse-io/gorse/pull/1244

## Problem

The current ToBF16 implementation uses rounding with bias, which causes overflow issues:
- `math.MaxFloat32` becomes `+Inf` after round-trip
- Signaling NaNs become `+Inf` after round-trip

## Solution

Use simple truncation (`bits >> 16`) instead of rounding with bias.

**Before:**
```go
roundingBias := uint32(0x7FFF + ((bits >> 16) & 1))
encoded[i] = uint16((bits + roundingBias) >> 16)
```

**After:**
```go
encoded[i] = uint16(bits >> 16)
```

## Benefits
- Simpler implementation (1 instruction vs 3)
- No overflow issues
- Faster (no branching)
- `math.MaxFloat32` correctly becomes max BF16 value
- NaNs correctly remain NaN

Fixes #1240

Changed code files:

- common/floats/floats.go

## 1250: Compress embedding vectors in ItemCache to BF16 to save memory

https://github.com/gorse-io/gorse/pull/1250

## Summary

When items are loaded from database and cached in `ItemCache`, their `Labels` field contains embedding vectors stored as float32/float64 arrays which consume more memory. This PR adds a `compressLabelsEmbeddings` function that recursively processes `Labels` and converts embedding vectors to BF16 (uint16) format before caching.

## Changes

1. Added `compressLabelsEmbeddings` function in `worker/pipeline.go`:
   - Recursively processes Labels (supports nested maps and arrays)
   - Converts `[]float32`, `[]float64`, and numeric `[]any` to `[]uint16` (BF16)
   - Preserves already compressed `[]uint16` data
   - Preserves non-embedding arrays (e.g., string tags)

2. Modified `ItemCache.GetSlice` to compress Labels before storing items in cache

3. Added unit tests for `compressLabelsEmbeddings`

## Memory Savings

Embedding vectors stored as float32 (4 bytes per element) are compressed to BF16 (2 bytes per element), reducing memory usage by approximately 50%.

For example, with 1 million items each having a 768-dimension embedding:
- Before: ~3GB memory (4 bytes × 768 × 1M)
- After: ~1.5GB memory (2 bytes × 768 × 1M)

## Compatibility

The existing `ctr.ConvertEmbeddings` function already handles `[]uint16` input correctly, so no changes are needed for downstream processing. The CTR model converts BF16 back to float32 only during actual training/prediction.

## Testing

- Added `TestCompressLabelsEmbeddings` unit test
- All existing tests in worker/, model/ctr/, dataset/ pass

Changed code files:

- worker/pipeline.go

## 1277: Add Redis cache client name configuration

https://github.com/gorse-io/gorse/pull/1277

### Motivation

- Allow specifying a name for Redis cache clients so connections appear with a friendly name in Redis tools and for easier identification/monitoring.

### Description

- Added `CacheClientName` to `DatabaseConfig` and exposed it in defaults via `GetDefaultConfig()` and `config.toml` as `cache_client_name` with a default of `gorse_cache_client`.
- Plumbed `CacheClientName` into viper defaults and environment bindings as `database.cache_client_name` / `GORSE_CACHE_CLIENT_NAME` so it can be set from config files or env vars.
- Extended storage options with `RedisClientName` and `WithRedisClientName` and used `storage.NewOptions(opts...)` in Redis constructors to set `opt.ClientName` when provided for both standalone and cluster Redis clients.
- Updated tests in `config_test.go` to assert the new `CacheClientName` behavior when loading from files and environment variables.

### Testing

- Ran unit tests for configuration parsing and environment binding including `TestUnmarshal`, `TestSetDefault`, and `TestBindEnv`, and they all succeeded. 
- Executed `go test ./...` on the modified packages and the test suite passed.

------
[Codex Task](https://chatgpt.com/codex/cloud/tasks/task_e_6a16672d99e4832dbc3f112f66c1841b)

Changed code files:

- config/config.go
- storage/cache/redis.go
- storage/options.go

## 1290: feat: add labels to feedback

https://github.com/gorse-io/gorse/pull/1290

## Summary
- add labels support to feedback data model and SQL/Mongo storage
- preserve feedback labels through proxy/protobuf, REST insert, and dump/restore paths
- add feedback labels persistence coverage and align label validation with documented supported types

## Test Plan
- /usr/local/go/bin/go test ./storage/data -run '^TestSQLite$/^TestFeedback$' -count=1 -v
- /usr/local/go/bin/go test ./storage/data -run '^TestProxy$' -count=1 -v
- /usr/local/go/bin/go test ./storage/data -run '^TestMySQL$/^TestFeedback$' -count=1 -v
- /usr/local/go/bin/go test ./storage/data -run '^TestPostgres$/^TestFeedback$' -count=1 -v
- /usr/local/go/bin/go test ./storage/data -run '^TestClickHouse$/^TestFeedback$' -count=1 -v
- /usr/local/go/bin/go test ./storage/data -run '^TestMongo$/^TestFeedback$' -count=1 -v
- /usr/local/go/bin/go test ./server ./master -run '^$' -count=1
- git diff --check

Changed code files:

- master/rest.go
- server/rest.go
- storage/data/database.go
- storage/data/mongodb.go
- storage/data/proxy.go
- storage/data/sql.go

## 1328: feat(data): support item search in ClickHouse

https://github.com/gorse-io/gorse/pull/1328

## Summary

- add ClickHouse `SearchItems` using a materialized search document and MergeTree text index
- preserve immediate correctness on `ReplacingMergeTree` with `FINAL` and return deterministic positive scores
- upgrade ClickHouse test and Compose images to 26.2, where text indexes are generally available

## Implementation

- reconcile `gorse_search_document` and `gorse_search_index` from `recommend.search.columns`
- use `splitByNonAlpha` with `lowerUTF8` on ClickHouse 26.2
- query with `hasAnyTokens` to match the shared any-token search contract
- materialize the index for existing table parts

## Tests

- `CLICKHOUSE_URI='clickhouse://gorse:gorse_pass@127.0.0.1:18123/' go test ./storage/data -run '^TestClickHouse$' -count=1`
- `CLICKHOUSE_URI='clickhouse://gorse:gorse_pass@127.0.0.1:18123/' go test ./storage/data -count=1`
- `CLICKHOUSE_URI='clickhouse://gorse:gorse_pass@127.0.0.1:18123/' go test -timeout 30m ./... -count=1`
- `docker compose -f storage/docker-compose.yml config`
- `docker compose -f docker-compose.yml config`

Tested against `clickhouse/clickhouse-server:26.2` (`26.2.19.43`).

Changed code files:

- storage/data/sql.go

## 1342: feat(client): add GetTimeseries

https://github.com/gorse-io/gorse/pull/1342

## Summary

- add `AdminClient.GetTimeseries` for the dashboard time-series endpoint
- expose `TimeSeriesPoint` in the reusable client package
- test query parameters and response decoding

## Test

- `/usr/local/go/bin/go test ./client -count=1`
- `/usr/local/go/bin/go vet ./client`

Changed code files:

- client/admin.go

## 1368: fix: wait for master background tasks on shutdown

https://github.com/gorse-io/gorse/pull/1368

## Summary

- cancel the master's background context during shutdown
- wait for the task loop, config watcher, and data-store reconciliation before closing databases
- use `sync.WaitGroup.Go` for tracked background goroutines

## Root cause

Restoring a dump schedules a new Load Dataset task. The CLI test could finish and close the SQLite stores while that task was still using `cache.db`. Windows then failed to remove the temporary directory because the database file was still open.

Failure observed in GitHub Actions: https://github.com/gorse-io/gorse/actions/runs/32448349634/job/96672004792

## Testing

- `go test ./master ./client ./cmd/gorse-cli`
- `go test ./cmd/gorse-cli -run 'TestCLI/TestDumpRestore$' -count=100`

Changed code files:

- master/master.go
- master/tasks.go

## 1369: refactor: remove unused rc package

https://github.com/gorse-io/gorse/pull/1369

## Summary

- remove the unused `common/rc` package and its tests
- mark `github.com/modern-go/reflect2` as an indirect dependency because it is still required transitively

## Verification

- `go test ./common/...`
- `go list ./...`
- `git diff --check`

A local `go test ./...` run was stopped after more than 13 minutes without completion; targeted verification passed and CI will provide full-suite coverage.

Changed code files:

- common/rc/rc.go

## 1379: feat: pass FP16 embeddings to GoMLX

https://github.com/gorse-io/gorse/pull/1379

## Summary

- pass stored IEEE FP16 embedding bits to GoMLX as Float16 tensors
- convert additional embeddings to Float32 inside the GoMLX graph before the existing attention path
- keep attention, dense layers, loss, weights, gradients, and optimizer state in Float32
- add an XLA test for the input tensor dtype and bit preservation

## Tests

- `go test -tags xla ./model/ctr -count=1`
- `go test ./model/ctr -count=1`
- `git diff --check`

Changed code files:

- model/ctr/fm_xla.go

## 1385: feat: add decision based ranker

https://github.com/gorse-io/gorse/pull/1385

## Summary

- add a dependency-free Jev decisions API client under `common/decision`
- support Noul, Choice, and Score questions with structured instructions and criteria
- validate question bounds and typed response variants
- expose configurable endpoint, model, and HTTP client with bounded response reads and typed API errors

## Test plan

- `go test -cover ./common/decision`
- `go test -race ./common/decision`
- `go vet ./common/decision`

Changed code files:

- cmd/gorse-bench/main.go
- common/decision/client.go
- config/config.go
- logics/chat.go
- logics/reranker.go
- worker/pipeline.go

## 1387: perf(cache): pipeline HGETALL in Redis ScanScores

https://github.com/gorse-io/gorse/pull/1387

`ScanScores` scans the score documents with `SCAN` using `COUNT 0`, which means Redis' default of 10, and then does one `HGETALL` per key, sequentially. This sets `COUNT` to 1000 and fetches each page with a single pipelined batch of `HGETALL` instead.

The callback still runs once per key and in scan order, so nothing about the semantics changes, just the number of round trips.

## Why

We run a cache with about 3.8M score documents, so a full pass is roughly 380k `SCAN` round trips plus 3.8M `HGETALL` round trips. Almost all of that is network time rather than work: `INFO commandstats` on the live instance showed Redis spending 5.58us per `HGETALL`, while the scan as a whole was only advancing at about 27 keys/s.

That would be tolerable if it happened in the background, but `CollectGarbage` is the last step in the master's task chain, so a slow pass pushes back the next one. We had `fit_period` set to 12h and were actually getting a refit every 20 to 30 hours. There's no way to turn it off or tune it either, since the call in `master/tasks.go` is unconditional.

## Numbers

Same deployment and same cache, before and after the change:

| `Collect Garbage in Cache` | duration |
| --- | --- |
| before | 24.5h, and 19.6h two days later |
| after | 10m40s |

On a synthetic corpus of 50,000 documents the round trips go from 54,817 to 251, and the set of documents scanned is identical.

The new test below runs against a local Redis with no network latency, which is the worst case for this change since there is barely any round-trip cost to save there. It still goes from 1.10s to 0.15s.

## Two things that needed care

Since a whole page is now fetched before any callback runs, the individual Redis calls no longer notice when the caller's context is cancelled. My first attempt at this patch failed `TestScanScores` for that reason: it pulled the entire page before looking at the context, so a deadline set by the caller was never observed mid-page. The loop checks `ctx.Err()` itself now.

A key that gets deleted between the `SCAN` and the `HGETALL` is skipped instead of failing the whole pass, since scanning is racy anyway.

## Test

`TestScanScores` writes 9 documents. With any reasonable `COUNT` that's one page, so pagination was never actually exercised and the test would have passed even if multi-page scanning were broken.

I added `TestScanScoresMultiplePages`, which writes 2500 documents and checks that each one comes back exactly once. It's in the shared `baseTestSuite` so it covers every backend, and it passes with and without this change, since it's meant as coverage rather than a regression test.

I ran the whole `storage/cache` suite locally against every backend it supports, using the services from `storage/docker-compose.yml`. All of them pass:

```
--- PASS: TestRedis        (0.29s)   --- PASS: TestRedis/TestScanScoresMultiplePages        (0.16s)
--- PASS: TestMySQL        (1.41s)   --- PASS: TestMySQL/TestScanScoresMultiplePages        (0.20s)
--- PASS: TestPostgres     (1.12s)   --- PASS: TestPostgres/TestScanScoresMultiplePages     (0.11s)
--- PASS: TestMongo        (0.88s)   --- PASS: TestMongo/TestScanScoresMultiplePages        (0.21s)
--- PASS: TestSQLite       (0.38s)   --- PASS: TestSQLite/TestScanScoresMultiplePages       (0.14s)
--- PASS: TestProxy        (0.36s)   --- PASS: TestProxy/TestScanScoresMultiplePages        (0.10s)
--- PASS: TestNoDatabase   (0.00s)
ok  github.com/gorse-io/gorse/storage/cache  4.513s
```

Changed code files:

- storage/cache/redis.go

## 1438: fix(floats): reserve 16-byte frame for arm64 veuclidean

https://github.com/gorse-io/gorse/pull/1438

Reserve a 16-byte stack frame for `veuclidean` in `common/floats/floats_neon.s` (`$0-28` -> `$16-28`) to fix a `SIGSEGV` during Go `runtime/trace.FlightRecorder` stack unwinding on arm64 (see gorse-io/goat#90 and gorse-io/goat#91).

### Cause
Among all 15 GOAT-generated arm64 functions in `common/floats/floats_neon.s`:
- 13 functions declare `$0-...` and do not touch `sp`, so they do not clobber the caller's saved frame pointer.
- `vmm` already declares a nonzero frame (`$24-80`).
- `veuclidean` declared `$0-28` while executing `sub sp, sp, #16` and `str s0, [sp, #8]`, which overwrote the caller's saved frame pointer at `caller_SP - 8` and caused `runtime.fpTracebackPCs` to crash with `SIGSEGV` when `FlightRecorder` was active.

### Changes
- Update `TEXT ·veuclidean(SB), $0-28` to `TEXT ·veuclidean(SB), $16-28` in `common/floats/floats_neon.s`.
- Add `TestFlightRecorder` in `common/floats/floats_arm64_test.go` covering all 15 arm64 NEON assembly functions with `trace.NewFlightRecorder` and `runtime.GC()`.

Changed code files:

- common/floats/floats_neon.s
