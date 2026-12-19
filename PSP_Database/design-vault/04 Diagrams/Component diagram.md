---
tags: [diagram]
---
# Component diagram

Arrows mean "calls / depends on". All point downwards (§6.1, NFR 5.5).

```mermaid
flowchart TB
    client(["HTTP client<br/>curl, tests, readdemo"])

    subgraph proc["trafikd process"]
        direction TB
        main["cmd/trafikd<br/>flags, slog, signals"]
        api["api<br/>ServeMux routes, middleware,<br/>error mapping, request log"]
        query["query<br/>parser, planner, executor"]
        engine["engine<br/>DB.mu RWMutex, View, Tx,<br/>commit, checkpoint policy, stats"]
        catalog["catalog<br/>collections in memory + catalog pages"]
        index["index<br/>FNV-1a buckets, overflow chains"]
        storage["storage<br/>pager, dirty table, LRU,<br/>slotted pages, alloc"]
        wal["wal<br/>append + fsync, replay, reset"]
        codec["codec<br/>LE layout, JSON v2, canonical text"]
        util["util<br/>CRC-32, FNV, errors,<br/>faultpoint, flock"]
    end

    dbfile[("X.db<br/>pages")]
    walfile[("X.db.wal<br/>commit groups")]

    client -- "JSON over 127.0.0.1:7070" --> api
    main --> api
    main --> engine
    api --> query
    api --> engine
    query --> engine
    query --> codec
    engine --> catalog
    engine --> index
    engine --> storage
    catalog --> storage
    index --> storage
    catalog --> codec
    index --> codec
    storage --> wal
    storage --> codec
    wal --> util
    codec --> util
    storage -- "ReadAt / WriteAt" --> dbfile
    wal -- "append + fsync" --> walfile
```

## Class-level view of the engine core

```mermaid
classDiagram
    class DB {
        -mu RWMutex
        -pager Pager
        -wal Log
        -cat Catalog
        -hdr Header
        -ready atomic.Bool
        -readersActive atomic.Int64
        +View(ctx, fn) error
        +Update(ctx, fn) error
        +Stats() Stats
        +Close() error
    }
    class View {
        +Get(pageID) Page
        +Collection(name) Collection
    }
    class Tx {
        -working WorkingSet
        -hdr Header
        -catDelta Delta
        +Get(pageID) Page
        +Writable(pageID) Page
        +Alloc(type) Page
        -commit() error
    }
    class Pager {
        -f os.File
        -dirty DirtyTable
        -lru LRU
        +Get(id) Page
        +Publish(pages)
        +Checkpoint() error
    }
    class LRU {
        -mu Mutex
        -items map
        -order list.List
    }
    class Log {
        -f os.File
        -nextLSN uint64
        +Append(images) error
        +Replay(apply) Result
        +Reset() error
    }
    class Page {
        +ID uint32
        +Buf bytes
    }
    class PageSource {
        <<interface>>
        +Get(id) Page
    }
    DB --> Pager
    DB --> Log
    DB ..> View : creates under RLock
    DB ..> Tx : creates under Lock
    Pager --> LRU
    Pager o-- Page
    View ..|> PageSource
    Tx ..|> PageSource
    Tx --> Pager : Publish after Log.Append
```
