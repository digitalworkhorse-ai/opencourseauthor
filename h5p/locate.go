package h5p

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
)

// locate returns the byte range of the value at path.
func locate(raw []byte, path []any) (start, end int, err error) {
	start, end = 0, len(raw)
	for i, step := range path {
		s, e, ok := child(raw[start:end], step)
		if !ok {
			return 0, 0, fmt.Errorf("%v not found", path[:i+1])
		}
		start, end = start+s, start+e
	}
	return start, end, nil
}

// replace swaps the value at path and keeps every other byte.
func replace(raw []byte, path []any, value []byte) ([]byte, error) {
	if start, end, err := locate(raw, path); err == nil {
		return slices.Concat(raw[:start], value, raw[end:]), nil
	}
	// Add a missing key at the start of its object.
	last := len(path) - 1
	key, isKey := path[last].(string)
	start, end, err := locate(raw, path[:last])
	if err != nil {
		return nil, err
	}
	object := bytes.TrimLeft(raw[start:end], " \t\r\n")
	if !isKey || len(object) == 0 || object[0] != '{' {
		return nil, fmt.Errorf("%v not found", path)
	}
	at := end - len(object) + 1
	encoded, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	separator := ","
	if bytes.TrimLeft(object[1:], " \t\r\n")[0] == '}' {
		separator = ""
	}
	return slices.Concat(raw[:at], encoded, []byte(":"), value, []byte(separator), raw[at:]), nil
}

func child(raw []byte, step any) (start, end int, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	open, err := dec.Token()
	if err != nil {
		return 0, 0, false
	}
	for i := 0; dec.More(); i++ {
		match := false
		switch open {
		case json.Delim('{'):
			key, err := dec.Token()
			if err != nil {
				return 0, 0, false
			}
			match = key == step
		case json.Delim('['):
			match = i == step
		default:
			return 0, 0, false
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return 0, 0, false
		}
		if match {
			end = int(dec.InputOffset())
			return end - len(value), end, true
		}
	}
	return 0, 0, false
}

func equalJSON(a, b []byte) (bool, error) {
	x, err := decode(a)
	if err != nil {
		return false, err
	}
	y, err := decode(b)
	return err == nil && reflect.DeepEqual(x, y), err
}

func decode(raw []byte) (value any, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	err = dec.Decode(&value)
	return value, err
}
