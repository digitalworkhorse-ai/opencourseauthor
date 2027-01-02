//go:build ignore

// Fills in the addresses for scripts/build-web.sh and makes the page of the
// editor from the one of the desktop program. With a folder as argument, it only
// fills in the addresses in that folder.
package main

import (
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	folder := "dist/web"
	if len(os.Args) > 1 {
		folder = os.Args[1]
	} else {
		editorPage()
	}
	fillIn(folder)
}

// editorPage writes dist/web/editor/index.html.
func editorPage() {
	env := os.Getenv
	raw, err := os.ReadFile("app/ui/index.html")
	check(err)
	config, _ := json.Marshal(map[string]any{"play": env("PLAY"), "site": env("SITE"), "version": env("VERSION"), "size": json.Number(env("SIZE"))})
	page := string(raw)
	replace := func(old, new string) {
		if strings.Count(page, old) != 1 {
			log.Fatalf("app/ui/index.html has changed: %q", old)
		}
		page = strings.Replace(page, old, new, 1)
	}
	replace(`<script type="module" src="/wails/runtime.js"></script>`, `<script type="application/json" id="web">`+string(config)+`</script>
<script src="/web.js"></script>`)
	// Speaking exercises and the scavenger hunt. The window of the Mac program would crash.
	replace(`allow="fullscreen; autoplay"`, `allow="fullscreen; autoplay; microphone; camera"`)
	replace("<!-- Lets the menu of the program call the page. Wails serves it. -->\n", "")
	replace("<body>\n", `<body class="web">
<div id="loading"><h1></h1><p></p><progress value="0"></progress></div>
`)
	replace(`<link rel="stylesheet" href="/style.css">`, `<meta name="robots" content="noindex">
<link rel="icon" href="/icon.svg">
<link rel="stylesheet" href="/style.css">
<link rel="stylesheet" href="/web.css">`)
	page = regexp.MustCompile(`(src|href)="/([\w-]+\.(js|css))"`).ReplaceAllString(page, `$1="/$2?`+env("VERSION")+`"`)
	check(os.WriteFile("dist/web/editor/index.html", []byte(page), 0o644))
}

// fillIn replaces the placeholders in the text files below folder.
func fillIn(folder string) {
	env := os.Getenv
	names := strings.NewReplacer("@SITE@", env("SITE"), "@EDITOR@", env("EDITOR"), "@PLAY@", env("PLAY"), "@VERSION@", env("VERSION"))
	check(filepath.WalkDir(folder, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.Contains(".html.js.css.txt.xml._headers", filepath.Ext(file)) && entry.Name() != "_headers" {
			return err
		}
		raw, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(raw), "@") {
			return err
		}
		return os.WriteFile(file, []byte(names.Replace(string(raw))), 0o644)
	}))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
