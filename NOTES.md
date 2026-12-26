# Learning Notes

> This note contains the lesson learned from each stage of the project

Stages 1–4 below preserve historical implementations and byte layouts.
For current ownership and signatures, see [Stage 6](docs/stage-06-segments.md).

## Stage 1

> In this stage, I mostly learned about writing, updating/overwriting, deleting values from the memory and preventing values from being accidentally mutated by the outside statements

- Directly assigning `slice` copies its `header`, but not the underlying bytes
  - The `header` includes: **Memory address**, **length**, **capacity**
  - Memory address: _pointer to the slice's starting element in the underlying array_
- Enforce **independent ownership** on the value for preventing the accidental mutation on the original data
  - Leverage **copy** data before storing the data to the storage AND before returning the retrieved data from DB
    - We can simply use `bytes.Clone(value)`
    - Or we can use these set of operations:
      - Initialize a **zero-filled slice** with `cloned := make([]byte, len(value))`
      - Fill the new zero-filled slice with `copy(cloned, value)`. This copies the `value` bytes into the `cloned` slice. Then you can store that `cloned` slice into the database
      - Example:

        ```go
        cloned := make([]byte, len(value)) // allocate independent new slice for the backing storage
        copy(cloned, value) // Copy the bytes from that value into that backing storage
        db.data[string(key)] = cloned // Store the new slice into the map
        ```

  - Copying does not make bytes immutable. Cloning on both `Put` and `Get` prevents the callers from mutating the stored bytes through the input or returned slices. Callers must use `Put` to replace the stored value

## Stage 2

> Persist records in an append-only file; scan it to retrieve the latest value for a key.

- `os`: open/close files and choose read, write, create, and append modes.
- `path/filepath`: construct OS-aware file paths.
- `bufio.NewReader`: buffer reads to reduce underlying read calls; its default buffer is 4 KiB, not the file's size.
- `io.ReadFull`: fill a buffer with an exact byte count or return an error. Records are length-prefixed, not line-based.
- `encoding/binary`: encode/decode the two `uint32` length fields in big-endian order.
- Record layout: **8-byte header → key bytes → value bytes**.
- My Stage 2 implementation kept a write handle open and opened a separate read handle for each `Get`. Two handles are not required, and separate handles do not provide concurrency safety.
- Closing one independently opened handle does not close the others.

## Stage 3

### Pre-execution understanding

#### Storage concepts and record format

- Bitcask-style storage appends records to disk and keeps a keydir (hash index) in memory.
- Traditional Bitcask records include a checksum, timestamp, key size, value size, key, and value. Timestamp units depend on the format; a timestamp alone does not implement TTL.
- Our current record format omits checksums and timestamps: `[key length: 4 bytes][value length: 4 bytes][key bytes][value bytes]`.
- Each length field occupies 4 bytes because we encode it as `uint32`. This is a choice of our format, not a universal requirement.
- Keys and values occupy `len(key)` and `len(value)` bytes because their byte slices are written directly. Hexadecimal is only a readable display of those bytes; the content need not be text.
- Records are stored back-to-back without newline separators. Brackets in examples are explanatory, not stored bytes.
- File offsets count bytes from the beginning of the file, starting at `0`; they are not row numbers.
- The reader uses the length headers to find record boundaries: `next offset = current offset + 8 + key length + value length`.
- Example: a 19-byte key and 10-byte value occupy 37 bytes. If that record starts at offset `0`, the next record starts at offset `37`.

Instead of separate text rows (my initial assumption):

```text
[19][10][reservation:B16NX8H][aparthotel]
[25][10][add_on_request:AORQ001BNH][bath-bombs]
```

Records are stored continuously, without newline separators:

```text
[19][10][reservation:B16NX8H][aparthotel][25][10][add_on_request:AORQ001BNH][bath-bombs]
```

Both examples use explanatory notation: brackets are not stored, and each length
occupies 4 binary bytes, not decimal text. The record headers start at offsets
`0` and `37`; a third record would start at `80`.

#### Byte order (endianness)

- Endianness is the **order of the bytes** of a multi-byte number when it is stored. The bits inside each byte never change.
- **Big-endian:** the most significant byte (the byte worth the most) comes first. **Little-endian:** the least significant byte comes first.
- "Worth the most" depends on position, not value: in `0x0000012C`, the leading `00` is worth the most, even though `2C` is the larger value.
- "First" means the **lowest offset**. File bytes are read left to right in offset order, not right to left.
- `0x` only tells a reader that the number is written in hexadecimal; it is never stored. `0x0000012C`, `300`, and `0b100101100` are the same number.
- Two hex digits make one byte (each digit is 4 bits). A `uint32` is 32 bits: 4 bytes, or 8 hex digits. So `0000012C` splits into `00 00 01 2C`.
- Endianness reorders whole bytes, never the digits inside a byte:

  ```text
  offset:          0    1    2    3
  Big-endian:      00   00   01   2C    (looks like the number written normally)
  Little-endian:   2C   01   00   00    (not C2 10 00 00)
  ```

- The byte order is not stored in the file. The writer and reader must agree: `Put` uses `binary.BigEndian.PutUint32` and `Open` uses `binary.BigEndian.Uint32`.
- If the reader used little-endian, `00 00 01 2C` would decode as `0x2C010000` (about 738 million), and `Open` would try to allocate a huge key. Stage 5 validates decoded lengths before allocating.
- Big-endian (the course's suggested format) makes hex dumps easy to read, and it is the standard order for network protocols ("network byte order").
- The CPU's own memory order (arm64 is little-endian) does not matter: `encoding/binary` writes the requested order on any machine.

#### Stage 3 expectations

- Implement an in-memory hash index for average O(1) key lookup. Reading the value still takes time proportional to its size.
- After opening the file, `Open` scans the log to rebuild the index, mapping each key to its latest value's byte offset and size—not a memory address.
- `Open` returns a usable `DB` only after file opening and index building succeed.
- `Get` uses the index to locate records directly. After successfully appending a record, `Put` updates the index.
- Persistent deletion is introduced in Stage 4.
- If index building fails, `Open` cleans up opened resources and returns an error. The caller decides how to handle it; the database should not terminate the program.

### What I implemented and learned

#### One reusable file handle

- `os.O_RDWR | os.O_CREATE | os.O_APPEND` allows reads, creates a missing file, and makes writes append at the end. It does not create missing parent directories.
- Reusing one handle avoids repeated open/close overhead, not the cost of reading or writing bytes.
- `ReadAt(buffer, offset)` fills the supplied buffer at an explicit byte offset without moving the file cursor. The buffer's length determines how many bytes it reads.

#### Index and file-size tracking

- The index is `map[string]Entry`, where `Entry` holds `FileOffset int64` and `ValueSize int64`. The offset points to the **value**, not its record header.
- `Open`: open the file, record its size once, then scan headers and keys to rebuild the index. Later records replace earlier entries for the same key; values need not be loaded.
- `Get`: look up the key, allocate a value-sized buffer, and perform one `ReadAt`. A missing key returns `ErrNotFound`.
- `Put`: append the record, then update the index and tracked size only after a successful write:

  ```text
  value offset = old file size + 8 + key length
  new file size = old file size + 8 + key length + value length
  ```

- Calling `Stat` before every write would work, but adds a filesystem operation even when the subsequent write fails. Tracking the size avoids that repeated call.
- Wrap read/write errors with `%w` to add context while preserving their cause.
- Trade-off: much faster lookups, but memory is needed for keys and metadata. Startup still scans the log, and reading a value costs time proportional to its size.

#### Example: disk bytes and index

Two records appended to an empty file:

```text
Record 1: 24 bytes
Offset    0          4          8           16          24
          | keyLen=8 | valLen=8 | guest:25  | Adhitama  |
Bytes     |    4     |    4     |     8     |     8     |

Record 2: 47 bytes
Offset    24          28          32                         55                   71
          | keyLen=23 | valLen=16 | reservation:RSV12345AIR | STAY_IN_PROGRESS |
Bytes     |     4     |     4     |            23          |        16        |
```

The diagrams show field boundaries, not stored separators. Lengths are binary
integers: `keyLen=8` is stored as `00 00 00 08`. The file contains 71 bytes.

```text
index["guest:25"]                = Entry{FileOffset: 16, ValueSize: 8}
index["reservation:RSV12345AIR"] = Entry{FileOffset: 55, ValueSize: 16}
```

The saved benchmarks (`phase2-baseline.txt` and `phase3-index.txt`) show indexed
lookups staying roughly flat at 353–369 ns across 1,000–50,000 keys, while log
scans grow from about 39.5 µs to 1.59 ms.

## Stage 4 — Tombstones

> Persist deletion without modifying old records in the append-only log.

- The header now includes a **one-byte kind**, not one bit: `[kind: 1][key length: 4][value length: 4]`. Header size increases from 8 to **9 bytes**; the Stage 3 examples above describe the older format.
- `KindRecord = 0` means a put; `KindTombstone = 1` means a deletion. An empty value is still valid: **kind, not value length, determines deletion**.
- `Delete` checks the index, appends a key-only tombstone, then removes the index entry and advances the tracked file size after a successful write. Missing keys return `nil`; empty keys return `ErrEmptyKey`.
- Deletion becomes visible immediately, but old key/value bytes remain on disk until compaction.
- `Open` replays records in file order: puts add/replace index entries; tombstones remove them. A later put restores a deleted key, including after restart.

  ```text
  Log order                  Index state for guest:25
  PUT "Adhitama"          ->  present
  DELETE                 ->  absent
  PUT "Ayu"              ->  present, pointing to "Ayu"
  ```

- `internal/record` owns `Record`, `Kind`, and the `Encode`/`Decode` functions. This separates binary-format logic from DB operations and allows independent table-driven tests.
- `Encode` builds header + key + value bytes in memory; it does not write the file.
- `Decode` validates header size, kind, and record boundaries before slicing. Widen decoded lengths **before addition** to avoid `uint32` overflow. Returned key/value slices share the input buffer.
- Unlike Stage 3's key-only scan, the current `Open` reads a header, calculates the full record size, then reads the whole record for `Decode`.
- New value offset: `old file size + 9 + key length`. After writing, advance the tracked size by `len(encodedBytes)`.
- Errors use package/operation context and `%w` for underlying causes. Sentinels such as `ErrNotFound` and `ErrEmptyKey` identify recognizable API conditions.
- `Open` now uses `os.MkdirAll` before opening the data file, fulfilling Stage 1's missing-directory requirement.
- Limitations: old 8-byte-header files are incompatible; checksum verification, allocation limits, and recovery from partial writes belong to Stage 5. Successful writes here do not imply crash-durable storage.

See [Stage 4 — Tombstones](docs/stage-04-tombstones.md) for byte layouts and operation walkthroughs.

## Stage 5 — Crash recovery

> Validate the log, preserve its valid prefix, and make future appends reachable.

- Records now begin with a **4-byte CRC32**. The header is **13 bytes**: `[CRC: 4][kind: 1][key length: 4][value length: 4]`.
- `crc32.ChecksumIEEE` covers the kind, both lengths, and actual key/value bytes—not the checksum field itself. CRC32 detects accidental corruption; it is not cryptographic protection or proof of crash durability.
- `Encode` builds the entire record, computes CRC over `[4:]`, then writes the checksum into `[0:4]` in big-endian order.
- `Decode` checks boundaries, recalculates CRC over `[4:recordEnd]`, and compares it with the stored CRC before returning the record.
- Current `engine.Recover(*Engine) (*Engine, error)` replays sorted segments into the engine's shared index. `Segment.Scan` validates each file and reports records through a callback; `NewEngine` owns handles and cleans up on initialization failure.
- `record.ParseHeader` reads lengths from `[5:9]` and `[9:13]` and derives boundaries using `uint64`. `Segment.Scan` checks the declared size against remaining file bytes **before allocating**.
- Only validated records update the index and advance `offset`. At an incomplete header, impossible record size, or corrupt record, stop; do not search for later records.

  ```text
  Before: [valid records][first invalid record][later bytes]
           0             offset
  After:  [valid records]
           0             offset = recovered file size
  ```

- `Segment.Scan` returns the last valid end offset. Recovery truncates **only the active segment** to that offset and updates `activeSegmentSize`; older segments are not truncated. Truncation keeps later appends reachable on restart.
- Genuine filesystem errors propagate; they must not be silently treated as corrupt data.
- `%w` preserves an error chain. `errors.Is(err, record.ErrCorrupt)` finds the sentinel even inside descriptive wrappers; `==` only checks directly. `errors.As` finds a particular error type.
- Exact-byte fixtures are generated independently with Python's `struct` and `zlib`; `make record-fixture` prints Go literals without calling our encoder.
- Scope limitation: a failed `Put` or `Delete` returns an error—it does **not** automatically terminate the program. Partial bytes may remain. Safely continuing writes in that same session is deferred; current repair happens during the next `Open`.
- Recovery does not call `Sync`, impose a separate maximum record size, or migrate old formats. Those are separate concerns; fitting inside the file is not a fixed memory-use limit.

See [Stage 5 — Crash recovery](docs/stage-05-crash-recovery.md) for byte positions, recovery diagrams, and verification commands.

## Stage 6 — Segments

### Understanding the model

- Segmentation divides the append-only log into multiple files instead of one ever-growing file. A single large file can work well; segments mainly make file lifecycle and space reclamation easier to manage.
- Segmentation alone does **not** make reads, writes, or startup faster. Indexed `ReadAt` does not scan the whole file, and appending does not inherently slow as a file grows. Rebuilding the index still scans the total log bytes across all segments.
- Older segments stop receiving writes, making them manageable units for the later compaction and merge stage.
- “Chunks” is a reasonable informal description. “Partitions” can be misleading: partitioning often divides keys into groups, while these segments divide the log by write order.
- Rotate **before** an append would exceed the configured size. A record that fits exactly does not trigger rotation; an oversized record may occupy an otherwise empty segment.
- Both puts and deletions append records to the active segment: a put stores a value, while a deletion stores a tombstone.
- An index entry identifies the latest live value using its segment ID, value offset, and value size. The segment ID is index metadata, not an extra field in the encoded record.
- The engine keeps segment handles open for reads. The newest segment by ordered ID is active and receives appends—not whichever entry happens to appear last during map iteration.

```text
Older segments: unchanged, available for reads
Newest segment: receives appends
Index:          points to each live key's latest value
```

### Implementation notes

- `DB` retains only an engine pointer; its methods delegate to engine methods.
- Engine index entries contain a `uint32` segment ID, value offset, and value size. Segment IDs are not stored in record bytes.
- `Engine` owns `map[uint32]*segment.Segment`, the active ID/size, directory, maximum size, and key index.
- Both `Put` and `Delete` rotate before an append exceeds the limit, unless the active segment is empty. Zero `MaxFileSize` selects 64 MiB.
- `segment.Name` formats IDs as `%06d.data`; IDs start at 1. `segment.Open` takes a directory, ID and file flags.
- Map iteration is unordered: recovery sorts IDs before scanning. Puts replace entries; tombstones remove them.
- `Segment.ReadAt` wraps errors, so callers must use `errors.Is` for EOF. `Scan` currently reads the private file directly and handles its unwrapped EOF.
- `Engine.Close` attempts every close and combines failures with `errors.Join`.
- Public `kv.ErrNotFound` and `kv.ErrEmptyKey` reference the engine sentinels; wrapping with `%w` preserves identity.

See [Stage 6 — Segments](docs/stage-06-segments.md).

## Stage 7 — Merge and Compaction

### Understanding the mechanism

1. Merge and compaction reclaim storage space used by overwritten values and deleted keys. Only live keys are rewritten.
2. Without this mechanism, the index rebuild will be slower because more items and more segments need to be read and iterated upon. Reads are not faster after a merge: `Get` is already one index lookup and one positioned read.
3. Merged segments start at old active ID + 1, so they sort after every file they replace. New writes then go to segment n+1, where n is the last ID created by the merge. The reason is the index replay goes in ID order and the later record wins.
4. We can actually make the system write to the very last segment created on successful compaction, but providing a new next segment keeps the merged output separate from the new writes. (Design reason, not course text.)
5. Old files are removed only after the merged output is fully written. The index and segment set are switched first, so a cleanup failure cannot leave the engine pointing at deleted files.
6. Dropping tombstones is safe only because all older files are removed. If an older file holding a key's earlier put survived without the tombstone, the deleted key would come back on restart.

### Implementation notes

- Each live key: read its value, encode a full record, rotate if `size + len(encoded) > maxSegmentSize`, append, then add the entry to a temporary index.
- After rotating, the value offset is computed from the new segment's size (`0`), not the previous segment's size.
- Every merged segment is added to the new segment set as soon as it is opened, so the last merged segment is never lost and a merge with no live keys leaks no handle.
- Switch, then clean up: `e.segments`, `e.activeSegment`, `e.activeSegmentSize` and `e.index` are replaced together; nothing in the switch can fail.
- `errors.Join` returns a new error: keep it in its own accumulator (`cleanupErr = errors.Join(cleanupErr, err)`). It ignores `nil` arguments.
- Frozen means no more appends, not no reads. `Segment.Append` refuses writes to a frozen segment; merge itself still reads from frozen segments.

See [Stage 7 — Merge and compaction](docs/stage-07-merge.md).

## Stage 8 — Concurrency

1. RWMutex belongs to the sync package of golang
2. RLock is used for locking read operations.
   1. This lock is shared, many readers can hold it at once
   2. Using this on writes is dangerous, because two and more writers can hold it at once and change the map together. This will cause **data race**, which may crash the program with concurrent map write error
3. Lock is used for locking write operations
   1. This lock is exclusive, only one writer can hold it. No readers can hold it while it's held by the writer
   2. Using this on reads, makes the read operations slower, because it will wait for each other
4. Locking can be invoked by simply mu.Lock or mu.RLock, with the deferred unlock statement afterwards. Make sure it covers every access to the shared state, from the first read to the last write
5. Locking prevents:
   1. **Data races:** multiple goroutines access the same memory and one of them writes
   2. **Half-finished multi-step changes:** a goroutine seeing the state between the steps of one write
6. The **Append** and **Index Update** must be done within a single locked section. Making sure that the order of the appends matches the order of the updated index entries, because we don't want the index to be in different orders upon index update vs. restart
7. RWMutex is **NOT REENTRANT**, which means that a method that holds the lock can't call another method that locks again. This will cause **deadlock**. One of the way to tackle this problem is to create a reusable-unexported function that can be called by those methods, if it happens to be mandatory for both methods to call, making sure that the methods are not calling to the same method/function that holds to a lock
8. In my implementation, the **Merge()** holds the lock for its whole run, every GET/PUT must wait for it to finish. That can be improved later after we finished all the stages of this course
9. **NewEngine** and **Recover** don't need locks, because no goroutines can reach the **Engine** before the **NewEngine** returns it
10. Verify with `make test-race` (`go test -race -count=1 ./...`). Concurrency tests can pass by luck without the race detector, and `make test_stage_08` doesn't pass `-race`

See [Stage 8 — Concurrency](docs/stage-08-concurrency.md).

## Stage 9 — Over the Network

> The goal of this stage is to run the program locally, then access it over the network using `nc`. When it works, it feels like using the Redis CLI, but I'm the one who built it.

1. `Serve` takes a listener instead of a port because it doesn't need to know where the listener comes from: the caller decides. `main` bootstraps the application: it reads config (port, data directory), opens the DB, creates the listener with `net.Listen`, then calls `server.New(db).Serve(ln)`. Tests create their own listener on `127.0.0.1:0` (a random free port), so tests never collide. Any `net.Listener` works (TCP, Unix socket, TLS), and the caller controls its lifetime: closing the listener makes `Serve` return.
2. Without `go`, each connection has to wait until the currently active connection is closed. With one goroutine per connection, many clients are served concurrently. `Serve` only accepts and hands off; the handler owns the connection (`defer conn.Close()`).
3. `scanner.Scan()` returns `false` in two cases: a normal end (EOF, the client closed) or a read error. `scanner.Err()` tells them apart: it is `nil` on a normal end. Before the loop nothing has been read, and inside the loop `Scan()` just succeeded, so `Err()` is only meaningful after the loop. Lines longer than 64 KiB stop the loop with `bufio.ErrTooLong`.
4. The reply comes from the DB's result, not from the request. Success, failure (e.g. a disk error) and not-found are only known after the DB call. The parsed request only describes what the user asked for. GET checks `errors.Is(err, kv.ErrNotFound)` first, then any other error, then success.
5. `log.Fatal` is not just the highest severity: it logs, then calls `os.Exit(1)`, which ends the whole program immediately and skips all deferred calls. Inside a handler, one bad client would shut down the server for everyone. A panic in any goroutine also crashes the whole program unless it is recovered. In a handler: `log.Printf` and `return`. `log.Fatal` only belongs in `main`, during startup.
6. `bufio.ScanLines` already strips a trailing `\r` (carriage return) before the `\n`, so `\r\n` clients such as `nc -c` or telnet work. Only a `\r` directly before the `\n` is removed; a `\r` elsewhere in the line stays in the input.
See [Stage 9 — Over the network](docs/stage-09-network.md).

## Stage 10

TBD

## Closing

### Post-course review — deferred design decisions

These are optional hardening topics, not unfinished Stage 5 course requirements.
Revisit after completing the course; do not treat the options below as settled policies.

- [ ] **Unknown kinds and format compatibility:** currently, an unknown kind is `ErrCorrupt` and recovery truncates at it. Consider distinguishing unsupported formats from corruption so a newer-format file fails to open without being modified. Decide how to identify versions; a valid CRC alone does not establish compatibility.
- [ ] **Durability policy:** decide when to call `Sync` after recovery truncation and during normal writes. Define what successful operations guarantee under process crashes versus power loss; synchronizing truncation alone does not make later appends durable.
- [ ] **Failed appends within a session:** choose rollback or refusal of further writes until reopening. Cover both `Put` and `Delete`, including failure of rollback itself. A write error does not automatically terminate the process.
- [ ] **Closed-database contract:** define behavior after `Close`, including repeated closes, before introducing an `ErrClosed` sentinel. A nil file handle is not itself proof that the DB was closed.
- [ ] **Allocation limits:** consider a documented maximum record size in addition to remaining-file checks, with validation before allocation and before narrowing lengths to `uint32`.

**Completed cleanup:** header parsing is centralized in `record.ParseHeader`;
both decoding and segment scanning reuse it.
