---
tags: [component]
packages: [internal/api, cmd/trafikd]
requirements: [M6, M7, NFR-5.3, NFR-5.4, NFR-5.5]
---
# HTTP API

## Routes (Go 1.22+ `ServeMux` patterns)
| Pattern | Handler | Engine call | Lock |
|---|---|---|---|
| `GET /health` | health | — (uptime, ready flag) | none |
| `GET /stats` | stats | `db.Stats()` | RLock |
| `POST /collections` | createCollection | `Update` | Lock |
| `GET /collections` | listCollections | `View` | RLock |
| `DELETE /collections/{name}` | dropCollection | `Update` | Lock |
| `GET /collections/{name}/indexes` | listIndexes (primary only) | `View` | RLock |
| `POST /collections/{name}/indexes` | 501 (M5 out of scope) | — | — |
| `DELETE /collections/{name}/indexes/{field}` | 501, or 400 if `field` is the primary | — | — |
| `POST /{collection}` | insert | `Update` | Lock |
| `GET /{collection}` | query | `View` | RLock |
| `PUT /{collection}` | replace | `Update` | Lock |
| `DELETE /{collection}` | deleteByQuery | `Update` | Lock |

Literal segments beat wildcards, so `/collections` and `/health` don't collide with `/{collection}`. Reserved names are also rejected at collection create.

## Middleware chain (outermost first)
1. **Recover** — `defer recover()` ⇒ `500 INTERNAL`, log stack. Belt and braces for "no input may crash".
2. **Ready gate** — while recovering ⇒ `503 RECOVERING` (except `/health`).
3. **Request log** — wraps `ResponseWriter` to capture status; handler stores `plan` and `matched` in a per-request struct from `context`. One `slog` line: `method, path, collection, plan, matched, status, duration_ms` (NFR 5.5).
4. **Body limits** — `http.MaxBytesReader(w, r.Body, 256<<10)`; `*http.MaxBytesError` ⇒ `413 RECORD TOO LARGE`. Body present + media type (parsed with `mime.ParseMediaType`, so `application/json; charset=utf-8` is accepted) not `application/json` ⇒ `415`.
5. **URL parameters** — read endpoints accept only `query`, `limit`, `offset`, each at most once; anything else ⇒ `400` (see raw-`&` warning in [[Query language and planner]]).

**JSON for mux-level errors too.** `ServeMux`'s own 404 (unknown path, e.g. `/people/x`) and 405 (wrong method) are plain text. Register a catch-all `/` handler returning JSON 404, and wrap the mux so a 405 is rewritten as `{"code":"METHOD NOT ALLOWED",…}`, keeping the `Allow` header. NFR 5.5: every error has status + code + message.

## Responses
- Success envelopes exactly as §7.3 (`{"inserted":1,"primaryKey":"42"}`, read envelope `total/limit/offset/plan/records`).
- Records are emitted as stored bytes (`jsontext.Value`), not re-encoded, so field order and number text survive.
- Errors: `{"code":"…","message":"…"}` with the §7.4 status. Mapping lives in one function `writeError(w, err)`.

## Server setup (`cmd/trafikd`)
- Flags: `-db` (required), `-addr` (default `127.0.0.1:7070`), `-page-size` (create only), `-checkpoint-bytes`, `-cache-bytes`, `-demo-read-delay` and `-serialize-reads` (S1 demo and its negative control only, off by default, see [[Concurrent readers demo]]).
- `http.Server{ReadHeaderTimeout: 5s, IdleTimeout: 60s}`; no global WriteTimeout (index-less full scans can be slow).
- Startup order: `engine.Open` lock + header check **before** `net.Listen`; then serve; then recovery in the background behind the ready gate (ADR-14).
- `ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`; on done ⇒ `srv.Shutdown(10s)` ⇒ `db.Close()`.
- `Shutdown` does **not** cancel running handlers' contexts. Set `srv.BaseContext` to a context the main goroutine cancels when the 10 s grace period ends, so long full scans (which check `ctx.Err()`) release the read lock and `db.Close()` can take Lock.
- Startup log states the bind address and the warning that exposing the port grants full access (NFR 5.5).

## Concurrency
`net/http` already serves each connection on its own goroutine, so 64+ simultaneous connections need nothing special (T-API-06). Serialisation of writes is the engine's job, not the HTTP layer's: **no mutex in `api`**.

Tests: T-API-01..09 with `httptest.NewServer` (or Go 1.27 `httptest.NewTestServer` with `synctest` for timing-free tests).
