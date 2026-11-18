---
tags: [plan]
updated: 2026-12-08
---
# Implementation plan (PR by PR)

The order to build the database in, one reviewable PR at a time. Every step names its owner area, what it depends on, what goes in it, and the tests that must be green before merge. Design details live in the component notes; this note only sequences them. Milestone grouping and dates: [[Milestone plan]]. The detailed one-sitting steps are in [[Step-by-step build plan]]. Decisions referenced as ADR-n: [[Decision log]].

**Owners (scope PDF areas):** **SD** storage & durability · **DI** data & indexing · **IQ** interface & quality.
**Three parallel tracks:** SD builds pages → WAL; DI builds codec → catalog/index; IQ builds CI → parser → HTTP. They meet at the engine API agreed in step 0.

> [!note] Owner changes (ADR-21)
> In DI1 the CRC, FNV, fault-point and flock parts go to **SD** (steps 1, 2, 4, 5); DI keeps `util.Error` (step 3). J1 (S1 proof) goes to **DI + IQ**. ADR-22 then moves the fault points to **IQ**, gives page decode validation (part of SD1) to **IQ**, and adds an in-memory fake page source (step 0.7, DI) so DI3/DI4 don't wait for SD4. The tables below keep the original grouping; [[Step-by-step build plan]] has the current owner on every step and [[Way of working]] the day-by-day order.

---

## 0. Before any code (Tue 8 Dec, one call, ~2 h)
1. **Spec in the repo.** ✅ `PSP_database.pdf` is committed. Still to do: check the §6.7 tables against [[Pager and file format]] and [[WAL, checkpoints and recovery]] byte by byte. (The PDF named *Technical Specification* in the repo is the transit-app spec.) Note: text copied out of the PDF loses underscores; error codes are `QUERY_SYNTAX`, `INVALID_NAME` etc., and collection names may contain `_`.
2. **Spec questions** — answered (ADR-17..19):
   - **Q1** Query values are **not** canonicalised: `age=34.0` does not match `34` (§2 / §6.5: the field's canonical text is compared with the query value as written). → ADR-17
   - **Q2** No whitespace around operators: the field grammar has no space, so `name = x` is `QUERY_SYNTAX`; inside a value a space is a literal character. → ADR-18
   - **Q3** `primaryField` restricted to `[A-Za-z0-9_]{1,255}`. → ADR-19
3. **Freeze the seams** (names and shapes, written into the vault, not code): `util.Error` + error constructors list; `storage.Page`; `PageSource { Get }`; `Tx { Get, Writable, Alloc, PreformatRun }`; `engine.DB { Open, View, Update, Stats, Close }`; engine CRUD methods (`CreateCollection`, `DropCollection`, `Insert`, `Replace`, `DeleteWhere`, `Query`); `wal.Log { Append, Replay, Reset }`.
4. **Repo clean-up** (local only, see [[Go project layout]]): keep `hello.go`, add `.gitattributes`, fix `.gitignore` and `README.md`.
5. Agree the deadline (open question in [[00 Home]]) and pick cut-line items in advance.

---

## Track SD — storage & durability

| # | PR | Depends | Contents | Done when |
|---|---|---|---|---|
| SD1 | `storage`: header + page codec | DI1 | Offset constants (§6.7), header encode/decode/verify, page header accessors, `Seal` (page CRC with bytes 17–20 zeroed; header CRC over 0–34), **decode validation** list ([[Slotted pages and compaction]]) | T-STO-02, T-STO-03, T-STO-04, T-STO-F1 |
| SD2 | `storage`: slotted page ops | SD1 | Insert / Get / Delete / NeedsCompaction / Compact / Iterate on a buffer; fit rule `n+5 ≤ free` | T-STO-05..08, T-STO-10 |
| SD3 | `storage`: pager | SD1, DI1 (flock) | `Open` (O_CREATE → flock → initialise-if-empty → verify; `-page-size` mismatch refused), `Get` (dirty → file, `ReadAt` only), dirty table, `Publish`, in-memory header | T-STO-01, T-STO-04, T-STO-11 |
| SD4 | `engine` skeleton | SD3 | `DB.mu` RWMutex, `View`, `Update`, `Tx` working set (`Get`/`Writable`/`Alloc`/`PreformatRun`), **in-memory commit** = seal + publish + apply header copy (WAL slot left empty). This unblocks DI3/DI4. | unit tests: rollback leaves nothing; Writable never returns a published page |
| SD5 | `wal`: format | DI1 | Header, entry encode/decode, contiguous LSNs, `Append` (chunked `WriteAt` at tracked offset, truncate-back on error), `Sync`, `Reset` (truncate + sync), reader with every stop rule, create + dir fsync | T-WAL-01, T-WAL-02, T-WAL-03, T-WAL-F1 |
| SD6 | commit path | SD4, SD5 | `Tx.commit`: seal → `wal.Append` → fsync → publish → apply catalog delta; log and exit on fatal errors (ADR-23); fault points `tx.before-wal`, `wal.*`, `tx.after-publish` | T-WAL-11, crash FP1–FP4 |
| SD7 | checkpoint + close | SD6 | Threshold trigger inside the writer's lock; page 0 written last from the in-memory header; log and exit on error; `Close` (checkpoint → clean flag → delete WAL → dir fsync → unlock) | T-WAL-05, T-WAL-07, (FP5–FP11 dropped, ADR-23) |
| SD8 | recovery + startup | SD7 | Full open sequence (ADR-13/14): clean → drop WAL; unclean → replay, skip ≤ `lastCheckpoint`, re-read page 0, checkpoint, create WAL, then `cleanShutdown=0`; `ready` flag; recovery log line | T-WAL-04, T-WAL-08, T-WAL-09, T-WAL-10, FP8, FP11 |
| SD9 | crash harness + matrix | SD8, DI4 | Child-process harness (`TestCrashChild`), every FP × victim {insert, multi-delete, create}, corruption cases, post-case invariants | T-WAL-06, T-CAT-05, FP10 |

## Track DI — data & indexing

| # | PR | Depends | Contents | Done when |
|---|---|---|---|---|
| DI1 | `util` | — | CRC helpers (one per "which bytes" rule), FNV-1a, `Error` + constructors per §7.4 row, `faultpoint` (atomic-gated, `os.Exit(137)`), `flock` wrapper | T-COD-01, T-COD-02 |
| DI2 | `codec` | DI1 | JSON intake (top-level object, depth ≤ 32, duplicates, UTF-8, compact), canonical text (incl. out-of-range ⇒ none), primary-key rules, record-entry encode/decode with bounds checks | T-COD-03..05, T-COD-F1 |
| DI3 | `catalog` | SD4, DI2 | Record encode/decode (330 B / 276 B), load chain at open, Create (validation → `PreformatRun` → 2 records, new catalog page via `Alloc` if full), Drop (tombstone + compact), Lookup/List, **page-only `loc`**, lowest-free collection id, delta applied on commit | T-CAT-01, T-CAT-03, T-CAT-04, T-CAT-06, T-CAT-07 |
| DI4 | `index` + engine CRUD | DI3 | `Find`/`Insert`/`Delete`/`Replace`/`ScanBucket`/`ScanAll` over `PageSource`; overflow alloc + unlink; counters (`recordCount`, `entryBytes`) in the same Tx; engine CRUD methods; page-read tracer test helper | T-IDX-01..05, T-CAT-02 |

## Track IQ — interface & quality

| # | PR | Depends | Contents | Done when |
|---|---|---|---|---|
| IQ1 | layout + CI | — | Directories from [[Go project layout]], CI workflow (vet, gofmt, `-race`, crash job, build), dependency-direction test | CI green on an empty skeleton |
| IQ2 | `query` parser | DI1 | Lexer + recursive descent, positions, limits (8 KiB, depth 64), AST flattening, printer for the round-trip fuzz | T-QRY-01, T-QRY-02, T-QRY-F1 |
| IQ3 | planner + executor | IQ2, DI4 | Plans (Eq / And / Or-by-buckets / full scan), executor (total, offset, limit, ctx check every N pages), DELETE-by-query inside a Tx (mark per page, compact once) | T-QRY-03..06 |
| IQ4 | `api` | IQ3 | All 12 routes, middleware (recover, ready gate, request log, body limit, media type, strict params), JSON 404/405, error mapping, envelopes, `/health`, `/stats` (pages/tombstones computed by walking chains under RLock) | T-API-01..07, T-API-10 |
| IQ5 | `cmd/trafikd` | IQ4, SD8 | Flags, slog, startup order (lock → verify → listen → recover), graceful shutdown | T-API-08, T-API-09 |

## Joint (after the tracks meet)

| # | PR | Owner | Depends | Contents | Done when |
|---|---|---|---|---|---|
| J1 | S1 proof | DI + IQ | IQ5 | Reader gauges, `onReadLocked` hook, `-demo-read-delay`, `-serialize-reads`, rendezvous + fairness + stress tests | T-CON-01..05 |
| J2 | S1 demo | IQ | J1 | `cmd/readdemo` timeline, HTTP timing test, artifact output | T-CON-06, demo prints 16 overlapping |
| J3 | Hardening | all | J1 | Model-based test, fuzz runs (10 min each), 100k benchmark, README (limits, bind warning, 501s, memory bound = checkpoint threshold + largest request, Create latency for huge `bucketCount`), optional LRU last | T-MOD-01, T-PRF-01, T-PRF-02 |

### Critical path
`DI1 → SD1 → SD3 → SD4 → DI3 → DI4 → IQ3 → IQ4 → IQ5 → J1 → J2`, with `SD5 → SD6 → SD7 → SD8 → SD9` running alongside DI3/DI4. Crash safety lands without blocking CRUD, because SD4's in-memory commit has the same shape SD6 later fills in. IQ1 and IQ2 can start on day 1.

---

## Review checklist (every PR)
- [ ] Only `ReadAt`/`WriteAt` on `X.db`; no `Seek`/`Read`/`Write` (invariant 4)
- [ ] No mutation of a `*Page` obtained from `Get` — only from `Writable`/`Alloc` (invariant 1)
- [ ] No lock taken outside `View`/`Update`; no `View` inside `View`; no lock held across network I/O
- [ ] New shared state is added to the table in [[Concurrency and locking]]
- [ ] Every error that reaches `api` is a `util.Error` with a §7.4 code
- [ ] Every post-WAL failure path logs and exits (invariant 6); no retried `fsync`
- [ ] Every test carries its ID comment; [[Requirements traceability]] updated if IDs were added
- [ ] `go test -race ./...` green locally

## Definition of done (release)
- Every row of [[Requirements traceability]] has its tests green in CI.
- Crash matrix FP1–FP4 and the torn-tail case green. FP5–FP11, the other corruption cases and T-MOD-01 are green too, unless they were cut by the cut list at the end of [[Step-by-step build plan]].
- S1 rendezvous proof green, plus the demo rehearsed with the negative control.
- README states what is simplified (scope deltas) and the measured performance numbers.
