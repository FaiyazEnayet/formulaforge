// Stage 3 FO5 regression: weighted prerequisite acquisition.
//
// Formula counts assume equal learning cost. These fixtures pin the
// opt-in weighted solver: user-supplied nonnegative acquisition
// costs and target priorities, exact small-instance search, unit-cost
// mode matching the repaired solver set for set, brute-force
// validation of small weighted cases, and output carrying total
// cost, a model dependency witness, and the optimality status. The
// witness is a model dependency witness, never a mathematical proof.
package graph

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// fo5Sheet: t derives through {c} or through {a, b}; u derives
// through {d}. Count-optimal for t is {c} (one formula); weighted
// answers depend on the supplied costs.
func fo5Sheet() *Graph {
	fs := []models.Formula{
		{ID: "a", Name: "a"},
		{ID: "b", Name: "b"},
		{ID: "c", Name: "c"},
		{ID: "d", Name: "d"},
		{ID: "t", Name: "t", DerivesFrom: []string{"c"}, AltDerivesFrom: [][]string{{"a", "b"}}},
		{ID: "u", Name: "u", DerivesFrom: []string{"d"}},
	}
	return New(&models.Sheet{Course: "T", Title: "FO5", Formulas: fs})
}

func TestStage3Formulaforge5(t *testing.T) {
	t.Run("WeightedCostsBeatFormulaCount", func(t *testing.T) {
		g := fo5Sheet()
		// Count solver picks {c}; with c expensive and a, b cheap
		// the weighted optimum is {a, b} at total cost 5.
		res, err := g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets: []string{"t"},
			Costs:   map[string]float64{"a": 2, "b": 3, "c": 10, "t": 100},
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition: %v", err)
		}
		if !reflect.DeepEqual(res.Set, []string{"a", "b"}) {
			t.Errorf("set = %v, want [a b]", res.Set)
		}
		if res.TotalCost != 5 {
			t.Errorf("total cost = %v, want 5", res.TotalCost)
		}
		if !res.Exact || res.OptimalityStatus != ProofOptimal {
			t.Errorf("exact=%v status=%v, want true/%v", res.Exact, res.OptimalityStatus, ProofOptimal)
		}
		if err := g.CheckFeasibilityWitness(res.Witness); err != nil {
			t.Errorf("witness replay: %v", err)
		}
		if res.WitnessKind != WitnessKindModelDependency {
			t.Errorf("witness kind = %q, want %q", res.WitnessKind, WitnessKindModelDependency)
		}
		if !strings.Contains(res.WitnessNote, "not a mathematical proof") {
			t.Errorf("witness note = %q, want it to distinguish model witness from mathematical proof", res.WitnessNote)
		}
	})

	t.Run("ZeroCostsAreAllowed", func(t *testing.T) {
		g := fo5Sheet()
		res, err := g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets: []string{"t"},
			Costs:   map[string]float64{"a": 0, "b": 0, "c": 1, "t": 5},
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition: %v", err)
		}
		if !reflect.DeepEqual(res.Set, []string{"a", "b"}) || res.TotalCost != 0 {
			t.Errorf("set=%v cost=%v, want [a b] at 0", res.Set, res.TotalCost)
		}
	})

	t.Run("UnitCostModeMatchesRepairedSolver", func(t *testing.T) {
		g := fo5Sheet()
		for _, req := range []WeightedAcquisitionRequest{
			{Targets: []string{"t", "u"}},
			{Targets: []string{"t", "u"}, Costs: map[string]float64{"a": 1, "b": 1, "c": 1, "d": 1, "t": 1, "u": 1}},
			{Targets: []string{"t"}, Prior: []string{"a"}},
		} {
			want, err := g.MinMemorizeFor(req.Targets, req.Prior)
			if err != nil {
				t.Fatalf("MinMemorizeFor: %v", err)
			}
			res, err := g.WeightedAcquisition(req)
			if err != nil {
				t.Fatalf("WeightedAcquisition(%+v): %v", req, err)
			}
			if !reflect.DeepEqual(res.Set, want) {
				t.Errorf("unit-cost set = %v, want repaired solver set %v", res.Set, want)
			}
			if res.TotalCost != float64(len(want)) {
				t.Errorf("unit total cost = %v, want %d", res.TotalCost, len(want))
			}
		}
		// Equal non-unit costs scale the same optimum.
		res, err := g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets: []string{"t", "u"},
			Costs:   map[string]float64{"a": 2.5, "b": 2.5, "c": 2.5, "d": 2.5, "t": 2.5, "u": 2.5},
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition equal costs: %v", err)
		}
		if !reflect.DeepEqual(res.Set, []string{"c", "d"}) || res.TotalCost != 5 {
			t.Errorf("equal-cost set=%v cost=%v, want [c d] at 5", res.Set, res.TotalCost)
		}
	})

	t.Run("BudgetedPrioritiesPickHigherValueTarget", func(t *testing.T) {
		g := fo5Sheet()
		budget := 4.0
		// t via {a,b} costs 5, via {c} costs 10; u via {d} costs 4.
		// Budget 4 can only cover u even though t has priority 10:
		// priority never overrides the budget.
		res, err := g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets:    []string{"t", "u"},
			Costs:      map[string]float64{"a": 2, "b": 3, "c": 10, "d": 4, "t": 100, "u": 100},
			Priorities: map[string]float64{"t": 10, "u": 1},
			Budget:     &budget,
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition: %v", err)
		}
		if !reflect.DeepEqual(res.CoveredTargets, []string{"u"}) || !reflect.DeepEqual(res.UncoveredTargets, []string{"t"}) {
			t.Errorf("covered=%v uncovered=%v, want [u]/[t]", res.CoveredTargets, res.UncoveredTargets)
		}
		if res.TotalCost != 4 || res.CoveredPriority != 1 {
			t.Errorf("cost=%v priority=%v, want 4/1", res.TotalCost, res.CoveredPriority)
		}
		// Budget 5: covering t (priority 10, cost 5) beats u
		// (priority 1, cost 4).
		budget = 5
		res, err = g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets:    []string{"t", "u"},
			Costs:      map[string]float64{"a": 2, "b": 3, "c": 10, "d": 4, "t": 100, "u": 100},
			Priorities: map[string]float64{"t": 10, "u": 1},
			Budget:     &budget,
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition: %v", err)
		}
		if !reflect.DeepEqual(res.CoveredTargets, []string{"t"}) || res.CoveredPriority != 10 || res.TotalCost != 5 {
			t.Errorf("covered=%v priority=%v cost=%v, want [t]/10/5", res.CoveredTargets, res.CoveredPriority, res.TotalCost)
		}
		if err := g.CheckFeasibilityWitness(res.Witness); err != nil {
			t.Errorf("witness replay: %v", err)
		}
	})

	t.Run("PriorKnowledgeAndAlreadyDerived", func(t *testing.T) {
		g := fo5Sheet()
		res, err := g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets: []string{"t"},
			Prior:   []string{"c"},
			Costs:   map[string]float64{"c": 10},
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition: %v", err)
		}
		if len(res.Set) != 0 || res.TotalCost != 0 || !res.Exact {
			t.Errorf("set=%v cost=%v exact=%v, want empty/0/true", res.Set, res.TotalCost, res.Exact)
		}
	})

	t.Run("InvalidInputsFailClosed", func(t *testing.T) {
		g := fo5Sheet()
		negBudget := -1.0
		nanBudget := math.NaN()
		cases := []WeightedAcquisitionRequest{
			{Targets: []string{"t"}, Costs: map[string]float64{"a": -1}},
			{Targets: []string{"t"}, Costs: map[string]float64{"a": math.NaN()}},
			{Targets: []string{"t"}, Costs: map[string]float64{"a": math.Inf(1)}},
			{Targets: []string{"t"}, Costs: map[string]float64{"nope": 1}},
			{Targets: []string{"t"}, Priorities: map[string]float64{"t": -2}},
			{Targets: []string{"t"}, Priorities: map[string]float64{"t": math.Inf(1)}},
			{Targets: []string{"t"}, Priorities: map[string]float64{"u": 1}},
			{Targets: []string{"nope"}},
			{Targets: []string{"t"}, Prior: []string{"nope"}},
			{Targets: nil},
			{Targets: []string{"t"}, Budget: &negBudget},
			{Targets: []string{"t"}, Budget: &nanBudget},
			{Targets: []string{"t"}, MaxNodes: -1},
		}
		for i, req := range cases {
			if _, err := g.WeightedAcquisition(req); err == nil {
				t.Errorf("case %d (%+v): got nil error, want fail-closed error", i, req)
			}
		}
	})

	t.Run("NodeBudgetReportsUnprovenNeverOptimal", func(t *testing.T) {
		g := fo5Sheet()
		res, err := g.WeightedAcquisition(WeightedAcquisitionRequest{
			Targets:  []string{"t", "u"},
			Costs:    map[string]float64{"a": 2, "b": 3, "c": 10, "d": 4, "t": 100, "u": 100},
			MaxNodes: 1,
		})
		if err != nil {
			t.Fatalf("WeightedAcquisition: %v", err)
		}
		if res.Exact || res.OptimalityStatus == ProofOptimal {
			t.Errorf("exact=%v status=%v, want unproven under a 1-node budget", res.Exact, res.OptimalityStatus)
		}
		if !res.BudgetExhausted {
			t.Error("BudgetExhausted = false, want true")
		}
		// The incumbent is still feasible: it derives every target.
		if err := g.CheckFeasibilityWitness(res.Witness); err != nil {
			t.Errorf("witness replay: %v", err)
		}
		if len(res.CoveredTargets) != 2 {
			t.Errorf("covered = %v, want both targets (mandatory mode)", res.CoveredTargets)
		}
	})

	t.Run("BruteForceValidatesSmallWeightedCases", func(t *testing.T) {
		rng := rand.New(rand.NewSource(20261217))
		costChoices := []float64{0, 0.5, 1, 2, 3}
		priChoices := []float64{0, 1, 2, 5}
		for trial := 0; trial < 300; trial++ {
			n := 6 + rng.Intn(5) // 6..10 formulas
			fs := make([]models.Formula, n)
			for i := 0; i < n; i++ {
				f := models.Formula{ID: fmt.Sprintf("f%d", i), Name: fmt.Sprintf("f%d", i)}
				if i > 0 && rng.Intn(4) > 0 {
					paths := 1 + rng.Intn(2)
					for p := 0; p < paths; p++ {
						size := 1 + rng.Intn(min(3, i))
						seen := map[int]bool{}
						var path []string
						for len(path) < size {
							j := rng.Intn(i)
							if !seen[j] {
								seen[j] = true
								path = append(path, fmt.Sprintf("f%d", j))
							}
						}
						sort.Strings(path)
						if p == 0 {
							f.DerivesFrom = path
						} else {
							f.AltDerivesFrom = append(f.AltDerivesFrom, path)
						}
					}
				}
				fs[i] = f
			}
			g := New(&models.Sheet{Course: "T", Title: "FO5 brute", Formulas: fs})
			targets := []string{fmt.Sprintf("f%d", n-1), fmt.Sprintf("f%d", n-2)}
			costs := map[string]float64{}
			for i := 0; i < n; i++ {
				costs[fmt.Sprintf("f%d", i)] = costChoices[rng.Intn(len(costChoices))]
			}
			priorities := map[string]float64{}
			for _, tg := range targets {
				priorities[tg] = priChoices[rng.Intn(len(priChoices))]
			}
			req := WeightedAcquisitionRequest{Targets: targets, Costs: costs, Priorities: priorities}
			if trial%2 == 0 {
				b := float64(rng.Intn(7))
				req.Budget = &b
			}
			res, err := g.WeightedAcquisition(req)
			if err != nil {
				t.Fatalf("trial %d: %v", trial, err)
			}
			wantSet, wantCost, wantPri := fo5BruteForce(g, req)
			if !res.Exact || res.OptimalityStatus != ProofOptimal {
				t.Fatalf("trial %d: exact=%v status=%v, want optimal", trial, res.Exact, res.OptimalityStatus)
			}
			if res.TotalCost != wantCost || res.CoveredPriority != wantPri {
				t.Fatalf("trial %d: cost=%v priority=%v, brute force cost=%v priority=%v (req %+v)", trial, res.TotalCost, res.CoveredPriority, wantCost, wantPri, req)
			}
			if !reflect.DeepEqual(res.Set, wantSet) {
				t.Fatalf("trial %d: set=%v, brute force set=%v (req %+v)", trial, res.Set, wantSet, req)
			}
			if err := g.CheckFeasibilityWitness(res.Witness); err != nil {
				t.Fatalf("trial %d: witness replay: %v", trial, err)
			}
		}
	})
}

// fo5BruteForce is the independent oracle: it enumerates every
// subset of every formula on the sheet and keeps the best under the
// documented objective (covered priority first under a budget, then
// total cost, then set size, then lexicographic order; without a
// budget every target must be covered and total cost is minimized).
func fo5BruteForce(g *Graph, req WeightedAcquisitionRequest) ([]string, float64, float64) {
	costOf := func(id string) float64 {
		if c, ok := req.Costs[id]; ok {
			return c
		}
		return 1
	}
	priOf := func(id string) float64 {
		if p, ok := req.Priorities[id]; ok {
			return p
		}
		return 1
	}
	nodes := append([]string{}, g.Nodes...)
	sort.Strings(nodes)
	var best []string
	bestCost, bestPri := 0.0, -1.0
	for mask := 0; mask < 1<<uint(len(nodes)); mask++ {
		var set []string
		cost := 0.0
		known := map[string]bool{}
		for _, p := range req.Prior {
			known[p] = true
		}
		for i, id := range nodes {
			if mask&(1<<uint(i)) != 0 {
				set = append(set, id)
				cost += costOf(id)
				known[id] = true
			}
		}
		if req.Budget != nil && cost > *req.Budget {
			continue
		}
		closed := g.Closure(known)
		pri := 0.0
		all := true
		for _, tg := range req.Targets {
			if closed[tg] {
				pri += priOf(tg)
			} else {
				all = false
			}
		}
		if req.Budget == nil && !all {
			continue
		}
		better := false
		switch {
		case pri != bestPri:
			better = pri > bestPri
		case cost != bestCost:
			better = cost < bestCost
		case len(set) != len(best):
			better = len(set) < len(best)
		default:
			better = strings.Join(set, ",") < strings.Join(best, ",")
		}
		if better {
			best, bestCost, bestPri = set, cost, pri
		}
	}
	if best == nil {
		best = []string{}
	}
	return best, bestCost, bestPri
}
