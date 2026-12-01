// Stage 3 FF-10 fixtures: counterfactual plan comparison.
//
// This file pins what the planner adds: plans compared under
// controlled edge removals, prior-knowledge changes, and cost
// changes, with each perturbed plan carrying a witness that
// replays cleanly, and the cost-aware search returning the exact
// cheapest set, checked against exhaustive enumeration.
package planner

import (
	"reflect"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// ff10CounterfactualSheet is a hand-built sheet with a known
// optimum. Roots: a, b, c, d. Targets t1 and t2 each derive
// through {c} or through a two-member path sharing a, so the
// baseline plan for both is {c} (size 1, cost 1). x derives from
// {b} alone, so removing its only edge makes it a root.
const ff10CounterfactualSheet = `
course: TEST
title: FF-10 counterfactual fixture
description: plan comparison under perturbations
formulas:
  - id: a
    name: Aye
    topic: Basics
    latex: a
    description: root
  - id: b
    name: Bee
    topic: Basics
    latex: b
    description: root
  - id: c
    name: Cee
    topic: Basics
    latex: c
    description: root
  - id: d
    name: Dee
    topic: Basics
    latex: d
    description: root
  - id: t1
    name: Tee One
    topic: Basics
    latex: t1
    description: builds on c, or on a and b
    derives_from: [c]
    alt_derives_from: [[a, b]]
  - id: t2
    name: Tee Two
    topic: Basics
    latex: t2
    description: builds on c, or on a and d
    derives_from: [c]
    alt_derives_from: [[a, d]]
  - id: x
    name: Ex
    topic: Basics
    latex: x
    description: builds on b alone
    derives_from: [b]
`

func loadFF10PlannerSheet(t *testing.T) *graph.Graph {
	t.Helper()
	s, err := models.Load([]byte(ff10CounterfactualSheet))
	if err != nil {
		t.Fatalf("fixture sheet failed to load: %v", err)
	}
	return graph.New(s)
}

// bruteForceMinCost is the exhaustive oracle for the cost-aware
// search: the cheapest memorize-set cost whose closure covers every
// target.
func bruteForceMinCost(g *graph.Graph, targets, prior []string, costs map[string]int) int {
	nodes := g.Nodes
	best := -1
	for mask := 0; mask < (1 << len(nodes)); mask++ {
		known := map[string]bool{}
		for _, p := range prior {
			known[p] = true
		}
		cost := 0
		for i, n := range nodes {
			if mask>>i&1 == 1 {
				known[n] = true
				cost += costOf(costs, n)
			}
		}
		if best >= 0 && cost >= best {
			continue
		}
		cl := g.Closure(known)
		ok := true
		for _, tgt := range targets {
			if !cl[tgt] {
				ok = false
				break
			}
		}
		if ok {
			best = cost
		}
	}
	return best
}

func TestStage3Formulaforge10Counterfactual(t *testing.T) {
	targets := []string{"t1", "t2"}

	t.Run("BaselinePlan", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		plan, err := PlanFor(g, targets, nil, nil)
		if err != nil {
			t.Fatalf("PlanFor: %v", err)
		}
		if !reflect.DeepEqual(plan.MemorizeSet, []string{"c"}) {
			t.Errorf("baseline set = %v, want [c]", plan.MemorizeSet)
		}
		if plan.Cost != 1 || plan.Proof != graph.ProofOptimal {
			t.Errorf("baseline cost = %d proof = %q, want 1 OPTIMAL", plan.Cost, plan.Proof)
		}
		if err := g.ReplayWitness(plan.Witness); err != nil {
			t.Errorf("baseline witness failed to replay: %v", err)
		}
	})

	t.Run("EdgeRemovalChangesPlan", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		cmp, err := Compare(g, targets, nil, nil, []Perturbation{
			{Kind: PerturbRemoveEdge, From: "c", To: "t1"},
		})
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if len(cmp.Changes) != 1 {
			t.Fatalf("comparison has %d changes, want 1", len(cmp.Changes))
		}
		ch := cmp.Changes[0]
		// t1 loses its {c} path, so it must be memorized directly
		// (t1 plus c for t2) instead of sharing c: size 1 to 2.
		if !reflect.DeepEqual(ch.Plan.MemorizeSet, []string{"c", "t1"}) {
			t.Errorf("perturbed set = %v, want [c t1]", ch.Plan.MemorizeSet)
		}
		if !ch.Changed || ch.SizeDelta != 1 || ch.CostDelta != 1 {
			t.Errorf("change = %+v, want changed with size delta 1 and cost delta 1", ch)
		}
		if !reflect.DeepEqual(ch.Added, []string{"t1"}) || len(ch.Removed) != 0 {
			t.Errorf("added = %v removed = %v, want added [t1] removed []", ch.Added, ch.Removed)
		}
	})

	t.Run("EdgeRemovalCanMakeARoot", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		cmp, err := Compare(g, []string{"x"}, nil, nil, []Perturbation{
			{Kind: PerturbRemoveEdge, From: "b", To: "x"},
		})
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		ch := cmp.Changes[0]
		if !reflect.DeepEqual(ch.Plan.MemorizeSet, []string{"x"}) {
			t.Errorf("perturbed set = %v, want [x] (x lost its only derivation)", ch.Plan.MemorizeSet)
		}
		if len(ch.Plan.Witness.Steps) != 0 {
			t.Errorf("perturbed witness has %d steps, want 0 (x is now a root)", len(ch.Plan.Witness.Steps))
		}
	})

	t.Run("AddPriorEmptiesPlan", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		cmp, err := Compare(g, targets, nil, nil, []Perturbation{
			{Kind: PerturbAddPrior, ID: "c"},
		})
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		ch := cmp.Changes[0]
		if len(ch.Plan.MemorizeSet) != 0 {
			t.Errorf("perturbed set = %v, want [] (c is now known)", ch.Plan.MemorizeSet)
		}
		if !ch.Changed || ch.SizeDelta != -1 {
			t.Errorf("change = %+v, want changed with size delta -1", ch)
		}
	})

	t.Run("RemovePriorRestoresPlan", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		cmp, err := Compare(g, targets, []string{"c"}, nil, []Perturbation{
			{Kind: PerturbRemovePrior, ID: "c"},
		})
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if len(cmp.Baseline.MemorizeSet) != 0 {
			t.Errorf("baseline set = %v, want [] (c is prior)", cmp.Baseline.MemorizeSet)
		}
		ch := cmp.Changes[0]
		if !reflect.DeepEqual(ch.Plan.MemorizeSet, []string{"c"}) {
			t.Errorf("perturbed set = %v, want [c]", ch.Plan.MemorizeSet)
		}
	})

	t.Run("CostChangeFlipsPlan", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		cmp, err := Compare(g, targets, nil, nil, []Perturbation{
			{Kind: PerturbSetCost, ID: "c", Cost: 5},
		})
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		ch := cmp.Changes[0]
		// Memorizing c now costs 5, while memorizing both targets
		// directly costs 2, so the cheapest plan stops sharing c.
		if !reflect.DeepEqual(ch.Plan.MemorizeSet, []string{"t1", "t2"}) {
			t.Errorf("perturbed set = %v, want [t1 t2]", ch.Plan.MemorizeSet)
		}
		if ch.Plan.Cost != 2 || ch.CostDelta != 1 {
			t.Errorf("perturbed cost = %d delta = %d, want 2 and 1", ch.Plan.Cost, ch.CostDelta)
		}
		if !ch.Changed || ch.SizeDelta != 1 {
			t.Errorf("change = %+v, want changed with size delta 1", ch)
		}
		if err := g.ReplayWitness(ch.Plan.Witness); err != nil {
			t.Errorf("perturbed witness failed to replay: %v", err)
		}
	})

	t.Run("CostChangeFlipsToAlternativeDerivation", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		// Memorizing a target directly is expensive here, so the
		// plan must flip to a derivation instead of to the targets.
		costs := map[string]int{"t1": 10, "t2": 10}
		cmp, err := Compare(g, targets, nil, costs, []Perturbation{
			{Kind: PerturbSetCost, ID: "c", Cost: 5},
		})
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if !reflect.DeepEqual(cmp.Baseline.MemorizeSet, []string{"c"}) {
			t.Fatalf("baseline set = %v, want [c]", cmp.Baseline.MemorizeSet)
		}
		ch := cmp.Changes[0]
		// Memorizing c now costs 5, while the shared alternative
		// {a, b, d} costs 3, so the cheapest plan flips to it.
		if !reflect.DeepEqual(ch.Plan.MemorizeSet, []string{"a", "b", "d"}) {
			t.Errorf("perturbed set = %v, want [a b d]", ch.Plan.MemorizeSet)
		}
		if ch.Plan.Cost != 3 || ch.CostDelta != 2 {
			t.Errorf("perturbed cost = %d delta = %d, want 3 and 2", ch.Plan.Cost, ch.CostDelta)
		}
		if !ch.Changed || ch.SizeDelta != 2 {
			t.Errorf("change = %+v, want changed with size delta 2", ch)
		}
		if err := g.ReplayWitness(ch.Plan.Witness); err != nil {
			t.Errorf("perturbed witness failed to replay: %v", err)
		}
	})

	t.Run("CostSearchMatchesExhaustiveOracle", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		cases := []struct {
			targets []string
			prior   []string
			costs   map[string]int
		}{
			{[]string{"t1", "t2"}, nil, nil},
			{[]string{"t1", "t2"}, nil, map[string]int{"c": 5}},
			{[]string{"t1", "t2"}, nil, map[string]int{"a": 4, "b": 1, "c": 2, "d": 1}},
			{[]string{"t1"}, []string{"d"}, map[string]int{"c": 3}},
			{[]string{"t1", "t2", "x"}, nil, map[string]int{"b": 6}},
			{[]string{"x"}, nil, map[string]int{"b": 2}},
		}
		for _, tc := range cases {
			plan, err := PlanFor(g, tc.targets, tc.prior, tc.costs)
			if err != nil {
				t.Fatalf("PlanFor %+v: %v", tc, err)
			}
			want := bruteForceMinCost(g, tc.targets, tc.prior, tc.costs)
			if plan.Cost != want {
				t.Errorf("PlanFor %+v: cost = %d, exhaustive oracle = %d", tc, plan.Cost, want)
			}
			// With unit costs the cheapest set is a smallest set,
			// and the paths-first branch order returns the same
			// set MinMemorizeFor returns.
			if tc.costs == nil {
				set, err := g.MinMemorizeFor(tc.targets, tc.prior)
				if err != nil {
					t.Fatalf("MinMemorizeFor %+v: %v", tc, err)
				}
				if len(plan.MemorizeSet) != len(set) {
					t.Errorf("PlanFor %+v: set size = %d, MinMemorizeFor size = %d", tc, len(plan.MemorizeSet), len(set))
				}
				if !reflect.DeepEqual(plan.MemorizeSet, set) {
					t.Errorf("PlanFor %+v: set = %v, MinMemorizeFor set = %v", tc, plan.MemorizeSet, set)
				}
			}
		}
	})

	t.Run("InvalidPerturbationsAreErrors", func(t *testing.T) {
		g := loadFF10PlannerSheet(t)
		bad := [][]Perturbation{
			{{Kind: PerturbRemoveEdge, From: "d", To: "t1"}},
			{{Kind: PerturbRemoveEdge, From: "zzz", To: "t1"}},
			{{Kind: PerturbAddPrior, ID: "zzz"}},
			{{Kind: PerturbRemovePrior, ID: "c"}},
			{{Kind: PerturbSetCost, ID: "c", Cost: 0}},
			{{Kind: PerturbSetCost, ID: "zzz", Cost: 2}},
			{{Kind: "teleport", ID: "c"}},
		}
		for _, ps := range bad {
			if _, err := Compare(g, targets, nil, nil, ps); err == nil {
				t.Errorf("Compare accepted invalid perturbations %+v", ps)
			}
		}
		// Adding a formula that is already prior knowledge errors.
		if _, err := Compare(g, targets, []string{"c"}, nil, []Perturbation{{Kind: PerturbAddPrior, ID: "c"}}); err == nil {
			t.Error("Compare accepted adding prior knowledge that is already prior")
		}
		// The baseline inputs are never modified by a comparison.
		prior := []string{"a"}
		if _, err := Compare(g, targets, prior, nil, []Perturbation{{Kind: PerturbAddPrior, ID: "c"}}); err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if !reflect.DeepEqual(prior, []string{"a"}) {
			t.Errorf("caller prior was modified: %v", prior)
		}
	})
}
