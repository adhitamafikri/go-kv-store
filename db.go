package kv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/adhitamafikri/go-kv-store/internal/engine"
	"github.com/adhitamafikri/go-kv-store/internal/keydir"
	"github.com/adhitamafikri/go-kv-store/internal/record"
)

var ErrEmptyKey = errors.New("kv: empty key")

type DB struct {
	file     *os.File
	fileSize int64
	index    keydir.IndexType
	engine *engine.Engine
}

func Open(dir string, opts Options) (*DB, error) {
	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		return nil, fmt.Errorf("kv: open: %w", err)
	}
	dbFile, err := os.OpenFile(filepath.Join(dir, "000001.data"), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("kv: open: %w", err)
	}

	eng, err := engine.NewEngine(dir, opts.MaxFileSize)
	if err != nil {
		dbFile.Close()
		return nil, fmt.Errorf("kv: open: %w", err)
	}

	index, fileSize, err := engine.Recover(dbFile)
	if err != nil {
		dbFile.Close()
		return nil, fmt.Errorf("kv: open: %w", err)
	}

	return &DB{file: dbFile, fileSize: fileSize, index: index, engine: eng}, nil
}

func (db *DB) Get(key []byte) ([]byte, error) {
	if val, ok := db.index[string(key)]; ok {
		value := make([]byte, val.ValueSize)
		_, err := db.file.ReadAt(value, val.FileOffset)
		if err != nil {
			return nil, fmt.Errorf("kv: get: read value at offset %d: %w", val.FileOffset, err)
		}
		return value, nil
	}

	return nil, ErrNotFound
}

func (db *DB) Put(key, value []byte) error {
	kLen := uint32(len(key))
	vLen := uint32(len(value))

	if kLen == 0 {
		return ErrEmptyKey
	}

	if db.file == nil {
		return fmt.Errorf("kv: put: file handle unavailable: %w", os.ErrInvalid)
	}

	encodedBytes, err := record.Encode(record.Record{
		Kind:  record.KindRecord,
		Key:   key,
		Value: value,
	})
	if err != nil {
		return fmt.Errorf("kv: put: encode record: %w", err)
	}

	_, err = db.file.Write(encodedBytes)
	if err != nil {
		return fmt.Errorf("kv: put: append record: %w", err)
	}

	// Update the index
	db.index[string(key)] = keydir.Entry{
		FileOffset: db.fileSize + int64(record.HeaderSize) + int64(kLen),
		ValueSize:  int64(vLen),
	}

	// Update the tracked file size
	db.fileSize = db.fileSize + int64(len(encodedBytes))

	return nil
}

func (db *DB) Delete(key []byte) error {
	if len(key) == 0 {
		return ErrEmptyKey
	}

	// get the value directly from index
	if _, ok := db.index[string(key)]; ok {
		// append a Tombstone-type record to the storage file
		encodedBytes, err := record.Encode(record.Record{
			Kind: record.KindTombstone,
			Key:  key,
		})
		if err != nil {
			return fmt.Errorf("kv: delete: encode tombstone: %w", err)
		}
		_, err = db.file.Write(encodedBytes)
		if err != nil {
			return fmt.Errorf("kv: delete: append tombstone: %w", err)
		}

		// remove the value from the index
		delete(db.index, string(key))

		// Update the tracked file size
		db.fileSize = db.fileSize + int64(len(encodedBytes))

		return nil
	}

	return nil
}

func (db *DB) Close() error {
	err := db.file.Close()
	if err != nil {
		return fmt.Errorf("kv: close: %w", err)
	}
	return nil
}

// Used in stage 7
func (db *DB) Merge() error {
	return errors.New("not implemented")
}

// Used in stage 10
func (db *DB) MergeContext(ctx context.Context) error {
	return errors.New("not implemented")
}
