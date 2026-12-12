package kv_test

// Stage 3 — Hash index (keydir): O(1) reads with a single disk seek.

import (
	"fmt"
	"testing"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func TestStage03_ManyKeys(t *testing.T) {
	dir := kvtest.TempDir(t)
	const n = 20000

	db := kvtest.MustOpen(t, dir, kv.Options{})
	for i := 0; i < n; i++ {
		kvtest.MustPut(t, db, fmt.Sprintf("key-%06d", i), fmt.Sprintf("value-%d", i))
	}
	// Overwrite every 10th key.
	for i := 0; i < n; i += 10 {
		kvtest.MustPut(t, db, fmt.Sprintf("key-%06d", i), fmt.Sprintf("updated-%d", i))
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	for i := 0; i < n; i++ {
		want := fmt.Sprintf("value-%d", i)
		if i%10 == 0 {
			want = fmt.Sprintf("updated-%d", i)
		}
		kvtest.MustGet(t, db, fmt.Sprintf("key-%06d", i), want)
	}
}

func TestStage03_ReadsAfterWritesInSameSession(t *testing.T) {
	db := kvtest.MustOpen(t, kvtest.TempDir(t), kv.Options{})
	defer kvtest.MustClose(t, db)

	for i := 0; i < 1000; i++ {
		k := fmt.Sprintf("k%d", i)
		kvtest.MustPut(t, db, k, k+"-v")
		kvtest.MustGet(t, db, k, k+"-v") // read-your-writes, interleaved
	}
}

// Run with: go test -run XXX -bench Stage03 .
// With a full log scan (stage 2) ns/op grows with the number of keys.
// With a hash index it should stay roughly flat.
func BenchmarkStage03_Get(b *testing.B) {
	for _, n := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("keys=%d", n), func(b *testing.B) {
			db := kvtest.MustOpen(b, kvtest.TempDir(b), kv.Options{})
			defer kvtest.MustClose(b, db)
			for i := 0; i < n; i++ {
				kvtest.MustPut(b, db, fmt.Sprintf("key-%06d", i), "some-value-of-moderate-length")
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := db.Get([]byte(fmt.Sprintf("key-%06d", i%n))); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
