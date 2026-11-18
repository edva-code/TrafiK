---
tags: [adr]
---
# Decision log (lightweight ADRs)

Each entry: context → decision → consequences. Add new ones at the bottom; never edit an accepted one, supersede it.

## ADR-01 Database-level `sync.RWMutex` for S1
- **Context.** S1 now required; W3 forbids page-level locking; lecturer wants ≥ 10 concurrent readers shown.
- **Decision.** One `sync.RWMutex` in `engine.DB`. Reads hold RLock for the whole request. Writes, DDL, checkpoints and close hold Lock.
- **Consequences.** Simple and provably correct. Readers and a writer never overlap, so a reader can never see a half-applied write (NFR 5.2 atomicity for free). Cost: a long full scan delays the next writer. Go's RWMutex is writer-preferring, so writers are not starved. Rejected alternatives: MVCC/snapshot reads (too much for 80 h), per-collection locks (violates W3 spirit, deadlock risk).

## ADR-02 Copy-on-write pages, immutable once published
- **Context.** Readers share the page cache; we don't want per-page latches.
- **Decision.** `*Page` objects in the dirty table / cache are never mutated. `Tx` copies before modifying.
- **Consequences.** Readers hold plain pointers safely, even if the page is evicted meanwhile (GC keeps it alive). A small allocation per modified page per write (2–4 pages, fine).

## ADR-03 No-steal WAL with whole-page images
- **Context.** Scope M9 simplified; spec §6.9 logs full page images.
- **Decision.** Dirty pages are pinned in memory until a checkpoint. Checkpoint when WAL ≥ `-checkpoint-bytes` (default 16 MiB) and on clean close.
- **Consequences.** No undo needed, recovery is "redo committed groups in order". Memory for dirty pages ≈ checkpoint threshold. Replay is idempotent.

## ADR-04 Checkpoint runs inside the writer's exclusive lock
- **Context.** Checkpoint writes many pages and fsyncs the db file.
- **Decision.** The writer that pushes the WAL over the threshold checkpoints *before* unlocking. Close also checkpoints under Lock.
- **Consequences.** That one write has a latency spike (documented in bench). No reader/writer/checkpoint interleavings to reason about. Possible later improvement: checkpoint under RLock + a separate checkpoint mutex.

## ADR-05 Positional I/O only
- **Decision.** db file: `ReadAt`/`WriteAt` exclusively. WAL: appended only under Lock.
- **Consequences.** Concurrent cache misses can read the file in parallel with no shared offset.

## ADR-06 Clean-page LRU is optional
- **Context.** Scope PDF relies on the OS page cache; S1 demo doesn't need an LRU.
- **Decision.** Build the dirty table first (mandatory). Add a bounded LRU for clean pages only if time allows (milestone M6).
- **Consequences.** Without it `cacheHitRate` isn't reported; NFR 5.4's 128 MiB bound relies on the checkpoint threshold.

## ADR-07 stdlib only; Linux only
- **Decision.** `net/http` ServeMux patterns, `encoding/json/v2`, `log/slog`, `syscall.Flock`. No router/JSON/logging libraries.
- **Consequences.** Fewer moving parts; good for learning; M10 drop means no build tags.

## ADR-08 `engine` package added between `query`/`api` and lower layers
- **Context.** §6.1 has no owner for cross-component transactions.
- **Decision.** `engine` owns the lock, `View`, `Tx`, commit and checkpoint policy.
- **Consequences.** `query` gets a `View`/`Tx` interface to read pages; it never touches the lock.

## ADR-09 Kill-between-write-and-fsync outcome is "all or nothing", not "absent"
- **Context.** With `kill -9` (not power loss) the kernel still has WAL bytes that were written but not yet fsynced, so a never-acknowledged write can be replayed.
- **Decision.** Crash tests assert *atomicity* (fully present or fully absent) at that point, and *absence* only for faults before the WAL write. Documented in [[Crash test matrix]].

## ADR-10 Catalog keeps page ids, not slot numbers
- **Context.** Catalog pages are compacted after drops (M3 rule), which renumbers slots. The in-memory `loc` cached slot numbers.
- **Decision.** Cache only the catalog page id per record; find the slot by scanning that page for `(recordType, collectionId)`. Collection ids are allocated lowest-free-first.
- **Consequences.** A few extra byte comparisons per write; no stale-slot overwrite of another collection's counters. T-CAT-06, T-CAT-07.

## ADR-11 Bucket runs are pre-formatted on disk, not logged
- **Context.** `bucketCount` may be 16,777,216. Logging every empty bucket page means up to 64 GiB of WAL, working set and buffer in one commit group.
- **Decision.** Create writes sealed empty bucket pages straight to `X.db` at ids ≥ the current `pageCount`, fsyncs, then commits only catalog page + page 0. Invariant 2 is narrowed to pages below the committed `pageCount`.
- **Consequences.** Create costs O(chunk) memory. A crash before commit leaves ignored trailing bytes (§6.7). One extra fault point (FP10).

## ADR-12 Fail-stop (poison) after the log is touched
- **Context.** If memory and WAL disagree (fsync error, panic between fsync and publish, failed checkpoint), the next checkpoint would truncate acknowledged data away. Retrying fsync after a failure is known to be unsafe on Linux.
- **Decision.** A failed append is rolled back by truncating to the group start; any failure that can't be rolled back poisons the DB: 500 for everything, exit non-zero, recover on restart.
- **Consequences.** Rare I/O errors cost availability, never durability. T-WAL-11.

## ADR-13 WAL: positional writes, contiguous LSNs, truncating reset, missing log = empty
- **Decision.** Write at a tracked offset; `Reset` truncates; LSN must be previous + 1 or replay stops; groups with LSN ≤ `lastCheckpoint` skipped; a missing or short-header WAL with `cleanShutdown = 0` is an empty log; the WAL is created (and dir-synced) before `cleanShutdown = 0` is written; page 0 is re-read after replay.
- **Consequences.** Closes the stale-tail and crash-during-open holes. T-WAL-09, T-WAL-10, FP11.

## ADR-14 Startup order: lock → verify → listen → recover
- **Decision.** Take the `flock` and verify page 0 before binding the port, then serve 503 while recovering. Create = `O_CREATE` + `flock` + initialise if empty (no temp-file rename, so the lock covers creation).
- **Consequences.** A second process gets "database already open", not "address in use"; T-API-07 can actually observe 503.

## ADR-15 `Or` plans visit buckets, not keys
- **Decision.** An `Or` of primary-key equalities scans the distinct buckets once each, in ascending order, with the full predicate.
- **Consequences.** No dedupe needed; result order equals full-scan order, so paging is plan-independent. T-QRY-06.

## ADR-16 Strict URL parameters and JSON-only errors
- **Decision.** Read endpoints accept only `query`, `limit`, `offset` (once each); mux-level 404/405 are rewritten to JSON; media type parsed with `mime.ParseMediaType`.
- **Consequences.** An unencoded `&` gives a clear 400 instead of silently wrong results. T-API-10.

## ADR-17 Query values are compared as written, not canonicalised (spec Q1)
- **Context.** §2 and §6.5: "a query value matches a field when the canonical text of the field equals the query value". Only the *field* side is canonicalised.
- **Decision.** The parser keeps the value text exactly as it appears after URL-decoding. The planner hashes that text for the primary-index plan; the filter compares it byte for byte with the record's canonical text.
- **Consequences.** `age=34` matches `34`, `34.0` and `"34"` in the record; `age=34.0` matches only the string `"34.0"`. Index and full scan agree with no extra work (T-QRY-06).

## ADR-18 No whitespace around query operators (spec Q2)
- **Context.** §7.1 grammar: `field = 1*(ALPHA / DIGIT / "_" / ".")`; `plain` = any character except `& | ( ) = \`.
- **Decision.** The parser skips nothing. A space where a field or `=` is expected ⇒ `QUERY_SYNTAX` with its position. A space inside a value is part of the value.
- **Consequences.** `name=John Smith` works; `name = John` is a clear 400 instead of a silent mismatch. Covered in T-QRY-01/02.

## ADR-19 `primaryField` restricted to `[A-Za-z0-9_]{1,255}` (spec Q3)
- **Context.** The spec limits the field to 255 bytes but not its characters; we dropped dotted paths and escapes from the query language (scope M6).
- **Decision.** Creating a collection whose `primaryField` falls outside that set ⇒ `400 INVALID_NAME`.
- **Consequences.** Every primary key can always be queried and use the `primary-index` plan. T-CAT-03.

## ADR-20 Build order: walking skeleton first, then thicken
- **Context.** 12 days to the assumed deadline, ~70 h of steps, and nothing built yet. The step plan is grouped by package, which invites building every layer fully before connecting any.
- **Decision.** Sequence the existing steps in three slices ([[Way of working]]): A = create/insert/get over HTTP with the in-memory commit; B = WAL, recovery and the full API; C = crash proof, S1 proof and demo. Track on a Kanban board with one-week sprints.
- **Consequences.** Integration problems show up in week 1, and something demonstrable exists from the end of slice A. A few stubs (minimal planner, minimal `trafikd`) are written early and completed later; that rework is small.

## ADR-21 Owner rebalance and slice-safe dependencies
- **Context.** Checking the slice order of ADR-20 against the step plan showed slice A steps that needed slice B steps (18 → 14, 39 → 35/38, 49/50 → 46/48), and SD carried both the pager's helpers and the whole S1 proof in the busiest week.
- **Decision.** SD owns steps 1, 2, 4, 5; DI owns 58–61 and 66. Step 18 checks only the checksum and step 14 adds `Validate` later; `DropCollection` and the reopen test move from step 39 to 40; handlers 49/50 need only the router in slice A and are wrapped by middleware in slice B. Step 0.6 runs in slice A.
- **Consequences.** Every **Needs** line points backwards in time. Nothing is dropped; three steps are split across two slices, which [[Step-by-step build plan]] spells out on each step.

## ADR-22 Day-by-day schedule, fake page source, second owner rebalance
- **Context.** Third review of the plan (8 Dec, evening). Three problems: (1) DI's catalog and index steps (32, 33, 36, 37) needed SD's engine steps 18–21, the last steps of SD's slice A, so DI would sit idle and the skeleton depended on one person finishing 13 steps in a row; (2) step 40 needed 35, which needs recovery (29), so `PUT`/`DELETE` over HTTP and the crash harness (54 needs 46) were pushed to the last two days; (3) the plan notes disagreed on what is required at the end (Implementation plan: crash matrix FP1–FP11 and T-MOD-01; step plan cut list: FP5–FP11 and T-MOD-01 may be cut), and the slice A date (Fri 11) assumed about four steps per person per day.
- **Decision.** (1) New step 0.7: an in-memory fake `PageSource`/`Tx` so DI and IQ can build and test catalog, index and executor code before the engine lands; each of those tests also runs on the real engine once step 21 is merged. (2) The reopen check moves from step 40 to step 35, so 40 needs only 34, 38, 39; the torn-tail case of 57 needs only 54. (3) Step 4 (fault points) and step 14 (page validation) move from SD to IQ. (4) [[Way of working]] plans day by day at about three steps per person on weekdays and two on weekend days, with dated tripwires for cutting. (5) The single source of truth for "required at the end" is the cut list at the end of [[Step-by-step build plan]]; [[Implementation plan]] and [[Milestone plan]] point to it.
- **Consequences.** The first `curl` round trip moves to **Mon 14** (honest at this pace) but no one waits for anyone for more than half a day. Sun 13 is a working day, not a buffer; the buffer is the cut list. Supersedes the owner of step 4 in ADR-21 and the slice dates in ADR-20.

## ADR-23 Drop the extras beyond the requirements
- **Context.** Review of 8 Dec: the database design is about as small as the requirements allow (WAL + recovery for M8/M9, checksums and the fault hook for NFR 5.5, `flock` for 5.3, the RWMutex for S1). The extra weight was in testing and hardening that no requirement asks for.
- **Decision.** Drop steps 14 (page structure validation), 56–57 (crash points FP5–FP11 and other corruption cases; the torn-tail case moves into 55), 60–61 (visibility, fairness and stress tests), 64 (model-based test), 65 (10-minute fuzz runs; the seed corpora still run in `go test`) and 68–69 (LRU page cache). Two simplifications: after a failed WAL append that can't be rolled back, a failed `fsync`, or a failed checkpoint, the server **logs and exits**; there is no "poisoned" state, and the next start recovers from the WAL. On shutdown the server waits for running requests; there is no `BaseContext` cancellation.
- **Consequences.** About 60 steps instead of 70, and Sat 19 becomes a buffer day. Every requirement in [[Requirements traceability]] still has at least one test. Notes that still describe a dropped piece ([[Page cache]] LRU, [[Crash test matrix]] FP5–FP11, [[Test strategy]] rows) carry a banner pointing here. Supersedes the poisoned state of invariant 6 and ADR-12's "poisoned" wording (an `fsync` is still never retried).
