package h5p

import "testing"

func TestDefaults(t *testing.T) {
	const form = `[
		{"name":"empty","type":"text"},
		{"name":"label","type":"text","default":"Check"},
		{"name":"yes","type":"boolean","default":true},
		{"name":"single","type":"group","fields":[{"name":"inner","type":"list","field":{"name":"range","type":"group","fields":[{"name":"from","type":"number","min":0.1,"default":0},{"name":"to","type":"number","default":100}]}}]},
		{"name":"answers","type":"list","min":1,"defaultNum":2,"field":{"name":"answer","type":"group","fields":[{"name":"text","type":"text"},{"name":"tip","type":"text","default":"Tip"}]}},
		{"name":"lines","type":"list","min":1,"field":{"name":"line","type":"text"}},
		{"name":"parts","type":"list","field":{"name":"part","type":"library"}}
	]`
	const german = `{"semantics":[{},{"default":"Prüfen"},{"default":"wrong"},{},{"field":{"fields":[{},{"default":"Tipp"}]}}]}`
	got, err := Defaults([]byte(form), []byte(german))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"answers":[{"tip":"Tipp"},{"tip":"Tipp"}],"label":"Prüfen","lines":[""],"parts":[],"single":[{"from":0,"to":100}],"yes":true}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
