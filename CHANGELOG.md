# Changelog

## Unreleased

## [1.5.0] - 2026-12-30
### Added
- Dimensional analysis for declared unit signatures. The `units` field used to be checked by a character regex, so prose such as "velocity is fast", unknown units such as "banana", and malformed forms such as "m//s" all passed the catalog audit as valid signatures, and nothing anywhere proved that N and kg m/s^2 are the same dimension. A new `internal/units` engine parses signatures with a real grammar (products, quotients, parentheses, integer, decimal, and fractional exponents, SI prefixes carrying exact rational scale, and the derived units with special names) into dimension vectors over the seven SI base dimensions plus plane angle, with multi-output signatures such as "m/s and m/s^2" and a decibel that parses only standing alone as the logarithmic ratio it is. Angle is explicit, so rad/s is not Hz, while torque in N m and energy in J share a dimension and group together. The new `formulaforge units <sheet|file.yaml>` command audits a whole sheet, prints each formula's canonical dimension, groups outputs by dimension with their declared spellings, supports `--json`, and fails naming any formula whose signature does not parse; `--expr` parses and compares expressions directly. The catalog audit now holds shipped sheets to the same parser, and an unparseable signature is a defect rather than a provenance gap. All 49 declared signatures in the catalog parse. Regression tests `TestDerivedUnitsReduceToBase`, `TestAngleKeepsTorqueEnergyCoincidenceOnly`, `TestPrefixesCarryExactScale`, `TestRejectsProseAndTypos`, `TestAlgebraLaws`, `TestCatalogSignaturesParseAndGroup`, `TestUnitsSignatureMustParseDimensionally`, and `TestUnitsCommand*` pin the reductions, the angle distinction, exact prefix scale, prose rejection, the dimension algebra laws, and the CLI behavior.

### Fixed
- Cycle errors now name the cycle in order everywhere. `TopoOrder`, `Levels`, `Waves`, and `Depth` used to fail with a bare "dependency cycle detected", leaving the sheet author to find the loop by hand, and `AssertAcyclic` printed the cycle as a Go slice with no direction stated. Every ordering failure now returns a `*graph.CycleError` reading "dependency cycle: a -> b -> c -> a (each formula is a prerequisite for the next)", the conceptual prerequisite cycle error in sheet loading uses the same arrow order with its direction stated, and both cycle walks are iterative so a very long chain cannot crash the process. Regression tests `TestCycleErrorNamesCycleEverywhere` and `TestConceptualCycleNamesOrder` pin the named cycle at every entry point; they failed before the fix, when `TopoOrder` named no formulas at all.
- Sheet loading now rejects duplicates and unnameable ids instead of silently coercing them. A derivation path listing a member twice (`derives_from: [a, a]`) loaded and was stored as written, so witnesses cited a prerequisite twice and a mistyped second member vanished without a trace; the same path stated twice, a conceptual prerequisite listed twice, and empty or repeated tags were likewise carried silently, and an id containing whitespace or a command line separator (`a,b`, `a:b`) loaded and then could never be named in `--prior`, `--target`, or an edit spec, or parsed as two ids. Each is now a load error naming the formula and the duplicate or separator, while ordinary punctuation such as a section numbered id (`3.2`) stays allowed. The incremental engine applies the identical validation to sheets and formulas assembled in code. Regression tests `TestLoadRejectsDuplicates` and `TestLoadRejectsUnnameableIDs` pin both sides; they failed before the fix, when every one of these sheets loaded cleanly.
- The algorithm contract described the pre-compilation closure. `docs/algorithm-contract.md` still specified `Closure` as repeated rescanning passes at `O(V * P)` after the compiled forward-chaining closure shipped, and still described sheets as embedded-only after bring-your-own-sheet landed. The contract now states the compiled closure cost, the own-sheet dispatch, the named cycle errors, the duplicate and id validation, and the incremental recompute contract.
- Sheet loading now refuses a file holding more than one YAML document instead of silently dropping the rest. `Load` decoded only the first document, so formulas written after a `---` separator vanished from stats, exports, search, and practice with no error anywhere, the same silent-loss failure strict field decoding already guards against for typos. A second document with content is now a parse error naming the problem; an empty trailing document, trailing comments, and the `...` end marker carry nothing and still load. Regression tests `TestLoadRejectsExtraYAMLDocument` and `TestLoadAcceptsDocumentEndMarker` in `internal/models/load_extra_document_test.go` pin both sides; the rejection test failed before the fix, when the two-document sheet loaded with only the first document's formula.
- HTML export now escapes formula math. The math was the one field written into the page unescaped, so a formula such as `\sum_{j<k}` reached the browser with a bare `<` that starts a tag and swallows the rest of the formula before KaTeX can render it, and a bare `&` in a matrix row could start an HTML entity. The math is now escaped like every other field, so KaTeX receives the original LaTeX as text and renders inequalities and matrix rows correctly. Regression test `TestHTMLExportEscapesMath` in `internal/render/export_math_escaping_test.go` pins the escaped output; it failed before the fix, when the page contained the raw `\sum_{j<k}`.
- Negative search budgets are refused instead of silently running unbounded. `MinMemorizeForBounded` now rejects a negative `MaxNodes` or `MaxDuration`, and the `graph` command refuses a negative `--search-nodes` or `--search-timeout` before doing any work, matching the existing refusals for a negative search `--top` and practice `--n`. Zero keeps its documented meaning of no cap. A new test in `internal/graph/budget_validation_test.go` pins both refusals and the zero-budget exact run; it failed before the fix, when a negative budget returned the completed exact search with no error.

### Added
- Incremental recompute engine and `recompute` command. Editing a sheet, learning a formula, or forgetting one used to mean rebuilding the graph and recomputing closure, levels, and witnesses for the whole sheet, with no record of what changed. `graph.Engine` (`internal/graph/incremental.go`) now keeps a sheet, a known set, and the derived state live across transactional edits: learn, forget, replace certified derivation paths, add a formula, and remove an unreferenced formula. Each edit is validated before it applies, including a cycle check that names the cycle the edit would close in order, and a rejected edit changes nothing. Only the edited formula and the formulas that transitively depend on it are re-evaluated, in topological order, and the report lists the evaluated set, the derivability flips, and the level changes, so the affected set is checkable instead of asserted. Forgetting falls back to any alternative path that still derives a formula, path edits preserve unreviewed paths and their rules so an edit can never silently certify a derivation under review, and the final state is identical to a full recompute: randomized parity tests compare derivability, levels, and witnesses against `Closure`, `Levels`, and `Witnesses` from scratch after every edit in hundreds of sequences. The `recompute` command exposes the same session on any sheet, built-in or the student's own file (`formulaforge recompute phy131 --known vel-def --edit learn:kinematic --edit forget:vel-def`), with `--json` for structured reports, and writes nothing back to the sheet file. Regression tests `TestEngineLearnForgetLocalityAndFallback`, `TestEngineCycleEditRejectedAtomically`, `TestEngineSetPathsPreservesUnreviewed`, `TestEngineAddRemove`, `TestEngineValidation`, `TestEngineRandomizedParity`, `TestRecomputeCommand`, `TestRecomputeJSON`, `TestRecomputeErrors`, and `TestRecomputeAddRemove` pin the locality, the atomic rejection, the unreviewed preservation, and the CLI behavior.
- Bring your own sheet. Every sheet command (`graph`, `build`, `study-order`, `export`, `practice`, and `search --sheet`) now accepts a path to the student's own YAML sheet file, not only the eight embedded sheets, so using FormulaForge on a new course no longer means forking the repository and rebuilding the binary to embed it. The rule is syntactic and documented: a bare name is an embedded sheet, an argument ending in `.yaml` or `.yml` or containing a path separator is a file. A sheet file gets the same validation contract as an embedded sheet (strict fields, one document, unique ids, known dependency ids), every error names the file, reads are capped at 32 MiB so a mistyped path to a huge file fails fast, and default outputs are named from the file's base name in the working directory (`my-course.yaml` builds `my-course.html`) with structured output carrying the base name rather than the full path. `examples/linear-algebra.yaml` is a copy-and-edit starting sheet with alternative derivation paths and conceptual prerequisites, exercised by the test suite so it cannot rot. The engine side is `models.LoadSheet`, `models.LoadSheetFile`, `models.IsSheetPath`, and `models.SheetLabel`; regression tests `TestLoadSheetFromFile`, `TestLoadSheetFileErrorsNameTheFile`, `TestLoadSheetFileSizeCap`, `TestSheetLabel`, `TestOwnSheetFileAcrossCommands`, `TestOwnSheetDefaultOutputNames`, and `TestExampleSheetLoadsAndPlans` pin the dispatch, the error naming, and the CLI behavior, and failed before the change, when a valid sheet file was refused with "no sheet named" by every command.
- Prior knowledge is now a first-class study input to the `graph` command. `--prior` used to exist only inside cost-aware planning: passing it alone failed with "cost-aware planning needs --target", and passing it with `--target` still produced a headline memorize set that re-taught formulas the student already knew, even when the target was already derivable from that knowledge. Now `--prior` on its own reports what the known formulas already derive, what is still out of reach, the best next formulas to learn ranked by exact marginal gain under derivation semantics (learning one member of an AND path unlocks nothing until its partners are known, while completing any one alternative path unlocks its target, so the ranking never confuses structural leverage with actual derivability), and the exact memorize set for the rest of the sheet. With `--target`, the exact and bounded searches, the derivation witness, and the counterfactual baseline all start from the prior knowledge, so the memorize set contains only what is not already known or derivable. The same view is in `--json` under `prior_knowledge`, and the target plan records its `prior` ids. Unknown prior ids are an error, never silently ignored. The engine side is `Graph.PriorView` in `internal/graph/prior.go`; regression tests `TestPriorViewDerivableAndNext`, `TestPriorViewLimitAndValidation`, and `TestGraphPriorKnowledge` pin the AND/OR gain ranking and the CLI behavior, and failed before the change, when the target plan told a student who knew `vel-def` and `kinematic` to memorize `vel-def` to reach `projectile`.
- Relevance-measured search (FF-11). Search ranking is now chosen by measurement on a frozen, manually adjudicated query set (`data/search_queries.tsv`, 48 intentions split into 24 development and 24 held-out queries across exact-name, synonym, symbol, phrase, concept, and topic-ambiguous categories) instead of by guesswork. Six candidates were compared under a selection rule fixed before results were read: the exact token baseline, normalized symbols, stemming with curated synonyms, phrase matching, BM25-style field weighting, and graph-context reranking as a separate explainable signal. BM25 cleared the rule on held-out queries (nDCG@10 0.7140 against the baseline 0.6647, MRR 0.7931 against 0.7629, Recall@10 0.7583 against 0.7333, largest category loss 0.0175 on symbol queries) and is the new default; every candidate stays available through `search --method`, and `search --explain` shows the matched terms behind each hit, including the counted graph-context bonus. Results are stable across ordering permutations, scoring reads no formula ids, and the full tables, failure examples, and limitations are documented in `docs/research/ff11-search-relevance.md`. Regression tests `TestStage3Formulaforge11*` added in search and the CLI, pinning the frozen set hash and the measured metrics.
- Objective-specific study policies (FF-09). Leverage, closure, and optimum cardinality answer different questions, so a new planner layer (`internal/planner/objectives.go`) exposes them as separately named policies instead of one unexplained ranking: `fewest-additional-memorized`, `minimum-stated-learning-time`, `maximum-derivable-targets-at-budget`, `maximum-weighted-importance-at-budget`, and `maximum-robust-coverage-uncertain-links-excluded`, where an uncertain link is a derivation path whose rule is unreviewed or states assumptions. Every result keeps its objective name and explanation visible, with the chosen set, covered and uncovered targets, the objective value in its own unit, total stated learning time, and assumptions. The five policies are exact and run on the existing exact solvers; a greedy marginal-gain budgeted variant is included for comparison and is always labelled HEURISTIC, never EXACT, with an AND-complementarity fixture showing it covering 1 target where the exact budgeted objective covers 3. Unit stated times return exactly the fewest-memorized set, and a full budget covers every target. The `graph` command gains an opt-in `--objectives` flag (with `--target` and `--budget`), with the full comparison in `--json`; nothing activates by default. Design and consistency checks are documented in `docs/research/ff09-objective-policies.md`. Regression tests `TestStage3Formulaforge09*` added in planner and the CLI, including adversarial fixtures where the objectives disagree and an exhaustive oracle over 120 small graphs.
- Cost-aware memorization and target selection (FF-08). A documented planning layer (`internal/planner/costaware.go`) builds on the exact weighted solver with two separately named objectives: `min-cost-full-coverage` minimizes the sum of per-formula acquisition costs subject to every target being derivable from prior knowledge plus the chosen set, and `partial-coverage-max-weight` maximizes covered target weight within an explicit budget, with target weights existing only in the second objective. Costs are documented planning numbers with a recorded source (user-supplied or empirical) and note, taken as given and never presented as true learning difficulty; zero costs are allowed, negative and nonfinite costs are rejected, and missing costs either default to unit cost with the defaulted formulas reported or fail under a strict policy. Unit costs return exactly the smallest-set result. Every plan reports its objective and definition, chosen nodes, total objective, covered and uncovered targets, a model dependency witness, its assumptions, and a sensitivity report that re-solves the exact problem with each candidate cost halved and doubled, so it is clear which single cost changes would move the chosen set. Sheets can carry optional validated `acquisition_cost`, `acquisition_cost_source`, and `acquisition_cost_note` inputs, and the `graph` command gains opt-in flags (`--cost-aware`, `--acquisition-costs`, `--cost-source`, `--cost-note`, `--strict-costs`, `--prior`, `--target-weights`, `--budget`) with the full plan in `--json`. Nothing activates by default. Regression tests `TestStage3Formulaforge08*` added in planner, models, and the CLI, including an independent exhaustive oracle over 200 tiny graphs with prior knowledge and zero costs.
- Weighted prerequisite acquisition (FO5). A new opt-in solver (`Graph.WeightedAcquisition` in `internal/graph/weighted.go`) plans acquisition around user-supplied nonnegative costs and target priorities instead of formula counts: unspecified costs and priorities default to 1, zero costs are allowed, and negative, NaN, or infinite values are rejected. With no budget every target is mandatory and total cost is minimized; with a budget, covered target priority is maximized first and total cost minimized second. The exact branch-and-bound search runs over the targets' dependency cone, unit-cost mode returns exactly the set the existing exact solver returns, and a node-budget stop reports a feasible incumbent as unproven rather than optimal. Every result carries the memorize set, total cost, covered and uncovered targets, covered priority, the optimality status, and a model dependency witness that replays cleanly; the witness shows coverage inside the sheet's curated dependency model and is labelled as such, distinct from a mathematical proof of derivability. Costs stay the user's own planning numbers and are never presented as measured learning difficulty. Nothing activates by default. Regression test `TestStage3Formulaforge5` added, including independent brute-force validation on 300 small weighted cases with zero costs and budgeted priorities.
- Opt-in attempt recording and longitudinal evaluation (FF-15 part 2, closing FF-15). `practice --record-attempts` is the explicit opt-in: without it, practice records nothing and creates no directory and no file, and `--attempts-dir` on its own is an error. With it, each graded question is stored locally with its formula (for order questions, the formula that had to be learned first), measured answer latency, and self-report for state questions, under a stable anonymous session id generated once from random bits and persisted in the store directory. The default store is `formulaforge/attempts` under the per-user config directory, overridable with `--attempts-dir` or `FORMULAFORGE_ATTEMPTS_DIR`, and the documented delete scope now covers both store files, records and session id. New `attempts export`, `attempts evaluate`, and `attempts delete` commands read or delete the local record without ever recording or creating the directory; delete requires `--yes` and removes 100% of user records under the documented scope. The longitudinal evaluation walks one session's history in timestamp order, predicting each attempt after a warm-up from strictly earlier same-session attempts only (simultaneous attempts never train each other, no cross-student pooling), and scores the baseline against the fixed 0.5 prior on the same attempts, with every probability labelled a model estimate and not measured cognition. No real attempt history exists yet because recording starts with this change, so no learning-efficacy claim is made; the evaluation runs locally on the user's own history once one exists. Regression tests `TestStage3Formulaforge15Part2*` added in attempts, planner, and the CLI.
- Privacy-first learning telemetry contract and transparent baseline (FF-15 part 1). A new `internal/attempts` package defines the versioned per-attempt record (formula id, timestamp, item type, correctness, optional latency, self-report status, stable anonymous session id, and no identity or free-text field) and a local-only store that records nothing and creates no files before explicit opt-in, with no remote service and no sync. Export is deterministic (same records, same bytes, regardless of recording order), `DeleteAll` and `DeleteSession` remove records under the documented store scope and work after opting out again, and legacy schema version 0 records migrate on load to "not measured" latency and self-report values. A transparent baseline in `internal/planner/learner.go` estimates mastery as tabulated correctness with Laplace smoothing, always labelled a model estimate and not measured cognition, training only on attempts strictly before a cutoff and predicting future held-out attempts, with no pooling across sessions so one learner's record cannot leak into another's estimate. A hand fixture with known answers and an independent oracle pin the arithmetic in tests, and the contract is documented in `docs/research/evaluation.md`. Part 1 alone records nothing in the CLI; opt-in recording and the longitudinal evaluation follow in part 2. Regression tests `TestStage3Formulaforge15Part1*` added in attempts and planner.

### Fixed
- Practice sessions now treat ended input honestly. When stdin closes mid-quiz (a closed terminal or a short pipe), the session stops and the unanswered questions are neither graded nor recorded, instead of every remaining order question silently counting as choice 2 and state questions counting as self-reported misses. With `--record-attempts`, only questions actually answered enter the local attempt record, so the longitudinal evaluation only ever sees real answers. A typo at the order prompt (anything other than 1 or 2) or the state prompt (anything other than y, yes, n, or no) asks again instead of being graded as the other choice. Regression tests `TestPracticeInputEndedGradesNothingUnanswered` and `TestPracticeInvalidChoiceReprompts` added in the CLI.

## [1.4.0] - 2026-12-11
### Added
- Edge-case hardening and fuzz regression (FF-13). Negative quiz sizes are now validation errors instead of panics: the three question generators return an error for a negative size, and `practice --n` and `search --top` reject negative flags before running. Sheet loading uses strict YAML decoding, so an unknown field (for example a typo like `derives_form`) is rejected instead of silently dropped; malformed YAML and unknown formula links were already rejected and stay rejected. A nil sheet builds as a defined empty graph instead of panicking, and empty sheets and empty target sets have defined empty answers everywhere. Witness validation now checks entries in sorted id order, so the same bad witness always reports the same error instead of whichever entry Go's map iteration visits first. The `--compare` spec parser rejects empty ids. Regression tests `TestStage3Formulaforge13` added in practice, models, graph, and the CLI, plus `FuzzLoad`, `FuzzGenQuestions`, `FuzzCheckDerive`, `FuzzMinMemorize`, and `FuzzParsePerturbationSpecs` with seed corpora; the bounded search in the fuzz harness carries a node cap so no input can hang it.
- Search ordering heuristics, admissible lower bounds, and greedy upper bounds for the target solver (FF-07 part 1). The bounded search takes three opt-in ordering heuristics (topological baseline, shared-subgoal gain, constraint scarcity), an admissible packing lower bound for pruning, and a greedy feasible seed for the incumbent, all behind SearchBudget options; a zero budget runs exactly the long-standing search, so the pinned budget behavior is unchanged. A new optimizer benchmark harness (internal/graph/opt_bench_test.go) compares all twelve combinations against exhaustive enumeration on seventeen held-out graph families with order and permutation sensitivity: every combination returns the same optimum, every relabeling finds the same optimum under every ordering, and the packing bound never exceeds the exhaustive optimum from the same state. The heuristics cut expanded nodes two to four times on the benchmark graphs while costing two to three times the wall time at these sizes, so the defaults stay as they are. Design, admissibility argument, and results are documented in docs/research/ff07-part1-optimizer.md. Regression tests TestStage3Formulaforge07Part1 and BenchmarkStage3Formulaforge07* added.
- Explainable derivation witnesses, uncertainty, and counterfactual plans (FF-10). A target plan now carries a deterministic derivation witness (`Graph.DerivationWitness` in `internal/graph/witness.go`): the ordered rule firings that derive every target, each with its whole derivation path, the licensing rule's statement, reference, and assumptions, and one distinct status per formula (known, memorized, derived, or assumed, where assumed means the licensing rule states assumptions). An independent replayer (`Graph.ReplayWitness`) verifies every step against the graph and the sheet without trusting the witness: it rejects steps that are not whole certified derivation paths, steps with wrong provenance or status, steps out of topological order, missing steps, and steps citing conceptual prerequisites as derivations. A graph uncertainty flag marks plans whose target derivation cone touches an unreviewed edge; no probability is ever claimed. A witness proves coverage only, never optimality: optimality is reported only from the search that produced the set, and a stopped search still reports feasible but not proven smallest. Plan comparison (`internal/planner/counterfactual.go`) reports how the memorize set and cost move under controlled edge removals, prior-knowledge changes, and cost changes, using an exact cost-aware search checked against exhaustive enumeration; every compared plan carries a witness that replays cleanly. The `graph --target` command prints the witness and accepts `--compare` perturbations, with the same data in `--json` structured output, and the behavior is documented in `docs/research/ff10-derivation-witnesses.md` with plan changes reproduced on the shipped sheets. Regression tests `TestStage3Formulaforge10` and `TestStage3Formulaforge10Counterfactual` added.
- Budgeted target solver with truth-preserving status and witnesses (FF-06). The bounded search result now carries a proof-status enum (`OPTIMAL`, `FEASIBLE_UNPROVEN`, `BUDGET_EXHAUSTED`): a canceled search with a feasible incumbent reports `FEASIBLE_UNPROVEN`, and a stopped search never reports `OPTIMAL`. Every result also carries a validated feasibility witness (`Graph.FeasibilityWitness`, checked by `Graph.CheckFeasibilityWitness`): the derivation step for every formula the set derives, whose replay derives every target. The witness proves coverage only, never optimality; exactness is claimed only when the complete search proves it. Nodes expanded, nodes pruned by the incumbent bound or the memo, and elapsed time are tracked separately. The `graph --target` command reports the proof status, the counters, and the witness replay result, and states plainly that a stopped search is feasible but not proven smallest. Regression test `TestStage3Formulaforge06` added.- Consistent AND/OR semantics in every question and export (FF-03).
  One shared, read-only derivation explanation
  (`Sheet.DerivationExplanation`) now carries a formula's certified
  alternative conjunctive paths, its unreviewed paths, and its
  concept links kept separate, and every question generator,
  renderer, and exporter reads it. The derive quiz grades an
  answer against every certified path, so any one complete path
  scores a perfect 1.0 while a partial path or the union of the
  alternatives does not; an answer matching only an unreviewed
  path scores 0. Order questions are asked only about mandatory
  pairs (`Graph.Required`, `Graph.MustPrecede`): a formula that
  only appears in one alternative path is never presented as
  something that must be learned first. HTML, LaTeX, PDF, and
  Anki render grouped alternatives with an explicit OR and AND
  within each path, never as one mandatory list, with concept
  links shown separately as ideas worth learning first. The
  dashboard payload carries the grouped paths, the unreviewed
  paths, and a root flag alongside the flat union used for graph
  edges, and its detail panel renders the groups. A formula whose
  only paths are alternatives is never described as a foundation
  formula. The showcase file was regenerated for the new payload
  fields; the built dashboard HTML regeneration is queued for the
  owner dashboard step. Regression tests
  `TestStage3Formulaforge03*` added in models, graph, practice,
  render, Anki, and dashboard, plus one updated expectation in
  the FF-02 render test for the explicit AND join.- Performance observability and experiment runner (FF-14). A Go-only
  benchmark harness (`internal/research` plus the
  `formulaforge-research` command) measures closure, coverage curve,
  and exact target search on six predeclared graph families with
  seeded generation and fixed target, prior, and known
  distributions: sparse chains, dense AND, multiple alternative OR
  paths, high shared intermediates, disconnected components, and
  adversarial broad target sets. Each cell runs 5 cold and 5 warm
  repetitions and records wall time, bytes and allocations per
  operation, expansions, sampled peak memory, timeout fraction, and
  correctness status, annotated with machine, Go version, and
  commit, in a canonical JSON/CSV schema with a plot-ready
  long-form CSV. Correctness is checked independently: closures
  against a rescan fixpoint, curves against an independent greedy
  replay, solver optima against exhaustive enumeration. The baseline
  profile is retained in `docs/research/` (36 cells, all verified
  or verified-optimal, timeout fraction 0.00, 0 missing timestamps
  or seeds) and documented in `docs/research/benchmarks.md`. The
  engine itself is unchanged apart from counting instrumentation
  (`Graph.ClosureCounted`, `Graph.CoverageCurveCounted`); no speed
  improvement is claimed. Regression tests
  `TestStage3Formulaforge14` and
  `TestStage3Formulaforge14Instrumentation` added, plus
  `BenchmarkStage3Formulaforge14*` benchmarks.
- Dominance pruning, compact memo states, and component
  decomposition in the exact optimizer (FF-07 part 2). The
  branch-and-bound search now drops a state only when a fully
  explored state covers no more residual need, knows at least as
  much, and memorized no more, so the returned set is unchanged;
  the memo stores states either as string keys or as hash buckets
  over the residual and known bitsets, with entries compared by
  full bitsets, so both representations prune identically; and
  independent dependency components are solved as shared-state
  sub-searches with their own incumbents. Each technique alone and
  in combination returns the same optimum as the baseline on 360
  generated cases across five graph families, checked against
  exhaustive enumeration with zero tolerance, with the same optimum
  under relabeled ids. An independent exact solver, implemented
  separately for offline cross-checks only, agrees with the
  optimizer and exhaustive enumeration on 80 generated cases and
  6 hand-built fixtures. Held-out benchmarks (n = 16 to 28) show
  no node regression in any configuration (worst case x1.00) and
  only bounded bookkeeping cost; dominance prunes rarely and
  decomposition fires on many small components at this scale, so
  no speedup is claimed. The result carries two new counters,
  `NodesPrunedDominance` and `ComponentsSolved`. Regression test
  `TestStage3Formulaforge07Part2` added, plus
  `BenchmarkStage3Formulaforge07Part2Solver`.
- Reproducible CLI, exports, dependency and release integrity
  (FF-12). The recorded release now has one source of truth
  (`internal/version`, version 1.3.0, no bump): the CLI reads it,
  and a test fails if it ever disagrees with the newest release
  heading in this changelog. A smoke test builds the real binary
  and exercises `--version`, sheet listing, the Anki TSV export
  under its default name, and the failure modes that must exit
  nonzero. The LaTeX export is now compiled by a real TeX engine
  in tests (`TestLatexTypesets`, with a negative control proving
  a stripped escape fails the build), and the escaper also
  handles raw backslashes, with Go-native fuzz seeds covering it.
  The demo GIF no longer depends on host fonts: it draws with
  the Go fonts embedded in the binary, fails loudly if they ever
  fail to parse, and rebuilds byte-identical (covered by a
  determinism test); its closing caption now says the
  memorize set is the exact smallest set. The Anki export
  contract is pinned in tests as plain tab-separated
  Front/Back/Topic rows for File > Import. The Go toolchain is
  1.24.6, which clears the two standard library vulnerabilities
  govulncheck previously reported as affecting this code, and CI
  now runs vet, race tests, a govulncheck scan, the TeX typeset
  test on a pinned runner, and a rebuild-and-compare step for
  the main artifacts. The FO7 dependency pins move with it in
  the same change, as the contract requires: freetype and
  x/image are direct dependencies now (the embedded GIF fonts),
  and the contract doc records the new pins. The PDF export stays intentionally
  non-reproducible byte for byte (it stamps the build time);
  see docs/reproducibility.md.
### Changed
- Compiled closure computation (FF-05). Derivation paths are now
  compiled once into reverse incidence lists
  (`internal/graph/compiled.go`): each path tracks its remaining
  unmet prerequisites, and when a formula becomes known only the
  paths waiting on it are updated, firing a consequent the moment
  one of its paths reaches zero. `Graph.Closure` and the branch
  search's memoized bitset closures run this forward chaining
  instead of rescanning every node and path until a fixpoint. Every
  answer is unchanged: closures match the independent FF-04
  reference closure on all eight shipped sheets and on generated
  graphs, and coverage curves, solver optima, witness validation,
  and sheet stats are pinned to their previous values. Measured on
  fixed instances (medians of three runs): closure 1.7x to 3.4x
  faster across the shipped sheets and generated dense graphs,
  coverage curve 2.2x to 2.6x faster, exact solver 2.3x to 2.6x
  faster, bounded search 3.9x faster, with allocations at parity.
  Regression test `TestStage3Formulaforge05` added, including
  benchmarks on the same fixed instances.

## [1.3.0] - 2026-11-20
### Added
- Typed relationships for formula sheets (FF-02). Formulas can now
  list `conceptual_prerequisites`: ideas worth learning first that
  stay navigable but never grant derivability in closure, target
  search, or the coverage curve. Each derivation path can carry a
  derivation rule with a statement, a reference, and assumptions; a
  path marked `unreviewed` stays out of closure and optimization,
  and render and Anki output label it as under review instead of
  presenting it as proven. Load rejects missing references,
  conceptual cycles, invalid rule statuses, and rules with no
  matching path. The migration report
  (`internal/graph.MigrationReportFor`, documented in
  `docs/migration-ff02.md`) enumerates every changed root, edge, and
  coverage-curve point; across the eight shipped sheets it lists
  zero changes, since no shipped formula uses the new fields. The
  dashboard node payload carries the new fields, and
  `scripts/showcase-data.json` is regenerated from the engine.
  Regression tests `TestStage3Formulaforge02` and
  `TestStage3Formulaforge02DashboardPayload` added.
- Permutation and differential-test harness for the exact target
  solver (FF-04). A new independent reference closure module
  (`internal/graph/reference_closure.go`) reimplements the derivation
  closure as reverse-incidence forward chaining and computes exact
  optima by exhaustive subset enumeration through that closure only,
  sharing no code with the production closure or solver. The new
  property tests (`internal/graph/graph_property_test.go`,
  `TestStage3Formulaforge04*`) check seeded metamorphic relabeling,
  input shuffles, varied AND/OR density, disconnected components,
  prior knowledge, ties, and negative and unknown IDs, and verify
  every solver result against the independent oracle. Corrupted
  solvers (union semantics, superset, dropped memorization, empty
  set) are all rejected by the verifier. The differential check also
  surfaced one genuine deviation: `Graph.Closure` echoed unknown ids
  from its input map in its output, against its documented contract
  that unknown ids are ignored; it now returns graph nodes only.
  Existing tests in `minmemorize_ordering_test.go` are unmodified.
- Bounded exact target search (FO4). `Graph.MinMemorizeForBounded`
  adds context cancellation and node and time budgets to the exact
  branch-and-bound search, with memoized closure bitsets and
  deterministic topological queue ordering for residual selection.
  On budget exhaustion it returns the best feasible incumbent with
  a lower and upper bound and a proof status, and never reports a
  stopped search as exact; with a generous budget it matches the
  unbounded solver and the exhaustive oracle. The `graph --target`
  command gains `--search-nodes` and `--search-timeout` flags that
  print the status, bounds, gap, and nodes visited. Benchmarks on
  seeded relabeled DAGs (n = 12, 20, 28 across five families): at a
  500-node budget all 15 cases finish exact with gap 0 in 3 to 18
  nodes; at a 5-node budget 6 of 15 exhaust with honest gaps of 1
  to 3. Regression test `TestStage3Formulaforge4` added.
- Benchmark harness for solver semantics against independent oracles
  (FO6). Seeded relabeled DAGs across five families (sparse,
  AND-heavy, OR-heavy, bottleneck-heavy, dense mixed) with shared
  internal bottlenecks, AND fan-in, and OR alternatives benchmark the
  exact solvers and the greedy coverage curve against exhaustive
  oracles written from subset enumeration. On 120 seeded small graphs
  (480 exact cases) the exact solver matches the exhaustive optimum
  to 0 tolerance. Greedy gaps are reported in full: 22 of 451
  (graph, budget) points are nonzero, worst gap 9 formulas (seed 18,
  bottleneck family, budget 2: greedy covers 2, optimum 11), and the
  greedy curve is identifier-order sensitive (fractions differ under
  relabeling on 6 of 120 graphs, max difference 0.636). The large
  graph probe (n=20, 24, 26, 28) runs the exact solver in under
  3 ms per case with 0 timeouts. No approximation guarantee is
  claimed for the greedy curve. Regression test
  `TestStage3Formulaforge6` added.
- Derivation witnesses for dependency closure (FO3). `Graph.Witnesses`
  returns one satisfied prerequisite set per derived formula, so each
  result in a closure carries the derivation that justified it instead
  of only the reachable set. The separate `Graph.CheckWitnesses`
  checker validates a witness DAG: it rejects a witness that is not
  exactly one whole derivation path (so a missing AND prerequisite or
  an extra member fails), rejects a witness for an already known or
  underivable formula, rejects a missing witness for any derived
  formula, and rejects a cyclic witness DAG. Regression test
  `TestStage3Formulaforge3` added.
- Catalog audit contract and oracle (FF-01 part 1). Formulas gain
  optional provenance fields (source, conditions, notation, units),
  documented in `docs/catalog-audit-contract.md`, and a new
  `internal/validate` package checks them together with structural
  LaTeX validity: balanced braces, paired environments, no doubled
  backslashes before commands, and a fixed command vocabulary. The
  audit pins the catalog as found in `internal/validate/baseline.json`
  (265 formulas, 284 edges): all 32 cse113 formulas carry the
  doubled-backslash defect, and every formula lacks provenance.
  An independent oracle (`internal/validate/testdata/oracle.yaml`)
  recomputes known answers for representative quantitative formulas
  from first principles against cited sources. Baseline drift fails
  the test suite until deliberately re-pinned. Content fixes and
  provenance population follow in part 2.
- Catalog audit content fix (FF-01 part 2). The cse113 sheet's
  doubled-backslash escaping is corrected, so all 32 of its formulas
  parse with single backslashes and pass LaTeX validation. Every one
  of the 265 formulas now carries hand-written provenance under the
  audit contract: a resolvable source with a section for each entry
  (OpenStax Calculus and University Physics for the calculus and
  physics sheets, Epp for cse113, Rosen for cse213, Lay for linear
  algebra, OpenStax Introductory Statistics for the statistics
  sheet), and stated conditions on the quantitative sheets,
  including the projectile entry's equal-heights and
  no-air-resistance assumptions behind its 45-degree optimum. The
  audit baseline is re-pinned at the clean end state (265 formulas,
  284 edges, zero defects, no provenance gaps), and new part-2 tests
  fail the suite if any defect or gap returns.
- Canonical showcase chart export (FF-00). `formulaforge export-showcase`
  regenerates scripts/showcase-data.json from the graph engine with
  deterministic ordering, a generator version, the source sheet hash, and
  the curve hash recorded in a provenance block. A drift check
  (`CheckShowcase`, covered by `TestStage3Formulaforge00`) fails on a
  stale file, so hand-maintained chart numbers cannot drift from the
  engine again. The demo GIF script reads the same file for design and
  sheet nodes and is unaffected.
- Published algorithm and schema contract (FO7). `docs/algorithm-contract.md`
  documents the sheet schema and its stable validation errors, the
  derivation semantics, and every graph algorithm with its input
  assumptions, worst-case complexity, invariants and tie-breaking
  rules, including the precise limits: union ancestors are not
  derivability, the exact memorize search has no internal step cap,
  greedy budget coverage is a heuristic (with a worked counterexample
  where greedy reaches 6 of 11 formulas at budget 2 against an exact
  optimum of 7), a cycle through a non-chosen alternative path is
  rejected by the ordering algorithms even though closure still
  derives the sheet, and topological order is readiness order rather
  than the lexicographically smallest order. The CLI examples in the
  contract are executable fixtures, and `go.mod` is tidied so direct
  dependencies are no longer marked indirect (no version changes;
  `go mod verify` passes). Covered by `TestStage3Formulaforge7`.
### Docs
- Centered the README header: uniform dark badge labels and three action buttons in the dashboard palette (Open Dashboard, Explore Method, Run Locally) with a black label side so they stand out on the page.

### Removed
- CSE 214 (Data Structures) formula sheet (29 formulas). The graph now
  totals 265 formulas and 284 derivation edges across the eight
  remaining sheets.
### Fixed
- PHY 131 showcase curve (FF-00). The committed curve overstated early
  coverage against the canonical graph closure: K=1 claimed 36 of 51
  formulas derivable where the engine gives 20, with smaller overstatements
  through K=6 and exact values from K=7 on. The curve is now generated
  from `CoverageCurve` by the new exporter, and the minimum-memorize set
  is listed in the engine canonical order (same 9 formulas, sorted).
  docs/dashboard.html still embeds the previous curve: it was audited by
  extraction in `TestStage3Formulaforge00HTMLAudit` and needs a dashboard
  regeneration to pick up the corrected numbers.
- Empty-sheet and invalid-query behavior (FO2). `models.Load` now rejects
  sheets with no formulas instead of silently producing an empty sheet.
  `CoverageCurve` no longer divides by the node count: a zero-node graph
  returns a single finite point (0, 1.0), so JSON export can never contain
  NaN from this path. `MinMemorizeFor` rejects unknown prior ids, and the
  derivation semantics are now an explicit documented contract (only ids
  mapped to true count as known in `Closure`). Regression test
  `TestStage3Formulaforge2` added.

## [1.2.0]
### Fixed
- Branch-and-bound for target memorize sets now picks residuals in topological
  order (prerequisites before dependents) instead of lexicographically. The old
  order could re-pick a target instead of its newly added prerequisites,
  missing the optimum when a shared intermediate (e.g. z for targets a,b,c)
  covers multiple targets. The counterexample now returns cardinality 1.


## [0.1.1] - 2026-10-15
### Fixed
- Minimum-memorize set now uses conjunctive derivation semantics. The old
  code treated coverage as pure graph reachability, so memorizing one
  prerequisite counted a formula as covered even when deriving it needs
  several. A formula is now known only when it is memorized, already known,
  or every prerequisite of one of its derivation paths is known.
### Added
- Alternative derivation paths: formulas can declare `alt_derives_from`,
  additional prerequisite sets that each suffice on their own.
- `graph --target`: exact smallest memorize set covering a list of target
  formulas (exam topics), solved with branch and bound.
- Prior knowledge: `MinMemorizeSet` accepts already-known formulas and
  leaves them out of the set.
### Changed
- `MinMemorizeSet` is now exact (the unknown roots) instead of greedy set
  cover. Reported set sizes are unchanged on the nine shipped sheets.
- The dashboard coverage curve now measures marginal gain under conjunctive
  closure; it remains a greedy heuristic.
