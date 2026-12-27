package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runRecompute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(append([]string{"recompute"}, args...))
	err := cmd.Execute()
	return buf.String(), err
}

// The recompute command applies edits in order and reports the
// evaluated cone and the flips for each one, on a student's own
// sheet file as well as a built-in sheet.
func TestRecomputeCommand(t *testing.T) {
	path := writeOwnSheet(t)
	out, err := runRecompute(t, path, "--known", "vector",
		"--edit", "forget:vector", "--edit", "learn:span")
	if err != nil {
		t.Fatalf("recompute: %v\n%s", err, out)
	}
	for _, want := range []string{
		"known at start: vector",
		"edit forget:vector",
		"evaluated 4: vector, combination, span, basis",
		"changed: vector, combination, span, basis",
		"edit learn:span",
		"evaluated 2: span, basis",
		"changed: span, basis",
		"derivable (2 of 4): basis, span",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRecomputeJSON(t *testing.T) {
	path := writeOwnSheet(t)
	out, err := runRecompute(t, path, "--known", "vector",
		"--edit", "paths:basis=vector;span", "--json")
	if err != nil {
		t.Fatalf("recompute --json: %v\n%s", err, out)
	}
	var payload struct {
		Sheet     string   `json:"sheet"`
		Known     []string `json:"known"`
		Derivable []string `json:"derivable"`
		Edits     []struct {
			Edit     string   `json:"edit"`
			Affected []string `json:"affected"`
			Changed  []string `json:"changed"`
		} `json:"edits"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, out)
	}
	if payload.Sheet != "my-course" {
		t.Errorf("sheet = %q, want my-course", payload.Sheet)
	}
	if len(payload.Edits) != 1 || payload.Edits[0].Edit != "paths:basis=span;vector" {
		t.Errorf("edits = %+v, want the normalized paths edit", payload.Edits)
	}
	if len(payload.Derivable) != 4 {
		t.Errorf("derivable = %v, want all four formulas", payload.Derivable)
	}
}

// A cycle edit fails with the cycle named in order, and bad specs
// and unknown ids are errors instead of silent no-ops.
func TestRecomputeErrors(t *testing.T) {
	path := writeOwnSheet(t)
	_, err := runRecompute(t, path, "--edit", "paths:vector=span")
	if err == nil || !strings.Contains(err.Error(), "vector -> combination -> span -> vector") {
		t.Errorf("cycle error = %v, want the cycle named in order", err)
	}
	for _, args := range [][]string{
		{path, "--known", "ghost"},
		{path, "--edit", "learn:ghost"},
		{path, "--edit", "bogus:vector"},
		{path, "--edit", "paths:vector"},
		{path, "--edit", "paths:vector=span;;basis"},
		{path, "--edit", "paths:vector=span,"},
		{path, "--edit", "remove:vector"},
		{path, "--edit", "add:vector"},
		{"no-such-sheet"},
	} {
		if _, err := runRecompute(t, args...); err == nil {
			t.Errorf("recompute %v succeeded, want error", args)
		}
	}
}

// Add and remove round-trip through the edit grammar.
func TestRecomputeAddRemove(t *testing.T) {
	path := writeOwnSheet(t)
	out, err := runRecompute(t, path, "--known", "vector",
		"--edit", "add:dual=basis", "--edit", "remove:dual")
	if err != nil {
		t.Fatalf("recompute add/remove: %v\n%s", err, out)
	}
	for _, want := range []string{"edit add:dual=basis", "changed: dual", "edit remove:dual"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}
