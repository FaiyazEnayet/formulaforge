package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/FaiyazEnayet/formulaforge/internal/attempts"
	"github.com/FaiyazEnayet/formulaforge/internal/planner"
	"github.com/FaiyazEnayet/formulaforge/internal/practice"
)

// resolveAttemptsDir picks the store directory for a command: the
// explicit flag when given, otherwise the documented default
// (attempts.DefaultDir). Resolving creates nothing.
func resolveAttemptsDir(flag string) (string, error) {
	if strings.TrimSpace(flag) != "" {
		return flag, nil
	}
	return attempts.DefaultDir()
}

// attemptsFromSummary converts one graded practice session into
// attempt records. Derive and state questions record their
// formula; an order question records the formula that had to be
// learned first, since that is the knowledge being tested.
// Latency is the measured answer time per question, and a state
// question carries the learner's self-report. starts and
// latencies are parallel to summary.Results; a missing entry
// records the session end time and no latency rather than an
// invented value.
func attemptsFromSummary(summary practice.Summary, sessionID string, starts []time.Time, latencies []time.Duration, fallback time.Time) []attempts.Attempt {
	out := make([]attempts.Attempt, 0, len(summary.Results))
	for i, r := range summary.Results {
		formulaID := r.Question.Formula
		if r.Question.Type == practice.TypeOrder {
			formulaID = r.Question.Answer
		}
		ts := fallback
		if i < len(starts) && !starts[i].IsZero() {
			ts = starts[i]
		}
		var latency *int64
		if i < len(latencies) {
			ms := latencies[i].Milliseconds()
			if ms < 0 {
				ms = 0
			}
			latency = &ms
		}
		selfReport := attempts.SelfReportNone
		if r.Question.Type == practice.TypeState {
			if r.OK {
				selfReport = attempts.SelfReportKnown
			} else {
				selfReport = attempts.SelfReportUnknown
			}
		}
		out = append(out, attempts.NewAttempt(formulaID, ts, r.Question.Type, r.OK, latency, selfReport, sessionID))
	}
	return out
}

// recordPracticeSession stores one graded session after explicit
// opt-in. It is only called when the user passed
// --record-attempts; without that flag the practice command never
// touches the store, so no directory or file is created.
func recordPracticeSession(dir string, summary practice.Summary, starts []time.Time, latencies []time.Duration) (recorded int, sessionID string, err error) {
	store := attempts.Open(dir, true)
	sessionID, err = store.SessionID()
	if err != nil {
		return 0, "", err
	}
	for _, a := range attemptsFromSummary(summary, sessionID, starts, latencies, time.Now()) {
		if err := store.Record(a); err != nil {
			return recorded, sessionID, err
		}
		recorded++
	}
	return recorded, sessionID, nil
}

// newAttemptsCmd builds the local attempt-record commands. None
// of them records anything or creates the store directory: export
// and evaluate only read, and delete only removes. Recording
// happens solely in practice behind --record-attempts.
func newAttemptsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attempts",
		Short: "Local opt-in attempt records: export, delete, evaluate",
		Long: "Attempt records exist only if you opted in with practice --record-attempts.\n" +
			"They stay in one local directory (attempts.jsonl plus the anonymous session-id file),\n" +
			"with no remote service and no sync. These commands read or delete that local record;\n" +
			"they never record and never create the directory.",
	}

	exportCmd := &cobra.Command{
		Use:   "export",
		Short: "Print the recorded attempts as deterministic JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dirFlag, _ := cmd.Flags().GetString("attempts-dir")
			dir, err := resolveAttemptsDir(dirFlag)
			if err != nil {
				return err
			}
			data, err := attempts.Open(dir, false).Export()
			if err != nil {
				return err
			}
			out, _ := cmd.Flags().GetString("output")
			if out == "" {
				_, err = cmd.OutOrStdout().Write(data)
				return err
			}
			if err := os.WriteFile(out, data, 0o600); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "exported attempt records from %s to %s\n", dir, out)
			return nil
		},
	}
	exportCmd.Flags().String("attempts-dir", "", "attempt store directory (default: per-user config dir, or $"+attempts.DirEnvVar+")")
	exportCmd.Flags().StringP("output", "o", "", "write the export to this file instead of stdout")
	cmd.AddCommand(exportCmd)

	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete recorded attempts (all of them, or one session)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dirFlag, _ := cmd.Flags().GetString("attempts-dir")
			dir, err := resolveAttemptsDir(dirFlag)
			if err != nil {
				return err
			}
			session, _ := cmd.Flags().GetString("session")
			yes, _ := cmd.Flags().GetBool("yes")
			store := attempts.Open(dir, false)
			if !yes {
				list, err := store.Load()
				if err != nil {
					return err
				}
				scope := fmt.Sprintf("all %d recorded attempts and the anonymous session id in %s", len(list), dir)
				if session != "" {
					n := 0
					for _, a := range list {
						if a.SessionID == session {
							n++
						}
					}
					scope = fmt.Sprintf("%d recorded attempts for session %s in %s", n, session, dir)
				}
				return fmt.Errorf("nothing deleted: re-run with --yes to delete %s", scope)
			}
			var removed int
			if session != "" {
				removed, err = store.DeleteSession(session)
			} else {
				removed, err = store.DeleteAll()
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "deleted %d recorded attempts from %s\n", removed, dir)
			return nil
		},
	}
	deleteCmd.Flags().String("attempts-dir", "", "attempt store directory (default: per-user config dir, or $"+attempts.DirEnvVar+")")
	deleteCmd.Flags().String("session", "", "delete only this anonymous session id (default: everything)")
	deleteCmd.Flags().Bool("yes", false, "confirm the deletion")
	cmd.AddCommand(deleteCmd)

	evaluateCmd := &cobra.Command{
		Use:   "evaluate",
		Short: "Walk-forward evaluation of the mastery baseline on your recorded history",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dirFlag, _ := cmd.Flags().GetString("attempts-dir")
			dir, err := resolveAttemptsDir(dirFlag)
			if err != nil {
				return err
			}
			minHistory, _ := cmd.Flags().GetInt("min-history")
			if minHistory < 0 {
				return fmt.Errorf("min-history must not be negative: %d", minHistory)
			}
			store := attempts.Open(dir, false)
			list, err := store.Load()
			if err != nil {
				return err
			}
			session, _ := cmd.Flags().GetString("session")
			if session == "" {
				session, err = store.PeekSessionID()
				if err != nil {
					return err
				}
			}
			if session == "" {
				sessions := map[string]bool{}
				for _, a := range list {
					sessions[a.SessionID] = true
				}
				if len(sessions) == 1 {
					for id := range sessions {
						session = id
					}
				} else if len(sessions) > 1 {
					ids := make([]string, 0, len(sessions))
					for id := range sessions {
						ids = append(ids, id)
					}
					sort.Strings(ids)
					return fmt.Errorf("records hold %d sessions and no current session id; pick one with --session (%s)", len(ids), strings.Join(ids, ", "))
				}
			}
			out := cmd.OutOrStdout()
			if len(list) == 0 || session == "" {
				fmt.Fprintf(out, "no recorded attempts in %s\n", dir)
				fmt.Fprintln(out, "record some with: formulaforge practice <sheet> --record-attempts")
				fmt.Fprintf(out, "predictions: 0 (a score over nothing is not a result; %s)\n", planner.MasteryLabel)
				return nil
			}
			res := planner.EvaluateLongitudinal(list, session, minHistory)
			fmt.Fprintf(out, "session: %s\n", res.SessionID)
			fmt.Fprintf(out, "recorded attempts: %d, scored predictions: %d (warm-up: first %d attempts train only)\n", res.Attempts, res.Predictions, res.MinHistory)
			if res.Predictions == 0 {
				fmt.Fprintf(out, "not enough history to score yet; keep practicing with --record-attempts (%s)\n", planner.MasteryLabel)
				return nil
			}
			fmt.Fprintf(out, "baseline (tabulated correctness, Laplace smoothing): brier %.3f, log loss %.3f, accuracy %.3f\n", res.Brier, res.LogLoss, res.Accuracy)
			fmt.Fprintf(out, "fixed 0.5 prior on the same attempts:              brier %.3f, log loss %.3f, accuracy %.3f\n", res.PriorBrier, res.PriorLogLoss, res.PriorAccuracy)
			fmt.Fprintf(out, "each prediction trained only on strictly earlier attempts from this session; probabilities are a %s\n", planner.MasteryLabel)
			return nil
		},
	}
	evaluateCmd.Flags().String("attempts-dir", "", "attempt store directory (default: per-user config dir, or $"+attempts.DirEnvVar+")")
	evaluateCmd.Flags().String("session", "", "anonymous session id to evaluate (default: the current session)")
	evaluateCmd.Flags().Int("min-history", 5, "earlier attempts required before an attempt is scored")
	cmd.AddCommand(evaluateCmd)

	return cmd
}
