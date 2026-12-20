package engine

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/adhitamafikri/go-kv-store/internal/keydir"
	"github.com/adhitamafikri/go-kv-store/internal/record"
)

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
