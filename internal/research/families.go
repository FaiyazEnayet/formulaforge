// Package research is the performance observability harness (FF-14).
//
// It predeclares six graph families, builds seeded instances with
// fixed target and prior distributions, runs the engine operations
// on them with repeated warm and cold timing, and records the
// results in a canonical JSON/CSV schema annotated with machine,
// hardware, Go version, and commit. Correctness is checked
// independently of the production code: closures against a rescan
// fixpoint written from the semantics, solver optima against
// exhaustive subset enumeration, curves against an independent
// greedy replay.
//
// The harness is Go-only and touches no dashboard code: the
// plot-ready long-form CSV is data for an external plotting step,
// not a dashboard change.
package research

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Family selects one of the six predeclared graph families.
type Family int

const (
	// FamilySparseChain is a single chain: each formula derives
	// from the previous one only.
	FamilySparseChain Family = iota
	// FamilyDenseAND is dense conjunction: each formula needs up
	// to four earlier formulas at once.
	FamilyDenseAND
	// FamilyORPaths is multiple alternatives: each formula has up
	// to three single-prerequisite derivation paths.
	FamilyORPaths
	// FamilySharedIntermediates funnels most paths through a few
	// shared hub formulas.
	FamilySharedIntermediates
	// FamilyDisconnected has three components with no derivation
	// path crossing between them.
	FamilyDisconnected
	// FamilyAdversarialTargets pairs disjoint OR triples with a
	// broad target set (every node) and an empty prior: the worst
	// case for the exact solver, since no memorization serves two
	// triples at once.
	FamilyAdversarialTargets
)

// AllFamilies returns the six predeclared families in contract order.
func AllFamilies() []Family {
	return []Family{
		FamilySparseChain,
		FamilyDenseAND,
		FamilyORPaths,
		FamilySharedIntermediates,
		FamilyDisconnected,
		FamilyAdversarialTargets,
	}
}

func (f Family) String() string {
	switch f {
	case FamilySparseChain:
		return "sparse-chain"
	case FamilyDenseAND:
		return "dense-and"
	case FamilyORPaths:
		return "or-paths"
	case FamilySharedIntermediates:
		return "shared-intermediates"
	case FamilyDisconnected:
		return "disconnected"
	case FamilyAdversarialTargets:
		return "adversarial-targets"
	}
	return "unknown"
}

// Instance is one seeded benchmark instance: a graph plus the fixed
// target, prior, and known distributions for its family, with the
// canonical SHA-256 of the whole instance. The known set is the
// first half of the nodes in index (topological) space, so the
// closure fires paths in every family.
type Instance struct {
	Family  Family
	Seed    int64
	Graph   *graph.Graph
	Targets []string
	Prior   []string
	Known   []string
	SHA256  string
}

// BuildInstance builds the seeded instance for a family at size n.
// The structure is fixed per family; the seed only shuffles the
// identifier labels and the formula order, so two instances with
// the same family and seed are identical (same SHA) and two with
// different seeds differ only in labeling.
func BuildInstance(family Family, seed int64, n int) (*Instance, error) {
	if n < 4 {
		return nil, fmt.Errorf("instance size %d, want at least 4", n)
	}
	spec, err := buildFamilySpec(family, n)
	if err != nil {
		return nil, err
	}
	rng := rand.New(rand.NewSource(seed))
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("n%02d", i)
	}
	rng.Shuffle(len(ids), func(a, b int) { ids[a], ids[b] = ids[b], ids[a] })
	idOf := make([]string, n)
	for i := range idOf {
		idOf[i] = ids[i]
	}
	order := rng.Perm(n)
	fs := make([]models.Formula, 0, n)
	for _, i := range order {
		f := models.Formula{ID: idOf[i], Name: idOf[i]}
		for _, path := range spec.paths[i] {
			var p []string
			for _, m := range path {
				p = append(p, idOf[m])
			}
			if len(f.DerivesFrom) == 0 {
				f.DerivesFrom = p
			} else {
				f.AltDerivesFrom = append(f.AltDerivesFrom, p)
			}
		}
		fs = append(fs, f)
	}
	g := graph.New(&models.Sheet{Course: "T", Title: "FF14-" + family.String(), Formulas: fs})
	targets, prior := spec.targetsPrior(idOf)
	known := append([]string{}, idOf[:n/2]...)
	inst := &Instance{
		Family:  family,
		Seed:    seed,
		Graph:   g,
		Targets: targets,
		Prior:   prior,
		Known:   known,
	}
	inst.SHA256 = InstanceSHA(g, targets, prior, known)
	return inst, nil
}

// familySpec is a DAG in index space: paths[i] lists the derivation
// paths of node i, each path a list of prerequisite indices. Every
// prerequisite index is smaller than i, so the graph is acyclic by
// construction. targetsPrior returns the fixed target and prior
// distributions for the family in identifier space.
type familySpec struct {
	n            int
	paths        [][][]int
	targetsPrior func(idOf []string) (targets, prior []string)
}

// lastThreeTargets is the fixed target distribution for the five
// non-adversarial families: the last three nodes, with no prior
// knowledge, so the solver measures from scratch instead of
// starting from a root that already derives the targets.
func lastThreeTargets(idOf []string) (targets, prior []string) {
	n := len(idOf)
	return []string{idOf[n-3], idOf[n-2], idOf[n-1]}, nil
}

// allTargets is the fixed target distribution for the adversarial
// family: every node, with an empty prior.
func allTargets(idOf []string) (targets, prior []string) {
	return append([]string{}, idOf...), nil
}

func buildFamilySpec(family Family, n int) (familySpec, error) {
	spec := familySpec{n: n, paths: make([][][]int, n), targetsPrior: lastThreeTargets}
	switch family {
	case FamilySparseChain:
		for i := 1; i < n; i++ {
			spec.paths[i] = [][]int{{i - 1}}
		}
	case FamilyDenseAND:
		for i := 1; i < n; i++ {
			size := 4
			if size > i {
				size = i
			}
			path := make([]int, 0, size)
			for k := 1; k <= size; k++ {
				path = append(path, i-k)
			}
			spec.paths[i] = [][]int{path}
		}
	case FamilyORPaths:
		for i := 1; i < n; i++ {
			var paths [][]int
			for k := 1; k <= 3 && i-k >= 0; k++ {
				paths = append(paths, []int{i - k})
			}
			spec.paths[i] = paths
		}
	case FamilySharedIntermediates:
		hubs := []int{1}
		if n > 4 {
			hubs = append(hubs, n/3)
		}
		for i := 1; i < n; i++ {
			if i == 1 {
				spec.paths[i] = [][]int{{0}}
				continue
			}
			hub := hubs[(i-1)%len(hubs)]
			if hub >= i-1 {
				hub = 0
			}
			if hub == i-1 {
				spec.paths[i] = [][]int{{i - 1}}
			} else {
				spec.paths[i] = [][]int{{hub, i - 1}}
			}
		}
	case FamilyDisconnected:
		components := 3
		for i := 0; i < n; i++ {
			prev := i - components
			if prev < 0 {
				continue
			}
			path := []int{prev}
			if prev2 := i - 2*components; prev2 >= 0 {
				path = []int{prev2, prev}
			}
			spec.paths[i] = [][]int{path}
		}
	case FamilyAdversarialTargets:
		// Disjoint OR triples: each target t has two alternative
		// single prerequisites, a or b, and the triples share
		// nothing. No single memorization covers two triples, so
		// the optimum is one per triple and the branch search must
		// work through the combinations instead of collapsing on
		// one shared root. Leftover nodes past the last full
		// triple are roots.
		for i := 0; i+2 < n; i += 3 {
			spec.paths[i+2] = [][]int{{i}, {i + 1}}
		}
		spec.targetsPrior = allTargets
	default:
		return familySpec{}, fmt.Errorf("unknown family %d", family)
	}
	return spec, nil
}

// InstanceSHA returns the canonical SHA-256 of an instance: the
// sorted node ids, the sorted derivation paths per node, and the
// sorted target, prior, and known lists, as one canonical JSON
// document. Two instances hash identically if and only if they are
// the same graph with the same targets, prior, and known set.
func InstanceSHA(g *graph.Graph, targets, prior, known []string) string {
	nodes := append([]string{}, g.Nodes...)
	sort.Strings(nodes)
	paths := make(map[string][][]string, len(g.Paths))
	for _, n := range nodes {
		var ps [][]string
		for _, p := range g.Paths[n] {
			cp := append([]string{}, p...)
			sort.Strings(cp)
			ps = append(ps, cp)
		}
		sort.Slice(ps, func(i, j int) bool {
			return fmt.Sprint(ps[i]) < fmt.Sprint(ps[j])
		})
		paths[n] = ps
	}
	ts := append([]string{}, targets...)
	sort.Strings(ts)
	pr := append([]string{}, prior...)
	sort.Strings(pr)
	kn := append([]string{}, known...)
	sort.Strings(kn)
	doc, err := json.Marshal(struct {
		Nodes   []string              `json:"nodes"`
		Paths   map[string][][]string `json:"paths"`
		Targets []string              `json:"targets"`
		Prior   []string              `json:"prior"`
		Known   []string              `json:"known"`
	}{Nodes: nodes, Paths: paths, Targets: ts, Prior: pr, Known: kn})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(doc)
	return hex.EncodeToString(sum[:])
}

// independentClosure is the independent closure oracle: a rescan
// fixpoint written directly from the derivation semantics, sharing
// no code with the production closure or its compiled form. Only
// ids mapped to true count as known; false and unknown ids are
// ignored; a path naming a non-node never fires; a path with a
// duplicated member counts that member once.
func independentClosure(g *graph.Graph, known map[string]bool) map[string]bool {
	isNode := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		isNode[n] = true
	}
	out := map[string]bool{}
	for id, v := range known {
		if v && isNode[id] {
			out[id] = true
		}
	}
	for {
		grew := false
		for _, n := range g.Nodes {
			if out[n] {
				continue
			}
			for _, path := range g.Paths[n] {
				seen := map[string]bool{}
				ok := true
				for _, m := range path {
					if seen[m] {
						continue
					}
					seen[m] = true
					if !isNode[m] || !out[m] {
						ok = false
						break
					}
				}
				if ok {
					out[n] = true
					grew = true
					break
				}
			}
		}
		if !grew {
			return out
		}
	}
}

// independentBruteMinFor is the independent exact-optimum oracle:
// subset enumeration by increasing size through the independent
// closure only, sharing no search code with the production solver.
// It refuses graphs above 16 nodes: enumeration is exponential by
// design and this oracle is only ever run on bounded instances.
func independentBruteMinFor(g *graph.Graph, targets, prior []string) ([]string, error) {
	if len(g.Nodes) > 16 {
		return nil, fmt.Errorf("brute-force oracle refuses %d nodes, want at most 16", len(g.Nodes))
	}
	ids := append([]string{}, g.Nodes...)
	sort.Strings(ids)
	isNode := make(map[string]bool, len(ids))
	for _, n := range ids {
		isNode[n] = true
	}
	for _, t := range targets {
		if !isNode[t] {
			return nil, fmt.Errorf("unknown target id: %s", t)
		}
	}
	priorSet := map[string]bool{}
	for _, p := range prior {
		if !isNode[p] {
			return nil, fmt.Errorf("unknown prior id: %s", p)
		}
		priorSet[p] = true
	}
	for size := 0; size <= len(ids); size++ {
		comb := make([]int, size)
		for i := range comb {
			comb[i] = i
		}
		for {
			mem := make([]string, size)
			for i, idx := range comb {
				mem[i] = ids[idx]
			}
			known := make(map[string]bool, len(priorSet)+len(mem))
			for k := range priorSet {
				known[k] = true
			}
			for _, m := range mem {
				known[m] = true
			}
			closed := independentClosure(g, known)
			ok := true
			for _, t := range targets {
				if !closed[t] {
					ok = false
					break
				}
			}
			if ok {
				return mem, nil
			}
			if !nextCombination(comb, len(ids)) {
				break
			}
		}
	}
	return nil, fmt.Errorf("no feasible memorize set for targets %v", targets)
}

// nextCombination advances comb to the next size-combination of
// [0, n) in lexicographic order, reporting false when exhausted.
func nextCombination(comb []int, n int) bool {
	k := len(comb)
	for i := k - 1; i >= 0; i-- {
		if comb[i] < n-k+i {
			comb[i]++
			for j := i + 1; j < k; j++ {
				comb[j] = comb[j-1] + 1
			}
			return true
		}
	}
	return false
}

// independentCoverageCurve is the independent coverage-curve oracle:
// the same greedy replay as the production curve, run through the
// independent closure. Same tie-breaking (largest gain, then
// smallest id), same zero-node contract.
func independentCoverageCurve(g *graph.Graph) []graph.CoveragePoint {
	if len(g.Nodes) == 0 {
		return []graph.CoveragePoint{{K: 0, Fraction: 1.0}}
	}
	mem := map[string]bool{}
	known := independentClosure(g, mem)
	total := float64(len(g.Nodes))
	curve := []graph.CoveragePoint{{K: 0, Fraction: float64(len(known)) / total}}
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
			gain := len(independentClosure(g, trial)) - len(known)
			if gain > bestGain || (gain == bestGain && n < best) {
				best, bestGain = n, gain
			}
		}
		if bestGain <= 0 {
			break
		}
		mem[best] = true
		known = independentClosure(g, mem)
		curve = append(curve, graph.CoveragePoint{
			K:        len(curve),
			Fraction: float64(len(known)) / total,
		})
	}
	return curve
}
