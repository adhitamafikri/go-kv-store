package kv_test

// Stage 7 — Compaction: merge segments and reclaim disk space.

import (
	"fmt"
	"testing"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func TestStage07_MergeReclaimsSpace(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 8 * 1024}

	db := kvtest.MustOpen(t, dir, opts)
	defer func() { db.Close() }()
	for round := 0; round < 50; round++ {
		for i := 0; i < 100; i++ {
			kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), fmt.Sprintf("round-%02d", round))
		}
	}
	before := kvtest.TotalDataSize(t, dir)

	if err := db.Merge(); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	after := kvtest.TotalDataSize(t, dir)
	if after*5 > before {
		t.Fatalf("expected Merge to shrink data a lot: before=%d after=%d", before, after)
	}

	// All live data still readable, in the same session.
	for i := 0; i < 100; i++ {
		kvtest.MustGet(t, db, fmt.Sprintf("k%03d", i), "round-49")
	}
}

func TestStage07_MergeDropsDeletedKeys(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 4 * 1024}

	db := kvtest.MustOpen(t, dir, opts)
	for i := 0; i < 500; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), "some-value-that-takes-space")
	}
	for i := 0; i < 500; i++ {
		if i%2 == 0 {
			if err := db.Delete([]byte(fmt.Sprintf("k%03d", i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Merge(); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	for i := 0; i < 500; i++ {
		k := fmt.Sprintf("k%03d", i)
		if i%2 == 0 {
			kvtest.MustMiss(t, db, k) // deleted keys must not resurrect after merge+restart
		} else {
			kvtest.MustGet(t, db, k, "some-value-that-takes-space")
		}
	}
}

func TestStage07_WritesAfterMerge(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 2 * 1024}

	db := kvtest.MustOpen(t, dir, opts)
	for i := 0; i < 300; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), "old")
	}
	if err := db.Merge(); err != nil {
		t.Fatal(err)
	}
	// New writes after the merge must win over merged data, also after restart.
	for i := 0; i < 300; i += 3 {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), "new")
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	for i := 0; i < 300; i++ {
		want := "old"
		if i%3 == 0 {
			want = "new"
		}
		kvtest.MustGet(t, db, fmt.Sprintf("k%03d", i), want)
	}
}

func TestStage07_MergeTwice(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 2 * 1024}

	db := kvtest.MustOpen(t, dir, opts)
	for i := 0; i < 200; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), "a")
	}
	if err := db.Merge(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("k%03d", i), "b")
	}
	if err := db.Merge(); err != nil {
		t.Fatal(err)
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	for i := 0; i < 200; i++ {
		kvtest.MustGet(t, db, fmt.Sprintf("k%03d", i), "b")
	}
}
