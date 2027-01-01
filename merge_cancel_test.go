package kv_test

// Stage 10a — Context: cancellable compaction.
//
// New API: func (db *DB) MergeContext(ctx context.Context) error
// Merge() must behave like MergeContext(context.Background()).

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func seedForMerge(t *testing.T, db *kv.DB, keys int) {
	t.Helper()
	for round := 0; round < 5; round++ {
		for i := 0; i < keys; i++ {
			kvtest.MustPut(t, db, fmt.Sprintf("k%04d", i), fmt.Sprintf("r%d", round))
		}
	}
	for i := 0; i < keys; i += 10 {
		if err := db.Delete([]byte(fmt.Sprintf("k%04d", i))); err != nil {
			t.Fatal(err)
		}
	}
}

func checkSeeded(t *testing.T, db *kv.DB, keys int) {
	t.Helper()
	for i := 0; i < keys; i++ {
		k := fmt.Sprintf("k%04d", i)
		if i%10 == 0 {
			kvtest.MustMiss(t, db, k)
		} else {
			kvtest.MustGet(t, db, k, "r4")
		}
	}
}

func TestStage10_MergeAlreadyCancelled(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 4 * 1024}
	db := kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	seedForMerge(t, db, 300)
	before := fmt.Sprint(kvtest.DataFiles(t, dir))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := db.MergeContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("MergeContext with a cancelled ctx: want an error wrapping context.Canceled, got %v", err)
	}
	if after := fmt.Sprint(kvtest.DataFiles(t, dir)); after != before {
		t.Fatalf("an already-cancelled merge must not touch the data files\nbefore: %s\nafter:  %s", before, after)
	}
	checkSeeded(t, db, 300)
}

func TestStage10_MergeExpiredDeadline(t *testing.T) {
	db := kvtest.MustOpen(t, kvtest.TempDir(t), kv.Options{MaxFileSize: 4 * 1024})
	defer kvtest.MustClose(t, db)
	seedForMerge(t, db, 100)

	ctx, cancel := context.WithTimeout(context.Background(), -time.Second)
	defer cancel()
	if err := db.MergeContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want an error wrapping context.DeadlineExceeded, got %v", err)
	}
	checkSeeded(t, db, 100)
}

func TestStage10_MergeCancelledHalfway(t *testing.T) {
	dir := kvtest.TempDir(t)
	opts := kv.Options{MaxFileSize: 4 * 1024}
	const keys = 1000

	db := kvtest.MustOpen(t, dir, opts)
	seedForMerge(t, db, keys)

	// kvtest.CountdownContext cancels on the 20th check of Done/Err. With ~900 live keys, a merge that checks
	// ctx at least once per 40 records is guaranteed to be stopped mid-way.
	err := db.MergeContext(kvtest.CountdownContext(20))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("merge should notice cancellation part-way through (check ctx inside the copy loop); got %v", err)
	}

	// Nothing lost or resurrected, in this session...
	checkSeeded(t, db, keys)
	// ...the DB keeps working...
	kvtest.MustPut(t, db, "after-cancel", "yes")
	kvtest.MustClose(t, db)

	// ...and after a restart.
	db = kvtest.MustOpen(t, dir, opts)
	defer kvtest.MustClose(t, db)
	checkSeeded(t, db, keys)
	kvtest.MustGet(t, db, "after-cancel", "yes")

	// A full merge afterwards still works and reclaims space.
	before := kvtest.TotalDataSize(t, dir)
	if err := db.MergeContext(context.Background()); err != nil {
		t.Fatalf("merge after a cancelled merge: %v", err)
	}
	if after := kvtest.TotalDataSize(t, dir); after*2 > before {
		t.Fatalf("expected the follow-up merge to reclaim space: before=%d after=%d", before, after)
	}
	checkSeeded(t, db, keys)
}
