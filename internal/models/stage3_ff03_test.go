package models

import (
	"reflect"
	"testing"
)

// Synthetic sheet for FF-03: alternative derivation paths, an
// unreviewed path, and concept-only links.
//
//   - a, b: true roots.
//   - c: derives from [a] or from [b] (two alternative paths).
//   - d: derives from [a, b] or from [c]; lists a as a concept link.
//   - e: alternative-only node: no primary path, one alternative [a].
//   - f: derives from [a] under an unreviewed rule only.
//   - g: concept-only node: no derivation path, concept link a.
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

func loadFF03Sheet(t *testing.T) *Sheet {
	t.Helper()
	s, err := Load([]byte(ff03SheetYAML))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStage3Formulaforge03ExplanationGroupsAlternatives(t *testing.T) {
	s := loadFF03Sheet(t)
	c, err := s.ByID("c")
	if err != nil {
		t.Fatal(err)
	}
	expl := s.DerivationExplanation(c)
	want := [][]string{{"a"}, {"b"}}
	if !reflect.DeepEqual(expl.Paths, want) {
		t.Errorf("c paths = %v, want %v", expl.Paths, want)
	}
	if expl.IsRoot {
		t.Error("c has derivation paths but is reported as a root")
	}
	if len(expl.ConceptLinks) != 0 {
		t.Errorf("c concept links = %v, want none", expl.ConceptLinks)
	}
}

func TestStage3Formulaforge03AlternativeOnlyIsNotARoot(t *testing.T) {
	s := loadFF03Sheet(t)
	e, err := s.ByID("e")
	if err != nil {
		t.Fatal(err)
	}
	expl := s.DerivationExplanation(e)
	if expl.IsRoot {
		t.Error("e derives from [a] through an alternative path only, but is reported as a root")
	}
	if want := [][]string{{"a"}}; !reflect.DeepEqual(expl.Paths, want) {
		t.Errorf("e paths = %v, want %v", expl.Paths, want)
	}
}

func TestStage3Formulaforge03RootsAndConceptOnly(t *testing.T) {
	s := loadFF03Sheet(t)
	for _, id := range []string{"a", "b"} {
		f, err := s.ByID(id)
		if err != nil {
			t.Fatal(err)
		}
		if expl := s.DerivationExplanation(f); !expl.IsRoot {
			t.Errorf("%s has no paths but IsRoot is false", id)
		}
	}
	// g has no derivation path, so it is a root for derivability,
	// but its concept link is kept separate from derivation.
	g, err := s.ByID("g")
	if err != nil {
		t.Fatal(err)
	}
	expl := s.DerivationExplanation(g)
	if !expl.IsRoot {
		t.Error("g has no derivation path but IsRoot is false")
	}
	if want := []string{"a"}; !reflect.DeepEqual(expl.ConceptLinks, want) {
		t.Errorf("g concept links = %v, want %v", expl.ConceptLinks, want)
	}
	if len(expl.Paths) != 0 {
		t.Errorf("g paths = %v, want none: a concept link is not a derivation", expl.Paths)
	}
}

func TestStage3Formulaforge03UnreviewedPathIsNotARootAndNotCertified(t *testing.T) {
	s := loadFF03Sheet(t)
	f, err := s.ByID("f")
	if err != nil {
		t.Fatal(err)
	}
	expl := s.DerivationExplanation(f)
	if expl.IsRoot {
		t.Error("f has a derivation path (under review) but is reported as a root")
	}
	if len(expl.Paths) != 0 {
		t.Errorf("f certified paths = %v, want none", expl.Paths)
	}
	if want := [][]string{{"a"}}; !reflect.DeepEqual(expl.UncertifiedPaths, want) {
		t.Errorf("f unreviewed paths = %v, want %v", expl.UncertifiedPaths, want)
	}
}

func TestStage3Formulaforge03ConceptLinksStaySeparate(t *testing.T) {
	s := loadFF03Sheet(t)
	d, err := s.ByID("d")
	if err != nil {
		t.Fatal(err)
	}
	expl := s.DerivationExplanation(d)
	if want := [][]string{{"a", "b"}, {"c"}}; !reflect.DeepEqual(expl.Paths, want) {
		t.Errorf("d paths = %v, want %v", expl.Paths, want)
	}
	if want := []string{"a"}; !reflect.DeepEqual(expl.ConceptLinks, want) {
		t.Errorf("d concept links = %v, want %v", expl.ConceptLinks, want)
	}
}

func TestStage3Formulaforge03ExplanationIsACopy(t *testing.T) {
	s := loadFF03Sheet(t)
	c, err := s.ByID("c")
	if err != nil {
		t.Fatal(err)
	}
	expl := s.DerivationExplanation(c)
	expl.Paths[0][0] = "tampered"
	expl.ConceptLinks = append(expl.ConceptLinks, "tampered")
	again := s.DerivationExplanation(c)
	if want := [][]string{{"a"}, {"b"}}; !reflect.DeepEqual(again.Paths, want) {
		t.Errorf("mutating an explanation changed the sheet: paths = %v", again.Paths)
	}
}

func TestStage3Formulaforge03DerivationDisplayKeepsFirstPath(t *testing.T) {
	s := loadFF03Sheet(t)
	d, err := s.ByID("d")
	if err != nil {
		t.Fatal(err)
	}
	cert, unrev := s.DerivationDisplay(d)
	if want := []string{"A", "B"}; !reflect.DeepEqual(cert, want) {
		t.Errorf("DerivationDisplay certified = %v, want %v", cert, want)
	}
	if len(unrev) != 0 {
		t.Errorf("DerivationDisplay unreviewed = %v, want none", unrev)
	}
	f, err := s.ByID("f")
	if err != nil {
		t.Fatal(err)
	}
	if cert, unrev := s.DerivationDisplay(f); len(cert) != 0 || !reflect.DeepEqual(unrev, []string{"A"}) {
		t.Errorf("DerivationDisplay(f) = (%v, %v), want ([], [A])", cert, unrev)
	}
}
