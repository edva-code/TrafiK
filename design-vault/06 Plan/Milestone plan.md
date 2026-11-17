---
tags: [plan]
updated: 2026-12-08
---
# Milestone plan

Milestones are named **MS0–MS6** so they don't clash with requirement IDs M1–M10.

> [!note] Order of work is now in [[Way of working]]
> Since 8 Dec (ADR-20, ADR-22) the work runs day by day as a walking skeleton (skeleton → durable → proof), not milestone by milestone. This note keeps only the estimates and the exit tests per milestone.

> [!warning] Time reality check
> The repo currently has only `go.mod`. The work below is about **68 hours**. At the scope PDF's team pace (≈ 20 h/week) that's ~3.5 weeks. A **Sun 20 Dec** deadline needs about three focused hours per person per weekday and two at weekends ([[Way of working]]), or using the cut line. Replace the deadline once it's confirmed.

## Milestones
| MS | Goal | Est. | Area (owner) | Depends on | Done when (exit tests green) |
|---|---|---|---|---|---|
| **MS0** Foundations | Layout, CI, `util` (CRC, FNV, errors, faultpoint, flock), `codec` (LE, JSON v2 intake, canonical text, key rules) | 6 h | storage & durability (CRC, FNV, flock) + data & indexing (errors, codec) + interface (CI, fault points) | — | T-COD-01..05, CI runs `vet` + `-race` |
| **MS1** Pages | Header create/open/verify, page codec + CRC + decode validation, slotted page ops, compaction, pager `Get` with `ReadAt`, dirty table, allocation + pre-format, **engine skeleton: `DB.mu`, `View`, `Update`, `Tx` working set with an in-memory commit (publish only, no WAL yet)** | 12 h | storage & durability | MS0 | T-STO-01..11 |
| **MS2** Durability | WAL format, `Tx` commit (seal → append → fsync → publish) with rollback + poison, checkpoint, recovery, clean flag, crash harness | 15 h | storage & durability | MS1 | T-WAL-01..11, crash matrix FP1–FP4 + torn tail (FP5–FP11 if time) |
| **MS3** Data | Catalog load/create/drop, primary index insert/find/replace/delete, overflow chains, engine CRUD methods on `View`/`Tx` | 10 h | data & indexing | MS1 (uses the in-memory commit; becomes crash-safe automatically when MS2 lands) | T-CAT-01..07, T-IDX-01..05 |
| **MS4** Interface | Parser + planner + executor; all routes, middleware, error mapping, request log, `/health`, `/stats`, graceful shutdown | 12 h | interface & quality | parser: MS0 only. HTTP wiring: MS3 | T-QRY-01..06, T-API-01..10 |
| **MS5** S1 | Reader gauges, `onReadLocked` hook, demo flags, `cmd/readdemo`, race/stress tests (the RWMutex itself already exists from MS1) | 5 h | data & indexing + interface (ADR-21) | MS3, MS4 (HTTP demo) | T-CON-01..06, demo prints 16 overlapping |
| **MS6** Hardening | Fuzz runs, model-based test, 100k benchmark + README numbers, optional LRU, README (bind warning, limits, 501s) | 10 h | interface & quality (+ all) | MS2–MS5 | T-PRF-01..02; T-MOD-01 and 10-minute fuzz runs if time |

Total ≈ 70 h + review time. The PR-by-PR order is in [[Implementation plan]].

> [!tip] Make S1 cheap by building it in from MS1
> If MS1–MS3 follow invariants 1, 4 and 5 from [[Architecture overview]] (immutable pages, `ReadAt` only, all access via `View`/`Update`), MS5 is mostly *adding the RWMutex and tests*. If someone writes `f.Seek` or mutates a cached page in MS1, S1 gets expensive later. Reviewers: check for this.

## Schedule
The dated schedule is day by day in [[Way of working]] (ADR-22). The old Gantt chart and week-by-week list were removed: they assumed building package by package and a Monday 7 Dec start.

## Cut line
One list only: **If time runs short** at the end of [[Step-by-step build plan]], with the dates to apply it in [[Way of working]] § Tripwires. Required at the end: WAL + recovery, crash matrix FP1–FP4 + the torn-tail case, the S1 proof and demo, every §7.4 code, `-race` in CI. FP5–FP11, T-MOD-01, the stress test, long fuzz runs and the LRU are wanted but cuttable.

## Ways of working
- Every PR reviewed by one other member; reviewer checks the invariants and that new shared state is listed in [[Concurrency and locking]].
- Notion board: one card per step (see [[Way of working]] § Board), not per milestone; link PRs to test IDs.
