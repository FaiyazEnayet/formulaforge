// Stage 3 FF-09 regression: the opt-in --objectives comparison on
// the graph command. Every named policy keeps its own objective
// name and explanation, the greedy variant is labelled HEURISTIC,
// and a budget is required because the budgeted policies are part
// of the comparison.
package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
	"github.com/FaiyazEnayet/formulaforge/internal/planner"
)

func TestStage3Formulaforge09CLI(t *testing.T) {
	sheet := &models.Sheet{Course: "T", Title: "FF09", Formulas: []models.Formula{
		{ID: "a", Name: "a"},
		{ID: "b", Name: "b"},
		{ID: "c", Name: "c"},
		{ID: "t", Name: "t", DerivesFrom: []string{"c"}, AltDerivesFrom: [][]string{{"a", "b"}}},
	}}
	g := graph.New(sheet)

	if _, err := buildObjectivePolicies(g, sheet, []string{"t"}, costAwareOptions{
		costsSpec: "a=2,b=3,c=10,t=100",
	}); err == nil || !strings.Contains(err.Error(), "--budget") {
		t.Errorf("objectives without budget: err = %v, want a --budget error", err)
	}

	policies, err := buildObjectivePolicies(g, sheet, []string{"t"}, costAwareOptions{
		costsSpec:   "a=2,b=3,c=10,t=100",
		weightsSpec: "t=5",
		budget:      6,
		budgetSet:   true,
	})
	if err != nil {
		t.Fatalf("buildObjectivePolicies: %v", err)
	}
	if len(policies) != 6 {
		t.Fatalf("got %d policies, want 5 exact plus the greedy heuristic", len(policies))
	}
	byObjective := map[string]planner.PolicyResult{}
	for _, p := range policies {
		if p.Explanation == "" {
			t.Errorf("%s has no explanation", p.Objective)
		}
		byObjective[p.Objective] = p
	}
	fewest := byObjective[planner.ObjectiveFewestMemorized]
	if !reflect.DeepEqual(fewest.Set, []string{"c"}) || fewest.SolutionKind != planner.SolutionExact {
		t.Errorf("fewest = %v (%s), want [c] EXACT", fewest.Set, fewest.SolutionKind)
	}
	fastest := byObjective[planner.ObjectiveMinLearningTime]
	if !reflect.DeepEqual(fastest.Set, []string{"a", "b"}) || fastest.ObjectiveValue != 5 {
		t.Errorf("min time = %v value %v, want [a b] value 5", fastest.Set, fastest.ObjectiveValue)
	}
	greedy := byObjective[planner.ObjectiveGreedyBudgeted]
	if greedy.SolutionKind != planner.SolutionHeuristic {
		t.Errorf("greedy kind = %q, want HEURISTIC", greedy.SolutionKind)
	}
}
