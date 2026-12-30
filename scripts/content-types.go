//go:build ignore

// Downloads the content types from the H5P Hub and puts their libraries into
// one archive. Different packages contain the same library in different patch
// versions; the newest one is used. The hub only offers the latest packages, so
// a changed package stops the build until someone runs this with -update.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	folder = "third_party/h5p"
	source = "https://hub-api.h5p.org/v1/content-types/"
)

type library struct {
	version [3]int
	files   []*zip.File
}

func main() {
	log.SetFlags(0)
	update := flag.Bool("update", false, "accept changed packages and write their checksums")
	flag.Parse()
	lock := filepath.Join(folder, "content-types.lock")
	target := filepath.Join(folder, "content-types.zip")
	raw, err := os.ReadFile(lock)
	check(err)
	built, err := os.ReadFile(filepath.Join(folder, "math", "dist", ".built"))
	check(err)
	raw = append(raw, built...)
	stamp := fmt.Sprintf("%x", sha256.Sum256(raw))
	if old, err := zip.OpenReader(target); err == nil {
		same := old.Comment == stamp
		old.Close()
		if same && !*update {
			return
		}
	}

	lines := strings.Split(strings.TrimSpace(strings.TrimSuffix(string(raw), string(built))), "\n")
	packages := make([][]byte, len(lines))
	changed := make([]string, len(lines))
	var wait sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, line := range lines {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			name, sum, _ := strings.Cut(line, " ")
			packages[i] = download(name)
			if now := fmt.Sprintf("%x", sha256.Sum256(packages[i])); now != sum {
				lines[i], changed[i] = name+" "+now, name
			}
		})
	}
	wait.Wait()
	if names := strings.Fields(strings.Join(changed, " ")); len(names) > 0 {
		if !*update {
			log.Fatalf("new versions on the H5P Hub: %s\nCheck them, then run: go run scripts/content-types.go -update", strings.Join(names, ", "))
		}
		raw = []byte(strings.Join(lines, "\n") + "\n")
		check(os.WriteFile(lock, raw, 0o644))
		stamp = fmt.Sprintf("%x", sha256.Sum256(append(raw, built...)))
	}

	libraries := map[string]*library{}
	for i, data := range packages {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			log.Fatalf("%s: %v", lines[i], err)
		}
		found := map[string]*library{}
		for _, f := range z.File {
			name, rest, ok := strings.Cut(f.Name, "/")
			if !ok || name == "content" || strings.HasSuffix(f.Name, "/") {
				continue
			}
			if found[name] == nil {
				found[name] = &library{}
			}
			found[name].files = append(found[name].files, f)
			if rest == "library.json" {
				found[name].version = version(f)
			}
		}
		for name, lib := range found {
			if old := libraries[name]; old == nil || newer(lib.version, old.version) {
				libraries[name] = lib
			}
		}
	}

	names := make([]string, 0, len(libraries))
	for name := range libraries {
		names = append(names, name)
	}
	sort.Strings(names)
	tmp := target + ".tmp"
	file, err := os.Create(tmp)
	check(err)
	out := zip.NewWriter(file)
	for _, name := range names {
		for _, f := range libraries[name].files {
			if path.Clean(f.Name) != f.Name || strings.Contains(f.Name, "..") {
				log.Fatalf("unsafe file name %q", f.Name)
			}
			check(out.Copy(f))
		}
	}
	addMath(out)
	check(out.SetComment(stamp))
	check(out.Close())
	check(file.Close())
	check(os.Rename(tmp, target))
	fmt.Printf("content types: %d packages, %d libraries\n", len(lines), len(names))
}

// addMath adds the library that shows formulas. fetch-h5p.sh has built it.
func addMath(out *zip.Writer) {
	from := os.DirFS(filepath.Join(folder, "math"))
	check(fs.WalkDir(from, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), ".") ||
			name != "library.json" && name != "h5p-math-display.css" && !strings.HasPrefix(name, "dist/") {
			return err
		}
		if ending := path.Ext(name); ending == ".mjs" || ending == ".mts" {
			return nil // for programs without a browser, H5P refuses them
		}
		data, err := fs.ReadFile(from, name)
		if err != nil {
			return err
		}
		w, err := out.Create("H5P.MathDisplay-1.0/" + name)
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}))
}

func download(name string) []byte {
	client := http.Client{Timeout: 2 * time.Minute}
	response, err := client.Get(source + name)
	check(err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		log.Fatalf("%s: %s", name, response.Status)
	}
	data, err := io.ReadAll(response.Body)
	check(err)
	return data
}

func version(f *zip.File) [3]int {
	r, err := f.Open()
	check(err)
	defer r.Close()
	raw, err := io.ReadAll(r)
	check(err)
	var v struct{ MajorVersion, MinorVersion, PatchVersion json.Number }
	check(json.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), &v))
	var n [3]int
	for i, s := range []json.Number{v.MajorVersion, v.MinorVersion, v.PatchVersion} {
		x, err := s.Int64()
		check(err)
		n[i] = int(x)
	}
	return n
}

func newer(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
