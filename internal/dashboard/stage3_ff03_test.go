// Stage 3 FF-03 dashboard check: the node payload carries the
// grouped alternative derivation paths, so the explorer can show
// the OR between alternatives instead of flattening the union into
// one mandatory list, and it marks roots only where no derivation
// path exists at all. The detail panel renders the grouped paths;
// regenerating the built docs/dashboard.html is a separate owner step.
package dashboard

import (
	"reflect"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

const stage3FF03DashboardFixture = `
course: TEST
title: FF-03 fixture sheet
description: alternative paths fixture
formulas:
  - id: a
    name: Alpha
    topic: Basics
    latex: a
  - id: b
    name: Beta
    topic: Basics
    latex: b
  - id: c
    name: Gamma
    topic: Basics
    latex: c
    derives_from: [a]
    alt_derives_from: [[b]]
  - id: d
    name: Delta
    topic: Basics
    latex: d
    derives_from: [a, b]
    alt_derives_from: [[c]]
    conceptual_prerequisites: [a]
  - id: e
    name: Epsilon
    topic: Basics
    latex: e
    alt_derives_from: [[a]]
  - id: f
    name: Zeta
    topic: Basics
    latex: f
    derives_from: [a]
    derivation_rules:
      - {statement: "f follows from a", status: unreviewed}
`

func TestStage3Formulaforge03DashboardPayload(t *testing.T) {
	s, err := models.Load([]byte(stage3FF03DashboardFixture))
	if err != nil {
		t.Fatal(err)
	}
	p, err := payloadFor(s)
	if err != nil {
		t.Fatal(err)
	}
	// c keeps its two alternative paths grouped, in source order.
	c := p.Nodes["c"]
	if want := [][]string{{"a"}, {"b"}}; !reflect.DeepEqual(c.Paths, want) {
		t.Errorf("c paths = %v, want %v", c.Paths, want)
	}
	if c.IsRoot {
		t.Error("c has derivation paths but is_root is true")
	}
	// The union in Prereqs is still there for the graph edges.
	if want := []string{"a", "b"}; !reflect.DeepEqual(c.Prereqs, want) {
		t.Errorf("c prereqs (union) = %v, want %v", c.Prereqs, want)
	}
	// d keeps both paths grouped; the concept link stays separate.
	d := p.Nodes["d"]
	if want := [][]string{{"a", "b"}, {"c"}}; !reflect.DeepEqual(d.Paths, want) {
		t.Errorf("d paths = %v, want %v", d.Paths, want)
	}
	if want := []string{"a"}; !reflect.DeepEqual(d.ConceptualPrereqs, want) {
		t.Errorf("d conceptual_prereqs = %v, want %v", d.ConceptualPrereqs, want)
	}
	// e is alternative-only: one path, not a root.
	e := p.Nodes["e"]
	if want := [][]string{{"a"}}; !reflect.DeepEqual(e.Paths, want) {
		t.Errorf("e paths = %v, want %v", e.Paths, want)
	}
	if e.IsRoot {
		t.Error("e derives from [a] through an alternative path only, but is_root is true")
	}
	// f has only an unreviewed path: no certified path, but not a
	// root either, since a derivation path exists.
	f := p.Nodes["f"]
	if len(f.Paths) != 0 {
		t.Errorf("f paths = %v, want none", f.Paths)
	}
	if want := [][]string{{"a"}}; !reflect.DeepEqual(f.UnreviewedPaths, want) {
		t.Errorf("f unreviewed_paths = %v, want %v", f.UnreviewedPaths, want)
	}
	if f.IsRoot {
		t.Error("f has a derivation path (under review) but is_root is true")
	}
	if !f.Unreviewed {
		t.Error("f has an unreviewed derivation but unreviewed is false")
	}
	// a and b are true roots with no paths at all.
	for _, id := range []string{"a", "b"} {
		n := p.Nodes[id]
		if !n.IsRoot {
			t.Errorf("%s has no paths but is_root is false", id)
		}
		if len(n.Paths) != 0 {
			t.Errorf("%s paths = %v, want none", id, n.Paths)
		}
	}
}
