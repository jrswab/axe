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
	for _, want := range []string{"command_sandbox", "only available on Linux", runtime.GOOS} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}
}
