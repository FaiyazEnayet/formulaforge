package search

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// FF-11: relevance-measured search.
//
// Search has always ranked by exact token overlap with fixed field
// weights. This file adds candidate ranking methods and a frozen,
// manually adjudicated query set (data/search_queries.tsv) so the
// choice of default is measured instead of guessed. The query set was
// written and split into development and held-out halves before any
// candidate below was implemented or compared, and no candidate reads
// the query set, a formula id, or a sheet name while scoring: every
// method works on arbitrary ids and arbitrary catalogs.
//
// Preregistered selection rule, fixed before results were read: a
// candidate becomes the default only if, on the held-out split, its
// nDCG@10 beats the baseline by at least 0.02, its MRR and Recall@10
// do not drop, and no failure category loses more than 0.10 nDCG@10
// against the baseline. Otherwise the baseline stays the default.
//
// Lexical search matches words and symbols. It does not learn
// relationships between formulas, and nothing here claims otherwise:
// the graph-context signal is a counted, explainable bonus from the
// curated derivation and concept links, reported in each hit.

// Method names one ranking candidate.
type Method string

const (
	// MethodBaseline is the long-standing exact token overlap.
	MethodBaseline Method = "baseline"
	// MethodNormalized adds symbol, LaTeX-command, possessive, and
	// compound-word normalization on top of the baseline weights.
	MethodNormalized Method = "normalized-symbols"
	// MethodStemSynonym adds light stemming and curated synonym
	// expansion on top of normalized symbols.
	MethodStemSynonym Method = "stemming-synonyms"
	// MethodPhrase adds contiguous phrase and bigram bonuses on top
	// of normalized symbols.
	MethodPhrase Method = "phrase"
	// MethodBM25 is BM25-style field weighting over plain tokens.
	MethodBM25 Method = "bm25"
	// MethodGraphRerank reranks the baseline top hits with a counted
	// graph-context bonus, explained per hit.
	MethodGraphRerank Method = "graph-rerank"
)

// Methods lists every candidate in comparison order, baseline first.
var Methods = []Method{
	MethodBaseline,
	MethodNormalized,
	MethodStemSynonym,
	MethodPhrase,
	MethodBM25,
	MethodGraphRerank,
}

// DefaultMethod is the method Search uses. It is set from the frozen
// held-out comparison by the preregistered rule above; the FF-11 test
// re-derives the selection from the query set and requires agreement,
// so the default can never silently drift from the measurement.
const DefaultMethod = MethodBM25

// ParseMethod validates a method name from the command line.
func ParseMethod(name string) (Method, error) {
	for _, m := range Methods {
		if string(m) == name {
			return m, nil
		}
	}
	names := make([]string, len(Methods))
	for i, m := range Methods {
		names[i] = string(m)
	}
	return "", fmt.Errorf("unknown search method %q (choose from %s)", name, strings.Join(names, ", "))
}

// fieldWeights are the baseline weights, shared by the normalized,
// stemming-synonym, and phrase candidates so each comparison isolates
// one change: name 3, topic/tags 2, description 1, LaTeX-only 0.5.
var fieldWeights = [4]float64{3, 2, 1, 0.5}

// docFields holds one formula's four fields as token sequences.
type docFields struct {
	seqs [4][][]string // per field, one sequence per source string
	sets [4]map[string]bool
	lens [4]int
}

func buildDoc(f *models.Formula, tokenize func(string) []string) docFields {
	var d docFields
	sources := [4][]string{
		{f.Name},
		append([]string{f.Topic}, f.Tags...),
		{f.Description},
		{f.Latex},
	}
	for i, srcs := range sources {
		d.sets[i] = map[string]bool{}
		for _, src := range srcs {
			toks := tokenize(src)
			d.seqs[i] = append(d.seqs[i], toks)
			d.lens[i] += len(toks)
			for _, t := range toks {
				d.sets[i][t] = true
			}
		}
	}
	return d
}

// weightedScore applies the baseline field weights to query terms,
// each with a factor (1 for exact terms, less for synonym expansions).
// Per query term only the best expansion counts, and the LaTeX weight
// applies only when no other field matched, exactly as ScoreFormula.
func weightedScore(d docFields, expansions [][]weightedTerm) (float64, []string) {
	score := 0.0
	var matched []string
	for _, group := range expansions {
		best := 0.0
		bestTerm := ""
		for _, wt := range group {
			s := 0.0
			hit := false
			for field := 0; field < 3; field++ {
				if d.sets[field][wt.term] {
					s += fieldWeights[field]
					hit = true
				}
			}
			if !hit && d.sets[3][wt.term] {
				s += fieldWeights[3]
			}
			if s*wt.factor > best {
				best = s * wt.factor
				bestTerm = wt.term
			}
		}
		if best > 0 {
			score += best
			matched = append(matched, bestTerm)
		}
	}
	return score, matched
}

type weightedTerm struct {
	term   string
	factor float64
}

func exactExpansions(terms []string) [][]weightedTerm {
	out := make([][]weightedTerm, len(terms))
	for i, t := range terms {
		out[i] = []weightedTerm{{term: t, factor: 1}}
	}
	return out
}

func dedup(terms []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range terms {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// --- Normalized symbols ---

// symbolWords maps mathematical symbols and LaTeX commands to the
// words a searcher types. Greek letters keep their names, which is
// also how LaTeX spells them, so \lambda, λ, and "lambda" agree.
var symbolWords = []struct{ from, to string }{
	{"∫", " integral "}, {"∂", " partial "}, {"∇", " nabla "},
	{"Σ", " sum "}, {"Π", " product "}, {"√", " sqrt "},
	{"π", " pi "}, {"θ", " theta "}, {"λ", " lambda "},
	{"μ", " mu "}, {"σ", " sigma "}, {"χ", " chi "},
	{"Δ", " delta "}, {"δ", " delta "}, {"∞", " infinity "},
	{"α", " alpha "}, {"β", " beta "}, {"γ", " gamma "},
	{"ε", " epsilon "}, {"φ", " phi "}, {"ω", " omega "},
	{"ρ", " rho "}, {"τ", " tau "}, {"²", " squared "},
	{"³", " cubed "}, {"·", " dot "}, {"×", " cross "},
	{`\int`, " integral "}, {`\sum`, " sum "}, {`\prod`, " product "},
	{`\sqrt`, " sqrt "}, {`\partial`, " partial "}, {`\nabla`, " nabla "},
	{`\lim`, " limit "}, {`\infty`, " infinity "}, {`\det`, " determinant "},
	{`\sin`, " sin "}, {`\cos`, " cos "}, {`\tan`, " tan "},
	{`\ln`, " ln "}, {`\log`, " log "}, {`\exp`, " exp "},
	{`\text`, " "}, {`\frac`, " "}, {`\left`, " "}, {`\right`, " "},
	{"^2", " squared "}, {"^3", " cubed "}, {"^{-1}", " inverse "},
}

// compounds maps a joined compound word to its parts, so "eigenvalue"
// and "eigen value" find each other in either direction. These are
// orthographic variants of standard terms, not query-specific hacks.
var compounds = map[string][]string{
	"eigenvalue":  {"eigen", "value"},
	"eigenvector": {"eigen", "vector"},
	"eigenspace":  {"eigen", "space"},
	"zscore":      {"z", "score"},
	"chisquare":   {"chi", "square"},
	"scatterplot": {"scatter", "plot"},
	"onetoone":    {"one", "to", "one"},
}

// NormalizeTokens tokenizes text after symbol and LaTeX-command
// normalization. Possessives lose their trailing s ("Green's" becomes
// "green"), and known compounds contribute both the joined word and
// their parts; adjacent parts also contribute the joined word.
func NormalizeTokens(text string) []string {
	s := strings.ToLower(text)
	s = strings.ReplaceAll(s, "'s", "")
	s = strings.ReplaceAll(s, "’s", "")
	for _, sw := range symbolWords {
		s = strings.ReplaceAll(s, sw.from, sw.to)
	}
	base := Tokenize(s)
	var out []string
	for i, t := range base {
		out = append(out, t)
		if parts, ok := compounds[t]; ok {
			out = append(out, parts...)
		}
		for joined, parts := range compounds {
			if i+len(parts) <= len(base) && equalStrings(base[i:i+len(parts)], parts) {
				out = append(out, joined)
			}
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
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

// --- Stemming and synonyms ---

// stemExceptions keeps words whose regular stem would be wrong.
var stemExceptions = map[string]string{
	"series":   "series",
	"matrices": "matrix",
	"indices":  "index",
	"vertices": "vertex",
	"squared":  "square",
	"cubed":    "cube",
	"analysis": "analysis",
}

// Stem applies a light suffix stemmer: enough to unite plurals and
// common verb and noun endings (limits/limit, integration/integrate,
// differentiating/differentiate) without a full Porter stemmer's
// aggressive conflations.
func Stem(word string) string {
	if ex, ok := stemExceptions[word]; ok {
		return ex
	}
	w := word
	switch {
	case len(w) > 7 && strings.HasSuffix(w, "ibility"):
		w = w[:len(w)-7] + "ible"
	case len(w) > 6 && strings.HasSuffix(w, "ation"):
		w = w[:len(w)-5] + "ate"
	case len(w) > 5 && strings.HasSuffix(w, "ing"):
		w = restoreE(undouble(w[:len(w)-3]))
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		w = w[:len(w)-3] + "y"
	case len(w) > 4 && strings.HasSuffix(w, "ed"):
		w = restoreE(undouble(w[:len(w)-2]))
	case len(w) > 4 && strings.HasSuffix(w, "es") &&
		(strings.HasSuffix(w, "sses") || strings.HasSuffix(w, "xes") ||
			strings.HasSuffix(w, "zes") || strings.HasSuffix(w, "ches") ||
			strings.HasSuffix(w, "shes")):
		w = w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") &&
		!strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") &&
		!strings.HasSuffix(w, "is"):
		w = w[:len(w)-1]
	}
	return w
}

// restoreE reunites differentiating/differentiated with differentiate
// and integrating with integrate, where suffix removal ate the e.
func restoreE(w string) string {
	if len(w) > 5 && strings.HasSuffix(w, "at") {
		return w + "e"
	}
	return w
}

func undouble(w string) string {
	if len(w) >= 2 && w[len(w)-1] == w[len(w)-2] {
		return w[:len(w)-1]
	}
	return w
}

// synonymGroups are curated standard-terminology equivalences: the
// alternate name textbooks use for the same concept (for example
// Stewart's Calculus for derivative/integral terminology, Lay's
// Linear Algebra for injective/surjective and orthogonal, Ross's
// Discrete Mathematics for onto/one-to-one, and standard statistics
// usage for expectation and association). Expansion is symmetric and
// generic; no group mentions a formula id or a specific query.
var synonymGroups = [][]string{
	{"derivative", "differentiate"},
	{"integral", "integrate"},
	{"antiderivative", "antidifferentiate"},
	{"expectation", "expectedvalue", "expected"},
	{"injective", "onetoone"},
	{"surjective", "onto"},
	{"orthogonal", "perpendicular"},
	{"gravity", "gravitation"},
	{"buoyancy", "archimede"},
	{"association", "correlation"},
	{"spread", "variability", "dispersion"},
	{"sin", "sine"},
	{"cos", "cosine"},
	{"tan", "tangent"},
	{"det", "determinant"},
	{"oscillation", "harmonic", "vibration"},
	{"inverse", "invertible"},
	{"velocity", "speed"},
	{"sqrt", "root"},
}

// synonymIndex maps a stemmed term to its group's other stemmed terms.
var synonymIndex = func() map[string][]string {
	idx := map[string][]string{}
	for _, group := range synonymGroups {
		stemmed := make([]string, len(group))
		for i, w := range group {
			stemmed[i] = Stem(w)
		}
		for _, w := range stemmed {
			for _, other := range stemmed {
				if other != w {
					idx[w] = append(idx[w], other)
				}
			}
		}
	}
	return idx
}()

// synonymFactor weights an expanded synonym below an exact term.
const synonymFactor = 0.5

func stemSynonymExpansions(query string) [][]weightedTerm {
	terms := dedup(NormalizeTokens(query))
	out := make([][]weightedTerm, len(terms))
	for i, t := range terms {
		stem := Stem(t)
		group := []weightedTerm{{term: stem, factor: 1}}
		for _, syn := range synonymIndex[stem] {
			group = append(group, weightedTerm{term: syn, factor: synonymFactor})
		}
		out[i] = group
	}
	return out
}

func stemTokens(text string) []string {
	toks := NormalizeTokens(text)
	for i, t := range toks {
		toks[i] = Stem(t)
	}
	return toks
}

// --- Phrase matching ---

// phraseBonus rewards the whole query appearing contiguously, then
// each adjacent query bigram, with name matches worth most. Bonuses
// are fixed constants chosen before measurement, not fitted values.
func phraseBonus(d docFields, queryToks []string) float64 {
	if len(queryToks) < 2 {
		return 0
	}
	bonus := 0.0
	full := [4]float64{6, 4, 2, 1}
	bigram := [4]float64{2, 1, 0.5, 0.25}
	for field := 0; field < 4; field++ {
		for _, seq := range d.seqs[field] {
			if containsSeq(seq, queryToks) {
				bonus += full[field]
			}
			for i := 0; i+2 <= len(queryToks); i++ {
				if containsSeq(seq, queryToks[i:i+2]) {
					bonus += bigram[field]
				}
			}
		}
	}
	return bonus
}

func containsSeq(seq, sub []string) bool {
	if len(sub) == 0 || len(sub) > len(seq) {
		return false
	}
	for i := 0; i+len(sub) <= len(seq); i++ {
		if equalStrings(seq[i:i+len(sub)], sub) {
			return true
		}
	}
	return false
}

// --- BM25-style field weighting ---

// BM25 parameters are the standard Robertson defaults (k1 = 1.2,
// b = 0.75), fixed before measurement rather than tuned on queries.
const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

type corpusStats struct {
	n       int
	df      map[string]int
	avgLens [4]float64
}

func buildCorpus(docs []docFields) corpusStats {
	stats := corpusStats{n: len(docs), df: map[string]int{}}
	for _, d := range docs {
		seen := map[string]bool{}
		for field := 0; field < 4; field++ {
			stats.avgLens[field] += float64(d.lens[field])
			for t := range d.sets[field] {
				seen[t] = true
			}
		}
		for t := range seen {
			stats.df[t]++
		}
	}
	if stats.n > 0 {
		for field := range stats.avgLens {
			stats.avgLens[field] /= float64(stats.n)
		}
	}
	return stats
}

func bm25Score(d docFields, terms []string, stats corpusStats) (float64, []string) {
	score := 0.0
	var matched []string
	for _, term := range terms {
		df := stats.df[term]
		if df == 0 {
			continue
		}
		idf := math.Log(1 + (float64(stats.n-df)+0.5)/(float64(df)+0.5))
		termScore := 0.0
		for field := 0; field < 4; field++ {
			tf := 0
			for _, seq := range d.seqs[field] {
				for _, t := range seq {
					if t == term {
						tf++
					}
				}
			}
			if tf == 0 || stats.avgLens[field] == 0 {
				continue
			}
			norm := 1 - bm25B + bm25B*float64(d.lens[field])/stats.avgLens[field]
			termScore += fieldWeights[field] * idf *
				float64(tf) * (bm25K1 + 1) / (float64(tf) + bm25K1*norm)
		}
		if termScore > 0 {
			score += termScore
			matched = append(matched, term)
		}
	}
	return score, matched
}

// --- Search entry points ---

// SearchWithMethod ranks formulas across sheets with one candidate
// method. Results are sorted by score, then sheet, then formula id,
// so they are stable across sheet and formula ordering permutations.
func SearchWithMethod(sheets map[string]*models.Sheet, query string, topK int, method Method) []Hit {
	if method == MethodGraphRerank {
		return graphRerank(sheets, query, topK)
	}
	var tokenize func(string) []string
	var expansions [][]weightedTerm
	var queryToks []string
	switch method {
	case MethodNormalized, MethodPhrase:
		tokenize = NormalizeTokens
		queryToks = dedup(NormalizeTokens(query))
		expansions = exactExpansions(queryToks)
	case MethodStemSynonym:
		tokenize = stemTokens
		expansions = stemSynonymExpansions(query)
	case MethodBM25:
		tokenize = Tokenize
		queryToks = dedup(Tokenize(query))
	default: // MethodBaseline keeps the exact historical behavior.
		return searchBaseline(sheets, query, topK)
	}
	if len(expansions) == 0 && len(queryToks) == 0 {
		return nil
	}

	type candidate struct {
		hit Hit
		doc docFields
	}
	var cands []candidate
	var docs []docFields
	for sname, sheet := range sheets {
		for i := range sheet.Formulas {
			f := &sheet.Formulas[i]
			doc := buildDoc(f, tokenize)
			cands = append(cands, candidate{hit: Hit{Sheet: sname, Form: f}, doc: doc})
			docs = append(docs, doc)
		}
	}
	var stats corpusStats
	if method == MethodBM25 {
		stats = buildCorpus(docs)
	}
	var hits []Hit
	for _, c := range cands {
		var score float64
		var matched []string
		switch method {
		case MethodBM25:
			score, matched = bm25Score(c.doc, queryToks, stats)
		case MethodPhrase:
			score, matched = weightedScore(c.doc, expansions)
			if score > 0 {
				score += phraseBonus(c.doc, NormalizeTokens(query))
			}
		default:
			score, matched = weightedScore(c.doc, expansions)
		}
		if score > 0 {
			hit := c.hit
			hit.Score = score
			hit.Explanation = "matched " + strings.Join(matched, ", ")
			hits = append(hits, hit)
		}
	}
	sortHits(hits)
	if topK > 0 && len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

func searchBaseline(sheets map[string]*models.Sheet, query string, topK int) []Hit {
	terms := Tokenize(query)
	if len(terms) == 0 {
		return nil
	}
	var hits []Hit
	for sname, sheet := range sheets {
		for i := range sheet.Formulas {
			f := &sheet.Formulas[i]
			if sc := ScoreFormula(f, terms); sc > 0 {
				hits = append(hits, Hit{
					Score:       sc,
					Sheet:       sname,
					Form:        f,
					Explanation: "matched " + strings.Join(matchedBaselineTerms(f, terms), ", "),
				})
			}
		}
	}
	sortHits(hits)
	if topK > 0 && len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

func matchedBaselineTerms(f *models.Formula, terms []string) []string {
	var matched []string
	for _, term := range dedup(terms) {
		if ScoreFormula(f, []string{term}) > 0 {
			matched = append(matched, term)
		}
	}
	return matched
}

func sortHits(hits []Hit) {
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Sheet != hits[j].Sheet {
			return hits[i].Sheet < hits[j].Sheet
		}
		return hits[i].Form.ID < hits[j].Form.ID
	})
}

// graphContextBonus is the fixed per-neighbor bonus and its cap,
// chosen before measurement. The signal is separate from the lexical
// score and is spelled out in each hit's explanation.
const (
	graphNeighborBonus = 0.5
	graphBonusCap      = 2.0
	graphPoolSize      = 20
)

// graphRerank reranks the baseline's top hits: a hit gains a counted
// bonus for each curated neighbor (derivation prerequisite, derived
// formula, or conceptual prerequisite, within the same sheet) that
// also appears in the pool. No new hits are introduced.
func graphRerank(sheets map[string]*models.Sheet, query string, topK int) []Hit {
	pool := graphPoolSize
	if topK > pool {
		pool = topK
	}
	hits := searchBaseline(sheets, query, pool)
	inPool := map[string]bool{}
	for _, h := range hits {
		inPool[h.Sheet+"/"+h.Form.ID] = true
	}
	neighbors := map[string][]string{}
	for sname, sheet := range sheets {
		add := func(a, b string) {
			neighbors[sname+"/"+a] = append(neighbors[sname+"/"+a], sname+"/"+b)
		}
		for i := range sheet.Formulas {
			f := &sheet.Formulas[i]
			for _, path := range f.AllPaths() {
				for _, dep := range path {
					add(f.ID, dep)
					add(dep, f.ID)
				}
			}
			for _, dep := range f.ConceptualPrerequisites {
				add(f.ID, dep)
				add(dep, f.ID)
			}
		}
	}
	for i := range hits {
		key := hits[i].Sheet + "/" + hits[i].Form.ID
		seen := map[string]bool{}
		var matched []string
		for _, nb := range neighbors[key] {
			if nb != key && inPool[nb] && !seen[nb] {
				seen[nb] = true
				matched = append(matched, nb)
			}
		}
		sort.Strings(matched)
		bonus := graphNeighborBonus * float64(len(matched))
		if bonus > graphBonusCap {
			bonus = graphBonusCap
		}
		hits[i].Score += bonus
		if len(matched) > 0 {
			hits[i].Explanation += fmt.Sprintf(
				"; graph context: %d linked formula(s) also matched (%s), bonus +%.1f",
				len(matched), strings.Join(matched, ", "), bonus)
		} else {
			hits[i].Explanation += "; graph context: no linked formula also matched, bonus +0.0"
		}
	}
	sortHits(hits)
	if topK > 0 && len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

// --- Frozen query set and evaluation ---

// Query is one adjudicated search intention from the frozen set.
type Query struct {
	Split     string
	Category  string
	Text      string
	Relevance map[string]int // "sheet/formula-id" to grade 1..3
	Intention string
}

// LoadQueries parses the frozen TSV query set. Comment lines starting
// with # and the header row are skipped.
func LoadQueries(r io.Reader) ([]Query, error) {
	var queries []Query
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if cols[0] == "split" {
			continue
		}
		if len(cols) != 5 {
			return nil, fmt.Errorf("line %d: want 5 tab-separated columns, got %d", lineNo, len(cols))
		}
		q := Query{
			Split:     cols[0],
			Category:  cols[1],
			Text:      cols[2],
			Relevance: map[string]int{},
			Intention: cols[4],
		}
		if q.Split != "dev" && q.Split != "heldout" {
			return nil, fmt.Errorf("line %d: split must be dev or heldout, got %q", lineNo, q.Split)
		}
		for _, entry := range strings.Split(cols[3], ";") {
			key, gradeStr, ok := strings.Cut(entry, ":")
			if !ok {
				return nil, fmt.Errorf("line %d: relevance entry %q has no grade", lineNo, entry)
			}
			grade, err := strconv.Atoi(gradeStr)
			if err != nil || grade < 1 || grade > 3 {
				return nil, fmt.Errorf("line %d: grade in %q must be 1, 2, or 3", lineNo, entry)
			}
			q.Relevance[key] = grade
		}
		queries = append(queries, q)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return queries, nil
}

// QueryResult is one method's measured outcome on one query.
type QueryResult struct {
	Query    Query
	TopIDs   []string // "sheet/formula-id" in rank order, at most 10
	MRR      float64
	Recall5  float64
	Recall10 float64
	NDCG10   float64
}

// MethodResult aggregates one method over one split.
type MethodResult struct {
	Method   Method
	Split    string
	Queries  int
	MRR      float64
	Recall5  float64
	Recall10 float64
	NDCG10   float64
	// CategoryNDCG10 is mean nDCG@10 per failure category.
	CategoryNDCG10 map[string]float64
	PerQuery       []QueryResult
}

// Evaluate measures every method on the queries of one split.
// Relevant means grade >= 2 for MRR and Recall; nDCG@10 uses gain
// 2^grade - 1 over the adjudicated grades.
func Evaluate(sheets map[string]*models.Sheet, queries []Query, split string, methods []Method) []MethodResult {
	var splitQueries []Query
	for _, q := range queries {
		if q.Split == split {
			splitQueries = append(splitQueries, q)
		}
	}
	results := make([]MethodResult, 0, len(methods))
	for _, method := range methods {
		res := MethodResult{
			Method:         method,
			Split:          split,
			Queries:        len(splitQueries),
			CategoryNDCG10: map[string]float64{},
		}
		categorySums := map[string]float64{}
		categoryCounts := map[string]int{}
		for _, q := range splitQueries {
			hits := SearchWithMethod(sheets, q.Text, 10, method)
			qr := scoreQuery(q, hits)
			res.PerQuery = append(res.PerQuery, qr)
			res.MRR += qr.MRR
			res.Recall5 += qr.Recall5
			res.Recall10 += qr.Recall10
			res.NDCG10 += qr.NDCG10
			categorySums[q.Category] += qr.NDCG10
			categoryCounts[q.Category]++
		}
		if res.Queries > 0 {
			n := float64(res.Queries)
			res.MRR /= n
			res.Recall5 /= n
			res.Recall10 /= n
			res.NDCG10 /= n
		}
		for cat, sum := range categorySums {
			res.CategoryNDCG10[cat] = sum / float64(categoryCounts[cat])
		}
		results = append(results, res)
	}
	return results
}

func scoreQuery(q Query, hits []Hit) QueryResult {
	qr := QueryResult{Query: q}
	relevant := 0
	for _, grade := range q.Relevance {
		if grade >= 2 {
			relevant++
		}
	}
	found5, found10 := 0, 0
	dcg := 0.0
	for i, h := range hits {
		key := h.Sheet + "/" + h.Form.ID
		qr.TopIDs = append(qr.TopIDs, key)
		grade := q.Relevance[key]
		if grade >= 2 {
			if qr.MRR == 0 {
				qr.MRR = 1 / float64(i+1)
			}
			found10++
			if i < 5 {
				found5++
			}
		}
		if grade > 0 {
			dcg += (math.Pow(2, float64(grade)) - 1) / math.Log2(float64(i+2))
		}
	}
	if relevant > 0 {
		qr.Recall5 = float64(found5) / float64(relevant)
		qr.Recall10 = float64(found10) / float64(relevant)
	}
	grades := make([]int, 0, len(q.Relevance))
	for _, grade := range q.Relevance {
		grades = append(grades, grade)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(grades)))
	idcg := 0.0
	for i, grade := range grades {
		if i >= 10 {
			break
		}
		idcg += (math.Pow(2, float64(grade)) - 1) / math.Log2(float64(i+2))
	}
	if idcg > 0 {
		qr.NDCG10 = dcg / idcg
	}
	return qr
}

// SelectDefault applies the preregistered selection rule to held-out
// results: the best candidate by nDCG@10 becomes the default only if
// it beats the baseline by at least 0.02 nDCG@10, does not drop MRR
// or Recall@10, and loses no failure category by more than 0.10
// nDCG@10. Otherwise the baseline stays the default.
func SelectDefault(heldout []MethodResult) Method {
	var baseline *MethodResult
	var best *MethodResult
	for i := range heldout {
		if heldout[i].Method == MethodBaseline {
			baseline = &heldout[i]
		} else if best == nil || heldout[i].NDCG10 > best.NDCG10 {
			best = &heldout[i]
		}
	}
	if baseline == nil || best == nil {
		return MethodBaseline
	}
	if best.NDCG10 < baseline.NDCG10+0.02 {
		return MethodBaseline
	}
	if best.MRR < baseline.MRR || best.Recall10 < baseline.Recall10 {
		return MethodBaseline
	}
	for cat, baseNDCG := range baseline.CategoryNDCG10 {
		if best.CategoryNDCG10[cat] < baseNDCG-0.10 {
			return MethodBaseline
		}
	}
	return best.Method
}
