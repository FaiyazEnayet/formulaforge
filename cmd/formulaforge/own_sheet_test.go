package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ownSheetYAML = `course: "MATH 211"
title: "Linear Algebra"
description: "Vectors, span, and independence."
formulas:
  - id: vector
    name: "Vector"
    topic: "Vectors"
    latex: 'v \in \mathbb{R}^n'
    description: "An ordered list of numbers."
    tags: [vectors]
    derives_from: []
  - id: combination
    name: "Linear combination"
    topic: "Vectors"
    latex: 'c_1 v_1 + \dots + c_k v_k'
    description: "A weighted sum of vectors."
    tags: [vectors]
    derives_from: [vector]
  - id: span
    name: "Span"
    topic: "Vectors"
    latex: '\operatorname{span}(v_1,\dots,v_k)'
    description: "All linear combinations of a set of vectors."
    tags: [vectors, span]
    derives_from: [combination]
  - id: basis
    name: "Basis"
    topic: "Bases"
    latex: '\{v_1,\dots,v_n\} \text{ independent, spanning}'
    description: "An independent set that spans the space."
    tags: [basis]
    derives_from: [span]
    conceptual_prerequisites: [vector]
`

func writeOwnSheet(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "my-course.yaml")
	if err := os.WriteFile(path, []byte(ownSheetYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Every command that takes a sheet must accept the student's own
// YAML file, not only the eight embedded sheets: graph planning,
// study order, search restricted to the file, and export. Before
// this, each of these failed with "no sheet named" for a file path,
// so using the tool on a new course meant forking and rebuilding.
func TestOwnSheetFileAcrossCommands(t *testing.T) {
	path := writeOwnSheet(t)

	out, err := runGraphCmd(t, "graph", path, "--target", "basis", "--prior", "vector")
	if err != nil {
		t.Fatalf("graph on own sheet: %v\n%s", err, out)
	}
	for _, want := range []string{"MATH 211", "Linear Algebra", "smallest set covering targets (0)"} {
		if !strings.Contains(out, want) {
			t.Errorf("graph output missing %q:\n%s", want, out)
		}
	}

	out, err = runGraphCmd(t, "study-order", path)
	if err != nil {
		t.Fatalf("study-order on own sheet: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Wave 1:") || !strings.Contains(out, "Basis") {
		t.Errorf("study-order output unexpected:\n%s", out)
	}

	out, err = runGraphCmd(t, "search", "span", "--sheet", path)
	if err != nil {
		t.Fatalf("search on own sheet: %v\n%s", err, out)
	}
	if !strings.Contains(out, "[my-course] Span") {
		t.Errorf("search output missing the file-labelled hit:\n%s", out)
	}

	ankiOut := filepath.Join(t.TempDir(), "deck.tsv")
	out, err = runGraphCmd(t, "export", path, "--format", "anki", "-o", ankiOut)
	if err != nil {
		t.Fatalf("export on own sheet: %v\n%s", err, out)
	}
	data, err := os.ReadFile(ankiOut)
	if err != nil {
		t.Fatal(err)
	}
	// Header plus a forward and reverse card per formula.
	if rows := strings.Count(strings.TrimSpace(string(data)), "\n") + 1; rows != 9 {
		t.Errorf("anki export has %d rows, want 9:\n%s", rows, data)
	}
	if !strings.Contains(string(data), "Span (Builds on: Linear combination)") {
		t.Errorf("anki export missing the derivation card:\n%s", data)
	}
}

// Default output names for a sheet file come from the file's base
// name in the working directory, never from the full path: building
// /some/dir/my-course.yaml writes ./my-course.html, not a file
// called my-course.yaml.html inside /some/dir.
func TestOwnSheetDefaultOutputNames(t *testing.T) {
	path := writeOwnSheet(t)
	work := t.TempDir()
	t.Chdir(work)

	out, err := runGraphCmd(t, "build", path)
	if err != nil {
		t.Fatalf("build on own sheet: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(work, "my-course.html")); err != nil {
		t.Errorf("default build output missing: %v\n%s", err, out)
	}

	out, err = runGraphCmd(t, "graph", path, "--json")
	if err != nil {
		t.Fatalf("graph --json on own sheet: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(work, "my-course.graph.json"))
	if err != nil {
		t.Fatalf("default graph JSON missing: %v\n%s", err, out)
	}
	if !strings.Contains(string(data), `"sheet": "my-course"`) {
		t.Errorf("graph JSON does not label the sheet by its file base name:\n%s", data)
	}
	if strings.Contains(string(data), path) {
		t.Errorf("graph JSON leaks the sheet file path:\n%s", data)
	}
}

// The shipped example sheet is a working starting point, not
// decoration: it loads, its graph plans, and its target is
// reachable from its roots.
func TestExampleSheetLoadsAndPlans(t *testing.T) {
	example := filepath.Join(repoRoot(t), "examples", "linear-algebra.yaml")
	out, err := runGraphCmd(t, "graph", example, "--target", "rank-nullity")
	if err != nil {
		t.Fatalf("graph on example sheet: %v\n%s", err, out)
	}
	if !strings.Contains(out, "smallest set covering targets") {
		t.Errorf("example graph output unexpected:\n%s", out)
	}
}
