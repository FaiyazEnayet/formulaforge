// Stage 3 FF-08 regression: cost-aware planning flags on the
// graph command. The flags are opt-in; target weights without a
// budget are an error because weights exist only in the
// partial-coverage objective.
package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
	"github.com/FaiyazEnayet/formulaforge/internal/planner"
)

func TestStage3Formulaforge08CLI(t *testing.T) {
	sheet := &models.Sheet{Course: "T", Title: "FF08", Formulas: []models.Formula{
		{ID: "a", Name: "a"},
		{ID: "b", Name: "b"},
		{ID: "c", Name: "c"},
		{ID: "t", Name: "t", DerivesFrom: []string{"c"}, AltDerivesFrom: [][]string{{"a", "b"}}},
	}}
	g := graph.New(sheet)

	plan, err := buildCostAwarePlan(g, sheet, []string{"t"}, costAwareOptions{
		enabled:   true,
		costsSpec: "a=2,b=3,c=10,t=100",
		note:      "minutes I expect each formula to take",
	})
	if err != nil {
		t.Fatalf("buildCostAwarePlan: %v", err)
	}
	if plan.Objective != planner.ObjectiveMinCostFullCoverage ||
		!reflect.DeepEqual(plan.ChosenNodes, []string{"a", "b"}) ||
		plan.TotalObjective != 5 {
		t.Errorf("plan = %s %v total %v, want full coverage [a b] at 5",
			plan.Objective, plan.ChosenNodes, plan.TotalObjective)
	}

	if _, err := buildCostAwarePlan(g, sheet, []string{"t"}, costAwareOptions{
		enabled:     true,
		weightsSpec: "t=5",
	}); err == nil || !strings.Contains(err.Error(), "partial-coverage") {
		t.Errorf("weights without budget: err = %v, want a partial-coverage error", err)
	}

	plan, err = buildCostAwarePlan(g, sheet, []string{"t"}, costAwareOptions{
		enabled:     true,
		costsSpec:   "a=2,b=3,c=10,t=100",
		weightsSpec: "t=5",
		budget:      4,
		budgetSet:   true,
	})
	if err != nil {
		t.Fatalf("buildCostAwarePlan partial: %v", err)
	}
	if plan.Objective != planner.ObjectivePartialCoverage ||
		len(plan.UncoveredTargets) != 1 || plan.CoveredWeight != 0 {
		t.Errorf("partial plan = %s uncovered %v weight %v, want partial coverage with t uncovered at weight 0",
			plan.Objective, plan.UncoveredTargets, plan.CoveredWeight)
	}

	for name, spec := range map[string]string{
		"missing value": "a",
		"not a number":  "a=soon",
		"duplicate id":  "a=1,a=2",
		"empty":         " , ",
	} {
		if _, err := parseIDFloatSpec(spec, "acquisition cost"); err == nil {
			t.Errorf("%s spec %q: want error", name, spec)
		}
	}
}
