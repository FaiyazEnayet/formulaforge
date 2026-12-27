package models

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Duplicated members, paths, conceptual links, and tags used to
// load silently: the graph stored a path like [a a], witnesses
// cited a prerequisite twice, and a mistyped second member vanished
// without a trace. Loading now rejects each duplicate by name.
func TestLoadRejectsDuplicates(t *testing.T) {
	cases := map[string]string{
		"member twice in one path": `
formulas:
  - {id: a, name: A}
  - {id: b, name: B, derives_from: [a, a]}
`,
		"same path twice": `
formulas:
  - {id: a, name: A}
  - {id: b, name: B, derives_from: [a], alt_derives_from: [[a]]}
`,
		"same path set in another order": `
formulas:
  - {id: a, name: A}
  - {id: b, name: B}
  - {id: c, name: C, derives_from: [a, b], alt_derives_from: [[b, a]]}
`,
		"conceptual prerequisite twice": `
formulas:
  - {id: a, name: A}
  - {id: b, name: B, conceptual_prerequisites: [a, a]}
`,
		"tag twice": `
formulas:
  - {id: a, name: A, tags: [core, core]}
`,
		"empty tag": `
formulas:
  - {id: a, name: A, tags: [core, "  "]}
`,
	}
	for name, yaml := range cases {
		if _, err := Load([]byte(yaml)); err == nil {
			t.Errorf("%s: loaded, want duplicate rejection", name)
		} else if !strings.Contains(err.Error(), "twice") &&
			!strings.Contains(err.Error(), "repeats") &&
			!strings.Contains(err.Error(), "empty tag") {
			t.Errorf("%s: error = %v, want it to name the duplicate", name, err)
		}
	}
}

// An id with whitespace or a command line separator used to load
// and then be impossible to name in --prior, --target, or an edit
// spec, or parse as two ids. Such ids are rejected at load, while
// ordinary punctuation like a section number stays allowed.
func TestLoadRejectsUnnameableIDs(t *testing.T) {
	for _, id := range []string{"a b", " a", "a ", "a,b", "a;b", "a:b", "a=b", "a\tb"} {
		yaml := fmt.Sprintf("formulas:\n  - {id: %q, name: A}\n", id)
		if _, err := Load([]byte(yaml)); err == nil {
			t.Errorf("id %q loaded, want rejection", id)
		}
	}
	s, err := Load([]byte("formulas:\n  - {id: '3.2', name: A}\n  - {id: 'thm-1_a', name: B, derives_from: ['3.2']}\n"))
	if err != nil {
		t.Fatalf("section numbered id rejected: %v", err)
	}
	if _, err := s.ByID("3.2"); err != nil {
		t.Fatal(err)
	}
}

// The conceptual cycle error names the cycle in order, with the
// direction stated, matching the derivation cycle error.
func TestConceptualCycleNamesOrder(t *testing.T) {
	_, err := Load([]byte(`
formulas:
  - {id: a, name: A, conceptual_prerequisites: [b]}
  - {id: b, name: B, conceptual_prerequisites: [c]}
  - {id: c, name: C, conceptual_prerequisites: [a]}
`))
	if err == nil || !strings.Contains(err.Error(), "a -> b -> c -> a") {
		t.Fatalf("error = %v, want cycle named in order", err)
	}
}

// A long conceptual chain loads without recursion limits.
func TestLoadLongConceptualChain(t *testing.T) {
	var b strings.Builder
	b.WriteString("formulas:\n")
	const n = 20000
	for i := 0; i < n; i++ {
		if i == 0 {
			fmt.Fprintf(&b, "  - {id: f%d, name: F%d}\n", i, i)
		} else {
			fmt.Fprintf(&b, "  - {id: f%d, name: F%d, conceptual_prerequisites: [f%d]}\n", i, i, i-1)
		}
	}
	if _, err := Load([]byte(b.String())); err != nil {
		t.Fatal(err)
	}
}

// Clone is a deep copy: editing the clone never reaches the
// original, and the clone's id index points at its own formulas.
func TestSheetCloneIsDeep(t *testing.T) {
	s, err := Load([]byte(`
formulas:
  - {id: a, name: A, tags: [core]}
  - {id: b, name: B, derives_from: [a], alt_derives_from: [[a]]}
`))
	if err == nil {
		t.Fatal("fixture unexpectedly loads: duplicate path")
	}
	s, err = Load([]byte(`
formulas:
  - {id: a, name: A, tags: [core]}
  - {id: c, name: C}
  - {id: b, name: B, derives_from: [a], alt_derives_from: [[c]]}
`))
	if err != nil {
		t.Fatal(err)
	}
	clone := s.Clone()
	cb, _ := clone.ByID("b")
	cb.DerivesFrom[0] = "c"
	cb.AltDerivesFrom[0][0] = "a"
	ca, _ := clone.ByID("a")
	ca.Tags[0] = "changed"
	ob, _ := s.ByID("b")
	if !reflect.DeepEqual(ob.DerivesFrom, []string{"a"}) ||
		!reflect.DeepEqual(ob.AltDerivesFrom, [][]string{{"c"}}) {
		t.Errorf("original mutated through clone: %v %v", ob.DerivesFrom, ob.AltDerivesFrom)
	}
	oa, _ := s.ByID("a")
	if oa.Tags[0] != "core" {
		t.Errorf("original tags mutated through clone: %v", oa.Tags)
	}
	var nilSheet *Sheet
	if nilSheet.Clone() != nil {
		t.Error("nil sheet clone is not nil")
	}
}
