package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runUnits(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(append([]string{"units"}, args...))
	err := cmd.Execute()
	return buf.String(), err
}

func TestUnitsCommandSheet(t *testing.T) {
	out, err := runUnits(t, "phy131")
	if err != nil {
		t.Fatalf("units phy131: %v\n%s", err, out)
	}
	for _, want := range []string{
		"51 formulas declare units, 0 do not",
		"newton2: kg m/s^2 -> kg m s^-2 [M L T^-2]",
		"weight: N -> kg m s^-2 [M L T^-2]",
		"torque: N m -> kg m^2 s^-2 [M L^2 T^-2]",
		"s^-1 rad [T^-1 ∠]: rot-kin, shm",
		"s^-1 [T^-1]: resonance, doppler, beats",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestUnitsCommandExprAndJSON(t *testing.T) {
	out, err := runUnits(t, "--expr", "N", "--expr", "kg m/s^2", "--expr", "rad/s")
	if err != nil {
		t.Fatalf("units --expr: %v\n%s", err, out)
	}
	if !strings.Contains(out, "same dimension as N") ||
		!strings.Contains(out, "different dimension from N") {
		t.Errorf("expr output:\n%s", out)
	}
	out, err = runUnits(t, "phy131", "--json")
	if err != nil {
		t.Fatalf("units --json: %v", err)
	}
	var payload struct {
		WithUnits int `json:"with_units"`
		Groups    []struct {
			Canonical string   `json:"canonical"`
			Formulas  []string `json:"formulas"`
		} `json:"groups"`
		Errors []string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("json: %v", err)
	}
	if payload.WithUnits != 51 || len(payload.Errors) != 0 {
		t.Errorf("payload with_units=%d errors=%v", payload.WithUnits, payload.Errors)
	}
	found := false
	for _, g := range payload.Groups {
		if g.Canonical == "kg m^2 s^-2" {
			joined := strings.Join(g.Formulas, ",")
			found = strings.Contains(joined, "torque") && strings.Contains(joined, "work-def")
		}
	}
	if !found {
		t.Error("energy/torque group missing from JSON")
	}
}

// A student's own sheet gets the same dimensional audit, and a
// signature that is prose fails naming its formula instead of
// passing a character check.
func TestUnitsCommandOwnSheetRejectsProse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "physics.yaml")
	yaml := "course: \"PHYS 101\"\ntitle: \"Mechanics\"\ndescription: \"x\"\nformulas:\n" +
		"  - id: speed\n    name: \"Speed\"\n    topic: \"Kinematics\"\n    latex: 'v = d/t'\n    description: \"x\"\n    units: \"velocity is fast\"\n    derives_from: []\n"
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runUnits(t, path)
	if err == nil {
		t.Fatalf("prose units accepted:\n%s", out)
	}
	if !strings.Contains(out+err.Error(), "speed") {
		t.Errorf("failure does not name the formula:\n%s\n%v", out, err)
	}
	if _, err := runUnits(t, "--expr", "banana"); err == nil {
		t.Error("banana accepted as a unit")
	}
	if _, err := runUnits(t); err == nil {
		t.Error("units with no sheet or expr accepted")
	}
}
