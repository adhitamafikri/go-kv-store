package keydir

type Entry struct {
	Segment    uint32
	FileOffset int64 // points to the record's value
	ValueSize  int64
}

type IndexType = map[string]Entry
