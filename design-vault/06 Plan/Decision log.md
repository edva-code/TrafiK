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
