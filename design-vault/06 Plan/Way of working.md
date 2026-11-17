---
tags: [plan, process]
updated: 2026-12-08
---
# Way of working

How we run the build: the method and why we picked it, the order we do the steps in (day by day), and how a step turns into commits and a PR. What each step contains is in [[Step-by-step build plan]]; what to ask the AI for each step and what its commits look like is in [[Prompt guide]]. Decision records: ADR-20, ADR-21, ADR-22 in [[Decision log]].

## Is the plan good? (review of 8 Dec)
**Short answer: the design is good. The schedule wasn't, and it is fixed below.**

The design matches the spec with our scope changes:
- **S1 is in.** There is one database `sync.RWMutex`: reads run in parallel, writes one at a time, and readers and writers exclude each other. Pages are copy-on-write and never changed after publishing, and the db file is read only with `ReadAt`. That is all S1 needs, and W3 (no page-level locks) still holds. The proof is a rendezvous test with 16 readers plus the HTTP demo ([[Concurrent readers demo]]).
- **M10 is out.** Linux only, `syscall.Flock`, no build tags, no Windows or macOS CI. The file format is still little-endian and UTF-8, because §6.7 requires it anyway.
- M5 stays out, and M4, M6, M7 and M9 are simplified exactly as in the scope table ([[Scope and deltas]]).

Problems found and fixed in three passes today:
1. *(first pass)* Error codes had spaces instead of underscores (`QUERY_SYNTAX`). Copying text out of the PDF drops `_`. Spec questions Q1–Q3 are answered (ADR-17..19). `.gitignore` is fixed, and a duplicate note that broke links was removed.
2. *(second pass)* Slice A wasn't buildable: some of its steps needed steps from slice B. Those parts were moved later, and owners were rebalanced (ADR-21).
3. *(third pass, ADR-22)*
   - **DI would have sat idle.** The catalog and index steps needed the last steps of SD's engine. New step 0.7 is an in-memory fake page source, so DI and IQ build against the interfaces agreed in 0.3 and switch to the real engine when it lands.
   - **HTTP `PUT`/`DELETE` and the crash harness were stuck behind recovery** (step 40 needed 35, which needs 29). The reopen check moved from 40 to 35.
   - **The notes disagreed on what is required at the end** (all of FP1–FP11 and T-MOD-01, or cuttable?). The cut list in [[Step-by-step build plan]] now decides, and the other notes point to it.
   - **The old dates assumed about four steps per person per day.** The schedule below assumes three on weekdays and two on weekend days. At that pace the first end-to-end `curl` is Monday 14, not Friday 11.
   - **SD was the bottleneck.** Steps 4 and 14 moved to IQ.

**The real risk is time, not design.** About 70 one-hour steps, three people, 13 days including today, no code yet. There's no spare day left in the calendar. The buffer is the cut list, and the tripwires below say when to use it.

## Method: what we picked, and why not the alternatives
**In one line:** Scrumban (a Kanban board with a WIP limit, plus a weekly review and planning slot), built as a walking skeleton in vertical slices, with GitHub flow, test-first steps, and fixed time with variable scope.

| Question | We pick | Instead of | Why ours wins *for this project* |
|---|---|---|---|
| Process model | **Scrumban**: Notion board, WIP limit, Monday 20:00 meeting = review of the last week + plan for the next, daily async stand-up in the group chat | **Waterfall / V-model**: finish each phase, then the next | Waterfall was right for the phase we just finished: the spec is fixed, so we designed everything first (the vault). For the build it means integrating at the very end, and that's the riskiest moment in a 13-day project. We keep its useful part: the design is frozen and changes go through the [[Decision log]]. |
| | | **Scrum** (2-week sprints, product owner, scrum master, five ceremonies) | The whole build is shorter than one Scrum sprint. Three people can't fill three roles. Planning, review and retro would eat about 10 % of our hours. We keep the weekly review and planning, because we already meet on Mondays. |
| | | **Pure Kanban** (continuous flow, no dates) | Flow with no checkpoints doesn't fit a hard deadline. The tripwires below add the dates Kanban lacks. |
| | | **Shape Up** (6-week cycles, fixed appetite) | The cycle is too long, but we borrow its best idea: **fixed time, variable scope**, written down in advance as the cut list. |
| Build order | **Walking skeleton, then thicken**: `create → insert → get` over HTTP end to end first (in-memory commit), then the WAL behind the same commit seam, then the proofs | **Bottom-up**: finish `storage`, then `wal`, then … then `api` | Bottom-up integrates on the last days, when interface mistakes are expensive. The skeleton finds them on Monday 14. |
| | | **Top-down with mocks**: HTTP first, fake storage behind it | You get a demo early, but the hard and risky parts (pages, WAL, recovery) come last. Ours starts the risky parts on day 2 *and* integrates early. |
| Unblocking each other | **Freeze interfaces (0.3) + an in-memory fake (0.7)**; tests run on both the fake and the real engine | Waiting for the real component | Waiting turns a 13-step chain into everyone's critical path. Running the tests on both means the fake can't hide a mismatch. |
| Planning unit | **One-sitting steps (~1 h), counted, not estimated** | Story points + planning poker; hour estimates per task | Points only pay off once you know your velocity, and that takes several sprints; we have two weeks. Our steps are already sized evenly, so steps done per day *is* the velocity, and open cards are the burn-down. |
| Scope control | **MoSCoW (in the spec) + a cut list fixed now + dated tripwires** | Fixed scope, slipping date; or deciding what to drop when we're late | Under pressure people cut tests first. A list written now protects what gets graded: WAL, crash tests, the S1 proof and the demo. |
| Branching | **GitHub flow**: `main` always green, one short-lived branch per step (`sd/17-pager-open`), PR, one reviewer | **Trunk-based without PRs**; **GitFlow** (develop/release branches) | Committing straight to `main` breaks the team rule that every change is reviewed. GitFlow exists to maintain parallel versions, and we ship one. |
| Merge style | **Merge commit or rebase-and-merge** | Squash merge | Each person's real commits stay in the history, so the log shows who built what, in what order. |
| Testing | **Test-first per step**: write the *Done when* test, see it fail, make it pass | Tests after the code | Every step is already defined by its tests. A red test first proves the test can fail at all. |
| WIP limit | **At most 2 cards *In progress* per person, 1 *In review* waiting > 24 h is a blocker** | No limit | Half-finished steps block other people. Finishing beats starting. |

Each piece is there because of a constraint we actually have: 13 days, three part-timers, a fixed spec, a demo that gets graded. None of it is there because a method says so.

## Board
Columns: **Backlog → Today → In progress (≤ 2 each) → In review → Done**. One card = one step, titled with its number (`#17 Pager open/create`), with the owner, the test IDs and the PR link. Stand-up in the group chat every day before noon: *done / next / blocked*. **Review rule:** a PR that waits more than half a day for review gets reviewed before the reviewer starts their own next step.

## Day by day (Tue 8 – Sun 20 Dec)
Pace: about three steps per person on a weekday and two on a weekend day, plus reviewing one PR a day. If you're faster, pull the next day's steps forward. Never start a step whose **Needs** aren't merged yet; use the 0.7 fake where the step says so.

| Day | SD (storage & durability) | DI (data & indexing) | IQ (interface & quality) | Working by the evening |
|---|---|---|---|---|
| **Tue 8** | 0.1 · 0.2 · 0.3 together (one call, ~2 h) | ← same | ← same, then **0.4** | Everyone runs `go test` in WSL; package skeleton on `main`; Interfaces note agreed |
| **Wed 9** | 1 · 2 · 5 (after 3 is merged) | **3 first** (everyone needs it) · 6 · 7 | 0.5 · 0.6 · 41 | CI runs on every PR; the spec's test hashes pass (`42` → bucket 35 of 64); every §7.4 error code exists |
| **Thu 10** | 12 · 13 · 15 | 8 · 9 · 10 | 42 · 4 | A page holding records of different sizes (in a test); JSON intake and key rules; the parser handles `a=1&b=2\|c=3` with error positions |
| **Fri 11** | 16 · 17 · 18 | 0.7 · 30 · 31 | 47 · 43 | `trafik.db` is created, locked against a second process, reopened at 8 KiB; pages read back with checksums; the router answers JSON 404/405 |
| **Sat 12** | 19 · 20 | 32 · 36 *(on the fake)* | 44 · 48 | `View`/`Update` with copy-on-write pages; `Find` walks bucket chains; the planner picks `primary-index`; middleware against stubs |
| **Sun 13** | 21 | 37 · 33 *(on the fake)* | 45 *(on the fake)* | The engine commits in memory; inserts overflow into chained pages; the executor pages results with `total` |
| **Mon 14** · meeting 20:00 | 22 · 23 | 39 · 34 (+ catalog/index tests on the real engine) | 49 + 50 for `POST`/`GET` · minimal 53 | **Walking skeleton:** `curl` creates a collection, inserts, gets by `id`. Data is gone after a restart; that's expected without the WAL |
| **Tue 15** | 24 · 25 | 38 · 40 | 46 · then 49 + 50 rest (`PUT`, `DELETE`, drop) once 40 is in | Every write reaches the WAL and is fsynced before the reply; all CRUD works over HTTP |
| **Wed 16** | 26 · 27 | 11 · 58 | 51 · 52 · 14 | Checkpoint and clean close leave one file; `/stats`; every §7.4 code reachable over HTTP; 64 connections |
| **Thu 17** | 28 · 29 | 59 · 60 | full 53 (shutdown part first, recovery goroutine once 29 is in) | **`kill -9` + restart keeps every acknowledged write.** S1 rendezvous proof green. Start the 10-minute fuzz runs (65) overnight |
| **Fri 18** | 54 · 55 | 35 · 66 | 62 · 63 | Crash matrix FP1–FP4 green; the demo prints 16 overlapping readers; benchmark numbers |
| **Sat 19** | torn-tail case of 57 · then 56 if time | 61 if time, otherwise review and help SD | 67 | **Feature freeze at 18:00.** README complete; a teammate who didn't write it follows it from a clean clone |
| **Sun 20** | 70 (ALL) | ← | ← | Every in-scope row of [[Requirements traceability]] green; demo rehearsed twice |

Not scheduled, done only if time allows: 56, 61, 64, the long fuzz runs of 65, 68–69. That's the cut list at the end of [[Step-by-step build plan]].

### Tripwires (decide on the day, not later)
| When | If this isn't merged | Then |
|---|---|---|
| Fri 11, evening | Pager (17, 18) | IQ takes step 19 on Saturday; SD goes on with 20. |
| Mon 14, 20:00 meeting | The `curl` round trip | Cut now: 68–69, 64, 61, 56 and the long fuzz runs. Re-plan Tue–Thu at the meeting. |
| Thu 17, evening | Recovery (29) and its test | Friday everyone works on durability: 54, 55, torn tail. 66 shrinks to one table row. |
| Sat 19, 18:00 | — | Feature freeze. After that only bug fixes, README and rehearsal. |

**Never cut:** 25–29 (WAL + recovery), 54–55 + the torn-tail case of 57, 59 (S1 proof), 63 (S1 demo), `-race` in CI.

## One step, start to finish
1. Move the card to *In progress* and branch from fresh `main`: `git switch -c di/9-primary-key`.
2. Read the linked design note. If something is unclear, ask a teammate, or ask the AI for an *explanation* ([[Prompt guide]]).
3. Write the test from **Done when** and see it fail. Commit it: `test(codec): primary key rules (T-COD-05)`.
4. Write code until the test passes. Commit every time it compiles and one more thing works: `feat(codec): accept whole numbers up to 2^53 as keys`, `fix(codec): reject empty string key`.
5. `wsl bash -lc "go vet ./... && gofmt -l . && go test -race ./..."`.
6. Push and open a PR titled `#9 Primary key rules`. The body: what changed, the test IDs, one or two lines on what was tricky, and the review checklist from [[Implementation plan]]. Move the card to *In review*.
7. The reviewer runs the tests locally and comments. Fix in new commits (`review: …`); don't force-push over review comments.
8. Merge (merge commit or rebase), delete the branch, move the card to *Done*, and say so in the stand-up.

Commit messages: Conventional Commits (`feat`, `fix`, `test`, `refactor`, `docs`, `ci`, `chore`) with the package as the scope; one idea per commit.

## AI prompts
The prompt for every step, in the same day-by-day order as above, is in [[Prompt guide]].

Links: [[Step-by-step build plan]] · [[Prompt guide]] · [[Implementation plan]] · [[Milestone plan]] · [[Decision log]]
