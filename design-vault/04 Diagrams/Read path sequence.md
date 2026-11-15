---
tags: [diagram, s1]
---
# Read path sequence

`GET /people?query=id=42&limit=10`. Several of these run at the same time; only the cache mutex is shared, and only briefly.

```mermaid
sequenceDiagram
    autonumber
    actor C as Client
    participant A as api
    participant Q as query
    participant E as engine (DB.mu)
    participant K as catalog
    participant I as index
    participant P as pager
    participant L as LRU (cache.mu)
    participant F as X.db

    C->>A: GET /people?query=id=42
    A->>A: validate limit/offset
    A->>Q: Parse("id=42")
    Q-->>A: Eq(id,42) or 400 QUERY SYNTAX + position
    A->>E: View(fn)
    E->>E: mu.RLock(), readersActive++
    E->>K: Lookup("people")
    K-->>E: Collection or 404 NO COLLECTION
    E->>Q: Plan(ast, coll)
    Q-->>E: primary-index, bucket 35
    loop each page in bucket chain
        Q->>I: Find / ScanBucket
        I->>P: Get(pageID)
        alt in dirty table
            P-->>I: *Page (no extra lock)
        else in LRU
            P->>L: lock, lookup, move-to-front, unlock
            L-->>P: *Page
        else miss
            P->>F: ReadAt(id * pageSize) without any cache lock
            F-->>P: bytes
            P->>P: verify pageId + CRC-32
            P->>L: lock, insert, unlock
        end
        P-->>I: *Page (immutable)
    end
    Q->>Q: skip tombstones, evaluate predicate, count total, apply offset/limit
    E->>E: readersActive--, mu.RUnlock()
    E-->>A: records, total, plan
    A->>A: slog request line (plan, matched, duration)
    A-->>C: 200 total/limit/offset/plan/records
```

Full scan is the same with the loop running over **every** bucket chain of the collection (`plan: full-scan`).
