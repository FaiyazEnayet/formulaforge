package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func runGraphCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	root.SetArgs(args)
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

// A student who already knows the prerequisites of a target must
// not be told to memorize them again: --prior feeds the target
// plan, and on its own it reports what is already derivable and
// what to learn next instead of demanding a cost-aware target.
func TestGraphPriorKnowledge(t *testing.T) {
	out, err := runGraphCmd(t, "graph", "phy131", "--target", "projectile", "--prior", "vel-def,kinematic")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "smallest set covering targets (0)") {
		t.Errorf("target plan ignores prior knowledge:\n%s", out)
	}
	if strings.Contains(out, "cost-aware plan") {
		t.Errorf("--prior alone switched on cost-aware planning:\n%s", out)
	}

	out, err = runGraphCmd(t, "graph", "phy131", "--prior", "vel-def,kinematic")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"prior knowledge", "already derivable", "Projectile motion", "best next to learn"} {
		if !strings.Contains(out, want) {
			t.Errorf("prior view missing %q:\n%s", want, out)
		}
	}
}
