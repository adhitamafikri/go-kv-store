# Stage 9 — Over the network

Current implementation reference. Storage, locking and merge are unchanged
from [Stage 8](stage-08-concurrency.md); this stage puts the DB behind a
line-based text protocol on TCP.

## Package layout

```text
cmd/kvserver        main: open DB, listen on :8123, Serve
 +-> server         accept loop, one goroutine per connection
       +-> protocol pure: parse a line, format a reply (no networking)
       +-> kv.DB    Get / Put / Delete
```

`protocol` has no I/O, so it is unit-tested on its own. `server` never builds
reply strings by hand.

## Protocol

One command per line, `\n` terminated. Keys contain no spaces; the value is
the rest of the line after the key and may contain spaces.

```text
SET <key> <value>   -> OK
GET <key>           -> VALUE <value>  |  NOT_FOUND
DEL <key>           -> OK
anything invalid    -> ERR <message>   (connection stays open)
```

Parsing: `strings.SplitN(line, " ", 2)` separates the operation from the rest;
each operation then splits the rest again (`SET` with `n = 2`, so the value
keeps its spaces).

Design decisions (beyond the course's minimum, which only requires `ERR…`):

| Input | Reply |
|---|---|
| `GET k`, `DEL k` | normal |
| `GET`, `GET k extra`, `GET  k` (double space → empty key) | `ERR` |
| `SET k v w` | `OK`, value `"v w"` |
| `SET k`, `SET k ` (no or empty value), `SET  k v` (empty key) | `ERR` |
| `get k` (lowercase), `FLY away` | `ERR` (commands are case-sensitive) |
| empty line | no reply (see limits) |

`bufio.ScanLines` strips a trailing `\r` before `\n`, so `\r\n` clients
(`nc -c`, telnet) work unchanged.

## API

```go
// internal/protocol
type OpType string                    // OpTypeGet, OpTypeSet, OpTypeDel
type Parameter struct{ Op OpType; Key, Value string }
Parse(command string) (*Parameter, error)   // nil, nil for an empty line
ReplyOK() string                      // each reply includes the trailing "\n"
ReplyNotFound() string
ReplyValue(v string) string
ReplyErr(e error) string

// server
New(db *kv.DB) *Server
(*Server).Serve(l net.Listener) error // returns when Accept fails
(*Server).Shutdown(ctx context.Context) error   // stub until Stage 10
```

These are API summaries, not a compilable Go source block.

## Request flow

```text
Serve(l):  loop { conn := l.Accept(); go s.handleConn(conn) }

handleConn(conn):
  defer conn.Close()
  for scanner.Scan():                 // one line, "\n" (and "\r") removed
    p, err := protocol.Parse(line)
      err      -> write ReplyErr, continue
      p == nil -> no reply
    switch p.Op:
      GET: ErrNotFound -> NOT_FOUND; other err -> ERR; else VALUE
      SET/DEL: err -> ERR; else OK
    write reply; on write error -> return (client gone)
  after the loop: log scanner.Err() if not nil
```

- `Serve` takes a listener, not a port: `main` and the tests choose it (tests
  use `127.0.0.1:0`), and closing it is what makes `Serve` return.
- The reply is chosen from the DB call's result, never from the request.
- A handler logs with `log.Printf` and returns; it never calls `log.Fatal`,
  which would `os.Exit` the whole server.
- Concurrency safety comes from the engine's `RWMutex` (Stage 8); the server
  adds no locks of its own.

## Running it

```sh
make run                                   # listens on :8123, data in ./tmp/data
nc localhost 8123                          # interactive; Ctrl-C to quit
printf 'GET guest:1\n' | nc -w 1 localhost 8123   # one-shot
```

Checked by hand: data survives a server restart; several `nc` sessions share
state and interleave commands.

## Verification

```sh
go test -race -count=1 -run Stage09 -v ./server
make test-race
go vet ./...
gofmt -l .
```

All passed (Stages 1–9). Course tests cover SET/GET/DEL, values with spaces,
`ERR` without disconnecting, shared state across clients, and 20 concurrent
clients × 50 SET/GET pairs. `protocol` has 17 table-driven `Parse` cases.

## Known limits

- **Empty line gets no reply.** A client that waits for one reply per line
  (like the test's `do()`) would block until its deadline.
- **No unit tests for the `Reply…` functions** yet; they are covered only
  through the server tests.
- **Lines over 64 KiB** end the connection (`bufio.ErrTooLong`); the
  scanner's default buffer is not raised.
- **No graceful shutdown.** Ctrl-C kills the process without closing the DB
  or connections; `log.Fatalf` in `main` skips deferred closes. Stage 10 adds
  `Shutdown(ctx)` and `ErrServerClosed`.
- No authentication, TLS, or binary-safe values over the wire (values cannot
  contain `\n`).

Course: [Stage 9](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-9).
Previous: [Stage 8 — Concurrency](stage-08-concurrency.md).
