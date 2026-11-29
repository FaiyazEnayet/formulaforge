// Stage 3 FF-14 benchmarks: the Go benchmark half of the
// performance observability harness.
//
// The research package (internal/research) owns the saved,
// reproducible profile: seeded families, repeated runs, schema,
// baseline artifacts. This file holds the matching `go test -bench`
// benchmarks over the same six family shapes, built here with the
// existing in-package generators (fo6 families, the FF-04
// multi-component generator, and a hand-built chain) rather than
// importing the research package, which would be an import cycle.
// The instances differ from the research package's seeded
// instances, so the numbers are not directly comparable across the
// two halves; the research package's profile is the canonical one.
// Both halves report the standard form (ns/op, B/op, allocs/op)
// and CI measures them on every run.
package graph

import (
	"fmt"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// ff14BenchFamily names one of the six predeclared benchmark
// families. The names match the research package's families.
type ff14BenchFamily string

const (
	ff14SparseChain         ff14BenchFamily = "sparse-chain"
	ff14DenseAND            ff14BenchFamily = "dense-and"
	ff14ORPaths             ff14BenchFamily = "or-paths"
	ff14SharedIntermediates ff14BenchFamily = "shared-intermediates"
	ff14Disconnected        ff14BenchFamily = "disconnected"
	ff14AdversarialTargets  ff14BenchFamily = "adversarial-targets"
)

// ff14BenchFamilies is the full predeclared set, in contract order.
var ff14BenchFamilies = []ff14BenchFamily{
	ff14SparseChain,
	ff14DenseAND,
	ff14ORPaths,
	ff14SharedIntermediates,
	ff14Disconnected,
	ff14AdversarialTargets,
}

// ff14BenchGraph builds a fixed benchmark instance for a family:
// n nodes, seed 14001, the same shape the research harness uses.
// It returns the graph, the known set for closure benchmarks (the
// first half of the nodes in index space, so the closure fires
// paths in every family), and the fixed target and prior
// distributions for the solver benchmarks: the last three nodes as
// targets with no prior knowledge, except the adversarial family,
// whose target set is every node, also with no prior.
func ff14BenchGraph(family ff14BenchFamily, n int) (*Graph, []string, []string, []string) {
	knownOf := func(idOf []string) []string {
		return append([]string{}, idOf[:n/2]...)
	}
	switch family {
	case ff14SparseChain:
		fs := make([]models.Formula, 0, n)
		for i := 0; i < n; i++ {
			f := models.Formula{ID: fmt.Sprintf("c%02d", i), Name: fmt.Sprintf("c%02d", i)}
			if i > 0 {
				f.DerivesFrom = []string{fmt.Sprintf("c%02d", i-1)}
			}
			fs = append(fs, f)
		}
		g := New(&models.Sheet{Course: "T", Title: "FF14-chain", Formulas: fs})
		return g, knownOf(g.Nodes), []string{g.Nodes[n-3], g.Nodes[n-2], g.Nodes[n-1]}, nil
	case ff14DenseAND:
		spec := fo6RandomSpec(14001, n, fo6AndHeavy)
		g, idOf := fo6Graph(spec, 14001)
		return g, knownOf(idOf), []string{g.Nodes[n-3], g.Nodes[n-2], g.Nodes[n-1]}, nil
	case ff14ORPaths:
		spec := fo6RandomSpec(14001, n, fo6OrHeavy)
		g, idOf := fo6Graph(spec, 14001)
		return g, knownOf(idOf), []string{g.Nodes[n-3], g.Nodes[n-2], g.Nodes[n-1]}, nil
	case ff14SharedIntermediates:
		spec := fo6RandomSpec(14001, n, fo6Bottleneck)
		g, idOf := fo6Graph(spec, 14001)
		return g, knownOf(idOf), []string{g.Nodes[n-3], g.Nodes[n-2], g.Nodes[n-1]}, nil
	case ff14Disconnected:
		g := ff04RandomDAG(ff04GenConfig{seed: 14001, n: n, primaryP: 0.4, altP: 0.3, altDensity: 0.35, components: 3})
		return g, knownOf(g.Nodes), []string{g.Nodes[n-3], g.Nodes[n-2], g.Nodes[n-1]}, nil
	case ff14AdversarialTargets:
		spec := fo6RandomSpec(14001, n, fo6DenseMixed)
		g, idOf := fo6Graph(spec, 14001)
		return g, knownOf(idOf), append([]string{}, g.Nodes...), nil
	}
	panic("unknown FF-14 benchmark family " + string(family))
}

// ff14KnownSet is the fixed known set for the closure checks on
// shipped sheets: the first half of the nodes in sheet order. A
// fixed distribution, not a tuned one, chosen so the closure
// actually fires paths on every sheet.
func ff14KnownSet(g *Graph) map[string]bool {
	known := map[string]bool{}
	for i, n := range g.Nodes {
		if i < len(g.Nodes)/2 {
			known[n] = true
		}
	}
	return known
}

func TestStage3Formulaforge14Instrumentation(t *testing.T) {
	// ClosureCounted returns exactly the production closure, with
	// a positive firing count on any graph that derives anything.
	for _, name := range models.ListSheets() {
		g := loadGraph(t, name)
		known := ff14KnownSet(g)
		want := g.Closure(known)
		got, firings := g.ClosureCounted(known)
		if fmt.Sprint(sortedKeys(got)) != fmt.Sprint(sortedKeys(want)) {
			t.Errorf("sheet %s: ClosureCounted = %v, Closure = %v", name, sortedKeys(got), sortedKeys(want))
		}
		if firings <= 0 {
			t.Errorf("sheet %s: ClosureCounted firings = %d, want positive", name, firings)
		}
		if ref := referenceClosure(g, known); fmt.Sprint(sortedKeys(ref)) != fmt.Sprint(sortedKeys(want)) {
			t.Errorf("sheet %s: reference closure disagrees with production closure", name)
		}
	}
	// An empty path fires at once: on a hand-built graph with an
	// empty path for b, the counted closure from an empty known
	// set fires b (and then c through b) even though nothing was
	// known to start with.
	emptyPathGraph := &Graph{
		Nodes: []string{"a", "b", "c"},
		Paths: map[string][][]string{
			"a": {},
			"b": {{}},
			"c": {{"ghost"}, {"b"}},
		},
	}
	if got, firings := emptyPathGraph.ClosureCounted(map[string]bool{}); firings <= 0 || fmt.Sprint(sortedKeys(got)) != "[b c]" {
		t.Errorf("empty-path graph from empty known set: closure = %v firings = %d, want [b c] with positive firings", sortedKeys(got), firings)
	}

	// CoverageCurveCounted returns exactly the production curve,
	// with a positive closure-call count.
	for _, name := range models.ListSheets() {
		g := loadGraph(t, name)
		want := g.CoverageCurve()
		got, calls := g.CoverageCurveCounted()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("sheet %s: CoverageCurveCounted = %v, CoverageCurve = %v", name, got, want)
		}
		if calls <= 0 {
			t.Errorf("sheet %s: CoverageCurveCounted calls = %d, want positive", name, calls)
		}
		// The call count is at least one closure per candidate
		// evaluated: the curve evaluates every unmemorized node at
		// each step, so calls grow with the sheet.
		if calls < len(g.Nodes) {
			t.Errorf("sheet %s: calls = %d for %d nodes, want at least one per node", name, calls, len(g.Nodes))
		}
	}

	// The six benchmark families have the declared shapes.
	for _, family := range ff14BenchFamilies {
		g, _, targets, prior := ff14BenchGraph(family, 12)
		if err := g.AssertAcyclic(); err != nil {
			t.Errorf("family %s: %v", family, err)
		}
		if len(g.Nodes) != 12 {
			t.Errorf("family %s: nodes = %d, want 12", family, len(g.Nodes))
		}
		switch family {
		case ff14SparseChain:
			for _, paths := range g.Paths {
				if len(paths) > 1 {
					t.Errorf("sparse chain: node has %d paths, want at most 1", len(paths))
				}
				for _, p := range paths {
					if len(p) > 1 {
						t.Errorf("sparse chain: path %v has %d members, want at most 1", p, len(p))
					}
				}
			}
		case ff14Disconnected:
			if n := len(ff04Components(g)); n < 2 {
				t.Errorf("disconnected: %d components, want at least 2", n)
			}
		case ff14AdversarialTargets:
			if len(targets) != len(g.Nodes) {
				t.Errorf("adversarial: %d targets for %d nodes, want all nodes", len(targets), len(g.Nodes))
			}
			if len(prior) != 0 {
				t.Errorf("adversarial: prior %v, want empty", prior)
			}
		default:
			if len(targets) != 3 || len(prior) != 0 {
				t.Errorf("family %s: targets = %d prior = %d, want 3 and 0", family, len(targets), len(prior))
			}
		}
		// The solver benchmark inputs are feasible: the targets
		// are derivable from the prior plus the full-sheet set.
		known := toSet(prior)
		for _, m := range g.MinMemorizeSet(prior) {
			known[m] = true
		}
		closed := referenceClosure(g, known)
		for _, tg := range targets {
			if !closed[tg] {
				t.Errorf("family %s: target %s not derivable from prior plus full-sheet set", family, tg)
			}
		}
	}
}

// BenchmarkStage3Formulaforge14Closure benchmarks the closure on
// the six families at n = 28 from the fixed one-third known set.
func BenchmarkStage3Formulaforge14Closure(b *testing.B) {
	for _, family := range ff14BenchFamilies {
		g, knownIDs, _, _ := ff14BenchGraph(family, 28)
		known := toSet(knownIDs)
		b.Run(string(family), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = g.Closure(known)
			}
		})
	}
}

// BenchmarkStage3Formulaforge14CoverageCurve benchmarks the greedy
// coverage curve on the six families at n = 28.
func BenchmarkStage3Formulaforge14CoverageCurve(b *testing.B) {
	for _, family := range ff14BenchFamilies {
		g, _, _, _ := ff14BenchGraph(family, 28)
		b.Run(string(family), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = g.CoverageCurve()
			}
		})
	}
}

// BenchmarkStage3Formulaforge14MinMemorizeFor benchmarks the exact
// solver on the six families at n = 12 with the fixed target and
// prior distributions.
func BenchmarkStage3Formulaforge14MinMemorizeFor(b *testing.B) {
	for _, family := range ff14BenchFamilies {
		g, _, targets, prior := ff14BenchGraph(family, 12)
		b.Run(string(family), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := g.MinMemorizeFor(targets, prior); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkStage3Formulaforge14BoundedSearch benchmarks the bounded
// solver on the adversarial family at n = 16 with the broad target
// set, under a 500-node budget: the worst-case cell.
func BenchmarkStage3Formulaforge14BoundedSearch(b *testing.B) {
	g, _, targets, prior := ff14BenchGraph(ff14AdversarialTargets, 16)
	b.Run(string(ff14AdversarialTargets), func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := g.MinMemorizeForBounded(b.Context(), targets, prior, SearchBudget{MaxNodes: 500}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
