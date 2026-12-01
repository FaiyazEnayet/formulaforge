package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Same synthetic sheet as the models FF-03 fixture: c derives from
// [a] or [b]; d derives from [a, b] or [c] and lists a as a concept
// link; e is alternative-only; f derives from [a] under an
// unreviewed rule only; g is concept-only.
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
  - id: g
    name: G
    topic: T
    latex: g
    conceptual_prerequisites: [a]
`

func loadFF03Sheet(t *testing.T) *models.Sheet {
	t.Helper()
	s, err := models.Load([]byte(ff03SheetYAML))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// cardOf returns the HTML card body for one formula id.
func cardOf(t *testing.T, out, id string) string {
	t.Helper()
	start := strings.Index(out, "<div class='card' id='"+id+"'>")
	if start < 0 {
		t.Fatalf("HTML has no card for %s", id)
	}
	end := strings.Index(out[start:], "</div></div>")
	if end < 0 {
		t.Fatalf("HTML card for %s is unterminated", id)
	}
	return out[start : start+end]
}

func TestStage3Formulaforge03HTMLGroupsAlternativesWithOR(t *testing.T) {
	s := loadFF03Sheet(t)
	out, err := HTML(s)
	if err != nil {
		t.Fatal(err)
	}
	// c shows both paths with an explicit OR, not one flat list.
	card := cardOf(t, out, "c")
	if !strings.Contains(card, "Builds on (any one path):") {
		t.Errorf("c card does not label the alternatives: %s", card)
	}
	if !strings.Contains(card, "<em>or</em>") {
		t.Errorf("c card has no explicit OR between paths: %s", card)
	}
	// d shows the conjunctive path with AND and the OR to the
	// alternative path.
	dcard := cardOf(t, out, "d")
	if !strings.Contains(dcard, " and ") || !strings.Contains(dcard, "<em>or</em>") {
		t.Errorf("d card does not group its paths: %s", dcard)
	}
	// The concept link is shown separately, never as a derivation.
	if !strings.Contains(dcard, "Worth learning first:") {
		t.Errorf("d card hides the concept link: %s", dcard)
	}
}

func TestStage3Formulaforge03HTMLAlternativeOnlyIsNotFoundation(t *testing.T) {
	s := loadFF03Sheet(t)
	out, err := HTML(s)
	if err != nil {
		t.Fatal(err)
	}
	// e derives from [a] through its only alternative path: it
	// must show Builds on, never Foundation.
	ecard := cardOf(t, out, "e")
	if !strings.Contains(ecard, "Builds on:") {
		t.Errorf("e card does not show its derivation: %s", ecard)
	}
	if strings.Contains(ecard, "Foundation formula") {
		t.Errorf("e card describes an alternative-only formula as a foundation: %s", ecard)
	}
	// Only the true roots (a, b) and the concept-only node (g) are
	// foundations. f has an unreviewed path, so it is neither a
	// foundation nor a proven derivation.
	if got := strings.Count(out, "Foundation formula"); got != 3 {
		t.Errorf("HTML has %d foundation labels, want 3 (a, b, g)", got)
	}
	fcard := cardOf(t, out, "f")
	if strings.Contains(fcard, "Builds on:") || strings.Contains(fcard, "Foundation formula") {
		t.Errorf("f card presents an unreviewed path as proven or as a foundation: %s", fcard)
	}
	if !strings.Contains(fcard, "Derivation under review:") {
		t.Errorf("f card does not label its path as under review: %s", fcard)
	}
}

func TestStage3Formulaforge03LatexGroupsAlternatives(t *testing.T) {
	s := loadFF03Sheet(t)
	doc, err := Latex(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "Builds on: A and B; or C.") {
		t.Error("tex does not group d's paths as 'A and B; or C'")
	}
	if !strings.Contains(doc, "Builds on: A; or B.") {
		t.Error("tex does not group c's paths as 'A; or B'")
	}
	if !strings.Contains(doc, "Worth learning first: A.") {
		t.Error("tex does not show the concept link separately")
	}
	if got := strings.Count(doc, "Foundation formula."); got != 3 {
		t.Errorf("tex has %d foundation lines, want 3 (a, b, g)", got)
	}
}

func TestStage3Formulaforge03PDFBuilds(t *testing.T) {
	s := loadFF03Sheet(t)
	out := filepath.Join(t.TempDir(), "ff03.pdf")
	info, err := PDF(s, out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Pages < 1 {
		t.Errorf("expected at least 1 page, got %d", info.Pages)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() < 1000 {
		t.Errorf("PDF too small: %d bytes", fi.Size())
	}
}
