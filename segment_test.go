package kv_test

// Stage 6 — Segments: rotate the active file when it gets too big.

import (
	"fmt"
	"os"
	"testing"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func TestStage06_RotatesSegments(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 4 * 1024} // 4 KiB segments

	db := kvtest.MustOpen(t, dir, opts)
	for i := 0; i < 2000; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("key-%05d", i), fmt.Sprintf("value-%05d", i))
	}

	files := kvtest.DataFiles(t, dir)
	if len(files) < 5 {
		t.Fatalf("expected many segment files with MaxFileSize=4KiB, got %d", len(files))
	}
	// Reads must work across segments in the same session.
	for i := 0; i < 2000; i += 37 {
		kvtest.MustGet(t, db, fmt.Sprintf("key-%05d", i), fmt.Sprintf("value-%05d", i))
	}
	kvtest.MustClose(t, db)
}

func TestStage06_SegmentSizeRespected(t *testing.T) {
	dir := kvtest.TempDir(t)
	const max = 4 * 1024
	db := kvtest.MustOpen(t, dir, kv.Options{MaxFileSize: max})
	for i := 0; i < 2000; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("key-%05d", i), "0123456789")
	}
	kvtest.MustClose(t, db)

	for _, f := range kvtest.DataFiles(t, dir) {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		// A single record may push a file slightly past the limit, but not by much.
		if st.Size() > max+256 {
			t.Fatalf("%s is %d bytes, MaxFileSize is %d", f, st.Size(), max)
		}
	}
}

func TestStage06_OverwritesAcrossSegments(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 2 * 1024}

	db := kvtest.MustOpen(t, dir, opts)
	for round := 0; round < 5; round++ {
		for i := 0; i < 200; i++ {
			kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), fmt.Sprintf("round-%d", round))
		}
	}
	if err := db.Delete([]byte("k007")); err != nil {
		t.Fatal(err)
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	for i := 0; i < 200; i++ {
		if i == 7 {
			kvtest.MustMiss(t, db, "k007")
			continue
		}
		kvtest.MustGet(t, db, fmt.Sprintf("k%03d", i), "round-4")
	}
}

func TestStage06_DefaultSizeWhenZero(t *testing.T) {
	dir := kvtest.TempDir(t)
	db := kvtest.MustOpen(t, dir, kv.Options{}) // MaxFileSize 0 => sensible default
	for i := 0; i < 500; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%d", i), "v")
	}
	kvtest.MustClose(t, db)
	if n := len(kvtest.DataFiles(t, dir)); n != 1 {
		t.Fatalf("with default MaxFileSize a small DB should use 1 file, got %d", n)
	}
}
