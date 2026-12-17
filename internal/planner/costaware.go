package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
)

// Cost-aware memorization and target selection (FF-08).
//
// MinMemorizeFor minimizes the number of memorized formulas, which
// treats every formula as equally hard to acquire. This layer plans
// around documented per-formula acquisition costs instead, on top
// of the exact weighted acquisition solver in internal/graph: the
// search itself is not duplicated here.
//
// Two objectives are defined separately, and their names stay
// visible in every result:
//
//   - ObjectiveMinCostFullCoverage (MinCostFor): minimize the sum
//     of acquisition costs subject to every target being derivable
//     from prior knowledge plus the chosen set. Target weights do
//     not exist in this objective; every target is mandatory.
//   - ObjectivePartialCoverage (PartialCoverageFor): within an
//     explicit cost budget, maximize the summed weight of the
//     covered targets first and minimize total cost second. Target
//     weights exist only here.
//
// Costs are documented planning numbers. The cost model records
// where they came from (user-supplied or empirical) and a note
// saying what they represent; the planner takes them as given and
// never presents them as a measure of true learning difficulty.
// Declared cost contract: zero costs are allowed; negative, NaN,
// and infinite costs are errors; a formula the cost model does not
// mention either defaults to unit cost 1 (reported in
// DefaultedCostIDs) or, under MissingCostError, fails the request.
// Unit costs reduce exactly to the cardinality result, because the
// underlying solver delegates equal-cost full coverage to
// MinMemorizeFor.
//
// Every plan carries the total objective, the chosen nodes, the
// covered and uncovered targets, a model dependency witness, the
// assumptions the answer rests on, and a sensitivity report: each
// candidate formula's cost is halved and doubled in turn and the
// exact problem is re-solved, so the report shows which single
// cost changes would move the chosen set. Nothing here activates
// by default.

// Objective names for cost-aware plans.
const (
	// ObjectiveMinCostFullCoverage is the mandatory-target
	// objective: cheapest set that makes every target derivable.
	ObjectiveMinCostFullCoverage = "min-cost-full-coverage"
	// ObjectivePartialCoverage is the budgeted objective: most
	// covered target weight within the budget, then cheapest.
	ObjectivePartialCoverage = "partial-coverage-max-weight"
)

// CostSource records where acquisition costs came from. Only these
// two sources are accepted, so a cost model always states whether
// its numbers are the user's own estimates or measured values.
type CostSource string

const (
	// CostSourceUserSupplied marks costs the user estimated.
	CostSourceUserSupplied CostSource = "user-supplied"
	// CostSourceEmpirical marks costs measured from observation,
	// with the measurement described in the note.
	CostSourceEmpirical CostSource = "empirical"
)

// MissingCostPolicy declares what a formula with no stated cost
// means.
type MissingCostPolicy string

const (
	// MissingCostUnitDefault prices an unmentioned formula at unit
	// cost 1 and reports it in DefaultedCostIDs. This is the
	// default (the empty policy means the same).
	MissingCostUnitDefault MissingCostPolicy = "unit-default"
	// MissingCostError rejects the request when any candidate
	// formula in the targets' dependency cone has no stated cost.
	MissingCostError MissingCostPolicy = "error"
)

// AcquisitionCosts is a documented per-formula cost model. Source
// and Note are required: costs without a stated origin are not
// accepted. Costs maps formula ids to nonnegative finite costs.
type AcquisitionCosts struct {
	Source  CostSource         `json:"source"`
	Note    string             `json:"note"`
	Costs   map[string]float64 `json:"costs"`
	Missing MissingCostPolicy  `json:"missing,omitempty"`
}

// CostSensitivity is one exact re-solve under a single perturbed
// cost: the perturbed formula, its base and perturbed costs, and
// the resulting chosen set, covered targets, and total objective.
type CostSensitivity struct {
	ID                string   `json:"id"`
	Perturbation      string   `json:"perturbation"`
	BaseCost          float64  `json:"base_cost"`
	PerturbedCost     float64  `json:"perturbed_cost"`
	SetChanged        bool     `json:"set_changed"`
	ChosenNodes       []string `json:"chosen_nodes"`
	CoveredTargets    []string `json:"covered_targets"`
	NewTotalObjective float64  `json:"new_total_objective"`
}

// MaxSensitivityCandidates caps how many candidate formulas get
// perturbation re-solves, chosen nodes first. A capped report sets
// SensitivityTruncated and says so in the assumptions, so a
// partial sensitivity report never reads as a complete one.
const MaxSensitivityCandidates = 64

// CostAwarePlan is the outcome of MinCostFor or
// PartialCoverageFor. TotalObjective is the total acquisition cost
// of ChosenNodes under the stated cost model; CoveredWeight and
// Budget apply to the partial-coverage objective only. Witness is
// the model dependency witness for the covered targets, labelled
// by WitnessKind and explained by WitnessNote. Assumptions states
// what the answer rests on, including the cost source and note.
type CostAwarePlan struct {
	Objective            string                   `json:"objective"`
	ObjectiveDefinition  string                   `json:"objective_definition"`
	Targets              []string                 `json:"targets"`
	Prior                []string                 `json:"prior"`
	ChosenNodes          []string                 `json:"chosen_nodes"`
	TotalObjective       float64                  `json:"total_objective"`
	AcquisitionCosts     map[string]float64       `json:"acquisition_costs"`
	CoveredTargets       []string                 `json:"covered_targets"`
	UncoveredTargets     []string                 `json:"uncovered_targets"`
	CoveredWeight        float64                  `json:"covered_weight,omitempty"`
	Budget               *float64                 `json:"budget,omitempty"`
	CostSource           CostSource               `json:"cost_source"`
	CostNote             string                   `json:"cost_note"`
	DefaultedCostIDs     []string                 `json:"defaulted_cost_ids"`
	Assumptions          []string                 `json:"assumptions"`
	Exact                bool                     `json:"exact"`
	OptimalityStatus     graph.ProofStatus        `json:"optimality_status"`
	Witness              graph.FeasibilityWitness `json:"witness"`
	WitnessKind          string                   `json:"witness_kind"`
	WitnessNote          string                   `json:"witness_note"`
	Sensitivity          []CostSensitivity        `json:"sensitivity"`
	SensitivityTruncated bool                     `json:"sensitivity_truncated"`
}

// MinCostFor finds the cheapest memorize set that makes every
// target derivable from prior knowledge plus the set, under the
// documented cost model. Every target is mandatory and target
// weights play no part. With unit costs the result is exactly the
// MinMemorizeFor set.
func MinCostFor(g *graph.Graph, targets, prior []string, costs AcquisitionCosts) (CostAwarePlan, error) {
	return costAwarePlan(g, targets, prior, costs, nil, nil)
}

// PartialCoverageFor is the separately defined partial-coverage
// objective: within budget, maximize the summed weight of covered
// targets, then minimize total cost. Weights map target ids to
// nonnegative finite weights (unmentioned targets weigh 1; a
// weight for a non-target is an error). This is the only objective
// target weights exist in.
func PartialCoverageFor(g *graph.Graph, targets, prior []string, costs AcquisitionCosts, weights map[string]float64, budget float64) (CostAwarePlan, error) {
	if math.IsNaN(budget) || math.IsInf(budget, 0) || budget < 0 {
		return CostAwarePlan{}, fmt.Errorf("budget is %v, want a nonnegative finite number", budget)
	}
	return costAwarePlan(g, targets, prior, costs, weights, &budget)
}

// costAwarePlan validates the documented cost model, solves through
// the exact weighted solver, and attaches assumptions and the
// sensitivity report.
func costAwarePlan(g *graph.Graph, targets, prior []string, costs AcquisitionCosts, weights map[string]float64, budget *float64) (CostAwarePlan, error) {
	if err := validateAcquisitionCosts(g, costs); err != nil {
		return CostAwarePlan{}, err
	}
	candidates, err := costCandidates(g, targets, prior)
	if err != nil {
		return CostAwarePlan{}, err
	}
	var defaulted []string
	for _, id := range candidates {
		if _, ok := costs.Costs[id]; !ok {
			defaulted = append(defaulted, id)
		}
	}
	if costs.Missing == MissingCostError && len(defaulted) > 0 {
		return CostAwarePlan{}, fmt.Errorf("missing acquisition cost for %s (strict cost model requires a stated cost for every candidate)", strings.Join(defaulted, ", "))
	}
	if defaulted == nil {
		defaulted = []string{}
	}

	solve := func(costMap map[string]float64) (graph.WeightedAcquisitionResult, error) {
		return g.WeightedAcquisition(graph.WeightedAcquisitionRequest{
			Targets:    targets,
			Prior:      prior,
			Costs:      costMap,
			Priorities: weights,
			Budget:     budget,
		})
	}
	res, err := solve(costs.Costs)
	if err != nil {
		return CostAwarePlan{}, err
	}

	plan := CostAwarePlan{
		Targets:          dedupeKeepOrder(targets),
		Prior:            dedupeKeepOrder(prior),
		ChosenNodes:      res.Set,
		TotalObjective:   res.TotalCost,
		AcquisitionCosts: res.AcquisitionCosts,
		CoveredTargets:   res.CoveredTargets,
		UncoveredTargets: res.UncoveredTargets,
		CostSource:       costs.Source,
		CostNote:         strings.TrimSpace(costs.Note),
		DefaultedCostIDs: defaulted,
		Exact:            res.Exact,
		OptimalityStatus: res.OptimalityStatus,
		Witness:          res.Witness,
		WitnessKind:      res.WitnessKind,
		WitnessNote:      res.WitnessNote,
	}
	if budget == nil {
		plan.Objective = ObjectiveMinCostFullCoverage
		plan.ObjectiveDefinition = "minimize total acquisition cost subject to every target being derivable from prior knowledge plus the chosen set; target weights do not exist in this objective"
	} else {
		plan.Objective = ObjectivePartialCoverage
		plan.ObjectiveDefinition = "within the stated budget, maximize the summed weight of covered targets first, then minimize total acquisition cost; target weights exist only in this objective"
		plan.CoveredWeight = res.CoveredPriority
		b := *budget
		plan.Budget = &b
	}
	plan.Assumptions = costAssumptions(costs, defaulted, budget)

	// Sensitivity: halve and double each candidate's resolved cost
	// in turn and re-solve exactly. Chosen nodes come first so a
	// capped report still covers the set being recommended.
	ordered := sensitivityOrder(candidates, res.Set)
	if len(ordered) > MaxSensitivityCandidates {
		ordered = ordered[:MaxSensitivityCandidates]
		plan.SensitivityTruncated = true
		plan.Assumptions = append(plan.Assumptions, fmt.Sprintf(
			"sensitivity report covers the first %d candidate formulas (chosen nodes first) of %d; the rest were not perturbed",
			MaxSensitivityCandidates, len(candidates)))
	}
	plan.Sensitivity = []CostSensitivity{}
	for _, id := range ordered {
		base := resolvedCost(costs.Costs, id)
		for _, p := range []struct {
			name  string
			value float64
		}{
			{"cost-halved", base / 2},
			{"cost-doubled", doubledCost(base)},
		} {
			perturbed := make(map[string]float64, len(costs.Costs)+1)
			for k, v := range costs.Costs {
				perturbed[k] = v
			}
			perturbed[id] = p.value
			alt, err := solve(perturbed)
			if err != nil {
				return CostAwarePlan{}, err
			}
			plan.Sensitivity = append(plan.Sensitivity, CostSensitivity{
				ID:                id,
				Perturbation:      p.name,
				BaseCost:          base,
				PerturbedCost:     p.value,
				SetChanged:        !sameStrings(alt.Set, res.Set),
				ChosenNodes:       alt.Set,
				CoveredTargets:    alt.CoveredTargets,
				NewTotalObjective: alt.TotalCost,
			})
		}
	}
	return plan, nil
}

// validateAcquisitionCosts enforces the documented cost contract:
// a known source, a note, known ids, and nonnegative finite costs.
func validateAcquisitionCosts(g *graph.Graph, costs AcquisitionCosts) error {
	switch costs.Source {
	case CostSourceUserSupplied, CostSourceEmpirical:
	default:
		return fmt.Errorf("acquisition cost source is %q, want %q or %q", costs.Source, CostSourceUserSupplied, CostSourceEmpirical)
	}
	if strings.TrimSpace(costs.Note) == "" {
		return fmt.Errorf("acquisition costs need a note saying what they represent and where they came from")
	}
	switch costs.Missing {
	case "", MissingCostUnitDefault, MissingCostError:
	default:
		return fmt.Errorf("missing-cost policy is %q, want %q or %q", costs.Missing, MissingCostUnitDefault, MissingCostError)
	}
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for id, c := range costs.Costs {
		if !ids[id] {
			return fmt.Errorf("unknown formula id in acquisition costs: %s", id)
		}
		if math.IsNaN(c) || math.IsInf(c, 0) || c < 0 {
			return fmt.Errorf("acquisition cost for %s is %v, want a nonnegative finite number", id, c)
		}
	}
	return nil
}

// costCandidates returns the formulas a plan could choose: the
// targets' dependency cone minus what prior knowledge already
// derives, sorted. Unknown target or prior ids are errors here so
// the missing-cost check never runs on a malformed request.
func costCandidates(g *graph.Graph, targets, prior []string) ([]string, error) {
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	if len(dedupeKeepOrder(targets)) == 0 {
		return nil, fmt.Errorf("cost-aware planning needs at least one target")
	}
	for _, t := range targets {
		if !ids[t] {
			return nil, fmt.Errorf("unknown formula id: %s", t)
		}
	}
	for _, p := range prior {
		if !ids[p] {
			return nil, fmt.Errorf("unknown prior id: %s", p)
		}
	}
	priorKnown := map[string]bool{}
	for _, p := range prior {
		priorKnown[p] = true
	}
	priorClosed := g.Closure(priorKnown)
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
	var out []string
	for id := range cone {
		if !priorClosed[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}

// costAssumptions states what a plan rests on, in the result
// itself rather than only in documentation.
func costAssumptions(costs AcquisitionCosts, defaulted []string, budget *float64) []string {
	out := []string{
		fmt.Sprintf("acquisition costs are %s planning numbers (%s); they are taken as given and are not a measure of true learning difficulty",
			costs.Source, strings.TrimSpace(costs.Note)),
		"optimality is relative to the stated costs and the sheet's certified derivation paths; the witness shows coverage inside that model, not a mathematical proof",
		"prior knowledge is assumed already known at zero additional cost, including everything it derives",
	}
	if len(defaulted) > 0 {
		out = append(out, fmt.Sprintf("formulas with no stated cost default to unit cost 1: %s", strings.Join(defaulted, ", ")))
	} else {
		out = append(out, "every candidate formula carries a stated cost; no unit-cost default was used")
	}
	if budget != nil {
		out = append(out, "target weights apply only to this partial-coverage objective; uncovered targets are reported, not silently dropped")
	}
	out = append(out, "sensitivity entries are exact re-solves with one candidate cost halved or doubled (a zero cost doubles to one unit), everything else unchanged")
	return out
}

// resolvedCost returns the stated cost of id, or unit cost when the
// model does not mention it.
func resolvedCost(costs map[string]float64, id string) float64 {
	if c, ok := costs[id]; ok {
		return c
	}
	return 1
}

// doubledCost doubles a cost; a zero cost doubles to one unit so
// the perturbation still tests whether pricing a free formula
// would move the plan.
func doubledCost(base float64) float64 {
	if base == 0 {
		return 1
	}
	return base * 2
}

// sensitivityOrder lists chosen nodes first (sorted), then the
// remaining candidates sorted.
func sensitivityOrder(candidates, chosen []string) []string {
	chosenSet := map[string]bool{}
	for _, id := range chosen {
		chosenSet[id] = true
	}
	var out, rest []string
	for _, id := range candidates {
		if chosenSet[id] {
			out = append(out, id)
		} else {
			rest = append(rest, id)
		}
	}
	return append(out, rest...)
}

func dedupeKeepOrder(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range in {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
