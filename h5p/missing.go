package h5p

import (
	_ "embed"
	"encoding/json"
	"path"
	"strings"
	"sync"
)

// Some content types come without the languages of this program, or some texts
// are still English there. The texts for them are here by content type, language
// and English text. The files of the content types stay as they are.
//
//go:embed missing.json
var missingFile []byte

var missing = sync.OnceValue(func() map[string]map[string]map[string]string {
	var texts map[string]map[string]map[string]string
	if err := json.Unmarshal(missingFile, &texts); err != nil {
		panic(err)
	}
	return texts
})

// withMissing adds the missing texts to a language file of the content type.
// Without such a file, raw is nil and it makes one.
func (l *Library) withMissing(name string, raw []byte) (string, bool) {
	dir, base := path.Split(name)
	texts := missing()[l.MachineName][strings.TrimSuffix(base, ".json")]
	if dir != "language/" || texts == nil {
		return string(raw), raw != nil
	}
	var fields []field
	form, _ := l.ReadText("semantics.json")
	file := map[string]any{}
	if json.Unmarshal([]byte(form), &fields) != nil || raw != nil && json.Unmarshal(raw, &file) != nil {
		return string(raw), raw != nil
	}
	var in func(fields []field, have any) []any
	in = func(fields []field, have any) []any {
		out, _ := have.([]any)
		for i, f := range fields {
			if i == len(out) {
				out = append(out, nil)
			}
			one, _ := out[i].(map[string]any)
			if one == nil {
				one = map[string]any{}
			}
			var english string
			if json.Unmarshal(f.Default, &english) == nil && texts[english] != "" {
				if own, _ := one["default"].(string); own == "" || own == english {
					one["default"] = texts[english]
				}
			}
			if len(f.Fields) > 0 {
				one["fields"] = in(f.Fields, one["fields"])
			}
			if f.Field != nil {
				one["field"] = in([]field{*f.Field}, []any{one["field"]})[0]
			}
			out[i] = one
		}
		return out
	}
	file["semantics"] = in(fields, file["semantics"])
	made, err := json.Marshal(file)
	return string(made), err == nil
}
