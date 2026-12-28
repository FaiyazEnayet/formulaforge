// Command formulaforge is the STEM formula-sheet studio CLI.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/FaiyazEnayet/formulaforge/internal/anki"
	"github.com/FaiyazEnayet/formulaforge/internal/dashboard"
	"github.com/FaiyazEnayet/formulaforge/internal/gif"
	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
	"github.com/FaiyazEnayet/formulaforge/internal/planner"
	"github.com/FaiyazEnayet/formulaforge/internal/practice"
	"github.com/FaiyazEnayet/formulaforge/internal/render"
	"github.com/FaiyazEnayet/formulaforge/internal/search"
	"github.com/FaiyazEnayet/formulaforge/internal/version"
)

// mustSheet resolves a sheet argument: a bare name is one of the
// embedded sheets, and a path to a YAML file is the student's own
// sheet (see models.IsSheetPath for the exact rule).
func mustSheet(name string) *models.Sheet {
	s, err := models.LoadSheet(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	return s
}

func mustGraph(s *models.Sheet) *graph.Graph {
	g := graph.New(s)
	if err := g.AssertAcyclic(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	return g
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:     "formulaforge",
		Short:   "Formula sheet studio for STEM students",
		Version: version.Version,
	}

	root.AddCommand(&cobra.Command{
		Use:   "sheets",
		Short: "List available sheets",
		Run: func(cmd *cobra.Command, args []string) {
			for _, name := range models.ListSheets() {
				s := mustSheet(name)
				fmt.Printf("%-10s %-8s %s (%d formulas)\n", name, s.Course, s.Title, len(s.Formulas))
			}
			fmt.Println("or bring your own sheet: formulaforge graph ./my-course.yaml (see examples/linear-algebra.yaml)")
		},
	})

	buildCmd := &cobra.Command{
		Use:   "build <sheet|file.yaml>",
		Short: "Render a sheet to printable HTML",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			sheet := mustSheet(args[0])
			out, _ := cmd.Flags().GetString("output")
			if out == "" {
				out = models.SheetLabel(args[0]) + ".html"
			}
			page, err := render.HTML(sheet)
			if err != nil {
				fatal(err)
			}
			if err := os.WriteFile(out, []byte(page), 0o644); err != nil {
				fatal(err)
			}
			fmt.Printf("built %s (%d formulas)\n", out, len(sheet.Formulas))
		},
	}
	buildCmd.Flags().StringP("output", "o", "", "output file")
	root.AddCommand(buildCmd)

	graphCmd := &cobra.Command{
		Use:   "graph <sheet|file.yaml>",
		Short: "Dependency graph stats and centrality",
		Args:  cobra.ExactArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if maxNodes, _ := cmd.Flags().GetInt("search-nodes"); maxNodes < 0 {
				return fmt.Errorf("search node cap must not be negative: %d (0 means no cap)", maxNodes)
			}
			if maxDur, _ := cmd.Flags().GetDuration("search-timeout"); maxDur < 0 {
				return fmt.Errorf("search timeout must not be negative: %s (0 means no cap)", maxDur)
			}
			return nil
		},
		Run: func(cmd *cobra.Command, args []string) {
			sheet := mustSheet(args[0])
			g := mustGraph(sheet)
			st, err := g.Stats()
			if err != nil {
				fatal(err)
			}
			// Prior knowledge is a study input in its own right,
			// not only a cost-aware planning input: it narrows the
			// target memorize set to what the student does not
			// already have, and on its own it reports what is
			// already derivable and what to learn next.
			priorSpec, _ := cmd.Flags().GetString("prior")
			prior := parsePriorSpec(priorSpec)
			var priorView *graph.PriorView
			if len(prior) > 0 {
				view, err := g.PriorView(prior, 5)
				if err != nil {
					fatal(err)
				}
				priorView = &view
				prior = view.Known
			}
			var tp *targetPlan
			if tg, _ := cmd.Flags().GetString("target"); tg != "" {
				var targets []string
				for _, t := range strings.Split(tg, ",") {
					if t = strings.TrimSpace(t); t != "" {
						targets = append(targets, t)
					}
				}
				maxNodes, _ := cmd.Flags().GetInt("search-nodes")
				maxDur, _ := cmd.Flags().GetDuration("search-timeout")
				if maxNodes > 0 || maxDur > 0 {
					res, err := g.MinMemorizeForBounded(context.Background(), targets, prior, graph.SearchBudget{MaxNodes: maxNodes, MaxDuration: maxDur})
					if err != nil {
						fatal(err)
					}
					w, err := g.DerivationWitnessFor(res)
					if err != nil {
						fatal(err)
					}
					if err := g.ReplayWitness(w); err != nil {
						fatal(err)
					}
					tp = &targetPlan{targets: targets, set: res.Set, proof: res.Proof, exact: res.Exact, witness: w, bounded: true, lowerBound: res.LowerBound, upperBound: res.UpperBound, nodesExpanded: res.NodesExpanded, nodesPruned: res.NodesPruned, elapsed: res.Elapsed}
				} else {
					ms, err := g.MinMemorizeFor(targets, prior)
					if err != nil {
						fatal(err)
					}
					w, err := g.DerivationWitness(targets, prior, ms)
					if err != nil {
						fatal(err)
					}
					w.SearchProof = graph.ProofOptimal
					if err := g.ReplayWitness(w); err != nil {
						fatal(err)
					}
					tp = &targetPlan{targets: targets, set: ms, proof: graph.ProofOptimal, exact: true, witness: w}
				}
			}
			var costPlan *planner.CostAwarePlan
			costOpts := costAwareOptionsFromFlags(cmd)
			objectivesFlag, _ := cmd.Flags().GetBool("objectives")
			explicitCostAware, _ := cmd.Flags().GetBool("cost-aware")
			if costOpts.enabled && !(objectivesFlag && !explicitCostAware) {
				if tp == nil {
					fatal(fmt.Errorf("cost-aware planning needs --target"))
				}
				p, err := buildCostAwarePlan(g, sheet, tp.targets, costOpts)
				if err != nil {
					fatal(err)
				}
				costPlan = p
			}
			var objectivePolicies []planner.PolicyResult
			if objectives, _ := cmd.Flags().GetBool("objectives"); objectives {
				if tp == nil {
					fatal(fmt.Errorf("--objectives needs --target"))
				}
				policies, err := buildObjectivePolicies(g, sheet, tp.targets, costOpts)
				if err != nil {
					fatal(err)
				}
				objectivePolicies = policies
			}
			var cmp *planner.Comparison
			if spec, _ := cmd.Flags().GetString("compare"); spec != "" {
				if tp == nil {
					fatal(fmt.Errorf("--compare needs --target"))
				}
				perturbations, err := parsePerturbationSpecs(spec)
				if err != nil {
					fatal(err)
				}
				c, err := planner.Compare(g, tp.targets, prior, nil, perturbations)
				if err != nil {
					fatal(err)
				}
				cmp = &c
			}
			asJSON, _ := cmd.Flags().GetBool("json")
			out, _ := cmd.Flags().GetString("output")
			if asJSON {
				levels, _ := g.Levels()
				nodes := make([]map[string]any, 0, len(sheet.Formulas))
				for i := range sheet.Formulas {
					f := &sheet.Formulas[i]
					nodes = append(nodes, map[string]any{
						"id": f.ID, "name": f.Name, "topic": f.Topic,
						"level": levels[f.ID], "leverage": g.Leverage(f.ID),
					})
				}
				var edges []map[string]string
				for _, n := range g.Nodes {
					for _, p := range g.Prereqs[n] {
						edges = append(edges, map[string]string{"from": p, "to": n})
					}
				}
				top := make([]map[string]any, 0, len(st.TopLeverage))
				for _, e := range st.TopLeverage {
					top = append(top, map[string]any{"id": e.ID, "unlocks": e.Leverage})
				}
				payload := map[string]any{
					"sheet": models.SheetLabel(args[0]), "nodes": nodes, "edges": edges,
					"stats": map[string]any{
						"nodes": st.Nodes, "edges": st.Edges, "depth": st.Depth,
						"waves": st.Waves, "roots": st.Roots, "leaves": st.Leaves,
						"min_memorize_set":  st.MinMemorizeSet,
						"min_memorize_size": len(st.MinMemorizeSet),
					},
					"top_leverage": top,
				}
				if priorView != nil {
					payload["prior_knowledge"] = priorViewJSON(sheet, priorView)
				}
				if tp != nil {
					payload["target_plan"] = witnessJSON(sheet, tp)
				}
				if cmp != nil {
					payload["counterfactual"] = cmp
				}
				if costPlan != nil {
					payload["cost_aware_plan"] = costPlan
				}
				if objectivePolicies != nil {
					payload["objective_policies"] = objectivePolicies
				}
				if out == "" {
					out = models.SheetLabel(args[0]) + ".graph.json"
				}
				data, _ := json.MarshalIndent(payload, "", "  ")
				if err := os.WriteFile(out, data, 0o644); err != nil {
					fatal(err)
				}
				fmt.Printf("wrote %s\n", out)
				return
			}
			fmt.Printf("%s %s\n", sheet.Course, sheet.Title)
			fmt.Printf("  formulas:   %d\n", st.Nodes)
			fmt.Printf("  derivations:%d\n", st.Edges)
			fmt.Printf("  study waves:%d (longest chain: %d)\n", st.Waves, st.Depth)
			fmt.Printf("  roots: %d, leaves: %d\n", st.Roots, st.Leaves)
			fmt.Println("  highest leverage (unlocks the most):")
			for _, e := range st.TopLeverage {
				f, _ := sheet.ByID(e.ID)
				fmt.Printf("    %s: %d\n", f.Name, e.Leverage)
			}
			fmt.Printf("  minimum memorize set (%d):\n", len(st.MinMemorizeSet))
			for _, id := range st.MinMemorizeSet {
				f, _ := sheet.ByID(id)
				fmt.Printf("    - %s\n", f.Name)
			}
			if priorView != nil {
				printPriorView(sheet, priorView)
			}
			if tp != nil {
				if tp.bounded {
					fmt.Printf("  set covering targets (%d, %s):\n", len(tp.set), tp.proof)
				} else {
					fmt.Printf("  smallest set covering targets (%d):\n", len(tp.set))
				}
				for _, id := range tp.set {
					f, _ := sheet.ByID(id)
					fmt.Printf("    - %s\n", f.Name)
				}
				if tp.bounded {
					fmt.Printf("  search: %s (lower bound %d, upper bound %d, gap %d, expanded %d, pruned %d, elapsed %s)\n", tp.proof, tp.lowerBound, tp.upperBound, tp.upperBound-tp.lowerBound, tp.nodesExpanded, tp.nodesPruned, tp.elapsed)
				}
				fmt.Printf("  witness replay: all %d targets derived from the set\n", len(tp.targets))
				if tp.bounded && !tp.exact {
					fmt.Println("  note: the search stopped early, so this set is feasible but not proven smallest; the witness proves coverage only, not optimality")
				}
				printWitness(sheet, tp.witness)
				if cmp != nil {
					printComparison(cmp)
				}
				if costPlan != nil {
					printCostAwarePlan(sheet, costPlan)
				}
				if objectivePolicies != nil {
					printObjectivePolicies(sheet, objectivePolicies)
				}
			}
		},
	}
	graphCmd.Flags().Bool("json", false, "emit JSON")
	graphCmd.Flags().String("target", "", "comma-separated formula ids: print the smallest memorize set covering just those")
	graphCmd.Flags().Int("search-nodes", 0, "with --target: stop the exact search after this many branch nodes (0 = no cap)")
	graphCmd.Flags().Duration("search-timeout", 0, "with --target: stop the exact search after this long (0 = no cap)")
	graphCmd.Flags().String("compare", "", "with --target: comma-separated perturbations to compare, e.g. remove-edge:c:t1,add-prior:c,set-cost:c:5")
	graphCmd.Flags().Bool("objectives", false, "with --target and --budget: compare the named objective-specific study policies (fewest memorized, minimum stated learning time, most targets at budget, most weighted importance at budget, robust coverage without uncertain links, plus the greedy heuristic)")
	graphCmd.Flags().Bool("cost-aware", false, "with --target: plan around documented acquisition costs (sheet acquisition_cost inputs, or --acquisition-costs) instead of formula counts")
	graphCmd.Flags().String("acquisition-costs", "", "with --target: comma-separated id=cost acquisition costs; unmentioned formulas default to unit cost unless --strict-costs")
	graphCmd.Flags().String("cost-source", "", "acquisition cost source: user-supplied or empirical (default: the sheet's stated source, else user-supplied)")
	graphCmd.Flags().String("cost-note", "", "what the acquisition costs represent and where they came from")
	graphCmd.Flags().Bool("strict-costs", false, "with cost-aware planning: error when a candidate formula has no stated cost, instead of the unit-cost default")
	graphCmd.Flags().String("prior", "", "comma-separated formula ids already known: reports what they already derive and what to learn next, and narrows a --target memorize set to what is not already known")
	graphCmd.Flags().String("target-weights", "", "partial coverage only: comma-separated target id=weight pairs; requires --budget")
	graphCmd.Flags().Float64("budget", 0, "partial coverage only: total acquisition cost budget; maximizes covered target weight within it")
	graphCmd.Flags().StringP("output", "o", "", "output file for --json")
	root.AddCommand(graphCmd)

	root.AddCommand(&cobra.Command{
		Use:   "study-order <sheet|file.yaml>",
		Short: "Topological study order in waves",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			sheet := mustSheet(args[0])
			g := mustGraph(sheet)
			waves, err := g.Waves()
			if err != nil {
				fatal(err)
			}
			for i, wave := range waves {
				fmt.Printf("Wave %d:\n", i+1)
				for _, id := range wave {
					f, _ := sheet.ByID(id)
					fmt.Printf("  - %s\n", f.Name)
				}
			}
		},
	})

	exportCmd := &cobra.Command{
		Use:   "export <sheet|file.yaml>",
		Short: "Export a sheet (html, pdf, tex, anki)",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			sheet := mustSheet(args[0])
			format, _ := cmd.Flags().GetString("format")
			out, _ := cmd.Flags().GetString("output")
			if out == "" {
				ext := map[string]string{"html": "html", "pdf": "pdf", "tex": "tex", "anki": "tsv"}[format]
				out = models.SheetLabel(args[0]) + "." + ext
			}
			switch format {
			case "html":
				page, err := render.HTML(sheet)
				if err != nil {
					fatal(err)
				}
				if err := os.WriteFile(out, []byte(page), 0o644); err != nil {
					fatal(err)
				}
			case "tex":
				doc, err := render.Latex(sheet)
				if err != nil {
					fatal(err)
				}
				if err := os.WriteFile(out, []byte(doc), 0o644); err != nil {
					fatal(err)
				}
				fmt.Println("  compile with: pdflatex", out)
			case "pdf":
				info, err := render.PDF(sheet, out)
				if err != nil {
					fatal(err)
				}
				fmt.Printf("  pages: %d — %s\n", info.Pages, info.Note)
			case "anki":
				rows, err := anki.ExportTSV(sheet, out)
				if err != nil {
					fatal(err)
				}
				fmt.Printf("  rows: %d (Front/Back/Topic — import via Anki > File > Import)\n", rows)
			default:
				fatal(fmt.Errorf("unknown format: %s (html, pdf, tex, anki)", format))
			}
			fmt.Printf("exported %s\n", out)
		},
	}
	exportCmd.Flags().String("format", "", "export format")
	_ = exportCmd.MarkFlagRequired("format")
	exportCmd.Flags().StringP("output", "o", "", "output file")
	root.AddCommand(exportCmd)

	searchCmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Full-text search across sheets",
		Args:  cobra.ExactArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			top, _ := cmd.Flags().GetInt("top")
			if top < 0 {
				return fmt.Errorf("result limit must not be negative: %d", top)
			}
			method, _ := cmd.Flags().GetString("method")
			if _, err := search.ParseMethod(method); err != nil {
				return err
			}
			return nil
		},
		Run: func(cmd *cobra.Command, args []string) {
			sheets, err := models.LoadAll()
			if err != nil {
				fatal(err)
			}
			only, _ := cmd.Flags().GetString("sheet")
			if only != "" {
				if models.IsSheetPath(only) {
					// Restricting search to the student's own
					// sheet file: hits are labelled by the
					// file's base name, like every other
					// output for a sheet file.
					s, err := models.LoadSheetFile(only)
					if err != nil {
						fatal(err)
					}
					sheets = map[string]*models.Sheet{models.SheetLabel(only): s}
				} else if s, ok := sheets[only]; ok {
					sheets = map[string]*models.Sheet{only: s}
				} else {
					fatal(fmt.Errorf("no sheet named %q", only))
				}
			}
			top, _ := cmd.Flags().GetInt("top")
			methodName, _ := cmd.Flags().GetString("method")
			method, err := search.ParseMethod(methodName)
			if err != nil {
				fatal(err)
			}
			explain, _ := cmd.Flags().GetBool("explain")
			hits := search.SearchWithMethod(sheets, args[0], top, method)
			if len(hits) == 0 {
				fmt.Println("no matches")
				return
			}
			for _, h := range hits {
				fmt.Printf("[%s] %s (%s)  score=%.1f\n", h.Sheet, h.Form.Name, h.Form.Topic, h.Score)
				if explain {
					fmt.Printf("    %s\n", h.Explanation)
				}
			}
		},
	}
	searchCmd.Flags().String("sheet", "", "restrict to one sheet: an embedded name or a path to your own sheet YAML file")
	searchCmd.Flags().Int("top", 10, "max results")
	searchCmd.Flags().String("method", string(search.DefaultMethod),
		"ranking method: baseline, normalized-symbols, stemming-synonyms, phrase, bm25, graph-rerank")
	searchCmd.Flags().Bool("explain", false, "show why each result matched")
	root.AddCommand(searchCmd)

	practiceCmd := &cobra.Command{
		Use:   "practice <sheet|file.yaml>",
		Short: "Quiz yourself on derivations",
		Args:  cobra.ExactArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			n, _ := cmd.Flags().GetInt("n")
			if n < 0 {
				return fmt.Errorf("quiz size must not be negative: %d", n)
			}
			record, _ := cmd.Flags().GetBool("record-attempts")
			dir, _ := cmd.Flags().GetString("attempts-dir")
			if dir != "" && !record {
				return fmt.Errorf("--attempts-dir only chooses where records go; add --record-attempts to opt in to recording")
			}
			return nil
		},
		Run: func(cmd *cobra.Command, args []string) {
			sheet := mustSheet(args[0])
			g := mustGraph(sheet)
			mode, _ := cmd.Flags().GetString("mode")
			n, _ := cmd.Flags().GetInt("n")
			seed, _ := cmd.Flags().GetInt64("seed")
			var questions []practice.Question
			var err error
			switch mode {
			case "derive":
				questions, err = practice.GenDeriveQuestions(g, n, seed)
			case "order":
				questions, err = practice.GenOrderQuestions(g, n, seed)
			case "state":
				questions, err = practice.GenStateQuestions(g, n, seed)
			default:
				fatal(fmt.Errorf("unknown mode: %s", mode))
			}
			if err != nil {
				fatal(err)
			}
			if len(questions) == 0 {
				fmt.Println("no questions available for this mode")
				return
			}
			nameOf := map[string]string{}
			for i := range sheet.Formulas {
				nameOf[sheet.Formulas[i].ID] = sheet.Formulas[i].Name
			}
			record, _ := cmd.Flags().GetBool("record-attempts")
			out := cmd.OutOrStdout()
			var starts []time.Time
			var latencies []time.Duration
			in := bufio.NewReader(cmd.InOrStdin())
			// ask returns the answer and whether one was given. Input
			// ending mid-session (closed terminal, short pipe) is not
			// an answer: the question is left ungraded and unrecorded
			// instead of counting as a default choice. A typo at a
			// choice prompt asks again rather than being graded as
			// the other choice.
			ask := func(q practice.Question) ([]string, bool) {
				switch q.Type {
				case practice.TypeDerive:
					fmt.Fprintf(out, "\nDERIVE: '%s' builds on which formulas?\n", nameOf[q.Formula])
					fmt.Fprintln(out, "  (comma-separated ids; name one complete set that together derives it)")
					fmt.Fprintln(out, "  (available: "+strings.Join(sortedKeys(g.Nodes), ", ")+")")
					line, ok := readAnswerLine(in)
					if !ok {
						return nil, false
					}
					return strings.Split(line, ","), true
				case practice.TypeOrder:
					fmt.Fprintf(out, "\nORDER: which must be learned first?\n  1) %s\n  2) %s\n", nameOf[q.First], nameOf[q.Second])
					for {
						fmt.Fprint(out, "1 or 2 > ")
						line, ok := readAnswerLine(in)
						if !ok {
							return nil, false
						}
						switch strings.TrimSpace(line) {
						case "1":
							return []string{q.First}, true
						case "2":
							return []string{q.Second}, true
						default:
							fmt.Fprintln(out, "  please answer 1 or 2")
						}
					}
				default:
					f, _ := sheet.ByID(q.Formula)
					fmt.Fprintf(out, "\nSTATE: %s\n  %s\n", f.Name, f.Description)
					for {
						fmt.Fprint(out, "did you recall it? (y/n) > ")
						line, ok := readAnswerLine(in)
						if !ok {
							return nil, false
						}
						switch strings.ToLower(strings.TrimSpace(line)) {
						case "y", "yes", "n", "no":
							return []string{line}, true
						default:
							fmt.Fprintln(out, "  please answer y or n")
						}
					}
				}
			}
			var summary practice.Summary
			inputEnded := false
			for _, q := range questions {
				start := time.Now()
				answer, answered := ask(q)
				if !answered {
					inputEnded = true
					break
				}
				starts = append(starts, start)
				latencies = append(latencies, time.Since(start))
				one := practice.RunSession(g, []practice.Question{q}, func(practice.Question) []string { return answer })
				summary.Results = append(summary.Results, one.Results...)
				summary.Correct += one.Correct
				summary.Total += one.Total
			}
			if inputEnded {
				fmt.Fprintf(out, "\ninput ended, session stopped after %d of %d questions; unanswered questions are not graded or recorded\n", summary.Total, len(questions))
			}
			fmt.Fprintf(out, "\nscore: %d/%d\n", summary.Correct, summary.Total)
			if record {
				dirFlag, _ := cmd.Flags().GetString("attempts-dir")
				dir, err := resolveAttemptsDir(dirFlag)
				if err != nil {
					fatal(err)
				}
				recorded, sessionID, err := recordPracticeSession(dir, summary, starts, latencies)
				if err != nil {
					fatal(fmt.Errorf("record attempts: %w", err))
				}
				fmt.Fprintf(out, "recorded %d attempts locally in %s (anonymous session %s)\n", recorded, dir, sessionID)
				fmt.Fprintln(out, "export, evaluate, or delete them any time with: formulaforge attempts export|evaluate|delete")
			}
			for _, r := range summary.Results {
				if !r.OK && r.Question.Type == practice.TypeDerive {
					f, _ := sheet.ByID(r.Question.Formula)
					expl := sheet.DerivationExplanation(f)
					var ways []string
					for _, p := range expl.Paths {
						ways = append(ways, strings.Join(sheet.Names(p), " and "))
					}
					fmt.Fprintf(out, "  miss: %s -> %s\n", nameOf[r.Question.Formula], strings.Join(ways, "  OR  "))
				}
			}
		},
	}
	practiceCmd.Flags().String("mode", "derive", "quiz mode: derive, order, state")
	practiceCmd.Flags().Int("n", 10, "number of questions")
	practiceCmd.Flags().Int64("seed", 7, "random seed")
	practiceCmd.Flags().Bool("record-attempts", false, "opt in to recording attempts locally (off by default; nothing is recorded or created without it)")
	practiceCmd.Flags().String("attempts-dir", "", "with --record-attempts: attempt store directory (default: per-user config dir)")
	root.AddCommand(practiceCmd)
	root.AddCommand(newAttemptsCmd())
	root.AddCommand(newRecomputeCmd())
	root.AddCommand(newUnitsCmd())

	dashCmd := &cobra.Command{
		Use:   "dashboard",
		Short: "Generate the interactive HTML dashboard",
		Run: func(cmd *cobra.Command, args []string) {
			out, _ := cmd.Flags().GetString("output")
			if out == "" {
				out = "docs/dashboard.html"
			}
			if err := dashboard.Build(out); err != nil {
				fatal(err)
			}
			fi, _ := os.Stat(out)
			fmt.Printf("dashboard -> %s (%.1f MB)\n", out, float64(fi.Size())/1e6)
		},
	}
	dashCmd.Flags().StringP("output", "o", "", "output file")
	root.AddCommand(dashCmd)

	showcaseCmd := &cobra.Command{
		Use:   "export-showcase",
		Short: "Regenerate scripts/showcase-data.json from the engine",
		Run: func(cmd *cobra.Command, args []string) {
			sheet, _ := cmd.Flags().GetString("sheet")
			out, _ := cmd.Flags().GetString("output")
			if out == "" {
				out = "scripts/showcase-data.json"
			}
			exp, err := dashboard.ExportShowcase(sheet)
			if err != nil {
				fatal(err)
			}
			if err := dashboard.WriteShowcase(out, out, exp); err != nil {
				fatal(err)
			}
			fmt.Printf("showcase -> %s (sheet %s, source %s, curve %s)\n", out, exp.Provenance.SourceFile, exp.Provenance.SourceSHA256[:12], exp.Provenance.CurveSHA256[:12])
		},
	}
	showcaseCmd.Flags().String("sheet", "phy131", "sheet to export")
	showcaseCmd.Flags().StringP("output", "o", "", "output file")
	root.AddCommand(showcaseCmd)

	gifCmd := &cobra.Command{
		Use:   "demogif",
		Short: "Render the animated demo GIF",
		Run: func(cmd *cobra.Command, args []string) {
			sheet, _ := cmd.Flags().GetString("sheet")
			out, _ := cmd.Flags().GetString("output")
			if out == "" {
				out = "docs/demo.gif"
			}
			if err := gif.Build(sheet, out); err != nil {
				fatal(err)
			}
			fi, _ := os.Stat(out)
			fmt.Printf("gif -> %s (%.2f MB)\n", out, float64(fi.Size())/1e6)
		},
	}
	gifCmd.Flags().String("sheet", "phy131", "sheet to animate")
	gifCmd.Flags().StringP("output", "o", "", "output file")
	root.AddCommand(gifCmd)

	return root
}

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

// targetPlan is the result of a --target search: the memorize set,
// the proof status of the search that produced it, and the
// derivation witness explaining it.
type targetPlan struct {
	targets       []string
	set           []string
	proof         graph.ProofStatus
	exact         bool
	witness       graph.DerivationWitness
	bounded       bool
	lowerBound    int
	upperBound    int
	nodesExpanded int
	nodesPruned   int
	elapsed       time.Duration
}

func formulaName(sheet *models.Sheet, id string) string {
	if f, err := sheet.ByID(id); err == nil {
		return f.Name
	}
	return id
}

// nameList renders ids as display names, capped so a root that
// derives half the sheet does not flood the terminal. The JSON
// output always carries the full lists.
func nameList(sheet *models.Sheet, ids []string, cap int) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, formulaName(sheet, id))
	}
	if cap > 0 && len(names) > cap {
		return strings.Join(names[:cap], ", ") + fmt.Sprintf(", and %d more", len(names)-cap)
	}
	return strings.Join(names, ", ")
}

// printPriorView prints the study picture from prior knowledge:
// what is already derivable, what is still out of reach, the best
// next formulas by exact marginal gain, and the memorize set for
// the rest of the sheet.
func printPriorView(sheet *models.Sheet, view *graph.PriorView) {
	fmt.Printf("  prior knowledge (%d known: %s):\n", len(view.Known), nameList(sheet, view.Known, 10))
	if len(view.Derivable) > 0 {
		fmt.Printf("    already derivable (%d): %s\n", len(view.Derivable), nameList(sheet, view.Derivable, 10))
	} else {
		fmt.Println("    already derivable (0)")
	}
	fmt.Printf("    not yet derivable: %d\n", len(view.Remaining))
	if len(view.Next) > 0 {
		fmt.Println("    best next to learn (by what each one makes derivable):")
		for _, step := range view.Next {
			fmt.Printf("      - %s: makes %d more derivable\n", formulaName(sheet, step.ID), len(step.Unlocks))
		}
	}
	fmt.Printf("    memorize set for the rest of the sheet (%d): %s\n",
		len(view.MemorizeRest), nameList(sheet, view.MemorizeRest, 10))
}

// priorViewJSON renders the prior-knowledge view as structured
// output with full id lists.
func priorViewJSON(sheet *models.Sheet, view *graph.PriorView) map[string]any {
	next := make([]map[string]any, 0, len(view.Next))
	for _, step := range view.Next {
		next = append(next, map[string]any{
			"id":      step.ID,
			"name":    formulaName(sheet, step.ID),
			"unlocks": step.Unlocks,
		})
	}
	return map[string]any{
		"known":              view.Known,
		"derivable_now":      view.Derivable,
		"remaining":          view.Remaining,
		"next_to_learn":      next,
		"memorize_rest":      view.MemorizeRest,
		"memorize_rest_size": len(view.MemorizeRest),
	}
}

// printWitness prints a derivation witness as ordered rule firings
// with provenance and statuses, plus the uncertainty flag.
func printWitness(sheet *models.Sheet, w graph.DerivationWitness) {
	fmt.Printf("  derivation witness (%d steps, in study order):\n", len(w.Steps))
	for i, step := range w.Steps {
		prereqs := make([]string, 0, len(step.Prerequisites))
		for _, p := range step.Prerequisites {
			prereqs = append(prereqs, formulaName(sheet, p))
		}
		provenance := ""
		if step.Statement != "" || step.Reference != "" {
			provenance = fmt.Sprintf(" [%s | %s]", step.Statement, step.Reference)
		}
		assumed := ""
		if step.Assumptions != "" {
			assumed = fmt.Sprintf(" (assumes: %s)", step.Assumptions)
		}
		fmt.Printf("    %d. %s from %s%s (%s)%s\n", i+1, formulaName(sheet, step.Formula), strings.Join(prereqs, ", "), provenance, step.Status, assumed)
	}
	for _, status := range []graph.FormulaStatus{graph.StatusKnown, graph.StatusMemorized, graph.StatusDerived, graph.StatusAssumed} {
		var ids []string
		for id, s := range w.Statuses {
			if s == status {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		sort.Strings(ids)
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			names = append(names, formulaName(sheet, id))
		}
		fmt.Printf("  %s: %s\n", status, strings.Join(names, ", "))
	}
	if w.Uncertain {
		fmt.Printf("  uncertainty: %d formulas in this plan carry unreviewed derivation paths: %s\n", len(w.UncertainFormulas), strings.Join(w.UncertainFormulas, ", "))
	} else {
		fmt.Println("  uncertainty: none, every edge in this plan is reviewed")
	}
	if w.CertifiedOptimal() {
		fmt.Println("  proof: OPTIMAL, the search ran to completion, so this set is proven smallest; the witness on its own proves coverage only")
	} else if w.SearchProof != "" {
		fmt.Printf("  proof: %s, the witness proves coverage only, not optimality\n", w.SearchProof)
	}
}

// witnessJSON renders a target plan as structured output.
func witnessJSON(sheet *models.Sheet, tp *targetPlan) map[string]any {
	w := tp.witness
	steps := make([]map[string]any, 0, len(w.Steps))
	for _, step := range w.Steps {
		prereqs := make([]map[string]string, 0, len(step.Prerequisites))
		for _, p := range step.Prerequisites {
			prereqs = append(prereqs, map[string]string{"id": p, "name": formulaName(sheet, p)})
		}
		steps = append(steps, map[string]any{
			"formula":       step.Formula,
			"name":          formulaName(sheet, step.Formula),
			"prerequisites": prereqs,
			"rule_index":    step.RuleIndex,
			"statement":     step.Statement,
			"reference":     step.Reference,
			"assumptions":   step.Assumptions,
			"status":        string(step.Status),
		})
	}
	statuses := map[string]string{}
	for id, s := range w.Statuses {
		statuses[id] = string(s)
	}
	return map[string]any{
		"targets":            tp.targets,
		"prior":              w.Prior,
		"memorize_set":       tp.set,
		"proof":              string(tp.proof),
		"certified_optimal":  w.CertifiedOptimal(),
		"steps":              steps,
		"statuses":           statuses,
		"uncertain":          w.Uncertain,
		"uncertain_formulas": w.UncertainFormulas,
	}
}

// parsePerturbationSpecs parses --compare specs: remove-edge:FROM:TO,
// add-prior:ID, remove-prior:ID, set-cost:ID:N.
func parsePerturbationSpecs(spec string) ([]planner.Perturbation, error) {
	var out []planner.Perturbation
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, ":")
		switch fields[0] {
		case "remove-edge":
			if len(fields) != 3 || fields[1] == "" || fields[2] == "" {
				return nil, fmt.Errorf("bad perturbation %q, want remove-edge:FROM:TO", part)
			}
			out = append(out, planner.Perturbation{Kind: planner.PerturbRemoveEdge, From: fields[1], To: fields[2]})
		case "add-prior":
			if len(fields) != 2 || fields[1] == "" {
				return nil, fmt.Errorf("bad perturbation %q, want add-prior:ID", part)
			}
			out = append(out, planner.Perturbation{Kind: planner.PerturbAddPrior, ID: fields[1]})
		case "remove-prior":
			if len(fields) != 2 || fields[1] == "" {
				return nil, fmt.Errorf("bad perturbation %q, want remove-prior:ID", part)
			}
			out = append(out, planner.Perturbation{Kind: planner.PerturbRemovePrior, ID: fields[1]})
		case "set-cost":
			if len(fields) != 3 || fields[1] == "" {
				return nil, fmt.Errorf("bad perturbation %q, want set-cost:ID:N", part)
			}
			n, err := strconv.Atoi(fields[2])
			if err != nil {
				return nil, fmt.Errorf("bad perturbation %q: cost is not a number", part)
			}
			out = append(out, planner.Perturbation{Kind: planner.PerturbSetCost, ID: fields[1], Cost: n})
		default:
			return nil, fmt.Errorf("unknown perturbation %q", fields[0])
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("--compare needs at least one perturbation")
	}
	return out, nil
}

// printComparison prints a counterfactual comparison against its baseline.
func printComparison(cmp *planner.Comparison) {
	fmt.Printf("  counterfactuals (baseline: %d formulas, cost %d):\n", len(cmp.Baseline.MemorizeSet), cmp.Baseline.Cost)
	for _, ch := range cmp.Changes {
		if !ch.Changed {
			fmt.Printf("    %s: no change (set %v, cost %d)\n", ch.Perturbation, ch.Plan.MemorizeSet, ch.Plan.Cost)
			continue
		}
		added, removed := "none", "none"
		if len(ch.Added) > 0 {
			added = strings.Join(ch.Added, ", ")
		}
		if len(ch.Removed) > 0 {
			removed = strings.Join(ch.Removed, ", ")
		}
		fmt.Printf("    %s: set %v (size %+d, cost %+d); added %s; removed %s\n", ch.Perturbation, ch.Plan.MemorizeSet, ch.SizeDelta, ch.CostDelta, added, removed)
	}
}

// costAwareOptions carries the graph command's cost-aware flags.
// Planning around costs is opt-in: enabled is set only when the
// user passes --cost-aware or one of the cost flags, and the count
// plan above it is unchanged either way.
type costAwareOptions struct {
	enabled     bool
	costsSpec   string
	source      string
	note        string
	strict      bool
	priorSpec   string
	weightsSpec string
	budget      float64
	budgetSet   bool
}

func costAwareOptionsFromFlags(cmd *cobra.Command) costAwareOptions {
	var o costAwareOptions
	o.enabled, _ = cmd.Flags().GetBool("cost-aware")
	o.costsSpec, _ = cmd.Flags().GetString("acquisition-costs")
	o.source, _ = cmd.Flags().GetString("cost-source")
	o.note, _ = cmd.Flags().GetString("cost-note")
	o.strict, _ = cmd.Flags().GetBool("strict-costs")
	o.priorSpec, _ = cmd.Flags().GetString("prior")
	o.weightsSpec, _ = cmd.Flags().GetString("target-weights")
	o.budget, _ = cmd.Flags().GetFloat64("budget")
	o.budgetSet = cmd.Flags().Changed("budget")
	// Prior knowledge alone does not switch on cost-aware
	// planning: it is a study input for the graph command (what
	// is already derivable, what to learn next, and a target set
	// narrowed to what is not already known). It feeds the
	// cost-aware and objective planners only when one of their
	// own flags asks for them.
	if o.costsSpec != "" || o.source != "" || o.note != "" || o.strict ||
		o.weightsSpec != "" || o.budgetSet {
		o.enabled = true
	}
	return o
}

// buildCostAwarePlan resolves the documented cost model (command
// line costs, else the sheet's acquisition_cost inputs, else unit
// costs stated as such) and runs the objective the flags select:
// full coverage by default, partial coverage when a budget is set.
// Target weights without a budget are an error, because weights
// exist only in the partial-coverage objective.
func buildCostAwarePlan(g *graph.Graph, sheet *models.Sheet, targets []string, o costAwareOptions) (*planner.CostAwarePlan, error) {
	if o.weightsSpec != "" && !o.budgetSet {
		return nil, fmt.Errorf("--target-weights needs --budget: target weights exist only in the partial-coverage objective")
	}
	costs, err := resolveAcquisitionCosts(sheet, o)
	if err != nil {
		return nil, err
	}
	prior := parsePriorSpec(o.priorSpec)
	var plan planner.CostAwarePlan
	if o.budgetSet {
		var weights map[string]float64
		if o.weightsSpec != "" {
			weights, err = parseIDFloatSpec(o.weightsSpec, "target weight")
			if err != nil {
				return nil, err
			}
		}
		plan, err = planner.PartialCoverageFor(g, targets, prior, costs, weights, o.budget)
	} else {
		plan, err = planner.MinCostFor(g, targets, prior, costs)
	}
	if err != nil {
		return nil, err
	}
	return &plan, nil
}

// parseIDFloatSpec parses comma-separated id=value pairs.
func parseIDFloatSpec(spec, what string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, value, ok := strings.Cut(part, "=")
		id = strings.TrimSpace(id)
		if !ok || id == "" {
			return nil, fmt.Errorf("bad %s %q, want id=value", what, part)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("duplicate %s for %s", what, id)
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return nil, fmt.Errorf("bad %s %q: value is not a number", what, part)
		}
		out[id] = v
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s spec needs at least one id=value pair", what)
	}
	return out, nil
}

// resolveAcquisitionCosts resolves the documented cost model:
// command line costs, else the sheet's acquisition_cost inputs,
// else unit costs stated as such.
func resolveAcquisitionCosts(sheet *models.Sheet, o costAwareOptions) (planner.AcquisitionCosts, error) {
	costs := planner.AcquisitionCosts{}
	if o.costsSpec != "" {
		parsed, err := parseIDFloatSpec(o.costsSpec, "acquisition cost")
		if err != nil {
			return costs, err
		}
		costs.Costs = parsed
		costs.Source = planner.CostSourceUserSupplied
		costs.Note = "supplied on the command line"
	} else {
		sheetCosts, source, note, err := sheet.AcquisitionCostInputs()
		if err != nil {
			return costs, err
		}
		costs.Costs = sheetCosts
		if source != "" {
			costs.Source = planner.CostSource(source)
			costs.Note = note
		} else {
			costs.Source = planner.CostSourceUserSupplied
			costs.Note = "no stated costs; every formula at unit cost"
		}
	}
	if o.source != "" {
		costs.Source = planner.CostSource(o.source)
	}
	if o.note != "" {
		costs.Note = o.note
	}
	if o.strict {
		costs.Missing = planner.MissingCostError
	}
	return costs, nil
}

// parsePriorSpec parses the comma-separated prior-knowledge ids.
func parsePriorSpec(spec string) []string {
	var prior []string
	for _, id := range strings.Split(spec, ",") {
		if id = strings.TrimSpace(id); id != "" {
			prior = append(prior, id)
		}
	}
	return prior
}

// buildObjectivePolicies runs the named objective-specific study
// policies (FF-09). The stated learning times come from the same
// documented cost model as cost-aware planning, target weights
// become target importance, and a budget is required because the
// budgeted policies are part of the comparison.
func buildObjectivePolicies(g *graph.Graph, sheet *models.Sheet, targets []string, o costAwareOptions) ([]planner.PolicyResult, error) {
	if !o.budgetSet {
		return nil, fmt.Errorf("--objectives needs --budget: the budgeted policies compare answers at a stated learning-time budget")
	}
	costs, err := resolveAcquisitionCosts(sheet, o)
	if err != nil {
		return nil, err
	}
	var importance map[string]float64
	if o.weightsSpec != "" {
		importance, err = parseIDFloatSpec(o.weightsSpec, "target weight")
		if err != nil {
			return nil, err
		}
	}
	budget := o.budget
	return planner.CompareObjectivePolicies(g, planner.ObjectiveRequest{
		Targets:      targets,
		Prior:        parsePriorSpec(o.priorSpec),
		LearningTime: &costs,
		Importance:   importance,
		Budget:       &budget,
	})
}

// printObjectivePolicies prints every named policy with its
// explanation, solution kind, set, and objective value, so no set
// reads as best in a universal sense.
func printObjectivePolicies(sheet *models.Sheet, policies []planner.PolicyResult) {
	fmt.Println("  objective-specific study policies:")
	for _, p := range policies {
		fmt.Printf("    %s (%s): %g %s, total stated learning time %g\n",
			p.Objective, p.SolutionKind, p.ObjectiveValue, p.ObjectiveUnit, p.TotalLearningTime)
		fmt.Printf("      %s\n", p.Explanation)
		for _, id := range p.Set {
			f, _ := sheet.ByID(id)
			fmt.Printf("      - %s\n", f.Name)
		}
		if len(p.UncoveredTargets) > 0 {
			fmt.Printf("      uncovered targets: %s\n", strings.Join(p.UncoveredTargets, ", "))
		}
	}
}

// printCostAwarePlan prints the objective, chosen set, total,
// assumptions, and the sensitivity entries that would move the set.
// The full sensitivity report is in the JSON output.
func printCostAwarePlan(sheet *models.Sheet, plan *planner.CostAwarePlan) {
	fmt.Printf("  cost-aware plan (%s, %s):\n", plan.Objective, plan.OptimalityStatus)
	fmt.Printf("    objective: %s\n", plan.ObjectiveDefinition)
	for _, id := range plan.ChosenNodes {
		f, _ := sheet.ByID(id)
		fmt.Printf("    - %s (cost %g)\n", f.Name, plan.AcquisitionCosts[id])
	}
	fmt.Printf("    total objective: %g\n", plan.TotalObjective)
	if plan.Budget != nil {
		fmt.Printf("    covered weight: %g within budget %g; uncovered targets: %s\n",
			plan.CoveredWeight, *plan.Budget, strings.Join(plan.UncoveredTargets, ", "))
	}
	fmt.Println("    assumptions:")
	for _, a := range plan.Assumptions {
		fmt.Printf("      - %s\n", a)
	}
	changed := 0
	for _, s := range plan.Sensitivity {
		if s.SetChanged {
			changed++
			fmt.Printf("    sensitivity: %s %s (%g to %g) changes the set to %v at total %g\n",
				s.ID, s.Perturbation, s.BaseCost, s.PerturbedCost, s.ChosenNodes, s.NewTotalObjective)
		}
	}
	fmt.Printf("    sensitivity: %d of %d single-cost perturbations change the chosen set (full report in --json)\n",
		changed, len(plan.Sensitivity))
}

// readAnswerLine reads one answer line. The second result is false
// when the input ended before any answer was given, so callers can
// tell a closed input apart from a blank answer: a blank line is an
// answer, end of input is not. A final line without a trailing
// newline still counts as an answer.
func readAnswerLine(in *bufio.Reader) (string, bool) {
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimRight(line, "\r\n"), true
}

func sortedKeys(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}
