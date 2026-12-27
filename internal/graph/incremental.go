package graph

// Incremental recompute: an editable sheet session that re-evaluates
// only the formulas an edit can affect, with results identical to a
// full recompute.
//
// The static Graph answers questions about a fixed sheet. Editing a
// sheet, learning a formula, or forgetting one used to mean building
// a new graph and recomputing the closure, levels, and witnesses for
// the whole sheet, with no record of what actually changed. Engine
// keeps that state live:
//
//   - the sheet (a private deep copy; edits never touch the
//     caller's sheet),
//   - the known set (prior knowledge),
//   - and the derived state: which formulas are derivable, each
//     formula's level, and one witness path per derived formula.
//
// An edit is transactional. It is validated first, including a
// cycle check on the proposed union graph that names the cycle in
// order, and only then applied. A rejected edit changes nothing:
// sheet, known set, and derived state are exactly as before.
//
// Locality: an edit to formula X can only change the derived state
// of X and the formulas that transitively depend on X, because every
// other formula keeps its paths and every prerequisite it reads is
// outside that cone, so by induction on topological order its state
// is unchanged. Apply evaluates exactly that cone, in topological
// order, and the report lists the evaluated formulas so the claim
// is checkable rather than asserted. Adding a formula evaluates
// only the new formula; removing one that nothing depends on
// evaluates nothing. A no-op edit (learning a known formula,
// replacing paths with identical paths) evaluates nothing.
//
// Exactness: derivability follows the package AND/OR semantics on
// certified paths only, levels follow Levels, and the witness is
// the first satisfied path in the graph's deterministic path order,
// exactly as Witnesses chooses it. After any sequence of edits the
// engine state equals Graph.Closure, Graph.Levels, and
// Graph.Witnesses computed from scratch on the edited sheet and
// known set; the randomized parity test pins that on hundreds of
// edit sequences, including forgetting and path removal, where
// derivability can be lost and an alternative path has to take over.
//
// Unreviewed derivation paths are preserved by path edits: SetPaths
// replaces the certified paths, and paths whose rule is unreviewed
// stay on the formula, still unreviewed, still granting nothing.
// An edit can therefore never silently certify a derivation that
// was waiting for review.
//
// Engine is not safe for concurrent use; one goroutine edits at a
// time, as in the recompute command.

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// EditKind names the kind of one sheet edit.
type EditKind string

const (
	// EditLearn marks a formula as known.
	EditLearn EditKind = "learn"
	// EditForget removes a formula from the known set. Formulas
	// that were derivable only through it stop being derivable
	// unless an alternative path still derives them.
	EditForget EditKind = "forget"
	// EditSetPaths replaces a formula's certified derivation paths.
	// An empty path list makes the formula a root.
	EditSetPaths EditKind = "set-paths"
	// EditAddFormula adds a new formula to the sheet.
	EditAddFormula EditKind = "add-formula"
	// EditRemoveFormula removes a formula that nothing depends on.
	EditRemoveFormula EditKind = "remove-formula"
)

// Edit is one transactional change to an Engine. Build edits with
// Learn, Forget, SetPaths, AddFormula, and RemoveFormula.
type Edit struct {
	Kind    EditKind
	ID      string
	Paths   [][]string
	Formula models.Formula
}

// Learn marks id as known.
func Learn(id string) Edit { return Edit{Kind: EditLearn, ID: id} }

// Forget removes id from the known set.
func Forget(id string) Edit { return Edit{Kind: EditForget, ID: id} }

// SetPaths replaces the certified derivation paths of id. Each path
// is a set of prerequisites that together derive id; the paths are
// alternatives. No paths makes id a root. Unreviewed paths already
// on the formula are preserved and stay unreviewed.
func SetPaths(id string, paths [][]string) Edit {
	return Edit{Kind: EditSetPaths, ID: id, Paths: paths}
}

// AddFormula adds a new formula. Its derivation paths, conceptual
// prerequisites, and derivation rules are validated exactly as
// sheet loading validates them, and every id it references must
// already be on the sheet.
func AddFormula(f models.Formula) Edit {
	return Edit{Kind: EditAddFormula, ID: f.ID, Formula: f}
}

// RemoveFormula removes id from the sheet. It is rejected, naming
// the dependents, while any formula derives from id or lists it as
// a conceptual prerequisite, and while id is in the known set the
// removal also forgets it.
func RemoveFormula(id string) Edit { return Edit{Kind: EditRemoveFormula, ID: id} }

// String describes the edit in the recompute command's grammar.
func (e Edit) String() string {
	switch e.Kind {
	case EditLearn:
		return "learn:" + e.ID
	case EditForget:
		return "forget:" + e.ID
	case EditSetPaths:
		return "paths:" + e.ID + "=" + formatPaths(e.Paths)
	case EditAddFormula:
		if paths := e.Formula.AllPaths(); len(paths) > 0 {
			return "add:" + e.ID + "=" + formatPaths(paths)
		}
		return "add:" + e.ID
	case EditRemoveFormula:
		return "remove:" + e.ID
	default:
		return string(e.Kind) + ":" + e.ID
	}
}

func formatPaths(paths [][]string) string {
	parts := make([]string, len(paths))
	for i, p := range paths {
		parts[i] = strings.Join(p, ",")
	}
	return strings.Join(parts, ";")
}

// RecomputeReport is the record of one applied edit: what was
// evaluated, what changed, and the resulting derivable set.
type RecomputeReport struct {
	Edit string `json:"edit"`
	// Affected lists every formula the edit re-evaluated, in
	// topological order. Formulas outside this list provably kept
	// their state and were not recomputed.
	Affected []string `json:"affected"`
	// Changed lists the formulas whose derivability flipped, in
	// topological order, including a removed formula that was
	// derivable before removal.
	Changed []string `json:"changed"`
	// LevelChanged lists the formulas whose level changed.
	LevelChanged []string `json:"level_changed"`
	// Derivable is the full derivable set after the edit, sorted.
	Derivable []string `json:"derivable"`
	// Known is the known set after the edit, sorted.
	Known []string `json:"known"`
}

// Engine is a live, editable sheet with incrementally maintained
// derivability, levels, and witnesses. See the file comment for
// the locality and exactness contracts.
type Engine struct {
	sheet     *models.Sheet
	known     map[string]bool
	paths     map[string][][]string // certified paths, graph path order
	prereqs   map[string][]string   // union of certified paths, sorted
	children  map[string][]string   // dependents, sorted
	derivable map[string]bool
	level     map[string]int
	witness   map[string][]string
}

// NewEngine builds an engine over a deep copy of sheet, with known
// as the starting known set. The sheet is validated as strictly as
// models.Load validates YAML, so a sheet assembled in code gets the
// same guarantees: unique nameable ids, known dependency ids, no
// self derivation, no duplicated path members or paths, known rule
// statuses, and acyclic conceptual links. A cyclic union graph is
// rejected with a *CycleError naming the cycle in order, and an
// unknown known id is an error, never silently ignored. Duplicate
// known ids collapse, as in PriorView.
func NewEngine(sheet *models.Sheet, known []string) (*Engine, error) {
	if sheet == nil {
		return nil, fmt.Errorf("engine needs a sheet, got nil")
	}
	if len(sheet.Formulas) == 0 {
		return nil, fmt.Errorf("sheet has no formulas")
	}
	cp := sheet.Clone()
	if err := validateSheet(cp); err != nil {
		return nil, err
	}
	e := &Engine{
		sheet:     cp,
		known:     map[string]bool{},
		paths:     map[string][][]string{},
		prereqs:   map[string][]string{},
		children:  map[string][]string{},
		derivable: map[string]bool{},
		level:     map[string]int{},
		witness:   map[string][]string{},
	}
	for _, id := range known {
		if _, err := cp.ByID(id); err != nil {
			return nil, fmt.Errorf("unknown known formula id: %s", id)
		}
		e.known[id] = true
	}
	for i := range cp.Formulas {
		f := &cp.Formulas[i]
		if f.Topic == "" {
			f.Topic = "General"
		}
		for j, t := range f.Tags {
			f.Tags[j] = strings.TrimSpace(t)
		}
		e.setStructure(f.ID, f.CertifiedPaths())
		if e.children[f.ID] == nil {
			e.children[f.ID] = []string{}
		}
	}
	g := New(cp)
	if err := g.AssertAcyclic(); err != nil {
		return nil, err
	}
	// Initial state is one full recompute; every later edit is
	// incremental and parity-tested against this same computation.
	closed := g.Closure(e.known)
	levels, err := g.Levels()
	if err != nil {
		return nil, err
	}
	for _, id := range g.Nodes {
		e.derivable[id] = closed[id]
		e.level[id] = levels[id]
	}
	e.witness = g.Witnesses(e.known)
	return e, nil
}

// validateSheet applies the models.Load validation contract to a
// sheet that may have been assembled in code instead of parsed.
func validateSheet(s *models.Sheet) error {
	ids := map[string]bool{}
	for i := range s.Formulas {
		f := &s.Formulas[i]
		if f.ID == "" {
			return fmt.Errorf("formula %d has no id", i)
		}
		if err := models.ValidateFormulaID(f.ID); err != nil {
			return err
		}
		if ids[f.ID] {
			return fmt.Errorf("duplicate formula id: %s", f.ID)
		}
		ids[f.ID] = true
	}
	for i := range s.Formulas {
		f := &s.Formulas[i]
		if err := validateFormulaLinks(f, ids); err != nil {
			return err
		}
	}
	// Conceptual cycle check on the union of conceptual links,
	// naming the cycle in order. Iterative, like the load check.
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
	for i := range s.Formulas {
		start := s.Formulas[i].ID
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
			node, _ := s.ByID(top.id)
			if top.next >= len(node.ConceptualPrerequisites) {
				color[top.id] = black
				stack = stack[:len(stack)-1]
				path = path[:len(path)-1]
				continue
			}
			dep := node.ConceptualPrerequisites[top.next]
			top.next++
			switch color[dep] {
			case gray:
				idx := 0
				for j, n := range path {
					if n == dep {
						idx = j
						break
					}
				}
				cycle := append(append([]string{}, path[idx:]...), dep)
				return fmt.Errorf("conceptual prerequisite cycle: %s (each formula lists the next as a conceptual prerequisite)", joinCycle(cycle))
			case white:
				color[dep] = gray
				stack = append(stack, frame{id: dep})
				path = append(path, dep)
			}
		}
	}
	return nil
}

// validateFormulaLinks checks one formula's links against the ids
// on the sheet, mirroring models.Load.
func validateFormulaLinks(f *models.Formula, ids map[string]bool) error {
	seenPaths := map[string]bool{}
	for _, path := range f.AllPaths() {
		seen := map[string]bool{}
		for _, dep := range path {
			if dep == f.ID {
				return fmt.Errorf("formula %s derives from itself", f.ID)
			}
			if !ids[dep] {
				return fmt.Errorf("formula %s references unknown id: %s", f.ID, dep)
			}
			if seen[dep] {
				return fmt.Errorf("formula %s lists %s twice in one derivation path", f.ID, dep)
			}
			seen[dep] = true
		}
		members := append([]string{}, path...)
		sort.Strings(members)
		key := strings.Join(members, "\x00")
		if seenPaths[key] {
			return fmt.Errorf("formula %s repeats the derivation path [%s]", f.ID, strings.Join(members, ", "))
		}
		seenPaths[key] = true
	}
	for _, alt := range f.AltDerivesFrom {
		if len(alt) == 0 {
			return fmt.Errorf("formula %s has an empty alternative derivation path", f.ID)
		}
	}
	seenConceptual := map[string]bool{}
	for _, dep := range f.ConceptualPrerequisites {
		if dep == f.ID {
			return fmt.Errorf("formula %s lists itself as a conceptual prerequisite", f.ID)
		}
		if !ids[dep] {
			return fmt.Errorf("formula %s references unknown id: %s", f.ID, dep)
		}
		if seenConceptual[dep] {
			return fmt.Errorf("formula %s lists %s twice as a conceptual prerequisite", f.ID, dep)
		}
		seenConceptual[dep] = true
	}
	if n := len(f.AllPaths()); len(f.DerivationRules) > n {
		return fmt.Errorf("formula %s has derivation rule %d with no matching derivation path", f.ID, n)
	}
	for _, rule := range f.DerivationRules {
		switch rule.Status {
		case "", models.StatusReviewed, models.StatusUnreviewed:
		default:
			return fmt.Errorf("formula %s has invalid derivation rule status: %q", f.ID, rule.Status)
		}
	}
	seenTags := map[string]bool{}
	for _, t := range f.Tags {
		t = strings.TrimSpace(t)
		if t == "" {
			return fmt.Errorf("formula %s has an empty tag", f.ID)
		}
		if seenTags[t] {
			return fmt.Errorf("formula %s repeats the tag %q", f.ID, t)
		}
		seenTags[t] = true
	}
	return f.ValidateAcquisitionCost()
}

// normalizePaths copies paths into graph path order: members
// sorted, paths sorted by length then lexicographically.
func normalizePaths(paths [][]string) [][]string {
	out := make([][]string, 0, len(paths))
	for _, p := range paths {
		members := append([]string{}, p...)
		sort.Strings(members)
		out = append(out, members)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) < len(out[j])
		}
		for k := range out[i] {
			if out[i][k] != out[j][k] {
				return out[i][k] < out[j][k]
			}
		}
		return false
	})
	return out
}

func pathsEqual(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}

// setStructure records the certified paths of id and rebuilds the
// union prerequisite list and the dependent edges from them. Only
// edges touching id are touched.
func (e *Engine) setStructure(id string, certified [][]string) {
	for _, p := range e.prereqs[id] {
		e.children[p] = removeString(e.children[p], id)
	}
	paths := normalizePaths(certified)
	e.paths[id] = paths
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
	e.prereqs[id] = deps
	for _, p := range deps {
		e.children[p] = insertString(e.children[p], id)
	}
}

func removeString(list []string, s string) []string {
	out := list[:0]
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}

func insertString(list []string, s string) []string {
	i := sort.SearchStrings(list, s)
	if i < len(list) && list[i] == s {
		return list
	}
	list = append(list, "")
	copy(list[i+1:], list[i:])
	list[i] = s
	return list
}

// Sheet returns a deep copy of the current sheet.
func (e *Engine) Sheet() *models.Sheet { return e.sheet.Clone() }

// Graph builds a fresh static graph over the current sheet, for
// questions the engine does not maintain incrementally, such as
// leverage rankings and memorize sets.
func (e *Engine) Graph() *Graph { return New(e.sheet.Clone()) }

// Known returns the known set, sorted.
func (e *Engine) Known() []string {
	out := make([]string, 0, len(e.known))
	for id := range e.known {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Derivable returns the derivable set, sorted. It always equals
// Graph.Closure over the current sheet and known set.
func (e *Engine) Derivable() []string {
	var out []string
	for id, ok := range e.derivable {
		if ok {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	if out == nil {
		out = []string{}
	}
	return out
}

// IsDerivable reports whether id is currently derivable.
func (e *Engine) IsDerivable(id string) bool { return e.derivable[id] }

// Level returns the current level of id, as Graph.Levels computes
// it, and whether id is on the sheet.
func (e *Engine) Level(id string) (int, bool) {
	l, ok := e.level[id]
	return l, ok
}

// Witness returns the witness path for a derived formula: one
// satisfied certified path, chosen as Graph.Witnesses chooses it.
// Known and underivable formulas have no witness.
func (e *Engine) Witness(id string) ([]string, bool) {
	w, ok := e.witness[id]
	if !ok {
		return nil, false
	}
	return append([]string{}, w...), true
}

// descendants returns id plus every formula that transitively
// depends on it: the cone an edit to id can affect.
func (e *Engine) cone(id string) map[string]bool {
	seen := map[string]bool{id: true}
	stack := []string{id}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, v := range e.children[u] {
			if !seen[v] {
				seen[v] = true
				stack = append(stack, v)
			}
		}
	}
	return seen
}

// topoCone orders a cone topologically, reading prerequisite edges
// inside the cone. Prerequisites outside the cone are already
// evaluated and do not constrain the order. Tie-breaking matches
// TopoOrder: sorted initial ready queue, then readiness order.
func (e *Engine) topoCone(cone map[string]bool) []string {
	indeg := map[string]int{}
	for id := range cone {
		n := 0
		for _, p := range e.prereqs[id] {
			if cone[p] {
				n++
			}
		}
		indeg[id] = n
	}
	var queue []string
	for id := range cone {
		if indeg[id] == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	order := make([]string, 0, len(cone))
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		order = append(order, u)
		for _, v := range e.children[u] {
			if !cone[v] {
				continue
			}
			indeg[v]--
			if indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	return order
}

// evaluate recomputes one formula's derived state from the current
// state of its prerequisites, which topological order guarantees
// are already final.
func (e *Engine) evaluate(id string) {
	derivable := e.known[id]
	var witness []string
	if !derivable {
		for _, path := range e.paths[id] {
			ok := true
			for _, m := range path {
				if !e.derivable[m] {
					ok = false
					break
				}
			}
			if ok {
				derivable = true
				witness = append([]string{}, path...)
				break
			}
		}
	}
	e.derivable[id] = derivable
	if witness != nil {
		e.witness[id] = witness
	} else {
		delete(e.witness, id)
	}
	if len(e.prereqs[id]) == 0 {
		e.level[id] = 0
		return
	}
	mx := 0
	for _, p := range e.prereqs[id] {
		if e.level[p]+1 > mx {
			mx = e.level[p] + 1
		}
	}
	e.level[id] = mx
}

// Apply validates and applies one edit transactionally, evaluates
// only the affected cone, and reports what was evaluated and what
// changed. A rejected edit returns an error and changes nothing.
func (e *Engine) Apply(edit Edit) (RecomputeReport, error) {
	switch edit.Kind {
	case EditLearn, EditForget:
		return e.applyKnown(edit)
	case EditSetPaths:
		return e.applySetPaths(edit)
	case EditAddFormula:
		return e.applyAdd(edit)
	case EditRemoveFormula:
		return e.applyRemove(edit)
	default:
		return RecomputeReport{}, fmt.Errorf("unknown edit kind %q", edit.Kind)
	}
}

func (e *Engine) report(edit Edit, affected, changed, levelChanged []string) RecomputeReport {
	if affected == nil {
		affected = []string{}
	}
	if changed == nil {
		changed = []string{}
	}
	if levelChanged == nil {
		levelChanged = []string{}
	}
	return RecomputeReport{
		Edit:         edit.String(),
		Affected:     affected,
		Changed:      changed,
		LevelChanged: levelChanged,
		Derivable:    e.Derivable(),
		Known:        e.Known(),
	}
}

// evaluateCone evaluates the cone in topological order and diffs
// the result against the state captured in before.
func (e *Engine) evaluateCone(edit Edit, cone map[string]bool) RecomputeReport {
	order := e.topoCone(cone)
	beforeDerivable := map[string]bool{}
	beforeLevel := map[string]int{}
	for _, id := range order {
		beforeDerivable[id] = e.derivable[id]
		beforeLevel[id] = e.level[id]
	}
	for _, id := range order {
		e.evaluate(id)
	}
	var changed, levelChanged []string
	for _, id := range order {
		if e.derivable[id] != beforeDerivable[id] {
			changed = append(changed, id)
		}
		if e.level[id] != beforeLevel[id] {
			levelChanged = append(levelChanged, id)
		}
	}
	return e.report(edit, order, changed, levelChanged)
}

func (e *Engine) applyKnown(edit Edit) (RecomputeReport, error) {
	if _, err := e.sheet.ByID(edit.ID); err != nil {
		return RecomputeReport{}, fmt.Errorf("unknown formula id: %s", edit.ID)
	}
	want := edit.Kind == EditLearn
	if e.known[edit.ID] == want {
		return e.report(edit, nil, nil, nil), nil
	}
	if want {
		e.known[edit.ID] = true
	} else {
		delete(e.known, edit.ID)
	}
	return e.evaluateCone(edit, e.cone(edit.ID)), nil
}

// validateNewPaths checks proposed certified paths for id against
// the current sheet, mirroring load validation.
func (e *Engine) validateNewPaths(id string, paths [][]string) error {
	seenPaths := map[string]bool{}
	for _, path := range paths {
		if len(path) == 0 {
			return fmt.Errorf("formula %s has an empty derivation path; pass no paths to make it a root", id)
		}
		seen := map[string]bool{}
		for _, dep := range path {
			if dep == id {
				return fmt.Errorf("formula %s derives from itself", id)
			}
			if _, err := e.sheet.ByID(dep); err != nil {
				return fmt.Errorf("formula %s references unknown id: %s", id, dep)
			}
			if seen[dep] {
				return fmt.Errorf("formula %s lists %s twice in one derivation path", id, dep)
			}
			seen[dep] = true
		}
		members := append([]string{}, path...)
		sort.Strings(members)
		key := strings.Join(members, "\x00")
		if seenPaths[key] {
			return fmt.Errorf("formula %s repeats the derivation path [%s]", id, strings.Join(members, ", "))
		}
		seenPaths[key] = true
	}
	return nil
}

// cycleThrough reports the cycle that making id derive from the
// given prerequisites would close, or nil. The new edges run from
// each prerequisite to id, so a cycle exists exactly when some
// prerequisite already depends on id, and the cycle is that
// prerequisite, then the dependency chain back to id, then the
// prerequisite again. The chain is found by breadth-first search
// over dependents, so the reported cycle is a shortest one and
// deterministic: prerequisites and children are visited in sorted
// order.
func (e *Engine) cycleThrough(id string, prereqs []string) []string {
	cone := e.cone(id)
	var start string
	for _, p := range prereqs {
		if cone[p] {
			start = p
			break
		}
	}
	if start == "" {
		return nil
	}
	// Breadth-first search from id over dependents to start.
	parent := map[string]string{id: ""}
	queue := []string{id}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		if u == start {
			break
		}
		for _, v := range e.children[u] {
			if _, seen := parent[v]; !seen {
				parent[v] = u
				queue = append(queue, v)
			}
		}
	}
	var chain []string
	for cur := start; cur != ""; cur = parent[cur] {
		chain = append(chain, cur)
	}
	// chain runs start back to id; the cycle in arrow order is
	// start -> ... -> id -> start, where each arrow after the
	// first is a prerequisite edge and the closing arrow is the
	// proposed one.
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	// chain is id -> ... -> start along prerequisite edges, and
	// the proposed edge start -> id closes the loop.
	return append(chain, id)
}

func (e *Engine) applySetPaths(edit Edit) (RecomputeReport, error) {
	f, err := e.sheet.ByID(edit.ID)
	if err != nil {
		return RecomputeReport{}, fmt.Errorf("unknown formula id: %s", edit.ID)
	}
	if err := e.validateNewPaths(edit.ID, edit.Paths); err != nil {
		return RecomputeReport{}, err
	}
	normalized := normalizePaths(edit.Paths)
	edit.Paths = normalized
	if pathsEqual(normalized, e.paths[edit.ID]) {
		return e.report(edit, nil, nil, nil), nil
	}
	union := map[string]bool{}
	for _, p := range normalized {
		for _, m := range p {
			union[m] = true
		}
	}
	prereqs := make([]string, 0, len(union))
	for m := range union {
		prereqs = append(prereqs, m)
	}
	sort.Strings(prereqs)
	if cycle := e.cycleThrough(edit.ID, prereqs); cycle != nil {
		return RecomputeReport{}, &CycleError{Cycle: cycle}
	}
	// A new certified path identical to a preserved unreviewed
	// path would leave the sheet holding the same path twice,
	// which sheet loading rejects. Refuse it and point at the
	// real fix: review the unreviewed path.
	for _, u := range f.UncertifiedPaths() {
		sorted := append([]string{}, u...)
		sort.Strings(sorted)
		for _, p := range normalized {
			if reflect.DeepEqual(p, sorted) {
				return RecomputeReport{}, fmt.Errorf("formula %s already has the derivation path [%s] under review; review that path instead of restating it as certified", edit.ID, strings.Join(sorted, ", "))
			}
		}
	}
	// Preserve unreviewed paths and their rules exactly; only the
	// certified paths are replaced.
	type unreviewedPath struct {
		path []string
		rule models.DerivationRule
	}
	var unreviewed []unreviewedPath
	for i, p := range f.AllPaths() {
		if !f.RuleFor(i).Certified() {
			unreviewed = append(unreviewed, unreviewedPath{path: p, rule: f.RuleFor(i)})
		}
	}
	var allPaths [][]string
	var rules []models.DerivationRule
	for _, p := range normalized {
		allPaths = append(allPaths, append([]string{}, p...))
		rules = append(rules, models.DerivationRule{})
	}
	for _, u := range unreviewed {
		allPaths = append(allPaths, u.path)
		rules = append(rules, u.rule)
	}
	// Trim trailing zero rules so a formula with no unreviewed
	// paths keeps the plain pre-typing shape.
	for len(rules) > 0 && rules[len(rules)-1] == (models.DerivationRule{}) {
		rules = rules[:len(rules)-1]
	}
	if len(allPaths) == 0 {
		f.DerivesFrom = nil
		f.AltDerivesFrom = nil
	} else {
		f.DerivesFrom = allPaths[0]
		f.AltDerivesFrom = allPaths[1:]
	}
	f.DerivationRules = rules
	e.setStructure(edit.ID, normalized)
	return e.evaluateCone(edit, e.cone(edit.ID)), nil
}

func (e *Engine) applyAdd(edit Edit) (RecomputeReport, error) {
	f := edit.Formula
	if err := models.ValidateFormulaID(f.ID); err != nil {
		return RecomputeReport{}, err
	}
	if _, err := e.sheet.ByID(f.ID); err == nil {
		return RecomputeReport{}, fmt.Errorf("duplicate formula id: %s", f.ID)
	}
	ids := map[string]bool{f.ID: true}
	for i := range e.sheet.Formulas {
		ids[e.sheet.Formulas[i].ID] = true
	}
	if err := validateFormulaLinks(&f, ids); err != nil {
		return RecomputeReport{}, err
	}
	// A new formula cannot close a derivation or conceptual cycle:
	// nothing on the sheet references it yet, and self references
	// are rejected above.
	if f.Topic == "" {
		f.Topic = "General"
	}
	for j, t := range f.Tags {
		f.Tags[j] = strings.TrimSpace(t)
	}
	// Deep copy the formula so later caller mutation cannot reach
	// into the engine.
	holder := &models.Sheet{Formulas: []models.Formula{f}}
	f = holder.Clone().Formulas[0]
	e.sheet.Formulas = append(e.sheet.Formulas, f)
	e.sheet = e.sheet.Clone() // rebuild the id index over the new slice
	e.children[f.ID] = []string{}
	e.setStructure(f.ID, f.CertifiedPaths())
	return e.evaluateCone(edit, map[string]bool{f.ID: true}), nil
}

func (e *Engine) applyRemove(edit Edit) (RecomputeReport, error) {
	if _, err := e.sheet.ByID(edit.ID); err != nil {
		return RecomputeReport{}, fmt.Errorf("unknown formula id: %s", edit.ID)
	}
	var dependents []string
	dependents = append(dependents, e.children[edit.ID]...)
	for i := range e.sheet.Formulas {
		other := &e.sheet.Formulas[i]
		for _, dep := range other.ConceptualPrerequisites {
			if dep == edit.ID {
				dependents = append(dependents, other.ID+" (conceptual)")
			}
		}
		// An unreviewed path still references the formula; removing
		// it would leave a dangling reference on the sheet.
		for _, path := range other.UncertifiedPaths() {
			for _, dep := range path {
				if dep == edit.ID {
					dependents = append(dependents, other.ID+" (unreviewed path)")
				}
			}
		}
	}
	if len(dependents) > 0 {
		sort.Strings(dependents)
		return RecomputeReport{}, fmt.Errorf("cannot remove %s: still referenced by %s", edit.ID, strings.Join(dependents, ", "))
	}
	if len(e.sheet.Formulas) == 1 {
		return RecomputeReport{}, fmt.Errorf("cannot remove %s: a sheet needs at least one formula", edit.ID)
	}
	wasDerivable := e.derivable[edit.ID]
	e.setStructure(edit.ID, nil)
	delete(e.paths, edit.ID)
	delete(e.prereqs, edit.ID)
	delete(e.children, edit.ID)
	delete(e.known, edit.ID)
	delete(e.derivable, edit.ID)
	delete(e.level, edit.ID)
	delete(e.witness, edit.ID)
	kept := e.sheet.Formulas[:0]
	for _, f := range e.sheet.Formulas {
		if f.ID != edit.ID {
			kept = append(kept, f)
		}
	}
	e.sheet.Formulas = kept
	e.sheet = e.sheet.Clone()
	var changed []string
	if wasDerivable {
		changed = []string{edit.ID}
	}
	return e.report(edit, nil, changed, nil), nil
}
