package kv

import (
	"context"
	"errors"
	"fmt"

	"github.com/adhitamafikri/go-kv-store/internal/engine"
)

type DB struct {
	engine *engine.Engine
}

func Open(dir string, opts Options) (*DB, error) {
	eng, err := engine.NewEngine(dir, opts.MaxFileSize)
	if err != nil {
		return nil, fmt.Errorf("kv: open: %w", err)
	}

	return &DB{engine: eng}, nil
}

func (db *DB) Get(key []byte) ([]byte, error) {
	val, err := db.engine.Get(key)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("kv: get: %w", err)
	}

	return val, nil
}

func (db *DB) Put(key, value []byte) error {
	err := db.engine.Put(key, value)
	if errors.Is(err, ErrEmptyKey) {
		return ErrEmptyKey
	}
	if err != nil {
		return fmt.Errorf("kv: put: %w", err)
	}

	return nil
}

func (db *DB) Delete(key []byte) error {
	err := db.engine.Delete(key)
	if errors.Is(err, ErrEmptyKey) {
		return ErrEmptyKey
	}
	if err != nil {
		return fmt.Errorf("kv: delete: %w", err)
	}

	return nil
}

func (db *DB) Close() error {
	err := db.engine.Close()
	if err != nil {
		return fmt.Errorf("kv: close: %w", err)
	}

	return nil
}

// Used in stage 7
func (db *DB) Merge() error {
	return db.MergeContext(context.Background())
}

// Used in stage 10
func (db *DB) MergeContext(ctx context.Context) error {
	err := db.engine.Merge(ctx)
	if err != nil {
		return fmt.Errorf("kv: merge context: %w", err)
	}
	return nil
}
