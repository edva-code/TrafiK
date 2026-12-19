---
tags: [testing, m9]
---
# Crash test matrix (T-WAL-06)

> [!warning] Partly dropped (ADR-23, 8 Dec)
> Only FP1–FP4 and the torn-tail case are built (step 55). Rows FP5–FP11 and the other corruption cases are dropped.

## Harness
1. Test `TestCrash/<point>` starts the **test binary itself** as a child: `exec.Command(os.Args[0], "-test.run=^TestCrashChild$")` with env `TRAFIK_CRASH_AT=<point>`, `TRAFIK_DB=<tmp>/x.db`.
2. Child opens the db, inserts a known baseline (acknowledged), then performs the *victim* operation. `faultpoint.Hit(<point>)` calls `os.Exit(137)` — no defers, no close, no flush: like `kill -9`.
3. Parent checks the child died with 137, reopens the db **in process** (runs recovery) and asserts the expected state.
4. Each row also runs with the victim = multi-record DELETE (atomicity) and = collection create.

`os.Exit` from inside the process models a process kill. It does **not** model power loss (bytes in the OS page cache survive). That's why FP2 is "all or nothing", see ADR-09.

## Fault points
| # | Point name | Where | Expected after recovery |
|---|---|---|---|
| FP1 | `tx.before-wal` | after working set built, before WAL write | victim **absent**; baseline present |
| FP2 | `wal.after-write` | after `write()`, before `fsync` | victim **entirely present or entirely absent** (never partial) |
| FP3 | `wal.after-sync` | after fsync, before Publish | victim **present** |
| FP4 | `tx.after-publish` | after Publish, before response | victim **present** |
| FP5 | `ckpt.mid-write` | checkpoint after writing half the dirty pages | everything acknowledged present |
| FP6 | `ckpt.after-data-sync` | after db fsync, before header update | everything present |
| FP7 | `ckpt.after-truncate` | after WAL reset, before clearing dirty table | everything present, WAL empty |
| FP8 | `recovery.mid-replay` | during replay of group k (run recovery as child, crash, recover again) | same result as uninterrupted recovery |
| FP9 | `close.before-clean-flag` | clean close after checkpoint, before `cleanShutdown=1` | everything present; next open runs (empty) recovery |
| FP10 | `create.after-preformat` | collection create, bucket run written + synced, before WAL append | collection **absent**; trailing bytes ignored; a following create reuses the same page ids and works |
| FP11 | `open.before-wal-create` | open, after clean WAL delete, before the new WAL exists (cleanShutdown still 1) and variant after `cleanShutdown=0` written with WAL missing | next open succeeds; missing WAL treated as empty |

## Non-fault-point corruption cases
| Case | Setup | Expected |
|---|---|---|
| Torn WAL tail | truncate WAL at every byte offset (T-WAL-03) | prefix of complete groups applied |
| Bad entry checksum | flip one payload byte of group 2 of 3 | group 1 applied; 2 and 3 discarded |
| Torn data page | after FP5, overwrite a page in `X.db` with garbage | repaired from WAL image |
| Wrong WAL pageSize | WAL header from a 8 KiB db beside a 4 KiB db | open refused, clear message |
| WAL shorter than its header | `cleanShutdown=0`, WAL truncated to 0..11 bytes | treated as empty log, open succeeds |
| Stale entries after the tail | append a valid-checksum group with a non-contiguous LSN after the real tail | stale group not applied |
| Append error | test hook makes the WAL `WriteAt` fail mid-group (not exit) | request fails, WAL truncated back; next write + crash ⇒ next write recovered (T-WAL-11) |
| fsync error | test hook makes WAL `Sync` fail | process exits 1, restart recovers |
| Bad db magic / version / header CRC | edit bytes 0, 8 or 35 | open refused |

## Invariants checked after **every** case
- Every key acknowledged before the crash is readable with identical bytes.
- `recordCount` in catalog == number of live records found by full scan.
- No live record is unreachable from its bucket chain (full scan == union of `Find` per key).
- No WAL left after a subsequent clean close; exactly one file.
