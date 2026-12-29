// OpenCourseAuthor is a desktop authoring tool for interactive learning content.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/app"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// Set by the release build, see scripts/build-mac.sh.
var (
	version   = "dev"
	updateURL = "" // address of the signed update manifest
	updateKey = "" // public key for updates, base64 without PEM lines
)

func main() {
	serve := flag.String("serve", "", "for development: serve on this local port instead of opening a window")
	flag.Parse()

	server, err := app.New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		log.Fatal(err)
	}
	defer server.Close()
	if folder, err := os.UserConfigDir(); err == nil {
		server.UseSettings(filepath.Join(folder, "OpenCourseAuthor", "settings.json"))
	}
	if err := server.ServeFrames(); err != nil {
		log.Fatal(err)
	}
	if flag.NArg() > 0 {
		if err := server.Open(flag.Arg(0)); err != nil {
			log.Fatal(err)
		}
	}
	if *serve != "" {
		server.UseAI(ai.Keychain{}, func(address string) { fmt.Println("open in the browser:", address) })
		address := net.JoinHostPort("127.0.0.1", *serve)
		fmt.Println("http://" + address)
		log.Fatal(http.ListenAndServe(address, app.LocalOnly(address, server)))
	}
	if err := window(server); err != nil {
		log.Print(err)
	}
}
