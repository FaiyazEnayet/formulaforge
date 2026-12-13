package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/attempts"
	"github.com/FaiyazEnayet/formulaforge/internal/planner"
	"github.com/FaiyazEnayet/formulaforge/internal/practice"
)

func runFF15Cmd(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(input))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// TestStage3Formulaforge15Part2PracticeOptIn is the end-to-end
// privacy check: practice without the opt-in flag creates zero
// telemetry files, practice with it records the graded attempts
// under one stable anonymous session, and naming a directory
// without opting in is an error that creates nothing.
func TestStage3Formulaforge15Part2PracticeOptIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")

	if _, err := runFF15Cmd(t, "y\nn\n", "practice", "phy131", "--mode", "state", "--n", "2"); err != nil {
		t.Fatalf("practice without opt-in: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("practice without opt-in created %s (stat err = %v)", dir, err)
	}

	if _, err := runFF15Cmd(t, "y\nn\n", "practice", "phy131", "--mode", "state", "--n", "2",
		"--attempts-dir", dir); err == nil {
		t.Fatal("practice with --attempts-dir but no opt-in succeeded, want an error")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected practice created %s (stat err = %v)", dir, err)
	}

	if _, err := runFF15Cmd(t, "y\nn\n", "practice", "phy131", "--mode", "state", "--n", "2",
		"--record-attempts", "--attempts-dir", dir); err != nil {
		t.Fatalf("practice with opt-in: %v", err)
	}
	store := attempts.Open(dir, false)
	list, err := store.Load()
	if err != nil || len(list) != 2 {
		t.Fatalf("recorded attempts = %d, %v; want 2", len(list), err)
	}
	session, err := store.PeekSessionID()
	if err != nil || session == "" {
		t.Fatalf("persisted session = %q, %v", session, err)
	}
	known, unknown := 0, 0
	for _, a := range list {
		if a.SessionID != session || a.ItemType != attempts.ItemState {
			t.Errorf("recorded attempt = %+v, want session %s state item", a, session)
		}
		if a.LatencyMillis == nil || *a.LatencyMillis < 0 {
			t.Errorf("recorded attempt latency = %v, want measured", a.LatencyMillis)
		}
		switch a.SelfReport {
		case attempts.SelfReportKnown:
			known++
			if !a.Correct {
				t.Errorf("known self-report recorded as incorrect: %+v", a)
			}
		case attempts.SelfReportUnknown:
			unknown++
			if a.Correct {
				t.Errorf("unknown self-report recorded as correct: %+v", a)
			}
		default:
			t.Errorf("state attempt self-report = %q, want known or unknown", a.SelfReport)
		}
	}
	if known != 1 || unknown != 1 {
		t.Fatalf("self-reports known/unknown = %d/%d, want 1/1", known, unknown)
	}

	// A second opted-in session reuses the same anonymous id.
	if _, err := runFF15Cmd(t, "y\ny\n", "practice", "phy131", "--mode", "state", "--n", "2",
		"--record-attempts", "--attempts-dir", dir); err != nil {
		t.Fatalf("second practice with opt-in: %v", err)
	}
	list, err = store.Load()
	if err != nil || len(list) != 4 {
		t.Fatalf("attempts after second session = %d, %v; want 4", len(list), err)
	}
	for _, a := range list {
		if a.SessionID != session {
			t.Fatalf("session id changed between runs: %q vs %q", a.SessionID, session)
		}
	}
}

// TestStage3Formulaforge15Part2AttemptsCommands covers the export,
// evaluate, and delete commands end to end, including the numeric
// acceptance: the round-trip deletes 100% of the records under
// the documented scope, and read-only commands on an untouched
// store create zero files.
func TestStage3Formulaforge15Part2AttemptsCommands(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")

	out, err := runFF15Cmd(t, "", "attempts", "export", "--attempts-dir", dir)
	if err != nil || !strings.Contains(out, `"attempts": []`) {
		t.Fatalf("export of untouched store = %q, %v; want empty export", out, err)
	}
	out, err = runFF15Cmd(t, "", "attempts", "evaluate", "--attempts-dir", dir)
	if err != nil || !strings.Contains(out, "no recorded attempts") ||
		!strings.Contains(out, planner.MasteryLabel) {
		t.Fatalf("evaluate of untouched store = %q, %v", out, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only attempts commands created %s (stat err = %v)", dir, err)
	}

	if _, err := runFF15Cmd(t, "y\nn\ny\nn\ny\nn\n", "practice", "phy131", "--mode", "state", "--n", "6",
		"--record-attempts", "--attempts-dir", dir); err != nil {
		t.Fatalf("practice with opt-in: %v", err)
	}

	exported, err := runFF15Cmd(t, "", "attempts", "export", "--attempts-dir", dir)
	if err != nil {
		t.Fatalf("attempts export: %v", err)
	}
	again, err := runFF15Cmd(t, "", "attempts", "export", "--attempts-dir", dir)
	if err != nil || again != exported {
		t.Fatalf("export is not deterministic (err = %v)", err)
	}
	if n := strings.Count(exported, `"formula_id"`); n != 6 {
		t.Fatalf("export holds %d records, want 6:\n%s", n, exported)
	}

	out, err = runFF15Cmd(t, "", "attempts", "evaluate", "--attempts-dir", dir, "--min-history", "2")
	if err != nil {
		t.Fatalf("attempts evaluate: %v", err)
	}
	for _, want := range []string{"recorded attempts: 6, scored predictions: 4", "baseline", "fixed 0.5 prior", planner.MasteryLabel} {
		if !strings.Contains(out, want) {
			t.Errorf("evaluate output missing %q:\n%s", want, out)
		}
	}

	// Delete without confirmation deletes nothing.
	if _, err := runFF15Cmd(t, "", "attempts", "delete", "--attempts-dir", dir); err == nil {
		t.Fatal("attempts delete without --yes succeeded, want an error")
	}
	if list, err := attempts.Open(dir, false).Load(); err != nil || len(list) != 6 {
		t.Fatalf("unconfirmed delete removed records: %d remain, %v", len(list), err)
	}

	out, err = runFF15Cmd(t, "", "attempts", "delete", "--attempts-dir", dir, "--yes")
	if err != nil || !strings.Contains(out, "deleted 6 recorded attempts") {
		t.Fatalf("attempts delete = %q, %v; want 6 deleted", out, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store remains after delete (stat err = %v), want 100%% removed", err)
	}
	out, err = runFF15Cmd(t, "", "attempts", "export", "--attempts-dir", dir)
	if err != nil || !strings.Contains(out, `"attempts": []`) {
		t.Fatalf("export after delete = %q, %v; want empty", out, err)
	}
}

// TestStage3Formulaforge15Part2AttemptsFromSummary pins how each
// quiz mode maps onto a record: order questions record the
// formula that had to be learned first, derive and order carry no
// self-report, and state carries the learner's report.
func TestStage3Formulaforge15Part2AttemptsFromSummary(t *testing.T) {
	summary := practice.Summary{Results: []practice.Result{
		{Question: practice.Question{Type: practice.TypeDerive, Formula: "chain_rule"}, OK: true},
		{Question: practice.Question{Type: practice.TypeOrder, First: "integral_def", Second: "chain_rule", Answer: "chain_rule"}, OK: false, Answer: "integral_def"},
		{Question: practice.Question{Type: practice.TypeState, Formula: "product_rule"}, OK: false, SelfReport: "n"},
	}}
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	starts := []time.Time{base, base.Add(time.Minute), base.Add(2 * time.Minute)}
	latencies := []time.Duration{1500 * time.Millisecond, 2 * time.Second, 500 * time.Millisecond}
	got := attemptsFromSummary(summary, "anon-session-a", starts, latencies, base)
	if len(got) != 3 {
		t.Fatalf("attempts = %d, want 3", len(got))
	}
	want := []struct {
		formula, item, selfReport string
		correct                   bool
		latency                   int64
	}{
		{"chain_rule", attempts.ItemDerive, attempts.SelfReportNone, true, 1500},
		{"chain_rule", attempts.ItemOrder, attempts.SelfReportNone, false, 2000},
		{"product_rule", attempts.ItemState, attempts.SelfReportUnknown, false, 500},
	}
	for i, w := range want {
		a := got[i]
		if a.FormulaID != w.formula || a.ItemType != w.item || a.SelfReport != w.selfReport ||
			a.Correct != w.correct || a.LatencyMillis == nil || *a.LatencyMillis != w.latency ||
			!a.Timestamp.Equal(starts[i]) || a.SessionID != "anon-session-a" {
			t.Errorf("attempt %d = %+v, want formula %s item %s self-report %s correct %v latency %d",
				i, a, w.formula, w.item, w.selfReport, w.correct, w.latency)
		}
		if err := a.Validate(); err != nil {
			t.Errorf("attempt %d does not validate: %v", i, err)
		}
	}
}
