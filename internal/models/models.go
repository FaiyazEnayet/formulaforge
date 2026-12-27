// Package models defines the Formula and Sheet data model and loads
// sheet YAML files: the sheets embedded into the binary via
// go:embed, and a student's own sheet file named by path.
package models

import (
	"bytes"
	"embed"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

//go:embed sheets/*.yaml
var sheetsFS embed.FS

// Formula is a single named mathematical result with LaTeX source and
// derivation links to other formulas. DerivesFrom is the primary way to
// derive it: every listed prerequisite is needed. Each AltDerivesFrom
// entry is an alternative prerequisite set that also suffices on its own.
//
// Relationships are typed. ConceptualPrerequisites are pedagogical
// links ("worth learning first"): they stay navigable, but they never
// grant derivability, so a conceptual edge alone can never put a
// formula in Closure. DerivationRules certify the derivation paths:
// each rule states the derivation, cites a reference, and records
// its assumptions. A rule with status "unreviewed" is not a proof
// claim: its path never enters Closure or optimization, and
// renderers must not present it as proven. Rules align positionally
// with the paths: rule 0 covers DerivesFrom, rule 1 covers the first
// AltDerivesFrom entry, and so on. A path with no rule is certified
// by default, so sheets written before typed relationships keep
// their existing semantics.
//
// The provenance fields (Source, Conditions, Notation, Units) carry the
// catalog audit contract defined in docs/catalog-audit-contract.md and
// checked by internal/validate: where the result comes from, the
// conditions it holds under, what its symbols mean, and its unit
// signature where relevant. They are optional in the schema while the
// audit rolls out; the audit reports every formula that lacks them.
type Formula struct {
	ID                      string           `yaml:"id"`
	Name                    string           `yaml:"name"`
	Topic                   string           `yaml:"topic"`
	Latex                   string           `yaml:"latex"`
	Description             string           `yaml:"description"`
	Tags                    []string         `yaml:"tags"`
	DerivesFrom             []string         `yaml:"derives_from"`
	AltDerivesFrom          [][]string       `yaml:"alt_derives_from"`
	ConceptualPrerequisites []string         `yaml:"conceptual_prerequisites"`
	DerivationRules         []DerivationRule `yaml:"derivation_rules"`
	Source                  string           `yaml:"source,omitempty"`
	Conditions              string           `yaml:"conditions,omitempty"`
	Notation                string           `yaml:"notation,omitempty"`
	Units                   string           `yaml:"units,omitempty"`

	// AcquisitionCost is an optional documented planning number:
	// what acquiring this formula is expected to cost, in whatever
	// unit AcquisitionCostNote states. It is user-supplied or
	// empirical, never a claim about true learning difficulty, and
	// nothing reads it unless a cost-aware plan is requested.
	// Load validates the trio together: a cost needs a source of
	// "user-supplied" or "empirical" and a note, and a source or
	// note without a cost is rejected.
	AcquisitionCost       *float64 `yaml:"acquisition_cost,omitempty"`
	AcquisitionCostSource string   `yaml:"acquisition_cost_source,omitempty"`
	AcquisitionCostNote   string   `yaml:"acquisition_cost_note,omitempty"`
}

// DerivationRule is the certified statement of one derivation path:
// what the rule says, where it comes from, what it assumes, and
// whether it has been independently reviewed.
type DerivationRule struct {
	Statement   string `yaml:"statement,omitempty"`
	Reference   string `yaml:"reference,omitempty"`
	Assumptions string `yaml:"assumptions,omitempty"`
	Status      string `yaml:"status,omitempty"`
}

// Derivation rule status values.
const (
	// StatusReviewed marks a derivation rule as independently
	// reviewed: its path is a certified sufficient derivation.
	StatusReviewed = "reviewed"
	// StatusUnreviewed marks a derivation rule as not yet reviewed:
	// its path is not a proof claim and never enters Closure or
	// optimization.
	StatusUnreviewed = "unreviewed"
)

// Certified reports whether the rule counts as a reviewed sufficient
// derivation. Load rejects unknown statuses, so in practice a
// certified rule has status "" or "reviewed".
func (r DerivationRule) Certified() bool {
	return r.Status != StatusUnreviewed
}

// AllPaths returns every derivation path in order: the primary path
// when non-empty, then each alternative path. Each path is a copy.
func (f *Formula) AllPaths() [][]string {
	var paths [][]string
	if len(f.DerivesFrom) > 0 {
		paths = append(paths, append([]string{}, f.DerivesFrom...))
	}
	for _, alt := range f.AltDerivesFrom {
		paths = append(paths, append([]string{}, alt...))
	}
	return paths
}

// RuleFor returns the derivation rule for the i-th derivation path
// (0 is the primary path, 1 and up are the alternatives in order). A
// path with no rule carries the zero rule, which is certified.
func (f *Formula) RuleFor(i int) DerivationRule {
	if i < 0 || i >= len(f.DerivationRules) {
		return DerivationRule{}
	}
	return f.DerivationRules[i]
}

// CertifiedPaths returns the derivation paths whose rule is certified
// (reviewed), primary first, then alternatives in order. Each path is
// a copy; callers may sort or mutate it freely.
func (f *Formula) CertifiedPaths() [][]string {
	var out [][]string
	for i, p := range f.AllPaths() {
		if f.RuleFor(i).Certified() {
			out = append(out, p)
		}
	}
	return out
}

// UncertifiedPaths returns the derivation paths whose rule status is
// "unreviewed", primary first, then alternatives in order.
func (f *Formula) UncertifiedPaths() [][]string {
	var out [][]string
	for i, p := range f.AllPaths() {
		if !f.RuleFor(i).Certified() {
			out = append(out, p)
		}
	}
	return out
}

// HasUnreviewedDerivation reports whether any derivation path of the
// formula is unreviewed.
func (f *Formula) HasUnreviewedDerivation() bool {
	return len(f.UncertifiedPaths()) > 0
}

// CertifiedPrimary returns the primary derivation path when it is
// certified, or nil when the primary path is absent or unreviewed.
func (f *Formula) CertifiedPrimary() []string {
	if len(f.DerivesFrom) == 0 || !f.RuleFor(0).Certified() {
		return nil
	}
	return append([]string{}, f.DerivesFrom...)
}

// UncertifiedMembers returns the sorted union of the members of the
// formula's unreviewed derivation paths.
func (f *Formula) UncertifiedMembers() []string {
	union := map[string]bool{}
	for _, p := range f.UncertifiedPaths() {
		for _, m := range p {
			union[m] = true
		}
	}
	out := make([]string, 0, len(union))
	for m := range union {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// Sheet is a course's full formula collection.
type Sheet struct {
	Course      string    `yaml:"course"`
	Title       string    `yaml:"title"`
	Description string    `yaml:"description"`
	Formulas    []Formula `yaml:"formulas"`

	byID map[string]*Formula
}

// ByID returns the formula with the given id, or an error.
func (s *Sheet) ByID(id string) (*Formula, error) {
	f, ok := s.byID[id]
	if !ok {
		return nil, fmt.Errorf("unknown formula id: %s", id)
	}
	return f, nil
}

// DerivationExplanation is the shared read-only explanation of how
// one formula can be derived. Every question generator, renderer,
// and exporter reads the same object, so the AND/OR semantics agree
// everywhere: Paths is the list of alternative conjunctive paths
// (certified only, primary first), each path a set of formulas that
// together suffice; UncertifiedPaths lists the paths whose rule is
// still under review, which are never presented as proven;
// ConceptLinks lists the conceptual prerequisites separately, as
// ideas worth learning first, never as derivation. IsRoot is true
// only when the formula has no derivation path at all, certified or
// not, so a formula whose only paths are alternatives is never
// described as a root. All lists are copies; mutating them cannot
// change the sheet.
type DerivationExplanation struct {
	Paths            [][]string
	UncertifiedPaths [][]string
	ConceptLinks     []string
	IsRoot           bool
}

// DerivationExplanation builds the shared explanation for a formula.
func (s *Sheet) DerivationExplanation(f *Formula) DerivationExplanation {
	paths := f.CertifiedPaths()
	if paths == nil {
		paths = [][]string{}
	}
	unrev := f.UncertifiedPaths()
	if unrev == nil {
		unrev = [][]string{}
	}
	links := append([]string{}, f.ConceptualPrerequisites...)
	sort.Strings(links)
	if links == nil {
		links = []string{}
	}
	return DerivationExplanation{
		Paths:            paths,
		UncertifiedPaths: unrev,
		ConceptLinks:     links,
		IsRoot:           len(f.AllPaths()) == 0,
	}
}

// Names maps formula ids to display names, falling back to the id
// itself when a formula is not on the sheet.
func (s *Sheet) Names(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if f, err := s.ByID(id); err == nil {
			out = append(out, f.Name)
		} else {
			out = append(out, id)
		}
	}
	return out
}

// DerivationDisplay splits a formula's derivation into display
// names: the first certified path (the "Builds on" line) and the
// members of its unreviewed paths (the "under review" line). Names
// come from the sheet; an id with no formula on the sheet (impossible
// on a loaded sheet) falls back to the id itself.
//
// It is a convenience view over DerivationExplanation for callers
// that only need the first path; renderers that show alternatives
// use DerivationExplanation directly so no path is hidden.
func (s *Sheet) DerivationDisplay(f *Formula) (certified, unreviewed []string) {
	expl := s.DerivationExplanation(f)
	if len(expl.Paths) > 0 {
		certified = s.Names(expl.Paths[0])
	}
	seen := map[string]bool{}
	for _, p := range expl.UncertifiedPaths {
		for _, id := range p {
			if !seen[id] {
				seen[id] = true
				unreviewed = append(unreviewed, id)
			}
		}
	}
	sort.Strings(unreviewed)
	unreviewed = s.Names(unreviewed)
	return certified, unreviewed
}

// IDs returns all formula ids in sheet order.
func (s *Sheet) IDs() []string {
	ids := make([]string, 0, len(s.Formulas))
	for i := range s.Formulas {
		ids = append(ids, s.Formulas[i].ID)
	}
	return ids
}

// ValidateFormulaID reports whether id can name a formula. An id is
// how every command line spec addresses a formula (comma separated
// prior and target lists, and the recompute edit grammar), so an id
// containing whitespace or one of the spec separators , ; : = would
// load from YAML and then be impossible to name, or worse, silently
// parse as two ids. Such ids are rejected at load instead. Other
// punctuation, such as the dot in a section numbered id like 3.2,
// stays allowed.
func ValidateFormulaID(id string) error {
	if id == "" {
		return fmt.Errorf("formula id is empty")
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(",;:=", r) {
			return fmt.Errorf("formula id %q contains %q, which command line specs use as a separator; rename the formula without whitespace or , ; : =", id, r)
		}
	}
	return nil
}

// Clone returns a deep copy of the sheet: every formula and every
// slice inside it is copied, and the copy's id index points at the
// copy's formulas. Editing the clone never changes the original.
// A nil sheet clones to nil.
func (s *Sheet) Clone() *Sheet {
	if s == nil {
		return nil
	}
	out := &Sheet{
		Course:      s.Course,
		Title:       s.Title,
		Description: s.Description,
		byID:        map[string]*Formula{},
	}
	for _, f := range s.Formulas {
		c := f
		c.Tags = append([]string(nil), f.Tags...)
		c.DerivesFrom = append([]string(nil), f.DerivesFrom...)
		if f.AltDerivesFrom != nil {
			c.AltDerivesFrom = make([][]string, len(f.AltDerivesFrom))
			for i, alt := range f.AltDerivesFrom {
				c.AltDerivesFrom[i] = append([]string(nil), alt...)
			}
		}
		c.ConceptualPrerequisites = append([]string(nil), f.ConceptualPrerequisites...)
		c.DerivationRules = append([]DerivationRule(nil), f.DerivationRules...)
		if f.AcquisitionCost != nil {
			cost := *f.AcquisitionCost
			c.AcquisitionCost = &cost
		}
		out.Formulas = append(out.Formulas, c)
	}
	for i := range out.Formulas {
		out.byID[out.Formulas[i].ID] = &out.Formulas[i]
	}
	return out
}

// Topics returns topics in first-appearance order.
func (s *Sheet) Topics() []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range s.Formulas {
		t := f.Topic
		if t == "" {
			t = "General"
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

type rawSheet struct {
	Course      string    `yaml:"course"`
	Title       string    `yaml:"title"`
	Description string    `yaml:"description"`
	Formulas    []Formula `yaml:"formulas"`
}

// Load parses and validates sheet YAML data.
//
// Validation contract: malformed YAML is a parse error, and so is any
// unknown field (a typo must not silently drop a derivation); a file
// holding more than one YAML document is rejected, because decoding
// only the first would silently drop every formula in the rest; a sheet
// with no formulas is rejected ("sheet has no formulas"); every formula
// needs a non-empty, unique id that command line specs can name (see
// ValidateFormulaID); every dependency id must exist on the
// sheet; a formula may not derive from itself; alternative derivation
// paths must be non-empty; no derivation path may list a member
// twice, no two derivation paths of one formula may hold the same
// member set, and conceptual prerequisites and tags may not repeat.
// Duplicates are rejected rather than silently deduplicated, because
// a repeated member is almost always a mistyped second member, and
// quietly dropping it would change what the sheet claims. Conceptual
// prerequisites must also exist on
// the sheet, a formula may not list itself as one, and the conceptual
// links must be acyclic. Every derivation rule needs a matching
// derivation path and a known status ("reviewed" or "unreviewed";
// empty means reviewed). Valid input produces a deterministic error
// or a usable sheet, never a partial one.
func Load(data []byte) (*Sheet, error) {
	var raw rawSheet
	// Strict decoding: an unknown field is rejected instead of
	// silently dropped, so a typo like derives_form cannot quietly
	// erase a derivation. Empty input decodes as an empty sheet,
	// which the formula check below rejects.
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil && err != io.EOF {
		return nil, fmt.Errorf("parse sheet: %w", err)
	} else if err == nil {
		// A sheet is one document. Anything with content after it,
		// typically a second document behind a --- separator, must
		// be refused rather than dropped: decoding only the first
		// document would silently lose every formula in the rest
		// from stats, exports, and practice. An empty trailing
		// document (a bare ---, comments, or the ... end marker)
		// carries nothing and stays accepted.
		for {
			var extra any
			err := dec.Decode(&extra)
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("parse sheet: %w", err)
			}
			if extra != nil {
				return nil, fmt.Errorf("parse sheet: file holds more than one YAML document; a sheet is a single document, so merge the formulas into one")
			}
		}
	}
	s := &Sheet{
		Course:      raw.Course,
		Title:       raw.Title,
		Description: raw.Description,
		Formulas:    raw.Formulas,
		byID:        map[string]*Formula{},
	}
	if len(s.Formulas) == 0 {
		return nil, fmt.Errorf("sheet has no formulas")
	}
	for i := range s.Formulas {
		f := &s.Formulas[i]
		if f.ID == "" {
			return nil, fmt.Errorf("formula %d has no id", i)
		}
		if err := ValidateFormulaID(f.ID); err != nil {
			return nil, err
		}
		if _, dup := s.byID[f.ID]; dup {
			return nil, fmt.Errorf("duplicate formula id: %s", f.ID)
		}
		if f.Topic == "" {
			f.Topic = "General"
		}
		s.byID[f.ID] = f
	}
	for i := range s.Formulas {
		f := &s.Formulas[i]
		checkDep := func(dep string) error {
			if dep == f.ID {
				return fmt.Errorf("formula %s derives from itself", f.ID)
			}
			if _, ok := s.byID[dep]; !ok {
				return fmt.Errorf("formula %s references unknown id: %s", f.ID, dep)
			}
			return nil
		}
		// Derivation paths are sets. A member listed twice, or two
		// paths holding the same member set, is rejected: the graph
		// layer would otherwise store the duplicate, witnesses would
		// cite a prerequisite twice, and a mistyped second member
		// would vanish without a trace.
		seenPaths := map[string]bool{}
		for _, path := range f.AllPaths() {
			seenMembers := map[string]bool{}
			for _, dep := range path {
				if err := checkDep(dep); err != nil {
					return nil, err
				}
				if seenMembers[dep] {
					return nil, fmt.Errorf("formula %s lists %s twice in one derivation path", f.ID, dep)
				}
				seenMembers[dep] = true
			}
			members := append([]string{}, path...)
			sort.Strings(members)
			key := strings.Join(members, "\x00")
			if seenPaths[key] {
				return nil, fmt.Errorf("formula %s repeats the derivation path [%s]", f.ID, strings.Join(members, ", "))
			}
			seenPaths[key] = true
		}
		for _, alt := range f.AltDerivesFrom {
			if len(alt) == 0 {
				return nil, fmt.Errorf("formula %s has an empty alternative derivation path", f.ID)
			}
		}
		seenConceptual := map[string]bool{}
		for _, dep := range f.ConceptualPrerequisites {
			if dep == f.ID {
				return nil, fmt.Errorf("formula %s lists itself as a conceptual prerequisite", f.ID)
			}
			if _, ok := s.byID[dep]; !ok {
				return nil, fmt.Errorf("formula %s references unknown id: %s", f.ID, dep)
			}
			if seenConceptual[dep] {
				return nil, fmt.Errorf("formula %s lists %s twice as a conceptual prerequisite", f.ID, dep)
			}
			seenConceptual[dep] = true
		}
		if n := len(f.AllPaths()); len(f.DerivationRules) > n {
			return nil, fmt.Errorf("formula %s has derivation rule %d with no matching derivation path", f.ID, n)
		}
		for _, rule := range f.DerivationRules {
			switch rule.Status {
			case "", StatusReviewed, StatusUnreviewed:
			default:
				return nil, fmt.Errorf("formula %s has invalid derivation rule status: %q", f.ID, rule.Status)
			}
		}
		if err := checkAcquisitionCost(f); err != nil {
			return nil, err
		}
		// Normalize tags, rejecting empty and repeated ones: a tag
		// that trims to nothing, or the same tag twice, is a typo
		// that search and filters would otherwise carry silently.
		seenTags := map[string]bool{}
		for j, t := range f.Tags {
			f.Tags[j] = strings.TrimSpace(t)
			if f.Tags[j] == "" {
				return nil, fmt.Errorf("formula %s has an empty tag", f.ID)
			}
			if seenTags[f.Tags[j]] {
				return nil, fmt.Errorf("formula %s repeats the tag %q", f.ID, f.Tags[j])
			}
			seenTags[f.Tags[j]] = true
		}
	}
	if err := checkConceptualCycle(s); err != nil {
		return nil, err
	}
	return s, nil
}

// Acquisition cost sources accepted on sheet formulas. A cost is a
// documented planning number, so its origin is always one of these
// two; anything else would read as a difficulty claim the sheet
// cannot support.
const (
	AcquisitionCostUserSupplied = "user-supplied"
	AcquisitionCostEmpirical    = "empirical"
)

// ValidateAcquisitionCost checks the formula's optional acquisition
// cost trio, under the same contract Load enforces. It lets code
// that assembles formulas directly, such as the incremental
// recompute engine, apply the identical validation.
func (f *Formula) ValidateAcquisitionCost() error {
	return checkAcquisitionCost(f)
}

// checkAcquisitionCost validates one formula's optional acquisition
// cost trio: a present cost is nonnegative and finite with a known
// source and a note; a source or note without a cost is rejected
// instead of silently ignored.
func checkAcquisitionCost(f *Formula) error {
	if f.AcquisitionCost == nil {
		if f.AcquisitionCostSource != "" || strings.TrimSpace(f.AcquisitionCostNote) != "" {
			return fmt.Errorf("formula %s states an acquisition cost source or note without a cost", f.ID)
		}
		return nil
	}
	c := *f.AcquisitionCost
	if math.IsNaN(c) || math.IsInf(c, 0) || c < 0 {
		return fmt.Errorf("formula %s acquisition cost is %v, want a nonnegative finite number", f.ID, c)
	}
	switch f.AcquisitionCostSource {
	case AcquisitionCostUserSupplied, AcquisitionCostEmpirical:
	default:
		return fmt.Errorf("formula %s acquisition cost source is %q, want %q or %q",
			f.ID, f.AcquisitionCostSource, AcquisitionCostUserSupplied, AcquisitionCostEmpirical)
	}
	if strings.TrimSpace(f.AcquisitionCostNote) == "" {
		return fmt.Errorf("formula %s acquisition cost needs a note saying what it represents", f.ID)
	}
	return nil
}

// AcquisitionCostInputs collects the sheet's documented acquisition
// costs as one cost model: the per-formula costs plus the shared
// source and note. Formulas that state costs must agree on the
// source and note, because one plan rests on one documented cost
// model; disagreement is an error naming the conflict. A sheet
// with no costs returns empty values and no error.
func (s *Sheet) AcquisitionCostInputs() (costs map[string]float64, source, note string, err error) {
	costs = map[string]float64{}
	for i := range s.Formulas {
		f := &s.Formulas[i]
		if f.AcquisitionCost == nil {
			continue
		}
		if source == "" {
			source, note = f.AcquisitionCostSource, strings.TrimSpace(f.AcquisitionCostNote)
		} else if f.AcquisitionCostSource != source || strings.TrimSpace(f.AcquisitionCostNote) != note {
			return nil, "", "", fmt.Errorf(
				"acquisition costs disagree on source or note: %s states %q (%s), earlier formulas state %q (%s)",
				f.ID, f.AcquisitionCostSource, strings.TrimSpace(f.AcquisitionCostNote), source, note)
		}
		costs[f.ID] = *f.AcquisitionCost
	}
	return costs, source, note, nil
}

// checkConceptualCycle rejects cycles in the conceptual-prerequisite
// links. Derivation cycles are a graph-layer concern (FindCycle,
// AssertAcyclic); conceptual links live only in the model, so their
// cycles are caught here at load time. Nodes are visited in sheet
// order and links in listed order, so the reported cycle is
// deterministic for a fixed sheet, and it names the cycle in order:
// a -> b means a lists b as a conceptual prerequisite. The walk is
// iterative, so a sheet with a conceptual chain longer than the
// goroutine stack still loads or fails with this error instead of
// crashing the process.
func checkConceptualCycle(s *Sheet) error {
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
	for _, f := range s.Formulas {
		if color[f.ID] != white {
			continue
		}
		var stack []frame
		var path []string
		color[f.ID] = gray
		stack = append(stack, frame{id: f.ID})
		path = append(path, f.ID)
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
				for i, n := range path {
					if n == dep {
						idx = i
						break
					}
				}
				cycle := append(append([]string{}, path[idx:]...), dep)
				return fmt.Errorf("conceptual prerequisite cycle: %s (each formula lists the next as a conceptual prerequisite)", strings.Join(cycle, " -> "))
			case white:
				color[dep] = gray
				stack = append(stack, frame{id: dep})
				path = append(path, dep)
			}
		}
	}
	return nil
}

// ListSheets returns the sorted names of embedded sheets (no extension).
func ListSheets() []string {
	entries, err := sheetsFS.ReadDir("sheets")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, ".yml") {
			base := n[:strings.LastIndex(n, ".")]
			names = append(names, base)
		}
	}
	sort.Strings(names)
	return names
}

// LoadSheetByName loads one of the embedded sheets.
func LoadSheetByName(name string) (*Sheet, error) {
	for _, ext := range []string{".yaml", ".yml"} {
		data, err := sheetsFS.ReadFile("sheets/" + name + ext)
		if err == nil {
			return Load(data)
		}
	}
	return nil, fmt.Errorf("no sheet named %q", name)
}

// SheetSource returns the embedded YAML bytes for a sheet and the embedded
// path they were read from. Chart exporters hash these bytes so a
// generated file records exactly which source revision it came from.
func SheetSource(name string) ([]byte, string, error) {
	for _, ext := range []string{".yaml", ".yml"} {
		p := "sheets/" + name + ext
		data, err := sheetsFS.ReadFile(p)
		if err == nil {
			return data, p, nil
		}
	}
	return nil, "", fmt.Errorf("no sheet named %q", name)
}

// IsSheetPath reports whether a sheet argument names a file rather
// than one of the embedded sheets. The rule is syntactic and
// documented, never a guess from the filesystem: an argument ending
// in .yaml or .yml, or containing a path separator, is a file path;
// anything else is an embedded sheet name. So `phy131` always means
// the embedded sheet even if a file called phy131 sits in the
// working directory, and `./phy131` always means that file.
func IsSheetPath(arg string) bool {
	lower := strings.ToLower(arg)
	if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
		return true
	}
	return strings.Contains(arg, "/") || strings.ContainsRune(arg, os.PathSeparator)
}

// SheetLabel is the short name output files and search results call
// a sheet: an embedded name unchanged, and a file's base name
// without its YAML extension. Default outputs are built from the
// label, so building /some/dir/my-course.yaml writes
// ./my-course.html in the working directory instead of a doubled
// name inside /some/dir, and structured output never carries the
// sheet file's full path.
func SheetLabel(arg string) string {
	base := filepath.Base(arg)
	lower := strings.ToLower(base)
	for _, ext := range []string{".yaml", ".yml"} {
		if strings.HasSuffix(lower, ext) {
			return base[:len(base)-len(ext)]
		}
	}
	return base
}

// maxSheetFileBytes caps a sheet file read. A sheet is a course
// outline: the largest embedded sheet is tens of kilobytes, so
// 32 MiB is generous headroom that still fails fast, with a clear
// message, when the tool is pointed at a huge file by accident. It
// is a variable so tests can exercise the cap without writing a
// 32 MiB fixture.
var maxSheetFileBytes int64 = 32 << 20

// LoadSheetFile loads a sheet from a YAML file on disk, under the
// same validation contract as an embedded sheet: strict fields, one
// document, unique ids, known dependency ids. Every error names the
// file, so a broken formula or a mistyped path is findable from the
// message alone.
func LoadSheetFile(path string) (*Sheet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read sheet file %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSheetFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read sheet file %s: %w", path, err)
	}
	if int64(len(data)) > maxSheetFileBytes {
		return nil, fmt.Errorf("sheet file %s is larger than %d bytes; a sheet is a course outline, so check the path", path, maxSheetFileBytes)
	}
	sheet, err := Load(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return sheet, nil
}

// LoadSheet resolves a sheet argument: a path (see IsSheetPath)
// loads that YAML file, and a bare name loads the embedded sheet of
// that name. This is what lets a student run every sheet command on
// their own course without forking the repository and rebuilding
// the binary to embed it.
func LoadSheet(arg string) (*Sheet, error) {
	if IsSheetPath(arg) {
		return LoadSheetFile(arg)
	}
	return LoadSheetByName(arg)
}

// LoadAll loads every embedded sheet keyed by name.
func LoadAll() (map[string]*Sheet, error) {
	out := map[string]*Sheet{}
	for _, name := range ListSheets() {
		s, err := LoadSheetByName(name)
		if err != nil {
			return nil, err
		}
		out[name] = s
	}
	return out, nil
}
