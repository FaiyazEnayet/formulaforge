package anki

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Same synthetic sheet as the models FF-03 fixture: c derives from
// [a] or [b]; d derives from [a, b] or [c] and lists a as a concept
// link; e is alternative-only; f derives from [a] under an
// unreviewed rule only.
const ff03SheetYAML = `
course: TEST
title: FF-03 fixture
formulas:
  - id: a
    name: A
    topic: T
    latex: a
  - id: b
    name: B
    topic: T
    latex: b
  - id: c
    name: C
    topic: T
    latex: c
    derives_from: [a]
    alt_derives_from: [[b]]
  - id: d
    name: D
    topic: T
    latex: d
    derives_from: [a, b]
    alt_derives_from: [[c]]
    conceptual_prerequisites: [a]
  - id: e
    name: E
    topic: T
    latex: e
    alt_derives_from: [[a]]
  - id: f
    name: F
    topic: T
    latex: f
    derives_from: [a]
    derivation_rules: [{status: unreviewed}]
`

func exportFF03(t *testing.T) [][]string {
	t.Helper()
	s, err := models.Load([]byte(ff03SheetYAML))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "ff03.tsv")
	if _, err := ExportTSV(s, out); err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	r := csv.NewReader(fh)
	r.Comma = '\t'
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func frontFor(t *testing.T, recs [][]string, name string) string {
	t.Helper()
	for _, rec := range recs[1:] {
		if strings.HasPrefix(rec[0], name+" (") || rec[0] == name {
			return rec[0]
		}
	}
	t.Fatalf("no front row for %s", name)
	return ""
}

func TestStage3Formulaforge03TSVGroupsAlternatives(t *testing.T) {
	recs := exportFF03(t)
	// Two rows per formula are preserved.
	if len(recs) != 1+2*6 {
		t.Errorf("records = %d, want %d", len(recs), 1+2*6)
	}
	c := frontFor(t, recs, "C")
	if !strings.Contains(c, "Builds on: A; or B") {
		t.Errorf("C front = %q, want grouped alternatives with OR", c)
	}
	d := frontFor(t, recs, "D")
	if !strings.Contains(d, "Builds on: A and B; or C") {
		t.Errorf("D front = %q, want grouped alternatives with AND and OR", d)
	}
	if !strings.Contains(d, "Worth learning first: A") {
		t.Errorf("D front = %q, want the concept link kept separate", d)
	}
	// The alternative-only node shows its one path, not a union.
	e := frontFor(t, recs, "E")
	if !strings.Contains(e, "Builds on: A") {
		t.Errorf("E front = %q, want its alternative path", e)
	}
	// The unreviewed path is labeled as under review, never as a
	// proven derivation.
	f := frontFor(t, recs, "F")
	if strings.Contains(f, "Builds on:") {
		t.Errorf("F front = %q, want no proven derivation", f)
	}
	if !strings.Contains(f, "Derivation under review: A") {
		t.Errorf("F front = %q, want the under-review label", f)
	}
}
