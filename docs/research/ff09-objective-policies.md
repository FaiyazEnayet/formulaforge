# Objective-specific study policies (FF-09)

Leverage counts structural descendants, closure says what a known
set derives, and the minimum memorize set optimizes cardinality.
These answer different questions, so a single "best formula"
ranking has no universal meaning: the smallest set can be the
slowest to learn, and the set covering the most targets at a
budget can skip the one target that matters most.

`internal/planner/objectives.go` exposes the questions as separate
named policies. Every result carries its objective name, an
explanation of the question it answers, its solution kind, the
chosen set, covered and uncovered targets, the objective value in
its own unit, the total stated learning time, and the assumptions
it rests on.

## The policies

- `fewest-additional-memorized`: a smallest additional memorize
  set making every target derivable. Stated learning time and
  importance play no part.
- `minimum-stated-learning-time`: the set with the minimum total
  stated learning time making every target derivable. Stated times
  are the documented acquisition-cost model from FF-08, taken as
  given and never presented as measured difficulty. The set may
  memorize more formulas than the fewest-memorized policy.
- `maximum-derivable-targets-at-budget`: the most derivable
  targets within a stated learning-time budget, every target
  counting the same.
- `maximum-weighted-importance-at-budget`: the most summed target
  importance within the same budget. Importance exists only in
  this objective and the greedy comparison.
- `maximum-robust-coverage-uncertain-links-excluded`: the most
  targets derivable within the budget when uncertain links are
  excluded. A link is uncertain when its derivation rule is
  unreviewed or states assumptions; robust coverage counts only
  derivations through reviewed rules stating no assumptions, and
  the result states how many paths were excluded.
- `greedy-budgeted-coverage`: a greedy marginal-gain variant of
  the importance objective, included for comparison. It is always
  labelled HEURISTIC, never EXACT.

The five named policies are exact and run on the solvers already
in the tree (`MinMemorizeFor` and the FO5 weighted acquisition
solver); no search machinery is duplicated. Conceptual links never
grant derivability in any policy.

## Why greedy is only a heuristic

AND-complementary formulas can each cover nothing alone and
everything together. In the regression fixture, three targets each
need both `a` and `b` (stated time 3 each) while a fourth needs
only `c` (time 2), at budget 6. Greedy sees `c` covering a target
at once while `a` and `b` each cover nothing alone, spends on `c`,
and can no longer afford the pair: it covers 1 target where the
exact budgeted objective covers 3. The greedy result says so in
its explanation and carries no optimality claim.

## Consistency checks

- With every stated time equal to 1, minimum stated learning time
  returns exactly the fewest-memorized set.
- With a full budget, both budgeted objectives cover every target,
  and robust coverage covers every target that stays derivable
  without uncertain links.
- Adversarial fixtures make the objectives disagree as designed:
  fewest memorized and minimum time choose different sets on the
  same graph, and changing target importance flips the budgeted
  ranking while the count objective stays put.
- An exhaustive oracle over all subsets of small random graphs
  (including zero stated times, unreviewed rules, and
  assumption-carrying rules) agrees with every exact policy value,
  and the greedy value never beats the exact optimum.

## Use

Nothing activates by default. On the command line:

```text
formulaforge graph <sheet> --target t,u --objectives --budget 30 \
  --acquisition-costs a=2,b=3,c=10 --target-weights t=5
```

The stated learning times come from `--acquisition-costs`, else
the sheet's documented acquisition-cost inputs, else unit times
stated as such. `--target-weights` sets target importance and
`--prior` sets prior knowledge. The full comparison is in the
`--json` payload under `objective_policies`.
