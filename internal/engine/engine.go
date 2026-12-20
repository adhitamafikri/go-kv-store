package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/adhitamafikri/go-kv-store/internal/keydir"
	"github.com/adhitamafikri/go-kv-store/internal/record"
)

var ErrNotFound = errors.New("engine: key not found")
var ErrEmptyKey = errors.New("engine: empty key")

const defaultMaxSegmentSize int64 = 64 * 1024 * 1024

type Engine struct {
	dbDir             string
	segments          map[uint32]*os.File
	activeSegment     uint32
	activeSegmentSize int64
	maxSegmentSize    int64
	index             keydir.IndexType
}

func createSegment(e *Engine, newSegmentId int64) (segment *os.File, err error) {
	newSegmentName := fmt.Sprintf("%06d.data", newSegmentId)
	file, err := os.OpenFile(filepath.Join(e.dbDir, newSegmentName), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("engine: createSegment: open: %w", err)
	}

	return file, nil
}

func rotateSegment(e *Engine, encodedBytes []byte) (newSeg *os.File, err error) {
	if e.activeSegmentSize+int64(len(encodedBytes)) > e.maxSegmentSize {
		newSegmentId := int64(e.activeSegment) + 1
		newSeg, err = createSegment(e, newSegmentId)
		if err != nil {
			return nil, fmt.Errorf("engine: rotateSegment: createSegment: %w", err)
		}

		e.segments[uint32(newSegmentId)] = newSeg
		e.activeSegment = uint32(newSegmentId)
		e.activeSegmentSize = 0

		return newSeg, nil
	}

	return e.segments[e.activeSegment], nil
}

func getFileSize(file *os.File) (fileSize int64, err error) {
	stat, err := file.Stat()
	if err != nil {
		return fileSize, fmt.Errorf("getFileSize: %w", err)
	}
	fileSize = stat.Size()
	return fileSize, nil
}

func closeSegments(engine *Engine) {
	for _, v := range engine.segments {
		v.Close()
	}
}

func (e *Engine) Get(key []byte) ([]byte, error) {
	if val, ok := e.index[string(key)]; ok {
		value := make([]byte, val.ValueSize)
		_, err := e.segments[val.Segment].ReadAt(value, val.FileOffset)
		if err != nil {
			return nil, fmt.Errorf("engine: get: read value at offset %d: %w", val.FileOffset, err)
		}
		return value, nil
	}

	return nil, ErrNotFound
}

func (e *Engine) Put(key, value []byte) error {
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

		_, err = seg.Write(encodedBytes)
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
	if len(key) == 0 {
		return ErrEmptyKey
	}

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

		_, err = seg.Write(encodedBytes)
		if err != nil {
			return fmt.Errorf("engine: delete: append tombstone: %w", err)
		}

		delete(e.index, string(key))
		e.activeSegmentSize = e.activeSegmentSize + int64(len(encodedBytes))

		return nil
	}

	return fmt.Errorf("engine: delete: file handle unavailable: %w", os.ErrInvalid)
}

func (e *Engine) Close() error {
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
		segments:       make(map[uint32]*os.File),
		maxSegmentSize: maxSegmentSize,
		index:          make(keydir.IndexType),
	}

	if matchesLen == 0 {
		file, err := os.OpenFile(filepath.Join(dbDir, "000001.data"), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
		if err != nil {
			return nil, fmt.Errorf("engine: new engine: open: %w", err)
		}
		eng.segments[1] = file
		eng.activeSegment = 1
		size, err := getFileSize(eng.segments[eng.activeSegment])
		if err != nil {
			closeSegments(eng)
			return nil, fmt.Errorf("engine: new engine: getFileSize: %w", err)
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
		file, err := os.OpenFile(m, flag, 0o644)
		if err != nil {
			closeSegments(eng)
			return nil, fmt.Errorf("engine: new engine: open file handler: %w", err)
		}

		eng.segments[uint32(id)] = file
		if isActive {
			eng.activeSegment = uint32(id)
			size, err := getFileSize(eng.segments[eng.activeSegment])
			if err != nil {
				closeSegments(eng)
				return nil, fmt.Errorf("engine: new engine: getFileSize: %w", err)
			}
			eng.activeSegmentSize = size
		}
	}

	engine, err := RecoverNew(eng)
	if err != nil {
		closeSegments(eng)
		return nil, fmt.Errorf("engine: new engine: recover new: %w", err)
	}

	return engine, nil
}

func Recover(file *os.File) (index keydir.IndexType, offset int64, err error) {
	offset = 0
	b := make([]byte, record.HeaderSize)
	index = make(keydir.IndexType)

	stat, err := file.Stat()
	if err != nil {
		return index, offset, fmt.Errorf("engine: recover: stat data file: %w", err)
	}
	fileSize := stat.Size()

	for {
		_, err := file.ReadAt(b, offset)
		if err == io.EOF {
			break
		}
		if err != nil {
			return index, offset, fmt.Errorf("engine: recover: read header at offset %d: %w", offset, err)
		}

		header, err := record.ParseHeader(b)
		if err != nil {
			return index, offset, fmt.Errorf("engine: recover: parse header: %w", err)
		}
		remainingBytes := fileSize - offset

		if header.RecordSize <= uint64(remainingBytes) {
			buf := make([]byte, header.RecordSize)
			_, err = file.ReadAt(buf, offset)
			if err != nil {
				return index, offset, fmt.Errorf("engine: recover: read record at offset %d: %w", offset, err)
			}

			rec, err := record.Decode(buf)
			if errors.Is(err, record.ErrCorrupt) {
				break
			}
			if err != nil {
				return index, offset, fmt.Errorf("engine: recover: decode record at offset %d: %w", offset, err)
			}

			switch rec.Kind {
			case record.KindRecord:
				index[string(rec.Key)] = keydir.Entry{
					FileOffset: offset + record.HeaderSize + int64(len(rec.Key)),
					ValueSize:  int64(len(rec.Value)),
				}
			case record.KindTombstone:
				delete(index, string(rec.Key))
			default:
				return index, offset, fmt.Errorf("engine: recover: unknown record kind %d at offset %d", rec.Kind, offset)
			}

			offset = offset + record.HeaderSize + int64(len(rec.Key)) + int64(len(rec.Value))
		} else {
			break
		}
	}

	err = file.Truncate(offset)
	if err != nil {
		return index, offset, fmt.Errorf("engine: recover: truncate data file to %d bytes: %w", offset, err)
	}

	return index, offset, nil
}

func RecoverNew(engine *Engine) (*Engine, error) {
	// collect segment ids and sort them
	var segIds []uint32
	for id, _ := range engine.segments {
		segIds = append(segIds, id)
	}
	slices.Sort(segIds)

	for _, id := range segIds {
		var offset int64 = 0
		b := make([]byte, record.HeaderSize)

		size, err := getFileSize(engine.segments[id])
		if err != nil {
			return engine, fmt.Errorf("engine: recover: getFileSize: %w", err)
		}

		for {
			_, err := engine.segments[id].ReadAt(b, offset)
			if err == io.EOF {
				break
			}
			if err != nil {
				return engine, fmt.Errorf("engine: recover: read header at offset %d: %w", offset, err)
			}

			header, err := record.ParseHeader(b)
			if err != nil {
				return engine, fmt.Errorf("engine: recover: parse header: %w", err)
			}
			remainingBytes := size - offset

			if header.RecordSize <= uint64(remainingBytes) {
				buf := make([]byte, header.RecordSize)
				_, err = engine.segments[id].ReadAt(buf, offset)
				if err != nil {
					return engine, fmt.Errorf("engine: recover: read record at offset %d: %w", offset, err)
				}

				rec, err := record.Decode(buf)
				if errors.Is(err, record.ErrCorrupt) {
					break
				}
				if err != nil {
					return engine, fmt.Errorf("engine: recover: decode record at offset %d: %w", offset, err)
				}

				switch rec.Kind {
				case record.KindRecord:
					engine.index[string(rec.Key)] = keydir.Entry{
						Segment:    id,
						FileOffset: offset + record.HeaderSize + int64(len(rec.Key)),
						ValueSize:  int64(len(rec.Value)),
					}
				case record.KindTombstone:
					delete(engine.index, string(rec.Key))
				default:
					return engine, fmt.Errorf("engine: recover: unknown record kind %d at offset %d", rec.Kind, offset)
				}

				offset = offset + record.HeaderSize + int64(len(rec.Key)) + int64(len(rec.Value))
			} else {
				break
			}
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
