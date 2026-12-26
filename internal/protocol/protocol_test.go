package protocol

import (
	"testing"
)

type TC[InputType any, ExpectedType any] struct {
	title    string
	input    *InputType
	expected *ExpectedType
}

func TestProtocol(t *testing.T) {
	type iType struct {
		command string
	}
	type eType struct {
		parameter *Parameter
		wantErr   bool
	}

	tc := []TC[iType, eType]{
		{
			title: "Empty command returns no parameter and error",
			input: &iType{
				command: "",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   false,
			},
		},
		{
			title: "GET operation errors if no parameter is given",
			input: &iType{
				command: "GET",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "GET operation succeeds if 1 parameter is given",
			input: &iType{
				command: "GET guest:12345",
			},
			expected: &eType{
				parameter: &Parameter{
					Op:  OpTypeGet,
					Key: "guest:12345",
				},
				wantErr: false,
			},
		},
		{
			title: "GET operation errors if 1 parameter is given with leading space(s)",
			input: &iType{
				command: "GET  guest:12345",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "GET operation errors if more than 1 parameters are provided",
			input: &iType{
				command: "GET guest:12345 extra",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "SET operation errors if no parameter is given",
			input: &iType{
				command: "SET",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "SET operation errors if it's not given a value",
			input: &iType{
				command: "SET guest:12345",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "SET operation succeeds if it's given proper key and value parameters",
			input: &iType{
				command: "SET guest:12345 Gabriella",
			},
			expected: &eType{
				parameter: &Parameter{
					Op:    OpTypeSet,
					Key:   "guest:12345",
					Value: "Gabriella",
				},
				wantErr: false,
			},
		},
		{
			title: "SET operation succeeds if it's given proper key and value parameters, where the value contains multiple spaces",
			input: &iType{
				command: "SET guest:12345 Gabriella Santorini Chandra",
			},
			expected: &eType{
				parameter: &Parameter{
					Op:    OpTypeSet,
					Key:   "guest:12345",
					Value: "Gabriella Santorini Chandra",
				},
				wantErr: false,
			},
		},
		{
			title: "DEL operation errors if no parameter is given",
			input: &iType{
				command: "DEL",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "DEL operation errors if the given parameter has leading space(s)",
			input: &iType{
				command: "DEL  guest:12345",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "DEL operation errors if more than 1 parameters are provided",
			input: &iType{
				command: "DEL guest:12345 extra",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "DEL operation succeeds parameter is properly given",
			input: &iType{
				command: "DEL guest:12345",
			},
			expected: &eType{
				parameter: &Parameter{
					Op:  OpTypeDel,
					Key: "guest:12345",
				},
				wantErr: false,
			},
		},
		{
			title: "Lowercased GET command errors",
			input: &iType{
				command: "get guest:12345",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "Lowercased SET command errors",
			input: &iType{
				command: "set guest:12345 Gabriella Santorini Chandra",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "Lowercased DEL command errors",
			input: &iType{
				command: "del guest:12345",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
		{
			title: "Unknown type of operations errors immediately",
			input: &iType{
				command: "FLY AWAY",
			},
			expected: &eType{
				parameter: nil,
				wantErr:   true,
			},
		},
	}

	for _, c := range tc {
		t.Run(c.title, func(t *testing.T) {
			got, err := Parse(c.input.command)

			if (err != nil) != c.expected.wantErr {
				t.Fatalf("Parse() error - want: %v, got: %v", c.expected.wantErr, err)
			}

			want := c.expected.parameter
			switch {
			case got == nil && want == nil:
				// nothing to compare
			case got == nil || want == nil:
				t.Fatalf("Parse() return value - want: %+v, got: %+v", want, got)
			case *got != *want:
				t.Fatalf("Parse() return value - want: %+v, got: %+v", *want, *got)
			}
		})
	}
}
