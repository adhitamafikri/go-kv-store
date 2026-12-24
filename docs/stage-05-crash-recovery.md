# Stage 5 — Crash recovery

Recover the valid prefix of an append-only log, rebuild its index, and remove
invalid trailing bytes so future writes remain reachable after restart.

This guide explains Stage 5 recovery semantics using the current Stage 6
implementation in `internal/record`, `internal/segment`, `internal/engine`,
and `db.go`. Earlier single-file recovery has been replaced by segment scanning.

## 1. Record format and checksum coverage

```text
Relative ranges (end excluded):

 [0,4)     [4,5)    [5,9)       [9,13)      [13,13+k)  [13+k,13+k+v)
+----------+--------+------------+------------+------------+------------+
| CRC32    | kind   | key length | val length | key bytes  | val bytes  |
| 4 bytes  | 1 byte | 4 bytes    | 4 bytes    | k bytes    | v bytes    |
+----------+--------+------------+------------+------------+------------+
<---------------- header: 13 bytes ---------->
           <---------------- CRC32 input ---------------------------->
```

Lengths and the stored CRC are big-endian `uint32` values. CRC covers **all bytes
after its own field**, including kind and lengths, not just the value.

```text
Encode:
  reserve CRC slot -> fill kind/lengths -> append key/value
       -> ChecksumIEEE(encoded[4:]) -> PutUint32(encoded[0:4], checksum)

Decode:
  check header -> kind -> lengths -> record boundaries
       -> ChecksumIEEE(input[4:recordEnd])
       -> compare with Uint32(input[0:4])
            match    -> return Record
            mismatch -> error wrapping ErrCorrupt
```

Boundary checks come before slicing. Lengths must be widened before addition:
`uint64(kLen) + uint64(vLen)`, not `uint64(kLen + vLen)`.

CRC32 is a 32-bit error-detection checksum, not cryptographic authentication.
Different byte sequences can have the same checksum.

## 2. Single-pass recovery

Dependencies point downward, avoiding an import cycle:

```text
kv.Open
   |
   v
engine.NewEngine(dir, maxSegmentSize)
   +-> segment.Open(dir, id, flags)
   +-> engine.Recover(*Engine) (*Engine, error)
          +-> Segment.Scan(callback) (int64, error)
          |      +-> record.ParseHeader / record.Decode
          +-> callback updates keydir.IndexType
          +-> active segment: Truncate(lastGood)
```

`engine` does not import the root `kv` package or accept `*kv.DB`.
`Recover` mutates the engine's index and active size, returning the engine pointer
and an error. The end offset comes from `Segment.Scan`, not from `Recover`.

```text
kv.Open
 +-> NewEngine: MkdirAll, discover/open segments, initialize shared index
 |     +-> empty directory: create segment 1 and return ready engine
 |     +-> existing files: Recover(engine)
 |           +-> sort segment IDs oldest-to-newest
 |           +-> for each segment: Scan(callback)
 |           |     +-> size once; offset = 0
 |           |     +-> read 13-byte header
 |           |     +-> EOF/partial header: stop
 |           |     +-> ParseHeader; check size against remaining bytes
 |           |     +-> incomplete record: stop before allocation
 |           |     +-> read full record; Decode
 |           |     +-> ErrCorrupt: stop; other errors: propagate
 |           |     +-> callback(record, recordStart):
 |           |     |     put: update entry, including segment ID
 |           |     |     tombstone: remove entry
 |           |     +-> advance offset; repeat; return lastGood, nil
 |           +-> active only: Truncate(lastGood), update activeSegmentSize
 |           +-> return engine, nil
 |     +-> initialization error: close opened handles
 +-> return DB{engine: eng}
```

There is one forward traversal for both validation and index rebuilding.
The implementation still reads each header twice: once to determine size,
and again as part of its full-record read. It no longer scans the entire log
a second time to construct the index.

The remaining-file check prevents a short garbage tail from requesting a huge
allocation. It is **not** a separate record-size cap: a very large file could
still contain a large declared record that fits.

## 3. Why stop at the first invalid record?

Consider three puts with eight-byte keys and three-byte values:
each occupies `13 + 8 + 3 = 24` bytes.

```text
offset     0                24               48               72
           | valid put A    | corrupt put B  | later put C    |
           +----------------+----------------+----------------+
index      A included         B excluded       C excluded
lastGood                    24
```

Even if C appears decodable, the course requires discarding the first invalid
record **and everything after it in that file**. Recovery does not resynchronize
or cherry-pick later records. Valid earlier state remains, including any earlier
value for the key whose latest record was corrupted.

A torn record may fail its length check before CRC comparison. A byte flip can
leave lengths valid but fail the checksum. Both stop replay.

## 4. Truncate before allowing new appends

```text
Without truncation:
  [valid prefix][bad tail][new put]
                ^
  next Open stops here and never reaches the new put

With Truncate(lastGood):
  [valid prefix]
                ^
                new file end

Next append:
  [valid prefix][new put]
  next Open can validate and replay both
```

`Segment.Truncate(offset)` keeps `[0,offset)` without copying it.
Only validated records advance `offset`, so after successful truncation,
**offset equals active file size**. The engine tracks it to calculate later
append/value positions. `O_APPEND` places new writes at the actual file end.
Only the newest segment is truncated; older segments are opened read-only.

## 5. Recognizing corruption through error wrapping

```text
fmt.Errorf("record: decode: checksum mismatch: %w", ErrCorrupt)

returned wrapper
    |
    +-- Unwrap() --> record.ErrCorrupt

err == record.ErrCorrupt            -> false for the wrapper
errors.Is(err, record.ErrCorrupt)   -> true
```

`%w` preserves the wrapped error value. `%v` would include only its printed text.
Recovery can therefore identify corruption without matching arbitrary strings,
while preserving useful details for diagnostics.

Do not treat every error as corruption. A permission or device error should
propagate rather than silently cause data removal. The current code handles
header EOF as a scan boundary and propagates full-record read errors.

## 6. Verification

Course recovery tests in `recovery_test.go` exercise:

- Last record cut off mid-write.
- Garbage appended after valid records.
- A flipped value byte.
- New writes after recovery surviving another restart.

Record tests separately check exact encoded bytes, valid decoding, unknown
kinds, short headers, truncated values, and checksum mismatch. Corrupt decoder
results are checked using `errors.Is`.

```sh
make test_stage_05
go test -count=1 ./...
go vet ./...
```

Use [the fixture generator](../scripts/README.md) for independent expected
bytes. Fixtures remain fixed Go literals; tests do not need Python at runtime.

## 7. Deliberate limits

- `Write` returning an error does not terminate the process. A failed put or
  tombstone append can leave partial bytes while the in-memory state remains
  unchanged. Continuing writes in the same session is not made safe here.
  Rollback or refusing writes until reopening is deferred beyond this stage.
- Recovery runs during `Open`, not automatically after each failed write.
- No `Sync` is called: successful writes are not a promise of power-loss
  durability. Checksum verification and truncation do not replace persistence
  guarantees.
- There is no format migration, fixed maximum record size, or concurrency
  protection yet. Stage 6 adds rotation without changing the record format.
  Stage 4's nine-byte headers are incompatible with this thirteen-byte format.

Course: [Stage 5 — Crash recovery](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-5).
Previous: [Stage 4 — Tombstones](stage-04-tombstones.md).
Next/current architecture: [Stage 6 — Segments](stage-06-segments.md).
