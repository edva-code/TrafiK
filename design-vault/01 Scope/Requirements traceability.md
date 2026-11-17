---
tags: [scope, traceability]
---
# Requirements traceability

Every requirement in scope → where it's designed → which package owns it → which tests prove it → which milestone delivers it. Test IDs are defined in [[Test strategy]]; milestones (MS0–MS6) in [[Milestone plan]].

Status legend: ✅ full · 🟡 simplified (see [[Scope and deltas]]) · ❌ out of scope · 🚫 Will-not-have (respected)

## Functional
| ID | Requirement (acceptance, short) | Scope | Design note | Package | Tests | MS |
|---|---|---|---|---|---|---|
| M1 | One file of fixed pages; header has version, page size, page count; non-default page size reopens; WAL only while running | ✅ | [[Pager and file format]] | storage | T-COD-02, T-STO-01, T-STO-02, T-STO-03, T-STO-04, T-WAL-05, T-API-08 | MS1 |
| M2 | Slot directory (offset, length, status), no padding, O(1) in-page lookup | ✅ | [[Slotted pages and compaction]] | storage | T-STO-05, T-STO-06, T-STO-F1 | MS1 |
| M3 | Delete = flag + counter without rewrite; deleted never returned; compact at 70 % freeing space, preserving live records | ✅ | [[Slotted pages and compaction]] | storage, index | T-STO-07, T-STO-08, T-STO-09, T-IDX-05 | MS1, MS3 |
| M4 | Hash primary index: duplicate/missing key rejected; constant page reads per lookup (+ chain) | 🟡 fixed bucket count, no rebuild | [[Primary hash index]] | index | T-COD-01, T-COD-05, T-IDX-01, T-IDX-02, T-IDX-03, T-IDX-04 | MS3 |
| M5 | Secondary hash indexes | ❌ | catalog keeps `IndexMeta` format; endpoints 501 | — | T-API-02 (501 path) | — |
| M6 | CRUD over HTTP+JSON; query `=`, `&`, `\|`, `()`; malformed query ⇒ 400 with position, no change; limit/offset paging | 🟡 no escapes, no dotted fields | [[Query language and planner]], [[HTTP API]] | api, query, codec | T-QRY-01..06, T-QRY-F1, T-COD-03, T-COD-04, T-COD-F1, T-API-01..04, T-API-10 | MS4 |
| M7 | Create/list/drop collections at runtime; isolation; same field names don't interfere | 🟡 dropped pages not reused | [[Catalog and collections]] | catalog | T-CAT-01, T-CAT-02, T-CAT-03, T-CAT-04, T-CAT-06, T-CAT-07 | MS3 |
| M8 | Acknowledged write survives restart; data present after clean shutdown | ✅ | [[WAL, checkpoints and recovery]] | storage, wal, engine | T-WAL-05, T-WAL-06 (FP3, FP4), T-MOD-01 | MS2 |
| M9 | WAL before db file; kill ⇒ acked present, unacked absent; no half page; checkpoint empties log | 🟡 no-steal; kill-based tests | [[WAL, checkpoints and recovery]], [[Crash test matrix]] | wal, storage, engine | T-WAL-01..11, T-WAL-F1, T-CAT-05 | MS2 |
| M10 | Cross-platform | ❌ dropped (Linux only) | LE/UTF-8 format kept per §6.7 | codec | T-STO-03 (format is still byte-exact) | — |
| **S1** | **Reads concurrent, writes serialised; ≥ 10 concurrent reads demonstrated** | ✅ **new** | [[Concurrency and locking]], [[Page cache]], [[Concurrent readers demo]] | engine, storage | T-CON-01..06, T-API-06 | MS5 |
| S2 | Result caching | ❌ | — | — | — | — |
| C1 | Compression | ❌ | — | — | — | — |
| C2 | Slotted array optimisation | ❌ | — | — | — | — |
| W1 | No range/sorted index | 🚫 | grammar has `=` only | query | T-QRY-01 (`<`, `>` rejected) | MS4 |
| W2 | No schemas | 🚫 | only primary field validated | codec | T-COD-05 | MS0 |
| W3 | Database-level, not page-level, locking | 🚫 | one `RWMutex`, no page latches | engine | T-CON-01, code review | MS5 |
| W4 | Single process/machine | 🚫 | `flock` | util | T-STO-11 | MS1 |
| W5 | No auth | 🚫 | loopback bind + startup warning | api | T-API-09 | MS4 |

## Non-functional
| ID | Requirement | Scope | Design note | Package | Tests | MS |
|---|---|---|---|---|---|---|
| 5.1a | PK lookup p99 < 1 ms, pages read independent of size | measured | [[Primary hash index]] | index | T-IDX-03, T-PRF-01 | MS6 |
| 5.1b | Full scan ≥ 200 MB/s | measured | [[Query language and planner]] | query | T-PRF-01 | MS6 |
| 5.1c | Writes p99 < 5 ms, 1,000 durable writes/s | measured (device-dependent) | [[WAL, checkpoints and recovery]] | wal | T-PRF-01 | MS6 |
| 5.1d | `/stats` warns above load-factor threshold | ✅ | [[Catalog and collections]] | api, catalog | T-API-01 | MS4 |
| 5.1e | Clean open < 50 ms; recovery ∝ log size | ✅ | [[Pager and file format]] | storage | T-PRF-02 | MS6 |
| 5.2a | Ack only after log reaches the device | ✅ | invariant 3 | wal, engine | T-WAL-06 FP3/FP4 | MS2 |
| 5.2b | Each request atomic incl. multi-record DELETE | ✅ | one Tx = one commit group | engine | T-WAL-06 (DELETE victim), T-CON-02 | MS2, MS5 |
| 5.2c | No half-written page visible; indexes never reference deleted records; every live record reachable | ✅ | invariants 1–2 | storage, wal | T-WAL-03, Crash matrix invariants | MS2 |
| 5.3a | ~~Serialise everything~~ → readers ‖, writers serialised | ✅ revised | [[Concurrency and locking]] | engine | T-CON-01..04 | MS5 |
| 5.3b | ≥ 64 simultaneous connections, queued not refused | ✅ | [[HTTP API]] | api | T-API-06 | MS4 |
| 5.3c | Reads go through the pager | ✅ | [[Pager and file format]] | storage | design review, tracer tests | MS1 |
| 5.3d | One process per db via advisory lock, immediate clear failure | ✅ | `syscall.Flock` | util | T-STO-11 | MS1 |
| 5.4 | Limits table (page size, 16 TiB, record ≤ page, 4,096 collections, field 255 B, body 256 KiB) with codes | ✅ | each component | all | T-STO-02, T-STO-10, T-CAT-03, T-CAT-04, T-API-03 | MS1–MS4 |
| 5.4m | Memory bounded (128 MiB with 64 MiB cache) | 🟡 bounded by checkpoint threshold (+ LRU if built) | [[Page cache]] | storage | T-WAL-07, T-CON-05 | MS6 |
| 5.5a | No input crashes the server; error has status + code + message | ✅ | [[HTTP API]] middleware | api | T-API-02, T-API-10, all fuzz targets | MS4, MS6 |
| 5.2d | Post-log failure never loses acknowledged data (fail-stop, invariant 6) | ✅ added | [[WAL, checkpoints and recovery]] | wal, engine | T-WAL-11 | MS2 |
| 5.5b | Corruption detected (magic, version, checksums), file refused | ✅ | [[Pager and file format]] | storage, wal | T-STO-04, Crash matrix corruption cases | MS1, MS2 |
| 5.5c | Every request logged with plan; recovery logged with counts | ✅ | [[HTTP API]], [[WAL, checkpoints and recovery]] | api, engine | T-API-05, T-WAL-08 | MS2, MS4 |
| 5.5d | Loopback by default, warning documented; names are data not paths | ✅ | [[HTTP API]] | api | T-API-09, T-CAT-03 | MS4 |
| 5.5e | One-way package deps; storage testable without HTTP | ✅ | [[Architecture overview]] | all | dependency-direction test | MS0 |
| 5.5f | Hook to abort at a chosen point in a write | ✅ | `util/faultpoint` | util | T-WAL-06 | MS2 |

## Interface (§7) checklist
| Item | Test |
|---|---|
| All 12 routes in §7.3 (index create/drop answer 501) | T-API-01 |
| Read envelope `total, limit, offset, plan, records` | T-API-01, T-QRY-04 |
| `plan` ∈ {`primary-index`, `full-scan`} | T-QRY-03 |
| Status/error codes: QUERY_SYNTAX, INVALID_JSON, MISSING_KEY, INVALID_KEY, INVALID_NAME, MISSING_QUERY, NO_COLLECTION, NO_RECORD, DUPLICATE_KEY, ALREADY_EXISTS, RECORD_TOO_LARGE, INTERNAL, RECOVERING, LIMIT_REACHED, 415 | T-API-02, T-API-07 |
| `/health`, `/stats` (reduced + `readersActive`, `readersMax`) | T-API-01, T-CON-06 |

> [!check] Spec check (step 0.2, 8 Dec)
> Checked against the §7.4 table, read with its underscores restored. Each status matches: 400 for QUERY_SYNTAX, INVALID_JSON, MISSING_KEY and MISSING_QUERY; 404 for NO_COLLECTION and NO_RECORD; 409 for DUPLICATE_KEY and ALREADY_EXISTS; 413 for RECORD_TOO_LARGE (record over one page, or body over 256 KiB); 500 INTERNAL; 503 RECOVERING; 507 LIMIT_REACHED.
> - `INVALID_KEY` and `INVALID_NAME` are missing from the §7.4 table, but the spec defines both in its text: INVALID_KEY in §6.5 and INVALID_NAME in §6.10 and §7. Both are 400. We keep them.
> - `UNINDEXABLE_FIELD` (400) is deliberately absent, because index create answers 501 (M5 out of scope).
> - The spec gives **415 without a code string**, and our own 405, 501 and catch-all 404 have none either. They need names; see the open question in [[00 Home]].
> - The route count matches: 10 routes in §7.3 plus `/health` and `/stats` makes 12.

## Coverage check
- Every in-scope row has ≥ 1 test and exactly one milestone owner. ✔
- Every test ID in [[Test strategy]] appears in this note at least once. *(Re-check when adding tests.)*
