package units

import (
	"math"
	"math/big"
	"math/rand"
	"sync"
	"testing"
)

func mustRat(t *testing.T, s string) *big.Rat {
	t.Helper()
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("invalid rational literal %q", s)
	}
	return r
}

func assertDimEqual(t *testing.T, label string, got, want Dimension) {
	t.Helper()
	if !got.Equal(want) {
		t.Fatalf("%s: got %s (scale %s, vec %s), want %s (scale %s, vec %s)",
			label, got.String(), got.Scale().RatString(), got.VectorString(),
			want.String(), want.Scale().RatString(), want.VectorString())
	}
}

func TestUnitAlgebraGroupInvariants(t *testing.T) {
	pool := []string{
		"1", "kg", "g", "m", "km", "cm", "mm", "s", "ms", "min", "h",
		"A", "mA", "K", "mol", "cd", "rad", "sr",
		"Hz", "kHz", "N", "kN", "Pa", "kPa", "J", "kJ", "Wh",
		"W", "kW", "C", "Ah", "V", "mV", "kV", "ohm", "F", "uF", "pF",
		"H", "mH", "T", "Wb", "L", "mL",
	}
	parsed := make([]Dimension, len(pool))
	for i, expr := range pool {
		parsed[i] = mustParse(t, expr)
	}
	one := mustParse(t, "1")
	rng := rand.New(rand.NewSource(20270102))

	for trial := 0; trial < 300; trial++ {
		a := parsed[rng.Intn(len(parsed))]
		b := parsed[rng.Intn(len(parsed))]
		c := parsed[rng.Intn(len(parsed))]

		// Identity
		aOne, err := a.Mul(one)
		if err != nil {
			t.Fatalf("trial %d: a*1 failed: %v", trial, err)
		}
		assertDimEqual(t, "right identity", aOne, a)

		divOne, err := a.Div(one)
		if err != nil {
			t.Fatalf("trial %d: a/1 failed: %v", trial, err)
		}
		assertDimEqual(t, "div identity", divOne, a)

		// Self-inversion yields exact dimensionless scale 1.
		selfDiv, err := a.Div(a)
		if err != nil {
			t.Fatalf("trial %d: a/a failed: %v", trial, err)
		}
		if !selfDiv.IsDimensionless() || selfDiv.IsLogRatio() || selfDiv.Scale().Cmp(big.NewRat(1, 1)) != 0 {
			t.Fatalf("trial %d: a/a expected dimensionless scale 1, got %s (scale %s)",
				trial, selfDiv.String(), selfDiv.Scale().RatString())
		}

		// Commutativity of multiplication.
		ab, err := a.Mul(b)
		if err != nil {
			t.Fatalf("trial %d: a*b failed: %v", trial, err)
		}
		ba, err := b.Mul(a)
		if err != nil {
			t.Fatalf("trial %d: b*a failed: %v", trial, err)
		}
		assertDimEqual(t, "commutativity", ab, ba)

		// Associativity of multiplication.
		abC, err := ab.Mul(c)
		if err != nil {
			t.Fatalf("trial %d: (a*b)*c failed: %v", trial, err)
		}
		bc, err := b.Mul(c)
		if err != nil {
			t.Fatalf("trial %d: b*c failed: %v", trial, err)
		}
		aBC, err := a.Mul(bc)
		if err != nil {
			t.Fatalf("trial %d: a*(b*c) failed: %v", trial, err)
		}
		assertDimEqual(t, "associativity", abC, aBC)

		// Cancellation: (a*b)/b == a and (a/b)*b == a.
		abDivB, err := ab.Div(b)
		if err != nil {
			t.Fatalf("trial %d: (a*b)/b failed: %v", trial, err)
		}
		assertDimEqual(t, "mul-div cancellation", abDivB, a)

		aDivB, err := a.Div(b)
		if err != nil {
			t.Fatalf("trial %d: a/b failed: %v", trial, err)
		}
		back, err := aDivB.Mul(b)
		if err != nil {
			t.Fatalf("trial %d: (a/b)*b failed: %v", trial, err)
		}
		assertDimEqual(t, "div-mul cancellation", back, a)

		// Distributivity of integer exponentiation over multiplication.
		exps := []int{-2, -1, 1, 2}
		n := exps[rng.Intn(len(exps))]
		abPow, err := ab.Pow(n, 1)
		if err != nil {
			t.Fatalf("trial %d: (a*b)^%d failed: %v", trial, n, err)
		}
		aPow, err := a.Pow(n, 1)
		if err != nil {
			t.Fatalf("trial %d: a^%d failed: %v", trial, n, err)
		}
		bPow, err := b.Pow(n, 1)
		if err != nil {
			t.Fatalf("trial %d: b^%d failed: %v", trial, n, err)
		}
		rhs, err := aPow.Mul(bPow)
		if err != nil {
			t.Fatalf("trial %d: a^%d * b^%d failed: %v", trial, n, n, err)
		}
		assertDimEqual(t, "pow distributes over mul", abPow, rhs)

		// Power composition: (a^p)^q == a^(p*q) for small exponents.
		p := exps[rng.Intn(len(exps))]
		q := exps[rng.Intn(len(exps))]
		ap, err := a.Pow(p, 1)
		if err != nil {
			t.Fatalf("trial %d: a^%d failed: %v", trial, p, err)
		}
		apq, err := ap.Pow(q, 1)
		if err != nil {
			t.Fatalf("trial %d: (a^%d)^%d failed: %v", trial, p, q, err)
		}
		aPQ, err := a.Pow(p*q, 1)
		if err != nil {
			t.Fatalf("trial %d: a^(%d*%d) failed: %v", trial, p, q, err)
		}
		assertDimEqual(t, "pow composition", apq, aPQ)

		// Canonical formatting idempotence.
		reparsed, err := Parse(ab.String())
		if err != nil {
			t.Fatalf("trial %d: reparse(%q) failed: %v", trial, ab.String(), err)
		}
		if !reparsed.SameDimension(ab) {
			t.Fatalf("trial %d: reparse(%q) changed dimension: got %s want %s",
				trial, ab.String(), reparsed.VectorString(), ab.VectorString())
		}
		if reparsed.String() != ab.String() || reparsed.Key() != ab.Key() {
			t.Fatalf("trial %d: canonical formatting not idempotent for %q", trial, ab.String())
		}
	}
}

func TestConversionRoundTripAndPrefixInvariants(t *testing.T) {
	ratioCases := []struct {
		num   string
		den   string
		ratio string
	}{
		{"km", "m", "1000"},
		{"km", "mm", "1000000"},
		{"cm", "mm", "10"},
		{"dam", "dm", "100"},
		{"GHz", "kHz", "1000000"},
		{"MHz", "Hz", "1000000"},
		{"uF", "pF", "1000000"},
		{"mV", "V", "1/1000"},
		{"daN", "dN", "100"},
		{"g", "kg", "1/1000"},
		{"min", "s", "60"},
		{"h", "s", "3600"},
		{"h", "min", "60"},
		{"Wh", "J", "3600"},
		{"kWh", "J", "3600000"},
		{"Ah", "C", "3600"},
		{"L", "m^3", "1/1000"},
		{"mL", "m^3", "1/1000000"},
		{"eV", "J", "1602176634/10000000000000000000000000000"},
		{"N*m", "J", "1"},
		{"J/s", "W", "1"},
		{"V*A", "W", "1"},
		{"C/s", "A", "1"},
		{"C/V", "F", "1"},
		{"V*s/A", "H", "1"},
		{"V*s", "Wb", "1"},
		{"Wb/m^2", "T", "1"},
		{"N/m^2", "Pa", "1"},
		{"J/C", "V", "1"},
		{"V/A", "ohm", "1"},
	}

	for _, tc := range ratioCases {
		num := mustParse(t, tc.num)
		den := mustParse(t, tc.den)
		if !num.SameDimension(den) {
			t.Fatalf("%s and %s should share dimension, got %s vs %s",
				tc.num, tc.den, num.VectorString(), den.VectorString())
		}
		q, err := num.Div(den)
		if err != nil {
			t.Fatalf("%s / %s failed: %v", tc.num, tc.den, err)
		}
		if !q.IsDimensionless() {
			t.Fatalf("%s / %s should be dimensionless, got %s", tc.num, tc.den, q.VectorString())
		}
		want := mustRat(t, tc.ratio)
		if q.Scale().Cmp(want) != 0 {
			t.Fatalf("%s / %s scale = %s, want %s", tc.num, tc.den, q.Scale().RatString(), want.RatString())
		}
		// Inverse ratio must equal exact reciprocal.
		inv, err := den.Div(num)
		if err != nil {
			t.Fatalf("%s / %s failed: %v", tc.den, tc.num, err)
		}
		prod := new(big.Rat).Mul(q.Scale(), inv.Scale())
		if prod.Cmp(big.NewRat(1, 1)) != 0 {
			t.Fatalf("round-trip (%s/%s)*(%s/%s) = %s, want 1",
				tc.num, tc.den, tc.den, tc.num, prod.RatString())
		}
	}

	// Prefix disambiguation: exact unit symbols beat prefix splitting.
	disambig := [][2]string{
		{"Pa", "pA"},
		{"m", "ms"},
		{"T", "Tm"},
		{"dam", "dm"},
	}
	for _, pair := range disambig {
		a := mustParse(t, pair[0])
		b := mustParse(t, pair[1])
		if a.Equal(b) {
			t.Fatalf("%s and %s must not be equal", pair[0], pair[1])
		}
	}

	// Fractional exponent round-trips. ratPow evaluates non-integer exponents
	// via float64 math.Pow, so scaled odd roots carry IEEE 754 rounding
	// (e.g. (1e9)^(1/3) = 4398046511103999/4398046511104).
	fracCases := []struct {
		expr  string
		num   int
		den   int
		want  string
		exact bool
	}{
		{"m^2", 1, 2, "m", true},
		{"kV^2", 1, 2, "kV", true},
		{"km^3", 1, 3, "km", false},
		{"m^4", 1, 4, "m", true},
		{"s^6", 1, 3, "s^2", true},
	}
	for _, tc := range fracCases {
		d := mustParse(t, tc.expr)
		want := mustParse(t, tc.want)
		got, err := d.Pow(tc.num, tc.den)
		if err != nil {
			t.Fatalf("(%s)^(%d/%d) failed: %v", tc.expr, tc.num, tc.den, err)
		}
		if tc.exact {
			assertDimEqual(t, tc.expr, got, want)
			continue
		}
		if !got.SameDimension(want) {
			t.Fatalf("%s: got dim %s, want %s", tc.expr, got.VectorString(), want.VectorString())
		}
		gotF, _ := got.Scale().Float64()
		wantF, _ := want.Scale().Float64()
		if math.Abs(gotF-wantF)/wantF > 1e-12 {
			t.Fatalf("%s: scale %v differs from %v beyond 1e-12", tc.expr, gotF, wantF)
		}
	}
}

func TestMalformedUnitFailClosedInvariants(t *testing.T) {
	badExprs := []string{
		"",
		"   ",
		"\t\n",
		"(m",
		"m)",
		"((m)",
		"()",
		"m/(s",
		"*m",
		"m*",
		"m/",
		"/m",
		"m**s",
		"m//s",
		"m^",
		"m^()",
		"m^(1/)",
		"m^(/2)",
		"2",
		"0",
		"3.14",
		"100 m",
		"m 2",
		"2 m/s",
		"m^0",
		"m^25",
		"m^-25",
		"m^(1/13)",
		"m^(1/0)",
		"m^1.1234567",
		"m^1.",
		"m^10001",
		"kkg",
		"mkg",
		"Mkg",
		"kdB",
		"mdB",
		"dB^2",
		"dB*m",
		"m/dB",
		"unknownunit",
	}
	for _, expr := range badExprs {
		if d, err := Parse(expr); err == nil {
			t.Fatalf("Parse(%q) unexpectedly succeeded with %s", expr, d.String())
		}
	}

	// Zero-denominator Pow must fail closed.
	m := mustParse(t, "m")
	if _, err := m.Pow(1, 0); err == nil {
		t.Fatal("Pow(1, 0) unexpectedly succeeded")
	}

	// Decibel closure rules.
	dB := mustParse(t, "dB")
	one := mustParse(t, "1")
	if !dB.IsLogRatio() || !dB.IsDimensionless() {
		t.Fatalf("dB must be both log-ratio and dimensionless")
	}
	if dB.SameDimension(one) {
		t.Fatal("dB must remain distinct from plain dimensionless 1")
	}
	if got, err := dB.Pow(1, 1); err != nil || !got.IsLogRatio() {
		t.Fatalf("dB^(1/1) should succeed and keep log-ratio flag: got %v, err %v", got, err)
	}
	if got, err := dB.Mul(one); err != nil || !got.IsLogRatio() {
		t.Fatalf("dB*1 should succeed and keep log-ratio flag: got %v, err %v", got, err)
	}
	if _, err := dB.Pow(2, 1); err == nil {
		t.Fatal("dB^2 unexpectedly succeeded")
	}
	if _, err := dB.Mul(m); err == nil {
		t.Fatal("dB*m unexpectedly succeeded")
	}

	// ParseSignature fail-closed cases.
	badSigs := []string{
		"",
		"   ",
		"m, ",
		", m",
		"N m, J",
		"m/s, km/h",
		"1, 1",
		"dB, dB",
		"m and unknownunit",
	}
	for _, sig := range badSigs {
		if dims, err := ParseSignature(sig); err == nil {
			t.Fatalf("ParseSignature(%q) unexpectedly succeeded with %v", sig, dims)
		}
	}
}

func TestConcurrentParseAndScaleImmutability(t *testing.T) {
	base := mustParse(t, "km")
	orig := base.Scale()
	if orig.Cmp(big.NewRat(1000, 1)) != 0 {
		t.Fatalf("km scale = %s, want 1000", orig.RatString())
	}
	// Mutating the returned copy must not affect subsequent Scale() calls.
	orig.SetInt64(999999)
	if base.Scale().Cmp(big.NewRat(1000, 1)) != 0 {
		t.Fatalf("Scale() did not return a defensive copy: got %s", base.Scale().RatString())
	}

	exprs := []string{"km/h", "N*m", "kg*m^2/s^2", "V/A", "uF", "kWh", "dB", "rad/s"}
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				expr := exprs[(id+i)%len(exprs)]
				d, err := Parse(expr)
				if err != nil {
					t.Errorf("goroutine %d Parse(%q) failed: %v", id, expr, err)
					return
				}
				s := d.Scale()
				s.Add(s, big.NewRat(1, 1))
				_ = d.String()
				_ = d.VectorString()
				_ = d.Key()
				_ = d.Describe()
			}
		}(g)
	}
	wg.Wait()
}
