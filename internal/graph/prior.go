package graph

import (
	"fmt"
	"sort"
)

// NextStep is one candidate for the next formula to learn, ranked
// by exact marginal gain: Unlocks lists the formulas that become
// derivable once this one is known, beyond the formula itself and
// beyond everything prior knowledge already derives. The gain
// respects derivation semantics, so learning one member of an
// AND path unlocks nothing until its partners are known, while
// completing any one alternative path unlocks its target. This is
// deliberately not structural leverage, which counts dependents
// whether or not they can actually be derived yet.
type NextStep struct {
	ID      string
	Unlocks []string
}

// PriorView is the study picture from a set of formulas a student
// already knows: what that knowledge already derives, what is
// still out of reach, the best next formulas to learn by marginal
// gain, and the exact memorize set for the rest of the sheet.
type PriorView struct {
	Known        []string
	Derivable    []string
	Remaining    []string
	Next         []NextStep
	MemorizeRest []string
}

// PriorView computes the study picture for prior knowledge.
// Unknown prior ids are an error, exactly as in MinMemorizeFor:
// silently ignoring a mistyped id would report a derivable set
// the student does not actually have. Duplicate ids collapse. A
// limit of zero returns every candidate; a negative limit is an
// error. Candidates are the formulas neither known nor already
// derivable, ranked by how much each one newly makes derivable,
// ties broken by id so the ranking is deterministic.
func (g *Graph) PriorView(prior []string, limit int) (PriorView, error) {
	if limit < 0 {
		return PriorView{}, fmt.Errorf("next-to-learn limit must not be negative: %d", limit)
	}
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		ids[n] = true
	}
	knownSet := map[string]bool{}
	for _, p := range prior {
		if !ids[p] {
			return PriorView{}, fmt.Errorf("unknown prior id: %s", p)
		}
		knownSet[p] = true
	}
	known := sortedKeys(knownSet)
	closed := g.Closure(knownSet)
	derivable := []string{}
	remaining := []string{}
	for _, n := range g.Nodes {
		switch {
		case knownSet[n]:
		case closed[n]:
			derivable = append(derivable, n)
		default:
			remaining = append(remaining, n)
		}
	}
	sort.Strings(derivable)
	sort.Strings(remaining)

	next := make([]NextStep, 0, len(remaining))
	for _, cand := range remaining {
		trial := make(map[string]bool, len(knownSet)+1)
		for k := range knownSet {
			trial[k] = true
		}
		trial[cand] = true
		unlocks := []string{}
		for id := range g.Closure(trial) {
			if !closed[id] && id != cand {
				unlocks = append(unlocks, id)
			}
		}
		sort.Strings(unlocks)
		next = append(next, NextStep{ID: cand, Unlocks: unlocks})
	}
	sort.Slice(next, func(i, j int) bool {
		if len(next[i].Unlocks) != len(next[j].Unlocks) {
			return len(next[i].Unlocks) > len(next[j].Unlocks)
		}
		return next[i].ID < next[j].ID
	})
	if limit > 0 && len(next) > limit {
		next = next[:limit]
	}

	rest := g.MinMemorizeSet(known)
	if rest == nil {
		rest = []string{}
	}
	return PriorView{
		Known:        known,
		Derivable:    derivable,
		Remaining:    remaining,
		Next:         next,
		MemorizeRest: rest,
	}, nil
}
