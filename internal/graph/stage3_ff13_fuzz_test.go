package graph

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

const ff13SmallSheet = `course: test
title: Test Sheet
formulas:
  - id: a
    name: A
    latex: a
  - id: b
    name: B
    latex: b
    derives_from: [a]
  - id: c
    name: C
    latex: c
    derives_from: [b]
  - id: d
    name: D
    latex: d
    alt_derives_from: [[a], [c]]
`

func ff13LoadGraph(t *testing.T, yaml string) *Graph {
	t.Helper()
	s, err := models.Load([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return New(s)
}

// TestStage3Formulaforge13 is the FF-13 regression test: a nil or
// empty sheet builds a defined empty graph instead of panicking,
// empty target sets return an exact empty set, unknown ids are
// errors, and witness errors are deterministic.
func TestStage3Formulaforge13(t *testing.T) {
	// A nil sheet builds as an empty graph.
	var nilSheet *models.Sheet
	g := New(nilSheet)
	if g == nil || g.Sheet == nil {
		t.Fatal("New(nil) did not produce a usable empty graph")
	}
	if len(g.Nodes) != 0 {
		t.Errorf("New(nil): got %d nodes, want 0", len(g.Nodes))
	}

	// An empty sheet has defined answers everywhere.
	empty := New(&models.Sheet{})
	st, err := empty.Stats()
	if err != nil {
		t.Errorf("empty Stats: %v", err)
	} else if st.Nodes != 0 || st.Edges != 0 {
		t.Errorf("empty Stats: %+v, want zero nodes and edges", st)
	}
	if lv, err := empty.Levels(); err != nil || len(lv) != 0 {
		t.Errorf("empty Levels: %v, %v", lv, err)
	}
	if wv, err := empty.Waves(); err != nil {
		t.Errorf("empty Waves: %v", err)
	} else if len(wv) != 1 || len(wv[0]) != 0 {
		t.Errorf("empty Waves: %v, want one empty wave", wv)
	}
	if d, err := empty.Depth(); err != nil || d != 0 {
		t.Errorf("empty Depth: %d, %v", d, err)
	}
	if curve := empty.CoverageCurve(); len(curve) != 1 || curve[0].Fraction != 1.0 {
		t.Errorf("empty CoverageCurve: %v, want [{0 1}]", curve)
	}
	if set := empty.MinMemorizeSet(nil); len(set) != 0 {
		t.Errorf("empty MinMemorizeSet: %v, want empty", set)
	}

	// Empty targets return an exact empty set, on any graph.
	real := ff13LoadGraph(t, ff13SmallSheet)
	for _, gg := range []*Graph{empty, real} {
		set, err := gg.MinMemorizeFor(nil, nil)
		if err != nil {
			t.Errorf("MinMemorizeFor(nil, nil): %v", err)
		}
		if len(set) != 0 {
			t.Errorf("MinMemorizeFor(nil, nil): %v, want empty", set)
		}
		res, err := gg.MinMemorizeForBounded(context.Background(), []string{}, nil, SearchBudget{})
		if err != nil || !res.Exact || res.Proof != ProofOptimal || len(res.Set) != 0 {
			t.Errorf("MinMemorizeForBounded(empty targets): res=%+v err=%v", res, err)
		}
	}

	// Unknown target and prior ids are errors naming the id.
	if _, err := real.MinMemorizeFor([]string{"ghost"}, nil); err == nil {
		t.Error("MinMemorizeFor unknown target: nil error")
	}
	if _, err := real.MinMemorizeFor(nil, []string{"ghost"}); err == nil {
		t.Error("MinMemorizeFor unknown prior: nil error")
	}
	if _, err := real.MinMemorizeFor([]string{"ghost"}, nil); err != nil {
		if _, err2 := real.MinMemorizeFor([]string{"ghost"}, nil); err2 == nil || err.Error() != err2.Error() {
			t.Errorf("unknown target errors differ: %q vs %v", err, err2)
		}
	}

	// A witness that is wrong in several places at once must report
	// the same error every time: the old map-order iteration could
	// name a different bad entry on each call.
	known := map[string]bool{"a": true}
	bad := map[string][]string{
		"d": {"zzz"}, // not a whole path, and zzz is not known
		"c": {"zzz"}, // same for c
		"b": {"zzz"}, // and for b
	}
	var first string
	for i := 0; i < 50; i++ {
		err := real.CheckWitnesses(known, bad)
		if err == nil {
			t.Fatal("CheckWitnesses accepted a witness citing unknown ids")
		}
		if i == 0 {
			first = err.Error()
		} else if err.Error() != first {
			t.Fatalf("CheckWitnesses error changed across calls: %q vs %q", first, err)
		}
	}

	// Seeded pseudo-fuzz over small random DAGs: random targets and
	// priors must never panic, must error exactly on unknown ids,
	// and a returned set must actually derive every target.
	rng := rand.New(rand.NewSource(13))
	for i := 0; i < 200; i++ {
		gg := ff13RandomDAG(rng, 8)
		targets, priors := ff13RandomIDs(rng, gg, 3)
		set, err := gg.MinMemorizeFor(targets, priors)
		if err != nil {
			// The only legitimate error is an unknown id, and the
			// message must name one of the unknown ids supplied.
			unknown := map[string]bool{}
			for _, id := range append(append([]string{}, targets...), priors...) {
				found := false
				for _, n := range gg.Nodes {
					if n == id {
						found = true
					}
				}
				if !found {
					unknown[id] = true
				}
			}
			if len(unknown) == 0 {
				t.Fatalf("iter %d: unexpected error %q for known ids %v / %v", i, err, targets, priors)
			}
			named := false
			for id := range unknown {
				if err.Error() == fmt.Sprintf("unknown formula id: %s", id) || err.Error() == fmt.Sprintf("unknown prior id: %s", id) {
					named = true
				}
			}
			if !named {
				t.Fatalf("iter %d: error %q names none of the unknown ids %v", i, err, unknown)
			}
			continue
		}
		closed := gg.Closure(toSet(append(append([]string{}, priors...), set...)))
		for _, tgt := range targets {
			if !closed[tgt] {
				t.Fatalf("iter %d: set %v does not derive target %s", i, set, tgt)
			}
		}
		// Deterministic: the same search twice returns the same set.
		set2, err2 := gg.MinMemorizeFor(targets, priors)
		if err2 != nil || !reflect.DeepEqual(set, set2) {
			t.Fatalf("iter %d: repeated search differs: %v / %v (%v / %v)", i, set, set2, err, err2)
		}
	}
}

// ff13RandomDAG builds a small random acyclic sheet: node i may only
// derive from earlier nodes, so no cycle is possible.
func ff13RandomDAG(rng *rand.Rand, maxNodes int) *Graph {
	n := 1 + rng.Intn(maxNodes)
	s := &models.Sheet{Course: "fuzz", Title: "Fuzz"}
	for i := 0; i < n; i++ {
		f := models.Formula{ID: fmt.Sprintf("f%d", i), Name: fmt.Sprintf("F%d", i)}
		if i > 0 && rng.Intn(2) == 0 {
			k := 1 + rng.Intn(i)
			seen := map[int]bool{}
			for len(f.DerivesFrom) < k {
				j := rng.Intn(i)
				if !seen[j] {
					seen[j] = true
					f.DerivesFrom = append(f.DerivesFrom, fmt.Sprintf("f%d", j))
				}
			}
		}
		s.Formulas = append(s.Formulas, f)
	}
	loaded, err := models.Load(mustMarshalSheet(s))
	if err != nil {
		panic(err)
	}
	return New(loaded)
}

// mustMarshalSheet renders a Sheet back to YAML for a Load round
// trip. It only ever emits fields Load accepts.
func mustMarshalSheet(s *models.Sheet) []byte {
	out := "course: fuzz\ntitle: Fuzz\nformulas:\n"
	for _, f := range s.Formulas {
		out += fmt.Sprintf("  - id: %s\n    name: %s\n", f.ID, f.Name)
		if len(f.DerivesFrom) > 0 {
			out += "    derives_from: ["
			for i, d := range f.DerivesFrom {
				if i > 0 {
					out += ", "
				}
				out += d
			}
			out += "]\n"
		}
	}
	return []byte(out)
}

// ff13RandomIDs picks random target and prior lists from a graph's
// nodes, sometimes including an unknown id.
func ff13RandomIDs(rng *rand.Rand, g *Graph, max int) (targets, priors []string) {
	pick := func() []string {
		k := rng.Intn(max + 1)
		var out []string
		for i := 0; i < k; i++ {
			if rng.Intn(10) == 0 {
				out = append(out, "ghost")
			} else if len(g.Nodes) > 0 {
				out = append(out, g.Nodes[rng.Intn(len(g.Nodes))])
			}
		}
		return out
	}
	return pick(), pick()
}

// FuzzMinMemorize feeds arbitrary sheet YAML plus target and prior
// ids to the bounded target search. The node cap bounds the
// exponential search, so no input can hang it; unknown ids must
// error deterministically and nothing may panic.
func FuzzMinMemorize(f *testing.F) {
	f.Add([]byte(ff13SmallSheet), "d", "")
	f.Add([]byte(ff13SmallSheet), "ghost", "")
	f.Add([]byte(ff13SmallSheet), "", "")
	f.Add([]byte(""), "a", "")
	f.Add([]byte("formulas:\n  - id: a\n    name: A\n"), "a", "a")
	f.Fuzz(func(t *testing.T, data []byte, target, prior string) {
		if len(data) > 4096 {
			return
		}
		s, err := models.Load(data)
		if err != nil {
			return
		}
		g := New(s)
		var targets, priors []string
		if target != "" {
			targets = []string{target}
		}
		if prior != "" {
			priors = []string{prior}
		}
		budget := SearchBudget{MaxNodes: 500}
		res1, err1 := g.MinMemorizeForBounded(context.Background(), targets, priors, budget)
		res2, err2 := g.MinMemorizeForBounded(context.Background(), targets, priors, budget)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("error nil-ness differs: %v vs %v", err1, err2)
		}
		if err1 != nil && err1.Error() != err2.Error() {
			t.Fatalf("errors differ: %q vs %q", err1, err2)
		}
		if err1 == nil && !reflect.DeepEqual(res1.Set, res2.Set) {
			t.Fatalf("repeated search differs: %v vs %v", res1.Set, res2.Set)
		}
		// A returned set must derive its targets (when the search
		// ran to completion it is exact; a capped search still
		// returns a feasible incumbent).
		if err1 == nil {
			closed := g.Closure(toSet(append(append([]string{}, priors...), res1.Set...)))
			for _, tgt := range targets {
				if !closed[tgt] {
					t.Fatalf("set %v does not derive target %s", res1.Set, tgt)
				}
			}
		}
	})
}
