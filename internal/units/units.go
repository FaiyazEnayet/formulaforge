// Package units is a dimensional-analysis engine for the unit
// signatures sheets declare in their units field.
//
// A signature such as "kg m/s^2", "N", or "m/s and m/s^2" (a formula
// with several outputs) parses into exact dimension vectors over the
// seven SI base dimensions plus plane angle, with rational exponents
// and an exact rational scale relative to coherent SI. That makes
// claims checkable instead of decorative: N and kg m/s^2 are the same
// dimension, torque in N m and energy in J are dimensionally
// indistinguishable, rad/s is not Hz, km and m share a dimension at
// different scales, and prose such as "velocity is fast" is not a
// unit signature at all.
//
// Angle is tracked as its own pseudo-dimension. SI treats the radian
// as dimensionless, which would collapse angular frequency (rad/s)
// into frequency (Hz) and torque into energy with no way to say why
// one pair is a real distinction and the other is the famous
// dimensional coincidence. Keeping angle explicit preserves both
// facts: N m and J still coincide, rad/s and Hz do not.
//
// The decibel is a logarithmic ratio, not a dimension. It parses only
// standing alone, never inside a product, quotient, or power, so dB
// can never silently multiply into a physical dimension.
package units

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"unicode"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// frac is a reduced rational exponent. The zero value is not valid;
// use fracOf.
type frac struct{ n, d int }

func fracOf(n, d int) frac {
	if d < 0 {
		n, d = -n, -d
	}
	if n == 0 {
		return frac{0, 1}
	}
	g := gcd(abs(n), d)
	return frac{n / g, d / g}
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (f frac) add(g frac) frac { return fracOf(f.n*g.d+g.n*f.d, f.d*g.d) }
func (f frac) mul(g frac) frac { return fracOf(f.n*g.n, f.d*g.d) }
func (f frac) neg() frac       { return frac{-f.n, f.d} }
func (f frac) isZero() bool    { return f.n == 0 }
func (f frac) String() string {
	if f.d == 1 {
		return fmt.Sprintf("%d", f.n)
	}
	return fmt.Sprintf("%d/%d", f.n, f.d)
}

// Dimension indices: the seven SI base dimensions, then angle.
const (
	dimMass = iota
	dimLength
	dimTime
	dimCurrent
	dimTemp
	dimAmount
	dimLuminous
	dimAngle
	dimCount
)

var baseSymbols = [dimCount]string{"kg", "m", "s", "A", "K", "mol", "cd", "rad"}
var baseNames = [dimCount]string{"M", "L", "T", "I", "Θ", "N", "J", "∠"}

// Dimension is one parsed unit expression: exact rational exponents
// over the base dimensions, an exact scale relative to coherent SI
// (1000 for km, 1 for m), and a flag for the logarithmic decibel.
type Dimension struct {
	exp   [dimCount]frac
	scale *big.Rat // nil means 1
	log   bool
}

func dimensionless() Dimension {
	var d Dimension
	for i := range d.exp {
		d.exp[i] = frac{0, 1}
	}
	return d
}

func (d Dimension) scaleRat() *big.Rat {
	if d.scale == nil {
		return big.NewRat(1, 1)
	}
	return new(big.Rat).Set(d.scale)
}

// Scale returns the exact factor converting this unit to coherent SI
// base units: 1000 for km, 60 for min, 1/1000 for L.
func (d Dimension) Scale() *big.Rat { return d.scaleRat() }

// IsLogRatio reports whether the dimension is the decibel.
func (d Dimension) IsLogRatio() bool { return d.log }

// IsDimensionless reports whether every exponent is zero. The
// decibel and a plain ratio are both dimensionless; IsLogRatio and
// SameDimension keep them distinct.
func (d Dimension) IsDimensionless() bool {
	for _, e := range d.exp {
		if !e.isZero() {
			return false
		}
	}
	return true
}

// SameDimension reports whether two units measure the same kind of
// quantity, ignoring scale: km and m agree, rad/s and Hz do not, and
// dB agrees with neither a plain ratio nor anything else.
func (d Dimension) SameDimension(o Dimension) bool {
	return d.exp == o.exp && d.log == o.log
}

// Equal reports whether two units are the same dimension at the same
// scale: N equals kg m/s^2, km does not equal m.
func (d Dimension) Equal(o Dimension) bool {
	return d.SameDimension(o) && d.scaleRat().Cmp(o.scaleRat()) == 0
}

// Mul multiplies two dimensions, as in N·m. A decibel can only be
// multiplied by a plain dimensionless unit.
func (d Dimension) Mul(o Dimension) (Dimension, error) {
	if d.log || o.log {
		if d.log && o.IsDimensionless() && !o.log {
			return d, nil
		}
		if o.log && d.IsDimensionless() && !d.log {
			return o, nil
		}
		return Dimension{}, fmt.Errorf("a decibel cannot be multiplied into a unit product")
	}
	out := dimensionless()
	for i := range out.exp {
		out.exp[i] = d.exp[i].add(o.exp[i])
	}
	out.scale = new(big.Rat).Mul(d.scaleRat(), o.scaleRat())
	return out, nil
}

// Div divides two dimensions, as in J/s.
func (d Dimension) Div(o Dimension) (Dimension, error) {
	inv, err := o.Pow(-1, 1)
	if err != nil {
		return Dimension{}, err
	}
	return d.Mul(inv)
}

// Pow raises a dimension to the rational power num/den, as in
// (m^2)^(1/2) = m. A decibel admits only the first power.
func (d Dimension) Pow(num, den int) (Dimension, error) {
	if den == 0 {
		return Dimension{}, fmt.Errorf("exponent denominator must not be zero")
	}
	p := fracOf(num, den)
	if d.log {
		if p == fracOf(1, 1) {
			return d, nil
		}
		return Dimension{}, fmt.Errorf("a decibel cannot be raised to a power")
	}
	out := dimensionless()
	for i := range out.exp {
		out.exp[i] = d.exp[i].mul(p)
	}
	scale, err := ratPow(d.scaleRat(), p)
	if err != nil {
		return Dimension{}, err
	}
	out.scale = scale
	return out, nil
}

// ratPow raises a positive rational to a rational power. Scales in
// the unit table are powers of ten or small integers, so integer
// powers are exact; a fractional power of a non-perfect-power scale
// has no exact rational value and falls back to the nearest rational
// float approximation, which only affects Scale, never the dimension
// exponents that equality of kind depends on. Non-finite results
// return an error rather than silently falling back to 1.
func ratPow(r *big.Rat, p frac) (*big.Rat, error) {
	if p.isZero() {
		return big.NewRat(1, 1), nil
	}
	if p.d == 1 {
		out := big.NewRat(1, 1)
		base := new(big.Rat).Set(r)
		n := p.n
		if n < 0 {
			if base.Sign() == 0 {
				return nil, fmt.Errorf("cannot raise zero scale to negative power %d", p.n)
			}
			base.Inv(base)
			n = -n
		}
		for ; n > 0; n-- {
			out.Mul(out, base)
		}
		return out, nil
	}
	f, _ := r.Float64()
	val := powFloat(f, float64(p.n)/float64(p.d))
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return nil, fmt.Errorf("scale %s raised to %s is not finite", r.RatString(), p)
	}
	approx := new(big.Rat).SetFloat64(val)
	if approx == nil {
		return nil, fmt.Errorf("scale %s raised to %s cannot be represented as a rational", r.RatString(), p)
	}
	return approx, nil
}

func powFloat(base, exp float64) float64 { return math.Pow(base, exp) }

// String returns the canonical coherent-SI form, for example
// "kg m s^-2" for N and "kg m^2 s^-2" for both J and N m. It
// re-parses to the same dimension. Scale is not shown; see
// Describe.
func (d Dimension) String() string {
	if d.log {
		return "dB"
	}
	var parts []string
	for i, e := range d.exp {
		if e.isZero() {
			continue
		}
		if e == fracOf(1, 1) {
			parts = append(parts, baseSymbols[i])
		} else if e.d == 1 {
			parts = append(parts, fmt.Sprintf("%s^%d", baseSymbols[i], e.n))
		} else {
			parts = append(parts, fmt.Sprintf("%s^(%s)", baseSymbols[i], e))
		}
	}
	if len(parts) == 0 {
		return "1"
	}
	return strings.Join(parts, " ")
}

// VectorString returns the dimension vector in M L T I Θ N J ∠
// notation, for example "M L T^-2" for force and "1" for a ratio.
func (d Dimension) VectorString() string {
	if d.log {
		return "log-ratio"
	}
	var parts []string
	for i, e := range d.exp {
		if e.isZero() {
			continue
		}
		if e == fracOf(1, 1) {
			parts = append(parts, baseNames[i])
		} else {
			parts = append(parts, fmt.Sprintf("%s^%s", baseNames[i], e))
		}
	}
	if len(parts) == 0 {
		return "1"
	}
	return strings.Join(parts, " ")
}

// Describe returns the canonical form with scale when the unit is not
// coherent SI, for example "1000 m" for km and "60 s" for min.
func (d Dimension) Describe() string {
	if s := d.scaleRat(); s.Cmp(big.NewRat(1, 1)) != 0 && !d.log {
		return s.RatString() + " " + d.String()
	}
	return d.String()
}

// Key is a stable grouping key: two units share a key exactly when
// they have the same dimension, whatever their scale or spelling.
func (d Dimension) Key() string {
	if d.log {
		return "dB"
	}
	return d.VectorString()
}

// unitDef is one entry in the unit table.
type unitDef struct {
	exp   [dimCount]int
	scale *big.Rat
	log   bool
}

func def(scale *big.Rat, exps ...int) unitDef {
	var u unitDef
	copy(u.exp[:], exps)
	u.scale = scale
	return u
}

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("units: bad scale " + s)
	}
	return r
}

// The unit table: SI base units, the SI derived units with special
// names, angle, and the non-SI units sheets plausibly declare.
// Exponents are M, L, T, I, Θ, N, J, ∠.
var unitTable = map[string]unitDef{
	// Base.
	"kg":  def(nil, 1),
	"g":   def(rat("1/1000"), 1),
	"m":   def(nil, 0, 1),
	"s":   def(nil, 0, 0, 1),
	"A":   def(nil, 0, 0, 0, 1),
	"K":   def(nil, 0, 0, 0, 0, 1),
	"mol": def(nil, 0, 0, 0, 0, 0, 1),
	"cd":  def(nil, 0, 0, 0, 0, 0, 0, 1),
	"rad": def(nil, 0, 0, 0, 0, 0, 0, 0, 1),
	"sr":  def(nil, 0, 0, 0, 0, 0, 0, 0, 2),
	// Derived with special names.
	"Hz":  def(nil, 0, 0, -1),
	"N":   def(nil, 1, 1, -2),
	"Pa":  def(nil, 1, -1, -2),
	"J":   def(nil, 1, 2, -2),
	"W":   def(nil, 1, 2, -3),
	"C":   def(nil, 0, 0, 1, 1),
	"V":   def(nil, 1, 2, -3, -1),
	"Ω":   def(nil, 1, 2, -3, -2),
	"ohm": def(nil, 1, 2, -3, -2),
	"F":   def(nil, -1, -2, 4, 2),
	"H":   def(nil, 1, 2, -2, -2),
	"T":   def(nil, 1, 0, -2, -1),
	"Wb":  def(nil, 1, 2, -2, -1),
	"lm":  def(nil, 0, 0, 0, 0, 0, 0, 1, 2),
	"lx":  def(nil, 0, -2, 0, 0, 0, 0, 1, 2),
	"Bq":  def(nil, 0, 0, -1),
	"Gy":  def(nil, 0, 2, -2),
	"Sv":  def(nil, 0, 2, -2),
	"kat": def(nil, 0, 0, -1, 0, 0, 1),
	// Non-SI units in common sheet use.
	"min": def(rat("60"), 0, 0, 1),
	"h":   def(rat("3600"), 0, 0, 1),
	"L":   def(rat("1/1000"), 0, 3),
	"Wh":  def(rat("3600"), 1, 2, -2),
	"Ah":  def(rat("3600"), 0, 0, 1, 1),
	"eV":  def(rat("1602176634/10000000000000000000000000000"), 1, 2, -2),
	"dB":  {log: true},
}

// SI prefixes. Resolution is exact-match first, so "Pa" is the
// pascal and "pA" the picoampere, "m" is the metre and "ms" the
// millisecond, "T" is the tesla and "Tm" the terametre.
var prefixes = map[string]*big.Rat{
	"Y": rat("1000000000000000000000000"), "Z": rat("1000000000000000000000"),
	"E": rat("1000000000000000000"), "P": rat("1000000000000000"),
	"T": rat("1000000000000"), "G": rat("1000000000"), "M": rat("1000000"),
	"k": rat("1000"), "h": rat("100"), "da": rat("10"), "d": rat("1/10"),
	"c": rat("1/100"), "m": rat("1/1000"), "µ": rat("1/1000000"),
	"μ": rat("1/1000000"), "u": rat("1/1000000"), "n": rat("1/1000000000"),
	"p": rat("1/1000000000000"), "f": rat("1/1000000000000000"),
	"a": rat("1/1000000000000000000"), "z": rat("1/1000000000000000000000"),
	"y": rat("1/1000000000000000000000000"),
}

func lookupUnit(name string) (Dimension, bool) {
	if u, ok := unitTable[name]; ok {
		return u.dimension(), true
	}
	// Longest prefix first so "da" wins over "d".
	for _, plen := range []int{2, 1} {
		runes := []rune(name)
		if len(runes) <= plen {
			continue
		}
		prefix, rest := string(runes[:plen]), string(runes[plen:])
		scale, ok := prefixes[prefix]
		if !ok {
			continue
		}
		// SI forbids double prefixes on kg (write g or Mg instead).
		if u, ok := unitTable[rest]; ok && !u.log && rest != "kg" {
			d := u.dimension()
			d.scale = new(big.Rat).Mul(scale, d.scaleRat())
			return d, true
		}
	}
	return Dimension{}, false
}

func (u unitDef) dimension() Dimension {
	d := dimensionless()
	for i, e := range u.exp {
		d.exp[i] = fracOf(e, 1)
	}
	if u.scale != nil {
		d.scale = new(big.Rat).Set(u.scale)
	}
	d.log = u.log
	return d
}

// parser is a recursive-descent parser over one unit expression.
// Grammar:
//
//	expr   := factor { ("*" | "·" | "×" | juxtaposition) factor | "/" factor }
//	factor := atom [ "^" exponent ]
//	atom   := unit | "1" | "(" expr ")"
//	exponent := signed integer | signed decimal | "(" signed fraction ")"
//
// Division binds to the single factor after it, the usual unit
// convention: kg/m/s is kg m^-1 s^-1 and J/(kg K) needs its
// parentheses. Numbers other than 1 are rejected: a scale belongs in
// a prefix, not in a bare coefficient a reader can misread.
type parser struct {
	src []rune
	pos int
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) && unicode.IsSpace(p.src[p.pos]) {
		p.pos++
	}
}

func (p *parser) peek() (rune, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return 0, false
	}
	return p.src[p.pos], true
}

// Parse parses one unit expression such as "kg m/s^2", "N m",
// "J/(kg K)", "(m/s)^2", or "dB" into its Dimension.
func Parse(expr string) (Dimension, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return Dimension{}, fmt.Errorf("empty unit expression")
	}
	p := &parser{src: []rune(trimmed)}
	d, err := p.parseExpr()
	if err != nil {
		return Dimension{}, fmt.Errorf("units %q: %w", expr, err)
	}
	p.skipSpace()
	if p.pos < len(p.src) {
		return Dimension{}, fmt.Errorf("units %q: unexpected %q", expr, string(p.src[p.pos:]))
	}
	return d, nil
}

// ParseSignature parses a declared units field, which may name
// several outputs separated by "and" or commas, as in
// "m/s and m/s^2". Every part must parse, and two parts with the
// same dimension are rejected as a likely typo.
func ParseSignature(sig string) ([]Dimension, error) {
	parts := splitSignature(sig)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty unit signature")
	}
	out := make([]Dimension, 0, len(parts))
	for _, part := range parts {
		d, err := Parse(part)
		if err != nil {
			return nil, err
		}
		for _, prev := range out {
			if prev.SameDimension(d) {
				return nil, fmt.Errorf("units %q: %q repeats the dimension %s already declared", sig, strings.TrimSpace(part), d.VectorString())
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// splitSignature splits on top-level "and" and commas, so a
// parenthesized group is never cut in half.
func splitSignature(sig string) []string {
	var parts []string
	depth := 0
	start := 0
	runes := []rune(sig)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, string(runes[start:i]))
				start = i + 1
			}
		default:
			if depth == 0 && isAndAt(runes, i) {
				parts = append(parts, string(runes[start:i]))
				start = i + 3
				i += 2
			}
		}
	}
	parts = append(parts, string(runes[start:]))
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		} else if len(parts) > 1 {
			// An empty part beside real ones ("m and", ", m") is a
			// typo, not an absent signature.
			out = append(out, p)
		}
	}
	return out
}

func isAndAt(runes []rune, i int) bool {
	if i+2 >= len(runes) || string(runes[i:i+3]) != "and" {
		return false
	}
	before := i == 0 || unicode.IsSpace(runes[i-1])
	after := i+3 == len(runes) || unicode.IsSpace(runes[i+3])
	return before && after
}

func (p *parser) parseExpr() (Dimension, error) {
	result, err := p.parseFactor()
	if err != nil {
		return Dimension{}, err
	}
	for {
		c, ok := p.peek()
		if !ok || c == ')' {
			return result, nil
		}
		divide := false
		switch c {
		case '*', '·', '×':
			p.pos++
		case '/':
			p.pos++
			divide = true
		default:
			// Juxtaposition multiplies: "kg m" is kg·m. Anything
			// that cannot start a factor is an error in
			// parseFactor, which names it.
		}
		factor, err := p.parseFactor()
		if err != nil {
			return Dimension{}, err
		}
		if divide {
			result, err = result.Div(factor)
		} else {
			result, err = result.Mul(factor)
		}
		if err != nil {
			return Dimension{}, err
		}
	}
}

func (p *parser) parseFactor() (Dimension, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return Dimension{}, fmt.Errorf("expression ends where a unit was expected")
	}
	var base Dimension
	switch c := p.src[p.pos]; {
	case c == '(':
		p.pos++
		inner, err := p.parseExpr()
		if err != nil {
			return Dimension{}, err
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return Dimension{}, fmt.Errorf("missing closing parenthesis")
		}
		p.pos++
		base = inner
	case c == '1':
		p.pos++
		if p.pos < len(p.src) && unicode.IsDigit(p.src[p.pos]) {
			return Dimension{}, fmt.Errorf("bare numbers are not units; use a prefix such as k or m")
		}
		base = dimensionless()
	case unicode.IsDigit(c):
		return Dimension{}, fmt.Errorf("bare numbers are not units; use a prefix such as k or m")
	case unicode.IsLetter(c) || c == 'µ' || c == 'μ' || c == 'Ω':
		start := p.pos
		for p.pos < len(p.src) && (unicode.IsLetter(p.src[p.pos]) || p.src[p.pos] == 'µ' || p.src[p.pos] == 'μ' || p.src[p.pos] == 'Ω') {
			p.pos++
		}
		name := string(p.src[start:p.pos])
		d, ok := lookupUnit(name)
		if !ok {
			return Dimension{}, fmt.Errorf("unknown unit %q", name)
		}
		base = d
	default:
		return Dimension{}, fmt.Errorf("unexpected %q where a unit was expected", string(c))
	}
	// Optional exponent. No space is allowed between the unit and
	// its caret in sheet style, but accepting one costs nothing.
	save := p.pos
	p.skipSpace()
	if p.pos < len(p.src) && p.src[p.pos] == '^' {
		p.pos++
		exp, err := p.parseExponent()
		if err != nil {
			return Dimension{}, err
		}
		return base.Pow(exp.n, exp.d)
	}
	p.pos = save
	return base, nil
}

const (
	maxExponentMagnitude   = 24
	maxExponentDenominator = 12
)

func (p *parser) parseExponent() (frac, error) {
	p.skipSpace()
	parenthesized := false
	if p.pos < len(p.src) && p.src[p.pos] == '(' {
		parenthesized = true
		p.pos++
		p.skipSpace()
	}
	sign := 1
	if p.pos < len(p.src) && (p.src[p.pos] == '-' || p.src[p.pos] == '+') {
		if p.src[p.pos] == '-' {
			sign = -1
		}
		p.pos++
	}
	num, err := p.parseUnsignedInt()
	if err != nil {
		return frac{}, fmt.Errorf("exponent must be an integer, a decimal, or a parenthesized fraction")
	}
	exp := fracOf(sign*num, 1)
	// Decimal exponent: ^0.5 or ^-1.5.
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		fracDigits, digits, err := p.parseUnsignedIntCounted()
		if err != nil || digits > 6 {
			return frac{}, fmt.Errorf("exponent decimal needs digits after the point")
		}
		den := 1
		for ; digits > 0; digits-- {
			den *= 10
		}
		exp = fracOf(sign*(num*den+fracDigits), den)
	}
	// Fraction exponent, parenthesized so m^1/2 cannot be misread
	// as (m^1)/2: ^(1/2).
	if parenthesized {
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == '/' {
			p.pos++
			p.skipSpace()
			den, err := p.parseUnsignedInt()
			if err != nil || den == 0 {
				return frac{}, fmt.Errorf("exponent fraction needs a nonzero denominator")
			}
			exp = fracOf(exp.n, exp.d*den)
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return frac{}, fmt.Errorf("missing closing parenthesis in exponent")
		}
		p.pos++
	}
	if exp.isZero() {
		return frac{}, fmt.Errorf("zero exponent declares nothing; write the unit it reduces to")
	}
	if abs(exp.n) > maxExponentMagnitude*exp.d {
		return frac{}, fmt.Errorf("exponent %s is implausibly large for a unit", exp)
	}
	if exp.d > maxExponentDenominator {
		return frac{}, fmt.Errorf("exponent %s has too fine a denominator for a unit", exp)
	}
	return exp, nil
}

func (p *parser) parseUnsignedInt() (int, error) {
	n, _, err := p.parseUnsignedIntCounted()
	return n, err
}

func (p *parser) parseUnsignedIntCounted() (int, int, error) {
	start := p.pos
	n := 0
	for p.pos < len(p.src) && unicode.IsDigit(p.src[p.pos]) {
		n = n*10 + int(p.src[p.pos]-'0')
		if n > 10000 {
			return 0, 0, fmt.Errorf("number too large")
		}
		p.pos++
	}
	if p.pos == start {
		return 0, 0, fmt.Errorf("number expected")
	}
	return n, p.pos - start, nil
}

// FormulaUnits is one formula's parsed declared signature.
type FormulaUnits struct {
	ID         string
	Name       string
	Declared   string
	Dimensions []Dimension
}

// Group collects every formula output sharing one dimension, with
// the distinct declared spellings that produced it. A group holding
// both "J" and "N m" is the dimensional coincidence made visible:
// the graph cannot tell energy from torque by units alone.
type Group struct {
	Dimension     Dimension
	FormulaIDs    []string
	DeclaredForms []string
}

// Report is the dimensional audit of one sheet.
type Report struct {
	Formulas    []FormulaUnits // formulas that declare units, sheet order
	WithUnits   int
	WithoutUnit int
	Groups      []Group // sorted by canonical dimension
	Errors      []string
}

// AnalyzeSheet parses every declared signature on a sheet and groups
// formula outputs by dimension. A formula with several outputs
// appears in each of its dimensions' groups. Unparseable signatures
// are collected in Errors, naming the formula, never silently
// dropped.
func AnalyzeSheet(s *models.Sheet) Report {
	var r Report
	groups := map[string]*Group{}
	for i := range s.Formulas {
		f := &s.Formulas[i]
		if strings.TrimSpace(f.Units) == "" {
			r.WithoutUnit++
			continue
		}
		dims, err := ParseSignature(f.Units)
		if err != nil {
			r.Errors = append(r.Errors, fmt.Sprintf("%s: %v", f.ID, err))
			continue
		}
		r.WithUnits++
		r.Formulas = append(r.Formulas, FormulaUnits{ID: f.ID, Name: f.Name, Declared: f.Units, Dimensions: dims})
		for _, d := range dims {
			key := d.Key()
			g, ok := groups[key]
			if !ok {
				g = &Group{Dimension: d}
				groups[key] = g
			}
			g.FormulaIDs = append(g.FormulaIDs, f.ID)
			seen := false
			for _, form := range g.DeclaredForms {
				if form == f.Units {
					seen = true
				}
			}
			if !seen {
				g.DeclaredForms = append(g.DeclaredForms, f.Units)
			}
		}
	}
	for _, g := range groups {
		sort.Strings(g.DeclaredForms)
		r.Groups = append(r.Groups, *g)
	}
	sort.Slice(r.Groups, func(a, b int) bool {
		return r.Groups[a].Dimension.String() < r.Groups[b].Dimension.String()
	})
	sort.Strings(r.Errors)
	return r
}
