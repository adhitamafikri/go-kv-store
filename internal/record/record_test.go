package record

import (
	"bytes"
	"errors"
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
		wantErr      bool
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
				// CRC fixtures are calculated independently with scripts/record_fixture.py.
				encodedBytes: append(
					[]byte{0x63, 0xc3, 0xce, 0xec, 0, 0, 0, 0, 8, 0, 0, 0, 15},
					[]byte("guest:25Santorini Mario")...),
				wantErr: false,
			},
		},
		{
			title: "Can record key-value pair with empty value",
			input: &inputType{
				record: &Record{
					Kind:  KindRecord,
					Key:   []byte("reservation:KZY12345MX"),
					Value: []byte(""),
				},
			},
			expected: &expectedType{
				encodedBytes: append([]byte{0x96, 0x48, 0xc5, 0x3d, 0, 0, 0, 0, 22, 0, 0, 0, 0}, []byte("reservation:KZY12345MX")...),
				wantErr:      false,
			},
		},
		{
			title: "Can store Tombstone type record",
			input: &inputType{
				record: &Record{
					Kind:  KindTombstone,
					Key:   []byte("reservation:KZY12345MX"),
					Value: []byte(""),
				},
			},
			expected: &expectedType{
				encodedBytes: append([]byte{0x98, 0xaf, 0x2d, 0xec, 1, 0, 0, 0, 22, 0, 0, 0, 0}, []byte("reservation:KZY12345MX")...),
				wantErr:      false,
			},
		},
	}

	for _, c := range tc {
		t.Run(c.title, func(t *testing.T) {
			got, err := Encode(*c.input.record)

			if (err != nil) != c.expected.wantErr {
				t.Fatalf("Encode() error - want: %v, got: %v", c.expected.wantErr, err)
			}

			if c.expected.wantErr {
				return
			}

			if got == nil {
				t.Fatalf("Encode() error - want: %v, got: %v", c.expected.encodedBytes, got)
			}

			if !bytes.Equal(got, c.expected.encodedBytes) {
				t.Errorf("Encode() - want: %x, got: %x", c.expected.encodedBytes, got)
			}
		})
	}
}

func TestDecode(t *testing.T) {
	type inputType struct {
		encodedBytes []byte
	}
	type expectedType struct {
		record  *Record
		wantErr bool
	}

	tc := []TC[inputType, expectedType]{
		{
			title: "Produces the correct Record record-type from the supplied encoded byte-array",
			input: &inputType{
				encodedBytes: append([]byte{0x3d, 0x17, 0xd3, 0xe9, 0, 0, 0, 0, 22, 0, 0, 0, 9}, []byte("reservation:KZY12345MXCOMPLETED")...),
			},
			expected: &expectedType{
				record: &Record{
					Kind:  KindRecord,
					Key:   []byte("reservation:KZY12345MX"),
					Value: []byte("COMPLETED"),
				},
				wantErr: false,
			},
		},
		{
			title: "Produces the correct Record record-type with empty value from the supplied encoded byte-array",
			input: &inputType{
				encodedBytes: append([]byte{0x96, 0x48, 0xc5, 0x3d, 0, 0, 0, 0, 22, 0, 0, 0, 0}, []byte("reservation:KZY12345MX")...),
			},
			expected: &expectedType{
				record: &Record{
					Kind:  KindRecord,
					Key:   []byte("reservation:KZY12345MX"),
					Value: []byte(""),
				},
				wantErr: false,
			},
		},
		{
			title: "Produces the correct Tombstone record-type from the supplied encoded byte-array",
			input: &inputType{
				encodedBytes: append([]byte{0xed, 0xd6, 0x0b, 0x5d, 1, 0, 0, 0, 39, 0, 0, 0, 0}, []byte("reservation:TENANT_KZSTY:RSV123456KZSTY")...),
			},
			expected: &expectedType{
				record: &Record{
					Kind:  KindTombstone,
					Key:   []byte("reservation:TENANT_KZSTY:RSV123456KZSTY"),
					Value: []byte(""),
				},
				wantErr: false,
			},
		},
		{
			title: "Errors when the supplied encodedBytes parameter is malformed",
			input: &inputType{
				encodedBytes: []byte{0},
			},
			expected: &expectedType{
				record: &Record{
					Kind:  KindRecord,
					Key:   nil,
					Value: nil,
				},
				wantErr: true,
			},
		},
		{
			title: "Returns error if the record has unknown Kind",
			input: &inputType{
				// Complete record: only kind 3 is invalid.
				encodedBytes: append(
					[]byte{0x31, 0x1b, 0xca, 0x52, 3, 0, 0, 0, 16, 0, 0, 0, 63},
					[]byte("product:prd12345{id: '12345', sku: 'SKU-1230', name: 'Product 1', seller_id: 2}")...,
				),
			},
			expected: &expectedType{
				record: &Record{
					Kind:  3,
					Key:   []byte("product:prd12345"),
					Value: []byte("{id: '12345', sku: 'SKU-1230', name: 'Product 1', seller_id: 2}"),
				},
				wantErr: true,
			},
		},
		{
			title: "Returns error if the record has truncated value",
			input: &inputType{
				// Valid kind and complete key; declares 63 value bytes, supplies fewer.
				encodedBytes: append(
					[]byte{0xc9, 0x54, 0x12, 0x79, 0, 0, 0, 0, 16, 0, 0, 0, 63},
					[]byte("product:prd12345{id: '12345'")...,
				),
			},
			expected: &expectedType{
				record: &Record{
					Kind:  KindRecord,
					Key:   []byte("product:prd12345"),
					Value: []byte("{id: '12345', sku: 'SKU-1230', name: 'Product 1', seller_id: 2}"),
				},
				wantErr: true,
			},
		},
		{
			title: "Returns error if the checksum mismatches",
			input: &inputType{
				// Keep the valid header and stored CRC; change only the final value byte.
				encodedBytes: append(
					[]byte{0x3d, 0x17, 0xd3, 0xe9, 0, 0, 0, 0, 22, 0, 0, 0, 9},
					[]byte("reservation:KZY12345MXCOMPLETEE")...,
				),
			},
			expected: &expectedType{wantErr: true},
		},
	}

	for _, c := range tc {
		t.Run(c.title, func(t *testing.T) {
			got, err := Decode(c.input.encodedBytes)

			if (err != nil) != c.expected.wantErr {
				t.Fatalf("Decode() error - want: %v, got: %v", c.expected.wantErr, err)
			}

			if c.expected.wantErr {
				if !errors.Is(err, ErrCorrupt) {
					t.Fatalf("Decode() error = %v; want ErrCorrupt", err)
				}
				return
			}

			if got == nil {
				t.Fatalf("Decode() error - want: %v, got: %v", c.expected.record, got)
			}

			if got.Kind != c.expected.record.Kind {
				t.Errorf("Decode() Kind - want: %v, got: %v", c.expected.record.Kind, got.Kind)
			}

			if !bytes.Equal(got.Key, c.expected.record.Key) {
				t.Errorf("Decode() Key - want: %v, got: %v", c.expected.record.Key, got.Key)
			}

			if !bytes.Equal(got.Value, c.expected.record.Value) {
				t.Errorf("Decode() Value - want: %v, got: %v", c.expected.record.Value, got.Value)
			}
		})
	}
}
