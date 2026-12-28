package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
	"github.com/FaiyazEnayet/formulaforge/internal/units"
)

// newUnitsCmd is the dimensional-analysis command. With a sheet it
// audits every declared unit signature, prints each formula's
// canonical dimension, and groups formula outputs that share a
// dimension, so equivalences the spellings hide (N against
// kg m/s^2, torque in N m against energy in J) are visible, and a
// signature that does not parse fails the command naming its
// formula. With --expr it checks unit expressions directly and
// compares each against the first.
func newUnitsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "units [sheet|file.yaml]",
		Short: "Dimensional analysis of declared unit signatures",
		Long: "Parse every units signature on a sheet into exact SI dimension vectors, " +
			"group formula outputs by dimension, and fail on any signature that does not parse. " +
			"With --expr, parse and compare unit expressions such as --expr N --expr \"kg m/s^2\".",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			exprs, _ := cmd.Flags().GetStringArray("expr")
			asJSON, _ := cmd.Flags().GetBool("json")
			if len(exprs) > 0 {
				if len(args) > 0 {
					return fmt.Errorf("give a sheet or --expr expressions, not both")
				}
				return runUnitsExprs(cmd, exprs, asJSON)
			}
			if len(args) == 0 {
				return fmt.Errorf("give a sheet (for example phy131 or ./my-course.yaml) or --expr expressions")
			}
			sheet := mustSheet(args[0])
			return runUnitsSheet(cmd, models.SheetLabel(args[0]), sheet, asJSON)
		},
	}
	cmd.Flags().StringArray("expr", nil, "unit expression to parse and compare, repeatable")
	cmd.Flags().Bool("json", false, "emit JSON")
	return cmd
}

func runUnitsExprs(cmd *cobra.Command, exprs []string, asJSON bool) error {
	type entry struct {
		Expr      string `json:"expr"`
		Canonical string `json:"canonical"`
		Vector    string `json:"vector"`
		Scale     string `json:"scale"`
		SameAs1st *bool  `json:"same_dimension_as_first,omitempty"`
	}
	entries := make([]entry, 0, len(exprs))
	var first units.Dimension
	for i, expr := range exprs {
		d, err := units.Parse(expr)
		if err != nil {
			return err
		}
		e := entry{Expr: expr, Canonical: d.Describe(), Vector: d.VectorString(), Scale: d.Scale().RatString()}
		if i == 0 {
			first = d
		} else {
			same := d.SameDimension(first)
			e.SameAs1st = &same
		}
		entries = append(entries, e)
	}
	if asJSON {
		data, err := json.MarshalIndent(map[string]any{"expressions": entries}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return nil
	}
	out := cmd.OutOrStdout()
	for _, e := range entries {
		line := fmt.Sprintf("%s = %s  [%s]", e.Expr, e.Canonical, e.Vector)
		if e.SameAs1st != nil {
			if *e.SameAs1st {
				line += fmt.Sprintf("  same dimension as %s", entries[0].Expr)
			} else {
				line += fmt.Sprintf("  different dimension from %s", entries[0].Expr)
			}
		}
		fmt.Fprintln(out, line)
	}
	return nil
}

func runUnitsSheet(cmd *cobra.Command, label string, sheet *models.Sheet, asJSON bool) error {
	report := units.AnalyzeSheet(sheet)
	if asJSON {
		formulas := make([]map[string]any, 0, len(report.Formulas))
		for _, f := range report.Formulas {
			dims := make([]map[string]string, 0, len(f.Dimensions))
			for _, d := range f.Dimensions {
				dims = append(dims, map[string]string{
					"canonical": d.Describe(), "vector": d.VectorString(), "scale": d.Scale().RatString(),
				})
			}
			formulas = append(formulas, map[string]any{
				"id": f.ID, "name": f.Name, "declared": f.Declared, "dimensions": dims,
			})
		}
		groups := make([]map[string]any, 0, len(report.Groups))
		for _, g := range report.Groups {
			groups = append(groups, map[string]any{
				"canonical": g.Dimension.String(), "vector": g.Dimension.VectorString(),
				"formulas": g.FormulaIDs, "declared_forms": g.DeclaredForms,
			})
		}
		payload := map[string]any{
			"sheet": label, "with_units": report.WithUnits,
			"without_units": report.WithoutUnit, "formulas": formulas,
			"groups": groups, "errors": report.Errors,
		}
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
	} else {
		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "%s %s: %d formulas declare units, %d do not\n",
			sheet.Course, sheet.Title, report.WithUnits, report.WithoutUnit)
		for _, f := range report.Formulas {
			dims := make([]string, 0, len(f.Dimensions))
			for _, d := range f.Dimensions {
				dims = append(dims, fmt.Sprintf("%s [%s]", d.Describe(), d.VectorString()))
			}
			fmt.Fprintf(out, "  %s: %s -> %s\n", f.ID, f.Declared, strings.Join(dims, ", "))
		}
		if len(report.Groups) > 0 {
			fmt.Fprintln(out, "shared dimensions:")
			for _, g := range report.Groups {
				fmt.Fprintf(out, "  %s [%s]: %s (declared as %s)\n",
					g.Dimension.String(), g.Dimension.VectorString(),
					strings.Join(g.FormulaIDs, ", "), strings.Join(g.DeclaredForms, "; "))
			}
		}
		for _, e := range report.Errors {
			fmt.Fprintf(out, "  error: %s\n", e)
		}
	}
	if len(report.Errors) > 0 {
		return fmt.Errorf("%d unit signature(s) do not parse: %s",
			len(report.Errors), strings.Join(report.Errors, "; "))
	}
	return nil
}
