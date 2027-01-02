// OpenCourseAuthor is a desktop authoring tool for interactive learning content.
package main

import (
	"context"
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
	protocol := flag.Bool("protocol", false, "write down what happens, see Help in the settings")
	mcp := flag.Bool("mcp", false, "answer an assistant on the standard input, see app/mcp.go")
	serve := flag.String("serve", "", "for development: serve on this local port instead of opening a window")
	flag.Parse()

	server, err := app.New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		log.Fatal(err)
	}
	defer server.Close()
	server.Version = version
	config, noConfig := os.UserConfigDir()
	settings := filepath.Join(config, "OpenCourseAuthor", "settings.json")
	if *mcp {
		if noConfig == nil {
			server.SettingsFile = settings // only read, for new exercises
		}
		home, err := os.UserHomeDir()
		if err == nil {
			err = server.ServeTools(context.Background(), os.Stdin, os.Stdout, filepath.Join(home, "Documents", "OpenCourseAuthor"))
		}
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if noConfig == nil {
		server.Recent = true
		server.UseSettings(settings)
	}
	if *protocol {
		if err := server.SetProtocol(true); err != nil {
			log.Print(err)
		}
	}
	if err := server.ServeFrames(); err != nil {
		log.Fatal(err)
	}
	var start *app.Start
	if flag.NArg() > 0 {
		start = server.OpenAtStart(flag.Arg(0))
		if start.Err != nil && *serve != "" {
			log.Fatal(start.Err)
		}
	}
	if *serve != "" {
		server.UseAI(ai.Keychain{}, func(address string) { fmt.Println("open in the browser:", address) })
		server.WatchFolder(context.Background())
		address := net.JoinHostPort("127.0.0.1", *serve)
		fmt.Println("http://" + address)
		log.Fatal(http.ListenAndServe(address, app.LocalOnly(address, server)))
	}
	if err := window(server, start); err != nil {
		log.Print(err)
	}
}
