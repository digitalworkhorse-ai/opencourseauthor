//go:build js && wasm

// The editor as a web page. The whole program runs in a worker of the browser,
// see editor/worker.js, so exercises never leave the computer of the user.
package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall/js"

	"github.com/digitalworkhorse-ai/opencourseauthor/app"
)

func bytesOf(value js.Value) []byte {
	out := make([]byte, value.Length())
	js.CopyBytesToGo(out, value)
	return out
}

func main() {
	// The archives may still be on their way, see editor/worker.js.
	arrived := make(chan struct{})
	ready := js.FuncOf(func(js.Value, []js.Value) any { close(arrived); return nil })
	js.Global().Call("awaitArchives", ready)
	<-arrived
	ready.Release()

	vendor := bytesOf(js.Global().Get("vendorArchive"))
	core, err := zip.NewReader(bytes.NewReader(vendor), int64(len(vendor)))
	if err != nil {
		log.Fatal(err)
	}
	server, err := app.New(core, bytesOf(js.Global().Get("typesArchive")))
	if err != nil {
		log.Fatal(err)
	}
	server.UseSettings("/settings/settings.json")
	path, frames := server.FramesAt(js.Global().Get("playOrigin").String())

	// ask waits for an answer of the page, for example a file that was picked.
	ask := func(kind, detail string) (string, error) {
		answer := make(chan js.Value, 1)
		var done js.Func
		done = js.FuncOf(func(_ js.Value, args []js.Value) any {
			done.Release()
			answer <- args[0]
			return nil
		})
		js.Global().Call("askPage", kind, detail, done)
		value := <-answer
		if value.Type() != js.TypeString {
			return "", errors.New("the file could not be read")
		}
		return value.String(), nil
	}
	pick := func(endings string) (string, error) { return ask("pick", endings) }
	target := func(name string) (string, error) { return ask("target", name) }
	server.MayDiscard = func() bool {
		if !server.Unsaved() {
			return true
		}
		answer, _ := ask("discard", "")
		return answer != ""
	}
	server.AskFile = func() (string, error) {
		if !server.MayDiscard() {
			return "", nil
		}
		return pick(".h5p")
	}
	server.AskVideo = func() (string, error) { return pick(".mp4,.webm") }
	server.AskAsset = func(kind string) (string, error) { return pick(app.PickerEndings(app.AssetEndings(kind))) }
	server.AskMedia = func(kind string, many bool) ([]string, error) {
		files, err := ask(map[bool]string{true: "pickMany", false: "pick"}[many], app.PickerEndings(app.MediaEndings(kind)))
		return strings.FieldsFunc(files, func(r rune) bool { return r == '\n' }), err
	}
	server.AskTarget, server.AskPage = target, target
	server.AskDesign = func(name string) (string, error) {
		if name == "" {
			return pick(app.DesignEnding)
		}
		return target(name)
	}

	// handle(frame, method, address, headers, body, done) answers one request.
	js.Global().Set("handle", js.FuncOf(func(_ js.Value, args []js.Value) any {
		handler := http.Handler(server)
		if args[0].Bool() {
			handler = frames
		}
		var body []byte
		if args[4].Truthy() {
			body = bytesOf(args[4])
		}
		request, err := http.NewRequest(args[1].String(), args[2].String(), bytes.NewReader(body))
		if err != nil {
			args[5].Invoke(400, js.Global().Get("Object").New(), js.Null())
			return nil
		}
		for i := 0; i < args[3].Length(); i++ {
			request.Header.Set(args[3].Index(i).Index(0).String(), args[3].Index(i).Index(1).String())
		}
		done := args[5]
		go func() {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, request)
			headers := js.Global().Get("Object").New()
			for name := range w.Header() {
				headers.Set(name, w.Header().Get(name))
			}
			out := js.Global().Get("Uint8Array").New(w.Body.Len())
			js.CopyBytesToJS(out, w.Body.Bytes())
			done.Invoke(w.Code, headers, out)
		}()
		return nil
	}))
	js.Global().Call("started", path)
	select {}
}
