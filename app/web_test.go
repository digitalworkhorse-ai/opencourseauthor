//go:build !js

package app

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The editor in two tabs of a browser, see testdata/tabs.js.
func TestTabsKeepEachOthersChanges(t *testing.T) {
	runWeb(t, "testdata/tabs.js")
}

// Loading the editor in a browser, and what is shown if that fails, see
// testdata/start.js.
func TestWebStart(t *testing.T) {
	runWeb(t, "testdata/start.js")
}

// runWeb builds the program for the browser and runs a script in Node.js, which
// gets the folder of web/editor, wasm_exec.js, the program and an empty archive.
func runWeb(t *testing.T, script string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node.js")
	}
	folder := t.TempDir()
	program := filepath.Join(folder, "editor.wasm")
	build := exec.Command("go", "build", "-o", program, "../web")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// Nothing here needs H5P, so an empty archive does for both.
	empty := filepath.Join(folder, "empty.zip")
	file, err := os.Create(empty)
	if err != nil {
		t.Fatal(err)
	}
	if err := zip.NewWriter(file).Close(); err != nil {
		t.Fatal(err)
	}
	file.Close()
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	glue := filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js")
	if out, err := exec.Command(node, script, "../web/editor", glue, program, empty).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
