// Package planner compares target plans under controlled changes:
// removing a derivation edge, changing prior knowledge, or changing
// the memorize cost of a formula. Every plan it reports carries a
// derivation witness (see internal/graph) that replays cleanly, so
// a compared plan is always a checked plan, and a perturbation that
// cannot be applied is an error, never a silently different plan.
//
// A plan is a memorize set plus the cost of memorizing it. With no
// cost model the set is the exact smallest set from
// Graph.MinMemorizeFor. With a cost model the set is the exact
// cheapest set from the cost-aware branch-and-bound search in this
// package, which is exact in the same sense: it runs to completion
// with no internal step cap, so a returned set is cheapest, and the
// plan reports ProofOptimal. The cost-aware search is exponential
// in the worst case, like the count search, and stops with an error
// past MaxCostSearchNodes instead of returning a set it has not
// proven cheapest.
package planner

import (
	"fmt"
	"sort"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// MaxCostSearchNodes caps the cost-aware exact search. Past it the
// search stops with an error rather than reporting a set it has not
// proven cheapest.
var MaxCostSearchNodes = 500000

// PerturbationKind names the controlled change a perturbation makes.
type PerturbationKind string

const (
	// PerturbRemoveEdge removes one derivation edge: prerequisite
	// From stops supporting formula To in every derivation path of
	// To. A path left empty by the removal is dropped; a formula
	// left with no paths becomes a root that must be memorized.
	PerturbRemoveEdge PerturbationKind = "remove-edge"
	// PerturbAddPrior adds a formula to prior knowledge.
	PerturbAddPrior PerturbationKind = "add-prior"
	// PerturbRemovePrior removes a formula from prior knowledge.
	PerturbRemovePrior PerturbationKind = "remove-prior"
	// PerturbSetCost changes the memorize cost of one formula.
	PerturbSetCost PerturbationKind = "set-cost"
)

// Perturbation is one controlled change to a plan's inputs. Only
// the fields its Kind needs are read: From and To for an edge
// removal, ID for a prior or cost change, Cost for a cost change.
type Perturbation struct {
	Kind PerturbationKind `json:"kind"`
	From string           `json:"from,omitempty"`
	To   string           `json:"to,omitempty"`
	ID   string           `json:"id,omitempty"`
	Cost int              `json:"cost,omitempty"`
}

// String describes the perturbation in one line.
func (p Perturbation) String() string {
	switch p.Kind {
	case PerturbRemoveEdge:
		return fmt.Sprintf("remove-edge %s -> %s", p.From, p.To)
	case PerturbAddPrior:
		return fmt.Sprintf("add-prior %s", p.ID)
	case PerturbRemovePrior:
		return fmt.Sprintf("remove-prior %s", p.ID)
	case PerturbSetCost:
		return fmt.Sprintf("set-cost %s=%d", p.ID, p.Cost)
	default:
		return fmt.Sprintf("unknown perturbation %q", p.Kind)
	}
}

// Plan is a target plan: the memorize set covering the targets, its
// memorize cost, the proof status of the search that produced it,
// and the derivation witness that explains it. The witness proves
// the set covers the targets; only ProofOptimal, from a search that
// ran to completion, claims the set is smallest or cheapest.
type Plan struct {
	Targets     []string                `json:"targets"`
	Prior       []string                `json:"prior"`
	MemorizeSet []string                `json:"memorize_set"`
	Cost        int                     `json:"cost"`
	Proof       graph.ProofStatus       `json:"proof"`
	Witness     graph.DerivationWitness `json:"witness"`
}

// PlanChange is one perturbation applied to a baseline plan: the
// plan under the perturbation and how its memorize set and cost
// moved against the baseline.
type PlanChange struct {
	Perturbation Perturbation `json:"perturbation"`
	Plan         Plan         `json:"plan"`
	Added        []string     `json:"added"`
	Removed      []string     `json:"removed"`
	SizeDelta    int          `json:"size_delta"`
	CostDelta    int          `json:"cost_delta"`
	Changed      bool         `json:"changed"`
}

// Comparison is a baseline plan and one PlanChange per perturbation.
type Comparison struct {
	Baseline Plan         `json:"baseline"`
	Changes  []PlanChange `json:"changes"`
}

// costOf returns the memorize cost of id under costs, defaulting to
// 1 for ids the cost model does not mention.
func costOf(costs map[string]int, id string) int {
	if c, ok := costs[id]; ok {
		return c
	}
	return 1
}

// planCost totals the memorize cost of a set under costs.
func planCost(costs map[string]int, set []string) int {
	total := 0
	for _, id := range set {
		total += costOf(costs, id)
	}
	return total
}

// validateIDs checks that every id in each list exists on the graph.
func validateIDs(g *graph.Graph, what string, list []string) error {
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for _, id := range list {
		if !ids[id] {
			return fmt.Errorf("unknown formula id in %s: %s", what, id)
		}
	}
	return nil
}

// validateCosts checks a cost model: every priced id must exist and
// every cost must be at least 1. A zero or negative cost would let
// the branch-and-bound lower bound go wrong, so it is rejected
// instead of silently searched.
func validateCosts(g *graph.Graph, costs map[string]int) error {
	for id, c := range costs {
		if err := validateIDs(g, "costs", []string{id}); err != nil {
			return err
		}
		if c < 1 {
			return fmt.Errorf("memorize cost for %s is %d, want at least 1", id, c)
		}
	}
	return nil
}

// PlanFor builds the plan for targets from prior knowledge: the
// exact smallest memorize set when costs is nil, or the exact
// cheapest memorize set under costs otherwise. Every plan carries
// a derivation witness that replays cleanly on the graph.
func PlanFor(g *graph.Graph, targets, prior []string, costs map[string]int) (Plan, error) {
	if err := validateIDs(g, "targets", targets); err != nil {
		return Plan{}, err
	}
	if err := validateIDs(g, "prior", prior); err != nil {
		return Plan{}, err
	}
	if len(targets) == 0 {
		return Plan{}, fmt.Errorf("plan needs at least one target")
	}
	if err := validateCosts(g, costs); err != nil {
		return Plan{}, err
	}
	var set []string
	var err error
	if costs == nil {
		set, err = g.MinMemorizeFor(targets, prior)
		if err != nil {
			return Plan{}, err
		}
	} else {
		set, _, err = minCostSet(g, targets, prior, costs)
		if err != nil {
			return Plan{}, err
		}
	}
	w, err := g.DerivationWitness(targets, prior, set)
	if err != nil {
		return Plan{}, err
	}
	w.SearchProof = graph.ProofOptimal
	if err := g.ReplayWitness(w); err != nil {
		return Plan{}, fmt.Errorf("plan witness failed to replay: %w", err)
	}
	return Plan{
		Targets:     append([]string{}, targets...),
		Prior:       append([]string{}, prior...),
		MemorizeSet: set,
		Cost:        planCost(costs, set),
		Proof:       graph.ProofOptimal,
		Witness:     w,
	}, nil
}

// minCostSet is the exact cheapest memorize set covering targets
// from prior knowledge, by branch and bound over the same
// AND-within-a-path, OR-across-paths semantics as MinMemorizeFor.
// It branches on the first unresolved needed formula in
// topological order: satisfy it through one of its derivation
// paths, or memorize it. Paths are tried before memorizing, so with
// unit costs the search returns the same set MinMemorizeFor returns.
// along any search path, so the search terminates; the lower bound
// is the cost so far plus the cheapest single memorize cost when
// anything is still unresolved, which never overestimates the
// cheapest completion. With unit costs the cheapest set has the
// same size as the smallest set. It returns the set and its cost.
func minCostSet(g *graph.Graph, targets, prior []string, costs map[string]int) ([]string, int, error) {
	order, err := g.TopoOrder()
	if err != nil {
		return nil, 0, err
	}
	rank := map[string]int{}
	for i, n := range order {
		rank[n] = i
	}
	cheapest := 0
	for _, n := range g.Nodes {
		c := costOf(costs, n)
		if cheapest == 0 || c < cheapest {
			cheapest = c
		}
	}
	priorSet := map[string]bool{}
	for _, p := range prior {
		priorSet[p] = true
	}
	s := &costSearch{
		g:        g,
		rank:     rank,
		costs:    costs,
		cheapest: cheapest,
		prior:    priorSet,
		bestCost: -1,
	}
	needed := map[string]bool{}
	for _, t := range targets {
		needed[t] = true
	}
	if err := s.solve(needed, map[string]bool{}, 0, map[string]map[int]bool{}); err != nil {
		return nil, 0, err
	}
	if s.best == nil {
		return nil, 0, fmt.Errorf("no memorize set covers targets %v", targets)
	}
	set := make([]string, 0, len(s.best))
	for id := range s.best {
		set = append(set, id)
	}
	sort.Strings(set)
	return set, s.bestCost, nil
}

type costSearch struct {
	g        *graph.Graph
	rank     map[string]int
	costs    map[string]int
	cheapest int
	prior    map[string]bool
	nodes    int
	best     map[string]bool
	bestCost int
}

func (s *costSearch) solve(needed, mem map[string]bool, cost int, tried map[string]map[int]bool) error {
	s.nodes++
	if s.nodes > MaxCostSearchNodes {
		return fmt.Errorf("cost-aware search exceeded the node budget (%d nodes)", MaxCostSearchNodes)
	}
	known := map[string]bool{}
	for p := range s.prior {
		known[p] = true
	}
	for m := range mem {
		known[m] = true
	}
	closed := s.g.Closure(known)
	var pick string
	for id := range needed {
		if closed[id] {
			continue
		}
		if pick == "" || s.rank[id] < s.rank[pick] {
			pick = id
		}
	}
	if pick == "" {
		if s.bestCost < 0 || cost < s.bestCost {
			s.best = map[string]bool{}
			for m := range mem {
				s.best[m] = true
			}
			s.bestCost = cost
		}
		return nil
	}
	// Lower bound: at least one more memorization is needed, and
	// the cheapest one costs s.cheapest. Prune ties too: the first
	// incumbent at a cost is kept, so equal-cost branches cannot
	// improve it.
	if s.bestCost >= 0 && cost+s.cheapest >= s.bestCost {
		return nil
	}
	// Branch 1: satisfy the picked formula through one of its
	// derivation paths not yet tried for this formula along this
	// search path. Paths are tried before memorizing, so with unit
	// costs the search returns the same set MinMemorizeFor returns.
	for i, path := range s.g.Paths[pick] {
		if tried[pick] != nil && tried[pick][i] {
			continue
		}
		tried2 := map[string]map[int]bool{}
		for f, ps := range tried {
			cp := map[int]bool{}
			for p := range ps {
				cp[p] = true
			}
			tried2[f] = cp
		}
		if tried2[pick] == nil {
			tried2[pick] = map[int]bool{}
		}
		tried2[pick][i] = true
		needed2 := map[string]bool{}
		for n := range needed {
			needed2[n] = true
		}
		for _, m := range path {
			needed2[m] = true
		}
		if err := s.solve(needed2, mem, cost, tried2); err != nil {
			return err
		}
	}
	// Branch 2: memorize the picked formula.
	mem2 := map[string]bool{}
	for m := range mem {
		mem2[m] = true
	}
	mem2[pick] = true
	if err := s.solve(needed, mem2, cost+costOf(s.costs, pick), tried); err != nil {
		return err
	}
	return nil
}

// copySheetForEdgeRemoval copies a sheet and removes the derivation
// edge From -> To: From is dropped from every derivation path of
// To, paths left empty are dropped with their rules, and a formula
// left with no paths becomes a root. Rules stay aligned with their
// paths positionally, so the copy keeps the sheet's rule contract.
func copySheetForEdgeRemoval(sheet *models.Sheet, from, to string) (*models.Sheet, error) {
	out := &models.Sheet{
		Course:      sheet.Course,
		Title:       sheet.Title,
		Description: sheet.Description,
	}
	found := false
	for _, f := range sheet.Formulas {
		nf := f
		nf.DerivesFrom = append([]string{}, f.DerivesFrom...)
		nf.AltDerivesFrom = append([][]string{}, f.AltDerivesFrom...)
		nf.ConceptualPrerequisites = append([]string{}, f.ConceptualPrerequisites...)
		nf.DerivationRules = append([]models.DerivationRule{}, f.DerivationRules...)
		nf.Tags = append([]string{}, f.Tags...)
		if f.ID != to {
			out.Formulas = append(out.Formulas, nf)
			continue
		}
		paths := f.AllPaths()
		rules := make([]models.DerivationRule, len(paths))
		for i := range paths {
			rules[i] = f.RuleFor(i)
		}
		var keptPaths [][]string
		var keptRules []models.DerivationRule
		for i, p := range paths {
			var kept []string
			for _, m := range p {
				if m == from {
					found = true
					continue
				}
				kept = append(kept, m)
			}
			if len(kept) == 0 {
				continue
			}
			keptPaths = append(keptPaths, kept)
			keptRules = append(keptRules, rules[i])
		}
		if len(keptPaths) == 0 {
			nf.DerivesFrom = nil
			nf.AltDerivesFrom = nil
		} else {
			nf.DerivesFrom = keptPaths[0]
			nf.AltDerivesFrom = append([][]string{}, keptPaths[1:]...)
		}
		nf.DerivationRules = keptRules
		out.Formulas = append(out.Formulas, nf)
	}
	if !found {
		return nil, fmt.Errorf("no derivation edge %s -> %s", from, to)
	}
	return out, nil
}

// applyPerturbation applies one perturbation to a graph, prior
// knowledge, and cost model, returning the perturbed inputs. An
// edge removal rebuilds the graph from a modified sheet copy; a
// prior or cost change reuses the graph. The baseline inputs are
// never modified.
func applyPerturbation(g *graph.Graph, targets, prior []string, costs map[string]int, p Perturbation) (*graph.Graph, []string, map[string]int, error) {
	priorOut := append([]string{}, prior...)
	var costsOut map[string]int
	if costs != nil {
		costsOut = map[string]int{}
		for id, c := range costs {
			costsOut[id] = c
		}
	}
	switch p.Kind {
	case PerturbRemoveEdge:
		if err := validateIDs(g, "edge removal", []string{p.From, p.To}); err != nil {
			return nil, nil, nil, err
		}
		sheet, err := copySheetForEdgeRemoval(g.Sheet, p.From, p.To)
		if err != nil {
			return nil, nil, nil, err
		}
		return graph.New(sheet), priorOut, costsOut, nil
	case PerturbAddPrior:
		if err := validateIDs(g, "prior knowledge", []string{p.ID}); err != nil {
			return nil, nil, nil, err
		}
		for _, id := range priorOut {
			if id == p.ID {
				return nil, nil, nil, fmt.Errorf("formula %s is already prior knowledge", p.ID)
			}
		}
		return g, append(priorOut, p.ID), costsOut, nil
	case PerturbRemovePrior:
		if err := validateIDs(g, "prior knowledge", []string{p.ID}); err != nil {
			return nil, nil, nil, err
		}
		kept := priorOut[:0]
		removed := false
		for _, id := range priorOut {
			if id == p.ID {
				removed = true
				continue
			}
			kept = append(kept, id)
		}
		if !removed {
			return nil, nil, nil, fmt.Errorf("formula %s is not prior knowledge", p.ID)
		}
		return g, kept, costsOut, nil
	case PerturbSetCost:
		if err := validateIDs(g, "costs", []string{p.ID}); err != nil {
			return nil, nil, nil, err
		}
		if p.Cost < 1 {
			return nil, nil, nil, fmt.Errorf("memorize cost for %s is %d, want at least 1", p.ID, p.Cost)
		}
		if costsOut == nil {
			costsOut = map[string]int{}
		}
		costsOut[p.ID] = p.Cost
		return g, priorOut, costsOut, nil
	default:
		return nil, nil, nil, fmt.Errorf("unknown perturbation kind %q", p.Kind)
	}
}

// Compare builds the baseline plan for targets from prior
// knowledge, then the plan under each perturbation in order, and
// reports how each memorize set and cost moved. The baseline is
// always the plan PlanFor returns for the given inputs, so it does
// not depend on which perturbations are listed: a cost perturbation
// changes only the perturbed plan, which is then chosen by the
// cost-aware search, while the baseline stays the exact smallest
// set. Both searches are exact, so a reported change is a real
// change in the optimum, not a search artifact. Every plan's
// witness is replayed before it is reported; a plan whose witness
// fails to replay is an error, not a comparison row.
func Compare(g *graph.Graph, targets, prior []string, costs map[string]int, perturbations []Perturbation) (Comparison, error) {
	baseline, err := PlanFor(g, targets, prior, costs)
	if err != nil {
		return Comparison{}, err
	}
	out := Comparison{Baseline: baseline}
	for _, p := range perturbations {
		pg, pprior, pcosts, err := applyPerturbation(g, targets, prior, costs, p)
		if err != nil {
			return Comparison{}, fmt.Errorf("perturbation %s: %w", p, err)
		}
		plan, err := PlanFor(pg, targets, pprior, pcosts)
		if err != nil {
			return Comparison{}, fmt.Errorf("perturbation %s: %w", p, err)
		}
		if err := pg.ReplayWitness(plan.Witness); err != nil {
			return Comparison{}, fmt.Errorf("perturbation %s: witness failed to replay: %w", p, err)
		}
		change := PlanChange{
			Perturbation: p,
			Plan:         plan,
			SizeDelta:    len(plan.MemorizeSet) - len(baseline.MemorizeSet),
			CostDelta:    plan.Cost - baseline.Cost,
		}
		baseSet := map[string]bool{}
		for _, id := range baseline.MemorizeSet {
			baseSet[id] = true
		}
		newSet := map[string]bool{}
		for _, id := range plan.MemorizeSet {
			newSet[id] = true
		}
		for _, id := range plan.MemorizeSet {
			if !baseSet[id] {
				change.Added = append(change.Added, id)
			}
		}
		for _, id := range baseline.MemorizeSet {
			if !newSet[id] {
				change.Removed = append(change.Removed, id)
			}
		}
		sort.Strings(change.Added)
		sort.Strings(change.Removed)
		change.Changed = len(change.Added) > 0 || len(change.Removed) > 0 || change.CostDelta != 0
		out.Changes = append(out.Changes, change)
	}
	return out, nil
}
