package models

import (
	"math/rand"
	"strings"
	"testing"
)

const ff13ValidSheet = `course: test
title: Test Sheet
formulas:
  - id: a
    name: A
    latex: a
  - id: b
    name: B
    latex: b
    derives_from: [a]
  - id: c
    name: C
    latex: c
    alt_derives_from: [[a], [b]]
    derivation_rules:
      - {statement: "c from a", reference: "r1", status: reviewed}
      - {statement: "c from b", reference: "r2", status: unreviewed}
`

// ff13BadSheets are inputs Load must reject, each with the fragment
// the error must mention so a regression cannot hide behind a
// different failure.
var ff13BadSheets = []struct {
	name string
	yaml string
	want string
}{
	{"unclosed bracket", "foo: [bar\n", "parse sheet"},
	{"tab indent", "course: a\nformulas:\n\t- id: x\n", "parse sheet"},
	{"bad formulas type", "course: a\nformulas: 42\n", "parse sheet"},
	{"duplicate keys", "course: a\ncourse: b\nformulas:\n  - id: x\n    name: X\n", "parse sheet"},
	{"empty input", "", "sheet has no formulas"},
	{"nil input", "", "sheet has no formulas"},
	{"no formulas key", "course: a\ntitle: T\n", "sheet has no formulas"},
	{"unknown derives link", "course: a\nformulas:\n  - id: x\n    name: X\n    derives_from: [ghost]\n", "unknown id: ghost"},
	{"unknown alt link", "course: a\nformulas:\n  - id: x\n    name: X\n    alt_derives_from: [[ghost]]\n", "unknown id: ghost"},
	{"unknown conceptual link", "course: a\nformulas:\n  - id: x\n    name: X\n    conceptual_prerequisites: [ghost]\n", "unknown id: ghost"},
	{"unknown field", "course: a\nformulas:\n  - id: x\n    name: X\n    bogus_field: 1\n", "bogus_field"},
	{"typoed derives field", "course: a\nformulas:\n  - id: x\n    name: X\n    derives_form: [x]\n", "derives_form"},
	{"duplicate id", "course: a\nformulas:\n  - id: x\n    name: X\n  - id: x\n    name: Y\n", "duplicate formula id: x"},
	{"missing id", "course: a\nformulas:\n  - name: X\n", "has no id"},
	{"self derive", "course: a\nformulas:\n  - id: x\n    name: X\n    derives_from: [x]\n", "derives from itself"},
	{"empty alt path", "course: a\nformulas:\n  - id: x\n    name: X\n    alt_derives_from: [[]]\n", "empty alternative derivation path"},
	{"bad rule status", "course: a\nformulas:\n  - id: x\n    name: X\n    derives_from: [y]\n    derivation_rules: [{status: maybe}]\n  - id: y\n    name: Y\n", "invalid derivation rule status"},
	{"rule without path", "course: a\nformulas:\n  - id: x\n    name: X\n    derivation_rules: [{status: reviewed}]\n", "no matching derivation path"},
	{"self conceptual", "course: a\nformulas:\n  - id: x\n    name: X\n    conceptual_prerequisites: [x]\n", "lists itself as a conceptual prerequisite"},
	{"conceptual cycle", "course: a\nformulas:\n  - id: x\n    name: X\n    conceptual_prerequisites: [y]\n  - id: y\n    name: Y\n    conceptual_prerequisites: [x]\n", "conceptual prerequisite cycle"},
}

// TestStage3Formulaforge13 is the FF-13 regression test: malformed
// YAML and unknown links are rejected, unknown fields are rejected
// instead of silently dropped, errors are deterministic, and a
// seeded pseudo-fuzz sweep over mutated sheets never panics.
func TestStage3Formulaforge13(t *testing.T) {
	if _, err := Load([]byte(ff13ValidSheet)); err != nil {
		t.Fatalf("valid sheet rejected: %v", err)
	}
	if _, err := Load(nil); err == nil || !strings.Contains(err.Error(), "sheet has no formulas") {
		t.Errorf("Load(nil) = %v, want a \"sheet has no formulas\" error", err)
	}

	for _, tc := range ff13BadSheets {
		var input []byte
		if tc.name != "nil input" {
			input = []byte(tc.yaml)
		}
		_, err := Load(input)
		if err == nil {
			t.Errorf("%s: Load accepted input it must reject", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not mention %q", tc.name, err, tc.want)
		}
		// Errors are deterministic: the same bad input always
		// reports the same message.
		_, err2 := Load(input)
		if err2 == nil || err.Error() != err2.Error() {
			t.Errorf("%s: errors differ across calls: %q vs %v", tc.name, err, err2)
		}
	}

	// Every embedded sheet still loads under strict decoding.
	for _, name := range ListSheets() {
		if _, err := LoadSheetByName(name); err != nil {
			t.Errorf("embedded sheet %s rejected: %v", name, err)
		}
	}

	// Seeded pseudo-fuzz: random bytes, truncations, byte flips,
	// and line duplications of a valid sheet must never panic, and
	// the error for a given input must be identical on repeat.
	rng := rand.New(rand.NewSource(13))
	const alphabet = "abcxyz01:[]{}-,.# \n\t\"'_"
	for i := 0; i < 300; i++ {
		n := rng.Intn(200)
		buf := make([]byte, n)
		for j := range buf {
			buf[j] = alphabet[rng.Intn(len(alphabet))]
		}
		ff13AssertLoadDeterministic(t, buf)
	}
	lines := strings.Split(ff13ValidSheet, "\n")
	for i := 0; i < 300; i++ {
		mut := append([]string{}, lines...)
		switch rng.Intn(3) {
		case 0: // truncate at a random line
			cut := rng.Intn(len(mut) + 1)
			mut = mut[:cut]
		case 1: // flip one byte
			joined := []byte(strings.Join(mut, "\n"))
			if len(joined) > 0 {
				joined[rng.Intn(len(joined))] = alphabet[rng.Intn(len(alphabet))]
			}
			ff13AssertLoadDeterministic(t, joined)
			continue
		case 2: // duplicate a random line
			if len(mut) > 0 {
				at := rng.Intn(len(mut))
				mut = append(mut[:at:at], append([]string{mut[at]}, mut[at:]...)...)
			}
		}
		ff13AssertLoadDeterministic(t, []byte(strings.Join(mut, "\n")))
	}
}

func ff13AssertLoadDeterministic(t *testing.T, data []byte) {
	t.Helper()
	_, err1 := Load(data)
	_, err2 := Load(data)
	switch {
	case (err1 == nil) != (err2 == nil):
		t.Fatalf("Load(%q): nil-ness differs across calls: %v vs %v", data, err1, err2)
	case err1 != nil && err1.Error() != err2.Error():
		t.Fatalf("Load(%q): errors differ across calls: %q vs %q", data, err1, err2)
	}
}

// FuzzLoad feeds arbitrary bytes to the sheet loader: anything that
// is not a valid sheet must be rejected with a deterministic error,
// and nothing may panic or hang. Inputs over 64 KiB are skipped:
// real sheets are far smaller, and unbounded input only burns
// parse time.
func FuzzLoad(f *testing.F) {
	f.Add([]byte(ff13ValidSheet))
	f.Add([]byte("foo: [bar\n"))
	f.Add([]byte(""))
	f.Add([]byte("course: a\nformulas:\n  - id: x\n    name: X\n    bogus_field: 1\n"))
	f.Add([]byte("course: a\nformulas:\n  - id: x\n    name: X\n    derives_from: [ghost]\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		ff13AssertLoadDeterministic(t, data)
	})
}
