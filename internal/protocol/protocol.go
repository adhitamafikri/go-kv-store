package protocol

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

var ErrOpUnknown = errors.New("protocol: unknown operation")
var ErrGetNoParam = errors.New("protocol: GET expects 1 parameter")
var ErrGetParamMalformed = errors.New("protocol: Malformed GET parameter")
var ErrSetNoParam = errors.New("protocol: SET expects 2 parameters")
var ErrSetNoKey = errors.New("protocol: SET expects non-empty key")
var ErrSetNoValue = errors.New("protocol: SET expects a value")
var ErrSetParamMalformed = errors.New("protocol: Malformed SET parameter")
var ErrDelNoParam = errors.New("protocol: DEL expects 1 parameter")
var ErrDelNoKey = errors.New("protocol: DEL expects non-empty key")
var ErrDelParamMalformed = errors.New("protocol: Malformed DEL parameter")

type OpType string

const (
	OpTypeGet OpType = "GET"
	OpTypeSet OpType = "SET"
	OpTypeDel OpType = "DEL"
)

type Parameter struct {
	Op    OpType
	Key   string
	Value string
}

func processGetParam(param *Parameter, arg string) error {
	if len(arg) == 0 {
		return ErrGetNoParam
	}

	s := strings.SplitN(arg, " ", 2)
	if len(s) == 1 && len(s[0]) > 0 {
		param.Key = strings.Trim(s[0], " ")
		return nil
	}

	return ErrGetParamMalformed
}

func processSetParam(param *Parameter, arg string) error {
	if len(arg) == 0 {
		return ErrSetNoParam
	}

	s := strings.SplitN(arg, " ", 2)
	if len(s) == 2 {
		if len(s[0]) == 0 && len(s[1]) == 0 {
			return ErrSetNoParam
		}

		if len(s[0]) == 0 {
			return ErrSetNoKey
		}

		if len(s[1]) == 0 {
			return ErrSetNoValue
		}

		param.Key = s[0]
		param.Value = s[1]

		return nil
	}

	return ErrSetParamMalformed
}

func processDelParam(param *Parameter, arg string) error {
	if len(arg) == 0 {
		return ErrDelNoParam
	}

	s := strings.SplitN(arg, " ", 2)
	if len(s) == 1 && len(s[0]) > 0 {
		param.Key = s[0]
		return nil
	}
	return ErrDelParamMalformed
}

func Parse(command string) (*Parameter, error) {
	if len(command) == 0 {
		return nil, nil
	}

	param := &Parameter{}
	splitResult := strings.SplitN(command, " ", 2)
	splitResultLen := len(splitResult)

	if len(splitResult[0]) > 0 && slices.Contains([]string{string(OpTypeGet), string(OpTypeSet), string(OpTypeDel)}, splitResult[0]) {
		param.Op = OpType(splitResult[0])
	} else {
		return nil, ErrOpUnknown
	}

	switch param.Op {
	case OpTypeGet:
		if splitResultLen == 2 {
			err := processGetParam(param, splitResult[1])
			if err != nil {
				return nil, err
			}
			break
		}
		return nil, ErrGetParamMalformed
	case OpTypeSet:
		if splitResultLen == 2 {
			err := processSetParam(param, splitResult[1])
			if err != nil {
				return nil, err
			}
			break
		}
		return nil, ErrSetParamMalformed
	case OpTypeDel:
		if splitResultLen == 2 {
			err := processDelParam(param, splitResult[1])
			if err != nil {
				return nil, err
			}
			break
		}
		return nil, ErrDelParamMalformed
	}

	return param, nil
}

func ReplyOK() string {
	return "OK\n"
}

func ReplyNotFound() string {
	return "NOT_FOUND\n"
}

func ReplyValue(v string) string {
	return fmt.Sprintf("VALUE %v\n", v)
}

func ReplyErr(e error) string {
	return fmt.Sprintf("ERR %s\n", e.Error())
}

// Protocol Design - Rev 2
// ## Parsing the result
// 1. To capture the input command, we'll use a struct with 3 fields
// -> Op, Key, Value
// -> Op is a OpType type, with the base type of string
// -> where the value can be OpTypeSet ("SET"), OpTypeGet ("GET"), OpTypeDel ("DEL")
// -> the reason of using this type is to make it easier for us to check and compare the type of operation from the given command, pretty straightforward
// 2. Key and Value are treated as []byte

// ## Splitting the line
// 1. We can use strings.SplitN() function to get each parts of the parameter -> op, key, value
// -> Hence strings.SplitN(command, " ", 3), which means we want to split the command into 3 parts by whitespace, the 3rd result will retain its full value until the last characters behind
// -> Cases:
// "GET guest:1" -> ["GET", "guest:1"] -> VALUE <v> or NOT_FOUND
// "GET  guest:1" -> ["GET", "", "guest:1"] -> ERR "GET expects 1 parameter"
// "GET K extra" -> ["GET", "K", "extra"] -> ERR "GET expects 1 parameter"
// "GET " -> ["GET", ""] -> ERR "GET expects 1 parameter"
// "SET K" -> ["SET", "K"] -> ERR "SET expects a value"
// "SET " -> ["SET", ""] -> ERR "SET expects 2 parameters"
// "SET  K V" -> ["SET", "", "K V"] -> ERR "SET expects a non-empty key"
// "DEL product:tenant001:PRD-TN1-KVF" -> ["DEL", "product:tenant001:PRD-TN1-KVF"] -> OK
// "DEL" -> ["DEL"] -> ERR "DEL expects 1 parameter"
// "DEL " -> ["DEL", ""] -> ERR "DEL expects non-empty key"
// "DEL product:tenant001:PRD-TN1-KVF pratt-pratt" -> ["DEL", "product:tenant001:PRD-TN1-KVF", "pratt-pratt"] -> ERR "DEL expects only 1 parameter"
// "DEL  product:tenant001:PRD-TN1-KVF" -> ["DEL", "", "product:tenant001:PRD-TN1-KVF"] -> ERR "DEL expects only 1 parameter"
// "" -> [""] -> <not doing anything>
// "FLY AWAY" -> ["FLY", "AWAY"] -> ERR unknown operation
// "SWIM AWAY" -> ["SWIM", "AWAY"] -> ERR unknown operation
// "get k" -> ["get", "k"] -> ERR unknown operation
