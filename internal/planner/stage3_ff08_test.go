// Stage 3 FF-08 regression: cost-aware memorization and target
// selection.
//
// The count solver treats every formula as equally hard to acquire.
// These fixtures pin the documented cost-aware layer built on the
// exact weighted solver: minimize the sum of nonnegative, finite,
// documented acquisition costs subject to every target being
// derivable, with prior knowledge supported and target weights
// confined to a separately defined partial-coverage objective.
// Costs are user-supplied or empirical planning numbers with a
// recorded source note, never presented as true learning
// difficulty. Unit costs reduce exactly to the cardinality result,
// and every plan reports its total objective, chosen nodes,
// derivation witness, assumptions, and sensitivity to cost
// perturbations.
package planner

import (
	"math"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// ff08Sheet: t derives through {c} or through {a, b}; u derives
// through {d}. Count-optimal for t is {c}; cost-aware answers
// depend on the documented costs.
func ff08Sheet() *graph.Graph {
	fs := []models.Formula{
		{ID: "a", Name: "a"},
		{ID: "b", Name: "b"},
		{ID: "c", Name: "c"},
		{ID: "d", Name: "d"},
		{ID: "t", Name: "t", DerivesFrom: []string{"c"}, AltDerivesFrom: [][]string{{"a", "b"}}},
		{ID: "u", Name: "u", DerivesFrom: []string{"d"}},
	}
	return graph.New(&models.Sheet{Course: "T", Title: "FF08", Formulas: fs})
}

func ff08Costs(costs map[string]float64) AcquisitionCosts {
	return AcquisitionCosts{
		Source: CostSourceUserSupplied,
		Note:   "minutes I expect each formula to take, estimated by me",
		Costs:  costs,
	}
}

func TestStage3Formulaforge08(t *testing.T) {
	t.Run("KnownAnswerWithAssumptionsWitnessAndSensitivity", func(t *testing.T) {
		g := ff08Sheet()
		plan, err := MinCostFor(g, []string{"t"}, nil, ff08Costs(map[string]float64{
			"a": 2, "b": 3, "c": 10, "t": 100,
		}))
		if err != nil {
			t.Fatalf("MinCostFor: %v", err)
		}
		if plan.Objective != ObjectiveMinCostFullCoverage {
			t.Errorf("objective = %q, want %q", plan.Objective, ObjectiveMinCostFullCoverage)
		}
		if !reflect.DeepEqual(plan.ChosenNodes, []string{"a", "b"}) {
			t.Errorf("chosen = %v, want [a b]", plan.ChosenNodes)
		}
		if plan.TotalObjective != 5 {
			t.Errorf("total objective = %v, want 5", plan.TotalObjective)
		}
		if !plan.Exact || plan.OptimalityStatus != graph.ProofOptimal {
			t.Errorf("exact=%v status=%v, want true/%v", plan.Exact, plan.OptimalityStatus, graph.ProofOptimal)
		}
		if err := g.CheckFeasibilityWitness(plan.Witness); err != nil {
			t.Errorf("witness replay: %v", err)
		}
		joined := strings.Join(plan.Assumptions, "\n")
		for _, want := range []string{"user-supplied", "minutes I expect", "not a measure of true learning difficulty"} {
			if !strings.Contains(joined, want) {
				t.Errorf("assumptions missing %q:\n%s", want, joined)
			}
		}
		// Sensitivity is an exact re-solve per perturbation.
		// Doubling a (2 to 4) keeps {a, b} optimal at total 7.
		// Halving c (10 to 5) ties {c} with {a, b} at total 5 and
		// the smaller set wins, so the chosen set changes.
		var doubledA, halvedC *CostSensitivity
		for i := range plan.Sensitivity {
			s := &plan.Sensitivity[i]
			if s.ID == "a" && s.Perturbation == "cost-doubled" {
				doubledA = s
			}
			if s.ID == "c" && s.Perturbation == "cost-halved" {
				halvedC = s
			}
		}
		if doubledA == nil || halvedC == nil {
			t.Fatalf("sensitivity missing entries: %+v", plan.Sensitivity)
		}
		if doubledA.SetChanged || doubledA.NewTotalObjective != 7 ||
			!reflect.DeepEqual(doubledA.ChosenNodes, []string{"a", "b"}) {
			t.Errorf("doubling a: %+v, want unchanged [a b] at total 7", *doubledA)
		}
		if !halvedC.SetChanged || halvedC.NewTotalObjective != 5 ||
			!reflect.DeepEqual(halvedC.ChosenNodes, []string{"c"}) {
			t.Errorf("halving c: %+v, want changed [c] at total 5", *halvedC)
		}
	})

	t.Run("UnitCostsReduceExactlyToCardinality", func(t *testing.T) {
		g := ff08Sheet()
		want, err := g.MinMemorizeFor([]string{"t", "u"}, nil)
		if err != nil {
			t.Fatalf("MinMemorizeFor: %v", err)
		}
		for name, costs := range map[string]AcquisitionCosts{
			"explicit unit costs": ff08Costs(map[string]float64{
				"a": 1, "b": 1, "c": 1, "d": 1, "t": 1, "u": 1,
			}),
			"all costs missing, unit default": ff08Costs(nil),
		} {
			plan, err := MinCostFor(g, []string{"t", "u"}, nil, costs)
			if err != nil {
				t.Fatalf("%s: MinCostFor: %v", name, err)
			}
			if !reflect.DeepEqual(plan.ChosenNodes, want) {
				t.Errorf("%s: chosen = %v, want exactly the cardinality set %v", name, plan.ChosenNodes, want)
			}
			if plan.TotalObjective != float64(len(want)) {
				t.Errorf("%s: total objective = %v, want %d", name, plan.TotalObjective, len(want))
			}
		}
	})

	t.Run("PriorKnowledge", func(t *testing.T) {
		g := ff08Sheet()
		costs := ff08Costs(map[string]float64{"a": 2, "b": 3, "c": 10, "t": 100})
		plan, err := MinCostFor(g, []string{"t"}, []string{"a"}, costs)
		if err != nil {
			t.Fatalf("MinCostFor with prior a: %v", err)
		}
		if !reflect.DeepEqual(plan.ChosenNodes, []string{"b"}) || plan.TotalObjective != 3 {
			t.Errorf("prior a: chosen %v total %v, want [b] at 3", plan.ChosenNodes, plan.TotalObjective)
		}
		plan, err = MinCostFor(g, []string{"t"}, []string{"c"}, costs)
		if err != nil {
			t.Fatalf("MinCostFor with prior c: %v", err)
		}
		if len(plan.ChosenNodes) != 0 || plan.TotalObjective != 0 {
			t.Errorf("prior c: chosen %v total %v, want empty at 0", plan.ChosenNodes, plan.TotalObjective)
		}
		if err := g.CheckFeasibilityWitness(plan.Witness); err != nil {
			t.Errorf("witness replay with prior: %v", err)
		}
	})

	t.Run("DeclaredCostContract", func(t *testing.T) {
		g := ff08Sheet()
		// Zero costs are allowed.
		plan, err := MinCostFor(g, []string{"t"}, nil, ff08Costs(map[string]float64{
			"a": 0, "b": 0, "c": 1, "t": 5,
		}))
		if err != nil {
			t.Fatalf("zero costs: %v", err)
		}
		if !reflect.DeepEqual(plan.ChosenNodes, []string{"a", "b"}) || plan.TotalObjective != 0 {
			t.Errorf("zero costs: chosen %v total %v, want [a b] at 0", plan.ChosenNodes, plan.TotalObjective)
		}
		// Negative and nonfinite costs fail closed.
		for name, bad := range map[string]float64{
			"negative": -1, "NaN": math.NaN(), "infinite": math.Inf(1),
		} {
			if _, err := MinCostFor(g, []string{"t"}, nil, ff08Costs(map[string]float64{"a": bad})); err == nil {
				t.Errorf("%s cost: want error, got a plan", name)
			}
		}
		// Unknown ids fail closed.
		if _, err := MinCostFor(g, []string{"t"}, nil, ff08Costs(map[string]float64{"nope": 1})); err == nil {
			t.Error("unknown cost id: want error, got a plan")
		}
		// Missing costs default to unit cost and are reported.
		plan, err = MinCostFor(g, []string{"t"}, nil, ff08Costs(map[string]float64{"c": 10, "t": 100}))
		if err != nil {
			t.Fatalf("missing costs with unit default: %v", err)
		}
		if !reflect.DeepEqual(plan.DefaultedCostIDs, []string{"a", "b"}) {
			t.Errorf("defaulted ids = %v, want [a b]", plan.DefaultedCostIDs)
		}
		if !reflect.DeepEqual(plan.ChosenNodes, []string{"a", "b"}) || plan.TotalObjective != 2 {
			t.Errorf("missing costs: chosen %v total %v, want [a b] at 2", plan.ChosenNodes, plan.TotalObjective)
		}
		// Missing costs are an error under the strict policy.
		strict := ff08Costs(map[string]float64{"c": 10})
		strict.Missing = MissingCostError
		if _, err := MinCostFor(g, []string{"t"}, nil, strict); err == nil ||
			!strings.Contains(err.Error(), "missing acquisition cost") {
			t.Errorf("strict missing costs: err = %v, want a missing-cost error", err)
		}
		// Costs must be documented: a known source and a note.
		undocumented := ff08Costs(map[string]float64{"a": 1})
		undocumented.Note = "  "
		if _, err := MinCostFor(g, []string{"t"}, nil, undocumented); err == nil {
			t.Error("missing cost note: want error, got a plan")
		}
		undocumented = ff08Costs(map[string]float64{"a": 1})
		undocumented.Source = "true-difficulty"
		if _, err := MinCostFor(g, []string{"t"}, nil, undocumented); err == nil {
			t.Error("unknown cost source: want error, got a plan")
		}
	})

	t.Run("PartialCoverageIsASeparateObjective", func(t *testing.T) {
		g := ff08Sheet()
		costs := ff08Costs(map[string]float64{
			"a": 2, "b": 3, "c": 10, "d": 4, "t": 100, "u": 100,
		})
		plan, err := PartialCoverageFor(g, []string{"t", "u"}, nil, costs,
			map[string]float64{"t": 5, "u": 1}, 5)
		if err != nil {
			t.Fatalf("PartialCoverageFor: %v", err)
		}
		if plan.Objective != ObjectivePartialCoverage {
			t.Errorf("objective = %q, want %q", plan.Objective, ObjectivePartialCoverage)
		}
		if !reflect.DeepEqual(plan.ChosenNodes, []string{"a", "b"}) ||
			!reflect.DeepEqual(plan.CoveredTargets, []string{"t"}) ||
			!reflect.DeepEqual(plan.UncoveredTargets, []string{"u"}) {
			t.Errorf("partial plan: chosen %v covered %v uncovered %v, want [a b], [t], [u]",
				plan.ChosenNodes, plan.CoveredTargets, plan.UncoveredTargets)
		}
		if plan.TotalObjective != 5 || plan.CoveredWeight != 5 {
			t.Errorf("partial plan: total %v covered weight %v, want 5 and 5",
				plan.TotalObjective, plan.CoveredWeight)
		}
		if err := g.CheckFeasibilityWitness(plan.Witness); err != nil {
			t.Errorf("witness replay: %v", err)
		}
		// Weights belong to targets only, and the budget is a
		// nonnegative finite number.
		if _, err := PartialCoverageFor(g, []string{"t"}, nil, costs,
			map[string]float64{"a": 1}, 5); err == nil {
			t.Error("weight for non-target: want error, got a plan")
		}
		if _, err := PartialCoverageFor(g, []string{"t"}, nil, costs, nil, -1); err == nil {
			t.Error("negative budget: want error, got a plan")
		}
		if _, err := PartialCoverageFor(g, []string{"t"}, nil, costs, nil, math.NaN()); err == nil {
			t.Error("NaN budget: want error, got a plan")
		}
	})

	t.Run("ExhaustiveOracleOnTinyGraphs", func(t *testing.T) {
		rng := rand.New(rand.NewSource(20261217))
		costChoices := []float64{0, 0.5, 1, 2, 3, 7}
		for trial := 0; trial < 200; trial++ {
			const n = 8
			fs := make([]models.Formula, n)
			ids := make([]string, n)
			for i := 0; i < n; i++ {
				ids[i] = string(rune('a' + i))
				fs[i] = models.Formula{ID: ids[i], Name: ids[i]}
				if i == 0 {
					continue
				}
				paths := 1 + rng.Intn(2)
				for p := 0; p < paths; p++ {
					size := 1 + rng.Intn(2)
					if size > i {
						size = i
					}
					perm := rng.Perm(i)[:size]
					path := make([]string, size)
					for j, k := range perm {
						path[j] = ids[k]
					}
					sort.Strings(path)
					if p == 0 {
						fs[i].DerivesFrom = path
					} else {
						fs[i].AltDerivesFrom = append(fs[i].AltDerivesFrom, path)
					}
				}
			}
			g := graph.New(&models.Sheet{Course: "T", Title: "oracle", Formulas: fs})
			costs := map[string]float64{}
			for _, id := range ids {
				costs[id] = costChoices[rng.Intn(len(costChoices))]
			}
			targets := []string{ids[4+rng.Intn(4)]}
			if rng.Intn(2) == 0 {
				other := ids[4+rng.Intn(4)]
				if other != targets[0] {
					targets = append(targets, other)
				}
			}
			var prior []string
			if rng.Intn(2) == 0 {
				prior = []string{ids[rng.Intn(3)]}
			}
			plan, err := MinCostFor(g, targets, prior, ff08Costs(costs))
			if err != nil {
				t.Fatalf("trial %d: MinCostFor: %v", trial, err)
			}
			// Independent oracle: every subset of the formulas not
			// already known, feasible when its closure with prior
			// knowledge covers every target, ranked by total cost,
			// then set size, then lexicographic order.
			priorSet := map[string]bool{}
			for _, p := range prior {
				priorSet[p] = true
			}
			var universe []string
			for _, id := range ids {
				if !priorSet[id] {
					universe = append(universe, id)
				}
			}
			var best []string
			bestCost := math.Inf(1)
			for mask := 0; mask < 1<<len(universe); mask++ {
				var set []string
				known := map[string]bool{}
				for p := range priorSet {
					known[p] = true
				}
				cost := 0.0
				for i, id := range universe {
					if mask&(1<<i) != 0 {
						set = append(set, id)
						known[id] = true
						cost += costs[id]
					}
				}
				closed := g.Closure(known)
				feasible := true
				for _, tg := range targets {
					if !closed[tg] {
						feasible = false
					}
				}
				if !feasible {
					continue
				}
				sort.Strings(set)
				if cost < bestCost-1e-9 ||
					(math.Abs(cost-bestCost) <= 1e-9 && (len(set) < len(best) ||
						(len(set) == len(best) && strings.Join(set, ",") < strings.Join(best, ",")))) {
					best, bestCost = set, cost
				}
			}
			if best == nil {
				best = []string{}
			}
			if !reflect.DeepEqual(plan.ChosenNodes, best) {
				t.Fatalf("trial %d: chosen %v, oracle %v (targets %v prior %v costs %v)",
					trial, plan.ChosenNodes, best, targets, prior, costs)
			}
			if math.Abs(plan.TotalObjective-bestCost) > 1e-9 {
				t.Fatalf("trial %d: total %v, oracle %v", trial, plan.TotalObjective, bestCost)
			}
			if err := g.CheckFeasibilityWitness(plan.Witness); err != nil {
				t.Fatalf("trial %d: witness replay: %v", trial, err)
			}
		}
	})
}
