package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/version"
)

// repoRoot returns the repository root (the directory holding go.mod),
// derived from this test file's location.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// TestVersionMatchesChangelog proves the CLI reports the recorded
// release: the single version source must agree with the newest
// release heading in CHANGELOG.md. If they drift, the release story
// is wrong somewhere and this fails first.
func TestVersionMatchesChangelog(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	var recorded string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## [") {
			rest := strings.TrimPrefix(line, "## [")
			if i := strings.Index(rest, "]"); i > 0 {
				recorded = rest[:i]
			}
			if recorded == "Unreleased" {
				recorded = ""
				continue
			}
			break
		}
	}
	if recorded == "" {
		t.Fatal("no release heading found in CHANGELOG.md")
	}
	if recorded != version.Version {
		t.Errorf("version.Version = %q, CHANGELOG records %q", version.Version, recorded)
	}
}

// TestVersionFlag runs the CLI's --version flag in process and checks
// it prints the recorded release.
func TestVersionFlag(t *testing.T) {
	var buf bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(--version): %v", err)
	}
	if !strings.Contains(buf.String(), "version "+version.Version) {
		t.Errorf("--version printed %q, want it to contain %q", buf.String(), "version "+version.Version)
	}
}

// TestErrorFlags checks that bad invocations fail instead of silently
// doing something else: an unknown flag, a missing required flag, and
// a missing argument all return an error.
func TestErrorFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--no-such-flag"},
		{"export", "phy131"},
		{"graph"},
		{"no-such-command"},
	} {
		cmd := newRootCmd()
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Errorf("Execute(%v) = nil, want an error", args)
		}
	}
}

// TestBuiltBinarySmoke builds the real binary and exercises it the way
// a user would: --version, a listing, a TSV export with its default
// name, and the failure modes that must exit nonzero.
func TestBuiltBinarySmoke(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "formulaforge")
	build := exec.Command(goBin, "build", "-o", bin, "./cmd/formulaforge")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	run := func(args ...string) (string, int) {
		t.Helper()
		c := exec.Command(bin, args...)
		c.Dir = dir
		var buf bytes.Buffer
		c.Stdout = &buf
		c.Stderr = &buf
		err := c.Run()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("run %v: %v", args, err)
			}
		}
		return buf.String(), code
	}

	if out, code := run("--version"); code != 0 || !strings.Contains(out, version.Version) {
		t.Errorf("--version: code=%d out=%q, want the recorded release %q", code, out, version.Version)
	}
	if out, code := run("sheets"); code != 0 || !strings.Contains(out, "phy131") {
		t.Errorf("sheets: code=%d out=%q", code, out)
	}
	if out, code := run("export", "phy131", "--format", "anki"); code != 0 {
		t.Errorf("export anki: code=%d out=%q", code, out)
	}
	tsv := filepath.Join(dir, "phy131.tsv")
	if fi, err := os.Stat(tsv); err != nil || fi.Size() == 0 {
		t.Errorf("export anki did not produce a non-empty phy131.tsv: %v", err)
	}
	if _, code := run("export", "nope101", "--format", "tex"); code == 0 {
		t.Error("export of an unknown sheet exited 0, want nonzero")
	}
	if _, code := run("export", "phy131", "--format", "nope"); code == 0 {
		t.Error("export with an unknown format exited 0, want nonzero")
	}
	if _, code := run("no-such-command"); code == 0 {
		t.Error("unknown command exited 0, want nonzero")
	}
}
