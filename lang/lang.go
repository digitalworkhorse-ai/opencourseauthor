// Package lang holds all texts of the program. To add a language, translate
// en.json and save it under its language code. Nothing else needs to change.
package lang

import (
	"cmp"
	"embed"
	"encoding/json"
	"slices"
	"strings"
)

//go:embed *.json
var files embed.FS

// Texts are all texts in one language.
type Texts struct {
	Name    string               `json:"name"` // of the language, in the language
	Page    map[string]any       `json:"page"`
	Groups  map[string]string    `json:"groups"`
	Types   map[string][2]string `json:"types"` // name and description
	Menu    map[string]string    `json:"menu"`
	Dialogs map[string]string    `json:"dialogs"`
	AI      map[string]string    `json:"ai"`
	H5P     map[string]string    `json:"h5p"` // English texts of the H5P core
}

// Language names one of the languages.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

var (
	all  = map[string]*Texts{}
	list []Language
)

func init() {
	entries, err := files.ReadDir(".")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		raw, err := files.ReadFile(entry.Name())
		if err != nil {
			panic(err)
		}
		texts := &Texts{}
		if err := json.Unmarshal(raw, texts); err != nil {
			panic(entry.Name() + ": " + err.Error())
		}
		code := strings.TrimSuffix(entry.Name(), ".json")
		all[code] = texts
		list = append(list, Language{code, texts.Name})
	}
	slices.SortFunc(list, func(a, b Language) int { return cmp.Compare(a.Name, b.Name) })
}

// All returns the languages, sorted by name.
func All() []Language { return list }

// Get returns the texts of a language, or nil.
func Get(code string) *Texts { return all[code] }

// Pick returns the first wanted language that exists, else English. A wanted
// language looks like "de" or "de-AT".
func Pick(wanted ...string) string {
	for _, code := range wanted {
		code = strings.ToLower(strings.TrimSpace(code))
		for code != "" {
			if all[code] != nil {
				return code
			}
			code = code[:max(strings.LastIndex(code, "-"), 0)]
		}
	}
	// Better the Portuguese of Brazil than English for somebody in Portugal.
	for _, code := range wanted {
		base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(code)), "-")
		for _, one := range list {
			if base != "" && strings.HasPrefix(one.Code, base+"-") {
				return one.Code
			}
		}
	}
	return "en"
}
