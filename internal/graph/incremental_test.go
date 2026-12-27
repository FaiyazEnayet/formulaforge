package graph

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

func engineSheet(t *testing.T, yaml string) *models.Sheet {
	t.Helper()
	s, err := models.Load([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// assertParity checks the engine state against a full recompute
// from scratch: closure, levels, and witnesses must match exactly.
func assertParity(t *testing.T, e *Engine) {
	t.Helper()
	g := e.Graph()
	known := map[string]bool{}
	for _, id := range e.Known() {
		known[id] = true
	}
	wantClosed := g.Closure(known)
	wantDerivable := []string{}
	for id := range wantClosed {
		wantDerivable = append(wantDerivable, id)
	}
	sort.Strings(wantDerivable)
	if got := e.Derivable(); !reflect.DeepEqual(got, wantDerivable) {
		t.Fatalf("derivable = %v, full recompute = %v", got, wantDerivable)
	}
	levels, err := g.Levels()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range g.Nodes {
		if got, ok := e.Level(id); !ok || got != levels[id] {
			t.Fatalf("level(%s) = %d,%v, full recompute = %d", id, got, ok, levels[id])
		}
	}
	wantWitness := g.Witnesses(known)
	for _, id := range g.Nodes {
		got, ok := e.Witness(id)
		want, wantOK := wantWitness[id]
		if ok != wantOK || (ok && !reflect.DeepEqual(got, want)) {
			t.Fatalf("witness(%s) = %v,%v, full recompute = %v,%v", id, got, ok, want, wantOK)
		}
	}
}

const engineYAML = `
formulas:
  - {id: a, name: A}
  - {id: b, name: B}
  - {id: c, name: C, derives_from: [a, b], alt_derives_from: [[a]]}
  - {id: d, name: D, derives_from: [c]}
  - {id: x, name: X}
  - {id: y, name: Y, derives_from: [x]}
`

// Learning and forgetting re-evaluate only the edited formula's
// dependent cone, and forgetting falls back to an alternative path
// instead of blindly underiving everything downstream.
func TestEngineLearnForgetLocalityAndFallback(t *testing.T) {
	e, err := NewEngine(engineSheet(t, engineYAML), []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	assertParity(t, e)
	if got := e.Derivable(); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("initial derivable = %v", got)
	}

	// Forgetting b: c still derives through its alternative [a]
	// path, so nothing downstream flips, and the x/y chain is
	// never evaluated.
	rep, err := e.Apply(Forget("b"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Affected, []string{"b", "c", "d"}) {
		t.Errorf("affected = %v, want [b c d]", rep.Affected)
	}
	if !reflect.DeepEqual(rep.Changed, []string{"b"}) {
		t.Errorf("changed = %v, want [b]", rep.Changed)
	}
	if w, ok := e.Witness("c"); !ok || !reflect.DeepEqual(w, []string{"a"}) {
		t.Errorf("witness(c) = %v,%v, want [a]", w, ok)
	}
	assertParity(t, e)

	// Forgetting a underives the whole cone.
	rep, err = e.Apply(Forget("a"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Changed, []string{"a", "c", "d"}) {
		t.Errorf("changed = %v, want [a c d]", rep.Changed)
	}
	assertParity(t, e)

	// A no-op edit evaluates nothing.
	rep, err = e.Apply(Forget("a"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Affected) != 0 || len(rep.Changed) != 0 {
		t.Errorf("no-op report = %+v, want no affected or changed", rep)
	}

	// Learning x touches only its own chain.
	rep, err = e.Apply(Learn("x"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Affected, []string{"x", "y"}) {
		t.Errorf("affected = %v, want [x y]", rep.Affected)
	}
	if !reflect.DeepEqual(rep.Changed, []string{"x", "y"}) {
		t.Errorf("changed = %v, want [x y]", rep.Changed)
	}
	assertParity(t, e)
}

// A path edit that would close a cycle is rejected with the cycle
// named in order, and the engine state is exactly as before.
func TestEngineCycleEditRejectedAtomically(t *testing.T) {
	e, err := NewEngine(engineSheet(t, engineYAML), []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	beforeSheet := e.Sheet()
	beforeDerivable := e.Derivable()

	_, err = e.Apply(SetPaths("a", [][]string{{"d"}}))
	if err == nil {
		t.Fatal("cycle edit accepted")
	}
	var cyc *CycleError
	if !errors.As(err, &cyc) {
		t.Fatalf("error = %T %v, want *CycleError", err, err)
	}
	// a is a prerequisite for c, c for d, and the edit would make
	// d a prerequisite for a.
	if !reflect.DeepEqual(cyc.Cycle, []string{"a", "c", "d", "a"}) {
		t.Errorf("cycle = %v, want [a c d a]", cyc.Cycle)
	}
	if !strings.Contains(err.Error(), "a -> c -> d -> a") {
		t.Errorf("error = %q, want the cycle in arrow order", err)
	}
	if !reflect.DeepEqual(e.Derivable(), beforeDerivable) {
		t.Errorf("derivable changed after rejected edit: %v", e.Derivable())
	}
	afterSheet := e.Sheet()
	for i := range beforeSheet.Formulas {
		if !reflect.DeepEqual(beforeSheet.Formulas[i].AllPaths(), afterSheet.Formulas[i].AllPaths()) {
			t.Errorf("formula %s paths changed after rejected edit", beforeSheet.Formulas[i].ID)
		}
	}
	assertParity(t, e)
}

// Every ordering entry point names the cycle, not just AssertAcyclic.
func TestCycleErrorNamesCycleEverywhere(t *testing.T) {
	s := engineSheet(t, `
formulas:
  - {id: a, name: A, derives_from: [c]}
  - {id: b, name: B, derives_from: [a]}
  - {id: c, name: C, derives_from: [b]}
`)
	g := New(s)
	if got := g.FindCycle(); !reflect.DeepEqual(got, []string{"a", "b", "c", "a"}) {
		t.Fatalf("FindCycle = %v, want [a b c a]", got)
	}
	for name, err := range map[string]error{
		"AssertAcyclic": g.AssertAcyclic(),
		"TopoOrder":     errOf(g.TopoOrder()),
		"Levels":        errOf(g.Levels()),
		"Waves":         errOf(g.Waves()),
		"Depth":         errOf(g.Depth()),
		"Stats":         errOf(g.Stats()),
	} {
		var cyc *CycleError
		if !errors.As(err, &cyc) {
			t.Errorf("%s error = %v, want *CycleError", name, err)
			continue
		}
		if !strings.Contains(err.Error(), "a -> b -> c -> a") {
			t.Errorf("%s error = %q, want cycle named in order", name, err)
		}
	}
	if _, err := NewEngine(s, nil); err == nil || !strings.Contains(err.Error(), "a -> b -> c -> a") {
		t.Errorf("NewEngine error = %v, want named cycle", err)
	}
}

func errOf[T any](_ T, err error) error { return err }

// SetPaths preserves unreviewed paths: replacing the certified
// paths can never silently certify a derivation under review.
func TestEngineSetPathsPreservesUnreviewed(t *testing.T) {
	s := engineSheet(t, `
formulas:
  - {id: a, name: A}
  - {id: b, name: B}
  - id: c
    name: C
    derives_from: [a]
    alt_derives_from: [[b]]
    derivation_rules:
      - {statement: "c from a", status: reviewed}
      - {statement: "c from b", status: unreviewed}
`)
	e, err := NewEngine(s, []string{"b"})
	if err != nil {
		t.Fatal(err)
	}
	if e.IsDerivable("c") {
		t.Fatal("c derivable through unreviewed path")
	}
	// Restating the unreviewed path as certified is refused: the
	// sheet would hold the same path twice, which loading rejects.
	// The fix is to review the path, not restate it.
	if _, err := e.Apply(SetPaths("c", [][]string{{"b"}})); err == nil ||
		!strings.Contains(err.Error(), "under review") {
		t.Fatalf("restating unreviewed path error = %v", err)
	}
	if e.IsDerivable("c") {
		t.Fatal("c derivable after rejected restatement")
	}
	// A different certified path replaces the old one and keeps
	// the unreviewed path and its rule attached.
	if _, err := e.Apply(SetPaths("c", [][]string{{"a", "b"}})); err != nil {
		t.Fatal(err)
	}
	f, _ := e.Sheet().ByID("c")
	if got := f.UncertifiedPaths(); !reflect.DeepEqual(got, [][]string{{"b"}}) {
		t.Errorf("unreviewed paths = %v, want [[b]] preserved", got)
	}
	if e.IsDerivable("c") {
		t.Error("c derivable without a")
	}
	assertParity(t, e)

	// Clearing certified paths leaves only the unreviewed one.
	if _, err := e.Apply(SetPaths("c", nil)); err != nil {
		t.Fatal(err)
	}
	f, _ = e.Sheet().ByID("c")
	if got := f.CertifiedPaths(); len(got) != 0 {
		t.Errorf("certified paths = %v, want none", got)
	}
	if got := f.UncertifiedPaths(); !reflect.DeepEqual(got, [][]string{{"b"}}) {
		t.Errorf("unreviewed paths = %v, want [[b]] preserved", got)
	}
	if e.IsDerivable("c") {
		t.Error("c derivable with only an unreviewed path")
	}
	assertParity(t, e)
}

func TestEngineAddRemove(t *testing.T) {
	e, err := NewEngine(engineSheet(t, engineYAML), []string{"a", "x"})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e.Apply(AddFormula(models.Formula{
		ID: "z", Name: "Z", DerivesFrom: []string{"y"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Affected, []string{"z"}) {
		t.Errorf("add affected = %v, want [z]", rep.Affected)
	}
	if !e.IsDerivable("z") {
		t.Error("z not derivable from known x through y")
	}
	assertParity(t, e)

	if _, err := e.Apply(AddFormula(models.Formula{ID: "z"})); err == nil {
		t.Error("duplicate add accepted")
	}
	if _, err := e.Apply(AddFormula(models.Formula{ID: "w", DerivesFrom: []string{"ghost"}})); err == nil {
		t.Error("add with unknown prerequisite accepted")
	}
	if _, err := e.Apply(RemoveFormula("y")); err == nil || !strings.Contains(err.Error(), "z") {
		t.Errorf("remove referenced y error = %v, want it to name z", err)
	}
	rep, err = e.Apply(RemoveFormula("z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Affected) != 0 || !reflect.DeepEqual(rep.Changed, []string{"z"}) {
		t.Errorf("remove report = %+v, want no affected, changed [z]", rep)
	}
	// Removing a known formula forgets it too.
	if _, err := e.Apply(RemoveFormula("x")); err == nil {
		t.Error("remove x accepted while y depends on it")
	}
	if _, err := e.Apply(RemoveFormula("y")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Apply(RemoveFormula("x")); err != nil {
		t.Fatal(err)
	}
	for _, id := range e.Known() {
		if id == "x" {
			t.Error("x still known after removal")
		}
	}
	assertParity(t, e)
}

func TestEngineValidation(t *testing.T) {
	s := engineSheet(t, engineYAML)
	if _, err := NewEngine(s, []string{"ghost"}); err == nil {
		t.Error("unknown known id accepted")
	}
	if _, err := NewEngine(nil, nil); err == nil {
		t.Error("nil sheet accepted")
	}
	// A sheet assembled in code gets load-grade validation.
	bad := &models.Sheet{Formulas: []models.Formula{
		{ID: "a", DerivesFrom: []string{"ghost"}},
	}}
	if _, err := NewEngine(bad, nil); err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("ghost prerequisite error = %v", err)
	}
	dup := &models.Sheet{Formulas: []models.Formula{{ID: "a"}, {ID: "a"}}}
	if _, err := NewEngine(dup, nil); err == nil {
		t.Error("duplicate ids accepted")
	}
	e, err := NewEngine(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []Edit{
		Learn("ghost"),
		Forget("ghost"),
		SetPaths("ghost", nil),
		SetPaths("a", [][]string{{"a"}}),
		SetPaths("a", [][]string{{"ghost"}}),
		SetPaths("a", [][]string{{"b", "b"}}),
		SetPaths("a", [][]string{{"b"}, {"b"}}),
		SetPaths("a", [][]string{{}}),
		RemoveFormula("ghost"),
		{Kind: "bogus", ID: "a"},
	} {
		if _, err := e.Apply(edit); err == nil {
			t.Errorf("edit %v accepted, want error", edit)
		}
	}
	assertParity(t, e)
	// The caller's sheet is never mutated by edits.
	if _, err := e.Apply(SetPaths("d", [][]string{{"a"}})); err != nil {
		t.Fatal(err)
	}
	f, _ := s.ByID("d")
	if !reflect.DeepEqual(f.DerivesFrom, []string{"c"}) {
		t.Errorf("caller sheet mutated: d derives from %v", f.DerivesFrom)
	}
}

// Randomized edit sequences: after every edit the incremental
// state must equal a full recompute, the affected set must stay
// inside the edited formula's dependent cone, and Changed must be
// exactly the derivability flips.
func TestEngineRandomizedParity(t *testing.T) {
	rng := rand.New(rand.NewSource(20261227))
	for trial := 0; trial < 60; trial++ {
		n := 10
		formulas := make([]models.Formula, n)
		for i := 0; i < n; i++ {
			f := models.Formula{ID: fmt.Sprintf("f%d", i), Name: fmt.Sprintf("F%d", i)}
			if i > 0 && rng.Intn(4) > 0 {
				f.DerivesFrom = randomSubset(rng, i)
				if rng.Intn(3) == 0 {
					alt := randomSubset(rng, i)
					if !reflect.DeepEqual(alt, f.DerivesFrom) {
						f.AltDerivesFrom = [][]string{alt}
					}
				}
			}
			formulas[i] = f
		}
		e, err := NewEngine(&models.Sheet{Formulas: formulas}, nil)
		if err != nil {
			t.Fatalf("trial %d: %v", trial, err)
		}
		for step := 0; step < 40; step++ {
			id := fmt.Sprintf("f%d", rng.Intn(n))
			var edit Edit
			switch rng.Intn(4) {
			case 0:
				edit = Learn(id)
			case 1:
				edit = Forget(id)
			case 2:
				idx := int(id[1] - '0')
				if idx == 0 || rng.Intn(4) == 0 {
					edit = SetPaths(id, nil)
				} else {
					paths := [][]string{randomSubset(rng, idx)}
					if rng.Intn(3) == 0 {
						alt := randomSubset(rng, idx)
						if !reflect.DeepEqual(alt, paths[0]) {
							paths = append(paths, alt)
						}
					}
					edit = SetPaths(id, paths)
				}
			case 3:
				// A path from a later formula may close a cycle;
				// either outcome must leave parity intact.
				other := fmt.Sprintf("f%d", rng.Intn(n))
				if other == id {
					continue
				}
				edit = SetPaths(id, [][]string{{other}})
			}
			before := map[string]bool{}
			for _, d := range e.Derivable() {
				before[d] = true
			}
			rep, err := e.Apply(edit)
			if err != nil {
				var cyc *CycleError
				if !errors.As(err, &cyc) {
					t.Fatalf("trial %d step %d edit %v: unexpected error %v", trial, step, edit, err)
				}
				if got := e.Derivable(); len(got) != len(before) {
					t.Fatalf("trial %d step %d: rejected edit changed derivable", trial, step)
				}
				assertParity(t, e)
				continue
			}
			// Affected stays inside the dependent cone of the
			// edited formula in the post-edit graph.
			g := e.Graph()
			cone := g.Descendants(id)
			cone[id] = true
			for _, a := range rep.Affected {
				if !cone[a] {
					t.Fatalf("trial %d step %d edit %v: affected %s outside cone", trial, step, edit, a)
				}
			}
			after := map[string]bool{}
			for _, d := range e.Derivable() {
				after[d] = true
			}
			var wantChanged []string
			for _, a := range rep.Affected {
				if before[a] != after[a] {
					wantChanged = append(wantChanged, a)
				}
			}
			if len(wantChanged) == 0 {
				wantChanged = []string{}
			}
			if !reflect.DeepEqual(rep.Changed, wantChanged) {
				t.Fatalf("trial %d step %d edit %v: changed = %v, want %v", trial, step, edit, rep.Changed, wantChanged)
			}
			assertParity(t, e)
		}
	}
}

func randomSubset(rng *rand.Rand, below int) []string {
	var out []string
	for i := 0; i < below; i++ {
		if rng.Intn(3) == 0 {
			out = append(out, fmt.Sprintf("f%d", i))
		}
	}
	if len(out) == 0 {
		out = []string{fmt.Sprintf("f%d", rng.Intn(below))}
	}
	return out
}
