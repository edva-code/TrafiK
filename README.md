# TrafiK

Software Design Project for Vilnius University.

## What's here

| Path | Contents |
|---|---|
| [`PSP_Database/`](PSP_Database/) | A small non-relational database server written in Go: one process, one database file, JSON documents over HTTP, with a write-ahead log. See its [README](PSP_Database/README.md) to build, run and test it. |
| [`PSP_Database/design-vault/`](PSP_Database/design-vault/) | Design notes, diagrams and the build plan (an Obsidian vault; start at [`00 Home.md`](PSP_Database/design-vault/00%20Home.md)). |
| [`docs/`](docs/) | Specifications and team documents (PDF). |
| `hello.go` | A hello-world Go file. |

## Documents

- [Non-relational DBMS specification](docs/PSP_database.pdf)
- [Implementation scope (Non-relational DBMS)](docs/TrafiK%20–%20Implementation%20scope%20(Non-relational%20DBMS).pdf)
- [TrafiK Technical Specification](docs/TrafiK%20Technical%20Specification.pdf): the transit app spec
- [Team agreement](docs/TrafiK%20Team%20agreement.pdf)

## Quick start

Needs Go 1.27 on Linux or WSL.

```sh
cd PSP_Database
go build -o trafikd ./cmd/trafikd
./trafikd -db trafik.db        # serves on 127.0.0.1:7070
go test -race -count=1 ./...   # what CI runs
```

CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs vet, a gofmt check, the tests, the crash tests and the build inside `PSP_Database/` on every push to `main` and on every pull request.
