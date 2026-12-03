package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// compileTex runs pdflatex over doc in a fresh temp directory and
// reports whether a PDF came out. It skips the test when no TeX engine
// is installed, so a machine without TeX can still run the suite; CI
// always installs TeX, so the check runs there.
func compileTex(t *testing.T, doc string) error {
	t.Helper()
	pdftex, err := exec.LookPath("pdflatex")
	if err != nil {
		t.Skip("pdflatex not installed")
	}
	dir := t.TempDir()
	texPath := filepath.Join(dir, "sheet.tex")
	if err := os.WriteFile(texPath, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pdftex, "-interaction=nonstopmode", "-halt-on-error", "sheet.tex")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Logf("pdflatex output:\n%s", out)
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "sheet.pdf")); err != nil {
		t.Logf("pdflatex output:\n%s", out)
		t.Fatal("pdflatex exited 0 but produced no PDF")
	}
	return nil
}

// TestLatexTypesets compiles every sheet's .tex export with a real TeX
// engine. The structural tests only check that the document looks like
// LaTeX; this is the test that proves it actually typesets.
func TestLatexTypesets(t *testing.T) {
	for _, name := range models.ListSheets() {
		s := loadSheet(t, name)
		doc, err := Latex(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := compileTex(t, doc); err != nil {
			t.Errorf("%s: pdflatex failed: %v", name, err)
		}
	}
}

// TestLatexTypesetCatchesUnescapedText is the negative control for the
// typeset test: the same document that compiles cleanly must fail to
// compile once a single escape is stripped. If this ever passes, the
// positive test above could not catch an escaping regression either.
func TestLatexTypesetCatchesUnescapedText(t *testing.T) {
	sheet := &models.Sheet{
		Course:      "TST 101",
		Title:       "Typeset & escape check",
		Description: "forces & motion, 100% coverage",
		Formulas: []models.Formula{{
			ID:          "t1",
			Name:        "Test & formula",
			Topic:       "Basics",
			Latex:       `x^2`,
			Description: "a & b, 100% sure",
		}},
	}
	doc, err := Latex(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if err := compileTex(t, doc); err != nil {
		t.Fatalf("clean synthetic sheet failed to compile: %v", err)
	}
	broken, n := strings.Replace(doc, `\&`, `&`, 1), strings.Count(doc, `\&`)
	if n == 0 {
		t.Fatal("synthetic sheet produced no escaped ampersand to strip; the negative control is vacuous")
	}
	if err := compileTex(t, broken); err == nil {
		t.Error("pdflatex compiled the document with a stripped escape; the typeset test would miss an escaping regression")
	}
}
