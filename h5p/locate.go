package h5p

import (
	"bytes"
	"encoding/json"
	"fmt"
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
