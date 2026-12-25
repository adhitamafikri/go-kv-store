package kv_test

// Stage 8 — Concurrency: safe for many goroutines at once.
// Run with the race detector: go test -race -run Stage08 .

import (
	"fmt"
	"sync"
	"testing"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func TestStage08_ConcurrentReadersAndWriters(t *testing.T) {
	dir := kvtest.TempDir(t)
	db := kvtest.MustOpen(t, dir, kv.Options{MaxFileSize: 16 * 1024})
	defer kvtest.MustClose(t, db)

	const writers, readers, perWriter = 8, 8, 300
	var wg sync.WaitGroup
	errs := make(chan error, writers+readers)

	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				k := []byte(fmt.Sprintf("w%d-k%d", w, i))
				if err := db.Put(k, []byte(fmt.Sprintf("v%d", i))); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				// Keys may or may not exist yet; only unexpected errors matter.
				_, err := db.Get([]byte(fmt.Sprintf("w%d-k%d", r%writers, i)))
				if err != nil && err != kv.ErrNotFound {
					errs <- err
					return
				}
			}
		}(r)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	for w := 0; w < writers; w++ {
		for i := 0; i < perWriter; i++ {
			kvtest.MustGet(t, db, fmt.Sprintf("w%d-k%d", w, i), fmt.Sprintf("v%d", i))
		}
	}
}

func TestStage08_ConcurrentWritesSameKey(t *testing.T) {
	dir := kvtest.TempDir(t)
	db := kvtest.MustOpen(t, dir, kv.Options{})

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = db.Put([]byte("hot"), []byte(fmt.Sprintf("g%02d-%03d", g, i)))
			}
		}(g)
	}
	wg.Wait()

	// Whatever the in-memory view says must match what is on disk.
	inMem, err := db.Get([]byte("hot"))
	if err != nil {
		t.Fatal(err)
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "hot", string(inMem))
}

func TestStage08_MergeWhileWriting(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 4 * 1024}
	db := kvtest.MustOpen(t, dir, opts)

	for i := 0; i < 500; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), "seed")
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			_ = db.Put([]byte(fmt.Sprintf("k%03d", i)), []byte("final"))
		}
	}()
	go func() {
		defer wg.Done()
		for j := 0; j < 3; j++ {
			if err := db.Merge(); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	for i := 0; i < 500; i++ {
		kvtest.MustGet(t, db, fmt.Sprintf("k%03d", i), "final")
	}
}
