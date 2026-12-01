// Derivation witnesses for FormulaForge (FF-10).
//
// A derivation witness is the ordered, checkable explanation of a
// target plan: the sequence of rule firings that derives every
// target from prior knowledge plus a memorize set. Each step names
// the formula it derives, the whole derivation path it fires, the
// rule that licenses the firing (statement, reference, and
// assumptions), and the status the step gives its formula. Steps
// appear in topological order, so every prerequisite is known,
// memorized, or derived by an earlier step before it is used.
//
// Statuses are kept distinct on purpose:
//
//   - known: the formula is prior knowledge, given before the plan.
//   - memorized: the formula is in the memorize set.
//   - derived: the formula is derived by a reviewed rule that
//     states no assumptions.
//   - assumed: the formula is derived by a reviewed rule that
//     states assumptions, so the step holds only under those
//     assumptions. It is never reported as plain derived.
//
// The witness carries a graph uncertainty flag: Uncertain is true
// when any formula in the derivation cone carries an unreviewed
// derivation path, listed in UncertainFormulas. The flag is a
// review marker, not a probability: no calibrated chance is ever
// attached to a derivation, and an unreviewed path never enters
// the witness at all.
//
// A witness proves coverage only, never optimality. ReplayWitness
// is an independent replayer: it checks every step against the
// graph and the sheet without trusting the witness itself, and
// rejects any step licensed by anything other than a reviewed
// derivation rule. Conceptual prerequisites are pedagogical links
// only, so a step citing one as a derivation is rejected. Whether
// the memorize set is smallest is a claim about the search that
// produced it, carried in SearchProof and reported by
// CertifiedOptimal: only a search that ran to completion reports
// ProofOptimal.
package graph

import (
	"fmt"
	"sort"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// FormulaStatus is the standing of one formula inside a derivation
// witness: known, memorized, derived, or assumed.
type FormulaStatus string

const (
	// StatusKnown marks prior knowledge: the formula is given
	// before the plan and needs no derivation.
	StatusKnown FormulaStatus = "known"
	// StatusMemorized marks a formula in the memorize set.
	StatusMemorized FormulaStatus = "memorized"
	// StatusDerived marks a formula derived by a reviewed rule
	// that states no assumptions.
	StatusDerived FormulaStatus = "derived"
	// StatusAssumed marks a formula derived by a reviewed rule
	// that states assumptions: the derivation holds only under
	// those assumptions.
	StatusAssumed FormulaStatus = "assumed"
)

// WitnessStep is one ordered rule firing in a derivation witness:
// the formula it derives, the whole derivation path it fires, the
// index of the rule licensing it, that rule's provenance, and the
// status the step gives the formula.
type WitnessStep struct {
	Formula       string        `json:"formula"`
	Prerequisites []string      `json:"prerequisites"`
	RuleIndex     int           `json:"rule_index"`
	Statement     string        `json:"statement"`
	Reference     string        `json:"reference"`
	Assumptions   string        `json:"assumptions"`
	Status        FormulaStatus `json:"status"`
}

// DerivationWitness is the ordered, checkable explanation of a
// target plan: the targets, the prior knowledge and memorize set it
// builds on, the ordered rule firings that derive every target,
// the status of every formula the plan reaches, and the graph
// uncertainty flag for the derivation cone.
//
// SearchProof is the proof status of the search that produced the
// memorize set, when the witness was built from a search result
// (see DerivationWitnessFor). A witness built directly carries an
// empty SearchProof, which claims nothing about the set. Either
// way the witness itself proves coverage only; CertifiedOptimal
// reports whether the attached search proved the set smallest.
type DerivationWitness struct {
	Targets           []string                 `json:"targets"`
	Prior             []string                 `json:"prior"`
	MemorizeSet       []string                 `json:"memorize_set"`
	Steps             []WitnessStep            `json:"steps"`
	Statuses          map[string]FormulaStatus `json:"statuses"`
	Uncertain         bool                     `json:"uncertain"`
	UncertainFormulas []string                 `json:"uncertain_formulas"`
	SearchProof       ProofStatus              `json:"search_proof"`
}

// CertifiedOptimal reports whether the search that produced this
// witness's memorize set ran to completion and proved the set
// smallest. A witness on its own never certifies optimality.
func (w DerivationWitness) CertifiedOptimal() bool {
	return w.SearchProof == ProofOptimal
}

// formulaByID finds a formula on the graph's sheet by id. It reads
// the Formulas slice directly instead of Sheet.ByID, so it also
// works for sheets built in memory (for example a counterfactual
// sheet copy) whose lookup index was never built.
func (g *Graph) formulaByID(id string) (*models.Formula, error) {
	for i := range g.Sheet.Formulas {
		if g.Sheet.Formulas[i].ID == id {
			return &g.Sheet.Formulas[i], nil
		}
	}
	return nil, fmt.Errorf("unknown formula id: %s", id)
}

// ruleIndexFor finds the derivation rule licensing path for formula
// id: the index, in the formula's original path order, whose path
// has exactly the members of path and whose rule is certified. The
// first match wins when two paths carry identical members, so the
// result is deterministic for a fixed sheet.
func (g *Graph) ruleIndexFor(id string, path []string) (int, models.DerivationRule, bool) {
	f, err := g.formulaByID(id)
	if err != nil {
		return 0, models.DerivationRule{}, false
	}
	want := map[string]bool{}
	for _, m := range path {
		want[m] = true
	}
	for i, p := range f.AllPaths() {
		if !f.RuleFor(i).Certified() {
			continue
		}
		if len(p) != len(path) {
			continue
		}
		match := true
		for _, m := range p {
			if !want[m] {
				match = false
				break
			}
		}
		if match {
			return i, f.RuleFor(i), true
		}
	}
	return 0, models.DerivationRule{}, false
}

// UncertainFormulas returns the sorted ids, among the given ones,
// whose formula carries at least one unreviewed derivation path.
// It is the graph uncertainty flag at the level of single formulas:
// a listed formula is not unproven, it is under review, and any
// plan that touches it is flagged rather than silently trusted.
func (g *Graph) UncertainFormulas(ids []string) []string {
	var out []string
	for _, id := range ids {
		f, err := g.formulaByID(id)
		if err != nil {
			continue
		}
		if f.HasUnreviewedDerivation() {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// DerivationWitness builds the deterministic derivation witness
// for targets from prior knowledge plus set: the ordered rule
// firings that derive every target, with provenance and statuses.
// It is an error when any id is unknown, when there are no
// targets, or when the set does not derive every target. The
// chosen path for each derived formula is the first satisfied path
// in the deterministic path order, the same choice Witnesses makes,
// so the witness agrees with the witness DAG. The returned witness
// carries no search claim: SearchProof is empty, so
// CertifiedOptimal is false; use DerivationWitnessFor to attach
// the proof status of a search result.
func (g *Graph) DerivationWitness(targets, prior, set []string) (DerivationWitness, error) {
	if len(targets) == 0 {
		return DerivationWitness{}, fmt.Errorf("derivation witness needs at least one target")
	}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n] = true
	}
	check := func(what string, list []string) error {
		seen := map[string]bool{}
		for _, id := range list {
			if !ids[id] {
				return fmt.Errorf("unknown formula id in %s: %s", what, id)
			}
			if seen[id] {
				return fmt.Errorf("duplicate formula id in %s: %s", what, id)
			}
			seen[id] = true
		}
		return nil
	}
	if err := check("targets", targets); err != nil {
		return DerivationWitness{}, err
	}
	if err := check("prior", prior); err != nil {
		return DerivationWitness{}, err
	}
	if err := check("memorize set", set); err != nil {
		return DerivationWitness{}, err
	}
	known := toSet(prior)
	for _, m := range set {
		known[m] = true
	}
	closed := g.Closure(known)
	for _, t := range targets {
		if !closed[t] {
			return DerivationWitness{}, fmt.Errorf("memorize set %v does not derive target %s", set, t)
		}
	}
	order, err := g.TopoOrder()
	if err != nil {
		return DerivationWitness{}, err
	}
	chosen := g.Witnesses(known)
	priorSet := toSet(prior)
	steps := []WitnessStep{}
	statuses := map[string]FormulaStatus{}
	for _, id := range g.Nodes {
		if !closed[id] {
			continue
		}
		switch {
		case priorSet[id]:
			statuses[id] = StatusKnown
		case known[id]:
			statuses[id] = StatusMemorized
		}
	}
	for _, id := range order {
		if !closed[id] || known[id] {
			continue
		}
		path, ok := chosen[id]
		if !ok {
			return DerivationWitness{}, fmt.Errorf("no derivation path found for derived formula %s", id)
		}
		idx, rule, ok := g.ruleIndexFor(id, path)
		if !ok {
			return DerivationWitness{}, fmt.Errorf("no reviewed rule licenses the derivation of %s", id)
		}
		status := StatusDerived
		if rule.Assumptions != "" {
			status = StatusAssumed
		}
		steps = append(steps, WitnessStep{
			Formula:       id,
			Prerequisites: append([]string{}, path...),
			RuleIndex:     idx,
			Statement:     rule.Statement,
			Reference:     rule.Reference,
			Assumptions:   rule.Assumptions,
			Status:        status,
		})
		statuses[id] = status
	}
	probe := DerivationWitness{Targets: append([]string{}, targets...), Steps: steps}
	uncertain := g.UncertainFormulas(probe.cone())
	return DerivationWitness{
		Targets:           append([]string{}, targets...),
		Prior:             append([]string{}, prior...),
		MemorizeSet:       append([]string{}, set...),
		Steps:             steps,
		Statuses:          statuses,
		Uncertain:         len(uncertain) > 0,
		UncertainFormulas: uncertain,
	}, nil
}

// cone returns the derivation cone of the witness: the targets plus
// every prerequisite the witness steps depend on, transitively.
// Formulas the closure happens to derive but no target depends on
// are not in the cone, so they never raise the uncertainty flag.
func (w DerivationWitness) cone() []string {
	byFormula := map[string]WitnessStep{}
	for _, s := range w.Steps {
		byFormula[s.Formula] = s
	}
	seen := map[string]bool{}
	stack := append([]string{}, w.Targets...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[id] {
			continue
		}
		seen[id] = true
		if step, ok := byFormula[id]; ok {
			stack = append(stack, step.Prerequisites...)
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// DerivationWitnessFor builds the derivation witness for a bounded
// search result and attaches the result's proof status, so
// CertifiedOptimal reports what the search actually proved about
// the set. The witness still proves coverage only; the optimality
// claim comes from the completed search, never from the witness.
func (g *Graph) DerivationWitnessFor(res BoundedSearchResult) (DerivationWitness, error) {
	w, err := g.DerivationWitness(res.Witness.Targets, res.Witness.Prior, res.Set)
	if err != nil {
		return DerivationWitness{}, err
	}
	w.SearchProof = res.Proof
	return w, nil
}

// ReplayWitness is the independent witness replayer: it verifies a
// derivation witness against the graph and the sheet without
// trusting the witness itself. It rejects a witness with unknown
// or duplicate ids, a step for a formula that is already known or
// memorized, a step that is not exactly one whole certified
// derivation path, a step whose recorded rule index, statement,
// reference, or assumptions do not match the sheet rule licensing
// it, a step whose status does not match the rule (assumed exactly
// when the rule states assumptions), a step whose prerequisites are
// not available before it (which also enforces topological order
// and rules out cycles), a missing step for any derived formula, a
// target the replay does not derive, a status map that does not
// match the recomputed statuses, and an uncertainty flag that does
// not match the recomputed flag. A step citing a conceptual
// prerequisite as a derivation is rejected because no conceptual
// link is ever a certified derivation path.
//
// A witness that passes proves the memorize set covers the targets,
// and nothing more. ReplayWitness never confirms optimality: that
// claim lives in SearchProof and belongs to the search, not to the
// witness.
func (g *Graph) ReplayWitness(w DerivationWitness) error {
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n] = true
	}
	checkIDs := func(what string, list []string) error {
		seen := map[string]bool{}
		for _, id := range list {
			if !ids[id] {
				return fmt.Errorf("witness lists unknown formula id in %s: %s", what, id)
			}
			if seen[id] {
				return fmt.Errorf("witness lists duplicate formula id in %s: %s", what, id)
			}
			seen[id] = true
		}
		return nil
	}
	if len(w.Targets) == 0 {
		return fmt.Errorf("witness has no targets")
	}
	if err := checkIDs("targets", w.Targets); err != nil {
		return err
	}
	if err := checkIDs("prior", w.Prior); err != nil {
		return err
	}
	if err := checkIDs("memorize set", w.MemorizeSet); err != nil {
		return err
	}
	known := toSet(w.Prior)
	for _, m := range w.MemorizeSet {
		known[m] = true
	}
	// Steps: each must be licensed, provenanced, correctly
	// statused, and ordered after its prerequisites.
	available := map[string]bool{}
	for id := range known {
		available[id] = true
	}
	seenStep := map[string]bool{}
	for i, step := range w.Steps {
		if !ids[step.Formula] {
			return fmt.Errorf("witness step %d lists unknown formula id: %s", i, step.Formula)
		}
		if seenStep[step.Formula] {
			return fmt.Errorf("witness has duplicate steps for formula %s", step.Formula)
		}
		seenStep[step.Formula] = true
		if known[step.Formula] {
			return fmt.Errorf("witness step for already known or memorized formula %s", step.Formula)
		}
		if len(g.Paths[step.Formula]) == 0 {
			return fmt.Errorf("root formula %s cannot have a derivation step", step.Formula)
		}
		if !matchesWholePath(step.Prerequisites, g.Paths[step.Formula]) {
			if _, inConceptual := indexOf(g.Conceptual[step.Formula], step.Prerequisites); inConceptual {
				return fmt.Errorf("witness step for %s cites a conceptual prerequisite as a derivation: %v", step.Formula, step.Prerequisites)
			}
			return fmt.Errorf("witness step for %s is not a whole derivation path: %v", step.Formula, step.Prerequisites)
		}
		f, err := g.formulaByID(step.Formula)
		if err != nil {
			return err
		}
		if step.RuleIndex < 0 || step.RuleIndex >= len(f.AllPaths()) {
			return fmt.Errorf("witness step for %s cites rule index %d with no matching derivation path", step.Formula, step.RuleIndex)
		}
		rule := f.RuleFor(step.RuleIndex)
		if !rule.Certified() {
			return fmt.Errorf("witness step for %s is licensed by an unreviewed rule", step.Formula)
		}
		if !sameSet(f.AllPaths()[step.RuleIndex], step.Prerequisites) {
			return fmt.Errorf("witness step for %s cites rule %d, which covers a different path", step.Formula, step.RuleIndex)
		}
		if step.Statement != rule.Statement || step.Reference != rule.Reference || step.Assumptions != rule.Assumptions {
			return fmt.Errorf("witness step for %s does not match the provenance of rule %d", step.Formula, step.RuleIndex)
		}
		wantStatus := StatusDerived
		if rule.Assumptions != "" {
			wantStatus = StatusAssumed
		}
		if step.Status != wantStatus {
			return fmt.Errorf("witness step for %s claims status %q, want %q", step.Formula, step.Status, wantStatus)
		}
		for _, p := range step.Prerequisites {
			if !ids[p] {
				return fmt.Errorf("witness step for %s cites unknown prerequisite %s", step.Formula, p)
			}
			if !available[p] {
				return fmt.Errorf("witness step for %s uses prerequisite %s before it is available", step.Formula, p)
			}
		}
		available[step.Formula] = true
	}
	// Completeness and closure: every derived formula needs a step,
	// and the replay must derive every target.
	closed := g.Closure(known)
	for _, n := range g.Nodes {
		if closed[n] && !known[n] && !seenStep[n] {
			return fmt.Errorf("witness is missing a step for derived formula %s", n)
		}
	}
	for _, t := range w.Targets {
		if !closed[t] {
			return fmt.Errorf("witness replay does not derive target %s", t)
		}
		if !available[t] {
			return fmt.Errorf("witness replay does not derive target %s", t)
		}
	}
	// Statuses: recomputed from prior, set, and step rules.
	priorSet := toSet(w.Prior)
	wantStatuses := map[string]FormulaStatus{}
	for id := range closed {
		switch {
		case priorSet[id]:
			wantStatuses[id] = StatusKnown
		case known[id]:
			wantStatuses[id] = StatusMemorized
		default:
			step, ok := findStep(w.Steps, id)
			if !ok {
				return fmt.Errorf("witness is missing a step for derived formula %s", id)
			}
			wantStatuses[id] = step.Status
		}
	}
	if len(w.Statuses) != len(wantStatuses) {
		return fmt.Errorf("witness status map covers %d formulas, want %d", len(w.Statuses), len(wantStatuses))
	}
	for id, want := range wantStatuses {
		got, ok := w.Statuses[id]
		if !ok {
			return fmt.Errorf("witness status map is missing formula %s", id)
		}
		if got != want {
			return fmt.Errorf("witness status for %s is %q, want %q", id, got, want)
		}
	}
	// Uncertainty: recomputed from the derivation cone.
	wantUncertain := g.UncertainFormulas(w.cone())
	if w.Uncertain != (len(wantUncertain) > 0) {
		return fmt.Errorf("witness uncertainty flag is %v, want %v", w.Uncertain, len(wantUncertain) > 0)
	}
	if !sameSet(w.UncertainFormulas, wantUncertain) {
		return fmt.Errorf("witness uncertain formulas are %v, want %v", w.UncertainFormulas, wantUncertain)
	}
	return nil
}

// indexOf reports whether any member of list appears in haystack.
func indexOf(haystack []string, list []string) (string, bool) {
	set := map[string]bool{}
	for _, h := range haystack {
		set[h] = true
	}
	for _, m := range list {
		if set[m] {
			return m, true
		}
	}
	return "", false
}

// sameSet reports whether two id lists hold the same members.
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]bool{}
	for _, m := range a {
		set[m] = true
	}
	for _, m := range b {
		if !set[m] {
			return false
		}
	}
	return true
}

// findStep returns the witness step deriving id, if one exists.
func findStep(steps []WitnessStep, id string) (WitnessStep, bool) {
	for _, s := range steps {
		if s.Formula == id {
			return s, true
		}
	}
	return WitnessStep{}, false
}
