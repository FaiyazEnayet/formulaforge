package graph

import (
	"reflect"
	"sort"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Same synthetic sheet as the models FF-03 fixture: c derives from
// [a] or [b]; d derives from [a, b] or [c]; e derives from [a]
// through an alternative path only; f derives from [a] under an
// unreviewed rule only; g has only a concept link to a.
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

func loadFF03Graph(t *testing.T) *Graph {
	t.Helper()
	s, err := models.Load([]byte(ff03SheetYAML))
	if err != nil {
		t.Fatal(err)
	}
	return New(s)
}

func TestStage3Formulaforge03RequiredAcrossAlternatives(t *testing.T) {
	g := loadFF03Graph(t)
	// c has two alternative paths, so neither a nor b is required.
	if got := g.RequiredAncestors("c"); len(got) != 0 {
		t.Errorf("RequiredAncestors(c) = %v, want none: each alternative alone suffices", got)
	}
	// d: path [a, b] needs a and b, path [c] needs c; no formula
	// appears in every derivation tree of d.
	if got := g.RequiredAncestors("d"); len(got) != 0 {
		t.Errorf("RequiredAncestors(d) = %v, want none", got)
	}
	// e has a single alternative path [a], so a is required.
	if got := g.RequiredAncestors("e"); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("RequiredAncestors(e) = %v, want [a]", got)
	}
	// f has no certified path, so nothing is required for it; it
	// behaves as a root for derivability.
	if got := g.RequiredAncestors("f"); len(got) != 0 {
		t.Errorf("RequiredAncestors(f) = %v, want none", got)
	}
	if got := g.RequiredAncestors("a"); len(got) != 0 {
		t.Errorf("RequiredAncestors(a) = %v, want none for a root", got)
	}
}

func TestStage3Formulaforge03MustPrecede(t *testing.T) {
	g := loadFF03Graph(t)
	// Alternative-only ancestors are structural ancestors but not
	// mandatory: a and b both reach c and d in the union graph.
	if !g.Ancestors("c")["a"] || !g.Ancestors("d")["a"] {
		t.Fatal("fixture error: a is not a structural ancestor of c and d")
	}
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"a", "e", true},  // single path [a]
		{"a", "c", false}, // c also derives from [b]
		{"b", "c", false}, // c also derives from [a]
		{"a", "d", false}, // d also derives from [c]
		{"c", "d", false}, // d also derives from [a, b]
		{"a", "f", false}, // f has no certified path
		{"a", "g", false}, // g has only a concept link
		{"a", "a", false}, // a formula never precedes itself
	} {
		if got := g.MustPrecede(tc.a, tc.b); got != tc.want {
			t.Errorf("MustPrecede(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestStage3Formulaforge03RequiredIsChainTransitive(t *testing.T) {
	// A chain with single paths: every structural ancestor is
	// required, since each step has exactly one derivation tree.
	s, err := models.Load([]byte(`
course: TEST
title: chain
formulas:
  - {id: r, name: R, topic: T, latex: r}
  - {id: m, name: M, topic: T, latex: m, derives_from: [r]}
  - {id: t, name: T, topic: T, latex: t, derives_from: [m]}
`))
	if err != nil {
		t.Fatal(err)
	}
	g := New(s)
	if got := g.RequiredAncestors("t"); !reflect.DeepEqual(got, []string{"m", "r"}) {
		t.Errorf("RequiredAncestors(t) = %v, want [m r]", got)
	}
	if !g.MustPrecede("r", "t") || !g.MustPrecede("m", "t") {
		t.Error("chain ancestors must precede the end of the chain")
	}
}

func TestStage3Formulaforge03RequiredAgreesWithAncestorsOnShippedSheets(t *testing.T) {
	// No shipped sheet uses alternative paths, so every structural
	// ancestor is required there and the order-question pool is
	// unchanged.
	for _, name := range models.ListSheets() {
		s, err := models.LoadSheetByName(name)
		if err != nil {
			t.Fatal(err)
		}
		g := New(s)
		for _, n := range g.Nodes {
			anc := g.Ancestors(n)
			req := g.Required[n]
			if len(req) != len(anc) {
				t.Errorf("%s: %s has %d required ancestors but %d structural ancestors", name, n, len(req), len(anc))
				continue
			}
			got := append([]string{}, req...)
			sort.Strings(got)
			want := make([]string, 0, len(anc))
			for id := range anc {
				want = append(want, id)
			}
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: Required(%s) = %v, want %v", name, n, got, want)
			}
		}
	}
}
