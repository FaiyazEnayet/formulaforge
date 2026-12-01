// Stage 3 FF-10 fixtures: explainable derivation witnesses,
// uncertainty, and counterfactual plans.
//
// This file pins what FF-10 adds: the deterministic derivation
// witness as ordered rule firings with provenance and distinct
// known, memorized, derived, and assumed statuses; the independent
// witness replayer, which verifies every step against the graph and
// the sheet and rejects steps licensed by anything other than a
// reviewed rule (including conceptual links used as derivations);
// the graph uncertainty flag for unreviewed edges; and the rule
// that a witness proves coverage only, never optimality.
package graph

import (
	"context"
	"reflect"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// ff10FixtureSheet is a hand-built sheet with a known optimum and
// one of each status and uncertainty case.
//
// Roots: a, b, c, d. Targets t1 and t2 each derive through {c} or
// through a two-member path sharing a, so the optimum for both is
// {c} (size 1). m derives from {a} under a stated assumption, so
// its witness status is assumed, not derived, and n derives from
// m, so a witness for n has a two-step chain. t1 also carries an
// unreviewed alternative path, so any plan touching t1 is flagged
// uncertain even though the chosen step uses a reviewed rule. w
// derives from {a} only through an unreviewed rule, so it behaves
// as a root: it can be memorized but never derived. v derives from
// {b} and lists a as a conceptual prerequisite only, so a can never
// derive v.
const ff10FixtureSheet = `
course: TEST
title: FF-10 witness fixture
description: ordered witnesses, statuses, uncertainty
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
  - id: m
    name: Em
    topic: Basics
    latex: m
    description: builds on a under an assumption
    derives_from: [a]
    derivation_rules:
      - statement: "m follows from a under the stated assumption"
        reference: "ref-m"
        assumptions: "frictionless surface"
        status: reviewed
  - id: t1
    name: Tee One
    topic: Basics
    latex: t1
    description: builds on c, or on a and b
    derives_from: [c]
    alt_derives_from: [[a, b], [a]]
    derivation_rules:
      - statement: "t1 follows from c"
        reference: "ref-t1-c"
        status: reviewed
      - statement: "t1 follows from a and b"
        reference: "ref-t1-ab"
        status: reviewed
      - statement: "t1 follows from a alone"
        reference: "ref-t1-a"
        status: unreviewed
  - id: t2
    name: Tee Two
    topic: Basics
    latex: t2
    description: builds on c, or on a and d
    derives_from: [c]
    alt_derives_from: [[a, d]]
    derivation_rules:
      - statement: "t2 follows from c"
        reference: "ref-t2-c"
        status: reviewed
      - statement: "t2 follows from a and d"
        reference: "ref-t2-ad"
        status: reviewed
  - id: w
    name: Double U
    topic: Basics
    latex: w
    description: only an unreviewed derivation
    derives_from: [a]
    derivation_rules:
      - statement: "w follows from a"
        reference: "ref-w"
        status: unreviewed
  - id: v
    name: Vee
    topic: Basics
    latex: v
    description: builds on b, with a as a conceptual link
    derives_from: [b]
    conceptual_prerequisites: [a]
    derivation_rules:
      - statement: "v follows from b"
        reference: "ref-v"
        status: reviewed
  - id: n
    name: En
    topic: Basics
    latex: n
    description: builds on m, so the witness has a chain
    derives_from: [m]
    derivation_rules:
      - statement: "n follows from m"
        reference: "ref-n"
        status: reviewed
`

func loadFF10Sheet(t *testing.T) *Graph {
	t.Helper()
	s, err := models.Load([]byte(ff10FixtureSheet))
	if err != nil {
		t.Fatalf("fixture sheet failed to load: %v", err)
	}
	return New(s)
}

func TestStage3Formulaforge10(t *testing.T) {
	t.Run("WitnessIsOrderedAndProvenanced", func(t *testing.T) {
		g := loadFF10Sheet(t)
		targets := []string{"t1", "t2"}
		set, err := g.MinMemorizeFor(targets, nil)
		if err != nil {
			t.Fatalf("MinMemorizeFor: %v", err)
		}
		if !reflect.DeepEqual(set, []string{"c"}) {
			t.Fatalf("memorize set = %v, want [c]", set)
		}
		w, err := g.DerivationWitness(targets, nil, set)
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if len(w.Steps) != 2 {
			t.Fatalf("witness has %d steps, want 2", len(w.Steps))
		}
		// Steps are in topological order: every prerequisite is
		// known, memorized, or derived by an earlier step.
		available := map[string]bool{"c": true}
		for i, step := range w.Steps {
			for _, p := range step.Prerequisites {
				if !available[p] {
					t.Errorf("step %d (%s) uses prerequisite %s before it is available", i, step.Formula, p)
				}
			}
			available[step.Formula] = true
		}
		byFormula := map[string]WitnessStep{}
		for _, step := range w.Steps {
			byFormula[step.Formula] = step
		}
		s1 := byFormula["t1"]
		if !reflect.DeepEqual(s1.Prerequisites, []string{"c"}) {
			t.Errorf("t1 step prerequisites = %v, want [c]", s1.Prerequisites)
		}
		if s1.Statement != "t1 follows from c" || s1.Reference != "ref-t1-c" || s1.RuleIndex != 0 {
			t.Errorf("t1 step provenance = rule %d %q %q, want 0 %q %q", s1.RuleIndex, s1.Statement, s1.Reference, "t1 follows from c", "ref-t1-c")
		}
		if s1.Status != StatusDerived {
			t.Errorf("t1 step status = %q, want %q", s1.Status, StatusDerived)
		}
		if w.Statuses["c"] != StatusMemorized || w.Statuses["t1"] != StatusDerived || w.Statuses["t2"] != StatusDerived {
			t.Errorf("witness statuses = %v, want c memorized, t1/t2 derived", w.Statuses)
		}
		if err := g.ReplayWitness(w); err != nil {
			t.Errorf("replayer rejected a valid witness: %v", err)
		}
		// The witness agrees with the witness DAG.
		dag := g.Witnesses(toSet(set))
		for _, step := range w.Steps {
			if !sameSet(dag[step.Formula], step.Prerequisites) {
				t.Errorf("witness step for %s (%v) disagrees with witness DAG (%v)", step.Formula, step.Prerequisites, dag[step.Formula])
			}
		}
	})

	t.Run("KnownAndAssumedStatusesAreDistinct", func(t *testing.T) {
		g := loadFF10Sheet(t)
		w, err := g.DerivationWitness([]string{"m", "t2"}, []string{"c"}, []string{"a"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if w.Statuses["c"] != StatusKnown {
			t.Errorf("status of prior c = %q, want %q", w.Statuses["c"], StatusKnown)
		}
		if w.Statuses["a"] != StatusMemorized {
			t.Errorf("status of memorized a = %q, want %q", w.Statuses["a"], StatusMemorized)
		}
		if w.Statuses["m"] != StatusAssumed {
			t.Errorf("status of m = %q, want %q (its rule states assumptions)", w.Statuses["m"], StatusAssumed)
		}
		if w.Statuses["t2"] != StatusDerived {
			t.Errorf("status of t2 = %q, want %q", w.Statuses["t2"], StatusDerived)
		}
		var mStep *WitnessStep
		for i := range w.Steps {
			if w.Steps[i].Formula == "m" {
				mStep = &w.Steps[i]
			}
		}
		if mStep == nil {
			t.Fatal("witness has no step for m")
		}
		if mStep.Assumptions != "frictionless surface" || mStep.Reference != "ref-m" {
			t.Errorf("m step provenance = %q %q, want assumptions %q and reference %q", mStep.Assumptions, mStep.Reference, "frictionless surface", "ref-m")
		}
		if err := g.ReplayWitness(w); err != nil {
			t.Errorf("replayer rejected a valid witness: %v", err)
		}
	})

	t.Run("UncertaintyFlagMarksUnreviewedEdges", func(t *testing.T) {
		g := loadFF10Sheet(t)
		// t1 carries an unreviewed alternative path, so a plan
		// touching t1 is flagged even though the chosen step uses
		// a reviewed rule.
		w, err := g.DerivationWitness([]string{"t1"}, nil, []string{"c"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if !w.Uncertain || !reflect.DeepEqual(w.UncertainFormulas, []string{"t1"}) {
			t.Errorf("t1 witness uncertain = %v %v, want true [t1]", w.Uncertain, w.UncertainFormulas)
		}
		if err := g.ReplayWitness(w); err != nil {
			t.Errorf("replayer rejected a flagged witness: %v", err)
		}
		// t2 has no unreviewed path anywhere in its cone.
		w2, err := g.DerivationWitness([]string{"t2"}, nil, []string{"c"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if w2.Uncertain || len(w2.UncertainFormulas) != 0 {
			t.Errorf("t2 witness uncertain = %v %v, want false []", w2.Uncertain, w2.UncertainFormulas)
		}
		// w is only derivable through an unreviewed rule, so it
		// behaves as a root: memorizable, never derived, flagged.
		w3, err := g.DerivationWitness([]string{"w"}, nil, []string{"w"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if len(w3.Steps) != 0 {
			t.Errorf("w witness has %d steps, want 0 (w is not derived)", len(w3.Steps))
		}
		if !w3.Uncertain || !reflect.DeepEqual(w3.UncertainFormulas, []string{"w"}) {
			t.Errorf("w witness uncertain = %v %v, want true [w]", w3.Uncertain, w3.UncertainFormulas)
		}
		if err := g.ReplayWitness(w3); err != nil {
			t.Errorf("replayer rejected the w witness: %v", err)
		}
		// Deriving w from a is impossible: the only path is
		// unreviewed, so the set {a} does not cover it.
		if _, err := g.DerivationWitness([]string{"w"}, nil, []string{"a"}); err == nil {
			t.Error("DerivationWitness accepted set {a} for w, want an error (only path is unreviewed)")
		}
	})

	t.Run("ReplayerRejectsUnlicensedSteps", func(t *testing.T) {
		g := loadFF10Sheet(t)
		base, err := g.DerivationWitness([]string{"t1", "t2"}, nil, []string{"c"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		clone := func() DerivationWitness {
			w := base
			w.Steps = append([]WitnessStep{}, base.Steps...)
			w.Statuses = map[string]FormulaStatus{}
			for k, v := range base.Statuses {
				w.Statuses[k] = v
			}
			w.UncertainFormulas = append([]string{}, base.UncertainFormulas...)
			return w
		}
		tamper := func(name string, fn func(*DerivationWitness)) {
			t.Run(name, func(t *testing.T) {
				w := clone()
				fn(&w)
				if err := g.ReplayWitness(w); err == nil {
					t.Errorf("replayer accepted tampered witness (%s)", name)
				}
			})
		}
		// A step that is not a whole derivation path: drop a member.
		tamper("PartialPath", func(w *DerivationWitness) {
			for i := range w.Steps {
				if w.Steps[i].Formula == "t1" {
					w.Steps[i].Prerequisites = []string{}
				}
			}
		})
		// A step citing a conceptual prerequisite as a derivation:
		// v derives from b, never from its conceptual link a.
		tamper("ConceptualLinkAsDerivation", func(w *DerivationWitness) {
			w.Targets = []string{"v"}
			w.MemorizeSet = []string{"a"}
			w.Steps = []WitnessStep{{Formula: "v", Prerequisites: []string{"a"}, RuleIndex: 0, Statement: "v follows from b", Reference: "ref-v", Status: StatusDerived}}
			w.Statuses = map[string]FormulaStatus{"a": StatusMemorized, "v": StatusDerived}
			w.Uncertain = false
			w.UncertainFormulas = nil
		})
		// Steps out of topological order: n derives from m, so
		// the m step must come first.
		chain, err := g.DerivationWitness([]string{"n"}, nil, []string{"a"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if len(chain.Steps) != 2 || chain.Steps[0].Formula != "m" || chain.Steps[1].Formula != "n" {
			t.Fatalf("chain witness steps = %v, want [m n]", chain.Steps)
		}
		chain.Steps[0], chain.Steps[1] = chain.Steps[1], chain.Steps[0]
		if err := g.ReplayWitness(chain); err == nil {
			t.Errorf("replayer accepted out-of-order witness steps")
		}
		// Wrong provenance: the reference does not match the rule.
		tamper("WrongProvenance", func(w *DerivationWitness) {
			w.Steps[0].Reference = "ref-somewhere-else"
		})
		// Wrong rule index: the cited rule covers another path.
		tamper("WrongRuleIndex", func(w *DerivationWitness) {
			for i := range w.Steps {
				if w.Steps[i].Formula == "t1" {
					w.Steps[i].RuleIndex = 1
					w.Steps[i].Statement = "t1 follows from a and b"
					w.Steps[i].Reference = "ref-t1-ab"
				}
			}
		})
		// Wrong status: t1 derived by a rule with no assumptions.
		tamper("WrongStatus", func(w *DerivationWitness) {
			w.Steps[0].Status = StatusAssumed
			w.Statuses[w.Steps[0].Formula] = StatusAssumed
		})
		// Missing step for a derived formula.
		tamper("MissingStep", func(w *DerivationWitness) {
			dropped := w.Steps[1].Formula
			w.Steps = w.Steps[:1]
			delete(w.Statuses, dropped)
		})
		// Wrong uncertainty flag: the witness touches t1, which
		// carries an unreviewed path, but claims no uncertainty.
		tamper("WrongUncertaintyFlag", func(w *DerivationWitness) {
			w.Uncertain = false
			w.UncertainFormulas = nil
		})
		// A step for a formula that is already memorized.
		tamper("StepForMemorized", func(w *DerivationWitness) {
			w.Steps = append(w.Steps, WitnessStep{Formula: "c", Prerequisites: []string{"a"}, RuleIndex: 0, Status: StatusDerived})
		})
	})

	t.Run("WitnessNeverCertifiesOptimalityAlone", func(t *testing.T) {
		g := loadFF10Sheet(t)
		targets := []string{"t1", "t2"}
		// Built directly, a witness claims nothing about the set.
		w, err := g.DerivationWitness(targets, nil, []string{"c"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if w.CertifiedOptimal() {
			t.Error("direct witness reports certified optimal, want false")
		}
		// Built from a completed search, it reports optimal.
		done, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 10000})
		if err != nil {
			t.Fatalf("MinMemorizeForBounded: %v", err)
		}
		wd, err := g.DerivationWitnessFor(done)
		if err != nil {
			t.Fatalf("DerivationWitnessFor: %v", err)
		}
		if !wd.CertifiedOptimal() || wd.SearchProof != ProofOptimal {
			t.Errorf("completed-search witness CertifiedOptimal=%v Proof=%q, want true OPTIMAL", wd.CertifiedOptimal(), wd.SearchProof)
		}
		if err := g.ReplayWitness(wd); err != nil {
			t.Errorf("replayer rejected the completed-search witness: %v", err)
		}
		// Built from a stopped search, it reports feasible only:
		// the witness proves coverage, never smallest.
		stopped, err := g.MinMemorizeForBounded(context.Background(), targets, nil, SearchBudget{MaxNodes: 1})
		if err != nil {
			t.Fatalf("MinMemorizeForBounded: %v", err)
		}
		ws, err := g.DerivationWitnessFor(stopped)
		if err != nil {
			t.Fatalf("DerivationWitnessFor: %v", err)
		}
		if ws.CertifiedOptimal() || ws.SearchProof != ProofBudgetExhausted {
			t.Errorf("stopped-search witness CertifiedOptimal=%v Proof=%q, want false BUDGET_EXHAUSTED", ws.CertifiedOptimal(), ws.SearchProof)
		}
		if err := g.ReplayWitness(ws); err != nil {
			t.Errorf("replayer rejected the stopped-search witness: %v", err)
		}
	})

	t.Run("WitnessIsDeterministic", func(t *testing.T) {
		g := loadFF10Sheet(t)
		w1, err := g.DerivationWitness([]string{"t1", "t2", "m"}, nil, []string{"c", "a"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		w2, err := g.DerivationWitness([]string{"t1", "t2", "m"}, nil, []string{"c", "a"})
		if err != nil {
			t.Fatalf("DerivationWitness: %v", err)
		}
		if !reflect.DeepEqual(w1, w2) {
			t.Errorf("witnesses differ between runs:\n%+v\n%+v", w1, w2)
		}
	})
}
