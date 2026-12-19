---
tags: [scope]
---
# Scope and deltas

Baseline: *TrafiK – Implementation scope (Non-relational DBMS)* PDF. This note records what changed after it was written and pins down every "simplified" item so nobody has to guess.

## Changes since the scope PDF
| Item | Scope PDF said | Now | Why it matters |
|---|---|---|---|
| **M10** Cross-platform | Simplified: Linux tests, Win/macOS cross-compiled | **Dropped. Linux only.** | We can use `syscall.Flock` and Linux `fsync` semantics directly, no portability layer, no Win/macOS CI jobs. The on-disk format stays little-endian / UTF-8 anyway because §6.7 requires it. |
| **S1** Multiple concurrent readers | Won't do (one global lock) | **Required.** Reads concurrent, writes serialised, one database-level lock (W3: no page-level locking). Lecturer wants **≥ 10 concurrent read queries demonstrated**. | Everything shared between readers (page cache, file offset, stats, catalog) must be safe under concurrent access. See [[Concurrency and locking]] and [[Concurrent readers demo]]. |
| NFR 5.3 | "One operation at a time" | Reads in parallel, writes one at a time, readers and writers exclude each other | 64 simultaneous connections still required. |

## Requirement decisions (final)
| ID | Decision | Exact boundary of what we build |
|---|---|---|
| M1 | Will do | Page 0 header, page size 512 B–64 KiB (power of two, default 4 KiB), CRC-32 on every page, reopen without restating page size. |
| M2 | Will do | Slot directory exactly per §6.7, records packed from the end, no padding, O(1) slot lookup. |
| M3 | Will do | Tombstone = flag + counter. Compact when `tombstoneCount ≥ 0.7 × slotCount`. Empty overflow pages unlinked (not reused, no free list). |
| M4 | Simplified | FNV-1a 64 + overflow chains + duplicate/missing key checks. **Bucket count fixed at creation** (default 64, 1..16,777,216). No rebuild at fill ratio 0.8. `entryBytes` is still maintained so `/stats` can report load factor and warn. |
| M5 | Won't do | No secondary indexes. Index endpoints: `GET /collections/{n}/indexes` lists only the primary index; `POST`/`DELETE` return 501 *(our choice, document in README)*. Catalog format keeps `IndexMeta` so M5 could be added later. |
| M6 | Simplified | All record & collection endpoints, paging, `plan` field, §7.4 error codes. Query: `=`, `&`, `\|`, parentheses. **No backslash escapes, no dotted nested fields.** Planner: `primary-index` or `full-scan`. |
| M7 | Simplified | Create/list/drop at runtime, isolated. Dropped pages are not reused, file doesn't shrink. |
| M8 | Will do | Via M9: ack only after the WAL `fsync`. |
| M9 | Simplified | Whole-page WAL with commit groups, replay on unclean start, checkpoint on shutdown and at a log-size threshold. **No-steal**: dirty pages stay in memory until checkpoint. Crash tests: kill before/after commit plus torn log tail. |
| M10 | Dropped | — |
| S1 | **Will do** | See above. |
| S2, C1, C2 | Won't do | — |
| W1–W5 | Respected | W3 in particular: one database lock, no page locks. |

## Operational endpoints
- `GET /health` as specified.
- `GET /stats` reduced: `pageSize`, `pageCount`, `checkpointPending`, per-collection `records`, `pages`, `tombstones`, primary-index `loadFactor` + warning above 0.8. **Added for S1:** `readersActive`, `readersMax` (high-water mark). `cacheHitRate` only if the optional LRU is built.

## NFR stance (unchanged except 5.3)
- 5.1 Performance: measured and reported, not guaranteed (benchmark at 100k records).
- 5.2 Durability/atomicity: met. Each request atomic, including a multi-record DELETE.
- 5.3 Concurrency: **met as revised**: N readers ‖, 1 writer, 64 connections, second process refused by `flock`.
- 5.4 Limits: enforced with their status codes. Memory bounded by the checkpoint threshold (+ LRU size if built).
- 5.5 Reliability/observability/security: met (no-crash on bad input, magic/version/checksums, per-request log with plan, recovery log, loopback bind, fault-injection hook).

Links: [[Requirements traceability]] · [[Decision log]]
