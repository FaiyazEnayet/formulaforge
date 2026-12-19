package graph

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A negative search budget is a caller mistake, not a request for
// an unbounded search. Before this guard, MaxNodes -5 or a negative
// MaxDuration silently ran the exact search to completion, the
// opposite of the cap the caller asked for. Zero stays the
// documented "no cap" value.
func TestBoundedSearchRejectsNegativeBudget(t *testing.T) {
	g := fo4BoundedSheet()
	targets := []string{"t1", "t2"}

	if _, err := g.MinMemorizeForBounded(context.Background(), targets, nil,
		SearchBudget{MaxNodes: -5}); err == nil ||
		!strings.Contains(err.Error(), "MaxNodes") {
		t.Errorf("negative MaxNodes: err = %v, want a MaxNodes refusal", err)
	}
	if _, err := g.MinMemorizeForBounded(context.Background(), targets, nil,
		SearchBudget{MaxDuration: -time.Second}); err == nil ||
		!strings.Contains(err.Error(), "MaxDuration") {
		t.Errorf("negative MaxDuration: err = %v, want a MaxDuration refusal", err)
	}
	res, err := g.MinMemorizeForBounded(context.Background(), targets, nil,
		SearchBudget{})
	if err != nil {
		t.Fatalf("zero budget (no cap): %v", err)
	}
	if !res.Exact {
		t.Errorf("zero budget run Exact = false, want the completed exact search")
	}
}
