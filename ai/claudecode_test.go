//go:build !windows

package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClaudeCode(t *testing.T) {
	folder := t.TempDir()
	program := filepath.Join(folder, "claude")
	script := func(body string) claudeCode {
		if err := os.WriteFile(program, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return claudeCode{program}
	}
	for _, c := range []struct {
		answer string
		want   string
		err    error
	}{
		{`{"is_error":false,"structured_output":{"a":1},"result":"x"}`, `{"a":1}`, nil},
		{`{"is_error":false,"result":"text"}`, "text", nil},
		{`{"is_error":true,"api_error_status":401,"result":"x"}`, "", ErrClaudeCode},
		{`{"is_error":true,"api_error_status":null,"result":"Not logged in. Please run /login"}`, "", ErrClaudeCode},
		{`{"is_error":true,"result":"You've hit your limit"}`, "", ErrLimit},
		{`{"is_error":true,"api_error_status":529,"result":"x"}`, "", ErrOffline},
		{`{"stop_reason":"refusal","is_error":true}`, "", ErrRefused},
		{`nonsense`, "", ErrFailed},
	} {
		client := script("cat > " + folder + "/in; printf '%s\\n' \"$@\" > " + folder + "/args; cat <<'X'\n" + c.answer + "\nX\n")
		got, err := client.Complete(t.Context(), "do", "topic", answerSchema())
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %q %v", c.answer, got, err)
		}
	}
	in, _ := os.ReadFile(folder + "/in")
	args, _ := os.ReadFile(folder + "/args")
	if string(in) != "topic" || !strings.Contains(string(args), "--tools\n\n") || !strings.Contains(string(args), "--safe-mode") {
		t.Errorf("sent %q with %s", in, args)
	}
	if err := script(`echo '{"loggedIn":true}'`).Check(t.Context()); err != nil {
		t.Error(err)
	}
	if err := script(`echo '{"loggedIn":false}'; exit 1`).Check(t.Context()); !errors.Is(err, ErrClaudeCode) {
		t.Error(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := script("exec sleep 20").Complete(ctx, "", "", nil); !errors.Is(err, ErrFailed) {
		t.Error("timeout:", err)
	}
}
