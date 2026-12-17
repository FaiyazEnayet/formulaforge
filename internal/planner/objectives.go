package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Objective-specific study policies (FF-09).
//
// Leverage, closure, and optimum cardinality answer different
// questions, so a single "best formula" ranking has no universal
// meaning. This layer exposes the questions as separate named
// policies, each with its own explanation carried in the result:
//
//   - ObjectiveFewestMemorized: fewest additional memorized
//     formulas that make every target derivable.
//   - ObjectiveMinLearningTime: minimum total stated learning time
//     that makes every target derivable. Learning times are the
//     documented acquisition-cost model from FF-08, taken as given
//     and never presented as measured difficulty.
//   - ObjectiveMaxTargetsAtBudget: maximum number of derivable
//     targets within a stated learning-time budget.
//   - ObjectiveMaxImportanceAtBudget: maximum summed target
//     importance within the same budget. Importance exists only in
//     this objective (and in the greedy comparison below).
//   - ObjectiveRobustCoverage: maximum number of targets derivable
//     within the budget when uncertain links are excluded. A link
//     is uncertain when its derivation rule is unreviewed or states
//     assumptions; robust coverage counts only derivations through
//     reviewed rules stating no assumptions. Conceptual links never
//     grant derivability in any policy.
//   - ObjectiveGreedyBudgeted: a greedy marginal-gain variant of
//     the importance objective, included for comparison. It is a
//     heuristic: AND-complementary formulas can each cover nothing
//     alone and everything together, so greedy can miss the
//     optimum. Its result is always labelled HEURISTIC, never
//     EXACT.
//
// The five named policies are exact: they run on the exact solvers
// already in the tree (MinMemorizeFor and the FO5 weighted
// acquisition solver) rather than duplicating search machinery, and
// their SolutionKind is EXACT only because that search ran to
// completion. Nothing here activates by default; callers opt in by
// calling CompareObjectivePolicies or an individual policy.

// Objective names for study policies. The names stay visible in
// every result so a set is never read as best in some universal
// sense, only as best for the named objective.
const (
	// ObjectiveFewestMemorized is fewest additional memorized
	// formulas covering every target.
	ObjectiveFewestMemorized = "fewest-additional-memorized"
	// ObjectiveMinLearningTime is minimum total stated learning
	// time covering every target.
	ObjectiveMinLearningTime = "minimum-stated-learning-time"
	// ObjectiveMaxTargetsAtBudget is the most derivable targets
	// within the budget, every target counting the same.
	ObjectiveMaxTargetsAtBudget = "maximum-derivable-targets-at-budget"
	// ObjectiveMaxImportanceAtBudget is the most summed target
	// importance within the budget.
	ObjectiveMaxImportanceAtBudget = "maximum-weighted-importance-at-budget"
	// ObjectiveRobustCoverage is the most targets derivable within
	// the budget with uncertain links excluded.
	ObjectiveRobustCoverage = "maximum-robust-coverage-uncertain-links-excluded"
	// ObjectiveGreedyBudgeted is the greedy marginal-gain variant
	// of the importance objective. Always HEURISTIC.
	ObjectiveGreedyBudgeted = "greedy-budgeted-coverage"
)

// SolutionKind states how a policy result was obtained. EXACT is
// claimed only for a search that ran to completion; a greedy
// budgeted solution is HEURISTIC, never EXACT.
type SolutionKind string

const (
	// SolutionExact marks a result from a completed exact search.
	SolutionExact SolutionKind = "EXACT"
	// SolutionHeuristic marks a result with no optimality claim.
	SolutionHeuristic SolutionKind = "HEURISTIC"
)

// ObjectiveRequest is one study-policy problem. Targets are the
// formulas to cover and Prior is prior knowledge. LearningTime is
// the documented stated-time model (the FF-08 acquisition-cost
// model read as time); it is required, because a minimum-time or
// budgeted policy without stated times would invent numbers.
// Importance maps target ids to nonnegative importance for the
// weighted objective (unmentioned targets weigh 1; importance for
// a non-target is an error). Budget caps total stated learning
// time for the budgeted policies and is required by
// CompareObjectivePolicies.
type ObjectiveRequest struct {
	Targets      []string
	Prior        []string
	LearningTime *AcquisitionCosts
	Importance   map[string]float64
	Budget       *float64
}

// PolicyResult is one policy's answer. Objective and Explanation
// name the question the set answers; ObjectiveValue is the value
// of that objective in ObjectiveUnit. TotalLearningTime is the
// set's summed stated learning time, reported for every policy so
// the trade-offs stay comparable. CoveredTargets and
// UncoveredTargets partition the requested targets in request
// order; for robust coverage, covered means derivable with
// uncertain links excluded. Assumptions states what the answer
// rests on.
type PolicyResult struct {
	Objective         string       `json:"objective"`
	Explanation       string       `json:"explanation"`
	SolutionKind      SolutionKind `json:"solution_kind"`
	Set               []string     `json:"set"`
	CoveredTargets    []string     `json:"covered_targets"`
	UncoveredTargets  []string     `json:"uncovered_targets"`
	ObjectiveValue    float64      `json:"objective_value"`
	ObjectiveUnit     string       `json:"objective_unit"`
	TotalLearningTime float64      `json:"total_learning_time"`
	Budget            *float64     `json:"budget,omitempty"`
	Assumptions       []string     `json:"assumptions"`
}

// CompareObjectivePolicies runs every named policy on one request
// and returns them in a fixed order: the five exact policies, then
// the greedy heuristic for comparison. The request must state
// learning times and a budget; invalid input fails closed with no
// partial results.
func CompareObjectivePolicies(g *graph.Graph, req ObjectiveRequest) ([]PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, true); err != nil {
		return nil, err
	}
	policies := []func(*graph.Graph, ObjectiveRequest) (PolicyResult, error){
		FewestMemorizedPolicy,
		MinLearningTimePolicy,
		MaxTargetsAtBudgetPolicy,
		MaxImportanceAtBudgetPolicy,
		RobustCoveragePolicy,
		GreedyBudgetedPolicy,
	}
	out := make([]PolicyResult, 0, len(policies))
	for _, policy := range policies {
		r, err := policy(g, req)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// FewestMemorizedPolicy finds a smallest additional memorize set
// that makes every target derivable from prior knowledge plus the
// set, ignoring stated learning time and importance.
func FewestMemorizedPolicy(g *graph.Graph, req ObjectiveRequest) (PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, false); err != nil {
		return PolicyResult{}, err
	}
	set, err := g.MinMemorizeFor(req.Targets, req.Prior)
	if err != nil {
		return PolicyResult{}, err
	}
	r := baseResult(req, ObjectiveFewestMemorized,
		"fewest additional memorized formulas that make every target derivable; stated learning time and target importance play no part",
		SolutionExact, set, "additional memorized formulas", float64(len(set)), nil)
	fillCoverage(g, req, &r)
	r.Assumptions = append(r.Assumptions,
		"optimality is cardinality only: a smaller set can still take longer to learn than a larger one")
	return r, nil
}

// MinLearningTimePolicy finds the memorize set with the minimum
// total stated learning time that makes every target derivable.
// With every stated time equal to 1 it returns exactly the
// fewest-memorized set.
func MinLearningTimePolicy(g *graph.Graph, req ObjectiveRequest) (PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, false); err != nil {
		return PolicyResult{}, err
	}
	res, err := g.WeightedAcquisition(graph.WeightedAcquisitionRequest{
		Targets: req.Targets,
		Prior:   req.Prior,
		Costs:   req.LearningTime.Costs,
	})
	if err != nil {
		return PolicyResult{}, err
	}
	r := baseResult(req, ObjectiveMinLearningTime,
		"minimum total stated learning time that makes every target derivable; the set may memorize more formulas than the fewest-memorized policy",
		SolutionExact, res.Set, "stated learning time", res.TotalCost, nil)
	fillCoverage(g, req, &r)
	r.Assumptions = append(r.Assumptions, learningTimeAssumptions(req)...)
	return r, nil
}

// MaxTargetsAtBudgetPolicy maximizes the number of derivable
// targets within the stated learning-time budget, every target
// counting the same.
func MaxTargetsAtBudgetPolicy(g *graph.Graph, req ObjectiveRequest) (PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, true); err != nil {
		return PolicyResult{}, err
	}
	res, err := g.WeightedAcquisition(graph.WeightedAcquisitionRequest{
		Targets: req.Targets,
		Prior:   req.Prior,
		Costs:   req.LearningTime.Costs,
		Budget:  req.Budget,
	})
	if err != nil {
		return PolicyResult{}, err
	}
	r := budgetedResult(req, ObjectiveMaxTargetsAtBudget,
		"maximum number of derivable targets within the stated learning-time budget; every target counts the same and importance plays no part",
		res, "derivable targets", float64(len(res.CoveredTargets)))
	r.Assumptions = append(r.Assumptions, learningTimeAssumptions(req)...)
	return r, nil
}

// MaxImportanceAtBudgetPolicy maximizes the summed importance of
// derivable targets within the stated learning-time budget.
func MaxImportanceAtBudgetPolicy(g *graph.Graph, req ObjectiveRequest) (PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, true); err != nil {
		return PolicyResult{}, err
	}
	res, err := g.WeightedAcquisition(graph.WeightedAcquisitionRequest{
		Targets:    req.Targets,
		Prior:      req.Prior,
		Costs:      req.LearningTime.Costs,
		Priorities: req.Importance,
		Budget:     req.Budget,
	})
	if err != nil {
		return PolicyResult{}, err
	}
	r := budgetedResult(req, ObjectiveMaxImportanceAtBudget,
		"maximum summed target importance derivable within the stated learning-time budget; one important target can outweigh several unimportant ones",
		res, "weighted target importance", res.CoveredPriority)
	r.Assumptions = append(r.Assumptions, learningTimeAssumptions(req)...)
	r.Assumptions = append(r.Assumptions,
		"importance values are the stated target priorities (unmentioned targets weigh 1); they exist only in this objective and the greedy comparison")
	return r, nil
}

// RobustCoveragePolicy maximizes the number of targets derivable
// within the budget when uncertain links are excluded: only
// derivations through reviewed rules stating no assumptions count.
func RobustCoveragePolicy(g *graph.Graph, req ObjectiveRequest) (PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, true); err != nil {
		return PolicyResult{}, err
	}
	robust, excluded := robustGraph(g)
	res, err := robust.WeightedAcquisition(graph.WeightedAcquisitionRequest{
		Targets: req.Targets,
		Prior:   req.Prior,
		Costs:   req.LearningTime.Costs,
		Budget:  req.Budget,
	})
	if err != nil {
		return PolicyResult{}, err
	}
	r := budgetedResult(req, ObjectiveRobustCoverage,
		"maximum number of targets derivable within the stated learning-time budget when uncertain links are excluded; a target counts only through reviewed rules stating no assumptions",
		res, "robustly derivable targets", float64(len(res.CoveredTargets)))
	r.Assumptions = append(r.Assumptions, learningTimeAssumptions(req)...)
	r.Assumptions = append(r.Assumptions, fmt.Sprintf(
		"uncertain links excluded: %d derivation path(s) whose rule is unreviewed or states assumptions do not count toward robust coverage; covered here means derivable without them",
		excluded))
	return r, nil
}

// GreedyBudgetedPolicy is the greedy marginal-gain variant of the
// importance objective: repeatedly memorize the affordable formula
// with the best newly covered importance per stated learning time.
// It is a heuristic with no optimality claim, labelled HEURISTIC
// in the result and its explanation, never EXACT.
func GreedyBudgetedPolicy(g *graph.Graph, req ObjectiveRequest) (PolicyResult, error) {
	if err := validateObjectiveRequest(g, req, true); err != nil {
		return PolicyResult{}, err
	}
	candidates, err := costCandidates(g, req.Targets, req.Prior)
	if err != nil {
		return PolicyResult{}, err
	}
	timeOf := func(id string) float64 { return resolvedCost(req.LearningTime.Costs, id) }
	importanceOf := func(id string) float64 {
		if v, ok := req.Importance[id]; ok {
			return v
		}
		return 1
	}
	coveredImportance := func(set map[string]bool) float64 {
		known := map[string]bool{}
		for _, p := range req.Prior {
			known[p] = true
		}
		for id := range set {
			known[id] = true
		}
		closed := g.Closure(known)
		total := 0.0
		for _, t := range dedupeKeepOrder(req.Targets) {
			if closed[t] {
				total += importanceOf(t)
			}
		}
		return total
	}

	chosen := map[string]bool{}
	spent := 0.0
	current := coveredImportance(chosen)
	for {
		best := ""
		bestRatio, bestGain := -1.0, 0.0
		for _, id := range candidates {
			if chosen[id] || spent+timeOf(id) > *req.Budget+1e-9 {
				continue
			}
			chosen[id] = true
			gain := coveredImportance(chosen) - current
			delete(chosen, id)
			if gain <= 1e-9 {
				continue
			}
			ratio := math.Inf(1)
			if timeOf(id) > 0 {
				ratio = gain / timeOf(id)
			}
			better := ratio > bestRatio+1e-12 ||
				(math.Abs(ratio-bestRatio) <= 1e-12 && (gain > bestGain+1e-12 ||
					(math.Abs(gain-bestGain) <= 1e-12 && (best == "" || id < best))))
			if better {
				best, bestRatio, bestGain = id, ratio, gain
			}
		}
		if best == "" {
			break
		}
		chosen[best] = true
		spent += timeOf(best)
		current += bestGain
	}

	set := make([]string, 0, len(chosen))
	for id := range chosen {
		set = append(set, id)
	}
	sort.Strings(set)
	r := baseResult(req, ObjectiveGreedyBudgeted,
		"HEURISTIC greedy budgeted coverage: repeatedly memorize the affordable formula with the best newly covered importance per stated learning time; this is not an optimum and AND-complementary formulas can be missed",
		SolutionHeuristic, set, "weighted target importance", current, req.Budget)
	fillCoverage(g, req, &r)
	r.Assumptions = append(r.Assumptions, learningTimeAssumptions(req)...)
	r.Assumptions = append(r.Assumptions,
		"greedy marginal-gain heuristic: no optimality claim; compare with maximum-weighted-importance-at-budget for the exact answer")
	return r, nil
}

// robustGraph rebuilds the graph keeping only derivation paths
// whose rule is certified and states no assumptions, and reports
// how many paths were excluded as uncertain. Unreviewed paths
// never enter the ordinary graph either; they are counted here so
// the exclusion is stated in full.
func robustGraph(g *graph.Graph) (*graph.Graph, int) {
	excluded := 0
	var fs []models.Formula
	for _, f := range g.Sheet.Formulas {
		nf := f
		nf.DerivesFrom = nil
		nf.AltDerivesFrom = nil
		nf.DerivationRules = nil
		var kept [][]string
		var rules []models.DerivationRule
		for i, p := range f.AllPaths() {
			rule := f.RuleFor(i)
			if rule.Certified() && strings.TrimSpace(rule.Assumptions) == "" {
				kept = append(kept, p)
				rules = append(rules, rule)
			} else {
				excluded++
			}
		}
		if len(kept) > 0 {
			nf.DerivesFrom = kept[0]
			nf.AltDerivesFrom = kept[1:]
			nf.DerivationRules = rules
		}
		fs = append(fs, nf)
	}
	sheet := &models.Sheet{Course: g.Sheet.Course, Title: g.Sheet.Title, Formulas: fs}
	return graph.New(sheet), excluded
}

// validateObjectiveRequest fails closed on a request a policy
// cannot answer honestly: no targets, unknown ids, no stated
// learning-time model, a missing or invalid budget where one is
// required, and invalid importance values.
func validateObjectiveRequest(g *graph.Graph, req ObjectiveRequest, needBudget bool) error {
	if g == nil || g.Sheet == nil {
		return fmt.Errorf("objective policies need a graph")
	}
	if len(dedupeKeepOrder(req.Targets)) == 0 {
		return fmt.Errorf("objective policies need at least one target")
	}
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for _, t := range req.Targets {
		if !ids[t] {
			return fmt.Errorf("unknown formula id: %s", t)
		}
	}
	for _, p := range req.Prior {
		if !ids[p] {
			return fmt.Errorf("unknown prior id: %s", p)
		}
	}
	if req.LearningTime == nil {
		return fmt.Errorf("objective policies need stated learning times: supply a documented learning-time model instead of invented numbers")
	}
	if err := validateAcquisitionCosts(g, *req.LearningTime); err != nil {
		return err
	}
	if req.LearningTime.Missing == MissingCostError {
		candidates, err := costCandidates(g, req.Targets, req.Prior)
		if err != nil {
			return err
		}
		var missing []string
		for _, id := range candidates {
			if _, ok := req.LearningTime.Costs[id]; !ok {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("missing stated learning time for %s (strict model requires a stated time for every candidate)", strings.Join(missing, ", "))
		}
	}
	targetSet := map[string]bool{}
	for _, t := range req.Targets {
		targetSet[t] = true
	}
	for id, v := range req.Importance {
		if !ids[id] {
			return fmt.Errorf("unknown formula id in importance: %s", id)
		}
		if !targetSet[id] {
			return fmt.Errorf("importance for %s, which is not a target", id)
		}
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("importance for %s is %v, want a nonnegative finite number", id, v)
		}
	}
	if needBudget && req.Budget == nil {
		return fmt.Errorf("budgeted objective policies need a stated learning-time budget")
	}
	if req.Budget != nil && (*req.Budget < 0 || math.IsNaN(*req.Budget) || math.IsInf(*req.Budget, 0)) {
		return fmt.Errorf("budget is %v, want a nonnegative finite number", *req.Budget)
	}
	return nil
}

// baseResult assembles a PolicyResult, partitioning targets by
// closure under prior knowledge plus the set in the ordinary
// graph. Robust coverage overrides the partition with the solver's
// own covered list through budgetedResult.
func baseResult(req ObjectiveRequest, objective, explanation string, kind SolutionKind, set []string, unit string, value float64, budget *float64) PolicyResult {
	if set == nil {
		set = []string{}
	}
	r := PolicyResult{
		Objective:      objective,
		Explanation:    explanation,
		SolutionKind:   kind,
		Set:            set,
		ObjectiveValue: value,
		ObjectiveUnit:  unit,
		Budget:         budget,
		Assumptions: []string{
			"each policy answers its own named objective; no set here is best in a universal sense",
			"derivability uses certified derivation paths only; conceptual links never grant derivability",
		},
	}
	for _, id := range set {
		r.TotalLearningTime += resolvedCost(req.LearningTime.Costs, id)
	}
	return r
}

// budgetedResult assembles a budgeted exact policy result from the
// weighted solver, keeping its covered and uncovered partition.
func budgetedResult(req ObjectiveRequest, objective, explanation string, res graph.WeightedAcquisitionResult, unit string, value float64) PolicyResult {
	r := baseResult(req, objective, explanation, SolutionExact, res.Set, unit, value, req.Budget)
	r.CoveredTargets = res.CoveredTargets
	r.UncoveredTargets = res.UncoveredTargets
	r.TotalLearningTime = res.TotalCost
	return r
}

// learningTimeAssumptions states where the stated times came from
// and which formulas defaulted to unit time.
func learningTimeAssumptions(req ObjectiveRequest) []string {
	out := []string{fmt.Sprintf(
		"stated learning times are %s planning numbers (%s); they are taken as given and are not a measure of true learning difficulty",
		req.LearningTime.Source, strings.TrimSpace(req.LearningTime.Note))}
	return out
}

// fillCoverage partitions targets for policies whose solver does
// not report coverage itself.
func fillCoverage(g *graph.Graph, req ObjectiveRequest, r *PolicyResult) {
	known := map[string]bool{}
	for _, p := range req.Prior {
		known[p] = true
	}
	for _, id := range r.Set {
		known[id] = true
	}
	closed := g.Closure(known)
	r.CoveredTargets = []string{}
	r.UncoveredTargets = []string{}
	for _, t := range dedupeKeepOrder(req.Targets) {
		if closed[t] {
			r.CoveredTargets = append(r.CoveredTargets, t)
		} else {
			r.UncoveredTargets = append(r.UncoveredTargets, t)
		}
	}
}
