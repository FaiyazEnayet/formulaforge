package models

import (
	"strings"
	"testing"
)

// A sheet file is one YAML document. A second document after a ---
// separator must be refused, not silently dropped: before the fix,
// Load decoded only the first document, so every formula in the
// second document vanished from stats, exports, and practice with
// no error anywhere.
func TestLoadRejectsExtraYAMLDocument(t *testing.T) {
	data := []byte("course: X\ntitle: Y\nformulas:\n" +
		"  - {id: a, name: A, latex: x}\n" +
		"---\n" +
		"course: X\ntitle: Y continued\nformulas:\n" +
		"  - {id: b, name: B, latex: y}\n")
	sheet, err := Load(data)
	if err == nil {
		t.Fatalf("Load accepted a two-document sheet with %d formulas; the second document was silently dropped", len(sheet.Formulas))
	}
	if !strings.Contains(err.Error(), "more than one YAML document") {
		t.Errorf("error = %q, want it to name the extra document", err)
	}

	// An empty document in between does not hide a later one.
	data = []byte("course: X\ntitle: Y\nformulas:\n" +
		"  - {id: a, name: A, latex: x}\n" +
		"---\n---\n" +
		"formulas:\n  - {id: b, name: B, latex: y}\n")
	if _, err := Load(data); err == nil {
		t.Error("Load accepted a sheet whose third document holds formulas behind an empty second document")
	}
}

// The document-end marker and trailing comments carry no formulas,
// so a sheet that ends with them still loads.
func TestLoadAcceptsDocumentEndMarker(t *testing.T) {
	data := []byte("course: X\ntitle: Y\nformulas:\n" +
		"  - {id: a, name: A, latex: x}\n" +
		"...\n# trailing comment\n")
	sheet, err := Load(data)
	if err != nil {
		t.Fatalf("Load rejected a sheet ending with a document-end marker: %v", err)
	}
	if len(sheet.Formulas) != 1 {
		t.Errorf("got %d formulas, want 1", len(sheet.Formulas))
	}
}
