# Lab #6 - Investigation Record (Ondra Muller)

**Student:** Ondra Muller (`Hogigo`)
**Mode:** individual
**Approved upstream project:** <https://github.com/gorse-io/gorse>
**Fork / branch:** [`box-bit/gorse@lab6-muller`](https://github.com/box-bit/gorse/tree/lab6-muller) (starts from `semester-investigation`)
**Original Lab #5 version:** `de9141d5d87236289d8d7f102bb9588234ff63cf`
**Lab #6 baseline:** [`e88ebe01ec0654e77652a2f89773a8703d554f2d`](https://github.com/box-bit/gorse/commit/e88ebe01ec0654e77652a2f89773a8703d554f2d). It only adds my workflow. The Go code is not changed.

The file `LAB6_ANALYSIS.md` in the root is my teammate's work (`master` package). I looked at other packages: `server` and `worker`.

## Task 1 - Stakeholder, goal and smells

**Stakeholder:** Scenario B - Maya, Technical-Debt Manager: *"We have limited development time, and some implementation choices could make future changes more expensive. We cannot improve everything. Please investigate suspected technical debt, compare its likely impact and the effort to address it, and justify which small improvements are worth making now."*

**GQM goal:** Analyze **the `server` and `worker` packages of Gorse** for the purpose of **choosing one small improvement**, with respect to **maintainability (the cost of future changes)**, from the viewpoint of **Maya, the technical-debt manager**, in the context of **the box-bit/gorse fork and static analysis in GitHub Actions**.

| Question | Wording | What I measure | Why |
|---|---|---|---|
| **Q1** | Which code in `server` and `worker` is likely to make future changes expensive? | Duplicated blocks, function complexity and length, parameter count, old commits that changed the code | It shows where a change costs more. |
| **Q2** | Does my change lower this cost, and does the code still work the same? | Same tool before and after, number of places to edit, tests | A missing warning alone is not enough. |

| Smell | How I check it |
|---|---|
| Duplicated Code | `dupl`, then I read the copies |
| Long Method | `funlen`, `gocyclo`, `gocognit`, `nestif` |
| Long Parameter List | `revive` `argument-limit` |
| Shotgun Surgery (one change needs edits in many places) | No linter rule. I look at old commits and read the code. |

Lecture slide numbers: *to be added by me from the lecture (the catalogue starts on slide 32).*

**Tool:** golangci-lint v2.15.0 in GitHub Actions ([workflow](../.github/workflows/lab6-muller.yml), [config](../.golangci-lab6.yml)). The config is my teammate's file. I use the same thresholds.

## Task 2 - What I found

**Scope:** `./server/...` and `./worker/...`, no test files. After the change also `./storage/connect/...`, so moved code is still scanned.
**Baseline:** 52 findings: `dupl` 18, `funlen` 10, `gocognit` 10, `revive` 8, `gocyclo` 4, `nestif` 2.
**GitHub run:** [baseline run 50168545609](https://github.com/box-bit/gorse/actions/runs/50168545609) (success). Saved copy: [evidence](evidence/github-baseline-e88ebe01-golangci-lint.json).

| Smell | Result | What it means |
|---|---|---|
| Duplicated Code | Found. 18 findings. | 14 are REST route declarations in `server/rest.go`. They look alike because of the library. 4 are real logic: the store connection. |
| Long Method | Found. | `Worker.Sync` (cognitive 49) and `Server.Sync` (cognitive 38) are examples. |
| Long Parameter List | Found. 8 findings. | For example `NewWorker` has 8 parameters. |
| Shotgun Surgery | Likely. No tool result. | See C1. |

| ID | Code | What I saw | Why it matters / what is unsure |
|---|---|---|---|
| **C1** | Store connection in [`Server.Sync`](https://github.com/box-bit/gorse/blob/e88ebe01ec0654e77652a2f89773a8703d554f2d/server/server.go#L173-L207) and [`Worker.Sync`](https://github.com/box-bit/gorse/blob/e88ebe01ec0654e77652a2f89773a8703d554f2d/worker/worker.go#L158-L192) | The same logic is written 4 times (data and cache, server and worker). PRs [#896](https://github.com/box-bit/gorse/commit/4665b55e3b0bfdbc096c758ee69c9c278aae3596), [#1141](https://github.com/box-bit/gorse/commit/ef999293a75cab12dd90a0ec444bf2e45c5b0e8c) and [#1142](https://github.com/box-bit/gorse/commit/6d6087061f78a24def4f35ca005ebf879fe317c4) had to edit the copies together. The server logs "connect **cache** store via master" when it connects the **data** store. | Plausible debt. A new way to connect needs 4 edits. Unsure: we do not know how often this changes in the future. |
| C2 | [REST routes](https://github.com/box-bit/gorse/blob/e88ebe01ec0654e77652a2f89773a8703d554f2d/server/rest.go#L436-L568) in `server/rest.go` | 14 `dupl` findings. | **Probably a false alarm.** These are route descriptions, not logic. |
| C3 | [`NewWorker`](https://github.com/box-bit/gorse/blob/e88ebe01ec0654e77652a2f89773a8703d554f2d/worker/worker.go#L100-L109) | 8 parameters. | Easy to mix up values of the same type. It is only called in 1 place. |

**A warning I challenged:** `dupl` counts 18, but most are C2. The number alone would point to the wrong file. It also reports the server copies and the worker copies separately. It does not see that they are the same as each other.

## Task 3 - What to fix first

| Candidate | Future cost if it stays | Effort and risk | Decision |
|---|---|---|---|
| C1 | 4 edits for one change. It already happened 3 times. The copies can become different. | Small: one new file, two callers. Risk: error handling must stay the same. | **Fix now** |
| C2 | Low. | Medium. Could make the routes harder to read. | Do not fix |
| C3 | Medium, only when a new option is added. | Medium. | Later |

**Refactoring:** Extract Function. **Owner:** Ondra Muller. **Benefit:** one place for the connect rule. **Check:** `go test ./server/... ./worker/...`.

## Task 4 - Change and check

I added two new functions, `connect.DataStore` and `connect.CacheStore`, in [`storage/connect`](https://github.com/box-bit/gorse/blob/59cdb24b8b8b65a16931a7aa57a12f917133905d/storage/connect/connect.go). Both `Sync` functions call them.

**Tests first:** the old `Sync` tests only use SQLite. I added 3 tests for each package (direct connection, data store error, cache store error) **before** the change. They passed on the old code. I also broke the code on purpose once (save the path after an error). The new test failed, as it should.

| Measure | Before | After |
|---|---|---|
| All findings | 52 | 47 |
| `dupl` findings | 18 | 14 |
| `funlen` findings | 10 | 9 |
| Places with the connect logic | 4 | 2 (one for data, one for cache) |
| `Server.Sync` lines / cognitive | 80 / 38 | 64 / 28 |
| `Worker.Sync` lines / cognitive / cyclomatic | 106 / 49 / 19 | 90 / 39 / 17 |
| Tests passed / failed | 56 / 0 (before new tests) | 62 / 0 |

**GitHub runs** (workflow "Lab6 Muller - server and worker", scan and tests in one run):

| Commit | Run | Findings | Tests passed / failed |
|---|---|---|---|
| `e88ebe01` baseline | [50168545609](https://github.com/box-bit/gorse/actions/runs/50168545609) | 52 | 56 / 0 |
| `5abd1854` new tests, old code | [50168637482](https://github.com/box-bit/gorse/actions/runs/50168637482) | 52 | 62 / 0 |
| `59cdb24b` after refactoring | [50168691311](https://github.com/box-bit/gorse/actions/runs/50168691311) | 47 | 62 / 0 |

Saved copy of the after scan: [evidence](evidence/github-after-59cdb24b-golangci-lint.json). GitHub deletes artifacts after some time, so the numbers are also written here.

**Answers:**

- **Q1:** The store connection code is the best target. It is written 4 times and old changes had to edit all copies. The `Sync` functions are also long and complex. The high `dupl` count in `rest.go` is not an important problem.
- **Q2:** Yes, for this part. A change to the connect rule now goes into one file. The tests pass. This does not prove that everything works the same.

**Limits:**

- Both `Sync` functions are still flagged as complex.
- `Worker.Sync` still shows 47 statements in `funlen`. The tool does not count code in `else` blocks, so it did not see most of the removed lines.
- `DataStore` and `CacheStore` still look alike. I did not join them, because a generic function would be harder to read.
- One visible change: the wrong log message is now correct.
- The tests do not connect to real MongoDB or Redis servers.
- I did not measure real developer time. The benefit is an expectation.

## Commits

| Commit | What |
|---|---|
| [`e88ebe01`](https://github.com/box-bit/gorse/commit/e88ebe01ec0654e77652a2f89773a8703d554f2d) | workflow (baseline) ([run](https://github.com/box-bit/gorse/actions/runs/50168545609)) |
| [`5abd1854`](https://github.com/box-bit/gorse/commit/5abd18541616944857628937e848033a5d36cebf) | tests, before the change ([run](https://github.com/box-bit/gorse/actions/runs/50168637482)) |
| [`59cdb24b`](https://github.com/box-bit/gorse/commit/59cdb24b8b8b65a16931a7aa57a12f917133905d) | **refactoring (C1)** ([run](https://github.com/box-bit/gorse/actions/runs/50168691311)) |

The code and this report were made with help from Claude Code (see the commit messages).
