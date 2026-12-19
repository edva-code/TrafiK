---
tags: [testing]
---
# Test strategy

> [!warning] Partly dropped (ADR-23, 8 Dec)
> Dropped tests: T-STO-F1, T-CON-02..05, T-MOD-01, the 10-minute fuzz runs, and the poisoned part of T-WAL-11 (now: `fsync` error ⇒ process exits, reopen recovers).

## Layers
| Layer | Where | Tooling | Runs in CI |
|---|---|---|---|
| Unit + golden bytes | each package | table-driven `testing`, `testdata/*.hex` fixtures | yes |
| Fuzz | codec, storage, wal, query | native Go fuzzing; seeds run as unit tests | seeds yes; long runs locally |
| Model-based | engine | random op sequences vs a `map[string][]byte` reference, with reopen | yes (fixed seed + 1 random) |
| Crash / fault injection | engine | subprocess + `TRAFIK_CRASH_AT` fault points, WAL truncation | yes |
| Concurrency | engine, api | `-race`, rendezvous test, stress | yes |
| HTTP integration | api | `httptest.NewServer`, real engine on `t.TempDir()` | yes |
| Benchmarks | engine, api | `b.Loop`, 100k records | no (manual, results in README) |

## Conventions
- Every test that touches files uses `t.TempDir()`.
- Durability tests never pass `-no-sync`.
- A **page-read tracer** (`PageSource` wrapper counting `Get` ids) is shared test infrastructure: used by M4 constant-read test, M7 isolation test, and planner tests.
- Each test name contains its ID in a comment: `// T-STO-05` so `grep` maps matrix ↔ code.
- `go test -race ./...` is the default; a PR without it green doesn't merge.
- Goroutine leaks: end of `TestMain` in `engine`/`api` checks `runtime/pprof` `goroutineleak` profile (GA in Go 1.27) or simply `runtime.NumGoroutine()` settles.

## Test catalogue
### Codec / util
| ID | What |
|---|---|
| T-COD-01 | FNV-1a golden: `"42"`→`0x07EE7E07B4B19223` (bucket 35/64), `"Doe"`→`0xE0B75919922BCEE3` |
| T-COD-02 | CRC-32 IEEE golden; page CRC computed with bytes 17–20 zeroed; header CRC over 0–34 |
| T-COD-03 | Canonical text table (`34.0`,`3.4e1`→`34`; `-0`→`0`; bools/null; object/array none) |
| T-COD-04 | JSON intake: duplicate name, depth 33, invalid UTF-8, non-object ⇒ INVALID_JSON; compact keeps order + number text |
| T-COD-05 | Primary key rules: 1–255 B string, whole ≤ 2^53, `42` ≡ `"42"`, MISSING/INVALID_KEY |
| T-COD-F1 | `FuzzValidateJSON` no panic, round-trip stable |

### Storage
| ID | What |
|---|---|
| T-STO-01 | Create ⇒ exactly one file after clean close; header fields; reopen 8 KiB db without flag |
| T-STO-02 | Page size: 256, 511, 513, 131072 rejected; 512, 4096, 65536 accepted |
| T-STO-03 | Golden header + page bytes at §6.7 offsets |
| T-STO-04 | Flipped byte in a page ⇒ CRC error on read; wrong `pageId` ⇒ error; bad magic/version ⇒ open refused |
| T-STO-05 | Slotted insert of mixed sizes: no padding (`Σ len == pageSize − dataStart`), slot lookup O(1) |
| T-STO-06 | Fit rule `n + 5 ≤ free` at the exact boundary |
| T-STO-07 | Delete sets flag, increments counter, entry bytes unchanged |
| T-STO-08 | Compaction at 70 % (and not at 69 %); live records byte-identical after; free space grows |
| T-STO-09 | Emptied overflow page unlinked; bucket page never unlinked |
| T-STO-10 | Record of `pageSize − 26` accepted, `+1` ⇒ 413 RECORD_TOO_LARGE |
| T-STO-11 | Second process opening same db fails immediately with clear message |
| T-STO-F1 | `FuzzPageDecode` random bytes ⇒ error not panic |

### WAL / recovery
| ID | What |
|---|---|
| T-WAL-01 | Entry encode/decode golden, checksum covers header + payload |
| T-WAL-02 | Group without commit ignored; commit with wrong count ignored |
| T-WAL-03 | Truncate WAL at **every** byte offset of a 3-group log ⇒ recovered state = prefix of complete groups |
| T-WAL-04 | Replay twice == replay once (idempotence) |
| T-WAL-05 | Checkpoint empties WAL; clean close deletes WAL and sets `cleanShutdown=1` |
| T-WAL-06 | Crash matrix FP1–FP11 ([[Crash test matrix]]) |
| T-WAL-07 | Threshold triggers checkpoint; dirty table size bounded |
| T-WAL-08 | Recovery log line has replayed/skipped/discarded counts |
| T-WAL-09 | Missing or short WAL with `cleanShutdown=0` ⇒ empty log; FP11 |
| T-WAL-10 | LSN contiguity: stale/non-contiguous entries after the tail never applied; groups with LSN ≤ `lastCheckpoint` skipped |
| T-WAL-11 | Append error ⇒ WAL rolled back to group start; later commits still recovered. fsync error ⇒ process exits 1, reopen recovers every acknowledged write |
| T-WAL-F1 | `FuzzWALReader` arbitrary log bytes ⇒ no panic, never applies an unchecked group |

### Catalog / index
| ID | What |
|---|---|
| T-CAT-01 | Create/list/drop collections; survive reopen and crash |
| T-CAT-02 | Same field names in two collections; query on A reads only A's pages (tracer) |
| T-CAT-03 | Name rules: 64 chars ok / 65 fail, bad chars, reserved names, primaryField 255/256 |
| T-CAT-04 | 4,096 collections ok, 4,097th ⇒ 507 (use 512 B pages + bucketCount 1 to keep it fast) |
| T-CAT-05 | `recordCount`/`entryBytes` correct after crash at every fault point |
| T-CAT-06 | Catalog page compaction: create 12 collections in one catalog page, drop 9 (compaction), insert into the remaining 3 ⇒ each one's counters correct, others' records untouched, survives reopen |
| T-CAT-07 | Create with large `bucketCount` (e.g. 262,144 at 512 B) keeps heap bounded (no WAL images for buckets); FP10; collection ids reused lowest-first after drops |
| T-IDX-01 | Record lands in `bucketBase + hash % bucketCount` (worked example) |
| T-IDX-02 | Duplicate (`42` vs `"42"`) ⇒ 409; missing ⇒ 400 |
| T-IDX-03 | Lookup page reads equal at 1k and 100k records (tracer), excluding chain length |
| T-IDX-04 | Overflow chain: fill bucket with `bucketCount=1`, chain grows, all findable |
| T-IDX-05 | Replace and delete; deleted never returned by any plan |

### Query / API
| ID | What |
|---|---|
| T-QRY-01 | Parser table incl. precedence `a=1&b=2\|c=3` ⇒ `(a=1&b=2)\|c=3`, parentheses, empty value |
| T-QRY-02 | Syntax errors report correct byte position |
| T-QRY-03 | Planner: primary-index vs full-scan for each AST shape; `plan` string in response |
| T-QRY-04 | limit default 100, 0 and 10001 rejected, offset beyond total ⇒ empty records, correct `total` |
| T-QRY-05 | `age=34` matches 34, 34.0 and `"34"`; case-sensitive strings; missing field never matches |
| T-QRY-06 | Plan equivalence: for random queries, `primary-index` result list (order included) == full-scan result list; `Or` of primary keys pages identically under both plans |
| T-QRY-F1 | `FuzzParse` no panic, positions in range |
| T-API-01 | Every endpoint happy path, exact envelopes from §7.3 |
| T-API-02 | Every §7.4 error code reachable and correct status |
| T-API-03 | 415 wrong content type; 413 body > 256 KiB |
| T-API-04 | DELETE without query ⇒ 400 MISSING_QUERY, nothing deleted |
| T-API-05 | Request log line contains method, collection, plan, matched, duration |
| T-API-06 | 64 simultaneous connections all answered |
| T-API-07 | 503 RECOVERING while ready flag false |
| T-API-08 | SIGINT ⇒ graceful shutdown, clean flag, single file left |
| T-API-09 | Default bind is 127.0.0.1 |
| T-API-10 | Unknown/repeated URL params ⇒ 400 with hint; mux 404/405 are JSON; `application/json; charset=utf-8` accepted |

### Concurrency (S1)
| ID | What |
|---|---|
| T-CON-01 | **Rendezvous proof**: 16 readers must all be inside `View` at once (see [[Concurrent readers demo]] §1) |
| T-CON-02 | Atomic visibility: seed records in groups of 100 sharing `batch=k`. Engine level: writer inserts a group of 100 in **one `Update`** or deletes `batch=k`. HTTP level: only `DELETE ?query=batch=k`, since POST inserts one record. 16 readers loop; every observed `total` is a multiple of 100 |
| T-CON-03 | Writer not starved: continuous 16-reader load, 50 writes complete within a bound |
| T-CON-04 | `-race` stress: 30 s mixed random ops (16 readers, 1–4 writers) + model check at end |
| T-CON-05 | LRU under 32 goroutines: no race, counters consistent, size ≤ cap |
| T-CON-06 | HTTP demo test: 16 slow reads finish in ≈ 1× delay, not 16× |

### Performance
| ID | What |
|---|---|
| T-PRF-01 | 100k × ~1 KB records: insert/s (durable), PK lookup p50/p99, full-scan MB/s, writes/s; record results in README |
| T-PRF-02 | Clean open of a 100k-record db < 50 ms |

### Model-based
| ID | What |
|---|---|
| T-MOD-01 | 10k random ops (insert/replace/delete/query/reopen/crash) on small pages + few buckets, compared to an in-memory model after each step |

Every row above is referenced from [[Requirements traceability]].
