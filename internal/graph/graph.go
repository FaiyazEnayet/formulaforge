// Package graph implements dependency-graph algorithms over a formula
// sheet. The graph is a DAG: an edge A -> B means "B derives from A"
// (learn A first). Algorithms: cycle detection, topological study order
// grouped into waves, transitive dependents (leverage), longest-chain
// depth, derivation closure under conjunctive semantics, derivation
// witnesses for the closure, and exact minimum-memorize sets.
//
// Algorithm contract (full text: docs/algorithm-contract.md, pinned
// by TestStage3Formulaforge7):
//
//   - Two structures are kept distinct: Prereqs/Children are the
//     UNION of all derivation paths and drive ordering, cycle
//     detection, levels and leverage; derivability (Closure,
//     MinMemorizeSet, MinMemorizeFor) is computed on the paths
//     themselves under AND-within-a-path, OR-across-paths semantics.
//     Union membership is not a derivability claim.
//   - A third structure, Conceptual/ConceptualChildren, holds the
//     pedagogical links (conceptual_prerequisites): ideas worth
//     learning first. Conceptual links are navigable
//     (ConceptualAncestors, ConceptualDescendants) but never enter
//     Paths, Prereqs, or Children, so they can never grant
//     derivability.
//   - Required holds the mandatory ancestors: a formula is required
//     for another when it appears in every derivation tree of that
//     formula. Order questions (MustPrecede) are asked only about
//     required pairs; a structural ancestor that only appears in
//     one alternative path is never presented as mandatory.
//   - Only certified derivation rules enter the graph: Paths holds
//     the certified paths (see models.Formula.CertifiedPaths). A path
//     whose rule status is "unreviewed" is not a proof claim, so its
//     formula behaves as a root for derivability and optimization
//     until the rule is reviewed. Sheets written before typed
//     relationships have no rules and keep their existing semantics.
//   - Cycles are union-graph cycles, and every ordering failure
//     returns a *CycleError naming the cycle formulas in order. A cycle that runs only through
//     a non-chosen alternative path is still rejected by TopoOrder,
//     Levels, Waves, Depth and Stats, even when Closure can derive
//     the whole sheet; sheet authors must keep the union acyclic.
//   - MinMemorizeFor is exact (branch and bound, no internal step
//     cap; worst case exponential in unresolved targets and path
//     choices). MinMemorizeForBounded adds context cancellation and
//     node/time budgets to the same search, returning a feasible
//     incumbent with lower and upper bounds when the budget runs out;
//     it never reports a stopped search as exact. CoverageCurve is
//     the budgeted alternative and is a greedy heuristic with no
//     optimality guarantee.
//   - Every output is deterministic for a fixed sheet. TopoOrder's
//     tie-breaking is a sorted initial ready queue, then readiness
//     (FIFO) order; it is not the lexicographically smallest
//     topological order. Rankings break ties by id ascending.
//   - A derivation witness (witness.go, FF-10) explains a target
//     plan as ordered rule firings with provenance and distinct
//     known, memorized, derived, and assumed statuses; the
//     independent replayer verifies every step against the graph
//     and the sheet. A witness proves coverage only, never
//     optimality; optimality is claimed only by a search that ran
//     to completion. The uncertainty flag marks plans whose
//     derivation cone touches an unreviewed edge, and no
//     probability is ever claimed without calibration.
package graph

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/bits"
	"sort"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Graph is the dependency DAG of a sheet.
type Graph struct {
	Sheet              *models.Sheet
	Nodes              []string
	Prereqs            map[string][]string   // node -> direct prerequisites (union over certified paths)
	Children           map[string][]string   // node -> direct dependents
	Paths              map[string][][]string // node -> certified derivation paths; empty means root
	Conceptual         map[string][]string   // node -> conceptual prerequisites (sorted, never derivability)
	ConceptualChildren map[string][]string   // node -> formulas listing it as a conceptual prerequisite
	Required           map[string][]string   // node -> formulas in every derivation tree of the node (sorted)
	compiled           *compiledGraph        // compiled derivation paths for forward-chaining closures (FF-05)
}

// New builds the graph for a sheet. Only certified derivation paths
// enter Paths, Prereqs, and Children; conceptual prerequisites are
// kept in Conceptual and ConceptualChildren.
func New(sheet *models.Sheet) *Graph {
	return newGraph(sheet, true)
}

// newGraph builds the graph for a sheet. With certifiedOnly set, only
// certified derivation paths enter Paths, Prereqs, and Children; with
// it clear, every path is treated as certified, which reproduces the
// graph the engine built before typed relationships. The migration
// report uses the two builds to enumerate exactly what the typing
// changed. Conceptual links are identical in both builds.
func newGraph(sheet *models.Sheet, certifiedOnly bool) *Graph {
	// A nil sheet builds as an empty graph instead of panicking on
	// the nil dereference: every query on it then has a defined
	// empty answer (no nodes, no edges, empty memorize set).
	if sheet == nil {
		sheet = &models.Sheet{}
	}
	g := &Graph{
		Sheet:              sheet,
		Prereqs:            map[string][]string{},
		Children:           map[string][]string{},
		Paths:              map[string][][]string{},
		Conceptual:         map[string][]string{},
		ConceptualChildren: map[string][]string{},
		Required:           map[string][]string{},
	}
	for _, f := range sheet.Formulas {
		g.Nodes = append(g.Nodes, f.ID)
		var rawPaths [][]string
		if certifiedOnly {
			rawPaths = f.CertifiedPaths()
		} else {
			rawPaths = f.AllPaths()
		}
		var paths [][]string
		for _, p := range rawPaths {
			d := append([]string{}, p...)
			sort.Strings(d)
			paths = append(paths, d)
		}
		sort.Slice(paths, func(i, j int) bool {
			if len(paths[i]) != len(paths[j]) {
				return len(paths[i]) < len(paths[j])
			}
			for k := range paths[i] {
				if paths[i][k] != paths[j][k] {
					return paths[i][k] < paths[j][k]
				}
			}
			return false
		})
		g.Paths[f.ID] = paths
		// Prereqs is the union over paths: anything that might have to
		// be learned first. Topo order and cycle checks use this.
		union := map[string]bool{}
		for _, p := range paths {
			for _, m := range p {
				union[m] = true
			}
		}
		deps := make([]string, 0, len(union))
		for m := range union {
			deps = append(deps, m)
		}
		sort.Strings(deps)
		g.Prereqs[f.ID] = deps
		if _, ok := g.Children[f.ID]; !ok {
			g.Children[f.ID] = []string{}
		}
		// Conceptual links are pedagogical only: sorted and
		// deduplicated, kept out of Paths, Prereqs, and Children.
		seen := map[string]bool{}
		var conceptual []string
		for _, c := range f.ConceptualPrerequisites {
			if !seen[c] {
				seen[c] = true
				conceptual = append(conceptual, c)
			}
		}
		sort.Strings(conceptual)
		g.Conceptual[f.ID] = conceptual
		if _, ok := g.ConceptualChildren[f.ID]; !ok {
			g.ConceptualChildren[f.ID] = []string{}
		}
	}
	for _, n := range g.Nodes {
		for _, p := range g.Prereqs[n] {
			g.Children[p] = append(g.Children[p], n)
		}
		for _, c := range g.Conceptual[n] {
			g.ConceptualChildren[c] = append(g.ConceptualChildren[c], n)
		}
	}
	for n := range g.Children {
		sort.Strings(g.Children[n])
	}
	for n := range g.ConceptualChildren {
		sort.Strings(g.ConceptualChildren[n])
	}
	// Required ancestors: the formulas that appear in every
	// derivation tree of a node (see computeRequired). They are the
	// only pairs an order question may call mandatory.
	g.Required = g.computeRequired()
	// Compile the derivation paths once for forward-chaining
	// closures (FF-05); Closure and the branch search share it.
	g.compiled = compileGraph(g)
	return g
}

// computeRequired returns, for every node, the sorted list of
// formulas that appear in every derivation tree of that node.
//
// A derivation tree of a formula picks one of its certified paths,
// then a derivation tree for each member of that path. A formula a
// is required for b when every such tree contains a. For one fixed
// path, a appears in every tree exactly when some member m of the
// path is a itself or has a required for m, so the per-path set is
// the union over members of ({m} plus the member's required set),
// and the required set of b is the intersection of those per-path
// sets. Roots require nothing. Members precede their formula in
// topological order, so one pass in that order computes every set.
// On a cyclic union graph the topological order fails and every
// required set is empty: no order claim is made about a cyclic
// sheet.
//
// This is strictly narrower than structural ancestry: a formula
// that only appears in one alternative path is not required, and
// neither is an ancestor reachable only through such a path. On a
// sheet with no alternative paths, every structural ancestor is
// required and Required agrees with Ancestors.
func (g *Graph) computeRequired() map[string][]string {
	out := make(map[string][]string, len(g.Nodes))
	order, err := g.TopoOrder()
	if err != nil {
		for _, n := range g.Nodes {
			out[n] = []string{}
		}
		return out
	}
	req := make(map[string]map[string]bool, len(g.Nodes))
	for _, n := range order {
		paths := g.Paths[n]
		if len(paths) == 0 {
			req[n] = map[string]bool{}
			out[n] = []string{}
			continue
		}
		var acc map[string]bool
		for i, p := range paths {
			u := map[string]bool{}
			for _, m := range p {
				u[m] = true
				for r := range req[m] {
					u[r] = true
				}
			}
			if i == 0 {
				acc = u
			} else {
				for k := range acc {
					if !u[k] {
						delete(acc, k)
					}
				}
			}
		}
		req[n] = acc
		list := make([]string, 0, len(acc))
		for k := range acc {
			list = append(list, k)
		}
		sort.Strings(list)
		out[n] = list
	}
	return out
}

// RequiredAncestors returns the formulas that must be learned
// before id: those appearing in every derivation tree of id. The
// returned list is a sorted copy.
func (g *Graph) RequiredAncestors(id string) []string {
	return append([]string{}, g.Required[id]...)
}

// MustPrecede reports whether a must be learned before b: a appears
// in every derivation tree of b. A structural ancestor that only
// appears in one alternative path does not satisfy this.
func (g *Graph) MustPrecede(a, b string) bool {
	for _, r := range g.Required[b] {
		if r == a {
			return true
		}
	}
	return false
}

// ConceptualPrereqs returns the conceptual prerequisites of a node:
// ideas worth learning first, never a derivability claim. The
// returned list is a copy.
func (g *Graph) ConceptualPrereqs(node string) []string {
	return append([]string{}, g.Conceptual[node]...)
}

// ConceptualAncestors returns every formula node transitively linked
// as a conceptual prerequisite of node. Conceptual links only; a
// derivation prerequisite reached through a conceptually linked node
// is not included.
func (g *Graph) ConceptualAncestors(node string) map[string]bool {
	seen := map[string]bool{}
	stack := []string{node}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, p := range g.Conceptual[u] {
			if p != node && !seen[p] {
				seen[p] = true
				stack = append(stack, p)
			}
		}
	}
	return seen
}

// ConceptualDescendants returns every formula that transitively lists
// node as a conceptual prerequisite.
func (g *Graph) ConceptualDescendants(node string) map[string]bool {
	seen := map[string]bool{}
	stack := []string{node}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, v := range g.ConceptualChildren[u] {
			if v != node && !seen[v] {
				seen[v] = true
				stack = append(stack, v)
			}
		}
	}
	return seen
}

// CycleError is a dependency cycle in the union graph. Cycle names
// the formulas in order and starts and ends with the same formula:
// a -> b means a is a prerequisite for b, so following the arrows
// walks around the loop and back to the start. Every ordering
// failure in this package returns a *CycleError, so a caller can
// show the exact loop to break instead of a bare "cycle detected".
type CycleError struct {
	Cycle []string
}

func (e *CycleError) Error() string {
	return fmt.Sprintf("dependency cycle: %s (each formula is a prerequisite for the next)", joinCycle(e.Cycle))
}

func joinCycle(cycle []string) string {
	out := ""
	for i, id := range cycle {
		if i > 0 {
			out += " -> "
		}
		out += id
	}
	return out
}

// FindCycle returns node ids forming a cycle, in order, starting
// and ending with the same node, or nil if the graph is acyclic.
// Nodes are visited in sheet order and children in sorted id order,
// so the reported cycle is deterministic for a fixed sheet. The
// walk is iterative: a sheet whose longest chain exceeds the
// goroutine stack still gets an answer instead of a crash.
func (g *Graph) FindCycle() []string {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	type frame struct {
		id   string
		next int
	}
	for _, start := range g.Nodes {
		if color[start] != white {
			continue
		}
		var stack []frame
		var path []string
		color[start] = gray
		stack = append(stack, frame{id: start})
		path = append(path, start)
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next >= len(g.Children[top.id]) {
				color[top.id] = black
				stack = stack[:len(stack)-1]
				path = path[:len(path)-1]
				continue
			}
			v := g.Children[top.id][top.next]
			top.next++
			switch color[v] {
			case gray:
				idx := 0
				for i, n := range path {
					if n == v {
						idx = i
						break
					}
				}
				return append(append([]string{}, path[idx:]...), v)
			case white:
				color[v] = gray
				stack = append(stack, frame{id: v})
				path = append(path, v)
			}
		}
	}
	return nil
}

// AssertAcyclic returns a *CycleError naming the cycle in order if
// the graph contains one, and nil otherwise.
func (g *Graph) AssertAcyclic() error {
	if c := g.FindCycle(); c != nil {
		return &CycleError{Cycle: c}
	}
	return nil
}

// TopoOrder returns a topological ordering via Kahn's algorithm.
// Deterministic: ties broken by node id, matching the reference build.
func (g *Graph) TopoOrder() ([]string, error) {
	indeg := map[string]int{}
	for _, n := range g.Nodes {
		indeg[n] = len(g.Prereqs[n])
	}
	var queue []string
	for _, n := range g.Nodes {
		if indeg[n] == 0 {
			queue = append(queue, n)
		}
	}
	sort.Strings(queue)
	var order []string
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		order = append(order, u)
		for _, v := range g.Children[u] { // children pre-sorted
			indeg[v]--
			if indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if len(order) != len(g.Nodes) {
		// Name the loop, not just its existence: the sheet author
		// needs the exact formulas in order to break the cycle.
		if c := g.FindCycle(); c != nil {
			return nil, &CycleError{Cycle: c}
		}
		return nil, fmt.Errorf("dependency cycle detected")
	}
	return order, nil
}

// Levels returns the longest-path layering: level 0 = roots.
func (g *Graph) Levels() (map[string]int, error) {
	order, err := g.TopoOrder()
	if err != nil {
		return nil, err
	}
	level := map[string]int{}
	for _, n := range order {
		if len(g.Prereqs[n]) == 0 {
			level[n] = 0
		} else {
			mx := 0
			for _, p := range g.Prereqs[n] {
				if level[p]+1 > mx {
					mx = level[p] + 1
				}
			}
			level[n] = mx
		}
	}
	return level, nil
}

// Waves groups nodes by level; each wave is in topological order.
func (g *Graph) Waves() ([][]string, error) {
	level, err := g.Levels()
	if err != nil {
		return nil, err
	}
	order, err := g.TopoOrder()
	if err != nil {
		return nil, err
	}
	pos := map[string]int{}
	for i, n := range order {
		pos[n] = i
	}
	maxLevel := 0
	for _, l := range level {
		if l > maxLevel {
			maxLevel = l
		}
	}
	waves := make([][]string, maxLevel+1)
	for _, n := range g.Nodes {
		waves[level[n]] = append(waves[level[n]], n)
	}
	for i := range waves {
		sort.Slice(waves[i], func(a, b int) bool { return pos[waves[i][a]] < pos[waves[i][b]] })
	}
	return waves, nil
}

// Depth is the longest dependency chain length.
func (g *Graph) Depth() (int, error) {
	level, err := g.Levels()
	if err != nil {
		return 0, err
	}
	mx := 0
	for _, l := range level {
		if l > mx {
			mx = l
		}
	}
	return mx, nil
}

// Descendants returns every formula transitively derived from node.
func (g *Graph) Descendants(node string) map[string]bool {
	seen := map[string]bool{}
	stack := []string{node}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, v := range g.Children[u] {
			if v != node && !seen[v] {
				seen[v] = true
				stack = append(stack, v)
			}
		}
	}
	return seen
}

// Ancestors returns every formula node transitively builds on.
func (g *Graph) Ancestors(node string) map[string]bool {
	seen := map[string]bool{}
	stack := []string{node}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, p := range g.Prereqs[u] {
			if p != node && !seen[p] {
				seen[p] = true
				stack = append(stack, p)
			}
		}
	}
	return seen
}

// Leverage is the number of formulas that list the node as a (transitive)
// prerequisite: a structural count of dependents, not a derivability claim.
func (g *Graph) Leverage(node string) int {
	return len(g.Descendants(node))
}

// LeverageEntry pairs a node with its leverage.
type LeverageEntry struct {
	ID       string
	Leverage int
}

// LeverageRanking sorts nodes by leverage desc, ties by id (deterministic).
func (g *Graph) LeverageRanking() []LeverageEntry {
	out := make([]LeverageEntry, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, LeverageEntry{ID: n, Leverage: g.Leverage(n)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Leverage != out[j].Leverage {
			return out[i].Leverage > out[j].Leverage
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// FoundationRanking sorts nodes by ancestor count desc (deepest formulas).
func (g *Graph) FoundationRanking() []LeverageEntry {
	out := make([]LeverageEntry, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, LeverageEntry{ID: n, Leverage: len(g.Ancestors(n))})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Leverage != out[j].Leverage {
			return out[i].Leverage > out[j].Leverage
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Derivation semantics: public contract.
//
// A formula is known when it is memorized, already known (prior
// knowledge), or derivable: every member of at least one of its
// certified derivation paths is known. Deriving C from A and B needs
// both A and B; knowing A alone is not enough. A formula with no
// certified derivation paths is a root: it can only be memorized or
// already known. Conceptual prerequisites never make a formula known:
// they are pedagogical links, not derivation paths, and an
// unreviewed derivation path is not a proof claim, so it does not
// count here either.
//
// Prior and known ids: MinMemorizeSet and MinMemorizeFor take prior
// knowledge as a list of formula ids. MinMemorizeFor rejects unknown
// prior ids with an error, exactly as it rejects unknown target ids.
// MinMemorizeSet has no error return, so unknown prior ids are silently
// ignored instead: they can contribute nothing to the closure. This is
// the documented, stable behavior, not an accident.
//
// Bool maps: Closure takes the known set as a map. A formula counts as
// known if and only if it maps to true. Ids mapped to false and ids
// absent from the map are both not known; unknown ids in the map are
// ignored. Presence alone does not count; only an explicit true does.
//
// Closure(known) is the fixed point of that rule: the starting set plus
// everything derivable from it. MinMemorizeSet(prior) is the exact
// smallest set covering the whole sheet: every unknown root must be
// memorized, and the unknown roots derive everything else, so the answer
// is exact rather than an approximation. MinMemorizeFor(targets, prior)
// is the exact smallest set covering a target list (exam topics), found
// with branch and bound.

// Closure returns the starting set plus everything derivable from it.
// Only ids mapped to true count as known; false or unknown ids are
// ignored, and the returned set contains graph nodes only.
//
// It runs on the compiled derivation paths (see compiled.go):
// forward chaining over reverse incidence lists, one pass over the
// paths that are actually affected, instead of rescanning every
// node and every path until a fixpoint is reached. The result is
// the same fixed point as the rescanning closure.
func (g *Graph) Closure(known map[string]bool) map[string]bool {
	seed := make([]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		if known[n] {
			seed[i] = true
		}
	}
	done := g.compiledForm().closure(seed)
	out := make(map[string]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		if done[i] {
			out[n] = true
		}
	}
	return out
}

// ClosureCounted is Closure with a firing count (FF-14): firings is
// the number of derivation paths that fired during the run. The
// returned set is identical to Closure; the count is the
// "expansions" measure for closure benchmark cells.
func (g *Graph) ClosureCounted(known map[string]bool) (map[string]bool, int) {
	seed := make([]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		if known[n] {
			seed[i] = true
		}
	}
	done, firings := g.compiledForm().closureCounted(seed)
	out := make(map[string]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		if done[i] {
			out[n] = true
		}
	}
	return out, firings
}

// Witnesses returns a derivation witness DAG: for every formula in
// Closure(known) that is not already in the known set, one satisfied
// prerequisite set (a whole derivation path). Roots and already known
// formulas get no entry: they need no derivation. The chosen path is
// the first satisfied path in the deterministic path order (shortest,
// then lexicographic), so the result is deterministic for a fixed
// sheet. A witness DAG explains which derivation justified each
// result; a reachable set alone cannot.
func (g *Graph) Witnesses(known map[string]bool) map[string][]string {
	closed := g.Closure(known)
	out := make(map[string][]string)
	for _, n := range g.Nodes {
		if !closed[n] || known[n] {
			continue
		}
		for _, path := range g.Paths[n] {
			ok := true
			for _, p := range path {
				if !closed[p] {
					ok = false
					break
				}
			}
			if ok {
				out[n] = append([]string{}, path...)
				break
			}
		}
	}
	return out
}

// CheckWitnesses validates a derivation witness DAG against the known
// set. It rejects a witness for a formula that is not derivable from
// the known set, a witness for an already known formula, a witness
// that is not exactly one whole derivation path (so a missing AND
// prerequisite or an extra member is rejected), a witness citing a
// prerequisite outside the closure, a missing witness for any derived
// formula, and a cyclic witness DAG. A nil witness map is valid only
// when nothing is derived.
func (g *Graph) CheckWitnesses(known map[string]bool, witnesses map[string][]string) error {
	closed := g.Closure(known)
	// Iterate over the witness ids in sorted order, not map order:
	// ranging over the map would make which bad entry is reported
	// first depend on Go's random map iteration, so the same bad
	// witness could produce a different error on every call.
	witnessIDs := make([]string, 0, len(witnesses))
	for id := range witnesses {
		witnessIDs = append(witnessIDs, id)
	}
	sort.Strings(witnessIDs)
	for _, id := range witnessIDs {
		prereqs := witnesses[id]
		if !closed[id] {
			return fmt.Errorf("witness for formula %s which is not derivable from the known set", id)
		}
		if known[id] {
			return fmt.Errorf("witness for already known formula %s", id)
		}
		if len(g.Paths[id]) == 0 {
			return fmt.Errorf("root formula %s cannot have a derivation witness", id)
		}
		if !matchesWholePath(prereqs, g.Paths[id]) {
			return fmt.Errorf("witness for %s is not a whole derivation path: %v", id, prereqs)
		}
		for _, p := range prereqs {
			if !closed[p] {
				return fmt.Errorf("witness for %s cites prerequisite %s which is not known", id, p)
			}
		}
	}
	for _, n := range g.Nodes {
		if closed[n] && !known[n] {
			if _, ok := witnesses[n]; !ok {
				return fmt.Errorf("missing witness for derived formula %s", n)
			}
		}
	}
	// Acyclicity: witness edges run from a derived formula to its
	// witnessed prerequisites; a cycle means no derivation in it is
	// grounded in the known set.
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	var visit func(u string) error
	visit = func(u string) error {
		color[u] = gray
		for _, p := range witnesses[u] {
			if _, ok := witnesses[p]; !ok {
				continue
			}
			if color[p] == gray {
				return fmt.Errorf("witness cycle: %s depends on %s", u, p)
			}
			if color[p] == white {
				if err := visit(p); err != nil {
					return err
				}
			}
		}
		color[u] = black
		return nil
	}
	for _, id := range witnessIDs {
		if color[id] == white {
			if err := visit(id); err != nil {
				return err
			}
		}
	}
	return nil
}

// matchesWholePath reports whether prereqs is exactly one of the
// derivation paths: same members, no more and no fewer. Order does not
// matter; paths are stored sorted.
func matchesWholePath(prereqs []string, paths [][]string) bool {
	for _, path := range paths {
		if len(path) != len(prereqs) {
			continue
		}
		set := make(map[string]bool, len(prereqs))
		for _, p := range prereqs {
			set[p] = true
		}
		ok := true
		for _, p := range path {
			if !set[p] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// MinMemorizeSet returns the exact smallest set of formulas to memorize
// so that the whole sheet is derivable, given prior knowledge.
// Unknown prior ids are ignored (they cannot contribute to the
// closure); see the derivation semantics contract above.
func (g *Graph) MinMemorizeSet(prior []string) []string {
	known := g.Closure(toSet(prior))
	var out []string
	for _, n := range g.Nodes {
		if len(g.Paths[n]) == 0 && !known[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// greedyFeasibleSet builds a feasible memorize set greedily: while
// some target is underived, memorize the unknown formula in the
// targets' dependency cone whose memorization newly derives the
// most cone formulas, ties by id. It always terminates because
// memorizing every unknown root derives everything, and the set it
// returns is feasible by construction. It is only ever used as an
// incumbent seed: the search still proves optimality on its own,
// so a greedy choice can cost nodes but never correctness.
func (g *Graph) greedyFeasibleSet(targets []string, prior []string) []string {
	known := g.Closure(toSet(prior))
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
	mem := []string{}
	inMem := map[string]bool{}
	derived := g.Closure(unionIDSet(prior, mem))
	for {
		done := true
		for _, t := range targets {
			if !derived[t] {
				done = false
				break
			}
		}
		if done {
			return mem
		}
		best := ""
		bestGain := -1
		for c := range cone {
			if known[c] || inMem[c] {
				continue
			}
			trial := append(append([]string{}, mem...), c)
			closed := g.Closure(unionIDSet(prior, trial))
			gain := 0
			for id := range cone {
				if closed[id] && !derived[id] {
					gain++
				}
			}
			if gain > bestGain || (gain == bestGain && (best == "" || c < best)) {
				best, bestGain = c, gain
			}
		}
		if best == "" {
			// No cone candidate can gain anything: fall back to
			// memorizing every unknown root, which always derives
			// everything.
			return g.MinMemorizeSet(prior)
		}
		mem = append(mem, best)
		inMem[best] = true
		derived = g.Closure(unionIDSet(prior, mem))
	}
}

// unionIDSet returns the set union of two id lists.
func unionIDSet(a, b []string) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for _, id := range a {
		out[id] = true
	}
	for _, id := range b {
		out[id] = true
	}
	return out
}

// MinMemorizeFor returns the exact smallest set of formulas to memorize
// so that every target is derivable, given prior knowledge. Each target
// is either memorized directly or derived through one of its derivation
// paths; branch and bound tries both, pruning against the best solution
// found so far. Exact, exponential in the worst case, fast on real
// sheets. Unknown target ids are an error, as are unknown prior ids.
//
// It runs the bounded search (MinMemorizeForBounded) with no budget;
// callers that need a node or time cap, or cancellation, use that
// variant directly.
func (g *Graph) MinMemorizeFor(targets []string, prior []string) ([]string, error) {
	res, err := g.MinMemorizeForBounded(context.Background(), targets, prior, SearchBudget{})
	if err != nil {
		return nil, err
	}
	if !res.Exact {
		return nil, fmt.Errorf("unbounded search ended without an exact result")
	}
	return res.Set, nil
}

// SearchOrder selects how the bounded search picks the next residual
// formula to branch on. OrderTopological is the long-standing
// behavior and the default; the other orders are opt-in comparisons
// (FF-07 part 1) and change only the expansion order, never what
// the search proves.
type SearchOrder int

const (
	// OrderTopological branches on the topologically earliest
	// residual, ties by id.
	OrderTopological SearchOrder = iota
	// OrderSharedGain branches first on the residual whose
	// derivation unlocks the most other residual subgoals.
	OrderSharedGain
	// OrderScarcity branches first on the residual with the
	// fewest derivation paths (most constrained first).
	OrderScarcity
)

// SearchBudget caps a bounded exact search. A zero MaxNodes means no
// node cap and a zero MaxDuration means no time cap; negative values
// are treated the same as zero.
//
// Order, GreedySeed, and PackingBound are opt-in search heuristics
// (FF-07 part 1): a zero SearchBudget runs exactly the long-standing
// search, so the pinned budget behavior is unchanged.
type SearchBudget struct {
	MaxNodes    int
	MaxDuration time.Duration
	// Order selects the residual ordering heuristic. The zero value
	// is OrderTopological, the long-standing behavior.
	Order SearchOrder
	// GreedySeed seeds the incumbent with a greedy feasible set
	// when true; when false the incumbent starts as every unknown
	// root, as before.
	GreedySeed bool
	// PackingBound prunes with the admissible packing lower bound
	// when true; when false only the incumbent bound and the memo
	// prune, as before.
	PackingBound bool
}

// ProofStatus is the proof status of a bounded search result: what
// the search actually proved about its returned set. It is the
// authoritative claim; a valid feasibility witness proves coverage
// only, never optimality, so only a completed search reports
// ProofOptimal.
type ProofStatus string

const (
	// ProofOptimal means the search ran to completion: the set is
	// an optimum and LowerBound == UpperBound == len(Set).
	ProofOptimal ProofStatus = "OPTIMAL"
	// ProofFeasibleUnproven means the search stopped before
	// completion (for example the context was canceled) while
	// holding a feasible incumbent: the set derives every target,
	// but nothing is proven about its size.
	ProofFeasibleUnproven ProofStatus = "FEASIBLE_UNPROVEN"
	// ProofBudgetExhausted means a node or time budget stopped the
	// search while holding a feasible incumbent: the set derives
	// every target, the bounds bracket the optimum, but the set is
	// not proven smallest.
	ProofBudgetExhausted ProofStatus = "BUDGET_EXHAUSTED"
)

// FeasibilityWitness is the validated evidence that a memorize set
// covers its targets: the set, the prior knowledge it builds on,
// and the derivation step chosen for every formula the set derives
// (one whole derivation path each, as in Witnesses). Replaying it
// with CheckFeasibilityWitness derives every target. It proves
// feasibility only: it says nothing about whether a smaller set
// would also cover the targets.
type FeasibilityWitness struct {
	Set         []string
	Prior       []string
	Targets     []string
	Derivations map[string][]string
}

// FeasibilityWitness builds the feasibility witness for set: the
// derivation step for every formula that prior knowledge plus set
// derives. It is an error when the set does not derive every
// target, and when any id in targets, prior, or set is unknown.
func (g *Graph) FeasibilityWitness(targets, prior, set []string) (FeasibilityWitness, error) {
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for _, t := range targets {
		if !ids[t] {
			return FeasibilityWitness{}, fmt.Errorf("unknown formula id: %s", t)
		}
	}
	for _, p := range prior {
		if !ids[p] {
			return FeasibilityWitness{}, fmt.Errorf("unknown prior id: %s", p)
		}
	}
	for _, m := range set {
		if !ids[m] {
			return FeasibilityWitness{}, fmt.Errorf("unknown formula id: %s", m)
		}
	}
	known := toSet(prior)
	for _, m := range set {
		known[m] = true
	}
	closed := g.Closure(known)
	for _, t := range targets {
		if !closed[t] {
			return FeasibilityWitness{}, fmt.Errorf("memorize set %v does not derive target %s", set, t)
		}
	}
	return FeasibilityWitness{
		Set:         append([]string{}, set...),
		Prior:       append([]string{}, prior...),
		Targets:     append([]string{}, targets...),
		Derivations: g.Witnesses(known),
	}, nil
}

// CheckFeasibilityWitness replays a feasibility witness: every
// derivation step must be one whole derivation path whose
// prerequisites are themselves known or witnessed, every formula
// the set derives must carry a step, and the replay must derive
// every listed target. Any witness that fails a check is rejected;
// a witness that passes proves the set covers the targets, and
// nothing more.
func (g *Graph) CheckFeasibilityWitness(w FeasibilityWitness) error {
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for _, t := range w.Targets {
		if !ids[t] {
			return fmt.Errorf("witness lists unknown target id: %s", t)
		}
	}
	for _, p := range w.Prior {
		if !ids[p] {
			return fmt.Errorf("witness lists unknown prior id: %s", p)
		}
	}
	for _, m := range w.Set {
		if !ids[m] {
			return fmt.Errorf("witness lists unknown formula id: %s", m)
		}
	}
	known := toSet(w.Prior)
	for _, m := range w.Set {
		known[m] = true
	}
	if err := g.CheckWitnesses(known, w.Derivations); err != nil {
		return err
	}
	closed := g.Closure(known)
	for _, t := range w.Targets {
		if !closed[t] {
			return fmt.Errorf("witness replay does not derive target %s", t)
		}
	}
	return nil
}

// BoundedSearchResult is the outcome of MinMemorizeForBounded.
//
// Set is always a feasible memorize set: Closure(prior + Set) derives
// every target. When Exact is true the search ran to completion and
// Set is an optimum, so LowerBound == UpperBound == len(Set). When the
// search stopped early, Set is the best incumbent found so far,
// Exact is false, and LowerBound <= optimum <= UpperBound with
// Gap() = UpperBound - LowerBound. A stopped search is never reported
// exact: check Exact (or Proof) rather than the gap.
//
// Proof is the proof status: ProofOptimal when the search ran to
// completion, ProofBudgetExhausted when a node or time budget stopped
// it, and ProofFeasibleUnproven when it stopped any other way (for
// example the context was canceled). Witness is the validated
// feasibility witness for Set: replaying it derives every target.
// The witness proves coverage only; it is not an optimality
// certificate.
//
// NodesExpanded counts search nodes expanded and NodesPruned counts
// nodes cut by the incumbent bound or by the memo, tracked
// separately; NodesPrunedDominance counts nodes cut by dominance
// pruning (FF-07 part 2), also included in NodesPruned, and
// ComponentsSolved counts residual components solved exactly by
// component decomposition (FF-07 part 2). NodesVisited equals
// NodesExpanded. Elapsed is the wall time the search took.
type BoundedSearchResult struct {
	Set                  []string
	Exact                bool
	Proof                ProofStatus
	Witness              FeasibilityWitness
	LowerBound           int
	UpperBound           int
	NodesVisited         int
	NodesExpanded        int
	NodesPruned          int
	NodesPrunedDominance int
	ComponentsSolved     int
	Elapsed              time.Duration
	BudgetExhausted      bool
	Canceled             bool
}

// Gap returns UpperBound - LowerBound, the width of the honest
// interval holding the optimum.
func (r BoundedSearchResult) Gap() int {
	return r.UpperBound - r.LowerBound
}

// Status reports the proof status of the result as a lowercase
// string: "optimal" when the search ran to completion,
// "budget-exhausted" when a node or time budget stopped it, and
// "canceled" when the context was canceled. Proof carries the same
// claim as the ProofStatus enum; a canceled search reports
// ProofFeasibleUnproven there, since its incumbent is feasible but
// unproven.
func (r BoundedSearchResult) Status() string {
	if r.Exact {
		return "optimal"
	}
	if r.Canceled {
		return "canceled"
	}
	return "budget-exhausted"
}

// MinMemorizeForBounded is the bounded form of MinMemorizeFor: the
// same exact branch-and-bound search, with context cancellation and
// node and time budgets. Closures inside the search run on memoized
// bitsets instead of fresh maps, and residuals are picked in
// deterministic topological order (lowest rank, ties by id) unless
// SearchBudget.Order selects another heuristic. SearchBudget
// GreedySeed and PackingBound switch on the greedy incumbent seed
// and the admissible packing lower bound; with a zero SearchBudget
// the search is exactly the long-standing one.
//
// The search runs the FF-07 part 2 techniques: closed-state
// dominance pruning, a compact hash-keyed memo, and component
// decomposition of independent residual needs. Each one preserves
// the optimum, and for unbounded runs the exact set returned, so
// they are on by default; tests run each technique alone and in
// combination through minMemorizeForBoundedWithOpts.
//
// On budget exhaustion it returns the best incumbent found so far
// with an honest lower and upper bound, Exact false,
// BudgetExhausted true, and Proof ProofBudgetExhausted. On context
// cancellation it returns the incumbent found so far, Canceled
// true, Proof ProofFeasibleUnproven, and the context error. The
// incumbent is always feasible, and the bounds always bracket the
// optimum. Every result carries the proof-status enum (Proof), a
// validated feasibility witness (Witness) whose replay derives the
// targets, and the search counters: nodes expanded, nodes pruned by
// the incumbent bound, the memo, or dominance pruning, components
// solved by decomposition, and elapsed time. The witness proves
// coverage only, never optimality: exactness is claimed only when
// the search ran to completion. With no budget the search runs to
// completion and the result is exact, identical to
// MinMemorizeFor.
func (g *Graph) MinMemorizeForBounded(ctx context.Context, targets []string, prior []string, budget SearchBudget) (BoundedSearchResult, error) {
	return g.minMemorizeForBoundedWithOpts(ctx, targets, prior, budget, defaultSearchOpts())
}

// minMemorizeForBoundedWithOpts is MinMemorizeForBounded with the
// FF-07 part 2 techniques selected explicitly. Production callers
// use MinMemorizeForBounded (all techniques on); tests use this
// hook to run each technique alone and in combination.
func (g *Graph) minMemorizeForBoundedWithOpts(ctx context.Context, targets []string, prior []string, budget SearchBudget, opts searchOpts) (BoundedSearchResult, error) {
	if budget.MaxNodes < 0 {
		return BoundedSearchResult{}, fmt.Errorf("search budget MaxNodes must not be negative: %d (0 means no cap)", budget.MaxNodes)
	}
	if budget.MaxDuration < 0 {
		return BoundedSearchResult{}, fmt.Errorf("search budget MaxDuration must not be negative: %s (0 means no cap)", budget.MaxDuration)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for _, t := range targets {
		if !ids[t] {
			return BoundedSearchResult{}, fmt.Errorf("unknown formula id: %s", t)
		}
	}
	for _, p := range prior {
		if !ids[p] {
			return BoundedSearchResult{}, fmt.Errorf("unknown prior id: %s", p)
		}
	}
	s := g.newBoundedSearchOpts(ctx, budget, opts)
	priorSet := toSet(prior)
	base := g.Closure(priorSet)
	need := map[string]bool{}
	for _, t := range targets {
		if !base[t] {
			need[t] = true
		}
	}
	if len(need) == 0 {
		w, err := g.FeasibilityWitness(targets, prior, []string{})
		if err != nil {
			return BoundedSearchResult{}, err
		}
		return BoundedSearchResult{
			Set:     []string{},
			Exact:   true,
			Proof:   ProofOptimal,
			Witness: w,
			Elapsed: time.Since(s.shared.start),
		}, nil
	}
	// Memorizing every unknown root always derives everything, so it is
	// a valid starting upper bound. With a greedy seed enabled, the
	// incumbent starts at the smaller of the greedy feasible set and
	// the all-roots set, so the seed is never worse than before.
	upper := g.MinMemorizeSet(prior)
	if s.shared.useGreedySeed {
		if greedy := g.greedyFeasibleSet(targets, prior); len(greedy) < len(upper) {
			upper = greedy
		}
	}
	s.best = &bbBest{set: upper, size: len(upper)}
	s.branch(s.bitsOf(sortedKeys(need)), newBitSet(len(g.Nodes)), s.bitsOf(sortedKeys(priorSet)))
	w, err := g.FeasibilityWitness(targets, prior, s.best.set)
	if err != nil {
		return BoundedSearchResult{}, err
	}
	res := BoundedSearchResult{
		Set:                  s.best.set,
		UpperBound:           s.best.size,
		NodesVisited:         s.shared.nodes,
		NodesExpanded:        s.shared.nodes,
		NodesPruned:          s.shared.pruned,
		NodesPrunedDominance: s.shared.domPruned,
		ComponentsSolved:     s.shared.componentsSolved,
		Elapsed:              time.Since(s.shared.start),
		Witness:              w,
		Canceled:             s.shared.canceled,
	}
	if s.shared.canceled {
		res.LowerBound = s.lowerBound()
		res.Proof = ProofFeasibleUnproven
		return res, ctx.Err()
	}
	if s.shared.exhausted {
		res.BudgetExhausted = true
		res.LowerBound = s.lowerBound()
		res.Proof = ProofBudgetExhausted
		return res, nil
	}
	res.Exact = true
	res.LowerBound = s.best.size
	res.Proof = ProofOptimal
	return res, nil
}

// topoRankFromPaths returns a topological rank (lower = closer to roots)
// derived from the Paths derivation graph. Nodes with no paths are roots.
func (g *Graph) topoRankFromPaths() map[string]int {
	// indeg = number of distinct prerequisites across all paths
	indeg := make(map[string]int, len(g.Nodes))
	children := make(map[string][]string)
	for _, n := range g.Nodes {
		prereqs := map[string]bool{}
		for _, path := range g.Paths[n] {
			for _, p := range path {
				prereqs[p] = true
			}
		}
		indeg[n] = len(prereqs)
		for p := range prereqs {
			children[p] = append(children[p], n)
		}
	}
	var queue []string
	for _, n := range g.Nodes {
		if indeg[n] == 0 {
			queue = append(queue, n)
		}
	}
	sort.Strings(queue)
	rank := make(map[string]int, len(g.Nodes))
	pos := 0
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		rank[u] = pos
		pos++
		for _, v := range children[u] {
			indeg[v]--
			if indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
		sort.Strings(queue)
	}
	// Any nodes not reached (cycles) get a high rank; they sort last.
	for _, n := range g.Nodes {
		if _, ok := rank[n]; !ok {
			rank[n] = pos
			pos++
		}
	}
	return rank
}

type bbBest struct {
	set  []string
	size int
}

// bitSet is a fixed-width set of node indices, used for memoized
// closures inside the bounded search.
type bitSet []uint64

func newBitSet(n int) bitSet {
	return make(bitSet, (n+63)/64)
}

func (b bitSet) clone() bitSet {
	out := make(bitSet, len(b))
	copy(out, b)
	return out
}

func (b bitSet) has(i int) bool {
	return b[i/64]&(1<<uint(i%64)) != 0
}

func (b bitSet) set(i int) {
	b[i/64] |= 1 << uint(i%64)
}

func (b bitSet) count() int {
	n := 0
	for _, w := range b {
		n += bits.OnesCount64(w)
	}
	return n
}

func (b bitSet) empty() bool {
	for _, w := range b {
		if w != 0 {
			return false
		}
	}
	return true
}

// key encodes the set as a string for memo maps.
func (b bitSet) key() string {
	buf := make([]byte, 0, len(b)*8)
	var tmp [8]byte
	for _, w := range b {
		binary.LittleEndian.PutUint64(tmp[:], w)
		buf = append(buf, tmp[:]...)
	}
	return string(buf)
}

func unionBitSets(a, b bitSet) bitSet {
	out := a.clone()
	for i, w := range b {
		out[i] |= w
	}
	return out
}

// bbSearch is one bounded branch-and-bound run: its own incumbent
// (best) over the state shared with every component sub-search it
// spawns (bbShared, in optimizer.go). The graph itself is never
// mutated; all search state lives in the shared struct.
type bbSearch struct {
	shared *bbShared
	best   *bbBest
}

// newBoundedSearch builds the search state for g, precomputing the
// node index, the topological ranks, and the transitive prerequisite
// supports; closures run on the graph's compiled paths (FF-05).
func (g *Graph) newBoundedSearch(ctx context.Context, budget SearchBudget) *bbSearch {
	return g.newBoundedSearchOpts(ctx, budget, defaultSearchOpts())
}

// newBoundedSearchOpts is newBoundedSearch with the FF-07 part 2
// techniques selected explicitly.
func (g *Graph) newBoundedSearchOpts(ctx context.Context, budget SearchBudget, opts searchOpts) *bbSearch {
	return &bbSearch{shared: newBBShared(g, ctx, budget, opts)}
}

// supportSets returns, per node index, the transitive prerequisite
// support of that node: the node itself plus every node that can
// appear on a derivation path below it. It is computed by fixpoint
// iteration, so cycles are handled: the result is the least set
// closed under "a path member's support is part of the support".
// The packing lower bound only needs the support to be a superset
// of the nodes whose memorization can possibly help derive the
// node, which this is.
func (g *Graph) supportSets(idx map[string]int) []bitSet {
	n := len(g.Nodes)
	sup := make([]bitSet, n)
	for i := range sup {
		sup[i] = newBitSet(n)
		sup[i].set(i)
	}
	changed := true
	for changed {
		changed = false
		for i, id := range g.Nodes {
			for _, path := range g.Paths[id] {
				for _, p := range path {
					pi := idx[p]
					for w, word := range sup[pi] {
						if before := sup[i][w]; before|word != before {
							sup[i][w] = before | word
							changed = true
						}
					}
				}
			}
		}
	}
	return sup
}

// bitsOf converts an id list to its index bitset.
func (s *bbSearch) bitsOf(ids []string) bitSet {
	bs := newBitSet(len(s.shared.ids))
	for _, id := range ids {
		if i, ok := s.shared.idx[id]; ok {
			bs.set(i)
		}
	}
	return bs
}

// closureBits returns the derivation closure of known as a bitset,
// memoized on the known set so repeated states share one fixpoint
// run. The returned bitset is owned by the memo and must not be
// mutated by callers. The fixpoint itself runs on the compiled
// paths (forward chaining, FF-05) instead of rescanning every node
// and path.
func (s *bbSearch) closureBits(known bitSet) bitSet {
	key := known.key()
	if c, ok := s.shared.closureMemo[key]; ok {
		s.shared.closureHits++
		return c
	}
	s.shared.closureRuns++
	out := s.shared.g.compiledForm().closureBits(known)
	s.shared.closureMemo[key] = out
	return out
}

// branch searches memorize sets covering need. mem only grows and
// need only grows, so the search terminates. It mirrors the
// unbounded search exactly: same seeding, same pruning, same
// memo rule, same child order, so an unlimited budget returns the
// same set as MinMemorizeFor. With the FF-07 opt-in heuristics
// enabled, the residual order, the incumbent seed, and the pruning
// bound change, but the contract is the same: an unbounded run
// returns an optimum, and a budgeted run returns a feasible
// incumbent with honest bounds.
//
// The node and time budgets and the context are checked at every
// node. A cut node records a lower bound for its subtree instead of
// expanding, and a node visited after the budget is spent records
// its bound and returns without expanding, so the global lower
// bound stays valid while the remaining work stays small.
//
// A node whose subtree runs to completion is closed: its state is
// recorded for dominance pruning, so a later state dominated by
// it is pruned. Nodes cut short by the incumbent bound, the memo,
// the budget, or cancellation prove nothing about their subtrees
// and are never recorded.
func (s *bbSearch) branch(need, mem, prior bitSet) {
	if s.shared.canceled {
		return
	}
	known := s.closureBits(unionBitSets(prior, mem))
	resid := need.clone()
	for i, w := range known {
		resid[i] &^= w
	}
	if resid.empty() {
		if mem.count() < s.best.size {
			s.best.size = mem.count()
			s.best.set = s.idsOf(mem)
		}
		return
	}
	if mem.count() >= s.best.size {
		s.shared.pruned++
		return
	}
	// Same residual need and known set reached with no more
	// memorizations cannot lead to a better solution.
	if prev, ok := s.shared.memoLookup(resid, known); ok && prev <= mem.count() {
		s.shared.pruned++
		return
	}
	s.shared.memoStore(resid, known, mem.count())
	// A state dominated by a fully explored state cannot lead to
	// a better solution than that state already reached.
	if s.shared.dominated(resid, known, mem.count()) {
		s.shared.pruned++
		s.shared.domPruned++
		return
	}
	if s.shared.exhausted {
		s.recordFrontier(mem, resid)
		return
	}
	if s.shared.budget.MaxNodes > 0 && s.shared.nodes >= s.shared.budget.MaxNodes {
		s.shared.exhausted = true
		s.recordFrontier(mem, resid)
		return
	}
	if s.shared.budget.MaxDuration > 0 && time.Since(s.shared.start) >= s.shared.budget.MaxDuration {
		s.shared.exhausted = true
		s.recordFrontier(mem, resid)
		return
	}
	if err := s.shared.ctx.Err(); err != nil {
		s.shared.canceled = true
		return
	}
	// Independent residual components are solved separately and
	// combined; when every component solves exactly, this node
	// is done. Otherwise ordinary branching runs instead.
	if s.shared.opts.decompose {
		if combined, ok := s.tryDecompose(need, mem, prior, resid, known); ok {
			if len(combined) < s.best.size {
				s.best.size = len(combined)
				s.best.set = combined
			}
			s.shared.closeState(resid, known, mem.count())
			return
		}
		if s.shared.canceled {
			return
		}
		if s.shared.exhausted {
			s.recordFrontier(mem, resid)
			return
		}
	}
	s.shared.nodes++
	// The packing lower bound is admissible: mem plus the bound is
	// a lower bound on any completion of this subtree, so when it
	// reaches the incumbent size no completion can improve on the
	// incumbent and the node is pruned. The node still counts as
	// expanded, so the counters keep their pinned meaning.
	if s.shared.usePacking && mem.count()+s.packingLowerBound(resid, known) >= s.best.size {
		s.shared.pruned++
		return
	}
	r := s.pickResidual(resid)
	// Derive r through each of its paths: every path member must be known.
	for _, path := range s.shared.g.Paths[s.shared.ids[r]] {
		need2 := need.clone()
		grew := false
		for _, p := range path {
			pi := s.shared.idx[p]
			if !need2.has(pi) {
				need2.set(pi)
				grew = true
			}
		}
		if grew {
			s.branch(need2, mem, prior)
			if s.shared.canceled {
				return
			}
		}
	}
	// Or memorize r outright.
	mem2 := mem.clone()
	mem2.set(r)
	s.branch(need, mem2, prior)
	if s.shared.canceled || s.shared.exhausted {
		return
	}
	s.shared.closeState(resid, known, mem.count())
}

// pickResidual returns the index of the residual node to branch on
// next, under the search's ordering heuristic. The topological
// order is the long-standing behavior.
func (s *bbSearch) pickResidual(resid bitSet) int {
	switch s.shared.order {
	case OrderSharedGain:
		return s.pickSharedGain(resid)
	case OrderScarcity:
		return s.pickScarcity(resid)
	default:
		return s.pickTopological(resid)
	}
}

// pickTopological returns the index of the topologically earliest
// residual node, ties broken by id: the deterministic topological
// queue order for the search.
func (s *bbSearch) pickTopological(resid bitSet) int {
	best := -1
	for i := range s.shared.ids {
		if !resid.has(i) {
			continue
		}
		if best < 0 || s.shared.topoRank[s.shared.ids[i]] < s.shared.topoRank[s.shared.ids[best]] ||
			(s.shared.topoRank[s.shared.ids[i]] == s.shared.topoRank[s.shared.ids[best]] && s.shared.ids[i] < s.shared.ids[best]) {
			best = i
		}
	}
	return best
}

// pickSharedGain returns the residual whose derivation unlocks the
// most other residual subgoals: the residual r maximizing the count
// of other residuals q with r in the transitive support of q.
// Ties go to the topologically earlier node, then by id.
func (s *bbSearch) pickSharedGain(resid bitSet) int {
	best := -1
	bestGain := -1
	for i := range s.shared.ids {
		if !resid.has(i) {
			continue
		}
		gain := 0
		for j := range s.shared.ids {
			if j == i || !resid.has(j) {
				continue
			}
			if s.shared.support[j].has(i) {
				gain++
			}
		}
		if best < 0 || gain > bestGain ||
			(gain == bestGain && (s.shared.topoRank[s.shared.ids[i]] < s.shared.topoRank[s.shared.ids[best]] ||
				(s.shared.topoRank[s.shared.ids[i]] == s.shared.topoRank[s.shared.ids[best]] && s.shared.ids[i] < s.shared.ids[best]))) {
			best, bestGain = i, gain
		}
	}
	return best
}

// pickScarcity returns the residual with the fewest derivation
// paths, the most constrained choice first; roots, which have no
// path and can only become known by being memorized, come first.
// Ties go to the topologically earlier node, then by id.
func (s *bbSearch) pickScarcity(resid bitSet) int {
	best := -1
	for i := range s.shared.ids {
		if !resid.has(i) {
			continue
		}
		if best < 0 || len(s.shared.g.Paths[s.shared.ids[i]]) < len(s.shared.g.Paths[s.shared.ids[best]]) ||
			(len(s.shared.g.Paths[s.shared.ids[i]]) == len(s.shared.g.Paths[s.shared.ids[best]]) &&
				(s.shared.topoRank[s.shared.ids[i]] < s.shared.topoRank[s.shared.ids[best]] ||
					(s.shared.topoRank[s.shared.ids[i]] == s.shared.topoRank[s.shared.ids[best]] && s.shared.ids[i] < s.shared.ids[best]))) {
			best = i
		}
	}
	return best
}

// packingLowerBound returns an admissible lower bound on the number
// of further memorizations needed to derive every residual node.
//
// For a residual r, deriving r requires memorizing at least one
// still-unknown node in support(r): either r itself, or, for one of
// its derivation paths, every member must become known, which
// bottoms out in a memorization inside support(r). So residuals
// whose unknown supports are pairwise disjoint need at least one
// distinct memorization each. The greedy packing below takes
// residuals in increasing unknown-support size and keeps each one
// whose unknown support is disjoint from the supports already
// taken; any such packing is a valid lower bound, and a larger
// packing is a tighter one. The bound is only ever used to prune
// when it proves the incumbent cannot be beaten.
func (s *bbSearch) packingLowerBound(resid, known bitSet) int {
	type candidate struct {
		mask bitSet
		size int
		rank int
		id   string
	}
	cands := []candidate{}
	for i := range s.shared.ids {
		if !resid.has(i) {
			continue
		}
		mask := s.shared.support[i].clone()
		for w := range known {
			mask[w] &^= known[w]
		}
		if size := mask.count(); size > 0 {
			cands = append(cands, candidate{mask: mask, size: size, rank: s.shared.topoRank[s.shared.ids[i]], id: s.shared.ids[i]})
		}
	}
	sort.Slice(cands, func(a, b int) bool {
		if cands[a].size != cands[b].size {
			return cands[a].size < cands[b].size
		}
		if cands[a].rank != cands[b].rank {
			return cands[a].rank < cands[b].rank
		}
		return cands[a].id < cands[b].id
	})
	used := newBitSet(len(s.shared.ids))
	packed := 0
	for _, c := range cands {
		disjoint := true
		for w := range c.mask {
			if c.mask[w]&used[w] != 0 {
				disjoint = false
				break
			}
		}
		if disjoint {
			packed++
			for w := range c.mask {
				used[w] |= c.mask[w]
			}
		}
	}
	return packed
}

// recordFrontier records the lower bound of one budget-cut subtree:
// the memorizations already made, plus one per residual root, since
// a root has no derivation path and can only become known by being
// memorized. The global lower bound is the minimum over all cut
// subtrees, clamped to the incumbent upper bound.
func (s *bbSearch) recordFrontier(mem, resid bitSet) {
	lb := mem.count()
	for i := range s.shared.ids {
		if resid.has(i) && !s.shared.hasPaths[i] {
			lb++
		}
	}
	if s.shared.frontierLB < 0 || lb < s.shared.frontierLB {
		s.shared.frontierLB = lb
	}
}

// lowerBound returns the global lower bound: the minimum frontier
// bound, clamped to the incumbent upper bound, or 0 when no node
// was ever cut.
func (s *bbSearch) lowerBound() int {
	if s.shared.frontierLB < 0 {
		return 0
	}
	if s.shared.frontierLB > s.best.size {
		return s.best.size
	}
	return s.shared.frontierLB
}

// idsOf returns the sorted ids in a bitset.
func (s *bbSearch) idsOf(bs bitSet) []string {
	out := []string{}
	for i := range s.shared.ids {
		if bs.has(i) {
			out = append(out, s.shared.ids[i])
		}
	}
	sort.Strings(out)
	return out
}

func toSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// CoveragePoint is one (formulas memorized, fraction of sheet derivable).
type CoveragePoint struct {
	K        int
	Fraction float64
}

// CoverageCurve replays greedy budgeted memorization for the dashboard:
// each step memorizes the formula with the largest marginal gain in
// derivable formulas under conjunctive closure, ties broken by id.
// Greedy is a heuristic for the budgeted-coverage problem, not an exact
// solution.
//
// Zero-node contract: an empty graph is vacuously fully covered, so the
// curve is a single point (0, 1.0). Older code divided by the node count
// here and produced NaN; every fraction is now finite and JSON-safe.
func (g *Graph) CoverageCurve() []CoveragePoint {
	curve, _ := g.coverageCurveCounted()
	return curve
}

// CoverageCurveCounted is CoverageCurve with a closure-call count
// (FF-14): calls is the number of Closure evaluations the greedy
// replay performed, which is the "expansions" measure for
// coverage-curve benchmark cells. The returned curve is identical
// to CoverageCurve.
func (g *Graph) CoverageCurveCounted() ([]CoveragePoint, int) {
	return g.coverageCurveCounted()
}

// coverageCurveCounted is the shared greedy replay behind
// CoverageCurve and CoverageCurveCounted. Every Closure evaluation
// is counted, including the initial one and the final failing round
// when the greedy gain reaches zero before full coverage.
func (g *Graph) coverageCurveCounted() ([]CoveragePoint, int) {
	if len(g.Nodes) == 0 {
		return []CoveragePoint{{K: 0, Fraction: 1.0}}, 0
	}
	calls := 0
	closure := func(mem map[string]bool) map[string]bool {
		calls++
		return g.Closure(mem)
	}
	mem := map[string]bool{}
	known := closure(mem)
	total := float64(len(g.Nodes))
	curve := []CoveragePoint{{K: 0, Fraction: float64(len(known)) / total}}
	for len(known) < len(g.Nodes) {
		best, bestGain := "", -1
		for _, n := range g.Nodes {
			if mem[n] {
				continue
			}
			trial := make(map[string]bool, len(mem)+1)
			for k := range mem {
				trial[k] = true
			}
			trial[n] = true
			gain := len(closure(trial)) - len(known)
			if gain > bestGain || (gain == bestGain && n < best) {
				best, bestGain = n, gain
			}
		}
		if bestGain <= 0 {
			break
		}
		mem[best] = true
		known = closure(mem)
		curve = append(curve, CoveragePoint{
			K:        len(curve),
			Fraction: float64(len(known)) / total,
		})
	}
	return curve, calls
}

// Stats bundles the headline numbers for a sheet.
type Stats struct {
	Nodes           int
	Edges           int
	ConceptualEdges int
	Depth           int
	Waves           int
	Roots           int
	Leaves          int
	TopLeverage     []LeverageEntry
	MinMemorizeSet  []string
}

// Stats computes headline numbers for the sheet graph.
func (g *Graph) Stats() (*Stats, error) {
	if err := g.AssertAcyclic(); err != nil {
		return nil, err
	}
	waves, err := g.Waves()
	if err != nil {
		return nil, err
	}
	depth, err := g.Depth()
	if err != nil {
		return nil, err
	}
	edges := 0
	conceptualEdges := 0
	roots := 0
	for _, n := range g.Nodes {
		edges += len(g.Prereqs[n])
		conceptualEdges += len(g.Conceptual[n])
		if len(g.Prereqs[n]) == 0 {
			roots++
		}
	}
	leaves := 0
	for _, n := range g.Nodes {
		if len(g.Children[n]) == 0 {
			leaves++
		}
	}
	ranking := g.LeverageRanking()
	top := ranking
	if len(top) > 5 {
		top = top[:5]
	}
	return &Stats{
		Nodes:           len(g.Nodes),
		Edges:           edges,
		ConceptualEdges: conceptualEdges,
		Depth:           depth,
		Waves:           len(waves),
		Roots:           roots,
		Leaves:          leaves,
		TopLeverage:     top,
		MinMemorizeSet:  g.MinMemorizeSet(nil),
	}, nil
}
