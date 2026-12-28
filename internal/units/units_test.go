package units

import (
	"math/big"
	"math/rand"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

func mustParse(t *testing.T, expr string) Dimension {
	t.Helper()
	d, err := Parse(expr)
	if err != nil {
		t.Fatalf("Parse(%q): %v", expr, err)
	}
	return d
}

// Derived units are definitions, not labels: each special name must
// reduce to exactly its base-dimension expansion.
func TestDerivedUnitsReduceToBase(t *testing.T) {
	for expr, want := range map[string]string{
		"N":   "kg m s^-2",
		"J":   "kg m^2 s^-2",
		"W":   "kg m^2 s^-3",
		"Pa":  "kg m^-1 s^-2",
		"Hz":  "s^-1",
		"C":   "s A",
		"V":   "kg m^2 s^-3 A^-1",
		"Ω":   "kg m^2 s^-3 A^-2",
		"ohm": "kg m^2 s^-3 A^-2",
		"F":   "kg^-1 m^-2 s^4 A^2",
		"kat": "s^-1 mol",
		"lx":  "m^-2 cd rad^2",
	} {
		if got := mustParse(t, expr).String(); got != want {
			t.Errorf("Parse(%q) = %s, want %s", expr, got, want)
		}
	}
	for _, pair := range [][2]string{
		{"N", "kg m/s^2"},
		{"J", "N m"},
		{"W", "J/s"},
		{"Pa", "N/m^2"},
		{"Hz", "1/s"},
		{"V", "W/A"},
		{"Ω", "V/A"},
		{"J/K", "kg m^2/(s^2 K)"},
		{"W/m^2", "kg/s^3"},
		{"kg m^2/s", "J s"},
	} {
		a, b := mustParse(t, pair[0]), mustParse(t, pair[1])
		if !a.Equal(b) {
			t.Errorf("%s (%s) != %s (%s)", pair[0], a, pair[1], b)
		}
	}
}

// The two famous dimensional facts, kept apart: torque and energy
// coincide, angular frequency and frequency do not.
func TestAngleKeepsTorqueEnergyCoincidenceOnly(t *testing.T) {
	torque := mustParse(t, "N m")
	energy := mustParse(t, "J")
	if !torque.SameDimension(energy) {
		t.Errorf("torque %s should share energy dimension %s", torque, energy)
	}
	angular := mustParse(t, "rad/s")
	frequency := mustParse(t, "Hz")
	if angular.SameDimension(frequency) {
		t.Errorf("rad/s %s must not collapse into Hz %s", angular, frequency)
	}
	if got := angular.VectorString(); got != "T^-1 ∠" {
		t.Errorf("rad/s vector = %s, want T^-1 ∠", got)
	}
}

func TestPrefixesCarryExactScale(t *testing.T) {
	km := mustParse(t, "km")
	m := mustParse(t, "m")
	if !km.SameDimension(m) || km.Equal(m) {
		t.Errorf("km should share m dimension at a different scale")
	}
	if km.Scale().Cmp(big.NewRat(1000, 1)) != 0 {
		t.Errorf("km scale = %s, want 1000", km.Scale())
	}
	if got := km.Describe(); got != "1000 m" {
		t.Errorf("km describe = %s", got)
	}
	// Case decides: Pa is the pascal, pA the picoampere.
	if mustParse(t, "Pa").SameDimension(mustParse(t, "pA")) {
		t.Error("Pa and pA must differ")
	}
	if got := mustParse(t, "ms").Scale().RatString(); got != "1/1000" {
		t.Errorf("ms scale = %s, want 1/1000", got)
	}
	if got := mustParse(t, "kWh").Scale().RatString(); got != "3600000" {
		t.Errorf("kWh scale = %s, want 3600000", got)
	}
	if !mustParse(t, "kWh").SameDimension(mustParse(t, "J")) {
		t.Error("kWh is energy")
	}
	if got := mustParse(t, "µm").Scale().RatString(); got != "1/1000000" {
		t.Errorf("µm scale = %s", got)
	}
	if got := mustParse(t, "dam").Scale().RatString(); got != "10" {
		t.Errorf("dam scale = %s, want 10", got)
	}
}

func TestGrammar(t *testing.T) {
	for expr, want := range map[string]string{
		"(m/s)^2":     "m^2 s^-2",
		"kg/m/s":      "kg m^-1 s^-1",
		"J/(kg K)":    "m^2 s^-2 K^-1",
		"(m^2)^(1/2)": "m",
		"m^0.5":       "m^(1/2)",
		"kg·m":        "kg m",
		"kg*m":        "kg m",
		"1":           "1",
		"m/m":         "1",
		"s^-1":        "s^-1",
		"rad/s^2":     "s^-2 rad",
	} {
		if got := mustParse(t, expr).String(); got != want {
			t.Errorf("Parse(%q) = %s, want %s", expr, got, want)
		}
	}
	// Canonical forms re-parse to the same dimension.
	for _, expr := range []string{"N", "J/K", "rad/s", "kg m^2/s", "dB", "1"} {
		d := mustParse(t, expr)
		again := mustParse(t, d.String())
		if !d.SameDimension(again) {
			t.Errorf("round trip %q -> %s -> %s changed dimension", expr, d, again)
		}
	}
}

// Prose and typos are the defect this package exists to catch: the
// old regex check accepted every one of these.
func TestRejectsProseAndTypos(t *testing.T) {
	for _, expr := range []string{
		"velocity is fast", "banana", "m//s", "m^", "m^0", "m^99",
		"kg m/", "/s", "(m/s", "m/s)", "2 m", "10 m/s", "m+s",
		"m-s", "", "  ", "dB m", "dB^2", "m^1/2", "xunit",
		"meters", "seconds", "m^^2", "()", "m^()", "m^0.0000000001", "kdB", "kgm", "m^2^3",
	} {
		if d, err := Parse(expr); err == nil {
			t.Errorf("Parse(%q) = %s, want error", expr, d)
		}
	}
}

func TestSignature(t *testing.T) {
	dims, err := ParseSignature("m/s and m/s^2")
	if err != nil || len(dims) != 2 {
		t.Fatalf("signature: %v %v", dims, err)
	}
	if dims[0].String() != "m s^-1" || dims[1].String() != "m s^-2" {
		t.Errorf("signature dims = %v", dims)
	}
	for _, sig := range []string{"m and m", "N and kg m/s^2", "m and", "and m", "m, ", ""} {
		if _, err := ParseSignature(sig); err == nil {
			t.Errorf("ParseSignature(%q) accepted, want error", sig)
		}
	}
}

func TestDecibelIsLogRatioOnly(t *testing.T) {
	db := mustParse(t, "dB")
	if !db.IsDimensionless() || !db.IsLogRatio() {
		t.Error("dB should be a dimensionless log ratio")
	}
	if db.SameDimension(mustParse(t, "1")) {
		t.Error("dB must not equal a plain ratio")
	}
	if _, err := db.Mul(mustParse(t, "m")); err == nil {
		t.Error("dB·m accepted")
	}
	if _, err := db.Pow(2, 1); err == nil {
		t.Error("dB^2 accepted")
	}
}

// Dimension algebra obeys the group laws on random exponents, so
// Mul, Div, and Pow cannot drift apart.
func TestAlgebraLaws(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	random := func() Dimension {
		d := dimensionless()
		for i := range d.exp {
			d.exp[i] = fracOf(rng.Intn(7)-3, 1+rng.Intn(2))
		}
		return d
	}
	for trial := 0; trial < 500; trial++ {
		a, b := random(), random()
		ab, err := a.Mul(b)
		if err != nil {
			t.Fatal(err)
		}
		back, err := ab.Div(b)
		if err != nil {
			t.Fatal(err)
		}
		if !back.SameDimension(a) {
			t.Fatalf("(a·b)/b = %s, want %s", back, a)
		}
		sq, err := a.Pow(2, 1)
		if err != nil {
			t.Fatal(err)
		}
		aa, err := a.Mul(a)
		if err != nil {
			t.Fatal(err)
		}
		if !sq.SameDimension(aa) {
			t.Fatalf("a^2 = %s, a·a = %s", sq, aa)
		}
		root, err := sq.Pow(1, 2)
		if err != nil {
			t.Fatal(err)
		}
		if !root.SameDimension(a) {
			t.Fatalf("sqrt(a^2) = %s, want %s", root, a)
		}
	}
}

// Every declared signature in the shipped catalog parses, and the
// physics sheet groups torque with energy while keeping angular
// frequency apart from frequency.
func TestCatalogSignaturesParseAndGroup(t *testing.T) {
	all, err := models.LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, name := range models.ListSheets() {
		r := AnalyzeSheet(all[name])
		if len(r.Errors) > 0 {
			t.Errorf("%s: %v", name, r.Errors)
		}
		total += r.WithUnits
	}
	if total != 49 {
		t.Errorf("catalog formulas with units = %d, want 49", total)
	}
	phy := AnalyzeSheet(all["phy131"])
	if phy.WithUnits != 49 || phy.WithoutUnit != len(all["phy131"].Formulas)-49 {
		t.Errorf("phy131 with/without = %d/%d", phy.WithUnits, phy.WithoutUnit)
	}
	groupOf := func(id string) *Group {
		for i := range phy.Groups {
			for _, fid := range phy.Groups[i].FormulaIDs {
				if fid == id {
					return &phy.Groups[i]
				}
			}
		}
		return nil
	}
	torque := groupOf("torque")
	if torque == nil || torque.Dimension.String() != "kg m^2 s^-2" {
		t.Fatalf("torque group = %+v", torque)
	}
	forms := strings.Join(torque.DeclaredForms, "|")
	if !strings.Contains(forms, "J") || !strings.Contains(forms, "N m") {
		t.Errorf("energy/torque group declared forms = %v, want J and N m together", torque.DeclaredForms)
	}
	weight := groupOf("weight")
	newton := groupOf("newton2")
	if weight == nil || newton == nil || weight.Dimension.Key() != newton.Dimension.Key() {
		t.Errorf("weight (N) and newton2 (kg m/s^2) must share a dimension group")
	}
}

func TestAnalyzeSheetNamesBadSignatures(t *testing.T) {
	sheet := &models.Sheet{Formulas: []models.Formula{
		{ID: "good", Units: "m/s"},
		{ID: "prose", Units: "velocity is fast"},
		{ID: "bare"},
	}}
	r := AnalyzeSheet(sheet)
	if r.WithUnits != 1 || r.WithoutUnit != 1 || len(r.Errors) != 1 {
		t.Fatalf("report = %+v", r)
	}
	if !strings.Contains(r.Errors[0], "prose") {
		t.Errorf("error does not name the formula: %v", r.Errors)
	}
}

func TestRejectsPrefixedKilogram(t *testing.T) {
	for _, expr := range []string{"mkg", "kkg", "Mkg", "dkg", "dakg", "µkg", "nkg"} {
		if d, err := Parse(expr); err == nil {
			t.Errorf("Parse(%q) = %s, want error", expr, d)
		}
	}
	for expr, want := range map[string]string{
		"kg": "1",
		"g":  "1/1000",
		"mg": "1/1000000",
		"Mg": "1000",
	} {
		if got := mustParse(t, expr).Scale().RatString(); got != want {
			t.Errorf("%s scale = %s, want %s", expr, got, want)
		}
	}
}

func TestRatPowRejectsNonFinite(t *testing.T) {
	// 10^400 overflows float64 to +Inf when converted for a fractional root.
	huge := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(400), nil))
	if got, err := ratPow(huge, fracOf(1, 2)); err == nil {
		t.Errorf("ratPow(10^400, 1/2) = %s, want error", got.RatString())
	}
	if got, err := ratPow(big.NewRat(-1, 1), fracOf(1, 2)); err == nil {
		t.Errorf("ratPow(-1, 1/2) = %s, want error", got.RatString())
	}
	if got, err := ratPow(big.NewRat(0, 1), fracOf(-1, 1)); err == nil {
		t.Errorf("ratPow(0, -1) = %s, want error", got.RatString())
	}
	d := dimensionless()
	d.scale = huge
	if _, err := d.Pow(1, 2); err == nil {
		t.Error("Dimension.Pow propagated nil error for non-finite scale")
	}
	root, err := ratPow(big.NewRat(100, 1), fracOf(1, 2))
	if err != nil {
		t.Fatalf("ratPow(100, 1/2): %v", err)
	}
	if root.Cmp(big.NewRat(10, 1)) != 0 {
		t.Errorf("ratPow(100, 1/2) = %s, want 10", root.RatString())
	}
}
