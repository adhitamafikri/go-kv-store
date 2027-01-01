package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/adhitamafikri/go-kv-store/internal/keydir"
	"github.com/adhitamafikri/go-kv-store/internal/record"
	"github.com/adhitamafikri/go-kv-store/internal/segment"
)

var ErrNotFound = errors.New("engine: key not found")
var ErrEmptyKey = errors.New("engine: empty key")

const defaultMaxSegmentSize int64 = 64 * 1024 * 1024

type Engine struct {
	dbDir             string
	segments          map[uint32]*segment.Segment
	activeSegment     uint32
	activeSegmentSize int64
	maxSegmentSize    int64
	index             keydir.IndexType
	mu                sync.RWMutex
}

func rotateSegment(e *Engine, encodedBytes []byte) (newSeg *segment.Segment, err error) {
	if e.activeSegmentSize+int64(len(encodedBytes)) > e.maxSegmentSize {
		newSegmentId := int64(e.activeSegment) + 1
		newSeg, err = segment.Open(e.dbDir, uint32(newSegmentId), os.O_RDWR|os.O_CREATE|os.O_APPEND)
		if err != nil {
			return nil, fmt.Errorf("engine: rotateSegment: segment open: %w", err)
		}

		e.segments[uint32(newSegmentId)] = newSeg
		e.activeSegment = uint32(newSegmentId)
		e.activeSegmentSize = 0

		return newSeg, nil
	}

	return e.segments[e.activeSegment], nil
}

func closeSegments(engine *Engine) {
	for _, v := range engine.segments {
		v.Close()
	}
}

func unfreezeSegments(engine *Engine) {
	for _, v := range engine.segments {
		v.Unfreeze()
	}
}

func removeDanglingSegments(engine *Engine, segments map[uint32]*segment.Segment) {
	for segId, seg := range segments{
		seg.Close()
		fName := segment.Name(segId)
		os.Remove(filepath.Join(engine.dbDir, fName))
	}
}

// getValue reads the value for key. The caller must hold e.mu.
func (e *Engine) getValue(key []byte) ([]byte, error) {
	if val, ok := e.index[string(key)]; ok {
		value := make([]byte, val.ValueSize)
		_, err := e.segments[val.Segment].ReadAt(value, val.FileOffset)
		if err != nil {
			return nil, fmt.Errorf("read value at offset %d: %w", val.FileOffset, err)
		}
		return value, nil
	}

	return nil, ErrNotFound
}

func (e *Engine) Get(key []byte) ([]byte, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	value, err := e.getValue(key)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("engine: get: %w", err)
	}

	return value, nil
}

func (e *Engine) Put(key, value []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	kLen := uint32(len(key))
	vLen := uint32(len(value))

	if kLen == 0 {
		return ErrEmptyKey
	}

	if seg, ok := e.segments[e.activeSegment]; ok {
		encodedBytes, err := record.Encode(record.Record{
			Kind:  record.KindRecord,
			Key:   key,
			Value: value,
		})
		if err != nil {
			return fmt.Errorf("engine: put: encode record: %w", err)
		}

		if e.activeSegmentSize > 0 {
			newSeg, err := rotateSegment(e, encodedBytes)
			if err != nil {
				return fmt.Errorf("engine: put: rotateSegment: %w", err)
			}
			seg = newSeg
		}

		_, err = seg.Append(encodedBytes)
		if err != nil {
			return fmt.Errorf("engine: put: append record: %w", err)
		}

		// Update the index
		e.index[string(key)] = keydir.Entry{
			Segment:    e.activeSegment,
			FileOffset: e.activeSegmentSize + int64(record.HeaderSize) + int64(kLen),
			ValueSize:  int64(vLen),
		}

		// Update the tracked file size
		e.activeSegmentSize = e.activeSegmentSize + int64(len(encodedBytes))
	} else {
		return fmt.Errorf("engine: put: file handle unavailable: %w", os.ErrInvalid)
	}

	return nil
}

func (e *Engine) Delete(key []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if len(key) == 0 {
		return ErrEmptyKey
	}

	if _, ok := e.index[string(key)]; ok {
		if seg, ok := e.segments[e.activeSegment]; ok {
			encodedBytes, err := record.Encode(record.Record{
				Kind: record.KindTombstone,
				Key:  key,
			})
			if err != nil {
				return fmt.Errorf("engine: delete: encode tombstone: %w", err)
			}

			if e.activeSegmentSize > 0 {
				newSeg, err := rotateSegment(e, encodedBytes)
				if err != nil {
					return fmt.Errorf("engine: delete: rotateSegment: %w", err)
				}
				seg = newSeg
			}

			_, err = seg.Append(encodedBytes)
			if err != nil {
				return fmt.Errorf("engine: delete: append tombstone: %w", err)
			}

			delete(e.index, string(key))
			e.activeSegmentSize = e.activeSegmentSize + int64(len(encodedBytes))

			return nil
		}

		return fmt.Errorf("engine: delete: file handle unavailable: %w", os.ErrInvalid)
	}

	return nil
}

func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	var errSeq error
	for _, seg := range e.segments {
		err := seg.Close()
		if err != nil {
			errSeq = errors.Join(errSeq, err)
		}
	}
	return errSeq
}

func NewEngine(dbDir string, maxSegmentSize int64) (*Engine, error) {
	if maxSegmentSize == 0 {
		maxSegmentSize = defaultMaxSegmentSize
	}

	err := os.MkdirAll(dbDir, 0o755)
	if err != nil {
		return nil, fmt.Errorf("engine: new engine: mkdirall: %w", err)
	}

	matches, err := filepath.Glob(filepath.Join(dbDir, "*.data"))
	if err != nil {
		return nil, fmt.Errorf("engine: new engine: filepath glob: %w", err)
	}
	matchesLen := len(matches)

	eng := &Engine{
		dbDir:          dbDir,
		segments:       make(map[uint32]*segment.Segment),
		maxSegmentSize: maxSegmentSize,
		index:          make(keydir.IndexType),
	}

	if matchesLen == 0 {
		seg, err := segment.Open(dbDir, 1, os.O_RDWR|os.O_CREATE|os.O_APPEND)
		if err != nil {
			return nil, fmt.Errorf("engine: new engine: open: %w", err)
		}
		eng.segments[1] = seg
		eng.activeSegment = 1
		size, err := seg.Size()
		if err != nil {
			seg.Close()
			return nil, fmt.Errorf("engine: new engine: get segment size: %w", err)
		}
		eng.activeSegmentSize = size

		return eng, nil
	}

	for i, m := range matches {
		id, err := strconv.ParseUint(strings.TrimSuffix(filepath.Base(m), ".data"), 10, 32)
		if err != nil {
			closeSegments(eng)
			return nil, fmt.Errorf("engine: new engine: parse uint from glob match: %w", err)
		}

		var flag int
		isActive := i == matchesLen-1
		if isActive {
			flag = os.O_RDWR | os.O_APPEND
		} else {
			flag = os.O_RDONLY
		}
		seg, err := segment.Open(dbDir, uint32(id), flag)
		if err != nil {
			closeSegments(eng)
			return nil, fmt.Errorf("engine: new engine: open file handler: %w", err)
		}

		eng.segments[uint32(id)] = seg
		if isActive {
			eng.activeSegment = uint32(id)
			size, err := seg.Size()
			if err != nil {
				closeSegments(eng)
				return nil, fmt.Errorf("engine: new engine: getFileSize: %w", err)
			}
			eng.activeSegmentSize = size
		}
	}

	engine, err := Recover(eng)
	if err != nil {
		closeSegments(eng)
		return nil, fmt.Errorf("engine: new engine: recover new: %w", err)
	}

	return engine, nil
}

func Recover(engine *Engine) (*Engine, error) {
	var segIds []uint32
	for id, _ := range engine.segments {
		segIds = append(segIds, id)
	}
	slices.Sort(segIds)

	for _, id := range segIds {
		seg := engine.segments[id]
		offset, err := seg.Scan(func(r *record.Record, offset int64) error {
			switch r.Kind {
			case record.KindRecord:
				engine.index[string(r.Key)] = keydir.Entry{
					Segment:    id,
					FileOffset: offset + record.HeaderSize + int64(len(r.Key)),
					ValueSize:  int64(len(r.Value)),
				}
			case record.KindTombstone:
				delete(engine.index, string(r.Key))
			default:
				return fmt.Errorf("engine: recover: unknown record kind %d at offset %d", r.Kind, offset)
			}

			return nil
		})
		if err != nil {
			return engine, fmt.Errorf("engine: recover: seg scan: %w", err)
		}

		if id == engine.activeSegment {
			err = engine.segments[id].Truncate(offset)
			if err != nil {
				return engine, fmt.Errorf("engine: recover: truncate data file to %d bytes: %w", offset, err)
			}
			engine.activeSegmentSize = offset
		}
	}

	return engine, nil
}

func (e *Engine) Merge(ctx context.Context) error {
	if ctx.Err() != nil {
		return fmt.Errorf("engine: merge: ctx err: %w", ctx.Err())
	}
	
	e.mu.Lock()
	defer e.mu.Unlock()

	for _, seg := range e.segments {
		seg.Freeze()
	}

	newSegId := e.activeSegment + 1
	var tempSeg *segment.Segment
	newIndex := make(keydir.IndexType)
	newSegments := make(map[uint32]*segment.Segment)

	tempSeg, err := segment.Open(e.dbDir, newSegId, os.O_CREATE|os.O_RDWR|os.O_APPEND)
	if err != nil {
		unfreezeSegments(e)
		return fmt.Errorf("engine: merge: open new temp seg: %w", err)
	}
	newSegments[newSegId] = tempSeg

	for key, entry := range e.index {
		if ctx.Err() != nil {
			unfreezeSegments(e)
			removeDanglingSegments(e, newSegments)
			return fmt.Errorf("engine: merge: ctx err: %w", ctx.Err())
		}

		size, err := tempSeg.Size()
		if err != nil {
			unfreezeSegments(e)
			removeDanglingSegments(e, newSegments)
			return fmt.Errorf("engine: merge: check temp seg size: %w", err)
		}

		val, err := e.getValue([]byte(key))
		if err != nil {
			unfreezeSegments(e)
			removeDanglingSegments(e, newSegments)
			return fmt.Errorf("engine: merge: get value from index key: %s: %w", key, err)
		}

		encodedBytes, err := record.Encode(record.Record{
			Kind:  record.KindRecord,
			Key:   []byte(key),
			Value: []byte(val),
		})
		if err != nil {
			unfreezeSegments(e)
			removeDanglingSegments(e, newSegments)
			return fmt.Errorf("engine: merge: encoding new record: %v: %w", encodedBytes, err)
		}

		if size+int64(len(encodedBytes)) <= e.maxSegmentSize {
			_, err := tempSeg.Append(encodedBytes)
			if err != nil {
				unfreezeSegments(e)
				removeDanglingSegments(e, newSegments)
				return fmt.Errorf("engine: merge: append to temp seg: %w", err)
			}

			newIndex[key] = keydir.Entry{
				Segment:    newSegId,
				FileOffset: size + int64(record.HeaderSize) + int64(len(key)),
				ValueSize:  entry.ValueSize,
			}
		} else {
			newSegId = newSegId + 1
			tempSeg, err = segment.Open(e.dbDir, newSegId, os.O_CREATE|os.O_RDWR|os.O_APPEND)
			if err != nil {
				unfreezeSegments(e)
				removeDanglingSegments(e, newSegments)
				return fmt.Errorf("engine: merge: open new temp seg: %w", err)
			}
			newSegments[newSegId] = tempSeg

			size, err = tempSeg.Size()
			if err != nil {
				unfreezeSegments(e)
				removeDanglingSegments(e, newSegments)
				return fmt.Errorf("engine: merge: check temp seg size: %w", err)
			}

			_, err = tempSeg.Append(encodedBytes)
			if err != nil {
				unfreezeSegments(e)
				removeDanglingSegments(e, newSegments)
				return fmt.Errorf("engine: merge: append to temp seg: %w", err)
			}

			newIndex[key] = keydir.Entry{
				Segment:    newSegId,
				FileOffset: size + int64(record.HeaderSize) + int64(len(key)),
				ValueSize:  entry.ValueSize,
			}
		}
	}

	newSegId = newSegId + 1
	tempSeg, err = segment.Open(e.dbDir, newSegId, os.O_CREATE|os.O_RDWR|os.O_APPEND)
	if err != nil {
		unfreezeSegments(e)
		removeDanglingSegments(e, newSegments)
		return fmt.Errorf("engine: merge: open new temp seg for next writes: %w", err)
	}
	newSegments[newSegId] = tempSeg

	var cleanupErr error
	// switch
	segsToCleanup := e.segments
	e.segments = newSegments
	e.activeSegment = newSegId
	e.activeSegmentSize = 0
	e.index = newIndex

	// cleanup
	for segId, seg := range segsToCleanup {
		cleanupErr = errors.Join(cleanupErr, seg.Close())
		fName := segment.Name(segId)
		cleanupErr = errors.Join(cleanupErr, os.Remove(filepath.Join(e.dbDir, fName)))
	}
	if cleanupErr != nil {
		return fmt.Errorf("engine: merge: old segment cleanup: %w", cleanupErr)
	}

	return nil
}
