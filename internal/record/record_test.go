package record

import (
	"bytes"
	"testing"
)

type TC[InputType any, ExpectedType any] struct {
	title    string
	input    *InputType
	expected *ExpectedType
}

func TestEncode(t *testing.T) {
	type inputType struct {
		record *Record
	}
	type expectedType struct {
		encodedBytes []byte
		err          error
	}

	tc := []TC[inputType, expectedType]{
		{
			title: "Produces correct byte-array output",
			input: &inputType{
				record: &Record{
					Kind:  KindRecord,
					Key:   []byte("guest:25"),
					Value: []byte("Santorini Mario"),
				},
			},
			expected: &expectedType{
				encodedBytes: append([]byte{0, 0, 0, 0, 8, 0, 0, 0, 15}, []byte("guest:25Santorini Mario")...),
				err:          nil,
			},
		},
		{
			title: "Can record key-value pair with empty value",
			input: &inputType{
				record: &Record{
					Kind: KindRecord,
					Key: []byte("reservation:KZY12345MX"),
					Value: []byte(""),
				},
			},
			expected: &expectedType{
				encodedBytes: append([]byte{0, 0, 0, 0, 22, 0, 0, 0, 0}, []byte("reservation:KZY12345MX")...),
				err: nil,
			},
		},
		{
			title: "Can store Tombstone type record",
			input: &inputType{
				record: &Record{
					Kind: KindTombstone,
					Key: []byte("reservation:KZY12345MX"),
					Value: []byte(""),
				},
			},
			expected: &expectedType{
				encodedBytes: append([]byte{1, 0, 0, 0, 22, 0, 0, 0, 0}, []byte("reservation:KZY12345MX")...),
				err: nil,
			},
		},
	}

	for _, c := range tc {
		t.Run(c.title, func(t *testing.T) {
			got, err := Encode(*c.input.record)

			if err != c.expected.err {
				t.Errorf("Encode() error - want: %v, got: %v", c.expected.err, err)
			}

			if !bytes.Equal(got, c.expected.encodedBytes) {
				t.Errorf("Encode() - want: %x, got: %x", c.expected.encodedBytes, got)
			}
		})
	}
}
func TestDecode(t *testing.T) {}
