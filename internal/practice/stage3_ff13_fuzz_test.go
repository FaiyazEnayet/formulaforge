package practice

import (
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

var ff13GraphOnce sync.Once
var ff13Graph *graph.Graph

func ff13GraphForFuzz() *graph.Graph {
	ff13GraphOnce.Do(func() {
		s, err := models.LoadSheetByName("phy131")
		if err != nil {
			panic(err)
		}
		ff13Graph = graph.New(s)
	})
	return ff13Graph
}

// TestStage3Formulaforge13 is the FF-13 regression test: negative quiz
// sizes are validation errors, never panics; generation is
// deterministic for a fixed seed; and a seeded pseudo-fuzz sweep over
// sizes and seeds never panics.
func TestStage3Formulaforge13(t *testing.T) {
	g := loadGraph(t, "phy131")

	// Negative sizes return validation errors from every generator.
	for _, n := range []int{-1, -2, -100} {
		if _, err := GenDeriveQuestions(g, n, 7); err == nil {
			t.Errorf("GenDeriveQuestions(%d): nil error, want a validation error", n)
		}
		if _, err := GenOrderQuestions(g, n, 7); err == nil {
			t.Errorf("GenOrderQuestions(%d): nil error, want a validation error", n)
		}
		if _, err := GenStateQuestions(g, n, 7); err == nil {
			t.Errorf("GenStateQuestions(%d): nil error, want a validation error", n)
		}
	}

	// Zero asks no questions and is not an error.
	for _, gen := range []func(*graph.Graph, int, int64) ([]Question, error){
		GenDeriveQuestions, GenOrderQuestions, GenStateQuestions,
	} {
		qs, err := gen(g, 0, 7)
		if err != nil {
			t.Errorf("generator(0): unexpected error %v", err)
		}
		if len(qs) != 0 {
			t.Errorf("generator(0): got %d questions, want 0", len(qs))
		}
	}

	// Errors are deterministic: the same bad size always reports the
	// same message.
	for _, n := range []int{-1, -7} {
		_, err1 := GenDeriveQuestions(g, n, 7)
		_, err2 := GenDeriveQuestions(g, n, 7)
		if err1.Error() != err2.Error() {
			t.Errorf("GenDeriveQuestions(%d): errors differ: %q vs %q", n, err1, err2)
		}
	}

	// Seeded pseudo-fuzz: random sizes (including negatives) and
	// seeds across all three generators must never panic, must
	// error exactly on negative sizes, and must be deterministic.
	rng := rand.New(rand.NewSource(13))
	for i := 0; i < 500; i++ {
		n := rng.Intn(60) - 10 // -10..49
		seed := rng.Int63()
		for _, gen := range []func(*graph.Graph, int, int64) ([]Question, error){
			GenDeriveQuestions, GenOrderQuestions, GenStateQuestions,
		} {
			qs1, err1 := gen(g, n, seed)
			qs2, err2 := gen(g, n, seed)
			if (err1 == nil) != (n >= 0) {
				t.Fatalf("iter %d: n=%d err=%v, want error exactly when n < 0", i, n, err1)
			}
			if n >= 0 {
				if err2 != nil {
					t.Fatalf("iter %d: second call errored: %v", i, err2)
				}
				if !reflect.DeepEqual(qs1, qs2) {
					t.Fatalf("iter %d: same seed gave different questions", i)
				}
				if len(qs1) > n {
					t.Fatalf("iter %d: got %d questions for n=%d", i, len(qs1), n)
				}
			}
		}
	}

	// Generation on an empty graph asks nothing and never panics,
	// at any non-negative size.
	empty := graph.New(&models.Sheet{})
	for _, n := range []int{0, 1, 10} {
		for _, gen := range []func(*graph.Graph, int, int64) ([]Question, error){
			GenDeriveQuestions, GenOrderQuestions, GenStateQuestions,
		} {
			qs, err := gen(empty, n, 7)
			if err != nil {
				t.Errorf("empty graph generator(%d): unexpected error %v", n, err)
			}
			if len(qs) != 0 {
				t.Errorf("empty graph generator(%d): got %d questions, want 0", n, len(qs))
			}
		}
	}
}

// FuzzGenQuestions feeds random sizes and seeds to every question
// generator: negative sizes must error, non-negative sizes must
// produce a deterministic question list, and nothing may panic.
func FuzzGenQuestions(f *testing.F) {
	f.Add(10, int64(7))
	f.Add(0, int64(7))
	f.Add(-1, int64(7))
	f.Add(-100, int64(0))
	f.Add(1000, int64(99))
	f.Fuzz(func(t *testing.T, n int, seed int64) {
		g := ff13GraphForFuzz()
		for _, gen := range []func(*graph.Graph, int, int64) ([]Question, error){
			GenDeriveQuestions, GenOrderQuestions, GenStateQuestions,
		} {
			qs1, err1 := gen(g, n, seed)
			qs2, err2 := gen(g, n, seed)
			if n < 0 {
				if err1 == nil || err2 == nil {
					t.Fatalf("n=%d: want a validation error, got %v / %v", n, err1, err2)
				}
				if err1.Error() != err2.Error() {
					t.Fatalf("n=%d: errors differ: %q vs %q", n, err1, err2)
				}
				continue
			}
			if err1 != nil || err2 != nil {
				t.Fatalf("n=%d: unexpected error %v / %v", n, err1, err2)
			}
			if !reflect.DeepEqual(qs1, qs2) {
				t.Fatalf("n=%d seed=%d: same seed gave different questions", n, seed)
			}
			if len(qs1) > n {
				t.Fatalf("n=%d: got %d questions", n, len(qs1))
			}
		}
	})
}

// FuzzCheckDerive feeds arbitrary formula ids and answer lists to
// the derive scorer: unknown ids score zero, never panic. The answer
// list arrives as one comma-separated string because fuzz arguments
// cannot be string slices.
func FuzzCheckDerive(f *testing.F) {
	f.Add("a", "b")
	f.Add("nope", "a,b")
	f.Add("", "")
	f.Fuzz(func(t *testing.T, fid string, givenCSV string) {
		g := ff13GraphForFuzz()
		var given []string
		if givenCSV != "" {
			given = strings.Split(givenCSV, ",")
		}
		r := CheckDerive(g, fid, given)
		if r.F1 < 0 || r.F1 > 1 {
			t.Fatalf("CheckDerive(%q): F1 = %f, want in [0,1]", fid, r.F1)
		}
	})
}
