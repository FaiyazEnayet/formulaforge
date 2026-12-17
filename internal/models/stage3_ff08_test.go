// Stage 3 FF-08 regression: optional validated acquisition cost
// inputs on sheet formulas. A cost is a documented planning number:
// nonnegative and finite, with a user-supplied or empirical source
// and a note saying where it came from. Sheets without costs load
// exactly as before.
package models

import (
	"strings"
	"testing"
)

func TestStage3Formulaforge08SheetCosts(t *testing.T) {
	sheet, err := Load([]byte(`
course: T
title: Costs
formulas:
  - id: a
    name: A
    acquisition_cost: 2.5
    acquisition_cost_source: empirical
    acquisition_cost_note: median minutes in my timed drills
  - id: b
    name: B
    derives_from: [a]
    acquisition_cost: 0
    acquisition_cost_source: empirical
    acquisition_cost_note: median minutes in my timed drills
`))
	if err != nil {
		t.Fatalf("Load with documented costs: %v", err)
	}
	costs, source, note, err := sheet.AcquisitionCostInputs()
	if err != nil {
		t.Fatalf("AcquisitionCostInputs: %v", err)
	}
	if costs["a"] != 2.5 || costs["b"] != 0 || len(costs) != 2 {
		t.Errorf("costs = %v, want a=2.5 b=0", costs)
	}
	if source != "empirical" || note != "median minutes in my timed drills" {
		t.Errorf("source/note = %q/%q, want the documented pair", source, note)
	}

	plain, err := Load([]byte(`
course: T
title: Plain
formulas:
  - id: a
    name: A
`))
	if err != nil {
		t.Fatalf("Load without costs: %v", err)
	}
	costs, source, note, err = plain.AcquisitionCostInputs()
	if err != nil || len(costs) != 0 || source != "" || note != "" {
		t.Errorf("plain sheet inputs = %v %q %q %v, want empty", costs, source, note, err)
	}

	bad := map[string]string{
		"negative cost": `
course: T
title: Bad
formulas:
  - id: a
    name: A
    acquisition_cost: -1
    acquisition_cost_source: user-supplied
    acquisition_cost_note: my estimate
`,
		"undocumented cost": `
course: T
title: Bad
formulas:
  - id: a
    name: A
    acquisition_cost: 1
`,
		"unknown source": `
course: T
title: Bad
formulas:
  - id: a
    name: A
    acquisition_cost: 1
    acquisition_cost_source: true-difficulty
    acquisition_cost_note: trust me
`,
		"source without cost": `
course: T
title: Bad
formulas:
  - id: a
    name: A
    acquisition_cost_source: user-supplied
    acquisition_cost_note: my estimate
`,
	}
	for name, data := range bad {
		if _, err := Load([]byte(data)); err == nil {
			t.Errorf("%s: want a load error, got a sheet", name)
		}
	}

	mixed, err := Load([]byte(`
course: T
title: Mixed
formulas:
  - id: a
    name: A
    acquisition_cost: 1
    acquisition_cost_source: user-supplied
    acquisition_cost_note: my estimate
  - id: b
    name: B
    acquisition_cost: 2
    acquisition_cost_source: empirical
    acquisition_cost_note: timed drills
`))
	if err != nil {
		t.Fatalf("Load mixed documented costs: %v", err)
	}
	if _, _, _, err := mixed.AcquisitionCostInputs(); err == nil ||
		!strings.Contains(err.Error(), "disagree") {
		t.Errorf("mixed sources: err = %v, want a disagreement error", err)
	}
}
