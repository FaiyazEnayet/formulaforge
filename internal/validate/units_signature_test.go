package validate_test

import (
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
	"github.com/FaiyazEnayet/formulaforge/internal/validate"
)

// The units check used to be a character regex, so prose and unknown
// units passed the catalog audit as valid signatures. It now parses
// dimensionally: a signature must be real units, and an unparseable
// one is a defect, not a provenance gap.
func TestUnitsSignatureMustParseDimensionally(t *testing.T) {
	base := validate.Provenance{
		Source:     "OpenStax University Physics Volume 1, Section 4.3",
		Conditions: "stated conditions",
	}
	for _, bad := range []string{"velocity is fast", "banana", "m//s", "meters per second"} {
		p := base
		p.Units = bad
		problems := p.Problems(true)
		found := false
		for _, problem := range problems {
			if strings.HasPrefix(problem, "units is not a unit signature") {
				found = true
			}
		}
		if !found {
			t.Errorf("units %q accepted, problems = %v", bad, problems)
		}
	}
	for _, good := range []string{"m/s and m/s^2", "N m", "J/K", "dB", "kg m/s^2"} {
		p := base
		p.Units = good
		if problems := p.Problems(true); len(problems) > 0 {
			t.Errorf("units %q rejected: %v", good, problems)
		}
	}
	f := &models.Formula{
		ID: "speed", Latex: `v = d/t`, Source: base.Source,
		Conditions: base.Conditions, Units: "velocity is fast",
	}
	findings := validate.AuditFormula("phy131", f)
	if defects := validate.Defects(findings); len(defects) != 1 ||
		defects[0].Class != validate.ClassInvalidProvenance {
		t.Errorf("prose units findings = %v, want one invalid-provenance defect", findings)
	}
}
