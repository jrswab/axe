package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// helper: set up a temp XDG config dir with an agents/ subdirectory
func setupTestAgentsDir(t *testing.T) string {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)
	agentsDir := filepath.Join(tmpDir, "axe", "agents")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatalf("failed to create agents dir: %v", err)
	}
	return agentsDir
}

func writeTestAgent(t *testing.T, agentsDir, name, content string) {
	t.Helper()
	path := filepath.Join(agentsDir, name+".toml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write agent file: %v", err)
	}
}

// --- Phase 7: agents parent command ---

func TestAgentsCommand_ShowsHelp(t *testing.T) {
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "agent") {
		t.Error("agents help output missing expected content")
	}
	if !strings.Contains(output, "Available Commands") {
		t.Error("agents help output missing subcommand listing")
	}
}

// --- Phase 8: agents list ---

func TestAgentsList_Empty(t *testing.T) {
	_ = setupTestAgentsDir(t)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "list"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if buf.String() != "" {
		t.Errorf("expected no output for empty agents dir, got %q", buf.String())
	}
}

func TestAgentsList_WithAgents(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "alpha", "name = \"alpha\"\nmodel = \"openai/gpt-4o\"")

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "list"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), "alpha") {
		t.Errorf("output missing agent name 'alpha': %q", buf.String())
	}
}

func TestAgentsList_AlphabeticalOrder(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "zebra", "name = \"zebra\"\nmodel = \"openai/gpt-4o\"")
	writeTestAgent(t, agentsDir, "alpha", "name = \"alpha\"\nmodel = \"openai/gpt-4o\"")
	writeTestAgent(t, agentsDir, "mid", "name = \"mid\"\nmodel = \"openai/gpt-4o\"")

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "list"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d: %v", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], "alpha") {
		t.Errorf("line 0 = %q, want prefix 'alpha'", lines[0])
	}
	if !strings.HasPrefix(lines[1], "mid") {
		t.Errorf("line 1 = %q, want prefix 'mid'", lines[1])
	}
	if !strings.HasPrefix(lines[2], "zebra") {
		t.Errorf("line 2 = %q, want prefix 'zebra'", lines[2])
	}
}

func TestAgentsList_WithDescription(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "helper", "name = \"helper\"\nmodel = \"openai/gpt-4o\"\ndescription = \"A helpful agent\"")

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "list"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "helper - A helpful agent\n"
	if buf.String() != want {
		t.Errorf("output = %q, want %q", buf.String(), want)
	}
}

func TestAgentsList_WithoutDescription(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "bare", "name = \"bare\"\nmodel = \"openai/gpt-4o\"")

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "list"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "bare\n"
	if buf.String() != want {
		t.Errorf("output = %q, want %q", buf.String(), want)
	}
}

// --- Phase 9: agents show ---

func TestAgentsShow_ValidAgent(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	toml := `name = "full"
description = "A full agent"
model = "anthropic/claude-sonnet-4-20250514"
system_prompt = "You are helpful."
skill = "skills/sample/SKILL.md"
files = ["src/**/*.go", "README.md"]
workdir = "/tmp/work"
sub_agents = ["helper", "reviewer"]

[memory]
enabled = true
path = "/tmp/memory"

[params]
temperature = 0.7
max_tokens = 4096
`
	writeTestAgent(t, agentsDir, "full", toml)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "full"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	checks := []string{
		"Name:",
		"full",
		"Description:",
		"A full agent",
		"Model:",
		"anthropic/claude-sonnet-4-20250514",
		"System Prompt:",
		"You are helpful.",
		"Skill:",
		"skills/sample/SKILL.md",
		"Files:",
		"src/**/*.go, README.md",
		"Workdir:",
		"/tmp/work",
		"Sub-Agents:",
		"helper, reviewer",
		"Memory Enabled:",
		"true",
		"Memory Path:",
		"/tmp/memory",
		"Temperature:",
		"0.7",
		"Max Tokens:",
		"4096",
	}
	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("show output missing %q\nfull output:\n%s", check, output)
		}
	}
}

func TestAgentsShow_Params(t *testing.T) {
	tests := []struct {
		name   string
		params string
		want   string
	}{
		{name: "omitted"},
		{name: "empty effort", params: "[params]\nreasoning_effort = \"\""},
		{name: "low effort", params: "[params]\nreasoning_effort = \"low\"", want: "Reasoning:      low\n"},
		{name: "explicit zero", params: "[params]\ntemperature = 0", want: "Temperature:    0\n"},
		{name: "nonzero", params: "[params]\ntemperature = 0.7", want: "Temperature:    0.7\n"},
		{
			name:   "both params",
			params: "[params]\ntemperature = 0.0\nreasoning_effort = \"low\"",
			want:   "Temperature:    0\nReasoning:      low\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agentsDir := setupTestAgentsDir(t)
			writeTestAgent(t, agentsDir, "params-agent", "name = \"params-agent\"\nmodel = \"openai/gpt-4o\"\n"+tt.params)

			buf := new(bytes.Buffer)
			rootCmd.SetOut(buf)
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"agents", "show", "params-agent"})
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			want := "Name:           params-agent\nModel:          openai/gpt-4o\n" + tt.want
			if got := buf.String(); got != want {
				t.Errorf("show output = %q, want %q", got, want)
			}
		})
	}
}

func TestAgentsShow_SubAgentsConfig(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	toml := `name = "parent"
model = "anthropic/claude-sonnet-4-20250514"
sub_agents = ["helper", "runner"]

[sub_agents_config]
max_depth = 4
parallel = true
timeout = 120
`
	writeTestAgent(t, agentsDir, "parent", toml)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "parent"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	checks := []string{
		"Sub-Agents:",
		"helper, runner",
		"Max Depth:",
		"4",
		"Parallel:",
		"true",
		"Sub-Agent Timeout:",
		"120",
	}
	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("show output missing %q\nfull output:\n%s", check, output)
		}
	}
}

func TestAgentsShow_MaxTurns(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	toml := `name = "turn-limited"
model = "anthropic/claude-sonnet-4-20250514"
max_turns = 25
`
	writeTestAgent(t, agentsDir, "turn-limited", toml)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "turn-limited"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	checks := []string{"Max Turns:", "25"}
	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("show output missing %q\nfull output:\n%s", check, output)
		}
	}
}

func TestAgentsShow_NoSubAgentsConfig(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "nosubagents", "name = \"nosubagents\"\nmodel = \"openai/gpt-4o\"")

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "nosubagents"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	for _, absent := range []string{"Max Depth:", "Parallel:", "Timeout:"} {
		if strings.Contains(output, absent) {
			t.Errorf("show output should not contain %q when sub_agents is empty\nfull output:\n%s", absent, output)
		}
	}
}

func TestAgentsShow_MinimalAgent(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "minimal", "name = \"minimal\"\nmodel = \"openai/gpt-4o\"")

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "minimal"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "Name:") {
		t.Error("show output missing Name field")
	}
	if !strings.Contains(output, "Model:") {
		t.Error("show output missing Model field")
	}
	// Optional fields should NOT appear
	for _, absent := range []string{"Description:", "System Prompt:", "Skill:", "Files:", "Workdir:", "Sub-Agents:", "Memory Enabled:", "Memory Path:", "Memory LastN:", "Memory MaxEntries:", "Temperature:", "Max Tokens:"} {
		if strings.Contains(output, absent) {
			t.Errorf("show output should not contain %q for minimal agent\nfull output:\n%s", absent, output)
		}
	}
}

func TestAgentsShow_MissingAgent(t *testing.T) {
	_ = setupTestAgentsDir(t)

	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "show", "nonexistent"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for missing agent, got nil")
	}
}

func TestAgentsShow_NoArgs(t *testing.T) {
	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "show"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for missing args, got nil")
	}
	if !strings.Contains(err.Error(), "missing required argument: <agent>") {
		t.Errorf("error = %q, want to contain 'missing required argument: <agent>'", err.Error())
	}
}

// --- Phase 10: agents init ---

func TestAgentsInit_CreatesFile(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)
	agentsDir := filepath.Join(tmpDir, "axe", "agents")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatalf("failed to create agents dir: %v", err)
	}

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "init", "my-agent"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	path := filepath.Join(agentsDir, "my-agent.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if !strings.Contains(string(data), `name = "my-agent"`) {
		t.Errorf("file content missing agent name:\n%s", string(data))
	}
}

func TestAgentsInit_RefusesOverwrite(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "existing", "name = \"existing\"\nmodel = \"openai/gpt-4o\"")

	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "init", "existing"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for existing file, got nil")
	}
	if !strings.Contains(err.Error(), "agent config already exists") {
		t.Errorf("error = %q, want to contain 'agent config already exists'", err.Error())
	}
}

func TestAgentsInit_CreatesAgentsDir(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)
	// Do NOT create the agents/ subdirectory

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "init", "new-agent"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	path := filepath.Join(tmpDir, "axe", "agents", "new-agent.toml")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created (agents dir should have been created): %v", err)
	}
}

func TestAgentsInit_OutputIsPath(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)
	agentsDir := filepath.Join(tmpDir, "axe", "agents")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatalf("failed to create agents dir: %v", err)
	}

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "init", "path-test"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := filepath.Join(agentsDir, "path-test.toml") + "\n"
	if buf.String() != want {
		t.Errorf("output = %q, want %q", buf.String(), want)
	}
}

func TestAgentsInit_NoArgs(t *testing.T) {
	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "init"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for missing args, got nil")
	}
	if !strings.Contains(err.Error(), "missing required argument: <agent>") {
		t.Errorf("error = %q, want to contain 'missing required argument: <agent>'", err.Error())
	}
}

// --- Phase 11: agents edit ---

func TestAgentsEdit_MissingEditor(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "test", "name = \"test\"\nmodel = \"openai/gpt-4o\"")
	t.Setenv("EDITOR", "")

	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "edit", "test"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for missing EDITOR, got nil")
	}
	if !strings.Contains(err.Error(), "$EDITOR environment variable is not set") {
		t.Errorf("error = %q, want to contain '$EDITOR environment variable is not set'", err.Error())
	}
}

func TestAgentsEdit_MissingAgent(t *testing.T) {
	_ = setupTestAgentsDir(t)
	t.Setenv("EDITOR", "vim")

	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "edit", "nonexistent"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for missing agent, got nil")
	}
	if !strings.Contains(err.Error(), "agent config not found: nonexistent") {
		t.Errorf("error = %q, want to contain 'agent config not found: nonexistent'", err.Error())
	}
}

// TestAgentsInit_RejectsMaliciousNameBeforeExistsCheck pins that the
// pre-join ValidateName fires before the Scaffold/exists path: with a
// pre-existing file at the traversal target, `agents init ../evil` must
// fail with the name error, not "already exists" or a scaffolded write.
func TestAgentsInit_RejectsMaliciousNameBeforeExistsCheck(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	// Pre-create the traversal target: <config>/axe/evil.toml.
	evilPath := filepath.Join(filepath.Dir(agentsDir), "evil.toml")
	if err := os.WriteFile(evilPath, []byte("pre-existing"), 0644); err != nil {
		t.Fatalf("failed to write traversal target: %v", err)
	}

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "init", "../evil"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for name \"../evil\", got nil")
	}
	if !strings.Contains(err.Error(), "invalid agent name") {
		t.Errorf("error = %q, want to contain 'invalid agent name'", err.Error())
	}
	if strings.Contains(err.Error(), "already exists") {
		t.Errorf("error = %q, the exists check fired before name validation", err.Error())
	}

	got, readErr := os.ReadFile(evilPath)
	if readErr != nil {
		t.Fatalf("failed to read traversal target: %v", readErr)
	}
	if string(got) != "pre-existing" {
		t.Errorf("traversal target was modified: content = %q, want %q", got, "pre-existing")
	}
}

func TestAgentsEdit_NoArgs(t *testing.T) {
	buf := new(bytes.Buffer)
	errBuf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(errBuf)
	rootCmd.SetArgs([]string{"agents", "edit"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error for missing args, got nil")
	}
	if !strings.Contains(err.Error(), "missing required argument: <agent>") {
		t.Errorf("error = %q, want to contain 'missing required argument: <agent>'", err.Error())
	}
}

func TestAgentsEdit_RejectsMaliciousNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("editor script test unreliable on Windows")
	}
	tests := []struct {
		label       string
		name        string
		preExisting bool // create the traversal target before editing
	}{
		{label: "traversal to existing file", name: "../evil", preExisting: true},
		{label: "slash", name: "a/b"},
		{label: "dotdot", name: ".."},
		{label: "double quote", name: `a"b`},
		{label: "newline", name: "evil\nname"},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			agentsDir := setupTestAgentsDir(t)
			evilPath := filepath.Join(filepath.Dir(agentsDir), "evil.toml")
			if tt.preExisting {
				if err := os.WriteFile(evilPath, []byte("pre-existing"), 0644); err != nil {
					t.Fatalf("failed to write traversal target: %v", err)
				}
			}
			// $EDITOR overwrites its argument if it runs; a malicious name
			// must be rejected before any joined path reaches it.
			editor := filepath.Join(t.TempDir(), "editor.sh")
			if err := os.WriteFile(editor, []byte("#!/bin/sh\nprintf 'edited' > \"$1\"\n"), 0755); err != nil {
				t.Fatalf("failed to write editor script: %v", err)
			}
			t.Setenv("EDITOR", editor)

			buf := new(bytes.Buffer)
			rootCmd.SetOut(buf)
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"agents", "edit", tt.name})

			err := rootCmd.Execute()
			if err == nil {
				t.Fatalf("expected error for name %q, got nil", tt.name)
			}
			if !strings.Contains(err.Error(), "invalid agent name") {
				t.Errorf("error = %q, want to contain 'invalid agent name'", err.Error())
			}
			if tt.preExisting {
				got, readErr := os.ReadFile(evilPath)
				if readErr != nil {
					t.Fatalf("failed to read traversal target: %v", readErr)
				}
				if string(got) != "pre-existing" {
					t.Errorf("name %q let $EDITOR touch the traversal target: content = %q", tt.name, got)
				}
			}
		})
	}
}

func TestAgentsEdit_ValidNameStillEdits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("editor script test unreliable on Windows")
	}
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "good", "name = \"good\"\nmodel = \"openai/gpt-4o\"\n")
	editor := filepath.Join(t.TempDir(), "editor.sh")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\nprintf 'edited' >> \"$1\"\n"), 0755); err != nil {
		t.Fatalf("failed to write editor script: %v", err)
	}
	t.Setenv("EDITOR", editor)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "edit", "good"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error editing agent \"good\": %v", err)
	}

	got, err := os.ReadFile(filepath.Join(agentsDir, "good.toml"))
	if err != nil {
		t.Fatalf("failed to read edited agent config: %v", err)
	}
	if !strings.Contains(string(got), "edited") {
		t.Errorf("legitimate name was not opened in $EDITOR: content = %q", got)
	}
}

// --- Phase 6a: Agents Show Memory Fields tests ---

func TestAgentsShow_MemoryAllFields(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	toml := `name = "mymem"
model = "anthropic/claude-sonnet-4-20250514"

[memory]
enabled = true
path = "/custom/memory.md"
last_n = 5
max_entries = 50
`
	writeTestAgent(t, agentsDir, "mymem", toml)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "mymem"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	checks := []string{
		"Memory Enabled:",
		"true",
		"Memory Path:",
		"/custom/memory.md",
		"Memory LastN:",
		"5",
		"Memory MaxEntries:",
		"50",
	}
	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("show output missing %q\nfull output:\n%s", check, output)
		}
	}
}

func TestAgentsShow_MemoryDefaults(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)

	toml := `name = "nomem"
model = "anthropic/claude-sonnet-4-20250514"
`
	writeTestAgent(t, agentsDir, "nomem", toml)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "nomem"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	// None of the memory fields should be displayed when all are zero values
	for _, absent := range []string{"Memory Enabled:", "Memory Path:", "Memory LastN:", "Memory MaxEntries:"} {
		if strings.Contains(output, absent) {
			t.Errorf("show output should not contain %q when memory is default\nfull output:\n%s", absent, output)
		}
	}
}

// --- Tools display tests ---

func TestAgentsShow_WithTools(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "tooled", `name = "tooled"
model = "openai/gpt-4o"
tools = ["read_file", "write_file"]
`)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "tooled"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "Tools:") {
		t.Errorf("show output missing 'Tools:'\nfull output:\n%s", output)
	}
	if !strings.Contains(output, "read_file, write_file") {
		t.Errorf("show output missing 'read_file, write_file'\nfull output:\n%s", output)
	}
}

func TestAgentsShow_WithoutTools(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "notooled", `name = "notooled"
model = "openai/gpt-4o"
`)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "notooled"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if strings.Contains(output, "Tools:") {
		t.Errorf("show output should not contain 'Tools:' when tools is empty\nfull output:\n%s", output)
	}
}

// --- Top-level Timeout field tests ---

func TestAgentsShow_TopLevelTimeout_Table(t *testing.T) {
	tests := []struct {
		name           string
		toml           string
		expectContains bool
	}{
		{
			name: "timeout-test",
			toml: `name = "timeout-test"
model = "openai/gpt-4o"
timeout = 300
`,
			expectContains: true,
		},
		{
			name: "no-timeout",
			toml: `name = "no-timeout"
model = "openai/gpt-4o"
`,
			expectContains: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupTestAgentsDir(t)
			writeTestAgent(t, agentsDir, tc.name, tc.toml)

			buf := new(bytes.Buffer)
			rootCmd.SetOut(buf)
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"agents", "show", tc.name})

			err := rootCmd.Execute()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			output := buf.String()
			hasTimeout := strings.Contains(output, "Timeout:")
			if hasTimeout != tc.expectContains {
				if tc.expectContains {
					t.Errorf("show output missing 'Timeout:'\nfull output:\n%s", output)
				} else {
					t.Errorf("show output should not contain 'Timeout:' when timeout is not set\nfull output:\n%s", output)
				}
			}
			if tc.expectContains && !strings.Contains(output, "300") {
				t.Errorf("show output missing '300'\nfull output:\n%s", output)
			}
		})
	}
}

func TestAgentsShow_ToolsDisplayOrder(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	writeTestAgent(t, agentsDir, "ordered", `name = "ordered"
model = "openai/gpt-4o"
tools = ["read_file"]
workdir = "/tmp"
timeout = 300
sub_agents = ["helper"]
`)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs([]string{"agents", "show", "ordered"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	workdirIdx := strings.Index(output, "Workdir:")
	timeoutIdx := strings.Index(output, "Timeout:")
	toolsIdx := strings.Index(output, "Tools:")
	subAgentsIdx := strings.Index(output, "Sub-Agents:")

	if workdirIdx < 0 {
		t.Fatal("output missing 'Workdir:'")
	}
	if timeoutIdx < 0 {
		t.Fatal("output missing 'Timeout:'")
	}
	if toolsIdx < 0 {
		t.Fatal("output missing 'Tools:'")
	}
	if subAgentsIdx < 0 {
		t.Fatal("output missing 'Sub-Agents:'")
	}

	if timeoutIdx <= workdirIdx {
		t.Errorf("Timeout: (pos %d) should appear after Workdir: (pos %d)", timeoutIdx, workdirIdx)
	}
	if toolsIdx <= timeoutIdx {
		t.Errorf("Tools: (pos %d) should appear after Timeout: (pos %d)", toolsIdx, timeoutIdx)
	}
	if toolsIdx >= subAgentsIdx {
		t.Errorf("Tools: (pos %d) should appear before Sub-Agents: (pos %d)", toolsIdx, subAgentsIdx)
	}
}

func TestAgentsInit_RejectsMaliciousNames(t *testing.T) {
	tests := []struct {
		label string
		name  func(tmpDir string) string
	}{
		{label: "traversal", name: func(string) string { return "../evil" }},
		{label: "slash", name: func(string) string { return "a/b" }},
		{label: "dotdot", name: func(string) string { return ".." }},
		{label: "double quote", name: func(string) string { return `a"b` }},
		{label: "nul byte", name: func(string) string { return "evil\x00name" }},
		{label: "newline", name: func(string) string { return "evil\nname" }},
		{label: "absolute path", name: func(tmpDir string) string { return filepath.Join(tmpDir, "abs-evil") }},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			tmpDir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", tmpDir)
			agentsDir := filepath.Join(tmpDir, "axe", "agents")
			if err := os.MkdirAll(agentsDir, 0755); err != nil {
				t.Fatalf("failed to create agents dir: %v", err)
			}
			name := tt.name(tmpDir)

			buf := new(bytes.Buffer)
			rootCmd.SetOut(buf)
			rootCmd.SetErr(new(bytes.Buffer))
			rootCmd.SetArgs([]string{"agents", "init", name})

			err := rootCmd.Execute()
			if err == nil {
				t.Fatalf("expected error for name %q, got nil (output %q)", name, buf.String())
			}
			if !strings.Contains(err.Error(), "invalid agent name") {
				t.Errorf("error = %q, want to contain 'invalid agent name'", err.Error())
			}

			var created []string
			_ = filepath.WalkDir(tmpDir, func(path string, d os.DirEntry, walkErr error) error {
				if walkErr == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".toml") {
					created = append(created, path)
				}
				return nil
			})
			if len(created) != 0 {
				t.Errorf("name %q created config files: %v", name, created)
			}
		})
	}
}
