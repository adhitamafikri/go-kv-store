# Stage 3 — From log scans to indexed reads

The file format stays the same. What changes is how `Get` finds a value:

```text
Stage 2: key -> scan every record -> latest matching value
Stage 3: key -> in-memory index -> read the value at its byte offset
```

This guide describes the historical Stage 3 single-file implementation in `db.go` and
`internal/keydir/keydir.go`. Examples assume valid records and sequential access;
crash recovery and concurrency are later stages.

The eight-byte headers, offsets, and `DB` fields below are stage-specific.
The current index also stores a segment ID, and the engine owns it. See
[Stage 6 architecture](stage-06-segments.md).

## 1. Benchmark: without vs with an index

Measured on Apple M5, macOS/arm64. Times are arithmetic means of three runs.

| Keys | Log scan: time/Get | Indexed: time/Get | Approx. speedup |
| ---: | ---: | ---: | ---: |
| 1,000 | 39.5 µs | 353 ns | 112× |
| 10,000 | 323 µs | 360 ns | 897× |
| 50,000 | 1.59 ms | 369 ns | 4,300× |

| Keys | Log scan: bytes/op | Indexed: bytes/op | Log scan: allocs/op | Indexed: allocs/op |
| ---: | ---: | ---: | ---: | ---: |
| 1,000 | 52,637 | 53 | 2,008 | 2 |
| 10,000 | 484,831 | 55 | 20,009 | 2 |
| 50,000 | ~2,405,682 | 55 | 100,011 | 2 |

**Why:** the scan reads and allocates keys and values throughout the log on every
lookup. The index identifies the latest value directly, so lookup time stays
roughly flat as key count grows.

**Trade-off:** the index retains keys and metadata in memory. `B/op` measures
allocations during the timed lookup workload, **not the total memory occupied by
the index**. Startup still traverses the log, and larger values take longer to
read. These are local measurements, not guaranteed disk latencies; OS caching
affects them. The comparison also includes implementation differences such as
removing per-`Get` file opens.

Sources: [`phase2-baseline.txt`](../phase2-baseline.txt) and
[`phase3-index.txt`](../phase3-index.txt). The benchmark in `index_test.go` populates
the DB before timing `Get`; it does not measure startup or write performance.

Run against each implementation separately:

```sh
go test -run '^$' -bench '^BenchmarkStage03_Get$' -benchmem -count=3 .
```

## 2. Logical data is not stored as text rows

Start with two writes to an empty file:

| Key | Value | Key bytes | Value bytes |
| --- | --- | ---: | ---: |
| `guest:25` | `Adhitama` | 8 | 8 |
| `reservation:RSV12345AIR` | `STAY_IN_PROGRESS` | 23 | 16 |

The file holds consecutive binary records:

```text
[keyLen: uint32 BE][valLen: uint32 BE][key bytes][value bytes]
<------------ 8-byte header -------->
```

There are no stored brackets, pipes, or newline separators. All example strings
are ASCII, so each character occupies one byte.

### Exact byte positions

Ranges below are half-open: `[start, end)` includes `start`, but excludes `end`.

```text
000001.data

Record 1: [0,24)
+------------+------------+--------------+--------------+
| keyLen = 8 | valLen = 8 | guest:25     | Adhitama     |
| [0,4)      | [4,8)      | [8,16)       | [16,24)      |
+------------+------------+--------------+--------------+

Record 2: [24,71)
+------------+------------+--------------------------+------------------+
| keyLen=23  | valLen=16  | reservation:RSV12345AIR  | STAY_IN_PROGRESS |
| [24,28)    | [28,32)    | [32,55)                  | [55,71)          |
+------------+------------+--------------------------+------------------+

File size = 71 bytes; the next append starts at offset 71.
```

The headers contain binary integers, not decimal text:

```text
Record 1 header: 00 00 00 08  00 00 00 08
Record 2 header: 00 00 00 17  00 00 00 10
                         ^^           ^^
                    0x17 = 23    0x10 = 16
```

Only metadata lives in the index:

```text
MEMORY                                      DISK
index["guest:25"] = {offset:16, size:8}  ----> [16,24) "Adhitama"
index["reservation:RSV12345AIR"]
                 = {offset:55, size:16} ----> [55,71) "STAY_IN_PROGRESS"
```

`offset` and `size` above abbreviate `Entry.FileOffset` and `Entry.ValueSize`.
The offset points to the **value**, not the header or a memory address.

## 3. `Open`: rebuild memory from disk

```text
Open(dir)
   |
   +-> OpenFile("000001.data", O_RDWR | O_CREATE | O_APPEND)
   |      Read/write; create missing file; append writes.
   |      Parent directory must already exist in the current implementation.
   |
   +-> Stat() -> fileSize = 71
   +-> create empty index; offset = 0
   |
   +-> ReadAt(header[8 bytes], 0) -> keyLen=8, valLen=8
   |   ReadAt(key[8 bytes], 8)    -> "guest:25"
   |   index["guest:25"] = {offset:16, size:8}
   |   offset = 0 + 8 + 8 + 8 = 24
   |
   +-> ReadAt(header[8 bytes], 24) -> keyLen=23, valLen=16
   |   ReadAt(key[23 bytes], 32)   -> "reservation:RSV12345AIR"
   |   index[key] = {offset:55, size:16}
   |   offset = 24 + 8 + 23 + 16 = 71
   |
   +-> ReadAt(header[8 bytes], 71) -> 0 bytes, io.EOF
   |
   +-> return DB{file: open handle, fileSize:71, index: rebuilt map}
```

The scan reads headers and keys; it **skips value bytes by calculating offsets**.
It uses positioned reads at increasing offsets, not a shared file cursor.
Any scan failure closes the handle before returning an error.

`O_APPEND` controls where writes go. It does not prevent `ReadAt` from reading
earlier bytes. Reusing the handle avoids repeated open/close calls; `Close`
eventually releases it.

## 4. `Get`: one lookup, one positioned read

```text
Get("guest:25")
   |
   +-> index["guest:25"]
   |      |
   |      +-> absent -> return ErrNotFound (no file read)
   |      |
   |      +-> present: {offset:16, size:8}
   |
   +-> allocate a fresh 8-byte buffer
   +-> file.ReadAt(buffer, 16)
   |      |
   |      +-> error -> return wrapped error
   |      +-> success -> buffer contains "Adhitama"
   |
   +-> return buffer
```

`ReadAt` fills the buffer you supply and does not move the file cursor.
The fresh buffer means callers cannot mutate stored data through the result.

## 5. `Put`: append bytes, then publish metadata

Now overwrite the guest with `Put("guest:25", "Ayu")`.

```text
BEFORE
  fileSize = 71
  index["guest:25"] = {offset:16, size:8}

1. Validate the key and file handle.
2. Build record: [keyLen=8][valLen=3][guest:25][Ayu]
   record size = 8 + 8 + 3 = 19 bytes
   value offset = old fileSize + 8 + keyLen = 71 + 8 + 8 = 87
3. file.Write(record) -> O_APPEND places the bytes at the file end.
   |
   +-> error: return wrapped error; do not publish a new index entry
   |
   +-> success:
       4. index["guest:25"] = {offset:87, size:3}
       5. fileSize = 71 + 19 = 90

AFTER
  DISK:   [old guest record][reservation record][new guest record]
          0                24                  71                90

  MEMORY: index["guest:25"] ---------------------> value [87,90)
                                                  "Ayu"
```

The actual implementation calculates the index offset after `Write`, while
`db.fileSize` still holds the **old** size. It advances the size afterward.
No extra `Stat` is needed on each write.

A write error can still leave partial bytes on disk; leaving metadata unchanged
is not a rollback. Recovery from partial records is addressed in Stage 5.

## 6. Overwrite and restart: why the latest value wins

The old value is not overwritten in place:

```text
Disk order                   Rebuilt index["guest:25"]
--------------------------   ------------------------
record at 0:  "Adhitama"  ->  {offset:16, size:8}
record at 24: reservation ->  unchanged
record at 71: "Ayu"       ->  {offset:87, size:3} replaces older entry
```

Closing the DB does not save the map separately. On restart, `Open` reconstructs
it in file order, reaching the same winner and a tracked file size of 90.
The stale `"Adhitama"` bytes remain until a later compaction stage removes them.

## Key takeaways

- Disk stores full records; memory stores keys and value locations.
- `Open` rebuilds the index once; `Get` no longer scans.
- A successful `Put` updates both the index and tracked file size.
- Append order determines the latest value, including after restart.
- This stage does not yet provide persistent deletion, crash recovery, or concurrency safety.

For encoding details, see [Stage 2 — Record format](stage-02-record-format.md).
