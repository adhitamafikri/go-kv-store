package kv_test

// Stage 5 — Crash recovery: checksums and torn writes.

import (
	"fmt"
	"os"
	"testing"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func TestStage05_TornWriteAtTail(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	for i := 0; i < 100; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), fmt.Sprintf("v%03d", i))
	}
	kvtest.MustClose(t, db)

	// Simulate a crash in the middle of writing the last record.
	f := kvtest.NewestDataFile(t, dir)
	st, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(f, st.Size()-3); err != nil {
		t.Fatal(err)
	}

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	for i := 0; i < 99; i++ {
		kvtest.MustGet(t, db, fmt.Sprintf("k%03d", i), fmt.Sprintf("v%03d", i))
	}
	// The torn record must not come back as garbage.
	if v, err := db.Get([]byte("k099")); err == nil && string(v) != "v099" {
		t.Fatalf("k099 returned corrupted value %q", v)
	}
}

func TestStage05_GarbageAtTail(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "a", "1")
	kvtest.MustPut(t, db, "b", "2")
	kvtest.MustClose(t, db)

	f, err := os.OpenFile(kvtest.NewestDataFile(t, dir), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d})
	f.Close()

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "a", "1")
	kvtest.MustGet(t, db, "b", "2")
}

func TestStage05_FlippedByteDetected(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "first", "aaaaaaaaaa")
	kvtest.MustPut(t, db, "last", "zzzzzzzzzz")
	kvtest.MustClose(t, db)

	// Flip one byte inside the value of the last record.
	path := kvtest.NewestDataFile(t, dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-2] ^= 0xff
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "first", "aaaaaaaaaa")
	if v, err := db.Get([]byte("last")); err == nil {
		t.Fatalf("corrupted record should not be readable, got %q", v)
	}
}

func TestStage05_WritesAfterRecoveryAreKept(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "before", "1")
	kvtest.MustPut(t, db, "torn", "2")
	kvtest.MustClose(t, db)

	f := kvtest.NewestDataFile(t, dir)
	st, _ := os.Stat(f)
	if err := os.Truncate(f, st.Size()-2); err != nil {
		t.Fatal(err)
	}

	// Recover, then keep writing.
	db = kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "after", "3")
	kvtest.MustClose(t, db)

	// The record written after recovery must not be hidden behind the
	// corrupt bytes on the next startup.
	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "before", "1")
	kvtest.MustGet(t, db, "after", "3")
}
