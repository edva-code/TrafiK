---
tags: [architecture, go]
---
# Go project layout and tooling

Module is already `github.com/edva-code/TrafiK`, `go 1.27.4` (see `go.mod`). Keep the `go` line; add a `toolchain` line only if CI needs it.

```text
TrafiK/
├── cmd/
│   ├── trafikd/          main: flags, slog setup, signal.NotifyContext, wiring
│   └── readdemo/         S1 demo client (see [[Concurrent readers demo]])
├── internal/
│   ├── api/              handlers, middleware, errors → HTTP
│   ├── query/            lexer, parser, AST, planner, executor
│   ├── engine/           DB, View, Tx, lock, checkpoint policy, stats
│   ├── catalog/
│   ├── index/
│   ├── storage/          header.go, page.go, slotted.go, pager.go, cache.go, alloc.go
│   ├── wal/
│   ├── codec/
│   └── util/             crc, fnv, errors, faultpoint, flock
├── testdata/             golden byte layouts, fuzz corpora (testdata/fuzz/…)
├── scripts/              bench.sh, demo-readers.sh
├── design-vault/         ← this Obsidian vault
└── .github/workflows/ci.yml
```

`internal/` stops anything outside the module importing engine internals, which is what NFR 5.5's "packages depend one way" wants. Enforce direction with a tiny test that runs `go list -deps` per package and fails on an upward import (optional, ~20 lines).

## Commands
| Purpose | Command |
|---|---|
| Build | `go build ./cmd/trafikd` |
| Unit + race | `go test -race ./...` |
| One package | `go test -race ./internal/storage -run TestSlotted` |
| Fuzz (local, timeboxed) | `go test ./internal/query -fuzz FuzzParse -fuzztime 60s` |
| Crash tests | `go test ./internal/engine -run TestCrash -count=1` |
| Bench | `go test ./internal/engine -bench . -benchtime 100000x -run '^$'` |
| Vet + modernize | `go vet ./... && go fix -diff ./...` |
| Static check (optional) | `staticcheck ./...` |

## CI (GitHub Actions, ubuntu-latest only, M10 dropped)
1. `actions/setup-go` with `go-version-file: go.mod`
2. `go vet ./...`
3. `gofmt -l .` must print nothing
4. `go test -race -count=1 ./...` (fuzz targets run their seed corpus as normal tests)
5. `go test -run TestCrash -count=1 ./internal/engine`
6. `go build ./cmd/...`

Keep CI under ~3 minutes so reviews aren't blocked (team rule: every change reviewed before merge).

## Dependencies
Target: **zero third-party modules**. Everything above is stdlib. If you keep `gofrs/flock` from the scope PDF that's the only one.

## Repo clean-up before the first PR
- Delete `hello.go` (a root `package main` will clash with nothing, but it isn't part of the design and `go vet ./...` lints it).
- `.gitignore`: drop the stray `#asdasdddass` line, keep `.delta`, add `/trafikd`, `*.db`, `*.db.wal`, `*.test`, `*.out`.
- `README.md`: remove the stray text after the description and replace it with the build/run section, the bind warning, the limits table, and the 501 note for index endpoints (filled in MS6).
- Add the DBMS spec PDF so section references can be checked (see [[00 Home]] open questions).

## Git hygiene for this vault
Add to `.gitignore` if you commit the vault:
```gitignore
design-vault/.obsidian/workspace*.json
design-vault/.obsidian/cache
```
