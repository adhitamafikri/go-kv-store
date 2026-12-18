package kv_test

// Stage 4 — Tombstones: deletes that survive a restart.

import (
	"testing"

	kv "github.com/adhitamafikri/go-kv-store"
	"github.com/adhitamafikri/go-kv-store/internal/kvtest"
)

func TestStage04_DeleteSurvivesRestart(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "keep", "1")
	kvtest.MustPut(t, db, "drop", "2")
	if err := db.Delete([]byte("drop")); err != nil {
		t.Fatal(err)
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "keep", "1")
	kvtest.MustMiss(t, db, "drop")
}

func TestStage04_PutAfterDelete(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "k", "v1")
	if err := db.Delete([]byte("k")); err != nil {
		t.Fatal(err)
	}
	kvtest.MustPut(t, db, "k", "v2")
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "k", "v2")
}

func TestStage04_DeleteInLaterSession(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "k", "v")
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	if err := db.Delete([]byte("k")); err != nil {
		t.Fatal(err)
	}
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustMiss(t, db, "k")
}

func TestStage04_EmptyValueIsNotATombstone(t *testing.T) {
	dir := kvtest.TempDir(t)

	db := kvtest.MustOpen(t, dir, kv.Options{})
	kvtest.MustPut(t, db, "k", "") // an empty value is a real value
	kvtest.MustClose(t, db)

	db = kvtest.MustOpen(t, dir, kv.Options{})
	defer kvtest.MustClose(t, db)
	kvtest.MustGet(t, db, "k", "")
}
