# Learning telemetry and longitudinal evaluation (FF-15)

The three quiz modes grade answers but keep no record of attempts,
so mastery, acquisition time, and delayed retention cannot be
studied from the program's own output. FF-15 adds that record
under a privacy-first contract. Part 1 is the contract, the local
store, and a transparent baseline, pinned by a hand fixture and an
independent oracle. Part 2 wires recording into the practice
command behind explicit opt-in, adds export, delete, and evaluate
commands, and defines the longitudinal evaluation over a recorded
history. Without the opt-in flag the shipped binary records
nothing and creates no telemetry file, exactly as before.

## Privacy contract

- Recording is off by default. The store creates no directory and
  no file before explicit opt-in, and a record attempt without
  opt-in is an error that writes nothing. Zero telemetry files
  before opt-in is a tested property, not a promise.
- Records stay local. The store is two files inside one
  directory: `attempts.jsonl` for the records and `session-id`
  for the persisted anonymous session id. By default the
  directory is `formulaforge/attempts` under the per-user config
  directory; `--attempts-dir` or the `FORMULAFORGE_ATTEMPTS_DIR`
  environment variable chooses another. Neither the flag nor the
  variable enables recording by itself. There is no remote
  service, no sync, and no network call anywhere in the new code.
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
- Delete is clear and scoped. `DeleteAll` removes the records
  file and the session id file, and the directory if it is then
  empty, returns how many records were removed, and works after
  opting out again so old records are never stranded.
  `DeleteSession` removes exactly one anonymous session's records
  and, when the persisted id names that session, the identifier
  itself. Nothing outside the store directory is read, written,
  or deleted. The export and delete round-trip removes 100% of
  user records under this scope, and that is tested.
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
performance claim is made from them.

## Recording, export, delete, evaluate (part 2)

Recording is an explicit per-run opt-in:

    formulaforge practice phy131 --record-attempts

Without `--record-attempts`, practice records nothing and creates
no directory and no file, and passing `--attempts-dir` without
the opt-in flag is an error rather than a quiet way to start
recording. With the flag, each graded question becomes one
record: derive and state questions record their formula, an order
question records the formula that had to be learned first,
latency is the measured answer time, and a state question carries
the learner's self-report. The anonymous session id is generated
once from random bits on the first opted-in run, persisted in the
store directory, and reused after that, so one learner's history
stays one history without carrying any identity. A persisted id
that is not a valid anonymous id is an error, never a silent
regeneration that would split a history in two.

Three commands work on the local record, and none of them records
anything or creates the store directory:

    formulaforge attempts export
    formulaforge attempts evaluate --min-history 5
    formulaforge attempts delete --yes

Export prints the deterministic JSON document (or writes it with
`--output`). Delete requires `--yes` and states its scope before
that; `--session` narrows it to one anonymous session. Evaluate
runs the longitudinal evaluation below on the current session, or
on the session named with `--session`.

## Longitudinal evaluation

`EvaluateLongitudinal` walks one session's recorded history in
timestamp order. After a warm-up of `--min-history` earlier
attempts (default 5, which train but are not scored), each
attempt is predicted from the tabulated correctness of strictly
earlier attempts at the same formula in the same session, then
scored. Attempts sharing a timestamp are all predicted from the
counts before them, so simultaneous attempts never train each
other, and later attempts never move an earlier prediction. Other
sessions never enter training or scoring. Every prediction is
kept in the result with its training counts, so the evaluation is
auditable attempt by attempt.

The same scored attempts are also scored under the fixed 0.5
prior, the no-information floor. That comparison is the honest
read on a history: a baseline that cannot beat the prior on it
has learned nothing from it yet. Nothing is tuned on the history
being scored; the smoothing and the prior are fixed by the
baseline definition. Zero scored predictions is a defined empty
result, not a score, and every probability carries the label
"model estimate, not measured cognition".

No real attempt history exists yet, because recording starts with
this change, so no learning-efficacy result is reported here. The
evaluation runs locally on the user's own recorded history once
one exists, and the baseline is the comparison floor for any
predictor that follows.
