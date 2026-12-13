package planner

import (
	"math"
	"testing"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/attempts"
)

var ff15p2Base = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func ff15p2Attempt(minutes int, formula string, correct bool, session string) attempts.Attempt {
	return attempts.NewAttempt(formula, ff15p2Base.Add(time.Duration(minutes)*time.Minute),
		attempts.ItemDerive, correct, nil, attempts.SelfReportNone, session)
}

// TestStage3Formulaforge15Part2LongitudinalKnownAnswer pins the
// walk-forward arithmetic on a hand-computed history. Warm-up is
// 2 attempts; the four scored predictions are 0.75 against wrong,
// 0.5 against wrong, 1/3 against correct, and 0.6 against
// correct, giving Brier 0.354, log loss 0.922, accuracy 0.25. The
// fixed prior on the same attempts gives 0.25, ln 2, and 0.5: on
// this tiny history the baseline is worse than the prior, and the
// result reports that plainly instead of hiding it.
func TestStage3Formulaforge15Part2LongitudinalKnownAnswer(t *testing.T) {
	history := []attempts.Attempt{
		ff15p2Attempt(0, "chain_rule", true, "anon-session-a"),
		ff15p2Attempt(10, "chain_rule", true, "anon-session-a"),
		ff15p2Attempt(20, "chain_rule", false, "anon-session-a"),
		ff15p2Attempt(30, "integral_def", false, "anon-session-a"),
		ff15p2Attempt(40, "integral_def", true, "anon-session-a"),
		ff15p2Attempt(50, "chain_rule", true, "anon-session-a"),
	}
	res := EvaluateLongitudinal(history, "anon-session-a", 2)
	if res.Attempts != 6 || res.Predictions != 4 || len(res.Detail) != 4 {
		t.Fatalf("attempts/predictions = %d/%d (detail %d), want 6/4", res.Attempts, res.Predictions, len(res.Detail))
	}
	wantP := []float64{0.75, 0.5, 1.0 / 3.0, 0.6}
	wantPrior := [][2]int{{2, 2}, {0, 0}, {1, 0}, {3, 2}}
	for i, d := range res.Detail {
		if math.Abs(d.Probability-wantP[i]) > 1e-12 {
			t.Errorf("prediction %d probability = %v, want %v", i, d.Probability, wantP[i])
		}
		if d.PriorAttempts != wantPrior[i][0] || d.PriorCorrect != wantPrior[i][1] {
			t.Errorf("prediction %d trained on %d/%d, want %d/%d",
				i, d.PriorCorrect, d.PriorAttempts, wantPrior[i][1], wantPrior[i][0])
		}
		if !d.ModelEstimate || d.Label != MasteryLabel {
			t.Errorf("prediction %d lost its model-estimate label: %+v", i, d)
		}
	}
	if !res.ModelEstimate || res.Label != MasteryLabel {
		t.Fatalf("result lost its model-estimate label: %+v", res)
	}
	checks := map[string][2]float64{
		"brier":         {res.Brier, 0.3542361111111111},
		"logLoss":       {res.LogLoss, 0.9222198635},
		"accuracy":      {res.Accuracy, 0.25},
		"priorBrier":    {res.PriorBrier, 0.25},
		"priorLogLoss":  {res.PriorLogLoss, math.Log(2)},
		"priorAccuracy": {res.PriorAccuracy, 0.5},
	}
	for name, gotWant := range checks {
		if math.Abs(gotWant[0]-gotWant[1]) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, gotWant[0], gotWant[1])
		}
	}
}

// TestStage3Formulaforge15Part2LongitudinalNoLeakage checks the
// three leakage rules directly: another session's attempts move
// nothing, future attempts never move an earlier prediction, and
// simultaneous attempts never train each other.
func TestStage3Formulaforge15Part2LongitudinalNoLeakage(t *testing.T) {
	history := []attempts.Attempt{
		ff15p2Attempt(0, "chain_rule", true, "anon-session-a"),
		ff15p2Attempt(10, "chain_rule", true, "anon-session-a"),
		ff15p2Attempt(20, "chain_rule", false, "anon-session-a"),
		ff15p2Attempt(30, "chain_rule", true, "anon-session-a"),
	}
	base := EvaluateLongitudinal(history, "anon-session-a", 1)

	// Another session with opposite outcomes, interleaved.
	mixed := append([]attempts.Attempt{}, history...)
	for _, m := range []int{0, 10, 20, 30} {
		mixed = append(mixed, ff15p2Attempt(m, "chain_rule", false, "anon-session-b"))
	}
	got := EvaluateLongitudinal(mixed, "anon-session-a", 1)
	if got.Attempts != base.Attempts || got.Predictions != base.Predictions ||
		got.Brier != base.Brier || got.LogLoss != base.LogLoss || got.Accuracy != base.Accuracy {
		t.Fatalf("another session moved the evaluation: %+v vs %+v", got, base)
	}

	// Future attempts append predictions but never rewrite earlier
	// ones.
	extended := append(append([]attempts.Attempt{}, history...),
		ff15p2Attempt(40, "chain_rule", false, "anon-session-a"),
		ff15p2Attempt(50, "chain_rule", false, "anon-session-a"))
	got = EvaluateLongitudinal(extended, "anon-session-a", 1)
	if len(got.Detail) <= len(base.Detail) {
		t.Fatalf("extended history scored %d predictions, want more than %d", len(got.Detail), len(base.Detail))
	}
	for i, d := range base.Detail {
		if got.Detail[i] != d {
			t.Fatalf("future attempts rewrote prediction %d: %+v vs %+v", i, got.Detail[i], d)
		}
	}

	// Simultaneous attempts: both are predicted from the empty
	// prior, and only the later attempt trains on both.
	sameTime := []attempts.Attempt{
		ff15p2Attempt(0, "chain_rule", true, "anon-session-a"),
		ff15p2Attempt(0, "chain_rule", false, "anon-session-a"),
		ff15p2Attempt(10, "chain_rule", true, "anon-session-a"),
	}
	res := EvaluateLongitudinal(sameTime, "anon-session-a", 0)
	if res.Predictions != 3 {
		t.Fatalf("same-timestamp predictions = %d, want 3", res.Predictions)
	}
	for i := 0; i < 2; i++ {
		if res.Detail[i].PriorAttempts != 0 || res.Detail[i].Probability != 0.5 {
			t.Fatalf("simultaneous prediction %d trained on its twin: %+v", i, res.Detail[i])
		}
	}
	if res.Detail[2].PriorAttempts != 2 || res.Detail[2].PriorCorrect != 1 || res.Detail[2].Probability != 0.5 {
		t.Fatalf("later prediction = %+v, want training on both simultaneous attempts", res.Detail[2])
	}
}

// TestStage3Formulaforge15Part2LongitudinalEmpty checks the
// defined empty results: no history, a warm-up that covers the
// whole history, and an unknown session all score zero
// predictions rather than inventing a number.
func TestStage3Formulaforge15Part2LongitudinalEmpty(t *testing.T) {
	history := []attempts.Attempt{
		ff15p2Attempt(0, "chain_rule", true, "anon-session-a"),
		ff15p2Attempt(10, "chain_rule", false, "anon-session-a"),
	}
	for name, res := range map[string]LongitudinalResult{
		"no history":      EvaluateLongitudinal(nil, "anon-session-a", 0),
		"warm-up covers":  EvaluateLongitudinal(history, "anon-session-a", 5),
		"unknown session": EvaluateLongitudinal(history, "anon-session-z", 0),
	} {
		if res.Predictions != 0 || res.Brier != 0 || res.LogLoss != 0 || res.Accuracy != 0 {
			t.Errorf("%s: %+v, want zero predictions and zero metrics", name, res)
		}
		if !res.ModelEstimate || res.Label != MasteryLabel {
			t.Errorf("%s: result lost its model-estimate label", name)
		}
	}
	if res := EvaluateLongitudinal(history, "anon-session-a", -3); res.MinHistory != 0 {
		t.Errorf("negative min-history = %d, want treated as 0", res.MinHistory)
	}
}
