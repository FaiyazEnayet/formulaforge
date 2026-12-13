package planner

import (
	"math"
	"testing"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/attempts"
)

// ff15Fixture is the hand-built baseline fixture. One anonymous
// session, a cutoff at minute 100, and held-out attempts after it:
//
//	past chain_rule:   correct, correct, wrong, correct  -> (3+1)/(4+2) = 2/3
//	past integral_def: wrong, wrong                      -> (0+1)/(2+2) = 1/4
//	past product_rule: no attempts                       -> prior 1/2
//	held out: chain_rule correct, integral_def wrong, product_rule wrong
//
// A second session with opposite results is mixed in; it must
// never move the first session's estimates.
func ff15Fixture() (list []attempts.Attempt, cutoff time.Time) {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	at := func(minutes int, formula string, correct bool, session string) attempts.Attempt {
		return attempts.NewAttempt(formula, base.Add(time.Duration(minutes)*time.Minute),
			attempts.ItemDerive, correct, nil, attempts.SelfReportNone, session)
	}
	list = []attempts.Attempt{
		at(0, "chain_rule", true, "anon-session-a"),
		at(10, "chain_rule", true, "anon-session-a"),
		at(20, "chain_rule", false, "anon-session-a"),
		at(30, "chain_rule", true, "anon-session-a"),
		at(40, "integral_def", false, "anon-session-a"),
		at(50, "integral_def", false, "anon-session-a"),
		// Another session, opposite outcomes, same formulas.
		at(5, "chain_rule", false, "anon-session-b"),
		at(15, "chain_rule", false, "anon-session-b"),
		at(45, "integral_def", true, "anon-session-b"),
		// Held out: at and after the cutoff.
		at(100, "chain_rule", true, "anon-session-a"),
		at(110, "integral_def", false, "anon-session-a"),
		at(120, "product_rule", false, "anon-session-a"),
		at(105, "chain_rule", false, "anon-session-b"),
	}
	return list, base.Add(100 * time.Minute)
}

// ff15Oracle recomputes the baseline from the raw fixture with an
// independent loop, without calling EstimateMastery, so the test
// compares two implementations of the same definition.
func ff15Oracle(list []attempts.Attempt, session, formula string, cutoff time.Time) float64 {
	correct, total := 0, 0
	for _, a := range list {
		if a.SessionID == session && a.FormulaID == formula && a.Timestamp.Before(cutoff) {
			total++
			if a.Correct {
				correct++
			}
		}
	}
	return float64(correct+1) / float64(total+2)
}

// TestStage3Formulaforge15Part1BaselineOracle checks the baseline
// against hand-computed fixture values and the independent
// oracle, and that every probability carries its model-estimate
// label.
func TestStage3Formulaforge15Part1BaselineOracle(t *testing.T) {
	list, cutoff := ff15Fixture()
	want := map[string]float64{
		"chain_rule":   2.0 / 3.0,
		"integral_def": 1.0 / 4.0,
		"product_rule": 1.0 / 2.0,
	}
	for formula, expected := range want {
		est := EstimateMastery(list, "anon-session-a", formula, cutoff)
		if math.Abs(est.Probability-expected) > 1e-12 {
			t.Errorf("%s probability = %v, want hand-computed %v", formula, est.Probability, expected)
		}
		if oracle := ff15Oracle(list, "anon-session-a", formula, cutoff); math.Abs(est.Probability-oracle) > 1e-12 {
			t.Errorf("%s probability = %v, want oracle %v", formula, est.Probability, oracle)
		}
		if !est.ModelEstimate || est.Label != MasteryLabel {
			t.Errorf("%s estimate not marked as a model estimate: %+v", formula, est)
		}
		if est.Probability <= 0 || est.Probability >= 1 {
			t.Errorf("%s probability %v outside (0, 1)", formula, est.Probability)
		}
	}
	est := EstimateMastery(list, "anon-session-a", "chain_rule", cutoff)
	if est.Attempts != 4 || est.Correct != 3 {
		t.Errorf("chain_rule trained on %d attempts with %d correct, want 4 and 3", est.Attempts, est.Correct)
	}
}

// TestStage3Formulaforge15Part1PastOnlyNoCrossStudentLeakage
// checks the two leakage rules directly: attempts at or after the
// cutoff never change an estimate, and another session's attempts
// never change it either.
func TestStage3Formulaforge15Part1PastOnlyNoCrossStudentLeakage(t *testing.T) {
	list, cutoff := ff15Fixture()
	before := EstimateMastery(list, "anon-session-a", "chain_rule", cutoff)

	pastOnly := make([]attempts.Attempt, 0, len(list))
	ownOnly := make([]attempts.Attempt, 0, len(list))
	for _, a := range list {
		if a.Timestamp.Before(cutoff) {
			pastOnly = append(pastOnly, a)
		}
		if a.SessionID == "anon-session-a" {
			ownOnly = append(ownOnly, a)
		}
	}
	if got := EstimateMastery(pastOnly, "anon-session-a", "chain_rule", cutoff); got != before {
		t.Errorf("future attempts changed the estimate: %+v vs %+v", got, before)
	}
	if got := EstimateMastery(ownOnly, "anon-session-a", "chain_rule", cutoff); got != before {
		t.Errorf("another session changed the estimate: %+v vs %+v", got, before)
	}
	// An attempt exactly at the cutoff is held out, not training.
	atCutoff := EstimateMastery(list, "anon-session-a", "chain_rule", cutoff)
	if atCutoff.Attempts != 4 {
		t.Errorf("attempt at the cutoff trained the estimate: %d attempts, want 4", atCutoff.Attempts)
	}
}

// TestStage3Formulaforge15Part1HeldOutEvaluation scores the
// baseline on the fixture's future attempts and checks the
// metrics against hand-computed values. This is an arithmetic
// check on a hand fixture, not a learning result.
func TestStage3Formulaforge15Part1HeldOutEvaluation(t *testing.T) {
	list, cutoff := ff15Fixture()
	res := EvaluateHeldOut(list, "anon-session-a", cutoff)
	if res.Predictions != 3 {
		t.Fatalf("predictions = %d, want 3 held-out attempts", res.Predictions)
	}
	// Predictions 2/3, 1/4, 1/2 against outcomes 1, 0, 0.
	wantBrier := ((1.0/3.0)*(1.0/3.0) + 0.25*0.25 + 0.5*0.5) / 3
	wantLogLoss := -(math.Log(2.0/3.0) + math.Log(0.75) + math.Log(0.5)) / 3
	wantAccuracy := 2.0 / 3.0
	if math.Abs(res.Brier-wantBrier) > 1e-12 {
		t.Errorf("Brier = %v, want hand-computed %v", res.Brier, wantBrier)
	}
	if math.Abs(res.LogLoss-wantLogLoss) > 1e-12 {
		t.Errorf("log loss = %v, want hand-computed %v", res.LogLoss, wantLogLoss)
	}
	if math.Abs(res.Accuracy-wantAccuracy) > 1e-12 {
		t.Errorf("accuracy = %v, want hand-computed %v", res.Accuracy, wantAccuracy)
	}
	if !res.ModelEstimate || res.Label != MasteryLabel {
		t.Errorf("held-out result not marked as a model estimate: %+v", res)
	}

	// No held-out attempts is a defined empty result, not a score.
	empty := EvaluateHeldOut(list, "anon-session-a", cutoff.Add(24*time.Hour))
	if empty.Predictions != 0 || empty.Brier != 0 || empty.LogLoss != 0 || empty.Accuracy != 0 {
		t.Errorf("empty held-out result = %+v, want zero predictions and metrics", empty)
	}
	// The other session is evaluated on its own record only.
	other := EvaluateHeldOut(list, "anon-session-b", cutoff)
	if other.Predictions != 1 {
		t.Errorf("other session predictions = %d, want 1", other.Predictions)
	}
}
