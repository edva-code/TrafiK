---
tags: [diagram]
---
# Page layout

## Whole file

```mermaid
flowchart LR
    p0["page 0<br/>file header<br/>magic, version, pageSize,<br/>pageCount, catalogRoot,<br/>cleanShutdown, lastCheckpoint"]
    p1["page 1<br/>catalog (type 1)"]
    b0["bucketBase + 0<br/>primary bucket (type 2)"]
    bdots["..."]
    b35["bucketBase + 35<br/>primary bucket"]
    bN["bucketBase + 63<br/>primary bucket"]
    ov["page k<br/>overflow (type 4)"]
    p0 --> p1
    p1 -. "catalogRoot chain" .-> p1
    b0 --- bdots --- b35 --- bN
    b35 -- "overflowNext" --> ov
```

Offset of page n = n × pageSize. A collection's bucket pages are one contiguous run allocated at create; overflow pages are appended wherever the file ends at the time.

## Inside one slotted page

```mermaid
flowchart LR
    h["header 21 B<br/>pageId u32, type u8,<br/>slotCount u16, tombstones u16,<br/>dataStart u32, overflowNext u32,<br/>checksum u32"]
    s["slot directory<br/>5 B each: offset u16,<br/>length u16, flags u8<br/>grows right"]
    f["free space<br/>dataStart - (21 + 5 x slotCount)"]
    d["entries<br/>grow left from page end<br/>keyHash u64, keyLength u16,<br/>key, JSON payload"]
    h --> s --> f --> d
```

Spec check (step 0.2, 8 Dec): the page header field order and widths and the slot and entry layout were checked against §6.7 and match.

## Worked example (§6.8, verified)
Insert `{"id":"42","name":"John","surname":"Doe","age":34}` into a collection with 64 buckets.
- Compact JSON = 50 B, key `42` = 2 B ⇒ entry 10 + 2 + 50 = **62 B**, + 5 B slot.
- FNV-1a64("42") = `0x07EE7E07B4B19223`, mod 64 = **35** ⇒ page `bucketBase + 35`.
- In an empty 4 KiB page: `dataStart` 4096 → 4034, slot 0 = `{4034, 62, 0}`, slotCount 1, free = 4034 − 26 = 4008.
