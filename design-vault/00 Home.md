---
tags: [moc]
updated: 2026-12-08
---
# TrafiK DBMS design vault

Design and plan for the TrafiK implementation of the *Non-relational database management system* specification (Stavaris & Juknevičius, Nov 2026, `PSP_database.pdf`). Section numbers like **§6.7** refer to that spec.

> [!important] Ground rules for this vault
> - These notes are **design, not code**. Struct names and signatures below are *shapes to aim for*.
> - Where the spec and our [[Scope and deltas|scope]] disagree, scope wins. Where scope is silent, the spec wins.
> - Go **1.27**, Linux only, standard library first.

## Read in this order
1. [[Scope and deltas]] — what we build, what we simplify, what changed since the scope PDF
2. [[Requirements traceability]] — every in-scope requirement → package → design note → test → milestone
3. [[Architecture overview]] — packages, layering, the request lifecycle, the six invariants
4. Component designs
   - [[Codec and util]]
   - [[Pager and file format]]
   - [[Slotted pages and compaction]]
   - [[Page cache]]
   - [[WAL, checkpoints and recovery]]
   - [[Catalog and collections]]
   - [[Primary hash index]]
   - [[Query language and planner]]
   - [[HTTP API]]
   - [[Concurrency and locking]] ← S1, the new requirement
5. Diagrams: [[Component diagram]] · [[Read path sequence]] · [[Write path sequence]] · [[Lock state machine]] · [[Recovery sequence]] · [[Page layout]]
6. [[Test strategy]] · [[Crash test matrix]] · [[Concurrent readers demo]]
7. **Start here to build:** [[Way of working]] (is the plan good, the method and why, the day-by-day schedule with tripwires) → [[Step-by-step build plan]] (setup steps 0.1–0.7 and 70 one-sitting steps, what each one makes; the cut list) → [[Prompt guide]] (what to ask the AI and what the commits look like, day by day). Reference only: [[Implementation plan]] (PR grouping, review checklist, definition of done) · [[Milestone plan]] (estimates) · [[Decision log]] · [[Go project layout]]

## The system in one paragraph
One Go binary, `trafikd -db people.db`, serves HTTP on `127.0.0.1:7070`. All data lives in one file of fixed-size pages. Each collection has a fixed-size hash table of *bucket pages* holding the JSON records themselves, with overflow chains. Every write builds private page copies, logs whole page images plus a commit entry to `people.db.wal`, `fsync`s, then publishes the pages to an in-memory dirty table; the database file is only written at a checkpoint. A single database-level `sync.RWMutex` lets **any number of readers run together** while writers run one at a time (S1 + W3). Because published pages are never mutated, readers need no per-page locks.

## Open questions for the team
- [ ] Final submission / demo date. [[Milestone plan]] assumes **Sun 20 Dec**; there's a cut line if it is earlier.
- [ ] Confirm with the lecturer that the S1 demo format in [[Concurrent readers demo]] is what they want to see.
- [ ] Confirm the clean-page LRU cache is wanted (it's optional; see [[Page cache]]).
- [x] DBMS spec `PSP_database.pdf` is in the repo. (`TrafiK Technical Specification.pdf` is the *transit app* spec.)
- [x] Spec questions Q1–Q3 answered: ADR-17, ADR-18, ADR-19 in [[Decision log]].
- [ ] Name the error codes the spec leaves unnamed (found in step 0.2). Every error needs a `code` (NFR 5.5), but §7.4 gives **415** only as a status, and our additions **405**, **501**, the catch-all **404** for unknown paths, and the **400**s for a bad `limit`/`offset`/`bucketCount` or for dropping the primary index have no code yet. `METHOD_NOT_ALLOWED` is already chosen for 405. Suggestion: `UNSUPPORTED_MEDIA_TYPE`, `NOT_IMPLEMENTED`, `NOT_FOUND`, and `INVALID_PARAMETER` for those 400s. Settle this in 0.3, before step 5 writes the constructors.
- [x] Check whether `encoding/json/v2` needs `GOEXPERIMENT=jsonv2` in Go 1.27.4 (step 0.1 in [[Step-by-step build plan]]). **No:** `encoding/json/v2` and `encoding/json/jsontext` are in the default build of 1.27.4 (checked 8 Dec: a program using both compiles and runs under `-race` with `GOEXPERIMENT` unset). No flag needed in `~/.profile`, CI or the README.
