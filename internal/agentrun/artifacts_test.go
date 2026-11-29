package agentrun

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

// TestRun_ArtifactLifecycle covers the generated artifact directory: the
// Outcome reports an empty, non-nil list, and the environment variable and
// directory are cleaned up before Run returns. No t.Parallel: the setenv is
// process-wide.
func TestRun_ArtifactLifecycle(t *testing.T) {
	tests := []struct {
		name      string
		extraTOML string
		keep      bool
		wantCause Cause
		wantMsg   string
	}{
		{name: "success", wantCause: CauseOK},
		{name: "keep artifacts", keep: true, wantCause: CauseOK},
		{name: "later failure", extraTOML: "skill = \"missing/SKILL.md\"\n", wantCause: CauseConfig, wantMsg: "failed to load skill"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestEnv(t,
				"[providers.anthropic]\napi_key = \"fake-key\"\n",
				"test-agent",
				"name = \"test-agent\"\nmodel = \"anthropic/claude-sonnet-4-20250514\"\n"+tt.extraTOML+"[artifacts]\nenabled = true\n",
			)
			cache := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", cache)
			t.Setenv("AXE_ARTIFACT_DIR", "")
			if err := os.Unsetenv("AXE_ARTIFACT_DIR"); err != nil {
				t.Fatal(err)
			}
			prov := newScriptedProvider(&provider.Response{Content: "Done", StopReason: "end_turn"})
			stdout, stderr := newMockStdoutStderr()
			o := Run(context.Background(), Spec{
				AgentName:     "test-agent",
				Workdir:       t.TempDir(),
				Prompt:        "hello",
				Stdin:         strings.NewReader(""),
				StreamWriter:  stdout,
				Stderr:        stderr,
				KeepArtifacts: tt.keep,
				Construct:     constructing(prov),
			})
			if o.Cause != tt.wantCause {
				t.Fatalf("Cause = %q, want %q (err %v)", o.Cause, tt.wantCause, o.Err)
			}
			if tt.wantMsg != "" && (o.Err == nil || o.Err.Msg != tt.wantMsg) {
				t.Errorf("Err = %v, want Msg %q", o.Err, tt.wantMsg)
			}
			if tt.wantCause == CauseOK && (o.Artifacts == nil || len(o.Artifacts) != 0) {
				t.Errorf("Artifacts = %#v, want non-nil and empty", o.Artifacts)
			}
			if v, ok := os.LookupEnv("AXE_ARTIFACT_DIR"); ok {
				t.Errorf("AXE_ARTIFACT_DIR = %q after Run, want unset", v)
			}
			runDirs, _ := filepath.Glob(filepath.Join(cache, "axe", "artifacts", "*"))
			if tt.keep {
				if len(runDirs) != 1 {
					t.Fatalf("run directories = %v, want one preserved", runDirs)
				}
				if want := "artifacts preserved: " + runDirs[0] + "\n"; !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr = %q, want %q", stderr.String(), want)
				}
			} else if len(runDirs) != 0 {
				t.Errorf("run directories = %v, want none", runDirs)
			}
		})
	}
}
