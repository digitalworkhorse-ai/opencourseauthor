//go:build !windows && !js

package ai

import "os/exec"

func hideWindow(*exec.Cmd) {}
