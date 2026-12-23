package graph

import (
	"reflect"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// priorFixture: a and b are roots, c needs both a and b together,
// d follows from c or from a alone, and e follows from d. Knowing
// a therefore already derives d and e through the alternative
// path, while c stays out of reach until b is learned too.
func priorFixture() *Graph {
	sheet := &models.Sheet{Formulas: []models.Formula{
		{ID: "a"},
		{ID: "b"},
		{ID: "c", DerivesFrom: []string{"a", "b"}},
		{ID: "d", DerivesFrom: []string{"c"}, AltDerivesFrom: [][]string{{"a"}}},
		{ID: "e", DerivesFrom: []string{"d"}},
	}}
	return New(sheet)
}

func TestPriorViewDerivableAndNext(t *testing.T) {
	g := priorFixture()
	view, err := g.PriorView([]string{"a", "a"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a"}; !reflect.DeepEqual(view.Known, want) {
		t.Errorf("Known = %v, want %v (duplicates collapsed)", view.Known, want)
	}
	if want := []string{"d", "e"}; !reflect.DeepEqual(view.Derivable, want) {
		t.Errorf("Derivable = %v, want %v (alternative path through a)", view.Derivable, want)
	}
	if want := []string{"b", "c"}; !reflect.DeepEqual(view.Remaining, want) {
		t.Errorf("Remaining = %v, want %v", view.Remaining, want)
	}
	// Learning b completes the AND path to c, so it makes c
	// derivable on top of itself. Learning c directly adds only
	// c, because d and e are already derivable. The ranking must
	// reflect that marginal gain, not structural leverage.
	if len(view.Next) != 2 {
		t.Fatalf("Next = %+v, want 2 candidates", view.Next)
	}
	if view.Next[0].ID != "b" || !reflect.DeepEqual(view.Next[0].Unlocks, []string{"c"}) {
		t.Errorf("Next[0] = %+v, want b unlocking [c]", view.Next[0])
	}
	if view.Next[1].ID != "c" || len(view.Next[1].Unlocks) != 0 {
		t.Errorf("Next[1] = %+v, want c unlocking nothing further", view.Next[1])
	}
	if want := []string{"b"}; !reflect.DeepEqual(view.MemorizeRest, want) {
		t.Errorf("MemorizeRest = %v, want %v", view.MemorizeRest, want)
	}
}

func TestPriorViewLimitAndValidation(t *testing.T) {
	g := priorFixture()
	view, err := g.PriorView([]string{"a"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Next) != 1 || view.Next[0].ID != "b" {
		t.Errorf("limited Next = %+v, want only b", view.Next)
	}
	if _, err := g.PriorView([]string{"nope"}, 0); err == nil {
		t.Error("PriorView accepted an unknown prior id")
	}
	if _, err := g.PriorView([]string{"a"}, -1); err == nil {
		t.Error("PriorView accepted a negative limit")
	}
	// Knowing every root derives the whole sheet: nothing remains
	// and there is no next formula to learn.
	full, err := g.PriorView([]string{"a", "b"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Remaining) != 0 || len(full.Next) != 0 || len(full.MemorizeRest) != 0 {
		t.Errorf("full prior view = %+v, want nothing remaining", full)
	}
}
