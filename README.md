# Go KV Store

The Riak Bitcask-style KV Store built with Golang

See this artifact for details: <https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe>

## Inspecting Test Data

Tests using `kvtest.TempDir` create their own data directories under the project's
`tmp/` folder, such as `tmp/TestStage03_ManyKeys-<random>/`. They populate their own
data files rather than using an existing database file. The first segment is
`000001.data`; Stage 6 tests may create additional numbered segments.

These directories are automatically removed after each test by default. To keep
them for inspection, set the project's custom `KVTEST_KEEP` environment variable
to `1`:

```sh
KVTEST_KEEP=1 go test -run '^TestStage03_ManyKeys$' -v .
```

The verbose test output prints the retained directory's path. You can inspect its
binary data with:

```sh
xxd tmp/<test-directory>/000001.data
```

`KVTEST_KEEP` is implemented by `internal/kvtest/kvtest.go`, not by Go itself.
It only affects tests using this helper; it does not affect `testing.T.TempDir`.
Retained directories must be cleaned up manually when no longer needed.

## Project Structure

Current Stage 6 ownership:

- `db.go`: public `DB` methods delegate to `internal/engine`.
- `kv.go`: `Options` and public error aliases sharing the engine sentinels.
- `internal/engine`: index, segment set, rotation, recovery ordering and cleanup.
- `internal/segment`: naming, opening, append, positioned reads, scan, size,
  truncation and close for one file.
- `internal/record`: header parsing, binary encoding/decoding and CRC.

See [Stage 6 — Segments](docs/stage-06-segments.md) for current signatures and
recovery flow. Earlier stage guides preserve historical formats and examples.

The following is the **planned Stage 10 structure**, not a list of files that
all exist today:

```bash
go-kv-store/
├── go.mod                   # module github.com/adhitamafikri/go-kv-store  (the tests import this path)
├── tmp/                     # test & local data; only README.md is committed
├── db.go                    # public API: DB, Open and operation delegation → engine
├── kv.go                    # Options, ErrNotFound and ErrEmptyKey aliases
├── db_test.go               # stage 1  ┐
├── persistence_test.go      # stage 2  │
├── index_test.go            # stage 3  │  acceptance tests for the public DB API,
├── tombstone_test.go        # stage 4  │  black-box (package kv_test), next to db.go  
├── recovery_test.go         # stage 5  │
├── segment_test.go          # stage 6  │
├── merge_test.go            # stage 7  │
├── concurrency_test.go      # stage 8  │
├── merge_cancel_test.go     # stage 10 ┘
├── server/
│   ├── server.go            # New, Serve, Shutdown: networking only
│   ├── server_test.go       # stage 9
│   └── shutdown_test.go     # stage 10
├── internal/
│   ├── kvtest/kvtest.go     # shared test helpers (given in stage 1)
│   ├── record/              # record.go   + record_test.go    ← your unit tests
│   ├── keydir/              # keydir.go   + keydir_test.go
│   ├── segment/             # segment.go  + segment_test.go
│   ├── engine/              # engine.go   + engine_test.go
│   └── protocol/            # protocol.go + protocol_test.go
└── cmd/kvserver/main.go     # runnable binary to poke at with nc
```
