package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
)

// protocol writes down what happens, to find errors. It is off until the user
// turns it on, and stays on this computer. Keys are never in it.
type protocol struct {
	mu   sync.Mutex
	file *os.File
}

const (
	protocolFiles = 10
	protocolBody  = 256 << 10
)

// ProtocolFolder is empty if there is no place for it.
func (s *Server) ProtocolFolder() string {
	if s.SettingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.SettingsFile), "protocol")
}

// ProtocolOn reports whether the protocol is written.
func (s *Server) ProtocolOn() bool {
	s.protocol.mu.Lock()
	defer s.protocol.mu.Unlock()
	return s.protocol.file != nil
}

// SetProtocol turns the protocol on or off and remembers it.
func (s *Server) SetProtocol(on bool) error {
	err := s.openProtocol(on)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveSettings(func(all *settings) error {
		all.Protocol = on
		return nil
	})
}

func (s *Server) openProtocol(on bool) error {
	p := &s.protocol
	p.mu.Lock()
	defer p.mu.Unlock()
	if on == (p.file != nil) {
		return nil
	}
	if !on {
		err := p.file.Close()
		p.file = nil
		return err
	}
	folder := s.ProtocolFolder()
	if folder == "" {
		return errors.New("no folder for the protocol")
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// The names sort by time. Only the last ones stay.
	old, _ := filepath.Glob(filepath.Join(folder, "protocol-*.jsonl"))
	slices.Sort(old)
	for len(old) >= protocolFiles {
		os.Remove(old[0])
		old = old[1:]
	}
	var err error
	name := "protocol-" + time.Now().Format("20060102-150405") + ".jsonl"
	p.file, err = os.OpenFile(filepath.Join(folder, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	return err
}

// record adds one line.
func (s *Server) record(what string, details map[string]any) {
	p := &s.protocol
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file == nil {
		return
	}
	line := map[string]any{"time": time.Now().Format("15:04:05.000"), "what": what}
	for name, value := range details {
		line[name] = value
	}
	enc := json.NewEncoder(p.file)
	enc.SetEscapeHTML(false)
	enc.Encode(line)
}

// recorded answers a request and writes it down.
func (s *Server) recorded(w http.ResponseWriter, r *http.Request) {
	details := map[string]any{"path": r.URL.Path}
	switch {
	case r.URL.Path == "/api/ai/connect":
		details["body"] = "left out, it may have a key"
	case r.Body != nil:
		start, _ := io.ReadAll(io.LimitReader(r.Body, protocolBody))
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(start), r.Body), r.Body}
		if json.Valid(start) {
			details["body"] = json.RawMessage(start)
		} else {
			details["body"] = "left out, " + strconv.Itoa(len(start)) + " bytes or more"
		}
	}
	began := time.Now()
	answer := &recorder{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(answer, r)
	details["status"], details["ms"] = answer.status, time.Since(began).Milliseconds()
	if answer.status >= 400 {
		details["answer"] = answer.start.String()
	}
	s.record("request", details)
}

type recorder struct {
	http.ResponseWriter
	status int
	start  bytes.Buffer
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(data []byte) (int, error) {
	if left := 2000 - r.start.Len(); left > 0 {
		r.start.Write(data[:min(left, len(data))])
	}
	return r.ResponseWriter.Write(data)
}

// recordedAI writes down what an AI provider gets and answers.
type recordedAI struct {
	ai.Client
	server *Server
}

func (c recordedAI) Complete(ctx context.Context, instructions, input string, schema map[string]any) (string, error) {
	began := time.Now()
	answer, err := c.Client.Complete(ctx, instructions, input, schema)
	details := map[string]any{"input": input, "answer": answer, "ms": time.Since(began).Milliseconds()}
	if err != nil {
		details["error"] = err.Error()
	}
	c.server.record("ai", details)
	return answer, err
}

func (s *Server) switchProtocol(w http.ResponseWriter, r *http.Request) {
	var body struct{ On bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.SetProtocol(body.On); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if s.LanguageChanged != nil {
		s.LanguageChanged() // the menu shows it
	}
	reply(w, map[string]bool{"on": s.ProtocolOn()})
}

// pageEvent takes clicks and errors of the page.
func (s *Server) pageEvent(w http.ResponseWriter, r *http.Request) {
	var body struct{ Click, View, Error string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	details := map[string]any{"view": body.View}
	if body.Click != "" {
		details["click"] = body.Click
	}
	if body.Error != "" {
		details["error"] = body.Error
	}
	s.record("page", details)
	reply(w, map[string]any{})
}
