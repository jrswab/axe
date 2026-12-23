//go:build !linux && !darwin

package tool

import (
	"runtime"
	"strings"
	"testing"
)

func TestCommandSandboxAvailableNonLinux(t *testing.T) {
	err := CommandSandboxAvailable()
	if err == nil {
		t.Fatal("CommandSandboxAvailable() on unsupported platform = nil, want error")
	}
	for _, want := range []string{
		"command_sandbox",
		"no OS command sandbox on " + runtime.GOOS,
		"Linux uses Landlock",
		"macOS uses sandbox-exec",
		"Docker",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}
}
