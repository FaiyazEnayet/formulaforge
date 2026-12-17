// Stage 3 FF-09 regression: objective-specific study policies.
//
// Leverage, closure, and optimum cardinality answer different
// questions, so there is no single best formula ranking. These
// fixtures pin five separately named exact policies (fewest
// additional memorized formulas, minimum stated learning time,
// maximum derivable targets at budget, maximum weighted target
// importance at budget, and maximum robust coverage with uncertain
// links excluded) plus a greedy budgeted variant that is always
// labelled HEURISTIC and never EXACT. Adversarial fixtures make the
// objectives disagree as designed, unit costs and a full budget
// reduce to the familiar answers, an AND-complementarity fixture
// shows greedy missing the optimum, and an exhaustive oracle checks
// every exact policy on small graphs.
package planner

import (
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

func ff09Times(times map[string]float64) *AcquisitionCosts {
	return &AcquisitionCosts{
		Source: CostSourceUserSupplied,
		Note:   "minutes I expect each formula to take, estimated by me",
		Costs:  times,
	}
}

func ff09Policy(t *testing.T, results []PolicyResult, objective string) PolicyResult {
	t.Helper()
	for _, r := range results {
		if r.Objective == objective {
			return r
		}
	}
	t.Fatalf("no policy %q in %v", objective, results)
	return PolicyResult{}
}

// ff09Model1: t derives through {c} under a rule stating an
// assumption, or through {a, b} under a reviewed rule with no
// assumptions; u derives through {d}. Fewest memorized picks {c, d},
// minimum stated time picks {a, b, d}, and robust coverage cannot
// use the assumption-carrying link to t at all.
func ff09Model1() *graph.Graph {
	fs := []models.Formula{
		{ID: "a", Name: "a"},
		{ID: "b", Name: "b"},
		{ID: "c", Name: "c"},
		{ID: "d", Name: "d"},
		{ID: "t", Name: "t", DerivesFrom: []string{"c"}, AltDerivesFrom: [][]string{{"a", "b"}},
			DerivationRules: []models.DerivationRule{
				{Statement: "t from c", Assumptions: "holds only in the ideal case", Status: models.StatusReviewed},
				{Statement: "t from a and b", Status: models.StatusReviewed},
			}},
		{ID: "u", Name: "u", DerivesFrom: []string{"d"}},
	}
	return graph.New(&models.Sheet{Course: "T", Title: "FF09 model 1", Formulas: fs})
}

func TestStage3Formulaforge09(t *testing.T) {
	t.Run("AdversarialModel1ObjectivesDisagree", func(t *testing.T) {
		g := ff09Model1()
		budget := 7.0
		results, err := CompareObjectivePolicies(g, ObjectiveRequest{
			Targets:      []string{"t", "u"},
			LearningTime: ff09Times(map[string]float64{"a": 2, "b": 3, "c": 10, "d": 4, "t": 100, "u": 100}),
			Importance:   map[string]float64{"t": 5, "u": 1},
			Budget:       &budget,
		})
		if err != nil {
			t.Fatalf("CompareObjectivePolicies: %v", err)
		}
		if len(results) != 6 {
			t.Fatalf("got %d policies, want 5 exact plus the greedy heuristic", len(results))
		}
		// Every objective keeps its own name and explanation.
		seen := map[string]bool{}
		for _, r := range results {
			if r.Objective == "" || r.Explanation == "" {
				t.Errorf("policy with empty name or explanation: %+v", r)
			}
			if seen[r.Objective] {
				t.Errorf("duplicate objective name %q", r.Objective)
			}
			seen[r.Objective] = true
		}

		fewest := ff09Policy(t, results, ObjectiveFewestMemorized)
		if !reflect.DeepEqual(fewest.Set, []string{"c", "d"}) || fewest.ObjectiveValue != 2 {
			t.Errorf("fewest = %v value %v, want [c d] value 2", fewest.Set, fewest.ObjectiveValue)
		}
		fastest := ff09Policy(t, results, ObjectiveMinLearningTime)
		if !reflect.DeepEqual(fastest.Set, []string{"a", "b", "d"}) || fastest.ObjectiveValue != 9 {
			t.Errorf("min time = %v value %v, want [a b d] value 9", fastest.Set, fastest.ObjectiveValue)
		}
		if reflect.DeepEqual(fewest.Set, fastest.Set) {
			t.Errorf("fewest and min-time agree on %v; the fixture is designed to disagree", fewest.Set)
		}
		// Budget 7: {a, b} covers t in 5, {d} covers u in 4, both
		// together cost 9, so one target is the most either budgeted
		// objective can cover; importance breaks toward t.
		most := ff09Policy(t, results, ObjectiveMaxTargetsAtBudget)
		if most.ObjectiveValue != 1 || len(most.CoveredTargets) != 1 {
			t.Errorf("max targets = %v covered %v, want exactly one target", most.Set, most.CoveredTargets)
		}
		weighted := ff09Policy(t, results, ObjectiveMaxImportanceAtBudget)
		if !reflect.DeepEqual(weighted.CoveredTargets, []string{"t"}) || weighted.ObjectiveValue != 5 {
			t.Errorf("max importance covered %v value %v, want [t] value 5", weighted.CoveredTargets, weighted.ObjectiveValue)
		}
		// Robust coverage excludes the assumption-carrying c link, so
		// t is only reachable through {a, b}; at budget 7 the robust
		// optimum still covers one target and never memorizes c for t.
		robust := ff09Policy(t, results, ObjectiveRobustCoverage)
		if robust.ObjectiveValue != 1 {
			t.Errorf("robust value = %v set %v, want 1", robust.ObjectiveValue, robust.Set)
		}
		for _, id := range robust.Set {
			if id == "c" {
				t.Errorf("robust set %v memorizes c, whose only link to t is uncertain", robust.Set)
			}
		}
		if !strings.Contains(strings.Join(robust.Assumptions, "\n"), "uncertain") {
			t.Errorf("robust assumptions do not state the uncertain-link exclusion: %v", robust.Assumptions)
		}
		for _, r := range results {
			want := SolutionExact
			if r.Objective == ObjectiveGreedyBudgeted {
				want = SolutionHeuristic
			}
			if r.SolutionKind != want {
				t.Errorf("%s kind = %q, want %q", r.Objective, r.SolutionKind, want)
			}
		}
	})

	t.Run("AdversarialModel2PrioritiesFlipRanking", func(t *testing.T) {
		// p, q, r each derive from one root. At budget 10 the count
		// objective covers q and r; when p carries the importance,
		// the weighted objective covers p alone instead. Same graph,
		// different priorities, different ranking.
		fs := []models.Formula{
			{ID: "x", Name: "x"}, {ID: "y", Name: "y"}, {ID: "z", Name: "z"},
			{ID: "p", Name: "p", DerivesFrom: []string{"x"}},
			{ID: "q", Name: "q", DerivesFrom: []string{"y"}},
			{ID: "r", Name: "r", DerivesFrom: []string{"z"}},
		}
		g := graph.New(&models.Sheet{Course: "T", Title: "FF09 model 2", Formulas: fs})
		budget := 10.0
		times := ff09Times(map[string]float64{"x": 9, "y": 5, "z": 5, "p": 100, "q": 100, "r": 100})

		flat, err := CompareObjectivePolicies(g, ObjectiveRequest{
			Targets: []string{"p", "q", "r"}, LearningTime: times, Budget: &budget,
		})
		if err != nil {
			t.Fatalf("flat priorities: %v", err)
		}
		skewed, err := CompareObjectivePolicies(g, ObjectiveRequest{
			Targets: []string{"p", "q", "r"}, LearningTime: times, Budget: &budget,
			Importance: map[string]float64{"p": 10, "q": 1, "r": 1},
		})
		if err != nil {
			t.Fatalf("skewed priorities: %v", err)
		}
		count := ff09Policy(t, skewed, ObjectiveMaxTargetsAtBudget)
		if !reflect.DeepEqual(count.CoveredTargets, []string{"q", "r"}) || count.ObjectiveValue != 2 {
			t.Errorf("max targets covered %v value %v, want [q r] value 2", count.CoveredTargets, count.ObjectiveValue)
		}
		weighted := ff09Policy(t, skewed, ObjectiveMaxImportanceAtBudget)
		if !reflect.DeepEqual(weighted.CoveredTargets, []string{"p"}) || weighted.ObjectiveValue != 10 {
			t.Errorf("max importance covered %v value %v, want [p] value 10", weighted.CoveredTargets, weighted.ObjectiveValue)
		}
		flatWeighted := ff09Policy(t, flat, ObjectiveMaxImportanceAtBudget)
		if reflect.DeepEqual(flatWeighted.CoveredTargets, weighted.CoveredTargets) {
			t.Errorf("changing priorities did not change the weighted ranking: both cover %v", weighted.CoveredTargets)
		}
	})

	t.Run("UnitCostAndFullBudgetConsistency", func(t *testing.T) {
		g := ff09Model1()
		unit := map[string]float64{}
		for _, id := range g.Nodes {
			unit[id] = 1
		}
		full := 1000.0
		results, err := CompareObjectivePolicies(g, ObjectiveRequest{
			Targets: []string{"t", "u"}, LearningTime: ff09Times(unit),
			Importance: map[string]float64{"t": 5, "u": 1}, Budget: &full,
		})
		if err != nil {
			t.Fatalf("unit costs: %v", err)
		}
		fewest := ff09Policy(t, results, ObjectiveFewestMemorized)
		fastest := ff09Policy(t, results, ObjectiveMinLearningTime)
		if !reflect.DeepEqual(fewest.Set, fastest.Set) {
			t.Errorf("unit-time set %v differs from fewest set %v", fastest.Set, fewest.Set)
		}
		if fastest.ObjectiveValue != float64(len(fewest.Set)) {
			t.Errorf("unit-time value %v, want %d", fastest.ObjectiveValue, len(fewest.Set))
		}
		// A full budget covers every target under both budgeted
		// objectives, and robust coverage covers every target that
		// stays derivable without uncertain links (both here).
		most := ff09Policy(t, results, ObjectiveMaxTargetsAtBudget)
		weighted := ff09Policy(t, results, ObjectiveMaxImportanceAtBudget)
		robust := ff09Policy(t, results, ObjectiveRobustCoverage)
		if most.ObjectiveValue != 2 || len(most.UncoveredTargets) != 0 {
			t.Errorf("full-budget max targets = %v uncovered %v, want both covered", most.ObjectiveValue, most.UncoveredTargets)
		}
		if weighted.ObjectiveValue != 6 || len(weighted.UncoveredTargets) != 0 {
			t.Errorf("full-budget max importance = %v uncovered %v, want 6 and none uncovered", weighted.ObjectiveValue, weighted.UncoveredTargets)
		}
		if robust.ObjectiveValue != 2 || len(robust.UncoveredTargets) != 0 {
			t.Errorf("full-budget robust = %v uncovered %v, want both covered", robust.ObjectiveValue, robust.UncoveredTargets)
		}
	})

	t.Run("ANDComplementarityGreedyNotOptimal", func(t *testing.T) {
		// t1, t2, t3 each need both a and b; s needs only c. Greedy
		// marginal gain sees c covering s at once while a and b each
		// cover nothing alone, spends on c, and can no longer afford
		// the pair. The exact budgeted objective covers all three.
		fs := []models.Formula{
			{ID: "a", Name: "a"}, {ID: "b", Name: "b"}, {ID: "c", Name: "c"},
			{ID: "s", Name: "s", DerivesFrom: []string{"c"}},
			{ID: "t1", Name: "t1", DerivesFrom: []string{"a", "b"}},
			{ID: "t2", Name: "t2", DerivesFrom: []string{"a", "b"}},
			{ID: "t3", Name: "t3", DerivesFrom: []string{"a", "b"}},
		}
		g := graph.New(&models.Sheet{Course: "T", Title: "FF09 AND", Formulas: fs})
		budget := 6.0
		results, err := CompareObjectivePolicies(g, ObjectiveRequest{
			Targets:      []string{"s", "t1", "t2", "t3"},
			LearningTime: ff09Times(map[string]float64{"a": 3, "b": 3, "c": 2, "s": 100, "t1": 100, "t2": 100, "t3": 100}),
			Budget:       &budget,
		})
		if err != nil {
			t.Fatalf("AND fixture: %v", err)
		}
		exact := ff09Policy(t, results, ObjectiveMaxImportanceAtBudget)
		greedy := ff09Policy(t, results, ObjectiveGreedyBudgeted)
		if exact.ObjectiveValue != 3 || !reflect.DeepEqual(exact.Set, []string{"a", "b"}) {
			t.Errorf("exact = %v value %v, want [a b] value 3", exact.Set, exact.ObjectiveValue)
		}
		if greedy.ObjectiveValue != 1 || !reflect.DeepEqual(greedy.CoveredTargets, []string{"s"}) {
			t.Errorf("greedy covered %v value %v, want [s] value 1", greedy.CoveredTargets, greedy.ObjectiveValue)
		}
		if greedy.SolutionKind != SolutionHeuristic || greedy.SolutionKind == SolutionExact {
			t.Errorf("greedy kind = %q, want HEURISTIC and never EXACT", greedy.SolutionKind)
		}
		if !strings.Contains(greedy.Explanation, "HEURISTIC") {
			t.Errorf("greedy explanation does not carry the HEURISTIC label: %q", greedy.Explanation)
		}
	})

	t.Run("ValidationFailsClosed", func(t *testing.T) {
		g := ff09Model1()
		budget := 7.0
		good := ObjectiveRequest{
			Targets: []string{"t"}, LearningTime: ff09Times(map[string]float64{"a": 1}),
			Budget: &budget,
		}
		if _, err := CompareObjectivePolicies(g, good); err != nil {
			t.Fatalf("baseline request rejected: %v", err)
		}
		bad := good
		bad.LearningTime = nil
		if _, err := CompareObjectivePolicies(g, bad); err == nil {
			t.Error("missing stated learning time accepted")
		}
		bad = good
		bad.Budget = nil
		if _, err := CompareObjectivePolicies(g, bad); err == nil {
			t.Error("missing budget accepted")
		}
		neg := -1.0
		bad = good
		bad.Budget = &neg
		if _, err := CompareObjectivePolicies(g, bad); err == nil {
			t.Error("negative budget accepted")
		}
		bad = good
		bad.Importance = map[string]float64{"u": 1}
		if _, err := CompareObjectivePolicies(g, bad); err == nil {
			t.Error("importance for a non-target accepted")
		}
		bad = good
		bad.Importance = map[string]float64{"t": math.NaN()}
		if _, err := CompareObjectivePolicies(g, bad); err == nil {
			t.Error("NaN importance accepted")
		}
		bad = good
		bad.Targets = []string{"nope"}
		if _, err := CompareObjectivePolicies(g, bad); err == nil {
			t.Error("unknown target accepted")
		}
	})
}

// ff09RobustOracleGraph rebuilds the robust graph from the sheet in
// the test, independently of the implementation: a path survives
// only when its rule is certified and states no assumptions.
func ff09RobustOracleGraph(sheet *models.Sheet) *graph.Graph {
	var fs []models.Formula
	for _, f := range sheet.Formulas {
		nf := models.Formula{ID: f.ID, Name: f.Name}
		var kept [][]string
		var rules []models.DerivationRule
		for i, p := range f.AllPaths() {
			rule := f.RuleFor(i)
			if rule.Certified() && strings.TrimSpace(rule.Assumptions) == "" {
				kept = append(kept, p)
				rules = append(rules, rule)
			}
		}
		if len(kept) > 0 {
			nf.DerivesFrom = kept[0]
			nf.AltDerivesFrom = kept[1:]
			nf.DerivationRules = rules
		}
		fs = append(fs, nf)
	}
	return graph.New(&models.Sheet{Course: sheet.Course, Title: sheet.Title, Formulas: fs})
}

func TestStage3Formulaforge09Oracle(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	for trial := 0; trial < 120; trial++ {
		n := 4 + rng.Intn(5) // 4..8 formulas
		ids := make([]string, n)
		for i := range ids {
			ids[i] = string(rune('a' + i))
		}
		var fs []models.Formula
		for i, id := range ids {
			f := models.Formula{ID: id, Name: id}
			if i > 0 && rng.Float64() < 0.8 {
				// One or two alternative paths over earlier ids.
				for alt := 0; alt < 1+rng.Intn(2); alt++ {
					var path []string
					for j := 0; j < i; j++ {
						if rng.Float64() < 0.45 {
							path = append(path, ids[j])
						}
					}
					if len(path) == 0 {
						path = []string{ids[rng.Intn(i)]}
					}
					rule := models.DerivationRule{Status: models.StatusReviewed}
					switch rng.Intn(4) {
					case 0:
						rule.Assumptions = "ideal case only"
					case 1:
						rule.Status = models.StatusUnreviewed
					}
					if alt == 0 {
						f.DerivesFrom = path
					} else {
						f.AltDerivesFrom = append(f.AltDerivesFrom, path)
					}
					f.DerivationRules = append(f.DerivationRules, rule)
				}
			}
			fs = append(fs, f)
		}
		sheet := &models.Sheet{Course: "T", Title: "oracle", Formulas: fs}
		g := graph.New(sheet)
		robustG := ff09RobustOracleGraph(sheet)

		targets := ids[n-2:]
		times := map[string]float64{}
		for _, id := range ids {
			times[id] = float64(rng.Intn(6)) // zero times included
		}
		importance := map[string]float64{targets[0]: float64(rng.Intn(5)), targets[1]: float64(1 + rng.Intn(5))}
		budget := float64(rng.Intn(9))
		req := ObjectiveRequest{
			Targets: targets, LearningTime: ff09Times(times),
			Importance: importance, Budget: &budget,
		}
		results, err := CompareObjectivePolicies(g, req)
		if err != nil {
			t.Fatalf("trial %d: %v", trial, err)
		}

		// Exhaustive oracle over every subset of every formula.
		bestFewest := math.Inf(1)
		bestTime := math.Inf(1)
		bestCount := -1.0
		bestImportance := -1.0
		bestRobust := -1.0
		for mask := 0; mask < 1<<n; mask++ {
			known := map[string]bool{}
			cost := 0.0
			size := 0
			for i, id := range ids {
				if mask&(1<<i) != 0 {
					known[id] = true
					cost += times[id]
					size++
				}
			}
			closed := g.Closure(known)
			covered := 0
			imp := 0.0
			for _, tg := range targets {
				if closed[tg] {
					covered++
					imp += importance[tg]
				}
			}
			if covered == len(targets) {
				if float64(size) < bestFewest {
					bestFewest = float64(size)
				}
				if cost < bestTime {
					bestTime = cost
				}
			}
			if cost <= budget {
				if float64(covered) > bestCount {
					bestCount = float64(covered)
				}
				if imp > bestImportance {
					bestImportance = imp
				}
				robustClosed := robustG.Closure(known)
				robustCovered := 0
				for _, tg := range targets {
					if robustClosed[tg] {
						robustCovered++
					}
				}
				if float64(robustCovered) > bestRobust {
					bestRobust = float64(robustCovered)
				}
			}
		}

		checks := []struct {
			objective string
			want      float64
		}{
			{ObjectiveFewestMemorized, bestFewest},
			{ObjectiveMinLearningTime, bestTime},
			{ObjectiveMaxTargetsAtBudget, bestCount},
			{ObjectiveMaxImportanceAtBudget, bestImportance},
			{ObjectiveRobustCoverage, bestRobust},
		}
		for _, c := range checks {
			r := ff09Policy(t, results, c.objective)
			if r.SolutionKind != SolutionExact {
				t.Errorf("trial %d %s kind = %q, want EXACT", trial, c.objective, r.SolutionKind)
			}
			if math.Abs(r.ObjectiveValue-c.want) > 1e-9 {
				t.Errorf("trial %d %s value = %v, oracle %v (set %v)", trial, c.objective, r.ObjectiveValue, c.want, r.Set)
			}
			// The returned set must actually achieve the claim.
			known := map[string]bool{}
			cost := 0.0
			for _, id := range r.Set {
				known[id] = true
				cost += times[id]
			}
			if math.Abs(cost-r.TotalLearningTime) > 1e-9 {
				t.Errorf("trial %d %s total time = %v, set sums to %v", trial, c.objective, r.TotalLearningTime, cost)
			}
			closed := g.Closure(known)
			if c.objective == ObjectiveRobustCoverage {
				closed = robustG.Closure(known)
			}
			for _, tg := range r.CoveredTargets {
				if !closed[tg] {
					t.Errorf("trial %d %s claims %s covered but closure does not derive it", trial, c.objective, tg)
				}
			}
			if r.Budget != nil && cost > *r.Budget+1e-9 {
				t.Errorf("trial %d %s set costs %v over budget %v", trial, c.objective, cost, *r.Budget)
			}
		}
		greedy := ff09Policy(t, results, ObjectiveGreedyBudgeted)
		if greedy.SolutionKind != SolutionHeuristic {
			t.Errorf("trial %d greedy kind = %q, want HEURISTIC", trial, greedy.SolutionKind)
		}
		if greedy.ObjectiveValue > bestImportance+1e-9 {
			t.Errorf("trial %d greedy value %v beats exact optimum %v", trial, greedy.ObjectiveValue, bestImportance)
		}
		if greedy.TotalLearningTime > budget+1e-9 {
			t.Errorf("trial %d greedy costs %v over budget %v", trial, greedy.TotalLearningTime, budget)
		}
	}
}
