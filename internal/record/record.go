package record

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
)

// Why 13?
// Because the header will be 13 bytes
// Record byte sequence signature: [crc32: 4 bytes][kind: 1 byte][key length: 4 bytes][value length: 4 bytes][key][value]
// Record header: [crc32: 4 bytes][kind: 1 byte][key length: 4 bytes][value length: 4 bytes]
const HeaderSize = 13

// ErrCorrupt indicates an invalid or incomplete encoded record.
var ErrCorrupt = errors.New("record: corrupt record")

type Kind byte

const (
	KindRecord Kind = iota
	KindTombstone
)

type Record struct {
	Kind  Kind
	Key   []byte
	Value []byte
}

func Encode(r Record) ([]byte, error) {
	headerBytes := make([]byte, HeaderSize)

	headerBytes[4] = byte(r.Kind)
	binary.BigEndian.PutUint32(headerBytes[5:9], uint32(len(r.Key)))
	binary.BigEndian.PutUint32(headerBytes[9:13], uint32(len(r.Value)))

	headerBytes = append(headerBytes, r.Key...)
	headerBytes = append(headerBytes, r.Value...)

	checksum := crc32.ChecksumIEEE(headerBytes[4:])
	binary.BigEndian.PutUint32(headerBytes[0:4], checksum)

	return headerBytes, nil
}

func Decode(b []byte) (*Record, error) {
	if len(b) >= HeaderSize {
		kind := Kind(b[4])
		if kind != Kind(KindRecord) && kind != Kind(KindTombstone) {
			return nil, fmt.Errorf("record: decode: unknown kind %d: %w", kind, ErrCorrupt)
		}

		kLen := binary.BigEndian.Uint32(b[5:9])
		vLen := binary.BigEndian.Uint32(b[9:13])

		keyStarts := HeaderSize

		// Widen them first to uint64 before doing the calculation to prevent uint32 overflow
		valueStarts := uint64(HeaderSize) + uint64(kLen)
		recordEnds := uint64(HeaderSize) + uint64(kLen) + uint64(vLen)

		if recordEnds > uint64(len(b)) {
			return nil, fmt.Errorf("record: decode: incomplete record: got %d bytes, need %d: %w", len(b), recordEnds, ErrCorrupt)
		}

		checksum := crc32.ChecksumIEEE(b[4:recordEnds])
		if checksum == binary.BigEndian.Uint32(b[0:4]) {
			return &Record{
				Kind:  Kind(b[4]),
				Key:   b[keyStarts:valueStarts],
				Value: b[valueStarts:recordEnds],
			}, nil
		}

		return nil, fmt.Errorf("record: decode: checksum mismatch: stored %08x, calculated %08x: %w", binary.BigEndian.Uint32(b[0:4]), checksum, ErrCorrupt)
	}
	return nil, fmt.Errorf("record: decode: header too short: got %d bytes, need %d: %w", len(b), HeaderSize, ErrCorrupt)
}
