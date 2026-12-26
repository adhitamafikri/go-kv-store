package server_test

// Stage 9 — Over the network: a tiny text protocol on TCP.
//
// Protocol (one command per line, '\n' terminated):
//   SET <key> <value>   ->  OK
//   GET <key>           ->  VALUE <value>   |  NOT_FOUND
//   DEL <key>           ->  OK
//   anything else       ->  ERR <message>
// Keys contain no spaces. A value is the rest of the line after the key
// (it may contain spaces).

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
	"github.com/adhitamafikri/go-kv-store/server"
)

func startServer(t *testing.T) (addr string, db *kv.DB) {
	t.Helper()
	db = kvtest.MustOpen(t, kvtest.TempDir(t), kv.Options{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(db)
	go srv.Serve(l)
	t.Cleanup(func() {
		l.Close()
		db.Close()
	})
	return l.Addr().String(), db
}

type client struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func dial(t *testing.T, addr string) *client {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &client{t: t, conn: c, r: bufio.NewReader(c)}
}

func (c *client) do(cmd string) string {
	c.t.Helper()
	c.conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := fmt.Fprintf(c.conn, "%s\n", cmd); err != nil {
		c.t.Fatalf("write %q: %v", cmd, err)
	}
	line, err := c.r.ReadString('\n')
	if err != nil {
		c.t.Fatalf("reading reply to %q: %v", cmd, err)
	}
	return strings.TrimRight(line, "\r\n")
}

func expect(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestStage09_SetGetDel(t *testing.T) {
	addr, _ := startServer(t)
	c := dial(t, addr)

	expect(t, c.do("GET guest:1"), "NOT_FOUND")
	expect(t, c.do("SET guest:1 Fikri"), "OK")
	expect(t, c.do("GET guest:1"), "VALUE Fikri")
	expect(t, c.do("DEL guest:1"), "OK")
	expect(t, c.do("GET guest:1"), "NOT_FOUND")
}

func TestStage09_ValueWithSpaces(t *testing.T) {
	addr, _ := startServer(t)
	c := dial(t, addr)

	expect(t, c.do("SET note late check-out at 2 pm"), "OK")
	expect(t, c.do("GET note"), "VALUE late check-out at 2 pm")
}

func TestStage09_UnknownCommand(t *testing.T) {
	addr, _ := startServer(t)
	c := dial(t, addr)

	if got := c.do("FLY away"); !strings.HasPrefix(got, "ERR") {
		t.Fatalf("unknown command should reply ERR..., got %q", got)
	}
	// The connection must stay usable after an error.
	expect(t, c.do("SET k v"), "OK")
}

func TestStage09_SharedStateAcrossClients(t *testing.T) {
	addr, db := startServer(t)
	a := dial(t, addr)
	b := dial(t, addr)

	expect(t, a.do("SET shared hello"), "OK")
	expect(t, b.do("GET shared"), "VALUE hello")
	kvtest.MustGet(t, db, "shared", "hello") // the server really uses the DB
}

func TestStage09_ManyConcurrentClients(t *testing.T) {
	addr, _ := startServer(t)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			r := bufio.NewReader(conn)
			for j := 0; j < 50; j++ {
				fmt.Fprintf(conn, "SET c%d-k%d v%d\n", i, j, j)
				if line, _ := r.ReadString('\n'); strings.TrimSpace(line) != "OK" {
					t.Errorf("client %d SET: got %q", i, line)
					return
				}
				fmt.Fprintf(conn, "GET c%d-k%d\n", i, j)
				want := fmt.Sprintf("VALUE v%d", j)
				if line, _ := r.ReadString('\n'); strings.TrimSpace(line) != want {
					t.Errorf("client %d GET: got %q want %q", i, line, want)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}
