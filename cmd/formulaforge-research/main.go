// Command formulaforge-research runs the FF-14 performance
// observability profile: the predeclared graph families, repeated
// warm and cold timing, independent correctness checks, and the
// canonical JSON/CSV artifacts plus the plot-ready long-form CSV.
//
// Usage:
//
//	formulaforge-research [-out docs/research] [-reps 5] [-commit <sha>]
//
// The commit defaults to the current checkout HEAD when run inside
// a git checkout, and to "unknown" otherwise. The run writes
// baseline-ff14.json, baseline-ff14.csv, and plot-ff14.csv into the
// output directory. It touches no dashboard code.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/FaiyazEnayet/formulaforge/internal/research"
)

func main() {
	outDir := flag.String("out", "docs/research", "output directory for the baseline artifacts")
	reps := flag.Int("reps", research.DefaultRepetitions, "independent repetitions per benchmark cell (at least 5)")
	commit := flag.String("commit", "", "commit measured (defaults to the current checkout HEAD)")
	flag.Parse()

	cfg := research.DefaultConfig()
	cfg.Repetitions = *reps
	if *commit != "" {
		cfg.Commit = *commit
	} else if head, err := gitHEAD(); err == nil {
		cfg.Commit = head
	}

	run, err := research.Run(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if err := research.Validate(run); err != nil {
		fmt.Fprintln(os.Stderr, "error: run failed validation:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(*outDir, 0755); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	jsonPath := filepath.Join(*outDir, "baseline-ff14.json")
	csvPath := filepath.Join(*outDir, "baseline-ff14.csv")
	plotPath := filepath.Join(*outDir, "plot-ff14.csv")
	if err := research.WriteJSON(jsonPath, run); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if err := research.WriteCSV(csvPath, run); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if err := research.WritePlotCSV(plotPath, run); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Printf("formulaforge-bench/1: %d cells, %d repetitions each, commit %s\n", len(run.Cells), cfg.Repetitions, run.Commit)
	fmt.Printf("machine: %s/%s, %d CPUs, %s\n", run.Machine.GOOS, run.Machine.GOARCH, run.Machine.NumCPU, run.Machine.GoVersion)
	if run.Machine.CPUModel != "" {
		fmt.Printf("cpu: %s\n", run.Machine.CPUModel)
	}
	for _, cell := range run.Cells {
		fmt.Printf("%-22s %-16s n=%-3d %s timeout=%.2f\n", cell.Family, cell.Operation, cell.N, cell.Correctness, cell.TimeoutFraction)
	}
	fmt.Printf("wrote %s\nwrote %s\nwrote %s\n", jsonPath, csvPath, plotPath)
}

// gitHEAD returns the current checkout HEAD, or an error when this
// is not a git checkout.
func gitHEAD() (string, error) {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
