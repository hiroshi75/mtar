package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchesPattern(t *testing.T) {
	tests := []struct {
		pattern string
		relPath string
		base    string
		want    bool
	}{
		{pattern: "*.go", relPath: "cmd/mtar/main.go", base: "main.go", want: true},
		{pattern: "dist/**", relPath: "dist/app.js", base: "app.js", want: true},
		{pattern: "src/**/*.go", relPath: "src/cmd/main.go", base: "main.go", want: true},
		{pattern: "src/**/*.go", relPath: "README.md", base: "README.md", want: false},
	}

	for _, tt := range tests {
		got := matchesPattern(tt.pattern, tt.relPath, tt.base)
		if got != tt.want {
			t.Fatalf("matchesPattern(%q, %q, %q) = %v, want %v", tt.pattern, tt.relPath, tt.base, got, tt.want)
		}
	}
}

func TestRunWritesLLMFriendlyArchive(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "README.md"), "hello\n")
	mustWrite(t, filepath.Join(dir, "src", "main.go"), "package main\n")
	mustWrite(t, filepath.Join(dir, "dist", "out.txt"), "ignored\n")
	mustWrite(t, filepath.Join(dir, ".env"), "hidden\n")

	output := filepath.Join(dir, "context.txt")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{
		"--include", "*.go",
		"--include", "README.md",
		"--exclude", "dist/**",
		"-o", output,
		dir,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned error: %v\nstderr: %s", err, stderr.String())
	}

	contentBytes, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	content := string(contentBytes)

	for _, want := range []string{
		"# mtar archive",
		"## Directory tree",
		"  README.md",
		"  src/",
		"    main.go",
		"### README.md",
		"### src/main.go",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("archive does not contain %q:\n%s", want, content)
		}
	}

	for _, notWant := range []string{"dist/out.txt", ".env", "context.txt"} {
		if strings.Contains(content, notWant) {
			t.Fatalf("archive unexpectedly contains %q:\n%s", notWant, content)
		}
	}
}

func TestRunAcceptsCommaSeparatedIncludePatterns(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "app.py"), "print('hello')\n")
	mustWrite(t, filepath.Join(dir, "README.md"), "# readme\n")
	mustWrite(t, filepath.Join(dir, "main.go"), "package main\n")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{
		"--include", "*.py,*.md",
		dir,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned error: %v\nstderr: %s", err, stderr.String())
	}

	content := stdout.String()
	for _, want := range []string{"### app.py", "### README.md", "Include patterns: *.py, *.md"} {
		if !strings.Contains(content, want) {
			t.Fatalf("archive does not contain %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "### main.go") {
		t.Fatalf("archive unexpectedly contains main.go:\n%s", content)
	}
}

func TestRunIncludesExplicitHiddenDirectoryPatternRecursively(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, ".agents", "AGENTS.md"), "root agent\n")
	mustWrite(t, filepath.Join(dir, ".agents", "skills", "SKILL.md"), "skill\n")
	mustWrite(t, filepath.Join(dir, ".env"), "hidden\n")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{
		"--include", ".agents/*",
		dir,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned error: %v\nstderr: %s", err, stderr.String())
	}

	content := stdout.String()
	for _, want := range []string{"### .agents/AGENTS.md", "### .agents/skills/SKILL.md"} {
		if !strings.Contains(content, want) {
			t.Fatalf("archive does not contain %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "### .env") {
		t.Fatalf("archive unexpectedly contains .env:\n%s", content)
	}
}

func TestRunDoesNotTreatNonUTF8TextAsBinary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(path, []byte{0x93, 0xfa, 0x96, 0x7b, 0x8c, 0xea, '\n'}, 0644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{
		"--include", "AGENTS.md",
		dir,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned error: %v\nstderr: %s", err, stderr.String())
	}

	content := stdout.String()
	if !strings.Contains(content, "### AGENTS.md") {
		t.Fatalf("archive does not contain AGENTS.md:\n%s", content)
	}
	if strings.Contains(content, "AGENTS.md (binary)") {
		t.Fatalf("archive unexpectedly treats AGENTS.md as binary:\n%s", content)
	}
}

func TestRunCopiesArchiveToClipboard(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "README.md"), "hello\n")

	var copied []byte
	originalCopy := copyToClipboard
	copyToClipboard = func(content []byte) error {
		copied = append([]byte(nil), content...)
		return nil
	}
	t.Cleanup(func() {
		copyToClipboard = originalCopy
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{
		"--clipboard",
		"--include", "README.md",
		dir,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned error: %v\nstderr: %s", err, stderr.String())
	}

	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	content := string(copied)
	if !strings.Contains(content, "### README.md") {
		t.Fatalf("clipboard does not contain README.md:\n%s", content)
	}
	if !strings.Contains(stderr.String(), "Copied archive to clipboard.") {
		t.Fatalf("stderr does not contain clipboard confirmation: %q", stderr.String())
	}
}

func TestRunWritesOutputFileAndCopiesArchiveToClipboard(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "README.md"), "hello\n")
	output := filepath.Join(dir, "context.txt")

	var copied []byte
	originalCopy := copyToClipboard
	copyToClipboard = func(content []byte) error {
		copied = append([]byte(nil), content...)
		return nil
	}
	t.Cleanup(func() {
		copyToClipboard = originalCopy
	})

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{
		"--clip",
		"--include", "README.md",
		"-o", output,
		dir,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run returned error: %v\nstderr: %s", err, stderr.String())
	}

	contentBytes, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(contentBytes) != string(copied) {
		t.Fatalf("output file and clipboard differ")
	}
	if strings.Contains(string(copied), "context.txt") {
		t.Fatalf("archive unexpectedly contains output file:\n%s", string(copied))
	}
}

func mustWrite(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
