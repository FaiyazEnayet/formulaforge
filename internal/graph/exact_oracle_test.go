// FF-07 part 2: an independently implemented exact solver for
// cross-checking the optimizer, offline in tests only.
//
// fo7ExactOracle is a recursive AND/OR constraint solver written
// directly from the derivation semantics. It shares no code with
// the branch-and-bound search in graph.go: it picks the first
// uncovered target in sorted id order (not topological order),
// branches on covering that target through one of its paths or by
// memorizing it outright, keeps no memo, no lower bound, no
// dominance store, and no decomposition. The only cut is the
// incumbent size. It runs offline in tests only and never ships in
// the binary: the production solver is the only exact solver in
// the shipped code.
package graph

import (
	"fmt"
	"sort"
)

// fo7Oracle is the mutable state of one exact-oracle run.
type fo7Oracle struct {
	g         *Graph
	best      []string
	bestSize  int
	nodes     int
	maxNodes  int
	exhausted bool
}

// fo7ExactOracle returns a smallest memorize set covering targets
// given prior, found by the independent constraint solver, or an
// error when the node cap is reached or an id is unknown. The
// returned set is sorted by id.
func fo7ExactOracle(g *Graph, targets, prior []string, maxNodes int) ([]string, error) {
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	for _, t := range targets {
		if !ids[t] {
			return nil, fmt.Errorf("unknown target id: %s", t)
		}
	}
	for _, p := range prior {
		if !ids[p] {
			return nil, fmt.Errorf("unknown prior id: %s", p)
		}
	}
	o := &fo7Oracle{g: g, maxNodes: maxNodes}
	// Seed the incumbent with the unknown roots, computed here
	// directly from the paths: roots derive everything, so they
	// always cover the targets.
	known := toSet(prior)
	var roots []string
	for _, n := range g.Nodes {
		if len(g.Paths[n]) == 0 && !known[n] {
			roots = append(roots, n)
		}
	}
	sort.Strings(roots)
	o.best = roots
	o.bestSize = len(roots)
	need := map[string]bool{}
	for _, t := range targets {
		need[t] = true
	}
	o.solve(need, known, nil, map[string]bool{})
	if o.exhausted {
		return nil, fmt.Errorf("exact oracle node cap %d reached", maxNodes)
	}
	return o.best, nil
}

// solve searches memorize sets covering need. resolved marks
// targets already committed to one of their paths in this branch:
// they are no longer branched on, but they still have to end up
// covered (their path members are in need), so the recursion
// terminates: each call either resolves one more target, or
// memorizes one more formula, both bounded by the node count.
// A branch whose uncovered targets are all resolved is a cyclic
// deadlock (each waits on the next) and returns without
// recording: the sibling memorize branches still cover those
// targets directly.
func (o *fo7Oracle) solve(need, known map[string]bool, mem []string, resolved map[string]bool) {
	if o.exhausted {
		return
	}
	o.nodes++
	if o.nodes > o.maxNodes {
		o.exhausted = true
		return
	}
	if len(mem) >= o.bestSize {
		return
	}
	closed := o.g.Closure(known)
	var uncovered []string
	for id := range need {
		if !closed[id] {
			uncovered = append(uncovered, id)
		}
	}
	if len(uncovered) == 0 {
		if len(mem) < o.bestSize {
			o.bestSize = len(mem)
			o.best = append([]string{}, mem...)
			sort.Strings(o.best)
		}
		return
	}
	sort.Strings(uncovered)
	var t string
	for _, id := range uncovered {
		if !resolved[id] {
			t = id
			break
		}
	}
	if t == "" {
		// Every uncovered target waits on a path whose members
		// are themselves uncovered and resolved: a cycle with no
		// way in. Dead end for this branch.
		return
	}
	paths := o.g.Paths[t]
	if len(paths) == 0 {
		// No derivation path: t can only become known by being
		// memorized.
		known2 := copyBoolMap(known)
		known2[t] = true
		o.solve(need, known2, append(mem, t), resolved)
		return
	}
	// Cover t through each of its paths: every path member must
	// become covered, and t is marked resolved so the branch
	// cannot loop back onto it. A path that adds nothing to need
	// still counts: its members are already being pursued, and
	// covering them covers t through it without memorizing t.
	for _, p := range paths {
		need2 := copyBoolMap(need)
		for _, m := range p {
			need2[m] = true
		}
		resolved2 := copyBoolMap(resolved)
		resolved2[t] = true
		o.solve(need2, known, mem, resolved2)
		if o.exhausted {
			return
		}
	}
	// Or memorize t outright.
	known2 := copyBoolMap(known)
	known2[t] = true
	o.solve(need, known2, append(mem, t), resolved)
}

// copyBoolMap copies a set map.
func copyBoolMap(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
