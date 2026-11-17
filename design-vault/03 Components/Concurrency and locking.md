---
tags: [component, s1]
packages: [internal/engine, internal/storage]
requirements: [S1, W3, NFR-5.2, NFR-5.3]
---
# Concurrency and locking (S1)

**Goal:** reads run concurrently with each other; writes run one at a time and exclusively; control is database-wide (W3). Demonstrate ≥ 10 concurrent read queries.

## The lock
`engine.DB.mu sync.RWMutex`.

| Operation | Lock | Held from → to |
|---|---|---|
| `GET /{collection}`, `GET /collections`, `GET …/indexes`, `GET /stats` | `RLock` | after request parsing → after executor finished (before response write) |
| `POST/PUT/DELETE /{collection}`, collection create/drop | `Lock` | before planning/duplicate check → after Publish (+ checkpoint if triggered) |
| Checkpoint | inside the writer's `Lock` | — |
| `Close` | `Lock` | until file unlocked |
| Recovery | none (no readers exist yet; ready gate returns 503) | — |
| `GET /health` | none | — |

`engine` exposes it only through two methods, so nobody can forget to unlock:
- `View(ctx, fn func(v *View) error) error` — RLock, defer RUnlock.
- `Update(ctx, fn func(tx *Tx) error) error` — Lock, run fn, commit or roll back, maybe checkpoint, defer Unlock.

![[Lock state machine]]

## Shared state inventory
Everything readers touch concurrently, and why it's safe:
| State | Readers do | Writers do | Protection |
|---|---|---|---|
| file descriptor / offset | `ReadAt` | `WriteAt` at checkpoint | positional I/O ⇒ no shared offset; checkpoint excluded by Lock anyway |
| dirty table `map[uint32]*Page` | read | Publish / clear | RWMutex (Go maps allow concurrent reads with no writer) |
| `*Page` buffers | read | never (copy-on-write) | immutability (ADR-02) |
| clean LRU | read **and reorder** | insert/remove | own `sync.Mutex`, never held across I/O ([[Page cache]]) |
| catalog map + structs | read | apply delta after commit | RWMutex |
| in-memory header | read `pageCount` | replace after commit | RWMutex |
| stats counters | increment | increment | `atomic.Uint64` / `atomic.Int64` |
| `readersActive`, `readersMax` | inc/dec, CAS max | — | atomics |
| WAL file | — | append under Lock | RWMutex |
| `ready` flag | read | set at end of recovery | `atomic.Bool` |
| `poisoned` flag | read (gate ⇒ 500) | set on post-log failure (invariant 6) | `atomic.Bool` |

## Rules that keep it correct
1. **No lock upgrades.** A write never starts with RLock and "upgrades" (Go can't; it deadlocks). Writers take Lock from the start even for their read phase.
2. **No re-entrant locking.** `View` must not call `View` (a waiting writer between two RLocks of one goroutine ⇒ deadlock). Lint by review; a test runs nested paths with a waiting writer.
3. **Lock order:** `db.mu` → `cache.mu`. Nothing else.
4. **Don't hold locks across network I/O.** Parse request before locking; write response after unlocking.
5. **Context cancellation:** a client disconnect cancels `r.Context()`; the executor checks `ctx.Err()` every N pages during full scans and returns early, so abandoned scans don't block writers. Shutdown cancels the server's `BaseContext` after its grace period for the same reason. A writer checks `ctx` only **before** the WAL append; after that it always finishes.
6. **Always run `go test -race`.** Any new shared field must appear in the table above.

## Fairness
Go's `RWMutex`: once a writer calls `Lock`, new `RLock` calls block until the writer finishes ⇒ writers aren't starved by a stream of readers (T-CON-03). Cost: a reader arriving during a long scan + queued writer waits for both. Acceptable; documented.

## Instrumentation (needed for the demo)
- In `View`: after RLock, `n := readersActive.Add(1)`; update `readersMax` with a CAS loop; `defer readersActive.Add(-1)`.
- Expose both in `/stats` and in the request log line (`readers_active` at start).
- Optional `-demo-read-delay` flag: sleep inside the RLock section of each read to make overlap obvious to a human. Off by default.

## What S1 does **not** give
- No snapshot reads alongside writes (no MVCC). A read either sees all of a write or none of it because they never overlap.
- No page locks (W3).

Tests: T-CON-01..06. Demo: [[Concurrent readers demo]].
