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
