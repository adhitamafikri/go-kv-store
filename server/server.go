package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/protocol"
)

var ErrServerClosed = errors.New("server: closed")

type Server struct {
	db *kv.DB
	mu sync.Mutex
	l net.Listener
	conns map[net.Conn]struct{}
	closed bool
	wg sync.WaitGroup
}

func New(db *kv.DB) *Server {
	return &Server{
		db: db,
		conns: make(map[net.Conn]struct{}),
	}
}

func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	s.l = l
	s.mu.Unlock()

	for {
		conn, err := l.Accept()
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			if conn != nil {
				conn.Close()
			}
			return ErrServerClosed
		}
		if err != nil {
			s.mu.Unlock()
			return fmt.Errorf("server: accept: %w", err)
		}
		
		s.wg.Add(1)
		s.mu.Unlock()
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer s.wg.Done()
	defer conn.Close()
	
	s.mu.Lock()
	s.conns[conn] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
	}()

	r := bufio.NewReader(conn)
	pending := "" // used to temporarily store the command
	shuttingDown := false
	for {
		line, err := r.ReadString('\n')
		pending = pending + line

		
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				if shuttingDown {
					return
				}
				if pending == "" {
					return
				}
				conn.SetReadDeadline(time.Time{})
				shuttingDown = true
				continue
			}
			log.Printf("server: handleConn: reader read string: %v", err)
			return
		}
		
		trimmed := strings.TrimSuffix(pending, "\n")
		pending = ""
		p, err := protocol.Parse(trimmed)
		if err != nil {
			reply := protocol.ReplyErr(err)
			_, err = conn.Write([]byte(reply))
			if err != nil {
				log.Printf("server: write failed: %v", err)
				return
			}
			if shuttingDown {
				return
			}
			continue
		}

		if p != nil {
			reply := ""
			switch p.Op {
			case protocol.OpTypeGet:
				b, err := s.db.Get([]byte(p.Key))
				if errors.Is(err, kv.ErrNotFound) {
					reply = protocol.ReplyNotFound()
				} else if err != nil {
					reply = protocol.ReplyErr(err)
				} else {
					reply = protocol.ReplyValue(string(b))
				}
			case protocol.OpTypeSet:
				err := s.db.Put([]byte(p.Key), []byte(p.Value))
				if err != nil {
					reply = protocol.ReplyErr(err)
				} else {
					reply = protocol.ReplyOK()
				}
			case protocol.OpTypeDel:
				err := s.db.Delete([]byte(p.Key))
				if err != nil {
					reply = protocol.ReplyErr(err)
				} else {
					reply = protocol.ReplyOK()
				}
			}

			_, err = conn.Write([]byte(reply))
			if err != nil {
				log.Printf("server: write failed: %v", err)
				return
			}
			if shuttingDown {
				return
			}
		}
	}
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	err := s.l.Close()
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("server: shutdown: close listener: %w", err)
	}
	
	for conn := range s.conns{
		conn.SetReadDeadline(time.Now())
	}
	s.mu.Unlock()
	
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
		case <- done:
			return nil
		case <- ctx.Done():
			s.mu.Lock()
			for conn := range s.conns{
				conn.Close()
			}
			s.mu.Unlock()
			return ctx.Err()
	}
}
