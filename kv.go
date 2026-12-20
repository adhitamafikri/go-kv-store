package kv

import "github.com/adhitamafikri/go-kv-store/internal/engine"

var ErrNotFound = engine.ErrNotFound
var ErrEmptyKey = engine.ErrEmptyKey

type Options struct {
	// MaxFileSize is the size at which the active data file is rotated.
	// 0 means "use a sensible default" (e.g. 64 MiB). Matters from stage 6.
	MaxFileSize int64
}
