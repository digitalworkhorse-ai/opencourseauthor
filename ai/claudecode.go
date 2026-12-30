//go:build !js

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// claudeCode asks the Claude Code that the user installed and signed in to.
// This program never sees that sign-in, and runs Claude Code as it is.
type claudeCode struct{ program string }

// NewClaudeCode finds Claude Code on this computer.
func NewClaudeCode() (Client, error) {
	program := findClaudeCode()
	if program == "" {
		return nil, ErrClaudeCode
	}
	return claudeCode{program}, nil
}

func findClaudeCode() string {
	name := "claude"
	if runtime.GOOS == "windows" {
		name = "claude.exe"
	}
	if program, err := exec.LookPath(name); err == nil && filepath.IsAbs(program) {
		return program
	}
	// Programs with a window often do not get the search path of the terminal.
	home, _ := os.UserHomeDir()
	for _, folder := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".claude", "local"), filepath.Join(home, ".npm-global", "bin")} {
		program := filepath.Join(folder, name)
		if info, err := os.Stat(program); err == nil && !info.IsDir() && filepath.IsAbs(program) {
			return program
		}
	}
	return ""
}

func (c claudeCode) run(ctx context.Context, input string, args ...string) ([]byte, error) {
	folder, err := os.MkdirTemp("", "opencourseauthor-") // nothing of the user is in it
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	cmd := exec.CommandContext(ctx, c.program, args...)
	cmd.Dir = folder
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = 2 * time.Second
	hideWindow(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ErrFailed
		}
		return nil, ctx.Err()
	}
	return out, err
}

// Check implements Client.
func (c claudeCode) Check(ctx context.Context) error {
	out, err := c.run(ctx, "", "auth", "status")
	if errors.Is(err, context.Canceled) {
		return err
	}
	var status struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if json.Unmarshal(out, &status) != nil || !status.LoggedIn {
		return ErrClaudeCode
	}
	return nil
}

// Complete implements Client. Claude Code gets no tools, so it can neither read
// files nor run commands, and it ignores the settings for programming projects.
func (c claudeCode) Complete(ctx context.Context, instructions, input string, schema map[string]any) (string, error) {
	form, err := json.Marshal(schema)
	if err != nil {
		return "", err
	}
	out, err := c.run(ctx, input, "--print", "--safe-mode", "--tools", "", "--strict-mcp-config", "--no-session-persistence",
		"--effort", "medium", "--output-format", "json", "--system-prompt", instructions, "--json-schema", string(form))
	if errors.Is(err, context.Canceled) {
		return "", err
	}
	var answer struct {
		IsError    bool            `json:"is_error"`
		Status     int             `json:"api_error_status"`
		StopReason string          `json:"stop_reason"`
		Result     string          `json:"result"`
		Structured json.RawMessage `json:"structured_output"`
	}
	if json.Unmarshal(out, &answer) != nil {
		return "", fmt.Errorf("%w: no answer from Claude Code: %v", ErrFailed, err)
	}
	text := strings.ToLower(answer.Result)
	switch {
	case answer.StopReason == "refusal":
		return "", ErrRefused
	case !answer.IsError && len(answer.Structured) > 0 && string(answer.Structured) != "null":
		return string(answer.Structured), nil
	case !answer.IsError:
		return answer.Result, nil
	case answer.Status == 401 || answer.Status == 403 || strings.Contains(text, "/login"):
		return "", ErrClaudeCode
	case answer.Status == 429 || strings.Contains(text, "limit") || strings.Contains(text, "credit"):
		return "", ErrLimit
	case answer.Status >= 500:
		return "", ErrOffline
	}
	return "", fmt.Errorf("%w: Claude Code: status %d", ErrFailed, answer.Status)
}
