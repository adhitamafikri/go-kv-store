# Record fixtures (Python 3)

Generate independent expected bytes for the Stage 5 record format:

```sh
make record-fixture KIND=0 KEY='guest:25' VALUE='Santorini Mario'
make record-fixture KIND=1 KEY='guest:25'
```

Or invoke Python directly:

```sh
python3 scripts/record_fixture.py --kind 0 --key 'guest:25' --value 'Santorini Mario'
```

The script prints a copy-ready Go `[]byte{...}` expression, CRC32, byte lengths,
and total size. It only prints output; it never edits tests. Python is pinned
in `.prototools`; no third-party Python packages are required.

Inputs are UTF-8 text, not Go escape sequences: typing `\n` supplies a backslash
and `n`, not a newline. A shell such as zsh can pass an actual newline using
`$'line\nbreak'`. Command-line arguments cannot contain NUL bytes; use explicit
byte fixtures for those cases. All lengths count encoded bytes, not characters.

The format is big-endian `[CRC32][kind][keyLen][valueLen][key][value]`.
CRC32 covers everything after its own four-byte field. Kinds are `0` (put) and
`1` (tombstone); tombstones require an empty value.

Use a valid fixture as the starting point for malformed decoder inputs:

- Unknown kind: change byte 4 to an unsupported kind and recalculate the CRC
  independently if you want only the kind to be invalid. The normal generator
  intentionally rejects unsupported kinds.
- Truncated record: keep the original header/CRC but remove payload bytes.
- Checksum mismatch: change a key/value byte without changing lengths or CRC.

Do not call the Go `Encode` function to generate its own expected output.
Keep these fixtures as fixed literals so the tests do not require Python at runtime.
