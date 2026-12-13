# Learning telemetry and longitudinal evaluation (FF-15 part 1)

The three quiz modes grade answers but keep no record of attempts,
so mastery, acquisition time, and delayed retention cannot be
studied from the program's own output. FF-15 adds that record
under a privacy-first contract. Part 1 is the contract, the local
store, and a transparent baseline, pinned by a hand fixture and an
independent oracle. Part 2 wires recording into the practice
command behind explicit opt-in and runs the longitudinal
evaluation on real attempt histories. Nothing in the CLI records
attempts yet, so the shipped binary behaves exactly as before.

## Privacy contract

- Recording is off by default. The store creates no directory and
  no file before explicit opt-in, and a record attempt without
  opt-in is an error that writes nothing. Zero telemetry files
  before opt-in is a tested property, not a promise.
- Records stay local. The store is one file,
  `attempts.jsonl`, inside one directory the caller chooses.
  There is no remote service, no sync, and no network call
  anywhere in the new code.
- The schema carries no identity. A record is a formula id, a
  timestamp, an item type (derive, order, state), correctness,
  optional latency, a self-report status (none, known, unknown),
  and a stable anonymous session id. There is no name, account,
  or free-text field, unknown fields are rejected on load, and a
  session id that looks like an email address or a name is
  rejected on write.
- Export is deterministic: the same records produce the same
  bytes regardless of recording order, in timestamp order with a
  total tie-breaking order, so exports can be diffed and hashed.
- Delete is clear and scoped. `DeleteAll` removes the store file
  and the directory if it is then empty, returns how many records
  were removed, and works after opting out again so old records
  are never stranded. `DeleteSession` removes exactly one
  anonymous session's records. Nothing outside the store
  directory is read, written, or deleted. The export and delete
  round-trip removes 100% of user records under this scope, and
  that is tested.
- Legacy schema version 0 records (no latency, no self-report)
  migrate on load to "not measured" values: latency stays absent
  and self-report becomes none. No value is invented during
  migration. A record from a newer schema than this build reads
  is an error, not a guess.

## Transparent baseline

The baseline is tabulated correctness per session and formula
with Laplace smoothing:

    probability = (correct + 1) / (attempts + 2)

With no past attempts the estimate is the 0.5 prior. This is
chosen deliberately before any Bayesian or FSRS-style predictor:
anyone can recompute it by hand, which makes it a floor that a
later model has to beat honestly rather than a number to admire.

Every probability carries the label "model estimate, not measured
cognition" in the result type itself, so it cannot travel without
its qualification.

Two leakage rules are structural, not conventions:

- Train only on the past. An estimate at a cutoff uses only
  attempts strictly before the cutoff. An attempt exactly at the
  cutoff is held out, not training data.
- No cross-student leakage. Estimates and evaluations are per
  anonymous session. Another session's attempts never enter the
  training set or the held-out set, and adding them changes no
  number. That invariance is tested directly.

`EvaluateHeldOut` applies both rules: train before the cutoff,
predict the same session's attempts at or after it, and report
Brier score, log loss, and accuracy over the held-out attempts.
The held-out attempts never enter training, so the same split can
be reused to compare a future predictor against this baseline
without tuning on the test set. Zero held-out attempts is a
defined empty result with zero predictions, not a score.

## Fixture and oracle

The baseline is pinned by a hand-built fixture in
`internal/planner/stage3_ff15_part1_test.go`, recomputed by an
independent oracle loop in the same test. One session, cutoff
after the past attempts:

| formula | past attempts | estimate |
| --- | --- | --- |
| chain_rule | correct, correct, wrong, correct | (3+1)/(4+2) = 0.667 |
| integral_def | wrong, wrong | (0+1)/(2+2) = 0.250 |
| product_rule | none | prior 0.500 |

Held out after the cutoff: chain_rule correct, integral_def
wrong, product_rule wrong. Predictions 0.667, 0.250, 0.500
against outcomes 1, 0, 0 give Brier 0.141, log loss 0.462, and
accuracy 0.667. A second session with opposite outcomes is mixed
into the fixture and moves none of these numbers.

These fixture numbers check the arithmetic only. They say nothing
about how well the baseline predicts real retention, and no
performance claim is made from them. The forward path is part 2:
opt-in recording in the practice command, export and delete
commands, and the longitudinal evaluation on real histories with
the split discipline above, where the baseline is the comparison
floor for any predictor that follows.
