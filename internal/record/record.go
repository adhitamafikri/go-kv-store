package record

import (
	"encoding/binary"
	"fmt"
)

// Why 9?
// Because the header will be 9 bytes
// -> [kind: 1 byte][key length: 4 bytes][value length: 4 bytes][key][value]
const HeaderSize = 9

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
	headerBytes[0] = byte(r.Kind)
	binary.BigEndian.PutUint32(headerBytes[1:5], uint32(len(r.Key)))
	binary.BigEndian.PutUint32(headerBytes[5:9], uint32(len(r.Value)))

	headerBytes = append(headerBytes, r.Key...)
	headerBytes = append(headerBytes, r.Value...)

	return headerBytes, nil
}

func Decode(b []byte) (*Record, error) {
	if len(b) >= HeaderSize {
		kind := Kind(b[0])
		if kind != Kind(KindRecord) && kind != Kind(KindTombstone) {
			return nil, fmt.Errorf("record: decode: unknown kind %d", kind)
		}

		kLen := binary.BigEndian.Uint32(b[1:5])
		vLen := binary.BigEndian.Uint32(b[5:9])

		keyStarts := HeaderSize

		// Widen them first to uint64 before doing the calculation to prevent uint32 overflow
		valueStarts := uint64(HeaderSize) + uint64(kLen)
		recordEnds := uint64(HeaderSize) + uint64(kLen) + uint64(vLen)

		if recordEnds > uint64(len(b)) {
			return nil, fmt.Errorf("record: decode: incomplete record: got %d bytes, need %d", len(b), recordEnds)
		}
		return &Record{
			Kind:  Kind(b[0]),
			Key:   b[keyStarts:valueStarts],
			Value: b[valueStarts:recordEnds],
		}, nil
	}
	return nil, fmt.Errorf("record: decode: header too short: got %d bytes, need %d", len(b), HeaderSize)
}
