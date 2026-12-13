package planner

import (
	"math"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/attempts"
)

// MasteryLabel is attached to every mastery probability this
// package produces. The number is a model estimate from past quiz
// attempts, not a measurement of cognition, and it is labelled
// that way everywhere it appears.
const MasteryLabel = "model estimate, not measured cognition"

// MasteryEstimate is the transparent baseline estimate that a
// learner will answer one formula correctly next time: tabulated
// correctness for that session and formula, with Laplace
// smoothing, (correct + 1) / (attempts + 2). With no past
// attempts the estimate is the 0.5 prior. This baseline is chosen
// deliberately before any Bayesian or FSRS-style predictor: it is
// simple enough to recompute by hand, which is what makes it a
// useful floor for later models to beat.
type MasteryEstimate struct {
	SessionID string
	FormulaID string
	// Probability is the smoothed tabulated correctness in (0, 1).
	Probability float64
	// Attempts and Correct count only the past attempts the
	// estimate trained on.
	Attempts int
	Correct  int
	// Cutoff is the training boundary: only attempts strictly
	// before it were used.
	Cutoff time.Time
	// ModelEstimate is always true, and Label always carries
	// MasteryLabel, so a probability can never travel without its
	// qualification.
	ModelEstimate bool
	Label         string
}

// EstimateMastery trains only on one session's attempts at one
// formula strictly before cutoff, and estimates the probability
// of a correct future attempt. Attempts at or after the cutoff
// never influence the estimate, and neither do other sessions'
// attempts: there is no pooling across students, so one learner's
// record cannot leak into another learner's estimate.
func EstimateMastery(list []attempts.Attempt, sessionID, formulaID string, cutoff time.Time) MasteryEstimate {
	est := MasteryEstimate{
		SessionID:     sessionID,
		FormulaID:     formulaID,
		Cutoff:        cutoff.UTC(),
		ModelEstimate: true,
		Label:         MasteryLabel,
	}
	for _, a := range list {
		if a.SessionID != sessionID || a.FormulaID != formulaID {
			continue
		}
		if !a.Timestamp.Before(cutoff) {
			continue
		}
		est.Attempts++
		if a.Correct {
			est.Correct++
		}
	}
	est.Probability = float64(est.Correct+1) / float64(est.Attempts+2)
	return est
}

// HeldOutResult scores the baseline on future attempts it never
// trained on. Metrics are means over the held-out attempts; with
// zero held-out attempts every metric is 0 and Predictions says
// so, because a score over nothing is not a result.
type HeldOutResult struct {
	SessionID string
	Cutoff    time.Time
	// Predictions is the number of held-out attempts scored.
	Predictions int
	// Brier is the mean squared error of the predicted
	// probability against the observed outcome.
	Brier float64
	// LogLoss is the mean negative log likelihood, with
	// probabilities clipped to [1e-15, 1-1e-15].
	LogLoss float64
	// Accuracy is the fraction of held-out attempts where
	// predicting correct exactly when the probability is at
	// least 0.5 matched the outcome.
	Accuracy      float64
	ModelEstimate bool
	Label         string
}

// EvaluateHeldOut is the longitudinal evaluation discipline in one
// function: train on one session's attempts strictly before
// cutoff, predict that session's attempts at or after cutoff, and
// score the predictions. The held-out attempts never enter
// training, other sessions never enter either side, and the
// result is a description of this baseline on this split, not a
// claim about learning in general.
func EvaluateHeldOut(list []attempts.Attempt, sessionID string, cutoff time.Time) HeldOutResult {
	res := HeldOutResult{
		SessionID:     sessionID,
		Cutoff:        cutoff.UTC(),
		ModelEstimate: true,
		Label:         MasteryLabel,
	}
	heldOut := make([]attempts.Attempt, 0)
	for _, a := range list {
		if a.SessionID == sessionID && !a.Timestamp.Before(cutoff) {
			heldOut = append(heldOut, a)
		}
	}
	attempts.SortAttempts(heldOut)
	var brier, logLoss float64
	accurate := 0
	for _, a := range heldOut {
		p := EstimateMastery(list, sessionID, a.FormulaID, cutoff).Probability
		y := 0.0
		if a.Correct {
			y = 1.0
		}
		brier += (p - y) * (p - y)
		clipped := math.Min(math.Max(p, 1e-15), 1-1e-15)
		logLoss += -(y*math.Log(clipped) + (1-y)*math.Log(1-clipped))
		if (p >= 0.5) == a.Correct {
			accurate++
		}
	}
	res.Predictions = len(heldOut)
	if res.Predictions > 0 {
		n := float64(res.Predictions)
		res.Brier = brier / n
		res.LogLoss = logLoss / n
		res.Accuracy = float64(accurate) / n
	}
	return res
}
