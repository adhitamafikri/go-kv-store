# Stage 4 — Tombstones: persistent deletion

An append-only store does not erase old bytes when deleting a key. It appends a
**tombstone**, then removes the key from the in-memory index. Replaying that
tombstone on startup prevents the old value from returning.

This guide describes `db.go` and `internal/record` at Stage 4. Examples assume
valid files and sequential operations, not crash recovery or concurrent access.

This is a historical walkthrough, not the current API/file layout. Stage 5
added CRC; Stage 6 moved operations into the engine and segment packages.
Current `Engine.Delete` appends a tombstone even for a missing key (and returns
nil after a successful append), rather than checking the index first.
See [Stage 6 architecture](stage-06-segments.md).

## 1. The new record format

The kind occupies **one byte (8 bits)**, increasing the header from 8 to 9 bytes.
Both lengths remain big-endian `uint32` values.

```text
Relative byte range:
 [0,1)      [1,5)       [5,9)       [9,9+kLen)    [9+kLen,9+kLen+vLen)
+----------+------------+------------+--------------+--------------------+
| kind     | key length | val length | key bytes    | value bytes        |
| 1 byte   | 4 bytes    | 4 bytes    | kLen bytes   | vLen bytes         |
+----------+------------+------------+--------------+--------------------+
<------------ header: 9 bytes ------->

record size  = 9 + key length + value length
value offset = record start + 9 + key length
next record  = record start + record size
```

Ranges are half-open: the ending offset is not included. Separators in these
diagrams are explanatory, not stored bytes.

### Empty value is not deletion

For the eight-byte key `"guest:25"`:

```text
Empty-value put:
  00 | 00 00 00 08 | 00 00 00 00 | guest:25
  ^^
  KindRecord = 0

Tombstone:
  01 | 00 00 00 08 | 00 00 00 00 | guest:25
  ^^
  KindTombstone = 1
```

Both have a zero-length value and occupy 17 bytes. **Only the kind byte differs.**
`Get` must return an empty value without error for the first, and `ErrNotFound`
after the second has been applied.

## 2. Separate encoding from file operations

```text
Put / Delete
     |
     v
Record{Kind, Key, Value}
     |
     | Encode
     v
[9-byte header][key][value]   <- bytes in memory
     |
     | file.Write
     v
000001.data                  <- appended bytes on disk
```

`Encode` stores the kind at byte `0`, key length in `[1:5]`, and value length in
`[5:9]`, then appends the key and value.

`Decode` reverses that process:

```text
Input bytes
    |
    +-> fewer than 9 bytes? ------------> error
    +-> kind not recognized? -----------> error
    +-> decode lengths; widen before adding
    +-> declared record exceeds input? -> error
    |
    +-> return Record{Kind, Key, Value}
```

The computed record end may equal `len(input)`; that is a valid exact fit.
Decoded key/value slices share the input buffer. `Decode` does not update the
index or perform deletion; the caller interprets the kind.

## 3. A complete lifecycle with exact offsets

Start with an empty file and index.

### A. `Put("guest:25", "Adhitama")`

```text
1. Validate key and file; encode KindRecord.
2. Append 9 + 8 + 8 = 25 bytes.
3. On success:
   index["guest:25"] = {FileOffset:17, ValueSize:8}
   fileSize = 25

DISK
record start 0
  [kind=0][keyLen=8][valLen=8][guest:25][Adhitama]
  [0,1)   [1,5)     [5,9)    [9,17)    [17,25)

MEMORY
  guest:25 -> {offset:17, size:8} -------> "Adhitama"
```

### B. `Delete("guest:25")`

```text
1. Reject empty key.
2. Check index:
   absent -> return nil; no write
   present -> encode KindTombstone with key and no value
3. Append 9 + 8 = 17 bytes.
4. On success:
   delete(index, "guest:25")
   fileSize = 25 + 17 = 42

DISK
  [old put: 25 bytes][tombstone: 17 bytes]
  0                 25                 42

Tombstone fields:
  [kind=1][keyLen=8][valLen=0][guest:25]
  [25,26) [26,30)   [30,34)   [34,42)

MEMORY
  guest:25 -> absent
```

The old `"Adhitama"` bytes still exist. Deletion changes the logical state, not
the file's historical contents. No value read is needed to delete a key.

### C. `Get("guest:25")`

```text
Get -> index lookup -> absent -> ErrNotFound
                                    |
                              no file read
```

### D. Close and reopen

The map is not saved separately. `Open` reconstructs it:

```text
MkdirAll -> open file -> Stat: fileSize=42 -> empty index
    |
    +-> offset 0:
    |     read 9-byte header -> lengths 8 and 8
    |     allocate 25-byte buffer -> ReadAt(buffer, 0)
    |     Decode -> KindRecord
    |     index["guest:25"] = {offset:17, size:8}
    |     advance to 25
    |
    +-> offset 25:
    |     read header -> lengths 8 and 0
    |     allocate 17-byte buffer -> ReadAt(buffer, 25)
    |     Decode -> KindTombstone
    |     remove guest:25 from index
    |     advance to 42
    |
    +-> offset 42: header read returns 0 bytes and io.EOF
          return ready DB; guest:25 remains absent
```

The current implementation rereads each header as part of the full-record read
and loads value bytes too. This is simpler with the current whole-record
`Decode` API, but does more startup I/O than Stage 3's header-and-key scan.

### E. `Put("guest:25", "Ayu")`

```text
Append at 42:
  [kind=0][keyLen=8][valLen=3][guest:25][Ayu]
  [42,43) [43,47)   [47,51)   [51,59)   [59,62)

On success:
  index["guest:25"] = {FileOffset:59, ValueSize:3}
  fileSize = 42 + 20 = 62

Get -> index -> ReadAt(3-byte buffer, 59) -> "Ayu"
```

Another restart reaches the same result:

```text
Replay order                 Index state
PUT at 0   -> "Adhitama"      present: {offset:17, size:8}
DEL at 25                    absent
PUT at 42  -> "Ayu"           present: {offset:59, size:3}
```

**The latest record for each key determines whether it exists and where its
current value lives.** A tombstone does not permanently prohibit future puts.

## 4. Update memory only after a successful append

Both `Put` and `Delete` follow this ordering:

```text
encode -> check error -> append -> check error -> update index and fileSize
```

Publishing the index change before writing could make memory disagree with
restart replay if writing fails. A failed write can still leave partial bytes;
not updating metadata does not roll back the disk. Successful `Write` also does
not promise crash durability; this code does not call `Sync`.

Errors identify the package and operation, with offsets where useful:

```text
kv: delete: append tombstone: <underlying error>
kv: open: decode record at offset 25: record: decode: unknown kind 2
```

Use `%w` to preserve underlying errors. Return `ErrEmptyKey` for empty API keys;
deleting a missing key returns `nil`.

## 5. Verification and current limits

- `internal/record/record_test.go` tests encoding/decoding separately using
  explicit expected bytes and table-driven subtests.
- `tombstone_test.go` checks deletion across restarts, put after delete, deletion
  in a later session, and preservation of empty values.
- Earlier-stage tests must continue passing.

```sh
go test -v ./internal/record
make test_stage_04
go test ./...
go vet ./...
```

The new format is **not backward-compatible** with Stage 3's 8-byte headers;
there is no migration/version detection implemented.

Widening arithmetic avoids `uint32` addition overflow, but is not an allocation
limit. `Open` currently allocates from decoded lengths before validating them
against remaining file bytes. Robust length validation, CRC32, and partial-write
recovery are Stage 5 work. Old records and tombstones remain until compaction;
concurrency safety comes later.

Course: [Stage 4 — Tombstones](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-4).
Previous: [Stage 3 — Hash index](stage-03-hash-index.md).
