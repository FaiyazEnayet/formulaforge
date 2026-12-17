// Stage 3 FF-11 regression: the search command accepts every measured
// ranking method, rejects unknown methods before running, and can
// explain why each result matched.
package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/search"
)

func runSearchCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	root.SetArgs(args)
	// The search command prints with fmt, so capture standard output.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	execErr := root.Execute()
	os.Stdout = orig
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), execErr
}

func TestStage3Formulaforge11CLI(t *testing.T) {
	for _, method := range search.Methods {
		out, err := runSearchCmd(t, "search", "chain rule", "--method", string(method), "--top", "3")
		if err != nil {
			t.Fatalf("search --method %s: %v", method, err)
		}
		if !strings.Contains(out, "Chain rule") {
			t.Errorf("search --method %s output %q does not contain the chain rule", method, out)
		}
	}

	if _, err := runSearchCmd(t, "search", "chain rule", "--method", "not-a-method"); err == nil {
		t.Error("search accepted an unknown method")
	}

	out, err := runSearchCmd(t, "search", "eigenvalue", "--method", "graph-rerank", "--explain", "--top", "3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "graph context:") {
		t.Errorf("graph-rerank --explain output %q does not explain the graph signal", out)
	}

	// The default method is the one the frozen held-out comparison
	// selected; the search package test re-derives that selection.
	out, err = runSearchCmd(t, "search", "stokes", "--top", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Stokes") {
		t.Errorf("default search output %q does not contain Stokes", out)
	}
}
