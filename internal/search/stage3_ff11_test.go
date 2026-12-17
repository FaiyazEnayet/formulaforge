package search

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

func loadFrozenQueries(t *testing.T) []Query {
	t.Helper()
	raw, err := os.ReadFile("../../data/search_queries.tsv")
	if err != nil {
		t.Fatal(err)
	}
	// The set was frozen before any candidate was compared. Editing a
	// query or a grade changes this hash and must be a deliberate new
	// version of the set, never tuning on the held-out split.
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != "c31b4c0c31fa7a43acca9aae77e6738dd88ab00647329a2935fa28dea3a3ea00" {
		t.Fatalf("frozen query set hash = %s; the set changed after freezing", got)
	}
	queries, err := LoadQueries(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return queries
}

func TestStage3Formulaforge11FrozenQuerySet(t *testing.T) {
	queries := loadFrozenQueries(t)
	sheets := allSheets(t)
	splits := map[string]int{}
	categories := map[string]int{}
	for _, q := range queries {
		splits[q.Split]++
		categories[q.Split+"/"+q.Category]++
		relevant := 0
		for key, grade := range q.Relevance {
			sheetName, id, ok := strings.Cut(key, "/")
			if !ok {
				t.Fatalf("query %q: relevance key %q is not sheet/id", q.Text, key)
			}
			sheet, ok := sheets[sheetName]
			if !ok {
				t.Fatalf("query %q: unknown sheet %q", q.Text, sheetName)
			}
			if _, err := sheet.ByID(id); err != nil {
				t.Fatalf("query %q: %v", q.Text, err)
			}
			if grade >= 2 {
				relevant++
			}
		}
		if relevant == 0 {
			t.Errorf("query %q has no grade >= 2 relevance", q.Text)
		}
		if q.Intention == "" {
			t.Errorf("query %q has no recorded intention", q.Text)
		}
	}
	if splits["dev"] != 24 || splits["heldout"] != 24 {
		t.Errorf("split sizes = %v, want 24 dev and 24 heldout", splits)
	}
	for _, split := range []string{"dev", "heldout"} {
		for _, cat := range []string{"exact-name", "synonym", "symbol", "phrase", "concept", "topic-ambiguous"} {
			if categories[split+"/"+cat] != 4 {
				t.Errorf("%s/%s has %d queries, want 4", split, cat, categories[split+"/"+cat])
			}
		}
	}
}

// measuredMetrics pins the frozen-set results so a catalog or scoring
// change that moves relevance fails loudly and prompts a fresh
// adjudication instead of silent drift. Values are MRR, Recall@5,
// Recall@10, nDCG@10.
var measuredMetrics = map[string]map[Method][4]float64{
	"dev": {
		MethodBaseline:    {0.7872, 0.7174, 0.8167, 0.7336},
		MethodNormalized:  {0.8229, 0.7694, 0.8479, 0.7529},
		MethodStemSynonym: {0.8119, 0.7417, 0.8354, 0.7483},
		MethodPhrase:      {0.8438, 0.7694, 0.8479, 0.7661},
		MethodBM25:        {0.8115, 0.7319, 0.8312, 0.7709},
		MethodGraphRerank: {0.7778, 0.7528, 0.8167, 0.7396},
	},
	"heldout": {
		MethodBaseline:    {0.7629, 0.6028, 0.7333, 0.6647},
		MethodNormalized:  {0.7594, 0.6236, 0.7194, 0.6652},
		MethodStemSynonym: {0.7823, 0.6306, 0.7264, 0.6918},
		MethodPhrase:      {0.8160, 0.6583, 0.7194, 0.7018},
		MethodBM25:        {0.7931, 0.6972, 0.7583, 0.7140},
		MethodGraphRerank: {0.7536, 0.5861, 0.7333, 0.6761},
	},
}

func TestStage3Formulaforge11Metrics(t *testing.T) {
	queries := loadFrozenQueries(t)
	sheets := allSheets(t)
	for _, split := range []string{"dev", "heldout"} {
		results := Evaluate(sheets, queries, split, Methods)
		for _, res := range results {
			t.Logf("%s %-18s MRR=%.4f Recall@5=%.4f Recall@10=%.4f nDCG@10=%.4f categories=%v",
				split, res.Method, res.MRR, res.Recall5, res.Recall10, res.NDCG10, res.CategoryNDCG10)
			for _, qr := range res.PerQuery {
				if qr.NDCG10 < 0.999 {
					t.Logf("  failure %-18s [%s] %q nDCG@10=%.4f top=%v",
						res.Method, qr.Query.Category, qr.Query.Text, qr.NDCG10, qr.TopIDs)
				}
			}
			want, ok := measuredMetrics[split][res.Method]
			if !ok {
				continue
			}
			got := [4]float64{res.MRR, res.Recall5, res.Recall10, res.NDCG10}
			for i := range want {
				if math.Abs(got[i]-want[i]) > 0.0005 {
					t.Errorf("%s %s metric %d = %.4f, want pinned %.4f", split, res.Method, i, got[i], want[i])
				}
			}
		}
		if split == "heldout" {
			if selected := SelectDefault(results); selected != DefaultMethod {
				t.Errorf("preregistered selection on held-out queries = %s, but DefaultMethod = %s",
					selected, DefaultMethod)
			}
		}
	}
}

func TestStage3Formulaforge11SelectionRule(t *testing.T) {
	base := MethodResult{
		Method: MethodBaseline, MRR: 0.80, Recall10: 0.90, NDCG10: 0.80,
		CategoryNDCG10: map[string]float64{"synonym": 0.70, "symbol": 0.90},
	}
	winner := MethodResult{
		Method: MethodStemSynonym, MRR: 0.85, Recall10: 0.92, NDCG10: 0.85,
		CategoryNDCG10: map[string]float64{"synonym": 0.90, "symbol": 0.85},
	}
	if got := SelectDefault([]MethodResult{base, winner}); got != MethodStemSynonym {
		t.Errorf("clear winner selected %s, want stemming-synonyms", got)
	}
	smallGain := winner
	smallGain.NDCG10 = 0.81
	if got := SelectDefault([]MethodResult{base, smallGain}); got != MethodBaseline {
		t.Errorf("gain below 0.02 selected %s, want baseline kept", got)
	}
	categoryLoss := winner
	categoryLoss.CategoryNDCG10 = map[string]float64{"synonym": 0.95, "symbol": 0.75}
	if got := SelectDefault([]MethodResult{base, categoryLoss}); got != MethodBaseline {
		t.Errorf("category loss above 0.10 selected %s, want baseline kept", got)
	}
	mrrDrop := winner
	mrrDrop.MRR = 0.79
	if got := SelectDefault([]MethodResult{base, mrrDrop}); got != MethodBaseline {
		t.Errorf("MRR drop selected %s, want baseline kept", got)
	}
}

func TestStage3Formulaforge11PermutationStability(t *testing.T) {
	queries := loadFrozenQueries(t)
	sheets := allSheets(t)
	reversed := map[string]*models.Sheet{}
	names := make([]string, 0, len(sheets))
	for name := range sheets {
		names = append(names, name)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names {
		orig := sheets[name]
		forms := make([]models.Formula, len(orig.Formulas))
		for i, f := range orig.Formulas {
			forms[len(forms)-1-i] = f
		}
		reversed[name] = &models.Sheet{Course: orig.Course, Title: orig.Title, Formulas: forms}
	}
	for _, method := range Methods {
		for _, q := range queries {
			a := SearchWithMethod(sheets, q.Text, 10, method)
			b := SearchWithMethod(reversed, q.Text, 10, method)
			if len(a) != len(b) {
				t.Fatalf("%s %q: %d hits vs %d under permutation", method, q.Text, len(a), len(b))
			}
			for i := range a {
				if a[i].Sheet != b[i].Sheet || a[i].Form.ID != b[i].Form.ID ||
					math.Abs(a[i].Score-b[i].Score) > 1e-9 {
					t.Fatalf("%s %q rank %d differs under permutation: %s/%s %.4f vs %s/%s %.4f",
						method, q.Text, i, a[i].Sheet, a[i].Form.ID, a[i].Score,
						b[i].Sheet, b[i].Form.ID, b[i].Score)
				}
			}
		}
	}
}

func TestStage3Formulaforge11ArbitraryIDs(t *testing.T) {
	sheets := allSheets(t)
	renamed := map[string]*models.Sheet{}
	for name, sheet := range sheets {
		// Rename ids consistently, including every link that refers
		// to them, the way a differently authored catalog would.
		idMap := map[string]string{}
		for i, f := range sheet.Formulas {
			idMap[f.ID] = fmt.Sprintf("renamed-%03d", i)
		}
		renameAll := func(ids []string) []string {
			out := make([]string, len(ids))
			for i, id := range ids {
				out[i] = idMap[id]
			}
			return out
		}
		forms := make([]models.Formula, len(sheet.Formulas))
		for i, f := range sheet.Formulas {
			f.ID = idMap[f.ID]
			f.DerivesFrom = renameAll(f.DerivesFrom)
			f.ConceptualPrerequisites = renameAll(f.ConceptualPrerequisites)
			alts := make([][]string, len(f.AltDerivesFrom))
			for j, alt := range f.AltDerivesFrom {
				alts[j] = renameAll(alt)
			}
			f.AltDerivesFrom = alts
			forms[i] = f
		}
		renamed[name] = &models.Sheet{Course: sheet.Course, Title: sheet.Title, Formulas: forms}
	}
	// Scoring must not read formula ids: renaming every id leaves each
	// formula's score unchanged under every method. The pool is the
	// whole catalog here so graph-context bonuses do not depend on
	// which tied hits a smaller pool would admit.
	for _, method := range Methods {
		for _, query := range []string{"chain rule", "differentiation", "∇·F", "integral"} {
			scores := map[string]float64{}
			for _, h := range SearchWithMethod(sheets, query, 1000, method) {
				scores[h.Sheet+"/"+h.Form.Name] = h.Score
			}
			for _, h := range SearchWithMethod(renamed, query, 1000, method) {
				want, ok := scores[h.Sheet+"/"+h.Form.Name]
				if !ok || math.Abs(want-h.Score) > 1e-9 {
					t.Errorf("%s %q: renamed %s score %.4f, want %.4f", method, query, h.Form.Name, h.Score, want)
				}
			}
		}
	}

	// A synthetic catalog the methods have never seen: synonyms,
	// symbols, and phrases generalize instead of matching fixed names.
	synthetic := map[string]*models.Sheet{
		"custom": {Course: "custom", Formulas: []models.Formula{
			{ID: "x-001", Name: "Derivative of a quotient", Topic: "Rules",
				Description: "Differentiating a ratio of functions.", Latex: `(f/g)'`},
			{ID: "x-002", Name: "Area under a curve", Topic: "Integrals",
				Description: "Accumulated signed area.", Latex: `\int_a^b f(x) dx`},
			{ID: "x-003", Name: "Unrelated result", Topic: "Other",
				Description: "Nothing to do with the queries.", Latex: `a^2+b^2`},
		}},
	}
	if hits := SearchWithMethod(synthetic, "differentiation quotient", 10, MethodStemSynonym); len(hits) == 0 || hits[0].Form.ID != "x-001" {
		t.Errorf("synonym search on synthetic catalog = %v, want x-001 first", hits)
	}
	if hits := SearchWithMethod(synthetic, "∫", 10, MethodNormalized); len(hits) == 0 || hits[0].Form.ID != "x-002" {
		t.Errorf("symbol search on synthetic catalog = %v, want x-002 first", hits)
	}
	if hits := SearchWithMethod(synthetic, "area under a curve", 10, MethodPhrase); len(hits) == 0 || hits[0].Form.ID != "x-002" {
		t.Errorf("phrase search on synthetic catalog = %v, want x-002 first", hits)
	}
}

func TestStage3Formulaforge11NormalizationAndStemming(t *testing.T) {
	cases := map[string][]string{
		"Green's theorem": {"green", "theorem"},
		"∇·F":             {"nabla", "dot", "f"},
		`\int_a^b`:        {"integral", "a", "b"},
		"χ²":              {"chi", "squared"},
		"eigen value":     {"eigen", "eigenvalue", "value"},
		"eigenvalue":      {"eigenvalue", "eigen", "value"},
	}
	for input, want := range cases {
		got := NormalizeTokens(input)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("NormalizeTokens(%q) = %v, want %v", input, got, want)
		}
	}
	stems := map[string]string{
		"limits": "limit", "integration": "integrate", "differentiating": "differentiate",
		"matrices": "matrix", "series": "series", "squared": "square",
		"invertibility": "invertible", "functions": "function",
	}
	for input, want := range stems {
		if got := Stem(input); got != want {
			t.Errorf("Stem(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestStage3Formulaforge11GraphExplanation(t *testing.T) {
	sheets := allSheets(t)
	baseline := SearchWithMethod(sheets, "eigenvalue", 20, MethodBaseline)
	pool := map[string]bool{}
	for _, h := range baseline {
		pool[h.Sheet+"/"+h.Form.ID] = true
	}
	hits := SearchWithMethod(sheets, "eigenvalue", 10, MethodGraphRerank)
	if len(hits) == 0 {
		t.Fatal("graph rerank returned no hits")
	}
	explained := 0
	for _, h := range hits {
		if !pool[h.Sheet+"/"+h.Form.ID] {
			t.Errorf("graph rerank introduced %s/%s from outside the baseline pool", h.Sheet, h.Form.ID)
		}
		if !strings.Contains(h.Explanation, "graph context:") {
			t.Errorf("hit %s/%s explanation %q does not name the graph signal", h.Sheet, h.Form.ID, h.Explanation)
		}
		if strings.Contains(h.Explanation, "also matched (") {
			explained++
		}
	}
	if explained == 0 {
		t.Error("no hit explained a graph-context bonus on a linked topic")
	}
}

func TestStage3Formulaforge11BaselineUnchanged(t *testing.T) {
	f := &models.Formula{
		ID: "any-id", Name: "Alpha rule", Topic: "Beta", Tags: []string{"gamma"},
		Description: "delta epsilon", Latex: `\zeta + alpha`,
	}
	// name 3 + topic 2 + description 1 + latex-only 0.5; alpha is in
	// the name, so its LaTeX appearance adds nothing.
	if got := ScoreFormula(f, []string{"alpha", "beta", "gamma", "delta", "zeta"}); got != 3+2+2+1+0.5 {
		t.Errorf("ScoreFormula = %.2f, want 8.50", got)
	}
	sheets := allSheets(t)
	a := Search(sheets, "chain rule", 10)
	b := SearchWithMethod(sheets, "chain rule", 10, DefaultMethod)
	if len(a) != len(b) || len(a) == 0 || a[0].Form.ID != b[0].Form.ID {
		t.Error("Search does not use DefaultMethod")
	}
	if _, err := ParseMethod("not-a-method"); err == nil {
		t.Error("ParseMethod accepted an unknown method")
	}
}
