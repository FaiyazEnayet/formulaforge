// FF-07 part 2: dominance pruning, compact memo state
// representations, and component decomposition for the bounded
// exact search.
//
// The three techniques speed up the branch-and-bound search in
// MinMemorizeForBounded without changing what it proves:
//
//   - Dominance pruning: a search state that is dominated by a
//     fully explored (closed) state cannot lead to a better
//     solution than the closed state already reached, so it is
//     pruned. A state is dominated when another state covers no
//     more residual need, knows at least as much, and memorized
//     no more. Only closed states dominate: a state still on the
//     search stack cannot dominate its own descendants, which is
//     what keeps the search returning the same optimal set it
//     returned before (the FO7 fixtures pin the exact set, not
//     just its size). Checking only a bounded window of recent
//     closed states can only miss prunes, never prune wrongly.
//   - Compact memo: the search memo can be keyed by a hash of
//     the (residual, known) bitsets instead of by their string
//     encodings. The hash only selects a bucket; entries are
//     always compared by full bitsets, so a collision can never
//     cause a wrong prune, and both representations make
//     identical pruning decisions.
//   - Component decomposition: when the residual need splits into
//     independent components (dependency cones that do not
//     touch), each component is solved separately by a sub-search
//     sharing the memo, node budget, and dominance store, and the
//     component optima are combined. Components are independent
//     because no derivation in one can use a formula from
//     another, so the combined optimum equals the whole optimum.
//
// All three are exactness-preserving and on by default. Tests run
// each technique alone and in combination through
// minMemorizeForBoundedWithOpts.
package graph

import (
	"context"
	"time"
)

// searchOpts selects which FF-07 part 2 techniques a bounded
// search uses. The production default enables all of them.
type searchOpts struct {
	dominance bool // closed-state dominance pruning
	memoHash  bool // hash-keyed memo instead of string-keyed memo
	decompose bool // component decomposition of residual needs
}

// defaultSearchOpts enables every FF-07 part 2 technique.
func defaultSearchOpts() searchOpts {
	return searchOpts{dominance: true, memoHash: true, decompose: true}
}

// domState is one fully explored (closed) search state, kept for
// dominance pruning. A state is closed only when its subtree was
// explored to completion: cut short by the incumbent bound, the
// memo, the budget, or cancellation, a state proves nothing about
// what its subtree would have found, so it never dominates.
type domState struct {
	resid bitSet
	known bitSet
	mem   int
}

// dominates reports whether d dominates the state (resid, known,
// mem): d covers no more residual need, knows at least as much,
// and memorized no more. Any completion of the dominated state
// (further memorizations covering resid from known) is also a
// completion of d, at no greater total size, so the dominated
// state cannot lead to a strictly better solution than d already
// reached. All bitsets in one search have the same length.
func (d domState) dominates(resid, known bitSet, mem int) bool {
	if d.mem > mem {
		return false
	}
	for i := range resid {
		if resid[i]&^d.resid[i] != 0 {
			return false
		}
		if known[i]&^d.known[i] != 0 {
			return false
		}
	}
	return true
}

// maxDomStates bounds the closed-state store, and maxDomScan
// bounds how many of the most recent closed states one dominance
// check inspects. Both keep the check cheap: missing a dominator
// only misses a prune, never prunes wrongly.
const (
	maxDomStates = 4096
	maxDomScan   = 256
)

// memoEntry is one entry of the hash-keyed memo: the exact state
// (residual need and known set) and the smallest memorization
// count seen reaching it. The full bitsets are stored so a lookup
// compares states exactly.
type memoEntry struct {
	resid bitSet
	known bitSet
	count int
}

// memoHashKey hashes a (residual, known) state with FNV-1a. The
// hash only selects a bucket; entries are always compared by full
// bitsets, so a collision can never cause a wrong prune.
func memoHashKey(resid, known bitSet) uint64 {
	h := uint64(14695981039346656037)
	for _, w := range resid {
		h ^= w
		h *= 1099511628211
	}
	h ^= 0x9e3779b97f4a7c15
	for _, w := range known {
		h ^= w
		h *= 1099511628211
	}
	return h
}

// bbShared is the state shared by one top-level bounded search and
// every component sub-search it spawns: the memo, the closure
// memo, the node budget, the dominance store, and the counters.
// A sub-search shares all of it and carries only its own
// incumbent (best) and top-level flag.
type bbShared struct {
	g         *Graph
	ids       []string // index -> node id
	idx       map[string]int
	hasPaths  []bool
	livePaths []bool // livePaths[i] reports whether node i has a derivation path whose members are all graph nodes
	topoRank  map[string]int
	prereq    []bitSet // prereq[i] is the direct prerequisites of node i
	// FF-07 part 1 ordering and bound options, read from the
	// budget: the residual ordering heuristic, whether the
	// admissible packing lower bound prunes, whether the greedy
	// feasible set seeds the incumbent, and the transitive
	// prerequisite support per node index that both the ordering
	// heuristics and the packing bound read.
	order         SearchOrder
	usePacking    bool
	useGreedySeed bool
	support       []bitSet // transitive prerequisite support per node index
	ctx           context.Context
	budget        SearchBudget
	start         time.Time
	opts          searchOpts

	memo        map[string]int
	memoHash    map[uint64][]memoEntry
	closureMemo map[string]bitSet
	closureRuns int
	closureHits int

	nodes            int
	pruned           int // nodes cut by the incumbent bound, the packing bound, the memo, or dominance pruning
	domPruned        int // nodes cut by dominance pruning
	componentsSolved int // components solved exactly by decomposition
	domStates        []domState

	exhausted  bool
	canceled   bool
	frontierLB int // minimum lower bound over budget-cut nodes; -1 when none recorded
}

// newBBShared builds the shared state for a bounded search,
// precomputing the node index and the direct prerequisite bitsets
// that component decomposition reads.
func newBBShared(g *Graph, ctx context.Context, budget SearchBudget, opts searchOpts) *bbShared {
	s := &bbShared{
		g:             g,
		ids:           append([]string{}, g.Nodes...),
		idx:           make(map[string]int, len(g.Nodes)),
		topoRank:      g.topoRankFromPaths(),
		order:         budget.Order,
		usePacking:    budget.PackingBound,
		useGreedySeed: budget.GreedySeed,
		ctx:           ctx,
		budget:        budget,
		start:         time.Now(),
		opts:          opts,
		memo:          map[string]int{},
		memoHash:      map[uint64][]memoEntry{},
		closureMemo:   map[string]bitSet{},
		frontierLB:    -1,
	}
	for i, n := range g.Nodes {
		s.idx[n] = i
	}
	s.hasPaths = make([]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		s.hasPaths[i] = len(g.Paths[n]) > 0
	}
	s.support = g.supportSets(s.idx)
	s.livePaths = make([]bool, len(g.Nodes))
	for i, n := range g.Nodes {
		for _, path := range g.Paths[n] {
			live := true
			for _, m := range path {
				if _, ok := s.idx[m]; !ok {
					live = false
					break
				}
			}
			if live {
				s.livePaths[i] = true
				break
			}
		}
	}
	// Direct prerequisites per node, from the stored paths.
	// Members that are not graph nodes can never become known,
	// so they create no dependency and are left out, matching
	// the compiled closure.
	s.prereq = make([]bitSet, len(g.Nodes))
	for i, n := range g.Nodes {
		bs := newBitSet(len(g.Nodes))
		for _, path := range g.Paths[n] {
			for _, m := range path {
				if j, ok := s.idx[m]; ok {
					bs.set(j)
				}
			}
		}
		s.prereq[i] = bs
	}
	return s
}

// memoLookup reports the smallest memorization count previously
// seen reaching (resid, known), and whether such a state exists.
// Both representations make identical decisions: the hash mode
// compares full bitsets, never the hash alone.
func (s *bbShared) memoLookup(resid, known bitSet) (int, bool) {
	if s.opts.memoHash {
		bucket := s.memoHash[memoHashKey(resid, known)]
		for _, e := range bucket {
			if bitSetsEqual(e.resid, resid) && bitSetsEqual(e.known, known) {
				return e.count, true
			}
		}
		return 0, false
	}
	if prev, ok := s.memo[resid.key()+"|"+known.key()]; ok {
		return prev, true
	}
	return 0, false
}

// memoStore records that (resid, known) was reached with mem
// memorizations. In hash mode the entry is appended to its hash
// bucket; in string mode it is stored under the string key.
func (s *bbShared) memoStore(resid, known bitSet, mem int) {
	if s.opts.memoHash {
		h := memoHashKey(resid, known)
		s.memoHash[h] = append(s.memoHash[h], memoEntry{resid: resid.clone(), known: known.clone(), count: mem})
		return
	}
	s.memo[resid.key()+"|"+known.key()] = mem
}

// bitSetsEqual reports whether two bitsets hold the same bits.
// Both bitsets in one search have the same length.
func bitSetsEqual(a, b bitSet) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// dominated reports whether any recently closed state dominates
// (resid, known, mem). Only the most recent closed states are
// inspected, so the check stays cheap; missing a dominator only
// misses a prune.
func (s *bbShared) dominated(resid, known bitSet, mem int) bool {
	if !s.opts.dominance || len(s.domStates) == 0 {
		return false
	}
	from := len(s.domStates) - maxDomScan
	if from < 0 {
		from = 0
	}
	for _, d := range s.domStates[from:] {
		if d.dominates(resid, known, mem) {
			return true
		}
	}
	return false
}

// closeState records a fully explored state for dominance
// pruning. Call only when the state's subtree ran to completion:
// cut short by the incumbent bound, the memo, the budget, or
// cancellation, a state proves nothing and is never stored.
func (s *bbShared) closeState(resid, known bitSet, mem int) {
	if !s.opts.dominance {
		return
	}
	if len(s.domStates) >= maxDomStates {
		s.domStates = append([]domState{}, s.domStates[1024:]...)
	}
	s.domStates = append(s.domStates, domState{resid: resid.clone(), known: known.clone(), mem: mem})
}

// prereqClosure returns the prerequisite closure of seed: seed
// plus every node reachable by following direct prerequisite
// edges, minus known. It is the dependency cone a derivation of
// seed can touch.
func (s *bbShared) prereqClosure(seed, known bitSet) bitSet {
	n := len(s.ids)
	verts := seed.clone()
	for i := range verts {
		verts[i] &^= known[i]
	}
	changed := true
	for changed {
		changed = false
		for i := 0; i < n; i++ {
			if !verts.has(i) {
				continue
			}
			for j := range verts {
				add := s.prereq[i][j] &^ verts[j]
				if add != 0 {
					verts[j] |= add
					changed = true
				}
			}
		}
	}
	return verts
}

// decompose splits resid into independent components: two
// residual nodes share a component when their derivation
// dependency cones (prerequisite closures, minus known) touch.
// Nodes in different components can never help derive each
// other, so each component is an independent subproblem. The
// result is one list of residual node indices per component, in
// deterministic order.
func (s *bbShared) decompose(resid, known bitSet) [][]int {
	n := len(s.ids)
	verts := s.prereqClosure(resid, known)
	// Union-find over prerequisite edges inside the vertex set.
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	for v := 0; v < n; v++ {
		if !verts.has(v) {
			continue
		}
		for j := 0; j < n; j++ {
			if s.prereq[v].has(j) && verts.has(j) {
				union(v, j)
			}
		}
	}
	groups := map[int][]int{}
	order := []int{}
	for i := 0; i < n; i++ {
		if !resid.has(i) {
			continue
		}
		r := find(i)
		if _, ok := groups[r]; !ok {
			order = append(order, r)
		}
		groups[r] = append(groups[r], i)
	}
	out := make([][]int, 0, len(order))
	for _, r := range order {
		out = append(out, groups[r])
	}
	return out
}

// componentCone returns the dependency cone of one component:
// the prerequisite closure of its residual nodes, minus known.
func (s *bbShared) componentCone(comp []int, known bitSet) bitSet {
	seed := newBitSet(len(s.ids))
	for _, i := range comp {
		seed.set(i)
	}
	return s.prereqClosure(seed, known)
}

// componentSeed returns a feasible memorize set for one
// component, beyond what is already known: every cone node with
// no live derivation path. Such a node can only become known by
// being memorized, and memorizing all of them derives the whole
// cone, since every other cone node has a live path whose members
// stay inside the cone.
func (s *bbSearch) componentSeed(comp []int, known bitSet) []string {
	cone := s.shared.componentCone(comp, known)
	var seed []string
	for i := 0; i < len(s.shared.ids); i++ {
		if !cone.has(i) || known.has(i) {
			continue
		}
		if !s.shared.livePaths[i] {
			seed = append(seed, s.shared.ids[i])
		}
	}
	return seed
}

// tryDecompose attempts to solve the current node by component
// decomposition: each independent component is solved by a
// sub-search sharing the memo, node budget, and dominance store,
// and the component optima are combined. It reports the combined
// memorize set and true when every component solved exactly, and
// false when any component stopped early (budget or
// cancellation): the caller then falls back to ordinary
// branching, so a failed decomposition costs only the work spent.
func (s *bbSearch) tryDecompose(need, mem, prior, resid, known bitSet) ([]string, bool) {
	comps := s.shared.decompose(resid, known)
	if len(comps) <= 1 {
		return nil, false
	}
	combined := mem.clone()
	for _, comp := range comps {
		needC := newBitSet(len(s.shared.ids))
		for _, i := range comp {
			needC.set(i)
		}
		seed := s.componentSeed(comp, known)
		bestSet := append(append([]string{}, s.idsOf(mem)...), seed...)
		sub := &bbSearch{shared: s.shared, best: &bbBest{set: bestSet, size: len(bestSet)}}
		sub.branch(needC, mem, prior)
		if s.shared.exhausted || s.shared.canceled {
			return nil, false
		}
		for _, id := range sub.best.set {
			combined.set(s.shared.idx[id])
		}
	}
	s.shared.componentsSolved += len(comps)
	return s.idsOf(combined), true
}
