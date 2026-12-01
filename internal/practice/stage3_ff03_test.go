package practice

import (
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// Same synthetic sheet as the models FF-03 fixture: c derives from
// [a] or [b]; d derives from [a, b] or [c]; e derives from [a]
// through an alternative path only; f derives from [a] under an
// unreviewed rule only.
const ff03SheetYAML = `
course: TEST
title: FF-03 fixture
formulas:
  - id: a
    name: A
    topic: T
    latex: a
  - id: b
    name: B
    topic: T
    latex: b
  - id: c
    name: C
    topic: T
    latex: c
    derives_from: [a]
    alt_derives_from: [[b]]
  - id: d
    name: D
    topic: T
    latex: d
    derives_from: [a, b]
    alt_derives_from: [[c]]
  - id: e
    name: E
    topic: T
    latex: e
    alt_derives_from: [[a]]
  - id: f
    name: F
    topic: T
    latex: f
    derives_from: [a]
    derivation_rules: [{status: unreviewed}]
`

func loadFF03Graph(t *testing.T) *graph.Graph {
	t.Helper()
	s, err := models.Load([]byte(ff03SheetYAML))
	if err != nil {
		t.Fatal(err)
	}
	return graph.New(s)
}

func TestStage3Formulaforge03AnyCompletePathCounts(t *testing.T) {
	g := loadFF03Graph(t)
	// Each alternative path alone is a perfect answer for c.
	for _, ans := range [][]string{{"a"}, {"b"}} {
		r := CheckDerive(g, "c", ans)
		if r.F1 != 1.0 || r.Precision != 1.0 || r.Recall != 1.0 {
			t.Errorf("CheckDerive(c, %v) = %+v, want a perfect score", ans, r)
		}
	}
	// Either path alone is perfect for d as well.
	for _, ans := range [][]string{{"a", "b"}, {"c"}} {
		r := CheckDerive(g, "d", ans)
		if r.F1 != 1.0 {
			t.Errorf("CheckDerive(d, %v) F1 = %f, want 1.0", ans, r.F1)
		}
	}
	// The alternative-only node e is graded on its one path.
	if r := CheckDerive(g, "e", []string{"a"}); r.F1 != 1.0 {
		t.Errorf("CheckDerive(e, [a]) F1 = %f, want 1.0", r.F1)
	}
}

func TestStage3Formulaforge03UnionAnswerIsNotPerfect(t *testing.T) {
	g := loadFF03Graph(t)
	// Naming the union of the alternative paths is not a derivation:
	// no single path is [a, b] for c.
	r := CheckDerive(g, "c", []string{"a", "b"})
	if r.F1 == 1.0 {
		t.Errorf("union answer scored perfectly: %+v", r)
	}
	if r.Precision != 0.5 {
		t.Errorf("union answer precision = %f, want 0.5 (one of two named ids is extra)", r.Precision)
	}
}

func TestStage3Formulaforge03IncompletePathFails(t *testing.T) {
	g := loadFF03Graph(t)
	// Half of the [a, b] path for d, with no other complete path.
	r := CheckDerive(g, "d", []string{"a"})
	if r.F1 == 1.0 {
		t.Errorf("incomplete path scored perfectly: %+v", r)
	}
	if r.F1 <= 0 || r.F1 >= 1 {
		t.Errorf("incomplete path F1 = %f, want strictly between 0 and 1", r.F1)
	}
	// An empty answer fails.
	if r := CheckDerive(g, "c", nil); r.F1 != 0.0 {
		t.Errorf("empty answer F1 = %f, want 0", r.F1)
	}
	// A wrong id fails.
	if r := CheckDerive(g, "c", []string{"d"}); r.F1 != 0.0 {
		t.Errorf("wrong answer F1 = %f, want 0", r.F1)
	}
}

func TestStage3Formulaforge03UnreviewedPathDoesNotCount(t *testing.T) {
	g := loadFF03Graph(t)
	// f derives from [a] only under an unreviewed rule, so naming
	// a does not count as a derivation.
	r := CheckDerive(g, "f", []string{"a"})
	if r.F1 != 0.0 {
		t.Errorf("CheckDerive(f, [a]) F1 = %f, want 0: the only path is unreviewed", r.F1)
	}
}

func TestStage3Formulaforge03OrderQuestionsOnlyAskMandatoryPairs(t *testing.T) {
	g := loadFF03Graph(t)
	qs := GenOrderQuestions(g, 10, 7)
	// The only mandatory pair on this sheet is (a, e): a is the
	// single member of e's only path. Alternative-only ancestors
	// of c and d are never asked as mandatory.
	if len(qs) != 1 {
		t.Fatalf("got %d order questions, want 1", len(qs))
	}
	q := qs[0]
	if q.Answer != "a" || (q.First != "a" && q.Second != "a") {
		t.Errorf("question = %+v, want the (a, e) pair with answer a", q)
	}
	other := q.First
	if other == "a" {
		other = q.Second
	}
	if other != "e" {
		t.Errorf("question pair = (%s, %s), want (a, e)", q.First, q.Second)
	}
}

func TestStage3Formulaforge03OrderPoolUnchangedOnShippedSheets(t *testing.T) {
	// No shipped sheet uses alternative paths, so the mandatory
	// pairs are exactly the structural ancestor pairs there.
	for _, name := range []string{"phy131", "cse213", "ams261"} {
		s, err := models.LoadSheetByName(name)
		if err != nil {
			t.Fatal(err)
		}
		g := graph.New(s)
		qs := GenOrderQuestions(g, 100000, 7)
		pairs := 0
		for _, a := range g.Nodes {
			pairs += len(g.Descendants(a))
		}
		if len(qs) != pairs {
			t.Errorf("%s: %d order questions, want %d (all ancestor pairs)", name, len(qs), pairs)
		}
	}
}

func TestStage3Formulaforge03RunSessionAcceptsAlternativePath(t *testing.T) {
	g := loadFF03Graph(t)
	qs := GenDeriveQuestions(g, 10, 7)
	if len(qs) == 0 {
		t.Fatal("no derive questions generated")
	}
	// Answer every derive question with one complete path (the
	// first certified path), which must count as correct.
	answerOf := func(q Question) []string {
		paths := g.Paths[q.Formula]
		if len(paths) == 0 {
			return nil
		}
		return append([]string{}, paths[0]...)
	}
	s := RunSession(g, qs, answerOf)
	if s.Correct != s.Total {
		t.Errorf("session scored %d/%d with a complete path per question", s.Correct, s.Total)
	}
	// Answering c with the union of its paths must not count.
	s2 := RunSession(g, []Question{{Type: TypeDerive, Formula: "c"}}, func(q Question) []string {
		return []string{"a", "b"}
	})
	if s2.Correct != 0 {
		t.Error("union answer counted as correct in a session")
	}
}
