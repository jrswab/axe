package resolve

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/pathguard"
)

// --- ExpandPath Tests ---

func TestExpandPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("os.UserHomeDir() failed, skipping ExpandPath tests")
	}

	tests := []struct {
		name   string
		input  string
		setup  func(t *testing.T)
		want   string
		errMsg string
	}{
		{
			name:  "empty",
			input: "",
			want:  "",
		},
		{
			name:  "tilde_slash",
			input: "~/foo/bar",
			want:  home + "/foo/bar",
		},
		{
			name:  "bare_tilde",
			input: "~",
			want:  home,
		},
		{
			name:  "env_var",
			input: "$HOME/foo",
			want:  home + "/foo",
		},
		{
			name:  "braced_env_var",
			input: "${HOME}/foo",
			want:  home + "/foo",
		},
		{
			name:  "tilde_and_env",
			input: "~/$TEST_AXE_VAR",
			setup: func(t *testing.T) {
				t.Setenv("TEST_AXE_VAR", "proj")
			},
			want: home + "/proj",
		},
		{
			name:  "absolute",
			input: "/abs/path",
			want:  "/abs/path",
		},
		{
			name:  "relative",
			input: "rel/path",
			want:  "rel/path",
		},
		{
			name:  "tilde_user",
			input: "~user/foo",
			want:  "~user/foo",
		},
		{
			name:  "mid_tilde",
			input: "foo/~/bar",
			want:  "foo/~/bar",
		},
		{
			name:  "unset_var",
			input: "$AXE_UNSET_VAR_TEST/foo",
			want:  "/foo",
		},
		{
			name:  "no_vars",
			input: "just-a-name",
			want:  "just-a-name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup(t)
			}

			got, err := ExpandPath(tt.input)
			if tt.errMsg != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.errMsg)
				}
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Fatalf("expected error containing %q, got %q", tt.errMsg, err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("ExpandPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- Workdir Tests ---

func TestWorkdir_FlagOverride(t *testing.T) {
	result, err := Workdir("/flag/path", "/toml/path")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "/flag/path" {
		t.Errorf("expected /flag/path, got %s", result)
	}
}

func TestWorkdir_TOMLFallback(t *testing.T) {
	result, err := Workdir("", "/toml/path")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "/toml/path" {
		t.Errorf("expected /toml/path, got %s", result)
	}
}

func TestWorkdir_CWDFallback(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get cwd: %v", err)
	}
	result, err := Workdir("", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != cwd {
		t.Errorf("expected %s, got %s", cwd, result)
	}
}

func TestWorkdir_TildeExpansion(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("os.UserHomeDir() failed, skipping")
	}
	result, err := Workdir("", "~/projects")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := home + "/projects"
	if result != want {
		t.Errorf("Workdir(\"\", \"~/projects\") = %q, want %q", result, want)
	}
}

func TestWorkdir_EnvVarExpansion(t *testing.T) {
	t.Setenv("TEST_AXE_WORKDIR", "/tmp/testwd")
	result, err := Workdir("", "$TEST_AXE_WORKDIR")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "/tmp/testwd" {
		t.Errorf("Workdir(\"\", \"$TEST_AXE_WORKDIR\") = %q, want %q", result, "/tmp/testwd")
	}
}

// --- Files Tests ---

func TestFiles_EmptyPatterns(t *testing.T) {
	dir := t.TempDir()
	result, err := Files(nil, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected empty slice, got %d items", len(result))
	}

	result, err = Files([]string{}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected empty slice, got %d items", len(result))
	}
}

func TestFiles_SimpleGlob(t *testing.T) {
	dir := t.TempDir()
	// Create test files
	_ = os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello content"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "world.txt"), []byte("world content"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "readme.md"), []byte("markdown"), 0644)

	result, err := Files([]string{"*.txt"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 files, got %d", len(result))
	}
	// Results should be sorted by path
	if result[0].Path != "hello.txt" {
		t.Errorf("expected hello.txt, got %s", result[0].Path)
	}
	if result[0].Content != "hello content" {
		t.Errorf("expected 'hello content', got %q", result[0].Content)
	}
	if result[1].Path != "world.txt" {
		t.Errorf("expected world.txt, got %s", result[1].Path)
	}
}

func TestFiles_DoubleStarGlob(t *testing.T) {
	dir := t.TempDir()
	// Create nested directory structure
	sub := filepath.Join(dir, "sub", "deep")
	_ = os.MkdirAll(sub, 0755)
	_ = os.WriteFile(filepath.Join(dir, "root.go"), []byte("package main"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "sub", "mid.go"), []byte("package sub"), 0644)
	_ = os.WriteFile(filepath.Join(sub, "deep.go"), []byte("package deep"), 0644)
	_ = os.WriteFile(filepath.Join(sub, "deep.txt"), []byte("not go"), 0644)

	result, err := Files([]string{"**/*.go"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 files, got %d: %v", len(result), result)
	}

	paths := make([]string, len(result))
	for i, f := range result {
		paths[i] = f.Path
	}
	sort.Strings(paths)
	expected := []string{"root.go", "sub/deep/deep.go", "sub/mid.go"}
	for i, p := range expected {
		if paths[i] != p {
			t.Errorf("expected %s at index %d, got %s", p, i, paths[i])
		}
	}
}

func TestFiles_InvalidPattern(t *testing.T) {
	dir := t.TempDir()
	_, err := Files([]string{"["}, dir)
	if err == nil {
		t.Error("expected error for invalid pattern, got nil")
	}
}

func TestFiles_InvalidDoubleStarPattern(t *testing.T) {
	dir := t.TempDir()
	// Create a file so the directory isn't empty
	_ = os.WriteFile(filepath.Join(dir, "file.txt"), []byte("content"), 0644)

	_, err := Files([]string{"**/["}, dir)
	if err == nil {
		t.Fatal("expected error for invalid ** pattern '**/[', got nil")
	}
	if !strings.Contains(err.Error(), "invalid glob pattern") {
		t.Errorf("expected error to contain 'invalid glob pattern', got %q", err.Error())
	}
}

func TestFiles_NoMatches(t *testing.T) {
	dir := t.TempDir()
	result, err := Files([]string{"*.xyz"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected empty slice, got %d items", len(result))
	}
}

func TestFiles_Deduplication(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "file.txt"), []byte("content"), 0644)

	result, err := Files([]string{"*.txt", "file.txt"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 file (deduplicated), got %d", len(result))
	}
}

func TestFiles_SortedOutput(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "charlie.txt"), []byte("c"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("a"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "bravo.txt"), []byte("b"), 0644)

	result, err := Files([]string{"*.txt"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 files, got %d", len(result))
	}
	if result[0].Path != "alpha.txt" || result[1].Path != "bravo.txt" || result[2].Path != "charlie.txt" {
		t.Errorf("files not sorted: %s, %s, %s", result[0].Path, result[1].Path, result[2].Path)
	}
}

func TestFiles_SkipsBinaryFiles(t *testing.T) {
	dir := t.TempDir()
	// Create a file with null bytes in the first 512 bytes
	binaryContent := bytes.Repeat([]byte("A"), 100)
	binaryContent[50] = 0x00
	_ = os.WriteFile(filepath.Join(dir, "binary.dat"), binaryContent, 0644)
	_ = os.WriteFile(filepath.Join(dir, "text.dat"), []byte("hello world"), 0644)

	result, err := Files([]string{"*.dat"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 file (binary skipped), got %d", len(result))
	}
	if result[0].Path != "text.dat" {
		t.Errorf("expected text.dat, got %s", result[0].Path)
	}
}

func TestFiles_SymlinkOutsideWorkdir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	dir := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0644)

	// Create symlink inside workdir pointing outside
	_ = os.Symlink(outsideFile, filepath.Join(dir, "link.txt"))
	_ = os.WriteFile(filepath.Join(dir, "local.txt"), []byte("local"), 0644)

	result, err := Files([]string{"*.txt"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 file (symlink skipped), got %d", len(result))
	}
	if result[0].Path != "local.txt" {
		t.Errorf("expected local.txt, got %s", result[0].Path)
	}
}

func TestFiles_PathTraversalBlocked(t *testing.T) {
	// A pattern like "../*" must not return files outside the workdir.
	dir := t.TempDir()
	subDir := filepath.Join(dir, "project")
	_ = os.MkdirAll(subDir, 0755)

	// Create a file in the parent directory (outside workdir)
	_ = os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secret data"), 0644)
	// Create a file inside the workdir
	_ = os.WriteFile(filepath.Join(subDir, "local.txt"), []byte("local data"), 0644)

	result, err := Files([]string{"../*"}, subDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Must not include files from the parent directory
	for _, f := range result {
		if strings.Contains(f.Path, "..") {
			t.Errorf("path traversal not blocked: got file with path %q", f.Path)
		}
		if strings.Contains(f.Content, "secret") {
			t.Errorf("path traversal not blocked: read content from outside workdir")
		}
	}
	if len(result) != 0 {
		t.Errorf("expected 0 files from ../* pattern, got %d", len(result))
	}
}

func TestFiles_SymlinkInsideWorkdir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	dir := t.TempDir()

	// Create a real file and a symlink to it within workdir
	_ = os.WriteFile(filepath.Join(dir, "real.txt"), []byte("real content"), 0644)
	_ = os.Symlink(filepath.Join(dir, "real.txt"), filepath.Join(dir, "link.txt"))

	result, err := Files([]string{"*.txt"}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The symlink points inside workdir, so both files should be returned
	// (real.txt directly, link.txt as a valid intra-workdir symlink)
	paths := make([]string, len(result))
	for i, f := range result {
		paths[i] = f.Path
	}

	found := false
	for _, p := range paths {
		if p == "link.txt" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected intra-workdir symlink 'link.txt' to be included, got paths: %v", paths)
	}
}

// --- Skill Tests ---

func TestSkill_EmptyPath(t *testing.T) {
	result, err := Skill("", "/some/config/dir")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

func TestSkill_AbsolutePath(t *testing.T) {
	dir := t.TempDir()
	skillFile := filepath.Join(dir, "SKILL.md")
	_ = os.WriteFile(skillFile, []byte("# My Skill\nDo stuff."), 0644)

	result, err := Skill(skillFile, "/irrelevant/config/dir")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "# My Skill\nDo stuff." {
		t.Errorf("unexpected content: %q", result)
	}
}

func TestSkill_RelativePath(t *testing.T) {
	configDir := t.TempDir()
	skillFile := filepath.Join(configDir, "skills", "test.md")
	_ = os.MkdirAll(filepath.Join(configDir, "skills"), 0755)
	_ = os.WriteFile(skillFile, []byte("relative skill"), 0644)

	result, err := Skill("skills/test.md", configDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "relative skill" {
		t.Errorf("unexpected content: %q", result)
	}
}

func TestSkill_NotFound(t *testing.T) {
	_, err := Skill("/nonexistent/SKILL.md", "/some/dir")
	if err == nil {
		t.Error("expected error for missing skill, got nil")
	}
	expected := "skill not found: tried /nonexistent/SKILL.md"
	if err.Error() != expected {
		t.Errorf("expected error %q, got %q", expected, err.Error())
	}
}

func TestSkill_DirectoryAutoResolvesSKILLMD(t *testing.T) {
	configDir := t.TempDir()
	skillDir := filepath.Join(configDir, "skills", "review")
	_ = os.MkdirAll(skillDir, 0755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("review skill content"), 0644)

	result, err := Skill("skills/review", configDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "review skill content" {
		t.Errorf("expected 'review skill content', got %q", result)
	}
}

func TestSkill_BareNameResolvesToSkillsDir(t *testing.T) {
	configDir := t.TempDir()
	skillDir := filepath.Join(configDir, "skills", "yti")
	_ = os.MkdirAll(skillDir, 0755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("yti skill content"), 0644)

	result, err := Skill("yti", configDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "yti skill content" {
		t.Errorf("expected 'yti skill content', got %q", result)
	}
}

func TestSkill_AbsoluteDirectoryAutoResolvesSKILLMD(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "my-skill")
	_ = os.MkdirAll(skillDir, 0755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("abs dir skill"), 0644)

	result, err := Skill(skillDir, "/irrelevant")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "abs dir skill" {
		t.Errorf("expected 'abs dir skill', got %q", result)
	}
}

func TestSkill_BareNameNotFound(t *testing.T) {
	configDir := t.TempDir()

	_, err := Skill("nonexistent", configDir)
	if err == nil {
		t.Error("expected error for nonexistent bare skill name, got nil")
	}
	if !strings.Contains(err.Error(), "skill not found") {
		t.Errorf("expected error to contain 'skill not found', got %q", err.Error())
	}
}

func TestSkill_BareNameFileInConfigDir(t *testing.T) {
	configDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(configDir, "myskill"), []byte("direct file"), 0644)

	result, err := Skill("myskill", configDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "direct file" {
		t.Errorf("expected 'direct file', got %q", result)
	}
}

func TestSkill_EnvVarInPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AXE_TEST_SKILL_DIR", dir)

	skillFile := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(skillFile, []byte("expanded skill"), 0644); err != nil {
		t.Fatalf("failed to write skill file: %v", err)
	}

	result, err := Skill("$AXE_TEST_SKILL_DIR/SKILL.md", "/irrelevant")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "expanded skill" {
		t.Errorf("expected 'expanded skill', got %q", result)
	}
}

func TestSkillWithin_SymlinkDotDotEscapeRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	outsideDir := filepath.Join(parent, "outside")
	for _, dir := range []string{projectDir, outsideDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("OUTSIDE_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	// link -> outsideDir makes link/.. resolve to parent, so the OS resolves
	// link/../outside/secret.txt to outsideDir/secret.txt even though the
	// cleaned path stays inside projectDir.
	if err := os.Symlink(outsideDir, filepath.Join(projectDir, "link")); err != nil {
		t.Fatal(err)
	}
	attack := filepath.Join(projectDir, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + "outside" + string(filepath.Separator) + "secret.txt"
	got, err := SkillWithin(attack, projectDir, projectDir)
	if err == nil {
		t.Fatalf("SkillWithin(%q) = %q, want rejection", attack, got)
	}
	if !errors.Is(err, pathguard.ErrEscapesRoot) {
		t.Fatalf("SkillWithin(%q) error = %v, want ErrEscapesRoot", attack, err)
	}
	if strings.Contains(got, "OUTSIDE_SECRET") {
		t.Fatalf("SkillWithin(%q) leaked outside secret %q", attack, got)
	}
}

func TestSkillWithin_LegitimateRelativeStillWorks(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "skills", "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("relative skill"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := SkillWithin("skills/review", root, root)
	if err != nil {
		t.Fatalf("SkillWithin relative skill error = %v", err)
	}
	if got != "relative skill" {
		t.Errorf("SkillWithin relative skill = %q, want %q", got, "relative skill")
	}
}

// TestSkillWithin_RelativeConfigDirOutsideRootRejected pins that a relative
// candidate is anchored to its actual I/O base (the process working
// directory) before validation. Previously the confinement check resolved a
// relative configDir against projectRoot while the read resolved it against
// the process cwd, so a cwd-relative file outside the project root could
// become the untrusted child's skill even though a different, in-root path
// passed validation.
func TestSkillWithin_RelativeConfigDirOutsideRootRejected(t *testing.T) {
	parent := t.TempDir()
	projectDir := filepath.Join(parent, "project")
	launchDir := filepath.Join(parent, "launch")
	for _, dir := range []string{
		projectDir,
		// The path validation used to check: <projectRoot>/cfg/axe/skill.md.
		filepath.Join(projectDir, "cfg", "axe"),
		// The path the read actually used: <cwd>/cfg/axe/skill.md, outside root.
		filepath.Join(launchDir, "cfg", "axe"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(projectDir, "cfg", "axe", "skill.md"), []byte("IN_ROOT_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(launchDir, "cfg", "axe", "skill.md"), []byte("OUTSIDE_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(launchDir)

	got, err := SkillWithin("skill.md", filepath.Join("cfg", "axe"), projectDir)
	if err == nil {
		t.Fatalf("SkillWithin relative configDir outside root = %q, want rejection", got)
	}
	if !errors.Is(err, pathguard.ErrEscapesRoot) {
		t.Fatalf("SkillWithin relative configDir error = %v, want ErrEscapesRoot", err)
	}
	if strings.Contains(got, "OUTSIDE_SKILL") {
		t.Fatalf("SkillWithin leaked outside skill %q", got)
	}
}

// TestSkillWithin_RelativeConfigDirInsideRootReadsCwdBaseFile pins the
// legitimate case: when the process cwd makes the relative candidate land
// inside the project root, the validated file is the file that is read.
func TestSkillWithin_RelativeConfigDirInsideRootReadsCwdBaseFile(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, "cfg", "axe")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "skill.md"), []byte("IN_ROOT_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	got, err := SkillWithin("skill.md", filepath.Join("cfg", "axe"), root)
	if err != nil {
		t.Fatalf("SkillWithin relative configDir inside root error = %v", err)
	}
	if got != "IN_ROOT_SKILL" {
		t.Errorf("SkillWithin relative configDir = %q, want %q", got, "IN_ROOT_SKILL")
	}
}

// --- Stdin Tests ---

func TestStdin_NotPiped(t *testing.T) {
	// When running under `go test`, stdin is typically a terminal (not piped).
	// This test may need to be skipped in CI environments where stdin behavior differs.
	result, err := Stdin()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "" {
		t.Errorf("expected empty string when stdin is not piped, got %q", result)
	}
}

// --- BuildSystemPrompt Tests ---

func TestBuildSystemPrompt_AllSections(t *testing.T) {
	files := []FileContent{
		{Path: "main.go", Content: "package main"},
		{Path: "util.go", Content: "package util"},
	}
	result := BuildSystemPrompt("You are helpful.", "Do the task.", files)

	// Check system prompt is at the start
	if !strings.HasPrefix(result, "You are helpful.") {
		t.Errorf("expected system prompt at start, got %q", result[:50])
	}
	// Check skill section
	if !strings.Contains(result, "\n\n---\n\n## Skill\n\nDo the task.") {
		t.Error("expected skill section with delimiter")
	}
	// Check files section
	if !strings.Contains(result, "\n\n---\n\n## Context Files\n\n") {
		t.Error("expected context files section with delimiter")
	}
	// Check file formatting
	if !strings.Contains(result, "### main.go\n```go\npackage main\n```") {
		t.Error("expected main.go formatted with fenced code block")
	}
	if !strings.Contains(result, "### util.go\n```go\npackage util\n```") {
		t.Error("expected util.go formatted with fenced code block")
	}
}

func TestBuildSystemPrompt_SystemPromptOnly(t *testing.T) {
	result := BuildSystemPrompt("You are helpful.", "", nil)
	if result != "You are helpful." {
		t.Errorf("expected just system prompt, got %q", result)
	}
	// Should NOT contain any delimiters
	if strings.Contains(result, "---") {
		t.Error("should not contain section delimiters when only system prompt is present")
	}
}

func TestBuildSystemPrompt_AllEmpty(t *testing.T) {
	result := BuildSystemPrompt("", "", nil)
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

func TestBuildSystemPrompt_SkillOnly(t *testing.T) {
	result := BuildSystemPrompt("", "Do the task.", nil)
	expected := "\n\n---\n\n## Skill\n\nDo the task."
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

func TestBuildSystemPrompt_FilesOnly(t *testing.T) {
	files := []FileContent{
		{Path: "readme.md", Content: "# Hello"},
	}
	result := BuildSystemPrompt("", "", files)
	if !strings.HasPrefix(result, "\n\n---\n\n## Context Files\n\n") {
		t.Errorf("expected context files section at start, got %q", result)
	}
	if !strings.Contains(result, "### readme.md\n```md\n# Hello\n```") {
		t.Errorf("expected readme.md formatted with fenced code block, got %q", result)
	}
}

func TestFiles_IntermediateSymlinkDirectoryLeakSkipped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	workdir := filepath.Join(parent, "work")
	outside := filepath.Join(parent, "outside")
	for _, dir := range []string{workdir, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "local.txt"), []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The audit repro: a symlinked directory inside the workdir pointing
	// outside it, reached by a glob.
	if err := os.Symlink(outside, filepath.Join(workdir, "leak")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		patterns  []string
		wantPaths []string
	}{
		{"glob through symlinked directory", []string{"leak/*.txt"}, nil},
		{"direct name through symlinked directory", []string{"leak/secret.txt"}, nil},
		{"leak pattern plus workdir file", []string{"leak/*.txt", "*.txt"}, []string{"local.txt"}},
		{"double star does not cross symlinked directory", []string{"**/*.txt"}, []string{"local.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Files(tt.patterns, workdir)
			if err != nil {
				t.Fatalf("Files(%q) unexpected error: %v", tt.patterns, err)
			}
			var got []string
			for _, f := range result {
				if strings.Contains(f.Content, "OUTSIDE_SECRET") {
					t.Fatalf("Files(%q) leaked outside content via match %q", tt.patterns, f.Path)
				}
				got = append(got, f.Path)
			}
			if !slices.Equal(got, tt.wantPaths) {
				t.Errorf("Files(%q) paths = %v, want %v", tt.patterns, got, tt.wantPaths)
			}
		})
	}
}

func TestFiles_MultiHopAndNestedSymlinkDirectoryLeaksSkipped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	workdir := filepath.Join(parent, "work")
	outside := filepath.Join(parent, "outside")
	for _, dir := range []string{workdir, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "local.txt"), []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Multi-hop chain: link1 -> link2 -> outside. Neither symlink escapes
	// the workdir on its own cleaned path; only resolving the full chain
	// reveals the escape.
	if err := os.Symlink(outside, filepath.Join(workdir, "link2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("link2", filepath.Join(workdir, "link1")); err != nil {
		t.Fatal(err)
	}
	// Nested form: a real subdirectory containing a symlinked directory
	// that points outside, reached by a glob through the real directory.
	if err := os.MkdirAll(filepath.Join(workdir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "sub", "inside.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(workdir, "sub", "leak")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		patterns  []string
		wantPaths []string
	}{
		{"multi-hop symlink chain", []string{"link1/*.txt"}, nil},
		{"multi-hop direct name", []string{"link1/secret.txt"}, nil},
		{"nested symlinked directory glob", []string{"sub/leak/*.txt"}, nil},
		{"nested direct name", []string{"sub/leak/secret.txt"}, nil},
		{"real nested directory still matches", []string{"sub/*.txt"}, []string{"sub/inside.txt"}},
		{"double star skips both forms", []string{"**/*.txt"}, []string{"local.txt", "sub/inside.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Files(tt.patterns, workdir)
			if err != nil {
				t.Fatalf("Files(%q) unexpected error: %v", tt.patterns, err)
			}
			var got []string
			for _, f := range result {
				if strings.Contains(f.Content, "OUTSIDE_SECRET") {
					t.Fatalf("Files(%q) leaked outside content via match %q", tt.patterns, f.Path)
				}
				got = append(got, f.Path)
			}
			if !slices.Equal(got, tt.wantPaths) {
				t.Errorf("Files(%q) paths = %v, want %v", tt.patterns, got, tt.wantPaths)
			}
		})
	}
}

func TestFilesWithin_IntermediateSymlinkDirectoryLeakSkipped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	workdir := filepath.Join(parent, "work")
	outside := filepath.Join(parent, "outside")
	for _, dir := range []string{workdir, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "local.txt"), []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(workdir, "leak")); err != nil {
		t.Fatal(err)
	}

	// Even when the project root (parent) contains the outside directory, a
	// match that escapes the workdir through the symlinked directory is
	// skipped, keeping Files and FilesWithin consistent.
	result, err := FilesWithin([]string{"leak/*.txt", "*.txt"}, workdir, parent)
	if err != nil {
		t.Fatalf("FilesWithin unexpected error: %v", err)
	}
	var got []string
	for _, f := range result {
		if strings.Contains(f.Content, "OUTSIDE_SECRET") {
			t.Fatalf("FilesWithin leaked outside content via match %q", f.Path)
		}
		got = append(got, f.Path)
	}
	if !slices.Equal(got, []string{"local.txt"}) {
		t.Errorf("FilesWithin paths = %v, want [local.txt]", got)
	}
}

func TestFiles_IntermediateSymlinkInsideWorkdirStillResolved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "real", "inner.txt"), []byte("inner"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A symlinked directory whose target stays inside the workdir is a
	// legitimate alias; matches through it must keep resolving.
	if err := os.Symlink(filepath.Join(workdir, "real"), filepath.Join(workdir, "alias")); err != nil {
		t.Fatal(err)
	}

	result, err := Files([]string{"alias/*.txt"}, workdir)
	if err != nil {
		t.Fatalf("Files unexpected error: %v", err)
	}
	if len(result) != 1 || result[0].Path != "alias/inner.txt" || result[0].Content != "inner" {
		t.Errorf("Files through intra-workdir symlinked directory = %+v, want alias/inner.txt", result)
	}
}

func TestSkillWithin_SymlinkDotDotReadsOSResolvedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	root := t.TempDir()
	linkTarget := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(linkTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	correct := filepath.Join(root, "a", "skill.md")
	wrong := filepath.Join(root, "skill.md")
	if err := os.WriteFile(correct, []byte("CORRECT_OS_RESOLVED_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrong, []byte("WRONG_LEXICAL_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkTarget, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	attack := filepath.Join(root, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + "skill.md"
	got, err := SkillWithin(attack, root, root)
	if err != nil {
		t.Fatalf("SkillWithin(%q) error = %v", attack, err)
	}
	if got != "CORRECT_OS_RESOLVED_SKILL" {
		t.Errorf("SkillWithin(%q) = %q, want OS-resolved %q", attack, got, "CORRECT_OS_RESOLVED_SKILL")
	}
}

// TestSkillWithin_RelativeSymlinkDotDotReadsOSResolvedFile exercises the
// relative-path joinRaw branch: a relative skill resolves against configDir
// (outside projectRoot), traverses back into projectRoot, and its link/..
// components must resolve through the OS rather than lexical cleaning.
func TestSkillWithin_RelativeSymlinkDotDotReadsOSResolvedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	configDir := filepath.Join(parent, "config", "axe")
	projectRoot := filepath.Join(parent, "project")
	linkTarget := filepath.Join(projectRoot, "a", "b")
	for _, dir := range []string{configDir, linkTarget} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(projectRoot, "a", "skill.md"), []byte("CORRECT_OS_RESOLVED_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectRoot, "skill.md"), []byte("WRONG_LEXICAL_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkTarget, filepath.Join(projectRoot, "link")); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(configDir, projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	relativeSkill := rel + sep + "link" + sep + ".." + sep + "skill.md"

	got, err := SkillWithin(relativeSkill, configDir, projectRoot)
	if err != nil {
		t.Fatalf("SkillWithin(%q) error = %v", relativeSkill, err)
	}
	if got != "CORRECT_OS_RESOLVED_SKILL" {
		t.Errorf("SkillWithin(%q) = %q, want OS-resolved %q", relativeSkill, got, "CORRECT_OS_RESOLVED_SKILL")
	}
}

// TestSkillWithin_RelativeDirectorySymlinkDotDotReadsOSResolvedSkill exercises
// the relative-directory Step 2 joinRaw branch when the relative directory
// path contains link/.. components.
func TestSkillWithin_RelativeDirectorySymlinkDotDotReadsOSResolvedSkill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	configDir := filepath.Join(parent, "config", "axe")
	projectRoot := filepath.Join(parent, "project")
	linkTarget := filepath.Join(projectRoot, "a", "b")
	correctDir := filepath.Join(projectRoot, "a", "skilldir")
	wrongDir := filepath.Join(projectRoot, "skilldir")
	for _, dir := range []string{configDir, linkTarget, correctDir, wrongDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(correctDir, "SKILL.md"), []byte("CORRECT_DIR_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wrongDir, "SKILL.md"), []byte("WRONG_DIR_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkTarget, filepath.Join(projectRoot, "link")); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(configDir, projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	relativeSkill := rel + sep + "link" + sep + ".." + sep + "skilldir"

	got, err := SkillWithin(relativeSkill, configDir, projectRoot)
	if err != nil {
		t.Fatalf("SkillWithin(%q) error = %v", relativeSkill, err)
	}
	if got != "CORRECT_DIR_SKILL" {
		t.Errorf("SkillWithin(%q) = %q, want OS-resolved %q", relativeSkill, got, "CORRECT_DIR_SKILL")
	}
}

// TestSkillWithin_BareNameReadsSkillsDirUnderRoot exercises the Step 3 joinRaw
// branch for a bare skill name when configDir is inside projectRoot.
func TestSkillWithin_BareNameReadsSkillsDirUnderRoot(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "skills", "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("BARE_SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := SkillWithin("review", root, root)
	if err != nil {
		t.Fatalf("SkillWithin bare name error = %v", err)
	}
	if got != "BARE_SKILL" {
		t.Errorf("SkillWithin bare name = %q, want %q", got, "BARE_SKILL")
	}
}

func TestFilesWithin_ProjectRootSymlinkAlias(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests unreliable on Windows")
	}
	parent := t.TempDir()
	realRoot := filepath.Join(parent, "real-project")
	alias := filepath.Join(parent, "project-alias")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "notes.md"), []byte("inside alias root"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Fatal(err)
	}

	result, err := FilesWithin([]string{"*.md"}, alias, alias)
	if err != nil {
		t.Fatalf("FilesWithin through symlink alias root error = %v", err)
	}
	if len(result) != 1 || result[0].Path != "notes.md" || result[0].Content != "inside alias root" {
		t.Errorf("FilesWithin through symlink alias root = %+v, want notes.md", result)
	}
}
