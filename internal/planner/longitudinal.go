package planner

import (
	"math"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/attempts"
)

// LongitudinalPrediction is one walk-forward prediction: the
// probability the baseline assigned to an attempt using only
// strictly earlier attempts from the same session, beside what
// actually happened. Keeping every prediction in the result makes
// the evaluation auditable attempt by attempt instead of a single
// score that has to be trusted.
type LongitudinalPrediction struct {
	Timestamp   time.Time
	FormulaID   string
	ItemType    string
	Probability float64
	Correct     bool
	// PriorAttempts and PriorCorrect count the same-session,
	// same-formula attempts strictly before this one that the
	// probability trained on.
	PriorAttempts int
	PriorCorrect  int
	// ModelEstimate is always true and Label always carries
	// MasteryLabel, as with every probability from this package.
	ModelEstimate bool
	Label         string
}

// LongitudinalResult scores the transparent baseline walk-forward
// over one session's recorded history, against the fixed 0.5
// prior scored on exactly the same attempts. The prior is the
// floor that says "no information": a baseline that cannot beat
// it on a history has learned nothing from that history, and the
// result says so plainly rather than hiding behind one number.
type LongitudinalResult struct {
	SessionID string
	// Attempts is the session's total recorded attempts.
	Attempts int
	// Predictions is how many attempts were scored, after the
	// warm-up below. Zero is a defined empty result: every metric
	// is 0, because a score over nothing is not a result.
	Predictions int
	// MinHistory is the warm-up: an attempt is scored only once
	// at least this many earlier attempts from the same session
	// exist. Warm-up attempts still train later predictions.
	MinHistory int
	// Brier, LogLoss, and Accuracy describe the baseline;
	// PriorBrier, PriorLogLoss, and PriorAccuracy describe the
	// fixed 0.5 prior on the same scored attempts.
	Brier         float64
	LogLoss       float64
	Accuracy      float64
	PriorBrier    float64
	PriorLogLoss  float64
	PriorAccuracy float64
	// Detail holds every scored prediction in timestamp order.
	Detail        []LongitudinalPrediction
	ModelEstimate bool
	Label         string
}

// EvaluateLongitudinal is the longitudinal evaluation over a real
// recorded history. It walks one session's attempts in timestamp
// order and, for each attempt past the warm-up, predicts it from
// the tabulated correctness of strictly earlier attempts at the
// same formula in the same session, then scores the prediction.
// Attempts sharing a timestamp never train each other: the whole
// same-timestamp group is predicted from the counts before it.
// Other sessions never enter training or scoring, so there is no
// cross-student leakage, and later attempts can never move an
// earlier prediction. Nothing is tuned on the history being
// scored; the smoothing and the prior are fixed by the baseline
// definition, so the same history always gives the same result.
//
// A negative minHistory is treated as zero. The result describes
// this baseline on this one history; it is not a claim about
// learning in general, and with no recorded history it is the
// defined empty result.
func EvaluateLongitudinal(list []attempts.Attempt, sessionID string, minHistory int) LongitudinalResult {
	if minHistory < 0 {
		minHistory = 0
	}
	res := LongitudinalResult{
		SessionID:     sessionID,
		MinHistory:    minHistory,
		Detail:        []LongitudinalPrediction{},
		ModelEstimate: true,
		Label:         MasteryLabel,
	}
	history := make([]attempts.Attempt, 0, len(list))
	for _, a := range list {
		if a.SessionID == sessionID {
			history = append(history, a)
		}
	}
	attempts.SortAttempts(history)
	res.Attempts = len(history)

	type tally struct{ attempts, correct int }
	byFormula := map[string]*tally{}
	seen := 0 // earlier attempts from this session, any formula
	var brier, logLoss, priorBrier, priorLogLoss float64
	accurate, priorAccurate := 0, 0

	for i := 0; i < len(history); {
		// Predict the whole same-timestamp group from the counts
		// as they stand, then fold the group into training. An
		// attempt therefore never trains on itself or on a
		// simultaneous attempt.
		j := i
		for j < len(history) && history[j].Timestamp.Equal(history[i].Timestamp) {
			j++
		}
		for _, a := range history[i:j] {
			if seen < minHistory {
				continue
			}
			t := byFormula[a.FormulaID]
			priorAttempts, priorCorrect := 0, 0
			if t != nil {
				priorAttempts, priorCorrect = t.attempts, t.correct
			}
			p := float64(priorCorrect+1) / float64(priorAttempts+2)
			y := 0.0
			if a.Correct {
				y = 1.0
			}
			brier += (p - y) * (p - y)
			priorBrier += (0.5 - y) * (0.5 - y)
			clipped := math.Min(math.Max(p, 1e-15), 1-1e-15)
			logLoss += -(y*math.Log(clipped) + (1-y)*math.Log(1-clipped))
			priorLogLoss += math.Log(2)
			if (p >= 0.5) == a.Correct {
				accurate++
			}
			// The prior predicts correct at exactly 0.5, the same
			// tie rule as the baseline, so the comparison is even.
			if a.Correct {
				priorAccurate++
			}
			res.Detail = append(res.Detail, LongitudinalPrediction{
				Timestamp:     a.Timestamp.UTC(),
				FormulaID:     a.FormulaID,
				ItemType:      a.ItemType,
				Probability:   p,
				Correct:       a.Correct,
				PriorAttempts: priorAttempts,
				PriorCorrect:  priorCorrect,
				ModelEstimate: true,
				Label:         MasteryLabel,
			})
		}
		for _, a := range history[i:j] {
			t := byFormula[a.FormulaID]
			if t == nil {
				t = &tally{}
				byFormula[a.FormulaID] = t
			}
			t.attempts++
			if a.Correct {
				t.correct++
			}
			seen++
		}
		i = j
	}

	res.Predictions = len(res.Detail)
	if res.Predictions > 0 {
		n := float64(res.Predictions)
		res.Brier = brier / n
		res.LogLoss = logLoss / n
		res.Accuracy = float64(accurate) / n
		res.PriorBrier = priorBrier / n
		res.PriorLogLoss = priorLogLoss / n
		res.PriorAccuracy = float64(priorAccurate) / n
	}
	return res
}
