---
tags: [testing, s1, demo]
---
# Concurrent readers demo (S1: ≥ 10 concurrent reads)

Lecturer requirement: **demonstrate 10+ read queries running concurrently.** We show it three ways, from strongest proof to most visual. Use 16 readers so "10+" is clearly met.

## 1. Proof test: rendezvous (T-CON-01)
Idea: make each reader **wait inside its read lock until all 16 readers are inside**. If reads were serialised, reader 1 would wait forever for the others and the test would time out. So passing *proves* 16 simultaneous holders of the read lock.

Design:
- Engine has a test-only hook `onReadLocked func()` (nil in production) called right after `RLock` in `View`.
- Test sets it to: `arrived.Done(); <-allArrived` where `arrived` is a `sync.WaitGroup` of 16 and `allArrived` is a channel the test closes after `arrived.Wait()`.
- Launch 16 goroutines each doing a real full-scan query through `View` (use `wg.Go`, Go 1.25+).
- Test waits on `arrived` with a 5 s timeout (`select` on a done channel vs `time.After`); then closes `allArrived`; then waits for all to finish; asserts `readersMax ≥ 16`.
- Negative control (worth showing the lecturer): temporarily swap RLock for Lock via a test flag ⇒ the test times out. That's the "before/after S1" story.

## 2. Measured overlap: timing (T-CON-06)
Run `trafikd -demo-read-delay=200ms` (sleep inside the read section; off by default) and fire 16 concurrent `GET /people?query=…`.
- **Concurrent reads:** wall time ≈ 200 ms + overhead.
- **Serialised (negative control, `-serialize-reads` debug flag):** ≈ 16 × 200 ms = 3.2 s.
Test asserts wall < 4 × delay. Also check `/stats` `readersMax ≥ 16`.

## 3. Live demo for the presentation (`cmd/readdemo`)
A small client the team writes:
1. Seeds `people` with 100k records (or reuses an existing db).
2. Starts N=16 goroutines; each records `start`/`end` (monotonic) around one HTTP read (mix of full-scan queries so each read takes long enough to overlap, delay flag optional).
3. Prints an ASCII timeline and summary, e.g.
```text
reader  0 |■■■■■■■■■■■■■■■■■■■■■■■| 212 ms  full-scan
reader  1 | ■■■■■■■■■■■■■■■■■■■■■■| 209 ms  full-scan
...
reader 15 |  ■■■■■■■■■■■■■■■■■■■■■| 205 ms  full-scan
max overlapping (client side): 16
server /stats readersMax: 16
wall time 231 ms vs sum of durations 3.3 s  →  14.3× parallel
```
4. Phase 2 of the demo: same 16 readers + 1 writer doing a 100-record DELETE. Timeline shows readers before the write overlap, the writer runs alone, readers after overlap again — the RW lock in action. Each reader prints `total`, which is always a multiple of 100 ⇒ no torn reads.
5. Write the timeline to `t.ArtifactDir()` when run as a test so CI keeps it as an artifact.

## What to say when presenting
- One RWMutex for the whole database (W3), readers share it, writers exclusive.
- Shared state readers touch: immutable pages, dirty map (read-only while readers exist), LRU with its own short mutex, atomics. File offset doesn't exist because of `pread`.
- `go test -race` is green on the stress test (T-CON-04).
- Writers can't be starved (Go RWMutex is writer-preferring), shown by T-CON-03.

## Checklist before the demo
- [ ] Build without race detector for timing (`-race` slows ×5–10)
- [ ] Seed db ahead of time; warm it once
- [ ] Run with `GOMAXPROCS` ≥ 4 on a 4+ core machine
- [ ] Have the negative-control run ready to show the difference
