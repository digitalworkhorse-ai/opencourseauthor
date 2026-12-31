package h5p

import (
	"encoding/json"
	"testing"
)

func TestPartMetadataHasOnlyWhatH5PAccepts(t *testing.T) {
	var exercise map[string]json.RawMessage
	json.Unmarshal([]byte(`{"title":"T","defaultLanguage":"de","license":"CC-BY","licenseVersion":"4","licenseExtras":"Ask","yearFrom":"2001","yearTo":"",
		"source":"","authorComments":null,"authors":[{"name":"Ann","role":"Boss","x":1},{}],"changes":""}`), &exercise)
	got, _ := json.Marshal(PartMetadata(exercise))
	want := `{"authors":[{"name":"Ann"}],"changes":[],"license":"U","licenseExtras":"CC-BY 4\nAsk","yearFrom":2001}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
