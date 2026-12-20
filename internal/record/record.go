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

type Header struct {
	RecordSize uint64
	KLen       uint32
	VLen       uint32
	KStart     uint64
	VStart     uint64
}

func ParseHeader(b []byte) (Header, error) {
	if len(b) < HeaderSize {
		return Header{}, fmt.Errorf("record: parse header: header length: %w", ErrCorrupt)
	}

	kLen := binary.BigEndian.Uint32(b[5:9])  // gets the key length
	vLen := binary.BigEndian.Uint32(b[9:13]) // gets the value length
	kStart := uint64(HeaderSize)
	vStart := kStart + uint64(kLen)
	recordSize := vStart + uint64(vLen)

	return Header{
		RecordSize: recordSize,
		KLen:       kLen,
		VLen:       vLen,
		KStart:     kStart,
		VStart:     vStart,
	}, nil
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

		header, err := ParseHeader(b)
		if err != nil {
			return nil, fmt.Errorf("record: decode: parse header: %w", err)
		}

		if header.RecordSize > uint64(len(b)) {
			return nil, fmt.Errorf("record: decode: incomplete record: got %d bytes, need %d: %w", len(b), header.RecordSize, ErrCorrupt)
		}

		checksum := crc32.ChecksumIEEE(b[4:header.RecordSize])
		if checksum == binary.BigEndian.Uint32(b[0:4]) {
			return &Record{
				Kind:  Kind(b[4]),
				Key:   b[header.KStart:header.VStart],
				Value: b[header.VStart:header.RecordSize],
			}, nil
		}

		return nil, fmt.Errorf("record: decode: checksum mismatch: stored %08x, calculated %08x: %w", binary.BigEndian.Uint32(b[0:4]), checksum, ErrCorrupt)
	}
	return nil, fmt.Errorf("record: decode: header too short: got %d bytes, need %d: %w", len(b), HeaderSize, ErrCorrupt)
}
