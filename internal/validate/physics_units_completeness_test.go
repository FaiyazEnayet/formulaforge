package validate_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
	"github.com/FaiyazEnayet/formulaforge/internal/validate"
)

// TestPhysicsSheetsDeclareUnits ensures every formula in physics sheets
// carries an explicit, dimensionally valid unit signature (use "1" for
// dimensionless ratios) so new formulas never omit unit metadata.
func TestPhysicsSheetsDeclareUnits(t *testing.T) {
	path := filepath.Join("..", "models", "sheets", "phy131.yaml")
	sheet, err := models.LoadSheetFile(path)
	if err != nil {
		t.Fatalf("load %s: %v", path, err)
	}
	if len(sheet.Formulas) == 0 {
		t.Fatalf("expected formulas in %s", path)
	}
	for _, f := range sheet.Formulas {
		if strings.TrimSpace(f.Units) == "" {
			t.Errorf("phy131 formula %q is missing an explicit units declaration", f.ID)
			continue
		}
		prov := validate.Provenance{
			Source:     f.Source,
			Conditions: f.Conditions,
			Units:      f.Units,
		}
		for _, problem := range prov.Problems(true) {
			if strings.HasPrefix(problem, "units is not a unit signature") {
				t.Errorf("phy131 formula %q has invalid units %q: %s", f.ID, f.Units, problem)
			}
		}
	}
}
