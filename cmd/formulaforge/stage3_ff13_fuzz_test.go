package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestStage3Formulaforge13 is the FF-13 regression test for the CLI
// flags: a negative quiz size or a negative result limit is a
// validation error from the command itself, not a panic deeper in
// the run, and the perturbation-spec parser rejects malformed specs
// deterministically.
func TestStage3Formulaforge13(t *testing.T) {
	run := func(args ...string) error {
		cmd := newRootCmd()
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(args)
		return cmd.Execute()
	}

	// Negative quiz sizes fail for every mode.
	for _, mode := range []string{"derive", "order", "state"} {
		if err := run("practice", "phy131", "--mode", mode, "--n", "-3"); err == nil {
			t.Errorf("practice --mode %s --n -3: nil error, want a validation error", mode)
		} else if !strings.Contains(err.Error(), "must not be negative") {
			t.Errorf("practice --mode %s --n -3: error %q, want a negative-size message", mode, err)
		}
	}

	// A negative search limit fails the same way.
	if err := run("search", "energy", "--top", "-5"); err == nil {
		t.Error("search --top -5: nil error, want a validation error")
	} else if !strings.Contains(err.Error(), "must not be negative") {
		t.Errorf("search --top -5: error %q, want a negative-limit message", err)
	}

	// Zero is valid on both flags: no questions, no results cap.
	if err := run("practice", "phy131", "--n", "0"); err != nil {
		t.Errorf("practice --n 0: %v", err)
	}
	if err := run("search", "energy", "--top", "0"); err != nil {
		t.Errorf("search --top 0: %v", err)
	}

	// Malformed perturbation specs are deterministic errors.
	for _, spec := range []string{
		"remove-edge:a",
		"remove-edge:a:b:c",
		"remove-edge::b",
		"remove-edge:a:",
		"add-prior:",
		"remove-prior:",
		"set-cost::5",
		"set-cost:a:notanumber",
		"set-cost:a",
		"unknown-kind:a",
		"",
		" , ",
	} {
		_, err1 := parsePerturbationSpecs(spec)
		_, err2 := parsePerturbationSpecs(spec)
		if err1 == nil {
			t.Errorf("parsePerturbationSpecs(%q): nil error", spec)
			continue
		}
		if err2 == nil || err1.Error() != err2.Error() {
			t.Errorf("parsePerturbationSpecs(%q): errors differ: %q vs %v", spec, err1, err2)
		}
	}
}

// FuzzParsePerturbationSpecs feeds arbitrary strings to the
// --compare spec parser: nothing may panic, and the same spec must
// always produce the same error.
func FuzzParsePerturbationSpecs(f *testing.F) {
	f.Add("remove-edge:a:b")
	f.Add("add-prior:a")
	f.Add("set-cost:a:5")
	f.Add("remove-edge:a")
	f.Add("")
	f.Add("remove-edge:a:b:c,add-prior:x")
	f.Add("set-cost:a:notanumber")
	f.Fuzz(func(t *testing.T, spec string) {
		_, err1 := parsePerturbationSpecs(spec)
		_, err2 := parsePerturbationSpecs(spec)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("spec %q: nil-ness differs: %v vs %v", spec, err1, err2)
		}
		if err1 != nil && err1.Error() != err2.Error() {
			t.Fatalf("spec %q: errors differ: %q vs %q", spec, err1, err2)
		}
	})
}
