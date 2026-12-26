package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/protocol"
)

var ErrServerClosed = errors.New("server: closed")

type Server struct {
	db *kv.DB
}

func New(db *kv.DB) *Server {
	return &Server{
		db: db,
	}
}

func (s *Server) Serve(l net.Listener) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			return fmt.Errorf("server: accept: %w", err)
		}
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer conn.Close()

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := scanner.Text()

		p, err := protocol.Parse(line)
		if err != nil {
			reply := protocol.ReplyErr(err)
			_, err = conn.Write([]byte(reply))
			if err != nil {
				log.Printf("server: write failed: %v", err)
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
					fmt.Printf("server: write failed: %v", err)
				} else if b != nil {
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
				log.Printf("server: write failed: %v\n", err)
				return
			}
		}
	}

	if scanner.Err() != nil {
		log.Printf("server: new scanner: %v", scanner.Err())
	}
}

func (s *Server) Shutdown(ctx context.Context) error {
	return nil
}
