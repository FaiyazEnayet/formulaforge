# Derivation witnesses, uncertainty, and counterfactual plans (FF-10)

A smallest memorize set on its own does not explain itself. It may be
optimal in the graph but opaque to the student using it, and a single
mistaken source edge can change the recommendation without any visible
trace. FF-10 adds the explanation layer: a deterministic derivation
witness for a target plan, a graph uncertainty flag, and plan
comparison under controlled changes.

## The witness

`Graph.DerivationWitness` emits the witness for a target plan as
ordered rule firings. Each step names the formula it derives, the
whole derivation path it fires, the index of the rule licensing it,
and that rule's provenance (statement, reference, assumptions), plus
the status the step gives its formula. Steps appear in topological
order, so every prerequisite is known, memorized, or derived by an
earlier step before it is used. The chosen path for each derived
formula is the first satisfied path in the deterministic path order,
the same choice the witness DAG makes, so the two agree.

The witness records a step for every formula the memorize set
derives, not only for the targets. A plan usually unlocks more than
its targets, and the witness shows all of it. The uncertainty flag
is scoped differently: it covers only the derivation cone of the
targets (the targets plus the prerequisites their steps depend on),
so an unrelated derivation elsewhere on the sheet never raises it.

Example, PHY 131, target `kinematic`, memorize set
`[vel-def]`:

```
derivation witness (3 steps, in study order):
  1. Constant-acceleration kinematics from Velocity and acceleration (definitions) (derived)
  2. Projectile motion from Constant-acceleration kinematics (derived)
  3. Rotational kinematics from Constant-acceleration kinematics, Velocity and acceleration (definitions) (derived)
memorized: Velocity and acceleration (definitions)
derived: Constant-acceleration kinematics, Projectile motion, Rotational kinematics
uncertainty: none, every edge in this plan is reviewed
proof: OPTIMAL, the search ran to completion, so this set is proven smallest; the witness on its own proves coverage only
```

## Statuses

Each formula in the witness carries exactly one status:

- `known`: prior knowledge, given before the plan.
- `memorized`: in the memorize set.
- `derived`: derived by a reviewed rule that states no assumptions.
- `assumed`: derived by a reviewed rule that states assumptions, so
  the step holds only under those assumptions. It is never reported
  as plain derived.

No shipped sheet carries derivation rules yet (a grep over the eight
shipped sheets finds no `derivation_rules` entries at all), so every
rule on a shipped sheet is certified by default, the `assumed`
status never fires on shipped data, and the uncertainty flag is clear
on every shipped plan. The statuses and the flag are pinned by
regression tests on a fixture sheet that does carry reviewed rules
with assumptions, unreviewed rules, and a conceptual-only link
(`TestStage3Formulaforge10`).

## The independent replayer

`Graph.ReplayWitness` verifies a witness against the graph and the
sheet without trusting the witness itself. It rejects a step that is
not exactly one whole certified derivation path, a step whose
recorded rule index, statement, reference, or assumptions do not
match the sheet rule licensing it, a step whose status does not
match the rule (assumed exactly when the rule states assumptions), a
step whose prerequisites are not available before it (which enforces
topological order and rules out cycles), a missing step for any
derived formula, a target the replay does not derive, a status map
that does not match the recomputed statuses, and an uncertainty flag
that does not match the recomputed flag. A step citing a conceptual
prerequisite as a derivation is rejected, because no conceptual link
is ever a certified derivation path. A formula whose only derivation
is unreviewed behaves as a root: it can be memorized but never
derived, and any plan touching it is flagged uncertain.

## What a witness does not claim

A witness proves coverage only: replaying it derives every target.
It never proves the memorize set is smallest or cheapest. Optimality
is a claim about the search that produced the set, carried in
`SearchProof` and reported by `CertifiedOptimal`. Only a search that
ran to completion reports `OPTIMAL`. A witness built from a stopped
search reports `FEASIBLE_UNPROVEN` or `BUDGET_EXHAUSTED`, and the
CLI states plainly that such a set is feasible but not proven
smallest. No probability is claimed anywhere: the uncertainty flag
is a review marker, not a calibrated chance, and an unreviewed path
never enters a witness at all.

## Counterfactual plans

`planner.Compare` builds the baseline plan, then the plan under each
perturbation in order, and reports how the memorize set and its cost
moved. The baseline is always the plan `PlanFor` returns for the
given inputs, so it does not depend on which perturbations are
listed. Three kinds of controlled change are supported:

- `remove-edge FROM -> TO`: prerequisite FROM stops supporting
  formula TO in every derivation path of TO. A path left empty by
  the removal is dropped; a formula left with no paths becomes a
  root that must be memorized.
- `add-prior` / `remove-prior`: a formula joins or leaves prior
  knowledge.
- `set-cost ID=N`: the memorize cost of one formula changes. Cost
  plans use an exact cost-aware branch-and-bound search (paths tried
  before memorizing, so with unit costs it returns the same set as
  the count search). Costs must be at least 1. The cost-aware search
  is exact with no internal step cap; past its node budget it stops
  with an error instead of reporting a set it has not proven
  cheapest. Its optima match exhaustive enumeration on the fixture
  cases in `TestStage3Formulaforge10Counterfactual`.

Every compared plan carries a witness that replays cleanly on its
own (possibly perturbed) graph; a plan whose witness fails to replay
is an error, not a comparison row. An invalid perturbation (an edge
that does not exist, an unknown id, a zero cost, adding prior
knowledge that is already prior) is an error too, never a silently
different plan.

Documented plan changes, reproduced by the tests and by
`graph --target --compare`:

- PHY 131, target `kinematic`, baseline `[vel-def]` (size 1, cost
  1). Removing the edge `vel-def -> kinematic` leaves the target
  with no derivation, so the plan becomes `[kinematic]` (size +0,
  cost +0; added `kinematic`, removed `vel-def`). Raising the cost
  of `vel-def` to 5 does the same: memorizing the target directly
  (cost 1) beats memorizing its prerequisite (cost 5).
- PHY 131, target `centripetal`, baseline `[centripetal]` (size 1,
  cost 1). Raising the cost of `centripetal` to 5 flips the plan to
  `[newton2 vel-def]` (size +1, cost +1): deriving it from its
  prerequisites beats memorizing it at the higher cost.
- AMS 261, target `stokes`, baseline `[stokes]` (size 1, cost 1).
  Raising the cost of `stokes` to 5 flips the plan to
  `[curl flux line-vector]` (size +2, cost +2).
- Fixture sheet, targets `t1, t2`, baseline `[c]` (size 1, cost 1).
  Removing the edge `c -> t1` gives `[c t1]` (size +1, cost +1):
  `t1` must be memorized directly while `t2` still shares `c`.
  Adding `c` to prior knowledge empties the plan. With memorizing
  a target priced at 10, raising the cost of `c` to 5 flips the
  plan to the shared alternative `[a b d]` (size +2, cost +2).

## CLI

`graph --target` prints the memorize set, the witness steps with
provenance and statuses, the uncertainty flag, and the proof status.
`--compare` takes comma-separated perturbations
(`remove-edge:FROM:TO`, `add-prior:ID`, `remove-prior:ID`,
`set-cost:ID:N`) and prints each plan change against the baseline.
With `--json`, the same data appears under `target_plan` and
`counterfactual` in the structured output.
