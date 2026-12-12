# Learning Notes

> This note contains the lesson learned from each stage of the project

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

> This stage requires us to play with files, mainly for creating a new file in the designated directory and writing to it

- Interacting with files (_writing or reading_) requires us to utilize these packages:
  - `os`:
    - opening/closing file
    - determining the file-open mode (create, append, write-only, .etc)
  - `path/filepath`: os-aware utility functions for manipulating the filename path
  - `bufio`: buffered I/O, for helping us optimizing the file read process by creating a new _READER_ which size is default to the original provided file size
  - `io`:
    - Read the value line by line in the loop
    - Checking if the file read reaches EOF
  - `encoding/binary`:
    - Utilize `BigEndian` to convert array of bytes to number, or vice-versa. Helping us to know the length of the row's key and value
- Row values are constructed by arranging the _byte arrays_ of the: **header**, **key**, then **value**
- Typically, when interacting with files for writing and reading purpose, we need to have 2 distinct `OpenFile` sessions:
  - 1 session for writing purpose. This one is initiated upon database `Open` once, which allows the system to do writes to the file across the process lifetime. The rationale is we can reduce the memory overhead by directly writing the contents to the file, which is open for write since the process starts
  - 1 session for reading purpose. This one must be done specifically on the `Get` or similar methods which is responsible for reading the values from the target file. The rationale is we want to make sure the value retrieval does not get interrupted with write processes
  - However, it is also possible to have more than 2 `OpenFile` sessions. The use case might be to speed up the write process nor when the write does not take the proper data ordering into account. When the `file.Close()` is invoked, all those sessions pointing to that particular file will be closed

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

#### Stage 3 expectations

- Implement an in-memory hash index for average O(1) key lookup. Reading the value still takes time proportional to its size.
- After opening the file, `Open` scans the log to rebuild the index, mapping each key to its latest record's file offset—not a memory address.
- `Open` returns a usable `DB` only after file opening and index building succeed.
- `Get` uses the index to locate records directly. After successfully appending a record, `Put` updates the index.
- Persistent deletion is introduced in Stage 4.
- If index building fails, `Open` cleans up opened resources and returns an error. The caller decides how to handle it; the database should not terminate the program.

## Stage 10

TBD

## Closing

TBD
