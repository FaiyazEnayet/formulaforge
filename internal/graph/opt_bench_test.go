// Stage 3 FF-07 part 1 fixtures: search ordering heuristics,
// admissible lower bounds, and greedy upper bounds for the bounded
// target search.
//
// The heuristics are opt-in SearchBudget options, so the pinned
// FO4/FF-06 budget behavior is unchanged. This file compares every
// heuristic alone and in combination against exhaustive enumeration
// on small graphs, checks the permuted-ID regression under every
// ordering, validates that the packing lower bound never exceeds
// the true optimum, and reports the cost (nodes expanded, wall
// time) of each combination on held-out graph families.
package graph

import (
	"context"
	"fmt"
	"sort"
	"testing"
)

type ff07Case struct {
	name    string
	g       *Graph
	targets []string
}

func ff07OrderName(o SearchOrder) string {
	switch o {
	case OrderSharedGain:
		return "shared-gain"
	case OrderScarcity:
		return "scarcity"
	default:
		return "topological"
	}
}

func ff07Cases() []ff07Case {
	cases := []ff07Case{}
	// Seeded random DAG families (FF-06 generator), held out from
	// the shipped sheets: five families, two seeds each.
	for _, family := range []fo6Family{fo6Sparse, fo6AndHeavy, fo6OrHeavy, fo6Bottleneck, fo6DenseMixed} {
		for _, seed := range []int64{0, 1} {
			spec := fo6RandomSpec(seed, 12, family)
			g, idOf := fo6Graph(spec, 1000+seed)
			cases = append(cases, ff07Case{
				name:    fmt.Sprintf("fo6-%s-seed%d", family, seed),
				g:       g,
				targets: fo6IDs(idOf, []int{9, 10, 11}),
			})
		}
	}
	// Hand-built structured families mirroring the FF-14 harness
	// shapes: sparse chains, dense AND, alternative OR paths, high
	// shared intermediates, disconnected components, and broad
	// target sets.
	cases = append(cases, ff07HandBuilt()...)
	// The pinned FO4 fixture: optimum {c}, size 1.
	cases = append(cases, ff07Case{name: "fo4-sheet", g: fo4BoundedSheet(), targets: []string{"t1", "t2"}})
	return cases
}

func ff07Graph(nodes []string, paths map[string][][]string) *Graph {
	return &Graph{Nodes: nodes, Paths: paths}
}

func ff07HandBuilt() []ff07Case {
	return []ff07Case{
		{
			name: "chain",
			g: ff07Graph(
				[]string{"r0", "c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9"},
				map[string][][]string{
					"r0": {},
					"c1": {{"r0"}},
					"c2": {{"c1"}},
					"c3": {{"c2"}},
					"c4": {{"c3"}},
					"c5": {{"c4"}},
					"c6": {{"c5"}},
					"c7": {{"c6"}},
					"c8": {{"c7"}},
					"c9": {{"c8"}},
				},
			),
			targets: []string{"c9"},
		},
		{
			name: "shared-hub",
			g: ff07Graph(
				[]string{"x", "y", "z", "a", "b", "c"},
				map[string][][]string{
					"x": {},
					"y": {},
					"z": {{"x", "y"}},
					"a": {{"z"}},
					"b": {{"z"}},
					"c": {{"z"}},
				},
			),
			targets: []string{"a", "b", "c"},
		},
		{
			name: "or-alternatives",
			g: ff07Graph(
				[]string{"s", "x", "y", "t1", "t2"},
				map[string][][]string{
					"s":  {},
					"x":  {},
					"y":  {},
					"t1": {{"s"}, {"x"}},
					"t2": {{"s"}, {"y"}},
				},
			),
			targets: []string{"t1", "t2"},
		},
		{
			name: "disconnected",
			g: ff07Graph(
				[]string{"xa", "ya", "za", "ta1", "ta2", "ta3", "xb", "zb", "tb1", "tb2"},
				map[string][][]string{
					"xa":  {},
					"ya":  {},
					"za":  {{"xa", "ya"}},
					"ta1": {{"za"}},
					"ta2": {{"za"}},
					"ta3": {{"za"}},
					"xb":  {},
					"zb":  {{"xb"}},
					"tb1": {{"zb"}},
					"tb2": {{"zb"}},
				},
			),
			targets: []string{"ta1", "ta2", "ta3", "tb1", "tb2"},
		},
		{
			name: "broad-targets",
			g: ff07Graph(
				[]string{"r1", "r2", "h", "t1", "t2", "t3", "t4", "t5", "t6"},
				map[string][][]string{
					"r1": {},
					"r2": {},
					"h":  {{"r1", "r2"}},
					"t1": {{"h"}},
					"t2": {{"h"}},
					"t3": {{"h"}},
					"t4": {{"h"}},
					"t5": {{"h"}},
					"t6": {{"h"}},
				},
			),
			targets: []string{"t1", "t2", "t3", "t4", "t5", "t6"},
		},
		{
			name: "and-complementarity",
			g: ff07Graph(
				[]string{"a", "b", "c", "d", "m1", "m2", "t", "u"},
				map[string][][]string{
					"a":  {},
					"b":  {},
					"c":  {},
					"d":  {},
					"m1": {{"a", "b"}},
					"m2": {{"b", "c"}},
					"t":  {{"m1"}, {"d"}},
					"u":  {{"m2"}, {"a", "c"}},
				},
			),
			targets: []string{"t", "u"},
		},
	}
}

// ff07Combos is the full comparison matrix: three orderings times
// packing bound off/on times greedy seed off/on.
func ff07Combos() []SearchBudget {
	var combos []SearchBudget
	for _, order := range []SearchOrder{OrderTopological, OrderSharedGain, OrderScarcity} {
		for _, packing := range []bool{false, true} {
			for _, greedy := range []bool{false, true} {
				combos = append(combos, SearchBudget{Order: order, PackingBound: packing, GreedySeed: greedy})
			}
		}
	}
	return combos
}

func ff07ComboName(b SearchBudget) string {
	return fmt.Sprintf("%s/packing=%v/greedy=%v", ff07OrderName(b.Order), b.PackingBound, b.GreedySeed)
}

func TestStage3Formulaforge07Part1(t *testing.T) {
	cases := ff07Cases()
	combos := ff07Combos()
	ctx := context.Background()

	t.Run("OptimumInvariant", func(t *testing.T) {
		// Worst-case node and time ratios per combination against
		// the baseline (topological, no packing, no greedy seed),
		// reported, not asserted: a heuristic may lose on some
		// family, and the report is the evidence either way.
		worstNodes := map[string]float64{}
		worstTime := map[string]float64{}
		for _, c := range cases {
			oracle := fo6ExhaustiveMinSize(c.g, c.targets, nil)
			var baselineNodes int
			var baselineElapsed int64
			results := map[string]BoundedSearchResult{}
			for _, combo := range combos {
				name := ff07ComboName(combo)
				res, err := c.g.MinMemorizeForBounded(ctx, c.targets, nil, combo)
				if err != nil {
					t.Fatalf("%s %s: %v", c.name, name, err)
				}
				if !res.Exact || res.Proof != ProofOptimal {
					t.Errorf("%s %s: Exact=%v Proof=%q, want exact OPTIMAL", c.name, name, res.Exact, res.Proof)
				}
				if len(res.Set) != oracle {
					t.Errorf("%s %s: set %v size %d, oracle %d", c.name, name, res.Set, len(res.Set), oracle)
				}
				if res.LowerBound != oracle || res.UpperBound != oracle {
					t.Errorf("%s %s: bounds [%d, %d], oracle %d", c.name, name, res.LowerBound, res.UpperBound, oracle)
				}
				if err := c.g.CheckFeasibilityWitness(res.Witness); err != nil {
					t.Errorf("%s %s: witness rejected: %v", c.name, name, err)
				}
				// Determinism: an identical rerun returns the
				// same set and the same node count.
				again, err := c.g.MinMemorizeForBounded(ctx, c.targets, nil, combo)
				if err != nil {
					t.Fatalf("%s %s rerun: %v", c.name, name, err)
				}
				if fmt.Sprint(again.Set) != fmt.Sprint(res.Set) || again.NodesExpanded != res.NodesExpanded {
					t.Errorf("%s %s: rerun set %v nodes %d, want %v nodes %d", c.name, name, again.Set, again.NodesExpanded, res.Set, res.NodesExpanded)
				}
				results[name] = res
				if combo.Order == OrderTopological && !combo.PackingBound && !combo.GreedySeed {
					baselineNodes = res.NodesExpanded
					baselineElapsed = res.Elapsed.Nanoseconds()
				}
				t.Logf("case=%s combo=%s nodes=%d elapsed=%s", c.name, name, res.NodesExpanded, res.Elapsed)
			}
			for _, combo := range combos {
				name := ff07ComboName(combo)
				res := results[name]
				if baselineNodes > 0 && res.NodesExpanded > 0 {
					if r := float64(res.NodesExpanded) / float64(baselineNodes); r > worstNodes[name] {
						worstNodes[name] = r
					}
				}
				if baselineElapsed > 0 && res.Elapsed.Nanoseconds() > 0 {
					if r := float64(res.Elapsed.Nanoseconds()) / float64(baselineElapsed); r > worstTime[name] {
						worstTime[name] = r
					}
				}
			}
		}
		for _, combo := range combos {
			name := ff07ComboName(combo)
			t.Logf("worst-case vs baseline: combo=%s nodes=%.2fx elapsed=%.2fx", name, worstNodes[name], worstTime[name])
		}
	})

	t.Run("BudgetedStatusHonest", func(t *testing.T) {
		// A one-node budget: each combination either finishes
		// exact (only possible when the seed plus the bound already
		// prove the optimum) or reports an explicitly bounded
		// status whose interval still brackets the oracle.
		for _, c := range cases[:3] {
			oracle := fo6ExhaustiveMinSize(c.g, c.targets, nil)
			for _, combo := range combos {
				budget := combo
				budget.MaxNodes = 1
				name := ff07ComboName(combo)
				res, err := c.g.MinMemorizeForBounded(ctx, c.targets, nil, budget)
				if err != nil {
					t.Fatalf("%s %s: %v", c.name, name, err)
				}
				if err := c.g.CheckFeasibilityWitness(res.Witness); err != nil {
					t.Errorf("%s %s: witness rejected: %v", c.name, name, err)
				}
				if res.Exact {
					if res.Proof != ProofOptimal || len(res.Set) != oracle {
						t.Errorf("%s %s: exact run set size %d proof %q, oracle %d", c.name, name, len(res.Set), res.Proof, oracle)
					}
					continue
				}
				if res.Proof == ProofOptimal {
					t.Errorf("%s %s: stopped search reports ProofOptimal", c.name, name)
				}
				if res.LowerBound > oracle || oracle > res.UpperBound {
					t.Errorf("%s %s: bound %d <= oracle %d <= %d does not hold", c.name, name, res.LowerBound, oracle, res.UpperBound)
				}
			}
		}
	})

	t.Run("PermutationRobust", func(t *testing.T) {
		// Relabeled ids and reversed declaration order must not
		// change the optimum under any ordering: the regression
		// the contract pins, extended to every heuristic.
		for _, c := range cases {
			oracle := fo6ExhaustiveMinSize(c.g, c.targets, nil)
			sorted := append([]string{}, c.g.Nodes...)
			sort.Strings(sorted)
			for variant, relabel := range map[string]map[string]string{
				"reversed": ff07RelabelMap(sorted, true),
				"renamed":  ff07RelabelMap(sorted, false),
			} {
				rg := ff07Relabel(c.g, relabel)
				rtargets := make([]string, len(c.targets))
				for i, target := range c.targets {
					rtargets[i] = relabel[target]
				}
				for _, combo := range combos {
					res, err := rg.MinMemorizeForBounded(ctx, rtargets, nil, combo)
					if err != nil {
						t.Fatalf("%s %s %s: %v", c.name, variant, ff07ComboName(combo), err)
					}
					if len(res.Set) != oracle {
						t.Errorf("%s %s %s: set size %d, oracle %d", c.name, variant, ff07ComboName(combo), len(res.Set), oracle)
					}
				}
				plain, err := rg.MinMemorizeFor(rtargets, nil)
				if err != nil {
					t.Fatalf("%s %s default: %v", c.name, variant, err)
				}
				if len(plain) != oracle {
					t.Errorf("%s %s default: set size %d, oracle %d", c.name, variant, len(plain), oracle)
				}
			}
		}
	})

	t.Run("PackingBoundAdmissible", func(t *testing.T) {
		// The packing lower bound never exceeds the true optimum:
		// at the root state, and after memorizing any single root.
		for _, c := range cases {
			oracle := fo6ExhaustiveMinSize(c.g, c.targets, nil)
			s := c.g.newBoundedSearch(ctx, SearchBudget{})
			need := s.bitsOf(c.targets)
			closed := s.closureBits(newBitSet(len(c.g.Nodes)))
			resid := need.clone()
			for w := range closed {
				resid[w] &^= closed[w]
			}
			if lb := s.packingLowerBound(resid, closed); lb > oracle {
				t.Errorf("%s: root packing bound %d exceeds oracle %d", c.name, lb, oracle)
			}
			for _, root := range c.g.MinMemorizeSet(nil) {
				mem := s.bitsOf([]string{root})
				known := s.closureBits(mem)
				r2 := need.clone()
				for w := range known {
					r2[w] &^= known[w]
				}
				// The bound limits the completion from this
				// state, not the global optimum: memorizing a
				// root first can be a suboptimal opening, so
				// compare against the exhaustive optimum given
				// that root as prior knowledge.
				fromState := fo6ExhaustiveMinSize(c.g, c.targets, []string{root})
				if lb := s.packingLowerBound(r2, known); lb > fromState {
					t.Errorf("%s: packing bound after memorizing %s is %d, exceeds %d further memorizations needed", c.name, root, lb, fromState)
				}
			}
		}
	})

	t.Run("GreedySeedNeverWorse", func(t *testing.T) {
		// The greedy feasible set is never larger than the
		// all-roots seed it replaces, and it always derives the
		// targets.
		for _, c := range cases {
			greedy := c.g.greedyFeasibleSet(c.targets, nil)
			roots := c.g.MinMemorizeSet(nil)
			if len(greedy) > len(roots) {
				t.Errorf("%s: greedy set size %d exceeds all-roots seed %d", c.name, len(greedy), len(roots))
			}
			if !fo4Feasible(c.g, greedy, c.targets, nil) {
				t.Errorf("%s: greedy set %v does not derive targets", c.name, greedy)
			}
		}
	})
}

// ff07RelabelMap builds a renaming of sorted ids: reversed order
// (lexicographic order flipped) or a plain rename that keeps
// order.
func ff07RelabelMap(sorted []string, reverse bool) map[string]string {
	out := make(map[string]string, len(sorted))
	for i, id := range sorted {
		j := i
		if reverse {
			j = len(sorted) - 1 - i
		}
		out[id] = fmt.Sprintf("q%02d", j)
	}
	return out
}

// ff07Relabel returns a copy of g with node ids renamed by relabel
// and the node list reversed, so both id labels and declaration
// order change.
func ff07Relabel(g *Graph, relabel map[string]string) *Graph {
	nodes := make([]string, 0, len(g.Nodes))
	for i := len(g.Nodes) - 1; i >= 0; i-- {
		nodes = append(nodes, relabel[g.Nodes[i]])
	}
	paths := make(map[string][][]string, len(g.Paths))
	for id, ps := range g.Paths {
		rid := relabel[id]
		var rps [][]string
		for _, p := range ps {
			rp := make([]string, len(p))
			for i, q := range p {
				rp[i] = relabel[q]
			}
			rps = append(rps, rp)
		}
		paths[rid] = rps
	}
	return &Graph{Nodes: nodes, Paths: paths}
}

func ff07BenchmarkGraph() (*Graph, []string) {
	spec := fo6RandomSpec(7, 24, fo6Bottleneck)
	g, idOf := fo6Graph(spec, 1042)
	return g, fo6IDs(idOf, []int{21, 22, 23})
}

func ff07BenchmarkSearch(b *testing.B, budget SearchBudget) {
	g, targets := ff07BenchmarkGraph()
	var totalNodes int
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := g.MinMemorizeForBounded(context.Background(), targets, nil, budget)
		if err != nil {
			b.Fatalf("MinMemorizeForBounded: %v", err)
		}
		if !res.Exact {
			b.Fatalf("benchmark search did not finish exact: %+v", res)
		}
		totalNodes += res.NodesExpanded
	}
	b.ReportMetric(float64(totalNodes)/float64(b.N), "nodes/op")
}

func BenchmarkStage3Formulaforge07Topological(b *testing.B) {
	ff07BenchmarkSearch(b, SearchBudget{})
}

func BenchmarkStage3Formulaforge07SharedGain(b *testing.B) {
	ff07BenchmarkSearch(b, SearchBudget{Order: OrderSharedGain, PackingBound: true, GreedySeed: true})
}

func BenchmarkStage3Formulaforge07Scarcity(b *testing.B) {
	ff07BenchmarkSearch(b, SearchBudget{Order: OrderScarcity, PackingBound: true, GreedySeed: true})
}
