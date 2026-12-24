package models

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
    derives_from: []
  - id: span
    name: "Span"
    topic: "Vectors"
    latex: '\operatorname{span}(v_1,\dots,v_k)'
    description: "All linear combinations of a set of vectors."
    derives_from: [vector]
`

// A student whose course is not one of the eight embedded sheets
// must be able to point the tool at their own YAML file instead of
// forking the repository and rebuilding the binary. A sheet argument
// that looks like a path is a file; a bare name stays an embedded
// sheet, so existing commands keep their exact meaning.
func TestLoadSheetFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "my-course.yaml")
	if err := os.WriteFile(path, []byte(ownSheetYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	sheet, err := LoadSheet(path)
	if err != nil {
		t.Fatalf("LoadSheet(%q): %v", path, err)
	}
	if sheet.Course != "MATH 211" || len(sheet.Formulas) != 2 {
		t.Errorf("loaded %+v, want MATH 211 with 2 formulas", sheet)
	}
	if _, err := sheet.ByID("span"); err != nil {
		t.Errorf("loaded sheet is missing span: %v", err)
	}

	// A relative path with a directory part is a file too, even
	// without a YAML extension: the content decides.
	rel := filepath.Join(dir, "notes", "sheet")
	if err := os.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rel, []byte(ownSheetYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSheet(rel); err != nil {
		t.Errorf("LoadSheet(%q): %v", rel, err)
	}

	// Bare names still resolve to the embedded sheets, and an
	// unknown bare name still fails as one.
	embedded, err := LoadSheet("phy131")
	if err != nil {
		t.Fatalf("LoadSheet(phy131): %v", err)
	}
	if len(embedded.Formulas) == 0 {
		t.Error("embedded phy131 loaded empty")
	}
	if _, err := LoadSheet("no-such-sheet"); err == nil {
		t.Error("LoadSheet(no-such-sheet) succeeded, want error")
	}
}

// Errors about a sheet file must name the file, so a typo in a long
// path or a broken formula is findable without guessing which input
// the tool was reading.
func TestLoadSheetFileErrorsNameTheFile(t *testing.T) {
	dir := t.TempDir()

	missing := filepath.Join(dir, "missing.yaml")
	if _, err := LoadSheet(missing); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("missing file error = %v, want it to name %s", err, missing)
	}

	broken := filepath.Join(dir, "broken.yaml")
	if err := os.WriteFile(broken, []byte("formulas:\n  - id: a\n    derives_form: [b]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSheet(broken); err == nil || !strings.Contains(err.Error(), broken) {
		t.Errorf("broken file error = %v, want it to name %s", err, broken)
	}

	// A directory is not a sheet.
	if _, err := LoadSheet(dir); err == nil || !strings.Contains(err.Error(), dir) {
		t.Errorf("directory error = %v, want it to name %s", err, dir)
	}
}

// Sheet files are read with a size cap: a sheet is a course outline,
// not a database dump, and pointing the tool at a huge file by
// accident should fail fast with a clear message instead of loading
// it all into memory.
func TestLoadSheetFileSizeCap(t *testing.T) {
	orig := maxSheetFileBytes
	maxSheetFileBytes = 64
	defer func() { maxSheetFileBytes = orig }()

	path := filepath.Join(t.TempDir(), "big.yaml")
	if err := os.WriteFile(path, []byte(ownSheetYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadSheet(path)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("oversize error = %v, want a size-cap message", err)
	}
}

// The label is what output files and search results call a sheet:
// the embedded name unchanged, and a file's base name without its
// YAML extension, so defaults land next to the working directory
// instead of inside the sheet file's directory under a doubled name.
func TestSheetLabel(t *testing.T) {
	cases := map[string]string{
		"phy131":                  "phy131",
		"my-course.yaml":          "my-course",
		"./my-course.yml":         "my-course",
		"/home/student/chem.YAML": "chem",
		"notes/sheet":             "sheet",
		"notes/my.course.yaml":    "my.course",
	}
	for arg, want := range cases {
		if got := SheetLabel(arg); got != want {
			t.Errorf("SheetLabel(%q) = %q, want %q", arg, got, want)
		}
	}
	if !IsSheetPath("my-course.yaml") || !IsSheetPath("./sheet") || IsSheetPath("phy131") {
		t.Error("IsSheetPath misclassifies a path or a bare name")
	}
}
