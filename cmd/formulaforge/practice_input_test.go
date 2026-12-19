package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runPracticeInput(t *testing.T, input string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(input))
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(%v): %v\n%s", args, err, out.String())
	}
	return out.String()
}

// TestPracticeInputEndedGradesNothingUnanswered pins the honesty
// rule for practice input: when stdin ends (closed terminal, short
// pipe), the session stops and unanswered questions are neither
// graded nor recorded. Before this fix an ended order session
// silently counted every remaining question as choice 2, so zero
// input could score points and pollute the opt-in attempt record
// with answers nobody gave.
func TestPracticeInputEndedGradesNothingUnanswered(t *testing.T) {
	for _, mode := range []string{"derive", "order", "state"} {
		out := runPracticeInput(t, "", "practice", "phy131", "--mode", mode, "--n", "3")
		if !strings.Contains(out, "input ended") {
			t.Errorf("%s with no input: output lacks the input-ended note:\n%s", mode, out)
		}
		if !strings.Contains(out, "score: 0/0") {
			t.Errorf("%s with no input: want score 0/0 (nothing answered, nothing graded):\n%s", mode, out)
		}
	}

	// One real answer, then the input ends: only that answer counts.
	out := runPracticeInput(t, "y\n", "practice", "phy131", "--mode", "state", "--n", "3")
	if !strings.Contains(out, "score: 1/1") {
		t.Errorf("state with one answer then EOF: want score 1/1:\n%s", out)
	}

	// Recording follows the same rule: one answered question records
	// exactly one attempt, however many were queued.
	dir := filepath.Join(t.TempDir(), "attempts")
	out = runPracticeInput(t, "y\n", "practice", "phy131", "--mode", "state", "--n", "3",
		"--record-attempts", "--attempts-dir", dir)
	if !strings.Contains(out, "recorded 1 attempts") {
		t.Errorf("recorded session: want exactly 1 recorded attempt:\n%s", out)
	}
	data, err := os.ReadFile(filepath.Join(dir, "attempts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(strings.TrimSpace(string(data)), "\n") + 1; lines != 1 {
		t.Errorf("attempts.jsonl has %d records, want 1:\n%s", lines, data)
	}
}

// TestPracticeInvalidChoiceReprompts pins that a typo at the order
// or state prompt asks again instead of being graded as the other
// choice (order) or as a self-reported miss (state).
func TestPracticeInvalidChoiceReprompts(t *testing.T) {
	// "3" is not a choice; the following "1" is the real answer, and
	// the session then ends at EOF with exactly one graded question.
	out := runPracticeInput(t, "3\n1\n", "practice", "phy131", "--mode", "order", "--n", "2")
	if !strings.Contains(out, "please answer 1 or 2") {
		t.Errorf("order typo: output lacks the re-prompt:\n%s", out)
	}
	if strings.Contains(out, "score: 0/2") || strings.Contains(out, "score: 1/2") || strings.Contains(out, "score: 2/2") {
		t.Errorf("order typo: two questions graded, want one:\n%s", out)
	}
	if !strings.Contains(out, "/1\n") && !strings.Contains(out, "/1 ") {
		t.Errorf("order typo: want a score out of 1 answered question:\n%s", out)
	}

	out = runPracticeInput(t, "maybe\ny\n", "practice", "phy131", "--mode", "state", "--n", "2")
	if !strings.Contains(out, "please answer y or n") {
		t.Errorf("state typo: output lacks the re-prompt:\n%s", out)
	}
	if !strings.Contains(out, "score: 1/1") {
		t.Errorf("state typo then y: want score 1/1:\n%s", out)
	}
}
