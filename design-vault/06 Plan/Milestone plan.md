---
tags: [plan]
updated: 2026-12-07
---
# Milestone plan

Milestones are named **MS0–MS6** so they don't clash with requirement IDs M1–M10.

> [!warning] Time reality check
> The repo currently has only `go.mod`. The work below is about **68 hours**. At the scope PDF's team pace (≈ 20 h/week) that's ~3.5 weeks. The dates below assume a **Sun 20 Dec** deadline, which needs ≈ 34 h/week across the three of you, or using the cut line at the bottom. Replace the deadline once it's confirmed.

## Milestones
| MS | Goal | Est. | Area (owner) | Depends on | Done when (exit tests green) |
|---|---|---|---|---|---|
| **MS0** Foundations | Layout, CI, `util` (CRC, FNV, errors, faultpoint, flock), `codec` (LE, JSON v2 intake, canonical text, key rules) | 6 h | data & indexing + interface (CI) | — | T-COD-01..05, CI runs `vet` + `-race` |
| **MS1** Pages | Header create/open/verify, page codec + CRC + decode validation, slotted page ops, compaction, pager `Get` with `ReadAt`, dirty table, allocation + pre-format, **engine skeleton: `DB.mu`, `View`, `Update`, `Tx` working set with an in-memory commit (publish only, no WAL yet)** | 12 h | storage & durability | MS0 | T-STO-01..11 |
| **MS2** Durability | WAL format, `Tx` commit (seal → append → fsync → publish) with rollback + poison, checkpoint, recovery, clean flag, crash harness | 15 h | storage & durability | MS1 | T-WAL-01..11, crash matrix FP1–FP11 |
| **MS3** Data | Catalog load/create/drop, primary index insert/find/replace/delete, overflow chains, engine CRUD methods on `View`/`Tx` | 10 h | data & indexing | MS1 (uses the in-memory commit; becomes crash-safe automatically when MS2 lands) | T-CAT-01..07, T-IDX-01..05 |
| **MS4** Interface | Parser + planner + executor; all routes, middleware, error mapping, request log, `/health`, `/stats`, graceful shutdown | 12 h | interface & quality | parser: MS0 only. HTTP wiring: MS3 | T-QRY-01..06, T-API-01..10 |
| **MS5** S1 | Reader gauges, `onReadLocked` hook, demo flags, `cmd/readdemo`, race/stress tests (the RWMutex itself already exists from MS1) | 5 h | storage & durability + interface | MS3, MS4 (HTTP demo) | T-CON-01..06, demo prints 16 overlapping |
| **MS6** Hardening | Fuzz runs, model-based test, 100k benchmark + README numbers, optional LRU, README (bind warning, limits, 501s) | 10 h | interface & quality (+ all) | MS2–MS5 | T-PRF-01..02, T-MOD-01, fuzz 10 min each clean |

Total ≈ 70 h + review time. The PR-by-PR order is in [[Implementation plan]].

> [!tip] Make S1 cheap by building it in from MS1
> If MS1–MS3 follow invariants 1, 4 and 5 from [[Architecture overview]] (immutable pages, `ReadAt` only, all access via `View`/`Update`), MS5 is mostly *adding the RWMutex and tests*. If someone writes `f.Seek` or mutates a cached page in MS1, S1 gets expensive later. Reviewers: check for this.

## Schedule (assumes deadline Sun 20 Dec)

```mermaid
gantt
    title TrafiK DBMS build plan
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    excludes weekends

    section Foundations
    MS0 util + codec              :ms0, 2026-12-08, 1d
    CI pipeline                   :ci, 2026-12-08, 1d

    section Storage and durability
    MS1 header, pages, pager      :ms1a, after ms0, 2d
    MS2 WAL, Tx, recovery, crash  :ms2, after ms1a, 3d

    section Data and indexing
    MS3 catalog + primary index   :ms3, after ms1a, 2d

    section Interface and quality
    MS4a parser + planner         :ms4a, after ci, 3d
    MS4b HTTP routes + middleware :ms4b, after ms3, 2d

    section Concurrency S1
    MS5 RWMutex + race tests      :ms5, after ms3, 1d
    MS5 readdemo client           :ms5d, after ms4b, 1d

    section Hardening
    MS6 fuzz, model test, bench   :ms6, after ms5d, 1d

    section Milestones
    Insert/get/delete end to end  :milestone, after ms3, 0d
    Crash safe                    :milestone, after ms2, 0d
    Demo ready                    :milestone, 2026-12-18, 0d
```

Weekends are excluded from the bars but are the buffer.

## Week-by-week
### Week of 7 Dec
- [ ] Mon meeting: agree package interfaces (`PageSource`, `View`, `Tx`, `util.Error`) from [[Component diagram]] — 1 h, saves days later
- [ ] MS0 merged; CI green
- [ ] MS1 slotted page + pager merged
- [ ] Parser merged with fuzz target
- [ ] Start MS2 and MS3 in parallel (different owners)

### Week of 14 Dec
- [ ] MS2 crash matrix green
- [ ] MS3 CRUD through engine
- [ ] MS4 HTTP end to end, all error codes
- [ ] MS5 rendezvous test + `readdemo`
- [ ] Fri: dry-run the demo ([[Concurrent readers demo]] checklist)

### 19–20 Dec
- [ ] Benchmarks into README, final review, tag release

## Cut line (drop from the bottom up if short on time)
1. Optional clean-page LRU (ADR-06) — OS cache is fine for the demo
2. Long fuzz runs (keep seed corpora)
3. Model-based test T-MOD-01 (keep crash matrix)
4. `/stats` extras beyond required fields
5. Benchmark polish (keep one run with numbers)

**Never cut:** WAL + crash tests (M8/M9), S1 rendezvous proof + demo, §7.4 error codes, `-race` in CI.

## Ways of working (from the team agreement)
- Every PR reviewed by one other member; reviewer checks the invariants and that new shared state is listed in [[Concurrency and locking]].
- Notion board tasks = rows of the milestone table; link PRs to test IDs.
- AI policy: the vault explains *what* and *why*; each member writes the code.
