package main

// The recompute command exposes the incremental engine
// (internal/graph.Engine) on the command line: start from a sheet
// and a known set, apply edits one at a time, and see exactly
// which formulas each edit re-evaluated and which ones flipped.
// Nothing is written back to the sheet file; the session is a
// what-if view whose final state is identical to a full recompute
// on the edited sheet.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// parseEditSpec parses one --edit value:
//
//	learn:<id>                 mark a formula known
//	forget:<id>                remove it from the known set
//	paths:<id>=<a,b>;<c>       replace its certified derivation
//	                           paths: commas join the prerequisites
//	                           of one path, semicolons separate
//	                           alternative paths, and paths:<id>=
//	                           with nothing after the = makes it a
//	                           root
//	add:<id>                   add a new root formula
//	add:<id>=<a,b>;<c>         add a formula with derivation paths
//	remove:<id>                remove a formula nothing references
func parseEditSpec(spec string) (graph.Edit, error) {
	kind, rest, ok := strings.Cut(spec, ":")
	if !ok || rest == "" {
		return graph.Edit{}, fmt.Errorf("bad edit %q, want learn:<id>, forget:<id>, paths:<id>=<a,b>;<c>, add:<id>, or remove:<id>", spec)
	}
	switch kind {
	case "learn":
		return graph.Learn(rest), nil
	case "forget":
		return graph.Forget(rest), nil
	case "remove":
		return graph.RemoveFormula(rest), nil
	case "paths", "add":
		id, pathSpec, hasPaths := strings.Cut(rest, "=")
		if id == "" {
			return graph.Edit{}, fmt.Errorf("bad edit %q, want %s:<id>=<a,b>;<c>", spec, kind)
		}
		var paths [][]string
		if hasPaths && pathSpec != "" {
			for _, part := range strings.Split(pathSpec, ";") {
				if part == "" {
					return graph.Edit{}, fmt.Errorf("bad edit %q: empty derivation path between semicolons", spec)
				}
				var path []string
				for _, dep := range strings.Split(part, ",") {
					dep = strings.TrimSpace(dep)
					if dep == "" {
						return graph.Edit{}, fmt.Errorf("bad edit %q: empty prerequisite in path %q", spec, part)
					}
					path = append(path, dep)
				}
				paths = append(paths, path)
			}
		}
		if kind == "paths" {
			if !hasPaths {
				return graph.Edit{}, fmt.Errorf("bad edit %q, want paths:<id>=<a,b>;<c> (paths:<id>= makes it a root)", spec)
			}
			return graph.SetPaths(id, paths), nil
		}
		f := models.Formula{ID: id, Name: id}
		if len(paths) > 0 {
			f.DerivesFrom = paths[0]
			f.AltDerivesFrom = paths[1:]
		}
		return graph.AddFormula(f), nil
	default:
		return graph.Edit{}, fmt.Errorf("unknown edit %q in %q, want learn, forget, paths, add, or remove", kind, spec)
	}
}

func newRecomputeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "recompute <sheet|file.yaml>",
		Short: "Apply sheet edits and recompute only the affected formulas",
		Long: `Apply edits to a sheet one at a time and recompute only the
formulas each edit can affect: the edited formula and everything
that depends on it. Each edit reports the formulas it evaluated
and the ones whose derivability flipped, and the final state is
identical to a full recompute on the edited sheet. A rejected
edit, such as one that would close a dependency cycle, names the
problem and changes nothing. Nothing is written back to the
sheet file.

Edits, applied in the order given:
  --edit learn:<id>            mark a formula known
  --edit forget:<id>           remove it from the known set
  --edit paths:<id>=<a,b>;<c>  replace its derivation paths
                               (commas join one path, semicolons
                               separate alternatives, paths:<id>=
                               makes it a root)
  --edit add:<id>              add a new root formula
  --edit add:<id>=<a,b>;<c>    add a formula with paths
  --edit remove:<id>           remove an unreferenced formula`,
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			sheet, err := models.LoadSheet(args[0])
			if err != nil {
				return err
			}
			knownSpec, _ := cmd.Flags().GetString("known")
			engine, err := graph.NewEngine(sheet, parsePriorSpec(knownSpec))
			if err != nil {
				return err
			}
			initialKnown := engine.Known()
			specs, _ := cmd.Flags().GetStringArray("edit")
			reports := make([]graph.RecomputeReport, 0, len(specs))
			for _, spec := range specs {
				edit, err := parseEditSpec(spec)
				if err != nil {
					return err
				}
				rep, err := engine.Apply(edit)
				if err != nil {
					return fmt.Errorf("edit %s: %w", spec, err)
				}
				reports = append(reports, rep)
			}
			out := cmd.OutOrStdout()
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				payload := map[string]any{
					"sheet":     models.SheetLabel(args[0]),
					"known":     engine.Known(),
					"derivable": engine.Derivable(),
					"edits":     reports,
				}
				data, err := json.MarshalIndent(payload, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(data))
				return nil
			}
			fmt.Fprintf(out, "%s %s\n", sheet.Course, sheet.Title)
			fmt.Fprintf(out, "  known at start: %s\n", joinOrNone(initialKnown))
			for _, rep := range reports {
				fmt.Fprintf(out, "  edit %s\n", rep.Edit)
				fmt.Fprintf(out, "    evaluated %d: %s\n", len(rep.Affected), joinOrNone(rep.Affected))
				fmt.Fprintf(out, "    changed: %s\n", joinOrNone(rep.Changed))
				if len(rep.LevelChanged) > 0 {
					fmt.Fprintf(out, "    level changed: %s\n", strings.Join(rep.LevelChanged, ", "))
				}
			}
			fmt.Fprintf(out, "  derivable (%d of %d): %s\n",
				len(engine.Derivable()), len(engine.Sheet().Formulas), joinOrNone(engine.Derivable()))
			return nil
		},
	}
	cmd.Flags().String("known", "", "comma-separated formula ids already known")
	cmd.Flags().StringArray("edit", nil, "one edit to apply, repeatable and applied in order: learn:<id>, forget:<id>, paths:<id>=<a,b>;<c>, add:<id>, remove:<id>")
	cmd.Flags().Bool("json", false, "emit the edit reports and final state as JSON")
	return cmd
}

func joinOrNone(ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}
