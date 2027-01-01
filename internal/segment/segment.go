package segment

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/adhitamafikri/go-kv-store/internal/record"
)

type Segment struct {
	id     uint32
	file   *os.File
	frozen bool
}

func Name(id uint32) string {
	return fmt.Sprintf("%06d.data", id)
}

func Open(dir string, id uint32, flag int) (*Segment, error) {
	fname := Name(id)
	file, err := os.OpenFile(filepath.Join(dir, fname), flag, 0o644)
	if err != nil {
		return nil, fmt.Errorf("segment: open: open file: %w", err)
	}

	return &Segment{
		id:   id,
		file: file,
	}, nil
}

func (s *Segment) Close() error {
	err := s.file.Close()
	if err != nil {
		return fmt.Errorf("segment: close: close file: %w", err)
	}

	return nil
}

func (s *Segment) ReadAt(b []byte, offset int64) (int, error) {
	byteCount, err := s.file.ReadAt(b, offset)
	if err != nil {
		return byteCount, fmt.Errorf("segment: read at: read record at offset %d: %w", offset, err)
	}

	return byteCount, nil
}

func (s *Segment) Truncate(size int64) error {
	err := s.file.Truncate(size)
	if err != nil {
		return fmt.Errorf("segment: truncate: truncate data file to %d bytes: %w", size, err)
	}

	return nil
}

func (s *Segment) Append(b []byte) (int, error) {
	if s.frozen {
		return 0, fmt.Errorf("segment: append: segment is frozen")
	}
	n, err := s.file.Write(b)
	if err != nil {
		return n, fmt.Errorf("segment: append: append record: %w", err)
	}

	return n, nil
}

func (s *Segment) Size() (int64, error) {
	stat, err := s.file.Stat()
	if err != nil {
		return 0, fmt.Errorf("segment: size: stat data file: %w", err)
	}

	return stat.Size(), nil
}

func (s *Segment) Scan(visit func(*record.Record, int64) error) (offset int64, err error) {
	b := make([]byte, record.HeaderSize)
	offset = 0
	size, err := s.Size()
	if err != nil {
		return offset, fmt.Errorf("segment: scan: get size: %w", err)
	}

	for {
		_, err := s.file.ReadAt(b, offset)
		if err == io.EOF {
			break
		}
		if err != nil {
			return offset, fmt.Errorf("segment: scan: read header at offset %d: %w", offset, err)
		}

		header, err := record.ParseHeader(b)
		if err != nil {
			return offset, fmt.Errorf("segment: scan: parse header: %w", err)
		}
		remainingBytes := size - offset

		if header.RecordSize <= uint64(remainingBytes) {
			buf := make([]byte, header.RecordSize)
			_, err = s.file.ReadAt(buf, offset)
			if err != nil {
				return offset, fmt.Errorf("segment: scan: read record at offset %d: %w", offset, err)
			}

			rec, err := record.Decode(buf)
			if errors.Is(err, record.ErrCorrupt) {
				break
			}
			if err != nil {
				return offset, fmt.Errorf("segment: scan: decode record at offset %d: %w", offset, err)
			}

			err = visit(rec, offset)
			if err != nil {
				return offset, fmt.Errorf("segment: scan: visit record at offset :%d : %w", offset, err)
			}

			offset = offset + record.HeaderSize + int64(len(rec.Key)) + int64(len(rec.Value))
		} else {
			break
		}
	}

	return offset, nil
}

func (s *Segment) Freeze() {
	s.frozen = true
}

func (s *Segment) Unfreeze() {
	s.frozen = false
}
