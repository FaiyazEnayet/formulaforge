package graph

import (
	"fmt"
	"math"
	"sort"
)

// Weighted prerequisite acquisition (FO5).
//
// Formula counts assume every formula has equal learning cost. This
// solver lets the user supply their own nonnegative acquisition
// costs and target priorities and finds the exact best acquisition
// plan for those numbers by branch-and-bound search over the
// targets' dependency cone. Costs and priorities are user-supplied
// planning numbers: the solver never treats them as measured
// learning difficulty, and a formula the cost model does not
// mention defaults to a unit cost of 1, as does a target the
// priority model does not mention.
//
// Objective: with no budget every target is mandatory and the total
// acquisition cost is minimized. With a budget, the covered target
// priority is maximized first and the total cost minimized second,
// subject to the total cost staying within the budget. Remaining
// ties break toward the smaller set, then the lexicographically
// smaller set, so the answer is deterministic for a fixed sheet and
// request. When every candidate formula carries the same cost and
// there is no budget (unit-cost mode included), the solver delegates
// to the exact count solver, so unit-cost mode returns exactly the
// set MinMemorizeFor returns.
//
// The result carries a model dependency witness: the curated
// derivation paths that cover the covered targets from prior
// knowledge plus the memorize set. A model dependency witness shows
// coverage inside the sheet's dependency model; it is not a
// mathematical proof that a target is derivable, and it says
// nothing about optimality. Optimality is claimed only through
// OptimalityStatus, and only when the search ran to completion: a
// search stopped by its node budget reports ProofFeasibleUnproven
// with a feasible incumbent, never ProofOptimal.
//
// Nothing here activates by default. Existing solvers, defaults,
// and outputs are unchanged; callers opt in by calling
// WeightedAcquisition.

// WitnessKindModelDependency labels a witness as a model dependency
// witness: curated dependency paths inside the sheet model, not a
// mathematical proof.
const WitnessKindModelDependency = "model-dependency"

// weightedWitnessNote is the standing explanation attached to every
// weighted acquisition result.
const weightedWitnessNote = "model dependency witness: the curated dependency paths that cover the covered targets inside the sheet model; not a mathematical proof of derivability, and not an optimality certificate"

// WeightedAcquisitionRequest is one weighted acquisition problem.
//
// Targets are the formulas to cover and Prior is prior knowledge.
// Costs maps formula ids to user-supplied nonnegative acquisition
// costs (zero is allowed; unmentioned formulas cost 1).
// Priorities maps target ids to user-supplied nonnegative
// priorities (unmentioned targets have priority 1; a priority for a
// formula that is not a target is an error, never silently
// ignored). Budget, when set, caps the total cost and turns target
// coverage into a priority maximization; when nil every target is
// mandatory. MaxNodes caps the exact search when positive; a search
// stopped by the cap returns its best feasible incumbent with
// OptimalityStatus ProofFeasibleUnproven. A negative MaxNodes is an
// error.
type WeightedAcquisitionRequest struct {
	Targets    []string
	Prior      []string
	Costs      map[string]float64
	Priorities map[string]float64
	Budget     *float64
	MaxNodes   int
}

// WeightedAcquisitionResult is the outcome of WeightedAcquisition.
//
// Set is the memorize set (sorted), TotalCost its total acquisition
// cost under the request's cost model, and AcquisitionCosts the
// resolved per-formula cost of each member. CoveredTargets and
// UncoveredTargets partition the requested targets in request
// order; without a budget every target is covered. CoveredPriority
// is the summed priority of the covered targets. Exact is true only
// when the search ran to completion, and OptimalityStatus carries
// the same claim as a ProofStatus: ProofOptimal for a completed
// search, ProofFeasibleUnproven for one stopped by MaxNodes (with
// BudgetExhausted set). Witness is the model dependency witness for
// the covered targets, labelled by WitnessKind and explained by
// WitnessNote; replaying it with CheckFeasibilityWitness derives
// every covered target. NodesVisited counts search nodes expanded.
type WeightedAcquisitionResult struct {
	Set              []string           `json:"set"`
	TotalCost        float64            `json:"total_cost"`
	AcquisitionCosts map[string]float64 `json:"acquisition_costs"`
	CoveredTargets   []string           `json:"covered_targets"`
	UncoveredTargets []string           `json:"uncovered_targets"`
	CoveredPriority  float64            `json:"covered_priority"`
	Exact            bool               `json:"exact"`
	OptimalityStatus ProofStatus        `json:"optimality_status"`
	BudgetExhausted  bool               `json:"budget_exhausted"`
	Witness          FeasibilityWitness `json:"witness"`
	WitnessKind      string             `json:"witness_kind"`
	WitnessNote      string             `json:"witness_note"`
	NodesVisited     int                `json:"nodes_visited"`
}

// weightedEps is the tolerance for cost and priority comparisons.
// Costs and priorities are user numbers, so exact float equality is
// too strict for sums built in different orders; anything within
// the tolerance counts as tied and falls through to the size and
// lexicographic tie-breaks.
const weightedEps = 1e-9

// WeightedAcquisition solves one weighted acquisition request
// exactly by branch-and-bound over the targets' dependency cone.
// Invalid input fails closed: unknown ids, an empty target list,
// negative, NaN, or infinite costs, priorities, or budget, a
// priority for a non-target, and a negative MaxNodes are all
// errors, and no plan is returned for them.
func (g *Graph) WeightedAcquisition(req WeightedAcquisitionRequest) (WeightedAcquisitionResult, error) {
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	targets := dedupeIDs(req.Targets)
	if len(targets) == 0 {
		return WeightedAcquisitionResult{}, fmt.Errorf("weighted acquisition needs at least one target")
	}
	for _, t := range targets {
		if !ids[t] {
			return WeightedAcquisitionResult{}, fmt.Errorf("unknown formula id: %s", t)
		}
	}
	prior := dedupeIDs(req.Prior)
	for _, p := range prior {
		if !ids[p] {
			return WeightedAcquisitionResult{}, fmt.Errorf("unknown prior id: %s", p)
		}
	}
	costOf := func(id string) float64 {
		if c, ok := req.Costs[id]; ok {
			return c
		}
		return 1
	}
	for id, c := range req.Costs {
		if !ids[id] {
			return WeightedAcquisitionResult{}, fmt.Errorf("unknown formula id in costs: %s", id)
		}
		if err := checkNonnegativeFinite("acquisition cost", id, c); err != nil {
			return WeightedAcquisitionResult{}, err
		}
	}
	targetSet := toSet(targets)
	priOf := func(id string) float64 {
		if p, ok := req.Priorities[id]; ok {
			return p
		}
		return 1
	}
	for id, p := range req.Priorities {
		if !ids[id] {
			return WeightedAcquisitionResult{}, fmt.Errorf("unknown formula id in priorities: %s", id)
		}
		if !targetSet[id] {
			return WeightedAcquisitionResult{}, fmt.Errorf("priority for %s, which is not a target", id)
		}
		if err := checkNonnegativeFinite("target priority", id, p); err != nil {
			return WeightedAcquisitionResult{}, err
		}
	}
	if req.Budget != nil {
		if err := checkNonnegativeFinite("budget", "", *req.Budget); err != nil {
			return WeightedAcquisitionResult{}, err
		}
	}
	if req.MaxNodes < 0 {
		return WeightedAcquisitionResult{}, fmt.Errorf("MaxNodes is %d, want at least 0", req.MaxNodes)
	}

	// Candidate universe: the targets' dependency cone minus what
	// prior knowledge already derives. Memorizing a formula outside
	// the cone, or one already derived, can never help cover a
	// target, so the exact search only branches on candidates.
	priorClosed := g.Closure(toSet(prior))
	cone := map[string]bool{}
	var addCone func(id string)
	addCone = func(id string) {
		if cone[id] {
			return
		}
		cone[id] = true
		for _, path := range g.Paths[id] {
			for _, p := range path {
				addCone(p)
			}
		}
	}
	for _, t := range targets {
		addCone(t)
	}
	var candidates []string
	for id := range cone {
		if !priorClosed[id] {
			candidates = append(candidates, id)
		}
	}
	// Cheapest candidates first finds strong incumbents early; the
	// objective comparison, not the visit order, decides ties.
	sort.Slice(candidates, func(i, j int) bool {
		ci, cj := costOf(candidates[i]), costOf(candidates[j])
		if ci != cj {
			return ci < cj
		}
		return candidates[i] < candidates[j]
	})

	s := &weightedSearch{
		g:          g,
		targets:    targets,
		prior:      prior,
		costOf:     costOf,
		priOf:      priOf,
		budget:     req.Budget,
		maxNodes:   req.MaxNodes,
		candidates: candidates,
	}

	// Equal-cost mode with no budget is the count problem scaled:
	// delegate to the repaired exact solver so unit-cost mode
	// matches it set for set.
	if req.Budget == nil && s.equalCandidateCosts() {
		set, err := g.MinMemorizeFor(targets, prior)
		if err != nil {
			return WeightedAcquisitionResult{}, err
		}
		return s.result(set, true, false)
	}

	// Seed feasible incumbents so a node-budget stop still returns
	// a feasible plan: the empty set under a budget, and memorizing
	// the targets directly when that fits (always feasible with no
	// budget, since a memorized target is covered).
	if req.Budget != nil {
		s.consider(nil)
	}
	s.consider(targets)
	s.branch(0, nil, 0)
	set := s.pruneRedundant(s.bestSet)
	return s.result(set, !s.exhausted, s.exhausted)
}

// checkNonnegativeFinite rejects negative, NaN, and infinite user
// numbers. A negative cost would break every bound in the search,
// and a non-finite one would make comparisons meaningless, so both
// fail closed instead of being searched.
func checkNonnegativeFinite(what, id string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		if id == "" {
			return fmt.Errorf("%s is %v, want a nonnegative finite number", what, v)
		}
		return fmt.Errorf("%s for %s is %v, want a nonnegative finite number", what, id, v)
	}
	return nil
}

// dedupeIDs removes duplicate ids, keeping first occurrence order.
func dedupeIDs(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range in {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// weightedSearch is one exact branch-and-bound run. The graph is
// never mutated; all state lives here.
type weightedSearch struct {
	g          *Graph
	targets    []string
	prior      []string
	costOf     func(string) float64
	priOf      func(string) float64
	budget     *float64
	maxNodes   int
	candidates []string

	nodes     int
	exhausted bool
	bestSet   []string
	bestCost  float64
	bestPri   float64
	hasBest   bool
}

// equalCandidateCosts reports whether every candidate carries the
// same resolved cost, the case where weighted acquisition is the
// count problem scaled by that cost.
func (s *weightedSearch) equalCandidateCosts() bool {
	if len(s.candidates) == 0 {
		return true
	}
	first := s.costOf(s.candidates[0])
	for _, id := range s.candidates[1:] {
		if s.costOf(id) != first {
			return false
		}
	}
	return true
}

// evaluate returns the covered priority, total cost, and whether
// every target is covered for a memorize set.
func (s *weightedSearch) evaluate(set []string) (pri, cost float64, allCovered bool) {
	known := toSet(s.prior)
	for _, id := range set {
		known[id] = true
		cost += s.costOf(id)
	}
	closed := s.g.Closure(known)
	allCovered = true
	for _, t := range s.targets {
		if closed[t] {
			pri += s.priOf(t)
		} else {
			allCovered = false
		}
	}
	return pri, cost, allCovered
}

// consider records set as the incumbent when it is feasible and
// beats the current incumbent under the documented objective:
// covered priority first, then total cost, then set size, then
// lexicographic order of the sorted set.
func (s *weightedSearch) consider(set []string) {
	sorted := append([]string{}, set...)
	sort.Strings(sorted)
	pri, cost, allCovered := s.evaluate(sorted)
	if s.budget == nil && !allCovered {
		return
	}
	if s.budget != nil && cost > *s.budget+weightedEps {
		return
	}
	if s.hasBest && !weightedBetter(pri, cost, sorted, s.bestPri, s.bestCost, s.bestSet) {
		return
	}
	s.bestSet, s.bestCost, s.bestPri, s.hasBest = sorted, cost, pri, true
}

// weightedBetter reports whether the first plan beats the second
// under the weighted objective.
func weightedBetter(pri, cost float64, set []string, bestPri, bestCost float64, bestSet []string) bool {
	if math.Abs(pri-bestPri) > weightedEps {
		return pri > bestPri
	}
	if math.Abs(cost-bestCost) > weightedEps {
		return cost < bestCost
	}
	if len(set) != len(bestSet) {
		return len(set) < len(bestSet)
	}
	for i := range set {
		if set[i] != bestSet[i] {
			return set[i] < bestSet[i]
		}
	}
	return false
}

// branch decides candidates[idx:] one at a time, include first.
// chosen is the set memorized so far and cost its total cost. The
// bounds are admissible: the optimistic priority assumes every
// undecided candidate is also memorized, and future cost and set
// size only grow (costs are nonnegative), so a pruned branch can
// never beat the incumbent under the objective.
func (s *weightedSearch) branch(idx int, chosen []string, cost float64) {
	if s.exhausted {
		return
	}
	s.nodes++
	if s.maxNodes > 0 && s.nodes > s.maxNodes {
		s.exhausted = true
		return
	}
	s.consider(chosen)
	if idx >= len(s.candidates) {
		return
	}
	_, _, allCovered := s.evaluate(chosen)
	if allCovered {
		// Adding more formulas only adds cost and size.
		return
	}
	if s.hasBest {
		optimistic := append(append([]string{}, chosen...), s.candidates[idx:]...)
		optPri, _, _ := s.evaluate(optimistic)
		if optPri < s.bestPri-weightedEps {
			return
		}
		if math.Abs(optPri-s.bestPri) <= weightedEps {
			if cost > s.bestCost+weightedEps {
				return
			}
			// Equal priority and cost from here means a strictly
			// larger set than chosen; once chosen is already at
			// least the incumbent's size, no completion can win
			// the size or lexicographic tie-break.
			if math.Abs(cost-s.bestCost) <= weightedEps && len(chosen) >= len(s.bestSet) {
				return
			}
		}
	}
	id := s.candidates[idx]
	if s.budget == nil || cost+s.costOf(id) <= *s.budget+weightedEps {
		s.branch(idx+1, append(append([]string{}, chosen...), id), cost+s.costOf(id))
	}
	s.branch(idx+1, chosen, cost)
}

// pruneRedundant drops members whose removal keeps the same covered
// targets. A completed search never returns a redundant member (it
// would lose the size tie-break), but a seeded incumbent returned
// after a node-budget stop can carry one.
func (s *weightedSearch) pruneRedundant(set []string) []string {
	out := append([]string{}, set...)
	for _, id := range set {
		var trial []string
		for _, m := range out {
			if m != id {
				trial = append(trial, m)
			}
		}
		priBefore, _, _ := s.evaluate(out)
		priAfter, _, allAfter := s.evaluate(trial)
		if math.Abs(priBefore-priAfter) <= weightedEps && (s.budget != nil || allAfter) {
			out = trial
		}
	}
	sort.Strings(out)
	return out
}

// result assembles the public result for a final set, building and
// checking the model dependency witness for the covered targets.
func (s *weightedSearch) result(set []string, exact, exhausted bool) (WeightedAcquisitionResult, error) {
	if set == nil {
		set = []string{}
	}
	sort.Strings(set)
	known := toSet(s.prior)
	costs := map[string]float64{}
	total := 0.0
	for _, id := range set {
		known[id] = true
		costs[id] = s.costOf(id)
		total += s.costOf(id)
	}
	closed := s.g.Closure(known)
	covered := []string{}
	uncovered := []string{}
	coveredPri := 0.0
	for _, t := range s.targets {
		if closed[t] {
			covered = append(covered, t)
			coveredPri += s.priOf(t)
		} else {
			uncovered = append(uncovered, t)
		}
	}
	w, err := s.g.FeasibilityWitness(covered, s.prior, set)
	if err != nil {
		return WeightedAcquisitionResult{}, err
	}
	if err := s.g.CheckFeasibilityWitness(w); err != nil {
		return WeightedAcquisitionResult{}, fmt.Errorf("weighted acquisition witness failed to replay: %w", err)
	}
	status := ProofFeasibleUnproven
	if exact {
		status = ProofOptimal
	}
	return WeightedAcquisitionResult{
		Set:              set,
		TotalCost:        total,
		AcquisitionCosts: costs,
		CoveredTargets:   covered,
		UncoveredTargets: uncovered,
		CoveredPriority:  coveredPri,
		Exact:            exact,
		OptimalityStatus: status,
		BudgetExhausted:  exhausted,
		Witness:          w,
		WitnessKind:      WitnessKindModelDependency,
		WitnessNote:      weightedWitnessNote,
		NodesVisited:     s.nodes,
	}, nil
}
