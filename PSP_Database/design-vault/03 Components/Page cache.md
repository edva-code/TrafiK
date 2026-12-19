---
tags: [component]
packages: [internal/storage]
requirements: [NFR-5.4, S1, M9]
---
# Page cache

> [!warning] Partly dropped (ADR-23, 8 Dec)
> The clean-page LRU is not built. Only the dirty table below is part of the design; ignore the LRU parts.

Two separate structures with **different locking rules**. Mixing them up is the most likely S1 bug.

| | Dirty table | Clean LRU (optional) |
|---|---|---|
| Holds | pages committed since last checkpoint (not yet in `X.db`) | recently read pages identical to `X.db` |
| Mandatory? | **Yes** (no-steal WAL, ADR-03) | No (ADR-06) |
| Evictable? | **Never** before checkpoint | Yes, LRU |
| Written by | `Publish`, `Checkpoint` (exclusive lock) | readers *and* writers (on every hit/miss) |
| Lock | none of its own: the db RWMutex is enough | **own `sync.Mutex`** |
| Size bound | WAL checkpoint threshold (default 16 MiB of images) | `-cache-bytes` (default 64 MiB) |

## Why the LRU needs its own mutex even for readers
An LRU `Get` moves the entry to the front of the list. That's a write. Ten readers hitting the cache at once are ten concurrent writers to the list ⇒ data race. Rules:
1. Lock `cache.mu` only around **map + list operations**. Never across `ReadAt`, decode, CRC or any I/O.
2. Miss path: `lock → lookup → unlock → ReadAt+verify (no lock) → lock → insert if still absent → unlock`.
3. Hits/misses counters are `atomic.Uint64`, read by `/stats` without the mutex.
4. Lock order is always `db.mu` → `cache.mu`. Nothing takes `db.mu` while holding `cache.mu`.

If contention ever shows up in the demo profile, shard the LRU by `pageID % 16` (16 mutexes). Don't do it up front.

## Implementation sketch (shape)
`container/list` + `map[uint32]*list.Element`, element value `{id, *Page}`. Byte budget: `cap = cacheBytes / pageSize` entries.

## Interaction with writes
- `Publish(id)` removes `id` from the LRU (the dirty table now wins anyway, but this avoids stale memory).
- `Checkpoint` may move flushed pages into the LRU so the next read is still a hit.

## /stats
`cacheHitRate = hits / (hits + misses)` (only if LRU built). `checkpointPending = len(dirty) > 0`.

## Tests
T-CON-05: 32 goroutines × random `Get` on a small cache under `-race`; assert no race, `hits+misses == total gets`, size never exceeds cap. Plus a unit test of LRU order.
