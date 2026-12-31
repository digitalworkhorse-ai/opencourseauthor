package h5p

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// The choices in the H5P form for metadata, see getMetadataSemantics in the
// H5P core.
var (
	licenses        = []string{"U", "CC BY", "CC BY-SA", "CC BY-ND", "CC BY-NC", "CC BY-NC-SA", "CC BY-NC-ND", "CC0 1.0", "CC PDM", "GNU GPL", "PD", "ODC PDDL", "C"}
	licenseVersions = []string{"4.0", "3.0", "2.5", "2.0", "1.0"}
	authorRoles     = []string{"Author", "Editor", "Licensee", "Originator"}
)

// PartMetadata returns authors, license and so on of an exercise as the
// metadata of a part of another one. The title, the language and the type of
// the part are not in it. Values that H5P would not accept are left out; an
// unknown license is kept in licenseExtras.
func PartMetadata(exercise map[string]json.RawMessage) map[string]any {
	text := func(raw json.RawMessage) string {
		var value string
		json.Unmarshal(raw, &value)
		return value
	}
	// entries returns the objects of a list with their known texts.
	entries := func(raw json.RawMessage, names ...string) []any {
		var list []map[string]json.RawMessage
		json.Unmarshal(raw, &list)
		found := []any{}
		for _, one := range list {
			entry := map[string]string{}
			for _, name := range names {
				if value := text(one[name]); value != "" && (name != "role" || slices.Contains(authorRoles, value)) {
					entry[name] = value
				}
			}
			if len(entry) > 0 {
				found = append(found, entry)
			}
		}
		return found
	}
	part := map[string]any{
		"license": "U",
		"authors": entries(exercise["authors"], "name", "role"),
		"changes": entries(exercise["changes"], "date", "author", "log"),
	}
	for _, name := range []string{"a11yTitle", "source", "licenseExtras", "authorComments"} {
		if value := text(exercise[name]); value != "" {
			part[name] = value
		}
	}
	if version := text(exercise["licenseVersion"]); slices.Contains(licenseVersions, version) {
		part["licenseVersion"] = version
	}
	if license := text(exercise["license"]); slices.Contains(licenses, license) {
		part["license"] = license
	} else if license != "" {
		extras := text(exercise["licenseExtras"])
		part["licenseExtras"] = strings.TrimSpace(license + " " + text(exercise["licenseVersion"]) + "\n" + extras)
	}
	for _, name := range []string{"yearFrom", "yearTo"} {
		if year, err := strconv.Atoi(strings.Trim(string(exercise[name]), `"`)); err == nil && year >= -9999 && year <= 9999 {
			part[name] = year
		}
	}
	return part
}
