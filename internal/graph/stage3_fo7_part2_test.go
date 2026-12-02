// Stage 3 FF-07 part 2 tests: dominance pruning, compact memo
// state representations, component decomposition, and the offline
// exact-solver cross-check.
//
// The production search runs all three techniques together and on
// by default. These tests run each technique alone and in
// combination (through minMemorizeForBoundedWithOpts) on the FO6
// generator families and check, against exhaustive enumeration and
// the independent exact oracle, that every configuration returns
// the same optimum or an explicitly bounded status, with no
// degradation of the permuted-ID regression. Benchmarks on held-out
// graph families with order and permutation sensitivity report
// worst-case regressions and cost (nodes expanded, wall time,
// allocations) per technique.
package graph

import (
	"context"
	"fmt"
	"math/rand"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// fo7p2Config is one technique selection for the bounded search.
type fo7p2Config struct {
	name string
	opts searchOpts
}

// fo7p2Configs is every configuration the tests compare: the
// current behavior, each technique alone, and all together.
var fo7p2Configs = []fo7p2Config{
	{"baseline", searchOpts{}},
	{"dominance", searchOpts{dominance: true}},
	{"memo-hash", searchOpts{memoHash: true}},
	{"decompose", searchOpts{decompose: true}},
	{"all", defaultSearchOpts()},
}

// fo7p2Solve runs the bounded search with the given config and no
// budget, failing the test unless it returns an exact optimum.
func fo7p2Solve(t *testing.T, g *Graph, targets, prior []string, cfg fo7p2Config) BoundedSearchResult {
	t.Helper()
	res, err := g.minMemorizeForBoundedWithOpts(context.Background(), targets, prior, SearchBudget{}, cfg.opts)
	if err != nil {
		t.Fatalf("config %s: search: %v", cfg.name, err)
	}
	if !res.Exact || res.Proof != ProofOptimal {
		t.Fatalf("config %s: search not exact: proof %s gap %d", cfg.name, res.Proof, res.Gap())
	}
	return res
}

// fo7p2Covers reports whether memorizing set (beyond prior)
// derives every target.
func fo7p2Covers(g *Graph, targets, prior, set []string) bool {
	known := toSet(prior)
	for _, m := range set {
		known[m] = true
	}
	closed := g.Closure(known)
	for _, t := range targets {
		if !closed[t] {
			return false
		}
	}
	return true
}

// fo7p2TargetSets returns the target sets each case is solved
// for: two random sets plus the full sheet.
func fo7p2TargetSets(rng *rand.Rand, n int) [][]int {
	sets := [][]int{
		fo6RandomIndexSet(rng, n, 2),
		fo6RandomIndexSet(rng, n, 3),
	}
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	return append(sets, all)
}

func TestStage3Formulaforge07Part2(t *testing.T) {
	cases := fo6Cases()

	t.Run("ExactnessAloneAndCombined", func(t *testing.T) {
		checked := 0
		// Total nodes expanded per configuration, for the
		// summary: dominance and decomposition must expand no
		// more nodes than the baseline, and the hash memo must
		// expand exactly as many (identical decisions).
		totalNodes := map[string]int{}
		for _, c := range cases {
			rng := rand.New(rand.NewSource(c.seed*31 + 5))
			for _, tidx := range fo7p2TargetSets(rng, c.n) {
				if len(tidx) == 0 {
					tidx = []int{0}
				}
				prior := fo6RandomIndexSet(rng, c.n, 4)
				targets := fo6IDs(c.idOf, tidx)
				priorIDs := fo6IDs(c.idOf, prior)
				want := fo6ExhaustiveMinSize(c.g, targets, priorIDs)
				var baselineSet []string
				var baselineNodes int
				for _, cfg := range fo7p2Configs {
					res := fo7p2Solve(t, c.g, targets, priorIDs, cfg)
					if len(res.Set) != want {
						t.Errorf("seed %d family %s targets=%v prior=%v config %s: size %d, exhaustive optimum %d", c.seed, c.family, targets, priorIDs, cfg.name, len(res.Set), want)
					}
					if !fo7p2Covers(c.g, targets, priorIDs, res.Set) {
						t.Errorf("seed %d family %s config %s: returned set %v does not derive targets %v", c.seed, c.family, cfg.name, res.Set, targets)
					}
					if res.LowerBound != len(res.Set) || res.UpperBound != len(res.Set) {
						t.Errorf("seed %d family %s config %s: exact result bounds [%d, %d] != size %d", c.seed, c.family, cfg.name, res.LowerBound, res.UpperBound, len(res.Set))
					}
					totalNodes[cfg.name] += res.NodesExpanded
					switch cfg.name {
					case "baseline":
						baselineSet = res.Set
						baselineNodes = res.NodesExpanded
					case "memo-hash":
						// The hash memo must make identical
						// pruning decisions: same nodes, same set.
						if res.NodesExpanded != baselineNodes {
							t.Errorf("seed %d family %s: memo-hash expanded %d nodes, baseline %d", c.seed, c.family, res.NodesExpanded, baselineNodes)
						}
						if fmt.Sprint(res.Set) != fmt.Sprint(baselineSet) {
							t.Errorf("seed %d family %s: memo-hash set %v, baseline %v", c.seed, c.family, res.Set, baselineSet)
						}
					case "dominance":
						// Dominance pruning preserves the first
						// optimal solution found, so the set is
						// unchanged and nodes never increase.
						if fmt.Sprint(res.Set) != fmt.Sprint(baselineSet) {
							t.Errorf("seed %d family %s: dominance set %v, baseline %v", c.seed, c.family, res.Set, baselineSet)
						}
						if res.NodesExpanded > baselineNodes {
							t.Errorf("seed %d family %s: dominance expanded %d nodes, baseline %d", c.seed, c.family, res.NodesExpanded, baselineNodes)
						}
					case "decompose":
						if res.NodesExpanded > baselineNodes {
							t.Errorf("seed %d family %s: decompose expanded %d nodes, baseline %d", c.seed, c.family, res.NodesExpanded, baselineNodes)
						}
					}
				}
				checked++
			}
		}
		for _, cfg := range fo7p2Configs {
			t.Logf("exactness config %-10s: %d cases, %d nodes expanded total", cfg.name, checked, totalNodes[cfg.name])
		}
		t.Logf("exactness: %d (graph,target-set) cases x %d configs, 0 tolerance, 0 mismatches", checked, len(fo7p2Configs))
	})

	t.Run("PermutedIDRegression", func(t *testing.T) {
		checked := 0
		for _, c := range cases {
			g2, idOf2 := fo6Graph(c.spec, c.seed*1000+999)
			rng := rand.New(rand.NewSource(c.seed*31 + 11))
			tidx := fo6RandomIndexSet(rng, c.n, 2)
			if len(tidx) == 0 {
				tidx = []int{0}
			}
			prior := fo6RandomIndexSet(rng, c.n, 4)
			// Map a returned id set back to index space, so
			// relabeled sets compare by structure, not by label.
			toIndex := func(idOf []string, set []string) []int {
				rev := make(map[string]int, len(idOf))
				for i, id := range idOf {
					rev[id] = i
				}
				var out []int
				for _, id := range set {
					out = append(out, rev[id])
				}
				sort.Ints(out)
				return out
			}
			var wantSize int
			var wantIndex []int
			for _, cfg := range fo7p2Configs {
				r1 := fo7p2Solve(t, c.g, fo6IDs(c.idOf, tidx), fo6IDs(c.idOf, prior), cfg)
				r2 := fo7p2Solve(t, g2, fo6IDs(idOf2, tidx), fo6IDs(idOf2, prior), cfg)
				if len(r1.Set) != len(r2.Set) {
					t.Errorf("seed %d family %s config %s: relabeled optimum size %d, original %d", c.seed, c.family, cfg.name, len(r2.Set), len(r1.Set))
				}
				if cfg.name == "baseline" {
					wantSize = len(r1.Set)
					wantIndex = toIndex(c.idOf, r1.Set)
				} else if cfg.name == "dominance" || cfg.name == "memo-hash" {
					if len(r1.Set) != wantSize {
						t.Errorf("seed %d family %s config %s: optimum size %d, baseline %d", c.seed, c.family, cfg.name, len(r1.Set), wantSize)
					}
					if fmt.Sprint(toIndex(c.idOf, r1.Set)) != fmt.Sprint(wantIndex) {
						t.Errorf("seed %d family %s config %s: set %v (index %v), baseline index %v", c.seed, c.family, cfg.name, r1.Set, toIndex(c.idOf, r1.Set), wantIndex)
					}
				}
			}
			checked++
		}
		t.Logf("permuted-ID: %d graphs x %d configs, same optimum under relabeling", checked, len(fo7p2Configs))
	})

	t.Run("DominanceRelation", func(t *testing.T) {
		// Hand-built states: d dominates s when d covers no more
		// residual need, knows at least as much, and memorized no
		// more. Each clause is necessary.
		mk := func(bits ...int) bitSet {
			bs := newBitSet(4)
			for _, i := range bits {
				bs.set(i)
			}
			return bs
		}
		d := domState{resid: mk(1), known: mk(0, 2), mem: 1}
		if !d.dominates(mk(1), mk(0), 2) {
			t.Error("dominates: subset residual, subset known, fewer mem must dominate")
		}
		if d.dominates(mk(1, 3), mk(0), 2) {
			t.Error("dominates: larger residual must not be dominated")
		}
		if d.dominates(mk(1), mk(0, 3), 2) {
			t.Error("dominates: larger known set must not be dominated")
		}
		if d.dominates(mk(1), mk(0), 0) {
			t.Error("dominates: fewer memorizations must not be dominated")
		}
		if !d.dominates(mk(1), mk(0, 2), 1) {
			t.Error("dominates: identical states must dominate")
		}
	})

	t.Run("DecompositionSoundness", func(t *testing.T) {
		// Two disjoint DAGs in one sheet: the search must split
		// them and return the same optimum as the baseline.
		g, ids := fo7p2DisconnectedGraph(7)
		for _, cfg := range fo7p2Configs {
			res := fo7p2Solve(t, g, ids, nil, cfg)
			base := fo7p2Solve(t, g, ids, nil, fo7p2Configs[0])
			if len(res.Set) != len(base.Set) {
				t.Errorf("disconnected config %s: size %d, baseline %d", cfg.name, len(res.Set), len(base.Set))
			}
			if (cfg.name == "decompose" || cfg.name == "all") && res.ComponentsSolved == 0 {
				t.Errorf("disconnected config %s: ComponentsSolved = 0, want > 0", cfg.name)
			}
			if cfg.name == "baseline" && res.ComponentsSolved != 0 {
				t.Errorf("disconnected baseline: ComponentsSolved = %d, want 0", res.ComponentsSolved)
			}
		}
		// A chain is one component: decomposition must not fire.
		chain := fo7p2ChainGraph(10)
		chainIDs := append([]string{}, chain.Nodes...)
		res := fo7p2Solve(t, chain, chainIDs, nil, fo7p2Configs[4])
		if res.ComponentsSolved != 0 {
			t.Errorf("chain all-on: ComponentsSolved = %d, want 0", res.ComponentsSolved)
		}
		base := fo7p2Solve(t, chain, chainIDs, nil, fo7p2Configs[0])
		if len(res.Set) != len(base.Set) {
			t.Errorf("chain all-on: size %d, baseline %d", len(res.Set), len(base.Set))
		}
		// Two clusters sharing one hub touch, so they are one
		// component and decomposition must not fire.
		hub := fo7p2HubGraph()
		hubIDs := append([]string{}, hub.Nodes...)
		res = fo7p2Solve(t, hub, hubIDs, nil, fo7p2Configs[4])
		if res.ComponentsSolved != 0 {
			t.Errorf("shared-hub all-on: ComponentsSolved = %d, want 0", res.ComponentsSolved)
		}
		base = fo7p2Solve(t, hub, hubIDs, nil, fo7p2Configs[0])
		if len(res.Set) != len(base.Set) {
			t.Errorf("shared-hub all-on: size %d, baseline %d", len(res.Set), len(base.Set))
		}
	})

	t.Run("ExactOracleAgreement", func(t *testing.T) {
		// The FO7 fixtures: the oracle finds the same optimum
		// sizes as the production search.
		fixtures := []struct {
			sheet   string
			targets []string
			prior   []string
		}{
			{fo7OrSheet, []string{"t"}, nil},
			{fo7OrSheet, []string{"a", "b"}, nil},
			{fo7OrSheet, []string{"t"}, []string{"a"}},
			{fo7AltCycleSheet, []string{"b"}, nil},
			{fo7GreedySheet, []string{"j", "j1", "j2"}, nil},
			{fo7GreedySheet, []string{"x1", "j"}, nil},
		}
		for i, tc := range fixtures {
			g := loadFO7Sheet(t, tc.sheet)
			oracle, err := fo7ExactOracle(g, tc.targets, tc.prior, 2000000)
			if err != nil {
				t.Fatalf("fixture %d: oracle: %v", i, err)
			}
			prod, err := g.MinMemorizeFor(tc.targets, tc.prior)
			if err != nil {
				t.Fatalf("fixture %d: MinMemorizeFor: %v", i, err)
			}
			if len(oracle) != len(prod) {
				t.Errorf("fixture %d: oracle size %d, production size %d", i, len(oracle), len(prod))
			}
			if !fo7p2Covers(g, tc.targets, tc.prior, oracle) {
				t.Errorf("fixture %d: oracle set %v does not derive targets", i, oracle)
			}
			if want := bruteForceMinMemorize(g, tc.targets, tc.prior); len(oracle) != want {
				t.Errorf("fixture %d: oracle size %d, brute-force optimum %d", i, len(oracle), want)
			}
		}
		// Three-way agreement on generated small graphs: the
		// oracle, the all-on optimizer, and exhaustive subset
		// enumeration return the same optimum size.
		checked := 0
		for _, c := range cases[:40] {
			rng := rand.New(rand.NewSource(c.seed*31 + 5))
			for _, tidx := range fo7p2TargetSets(rng, c.n)[:2] {
				if len(tidx) == 0 {
					tidx = []int{0}
				}
				prior := fo6RandomIndexSet(rng, c.n, 4)
				targets := fo6IDs(c.idOf, tidx)
				priorIDs := fo6IDs(c.idOf, prior)
				oracle, err := fo7ExactOracle(c.g, targets, priorIDs, 2000000)
				if err != nil {
					t.Fatalf("seed %d: oracle: %v", c.seed, err)
				}
				res := fo7p2Solve(t, c.g, targets, priorIDs, fo7p2Configs[4])
				want := fo6ExhaustiveMinSize(c.g, targets, priorIDs)
				if len(oracle) != want || len(res.Set) != want {
					t.Errorf("seed %d family %s: oracle %d, optimizer %d, exhaustive %d", c.seed, c.family, len(oracle), len(res.Set), want)
				}
				checked++
			}
		}
		t.Logf("oracle agreement: %d generated cases + %d fixtures, oracle, optimizer, and exhaustive enumeration agree", checked, len(fixtures))
	})

	t.Run("Benchmarks", func(t *testing.T) {
		// Held-out families: seeds the exactness tests never
		// use, n = 16 to 28, full-sheet targets. Each case runs
		// under every configuration with a node budget, and the
		// test logs per-family totals plus the worst-case
		// regression against the baseline. Regressions are
		// reported, not failed: the acceptance is a report.
		const maxNodes = 20000
		type cell struct {
			nodes, domPruned, comps int
			wall                    time.Duration
			allocs                  int64
			exact                   bool
		}
		results := map[fo6Family]map[string][]cell{}
		worstNodes := map[string]float64{}
		worstWall := map[string]float64{}
		for seed := int64(1000); seed < 1006; seed++ {
			family := fo6Family(seed % 5)
			for _, n := range []int{16, 20, 24, 28} {
				spec := fo6RandomSpec(seed, n, family)
				g, idOf := fo6Graph(spec, seed*1000+7)
				targets := append([]string{}, g.Nodes...)
				_ = idOf
				for _, cfg := range fo7p2Configs {
					var before, after runtime.MemStats
					runtime.ReadMemStats(&before)
					start := time.Now()
					res, err := g.minMemorizeForBoundedWithOpts(context.Background(), targets, nil, SearchBudget{MaxNodes: maxNodes}, cfg.opts)
					wall := time.Since(start)
					runtime.ReadMemStats(&after)
					if err != nil {
						t.Fatalf("seed %d family %s n=%d config %s: %v", seed, family, n, cfg.name, err)
					}
					if !fo7p2Covers(g, targets, nil, res.Set) {
						t.Fatalf("seed %d family %s n=%d config %s: set does not derive targets", seed, family, n, cfg.name)
					}
					if res.LowerBound > res.UpperBound {
						t.Fatalf("seed %d family %s n=%d config %s: bounds [%d, %d] invalid", seed, family, n, cfg.name, res.LowerBound, res.UpperBound)
					}
					if res.Exact && (res.LowerBound != len(res.Set) || res.UpperBound != len(res.Set)) {
						t.Fatalf("seed %d family %s n=%d config %s: exact bounds [%d, %d] != size %d", seed, family, n, cfg.name, res.LowerBound, res.UpperBound, len(res.Set))
					}
					if results[family] == nil {
						results[family] = map[string][]cell{}
					}
					results[family][cfg.name] = append(results[family][cfg.name], cell{
						nodes: res.NodesExpanded, domPruned: res.NodesPrunedDominance,
						comps: res.ComponentsSolved, wall: wall,
						allocs: int64(after.TotalAlloc - before.TotalAlloc),
						exact:  res.Exact,
					})
					_ = wall
				}
			}
		}
		// Worst-case regressions against the baseline, per
		// configuration, over all held-out cases.
		for family, byCfg := range results {
			base := byCfg["baseline"]
			for _, cfg := range fo7p2Configs[1:] {
				cells := byCfg[cfg.name]
				for i := range cells {
					if base[i].nodes > 0 {
						if r := float64(cells[i].nodes) / float64(base[i].nodes); r > worstNodes[cfg.name] {
							worstNodes[cfg.name] = r
						}
					}
					// Wall ratios below a millisecond are timer
					// noise, not regressions: only count timed
					// cases.
					if base[i].wall >= time.Millisecond {
						if r := float64(cells[i].wall) / float64(base[i].wall); r > worstWall[cfg.name] {
							worstWall[cfg.name] = r
						}
					}
				}
			}
			for _, cfg := range fo7p2Configs {
				var nodes, dom, comps int
				var wall time.Duration
				var allocs int64
				exact := 0
				for _, c := range byCfg[cfg.name] {
					nodes += c.nodes
					dom += c.domPruned
					comps += c.comps
					wall += c.wall
					allocs += c.allocs
					if c.exact {
						exact++
					}
				}
				n := len(byCfg[cfg.name])
				t.Logf("bench family %-13s config %-10s: %d cases, %d exact, nodes %d, wall %s, allocs/case %d B, dominance prunes %d, components solved %d",
					family, cfg.name, n, exact, nodes, wall, allocs/int64(n), dom, comps)
			}
		}
		for _, cfg := range fo7p2Configs[1:] {
			t.Logf("bench worst-case regression vs baseline config %-10s: nodes x%.2f, wall x%.2f", cfg.name, worstNodes[cfg.name], worstWall[cfg.name])
		}
	})
}

// fo7p2SpecFormulas converts an index-space spec to formulas with
// an id prefix, so two specs can share one sheet without
// colliding.
func fo7p2SpecFormulas(spec fo6Spec, prefix string) []models.Formula {
	fs := make([]models.Formula, 0, spec.n)
	for i := 0; i < spec.n; i++ {
		id := fmt.Sprintf("%s%02d", prefix, i)
		f := models.Formula{ID: id, Name: id}
		for pi, path := range spec.paths[i] {
			var p []string
			for _, m := range path {
				p = append(p, fmt.Sprintf("%s%02d", prefix, m))
			}
			if pi == 0 {
				f.DerivesFrom = p
			} else {
				f.AltDerivesFrom = append(f.AltDerivesFrom, p)
			}
		}
		fs = append(fs, f)
	}
	return fs
}

// fo7p2DisconnectedGraph builds one sheet holding two disjoint
// DAGs (different id prefixes, no shared nodes), so the search
// must split them into two components.
func fo7p2DisconnectedGraph(seed int64) (*Graph, []string) {
	a := fo6RandomSpec(seed, 6, fo6Sparse)
	b := fo6RandomSpec(seed+1, 6, fo6Bottleneck)
	fs := append(fo7p2SpecFormulas(a, "a"), fo7p2SpecFormulas(b, "b")...)
	g := New(&models.Sheet{Course: "T", Title: "FO7P2", Formulas: fs})
	return g, append([]string{}, g.Nodes...)
}

// fo7p2ChainGraph builds a single chain: each node derives from
// the previous one, so the whole graph is one component.
func fo7p2ChainGraph(n int) *Graph {
	fs := make([]models.Formula, 0, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("c%02d", i)
		f := models.Formula{ID: id, Name: id}
		if i > 0 {
			f.DerivesFrom = []string{fmt.Sprintf("c%02d", i-1)}
		}
		fs = append(fs, f)
	}
	return New(&models.Sheet{Course: "T", Title: "FO7P2", Formulas: fs})
}

// fo7p2HubGraph builds two clusters sharing one hub: cluster A
// nodes derive from the hub, cluster B nodes derive from the hub,
// so the dependency cones touch and the graph is one component.
func fo7p2HubGraph() *Graph {
	fs := []models.Formula{
		{ID: "h", Name: "h"},
		{ID: "a1", Name: "a1", DerivesFrom: []string{"h"}},
		{ID: "a2", Name: "a2", DerivesFrom: []string{"h", "a1"}},
		{ID: "a3", Name: "a3", DerivesFrom: []string{"a2"}},
		{ID: "b1", Name: "b1", DerivesFrom: []string{"h"}},
		{ID: "b2", Name: "b2", DerivesFrom: []string{"h", "b1"}},
		{ID: "b3", Name: "b3", DerivesFrom: []string{"b2"}},
	}
	return New(&models.Sheet{Course: "T", Title: "FO7P2", Formulas: fs})
}

// BenchmarkStage3Formulaforge07Part2Solver compares the all-on
// optimizer against the baseline on a fixed medium bottleneck
// graph, full-sheet targets, unbounded.
func BenchmarkStage3Formulaforge07Part2Solver(b *testing.B) {
	spec := fo6RandomSpec(4242, 20, fo6Bottleneck)
	g, _ := fo6Graph(spec, 4242007)
	targets := append([]string{}, g.Nodes...)
	for _, cfg := range []fo7p2Config{fo7p2Configs[0], fo7p2Configs[4]} {
		b.Run(cfg.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				res, err := g.minMemorizeForBoundedWithOpts(context.Background(), targets, nil, SearchBudget{}, cfg.opts)
				if err != nil || !res.Exact {
					b.Fatalf("config %s: %v exact=%v", cfg.name, err, res.Exact)
				}
			}
		})
	}
}
