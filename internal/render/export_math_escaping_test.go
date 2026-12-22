package render

import (
	"strings"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/models"
)

// TestHTMLExportEscapesMath pins that formula math is HTML-escaped in
// the HTML export. Math such as \sum_{j<k} or a matrix row joined by
// & is LaTeX source, but the browser parses the page before KaTeX
// reads the text: a bare <k} starts a tag and swallows the rest of
// the formula, and a bare & can start an entity. Escaped, the browser
// hands KaTeX the original characters as text.
func TestHTMLExportEscapesMath(t *testing.T) {
	sheet := &models.Sheet{
		Course: "TEST 101",
		Title:  "Escaping",
		Formulas: []models.Formula{{
			ID:    "bounded-sum",
			Name:  "Bounded sum",
			Topic: "Sums",
			Latex: `\sum_{j<k} a_j & b_j \text{ for } x<y`,
		}},
	}
	out, err := HTML(sheet)
	if err != nil {
		t.Fatal(err)
	}
	want := `<div class='math'>$$\sum_{j&lt;k} a_j &amp; b_j \text{ for } x&lt;y$$</div>`
	if !strings.Contains(out, want) {
		t.Errorf("HTML math is not escaped:\nwant substring: %s\ngot page:\n%s", want, out)
	}
	if strings.Contains(out, `\sum_{j<k}`) {
		t.Errorf("HTML contains raw math that a browser parses as a tag:\n%s", out)
	}
}
