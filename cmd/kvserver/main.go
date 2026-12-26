package main

import (
	"fmt"
	"log"
	"net"

	"github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/server"
)

func main() {
	fmt.Println("Go KV Store")
	fmt.Println("Running program...")

	opts := kv.Options{
		MaxFileSize: 64 * 1024 * 1024, // 64MB
	}

	db, err := kv.Open("./tmp/data", opts)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	ln, err := net.Listen("tcp", ":8123")
	if err != nil {
		log.Fatalf("create server: %v", err)
	}
	defer ln.Close()

	err = server.New(db).Serve(ln)
	if err != nil {
		log.Fatalf("serve: %v", err)
	}
}
