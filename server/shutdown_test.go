package server_test

// Stage 10b — Context: graceful shutdown.
//
// New API:
//   var ErrServerClosed = errors.New(...)   // returned by Serve after Shutdown
//   func (s *Server) Shutdown(ctx context.Context) error

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
	"github.com/adhitamafikri/go-kv-store/server"
)

type runningServer struct {
	addr     string
	srv      *server.Server
	db       *kv.DB
	serveErr chan error
}

func startShutdownServer(t *testing.T) *runningServer {
	t.Helper()
	db := kvtest.MustOpen(t, kvtest.TempDir(t), kv.Options{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rs := &runningServer{addr: l.Addr().String(), srv: server.New(db), db: db, serveErr: make(chan error, 1)}
	go func() { rs.serveErr <- rs.srv.Serve(l) }()
	t.Cleanup(func() {
		l.Close()
		db.Close()
	})
	return rs
}

func (rs *runningServer) shutdownAsync(timeout time.Duration) <-chan error {
	ch := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		ch <- rs.srv.Shutdown(ctx)
	}()
	return ch
}

func waitErr(t *testing.T, ch <-chan error, within time.Duration, what string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(within):
		t.Fatalf("%s did not return within %v", what, within)
		return nil
	}
}

func expectClosed(t *testing.T, c net.Conn, r *bufio.Reader) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if line, err := r.ReadString('\n'); err == nil {
		t.Fatalf("expected the server to close the connection, got %q", line)
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("connection still open 2s after shutdown")
	}
}

func TestStage10_ShutdownIdleConnections(t *testing.T) {
	rs := startShutdownServer(t)

	a := dial(t, rs.addr)
	b := dial(t, rs.addr)
	expect(t, a.do("SET k v"), "OK")
	expect(t, b.do("GET k"), "VALUE v")

	err := waitErr(t, rs.shutdownAsync(2*time.Second), time.Second, "Shutdown with only idle clients")
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := waitErr(t, rs.serveErr, time.Second, "Serve"); !errors.Is(err, server.ErrServerClosed) {
		t.Fatalf("Serve should return server.ErrServerClosed after Shutdown, got %v", err)
	}
	expectClosed(t, a.conn, a.r)
	expectClosed(t, b.conn, b.r)

	if c, err := net.DialTimeout("tcp", rs.addr, time.Second); err == nil {
		c.Close()
		t.Fatal("new connections must be refused after Shutdown")
	}
}

func TestStage10_ShutdownWaitsForInFlightCommand(t *testing.T) {
	rs := startShutdownServer(t)
	c := dial(t, rs.addr)

	// Start a command but don't finish the line yet: it is in flight.
	fmt.Fprint(c.conn, "SET booking:9 confirmed")
	time.Sleep(100 * time.Millisecond)

	done := rs.shutdownAsync(3 * time.Second)
	select {
	case err := <-done:
		t.Fatalf("Shutdown returned (%v) while a command was still in flight", err)
	case <-time.After(300 * time.Millisecond):
	}

	// Finish the command: it must be executed and answered.
	fmt.Fprint(c.conn, "\n")
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := c.r.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "OK" {
		t.Fatalf("in-flight command should complete with OK, got %q, %v", line, err)
	}
	// Then the server closes the connection and Shutdown succeeds.
	expectClosed(t, c.conn, c.r)
	if err := waitErr(t, done, 2*time.Second, "Shutdown"); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	kvtest.MustGet(t, rs.db, "booking:9", "confirmed")
}

func TestStage10_ShutdownRespectsDeadline(t *testing.T) {
	rs := startShutdownServer(t)
	c := dial(t, rs.addr)

	fmt.Fprint(c.conn, "SET never finished") // no newline, ever
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	err := waitErr(t, rs.shutdownAsync(300*time.Millisecond), 2*time.Second, "Shutdown")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown should give up with context.DeadlineExceeded, got %v", err)
	}
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Fatalf("Shutdown returned after %v, before its deadline", took)
	}
	// When it gives up, it force-closes what's left.
	expectClosed(t, c.conn, c.r)
}
