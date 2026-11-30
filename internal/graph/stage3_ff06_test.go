// Stage 3 FF-06 fixtures: budgeted target solver with a
// truth-preserving status and witnesses.
//
// FO4 pinned the bounded search itself (budgets, cancellation,
// honest bounds, determinism). This file pins what FF-06 adds on
// top: the proof-status enum (OPTIMAL, FEASIBLE_UNPROVEN,
// BUDGET_EXHAUSTED), the validated feasibility witness carried on
// every result, and the separate expanded, pruned, and elapsed
// counters. A valid witness proves coverage only, never
// optimality, and a stopped search never reports ProofOptimal.
package graph

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestStage3Formulaforge06(t *testing.T) {
	t.Run("ProofStatusEnum", func(t *testing.T) {
		g := fo4BoundedSheet()
		targets := []string{"t1", "t2"}

		optimal, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 10000})
		if err != nil {
			t.Fatalf("MinMemorizeForBounded: %v", err)
		}
		if optimal.Proof != ProofOptimal {
			t.Errorf("completed run Proof = %q, want %q", optimal.Proof, ProofOptimal)
		}
		if !optimal.Exact || optimal.Status() != "optimal" {
			t.Errorf("completed run Exact=%v Status=%q, want true and %q", optimal.Exact, optimal.Status(), "optimal")
		}

		exhausted, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 1})
		if err != nil {
			t.Fatalf("MinMemorizeForBounded: %v", err)
		}
		if exhausted.Proof != ProofBudgetExhausted {
			t.Errorf("budget-exhausted run Proof = %q, want %q", exhausted.Proof, ProofBudgetExhausted)
		}
		if exhausted.Exact || exhausted.Status() != "budget-exhausted" {
			t.Errorf("budget-exhausted run Exact=%v Status=%q, want false and %q", exhausted.Exact, exhausted.Status(), "budget-exhausted")
		}

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		canceled, err := g.MinMemorizeForBounded(ctx, targets, nil, SearchBudget{})
		if err == nil {
			t.Fatal("canceled run returned no error, want context.Canceled")
		}
		if canceled.Proof != ProofFeasibleUnproven {
			t.Errorf("canceled run Proof = %q, want %q", canceled.Proof, ProofFeasibleUnproven)
		}
		if canceled.Exact || canceled.Status() != "canceled" {
			t.Errorf("canceled run Exact=%v Status=%q, want false and %q", canceled.Exact, canceled.Status(), "canceled")
		}
	})

	t.Run("WitnessReplayDerivesTargets", func(t *testing.T) {
		g := fo4BoundedSheet()
		targets := []string{"t1", "t2"}
		for _, budget := range []SearchBudget{{MaxNodes: 10000}, {MaxNodes: 1}, {MaxDuration: time.Nanosecond}} {
			res, err := g.MinMemorizeForBounded(context.Background(), targets, nil, budget)
			if err != nil {
				t.Fatalf("budget %+v: %v", budget, err)
			}
			if err := g.CheckFeasibilityWitness(res.Witness); err != nil {
				t.Errorf("budget %+v: witness rejected: %v", budget, err)
			}
			if fmt.Sprint(res.Witness.Set) != fmt.Sprint(res.Set) {
				t.Errorf("budget %+v: witness set %v, result set %v", budget, res.Witness.Set, res.Set)
			}
			if !fo4Feasible(g, res.Witness.Set, targets, nil) {
				t.Errorf("budget %+v: witness set %v does not derive targets", budget, res.Witness.Set)
			}
		}
		// The unbounded optimum carries a witness too.
		opt, err := g.MinMemorizeFor(targets, nil)
		if err != nil {
			t.Fatalf("MinMemorizeFor: %v", err)
		}
		w, err := g.FeasibilityWitness(targets, nil, opt)
		if err != nil {
			t.Fatalf("FeasibilityWitness: %v", err)
		}
		if err := g.CheckFeasibilityWitness(w); err != nil {
			t.Errorf("unbounded optimum witness rejected: %v", err)
		}
		// Targets already known need no memorization; the empty set
		// still carries a valid witness.
		known, err := g.MinMemorizeForBounded(context.Background(), []string{"c"}, []string{"c"}, SearchBudget{})
		if err != nil {
			t.Fatalf("MinMemorizeForBounded: %v", err)
		}
		if len(known.Set) != 0 || known.Proof != ProofOptimal {
			t.Errorf("already-known run set %v proof %q, want [] and OPTIMAL", known.Set, known.Proof)
		}
		if err := g.CheckFeasibilityWitness(known.Witness); err != nil {
			t.Errorf("already-known witness rejected: %v", err)
		}
	})

	t.Run("WitnessRejectsTampering", func(t *testing.T) {
		g := fo4BoundedSheet()
		targets := []string{"t1", "t2"}
		res, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 1})
		if err != nil {
			t.Fatalf("MinMemorizeForBounded: %v", err)
		}
		// Dropping a derivation step leaves a derived formula
		// unwitnessed.
		dropped := res.Witness
		dropped.Derivations = map[string][]string{}
		for id, path := range res.Witness.Derivations {
			dropped.Derivations[id] = path
		}
		for id := range dropped.Derivations {
			delete(dropped.Derivations, id)
			break
		}
		if err := g.CheckFeasibilityWitness(dropped); err == nil {
			t.Error("witness with a dropped derivation step passed, want rejection")
		}
		// A derivation step that is not a whole path is rejected.
		wrong := res.Witness
		wrong.Derivations = map[string][]string{}
		for id, path := range res.Witness.Derivations {
			wrong.Derivations[id] = path
		}
		for id := range wrong.Derivations {
			wrong.Derivations[id] = []string{"a"}
			break
		}
		if err := g.CheckFeasibilityWitness(wrong); err == nil {
			t.Error("witness with a partial derivation path passed, want rejection")
		}
		// A witness claiming an underived target is rejected.
		claimed := res.Witness
		claimed.Targets = []string{"t1", "t2", "d"}
		// d is a root the set does not memorize, so replay cannot
		// derive it; build the claim on a set that omits it.
		claimed.Set = []string{"c"}
		claimed.Derivations = map[string][]string{"t1": {"c"}, "t2": {"c"}}
		if err := g.CheckFeasibilityWitness(claimed); err == nil {
			t.Error("witness claiming an underived target passed, want rejection")
		}
		// Building a witness for a set that does not cover the
		// targets is an error, not a witness.
		if _, err := g.FeasibilityWitness(targets, nil, []string{"a"}); err == nil {
			t.Error("FeasibilityWitness([a]) for t1, t2 succeeded, want an error")
		}
		if _, err := g.FeasibilityWitness([]string{"nope"}, nil, nil); err == nil {
			t.Error("FeasibilityWitness with an unknown target succeeded, want an error")
		}
	})

	t.Run("CountersSeparateAndDeterministic", func(t *testing.T) {
		g := fo4BoundedSheet()
		targets := []string{"t1", "t2"}
		first, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 1})
		if err != nil {
			t.Fatalf("first run: %v", err)
		}
		second, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 1})
		if err != nil {
			t.Fatalf("second run: %v", err)
		}
		if first.NodesExpanded != first.NodesVisited || first.NodesVisited != 1 {
			t.Errorf("expanded %d visited %d, want both 1", first.NodesExpanded, first.NodesVisited)
		}
		if first.NodesPruned != second.NodesPruned {
			t.Errorf("pruned differs across identical runs: %d vs %d", first.NodesPruned, second.NodesPruned)
		}
		if first.NodesExpanded != second.NodesExpanded || first.Elapsed < 0 || second.Elapsed < 0 {
			t.Errorf("identical runs differ or report negative elapsed: %+v vs %+v", first, second)
		}
		if fmt.Sprint(first.Witness.Derivations) != fmt.Sprint(second.Witness.Derivations) {
			t.Error("identical runs produced different witnesses")
		}
		// A completed run reports expanded and pruned separately,
		// and expanded still equals the visited count.
		done, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{})
		if err != nil {
			t.Fatalf("completed run: %v", err)
		}
		if done.NodesExpanded != done.NodesVisited {
			t.Errorf("completed run expanded %d visited %d, want equal", done.NodesExpanded, done.NodesVisited)
		}
		if done.NodesPruned < 0 || done.Elapsed < 0 {
			t.Errorf("completed run pruned %d elapsed %v, want non-negative", done.NodesPruned, done.Elapsed)
		}
	})

	t.Run("NoFalseOptimalityOnGeneratedDAGs", func(t *testing.T) {
		families := []fo6Family{fo6Sparse, fo6AndHeavy, fo6OrHeavy, fo6Bottleneck, fo6DenseMixed}
		for _, family := range families {
			for seed := int64(0); seed < 3; seed++ {
				spec := fo6RandomSpec(seed, 12, family)
				g, idOf := fo6Graph(spec, 1000+seed)
				targets := fo6IDs(idOf, []int{9, 10, 11})
				oracle := fo6ExhaustiveMinSize(g, targets, nil)
				res, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 8})
				if err != nil {
					t.Fatalf("%s seed %d: %v", family, seed, err)
				}
				if err := g.CheckFeasibilityWitness(res.Witness); err != nil {
					t.Errorf("%s seed %d: witness rejected: %v", family, seed, err)
				}
				if !res.Exact && res.Proof == ProofOptimal {
					t.Errorf("%s seed %d: stopped search reports ProofOptimal", family, seed)
				}
				if res.Proof == ProofOptimal && len(res.Set) != oracle {
					t.Errorf("%s seed %d: ProofOptimal set size %d, oracle %d", family, seed, len(res.Set), oracle)
				}
				if res.Exact != (res.Proof == ProofOptimal) {
					t.Errorf("%s seed %d: Exact=%v but Proof=%q", family, seed, res.Exact, res.Proof)
				}
				if res.LowerBound > oracle || oracle > res.UpperBound {
					t.Errorf("%s seed %d: bound %d <= oracle %d <= %d does not hold", family, seed, res.LowerBound, oracle, res.UpperBound)
				}
			}
		}
	})

	t.Run("StoppedSearchLeavesNoCorruptedPartialState", func(t *testing.T) {
		g := fo4BoundedSheet()
		targets := []string{"t1", "t2"}
		before, err := g.MinMemorizeFor(targets, nil)
		if err != nil {
			t.Fatalf("MinMemorizeFor before: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		canceled, err := g.MinMemorizeForBounded(ctx, targets, nil, SearchBudget{})
		if err == nil {
			t.Fatal("canceled run returned no error")
		}
		if !slices.IsSorted(canceled.Set) {
			t.Errorf("canceled set %v is not sorted", canceled.Set)
		}
		if err := g.CheckFeasibilityWitness(canceled.Witness); err != nil {
			t.Errorf("canceled witness rejected: %v", err)
		}
		after, err := g.MinMemorizeFor(targets, nil)
		if err != nil {
			t.Fatalf("MinMemorizeFor after: %v", err)
		}
		if fmt.Sprint(before) != fmt.Sprint(after) {
			t.Errorf("optimum changed across a canceled search: %v vs %v", before, after)
		}
		if len(g.Nodes) != 6 {
			t.Errorf("graph node count changed: %d, want 6", len(g.Nodes))
		}
	})
}
