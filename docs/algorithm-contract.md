# Algorithm and schema contract

This document is the public contract for the FormulaForge dependency
graph engine (`internal/graph`, built on the sheet schema in
`internal/models`). It states what each algorithm assumes, what it
guarantees, how it breaks ties, what it costs, and where its limits
are. The behaviors stated here are pinned by executable fixtures in
`TestStage3Formulaforge7` (`internal/graph/stage3_fo7_test.go`): if a
behavior described below changes, that test is expected to fail until
the contract is updated with it.

Notation: `V` is the number of formulas on a sheet, `E` is the number
of union prerequisite edges (see below), and `P` is the total number
of members across all derivation paths of all formulas.

## Sheet schema contract

A sheet is a YAML document:

| Field | Type | Meaning |
| --- | --- | --- |
| `course` | string | Course code, for example `PSY 103`. |
| `title` | string | Sheet title. |
| `description` | string | Free-text summary. |
| `formulas` | list | The formulas, in sheet order. |

Each formula has: `id` (unique, non-empty), `name`, `topic` (empty
means `General`), `latex`, `description`, `tags` (trimmed on load),
`derives_from` (the primary derivation path), and `alt_derives_from`
(a list of alternative derivation paths). It may also carry
`conceptual_prerequisites` (pedagogical links: ideas worth learning
first, never derivation paths) and `derivation_rules` (one certified
statement per derivation path, in path order). See "Typed
relationships" below.

Validation is fail-fast and total: a sheet either loads completely or
returns one stable error, never a partial sheet. The error strings are
part of the contract:

- malformed YAML: `parse sheet: ...`
- no formulas: `sheet has no formulas`
- a formula without an id: `formula <n> has no id`
- a repeated id: `duplicate formula id: <id>`
- a formula listing itself as a prerequisite: `formula <id> derives from itself`
- a prerequisite that is not on the sheet: `formula <id> references unknown id: <dep>`
- an empty alternative path: `formula <id> has an empty alternative derivation path`
- a formula listing itself as a conceptual prerequisite: `formula <id> lists itself as a conceptual prerequisite`
- a cycle among the conceptual links: `conceptual prerequisite cycle: a -> b -> a (each formula lists the next as a conceptual prerequisite)`, naming the cycle in order
- a member listed twice in one derivation path, two derivation paths holding the same member set, a conceptual prerequisite listed twice, or an empty or repeated tag: each is rejected by name instead of silently deduplicated, because a repeat is almost always a mistyped second entry
- an id containing whitespace or one of the command line separators `, ; : =`: rejected at load, because such an id could never be named in `--prior`, `--target`, or a recompute edit spec, or would parse as two ids
- a derivation rule with no matching derivation path: `formula <id> has derivation rule <n> with no matching derivation path`
- a derivation rule with an unknown status: `formula <id> has invalid derivation rule status: "<status>"`

Sheets are embedded in the binary and addressed by name (`sheets`,
`graph <sheet>`, and the other CLI commands below), and every sheet
command also accepts a path to the student's own YAML sheet file
under the same validation contract. An unknown sheet name is an
error: `no sheet named "<name>"`, exit status 1.

## Derivation semantics

Each formula carries a set of *derivation paths*. The primary path is
`derives_from`; every `alt_derives_from` entry is one more path. A
formula with no paths is a *root*.

- **Within a path, prerequisites are conjunctive (AND):** deriving a
  formula through a path requires every member of that path to be
  known.
- **Across paths, alternatives are disjunctive (OR):** any one fully
  known path suffices.
- A formula is *known* when it is memorized, given as prior knowledge,
  or derivable under the two rules above. `Closure` computes the
  fixed point of this rule.

Two derived structures sit on top of the paths, and confusing them is
the most common misreading of this engine:

- **Union prerequisites** (`Prereqs`, and `Children`, its inverse):
  the union of every member of every path. Topological order, cycle
  detection, levels, and leverage are computed on this union graph.
  Union membership is a structural fact ("this formula can appear
  upstream"), not a derivability claim.
- **Derivability** (`Closure`, `MinMemorizeSet`, `MinMemorizeFor`):
  computed on the paths themselves, under the AND/OR rule.

Concretely (fixture `fo7OrSheet` in the FO7 test): `t` derives from
`[a, b]` or from `[r]`. Its union ancestors are `{a, b, r}`, yet
knowing only `r` derives `t`, and knowing only `a` does not (the AND
path also needs `b`). `Ancestors(t)` reporting `a` and `b` does not
mean either is required.

## Consistent AND/OR semantics

The derivation engine is not the only place that must respect the
AND/OR rule. Every question and export reads one shared,
read-only explanation of a formula
(`Sheet.DerivationExplanation`): its certified alternative
conjunctive paths in source order, its unreviewed paths, and its
concept links kept in a separate list. A formula is a root only
when it has no derivation path at all, so a formula whose only
paths are alternatives is never described as a foundation formula.

- **Derive quiz** (`practice.CheckDerive`): an answer is scored
  against every certified path and keeps the best F1, so naming
  any one complete path scores a perfect 1.0, while a partial path
  or the union of the alternatives scores below 1.0. An answer
  matching only an unreviewed path scores 0.
- **Order quiz** (`practice.GenOrderQuestions`): a pair is asked
  only when the first formula is mandatory for the second, that is,
  it appears in every derivation tree of the second
  (`Graph.Required`, `Graph.MustPrecede`). A formula is required
  for another when it is in the intersection, over all paths, of
  the union over each path's members of the member plus the
  member's required set. A structural ancestor that only appears
  in one alternative path is never asked as mandatory. On a sheet
  with no alternative paths every structural ancestor is required,
  so the pool is unchanged there.
- **Exports** (HTML, LaTeX, PDF, Anki, dashboard payload): the
  grouped paths are shown with an explicit OR between
  alternatives and AND within a path, never flattened into one
  mandatory list. Concept links are shown separately as ideas
  worth learning first, never as derivation. The dashboard payload
  carries the grouped paths (`paths`), the unreviewed paths
  (`unreviewed_paths`), and the root flag (`is_root`) alongside
  the flat union (`prereqs`), which the graph edges still use.
  Anki keeps two rows per formula; the grouping is preserved in
  the front text, since TSV has no structure for it.

## Typed relationships

Derivation paths and pedagogical links are different claims, and
the schema keeps them separate:

- **Conceptual prerequisites** (`conceptual_prerequisites`): ideas
  worth learning first. They are navigable
  (`Graph.Conceptual`, `ConceptualAncestors`,
  `ConceptualDescendants`, and the dashboard node payload) but they
  never enter `Paths`, `Prereqs`, or `Children`, so a conceptual
  edge alone never triggers `Closure`, never counts in
  `MinMemorizeSet` or `MinMemorizeFor`, and never appears in the
  coverage curve. A formula with only conceptual links is a root
  for derivability: it can only be memorized or already known.
- **Derivation rules** (`derivation_rules`): one rule per
  derivation path, in path order (rule 0 covers `derives_from`,
  rule 1 the first `alt_derives_from` entry, and so on). A rule
  states the derivation, cites a reference, and records its
  assumptions. Only a certified rule (status `reviewed`, or empty,
  which means reviewed) puts its path in the graph. A rule with
  status `unreviewed` is not a proof claim: its path is excluded
  from `Closure` and optimization, and render and Anki output label
  it as under review instead of presenting it as proven. A path
  with no rule is certified by default, so sheets written before
  typed relationships keep their existing semantics exactly.

Counterexample (fixture in the FF-02 test): `t1` derives from
`[a, b]` and lists `c` as a conceptual prerequisite. Knowing `c`
alone derives nothing; knowing `a` and `c` still does not derive
`t1`, because the AND path also needs `b`. A second formula `t3`
derives from `[a]` under an unreviewed rule: knowing `a` does not
derive `t3`, and `MinMemorizeFor([t3])` is `[t3]`. A third formula
`t4` derives from `[a]` under an unreviewed rule or from `[b]`
under a reviewed rule: knowing `a` does not derive `t4`, knowing
`b` does.

Migration: `MigrationReportFor` compares the graph a sheet produced
before typed relationships (every path treated as certified) with
the graph it produces now, and enumerates every changed root, edge,
and coverage-curve point. Across the eight shipped sheets it lists
zero changes, since no shipped formula uses the new fields; the
report is documented in `docs/migration-ff02.md`.

Prior knowledge and known sets:

- `MinMemorizeFor` rejects unknown target ids (`unknown formula id:
  <id>`) and unknown prior ids (`unknown prior id: <id>`).
- `MinMemorizeSet` has no error return; unknown prior ids are
  silently ignored, because they can contribute nothing to a closure.
- `Closure` takes a `map[string]bool`. Only ids mapped to `true`
  count as known; ids mapped to `false` and absent ids are both not
  known, and unknown ids in the map are ignored.

## Exact targets vs heuristic budget coverage

Two different questions are easy to conflate:

- **Exact:** "What is the smallest set to memorize so that these
  targets (or the whole sheet) become derivable?" `MinMemorizeFor`
  and `MinMemorizeSet` answer this exactly; see the search limits
  below for the cost.
- **Heuristic:** "If I memorize formulas one at a time, how much of
  the sheet becomes derivable after each step?" `CoverageCurve`
  answers this greedily: at each step it memorizes the formula with
  the largest marginal closure gain, ties broken by id. Greedy is a
  heuristic for the budgeted-coverage problem, not an exact
  optimizer, and no approximation guarantee is claimed.

Counterexample (fixture `fo7GreedySheet`, 11 formulas): root `x` has
three direct dependents, so greedy memorizes `x` first (gain 4) and
reaches 6 of 11 formulas at budget 2. The exact budget-2 optimum is
the pair `{a, b}` (7 of 11), because together they unlock the joint
node `j` and its dependents. `CoverageCurve` is the right tool for a
study-progress display; it must not be quoted as optimal coverage.

## Algorithm reference

The graph value is immutable after `New`; no method mutates it, and
every output is deterministic for a fixed sheet (all iteration that
could observe Go map order is sorted or driven by sheet order).

### New (construction)

Builds `Paths`, `Prereqs`, `Children` from a loaded sheet, using the
certified derivation paths only (see "Typed relationships"), plus
`Conceptual` and `ConceptualChildren` from the conceptual
prerequisites. Each node's paths are sorted canonically: by length,
then lexicographically. `Prereqs` and `Children` lists are sorted by
id, as are the conceptual lists. Cost: dominated by sorting,
`O(P log P)` worst case. Assumption: the sheet has already passed
`models.Load` validation; `New` performs no validation of its own.

### FindCycle / AssertAcyclic

Iterative depth-first search over the union graph (`Children`),
with nodes visited in sheet order and children in sorted id order.
Returns the first cycle found as a list of ids in order, starting
and ending with the same node, or `nil` when the union graph is
acyclic. Cost: `O(V + E)`. `AssertAcyclic` wraps it in a
`*CycleError` whose message names the cycle in arrow order,
`dependency cycle: a -> b -> a (each formula is a prerequisite for
the next)`. See "Cycles" below for exactly what a "cycle" means
here.

### TopoOrder

Kahn's algorithm over union prerequisites. Tie-breaking, precisely:
the initial ready queue (zero-prerequisite nodes) is sorted by id;
after that, nodes are emitted in the order they become ready
(FIFO), and each node's dependents are examined in sorted id order.
The result is deterministic but is *not* claimed to be the
lexicographically smallest topological order. Counterexample
(fixture `fo7FIFOSheet`): roots `a` and `b`, with `aa` deriving from
`a`, produce `a, b, aa`; the lexicographically smallest valid order
would be `a, aa, b`, but `aa` only becomes ready once `a` is
emitted, landing behind the already-queued `b`. Cost: `O(V + E)`
plus the initial `O(V log V)` sort. Returns `dependency cycle
detected` when the union graph is cyclic.

### Levels / Waves / Depth

`Levels` assigns each node the length of the longest union
prerequisite chain ending at it (roots are 0), in `O(V + E)` after
the topological order. `Waves` groups nodes by level; within a wave,
nodes appear in topological order. `Depth` is the maximum level.
All three propagate the `TopoOrder` error on cyclic input.

### Descendants / Ancestors / Leverage / rankings

`Descendants` and `Ancestors` are transitive closures over the
union graph (`Children` resp. `Prereqs`), each `O(V + E)`. They
answer "what is upstream/downstream of this formula", not "what is
needed to derive it" (see the union warning above). `Leverage(node)`
is the descendant count. `LeverageRanking` sorts by leverage
descending, ties by id ascending; `FoundationRanking` does the same
with ancestor counts. A ranking costs `O(V * (V + E))`.

### Closure

Forward chaining over the compiled derivation paths
(`internal/graph/compiled.go`): each path tracks its unmet
prerequisites, and a formula fires the moment one of its paths is
fully known, so a run touches each path and each incidence edge at
most once, `O(P + I)` for `P` paths and `I` path memberships. The
result is the same fixed point as rescanning every path until
nothing changes: a superset of the true-valued input ids, monotone
in the input, and idempotent. `Closure` does not reject cyclic
path structures: the fixed point is well-defined for any set of
paths (see "Cycles").

### MinMemorizeSet (exact, whole sheet)

Every root that is not already known must be memorized, and the
roots together derive everything else, so the exact answer is: the
unknown roots, sorted by id. Cost: one `Closure` plus a scan,
`O(P + I)`. There is no search involved; the answer is a theorem
about the semantics, not an optimization result.

### MinMemorizeFor (exact, per target list)

Branch and bound over "memorize this node" vs "derive it through
one of its paths", seeded with `MinMemorizeSet` as an upper bound,
pruned against the best solution found, and memoized on
(residual need, known set) states. Residuals are expanded in
topological-rank order (prerequisites before dependents), where the
rank comes from a Kahn pass over the path graph whose ready queue is
re-sorted by id at every step. The returned set is sorted by id and
its size equals the exhaustive-search optimum; the FO7 fixtures
verify this against a brute-force oracle on every fixture case, and
verify the call is deterministic.

Search limits: the worst case is exponential in the number of
unresolved targets and their combined path choices, and there is
**no internal step, time, or node cap**: the search always runs to
exact completion. Each search node costs one `Closure`
(`O(P + I)`). This is a deliberate contract choice (exact answers,
honest cost) with a practical consequence: `MinMemorizeFor` is
intended for sheet-scale inputs (the eight shipped sheets have 22
to 51 formulas and answer instantly), and callers pointing it at
much larger or pathologically branching graphs own the wait. For
budgeted questions on large inputs, `MinMemorizeForBounded` is the
supported exact tool (below) and `CoverageCurve` is the supported
heuristic tool, with the caveat above.

### MinMemorizeForBounded (exact with budgets, per target list)

The same branch-and-bound search, with context cancellation and
node and time budgets. Closures inside the search run on memoized
bitsets instead of fresh maps, and residuals are picked in
deterministic topological order (lowest rank, ties by id), so a
fixed sheet and budget always give the same result. The result
carries a proof-status enum: `OPTIMAL` when the search ran to
completion, `BUDGET_EXHAUSTED` when a node or time budget stopped
it, and `FEASIBLE_UNPROVEN` when it stopped any other way (for
example the context was canceled). On a stopped search the returned
set is the best feasible incumbent found so far, and the lower and
upper bounds always bracket the optimum:
the lower bound is the minimum over budget-cut subtrees of
memorizations made plus one per residual root (a root has no
derivation path and can only be memorized), clamped to the
incumbent. A stopped search is never reported exact, even when
the gap is zero. Every result also carries a validated feasibility
witness (`FeasibilityWitness`, checked by
`CheckFeasibilityWitness`): the derivation step for every formula
the set derives, whose replay derives every target. The witness
proves coverage only; it is not an optimality certificate, and
exactness is claimed only when the complete search proves
optimality. Nodes expanded, nodes pruned by the incumbent bound or
the memo, and elapsed time are tracked separately. With no budget
the result is exact and identical to `MinMemorizeFor`. The
`graph --target` command exposes the budgets as `--search-nodes`
and `--search-timeout`, and reports the proof status, the counters,
and the witness replay result.

The search also runs three exactness-preserving techniques, all
on by default: dominance pruning, compact memo states, and
component decomposition. Dominance pruning drops a state only when
a fully explored (closed) state covers no more residual need,
knows at least as much, and memorized no more; a state still on the
search stack never dominates, so the first optimal solution found
is preserved and the returned set is unchanged. The memo stores
states either as string keys or as FNV-1a hash buckets over the
residual and known bitsets, with entries compared by full bitsets,
so the two representations make identical pruning decisions and a
hash collision can never prune wrongly. Component decomposition
splits the residual into independent dependency components (two
targets share a component when their derivation cones touch) and
solves each component as a shared-state sub-search carrying its own
incumbent; components that touch are never split. Each technique
alone and in combination returns the same optimum as the baseline
on 360 generated cases across five graph families, checked against
exhaustive enumeration with zero tolerance, and the same optimum
under relabeled ids. An independent exact solver, implemented
separately from the search for offline cross-checks only and not
shipped in the binary, agrees with the optimizer and with
exhaustive enumeration on 80 generated cases and 6 hand-built
fixtures. Held-out benchmarks (n = 16 to 28, seeds the exactness
tests never use) report per-family nodes, wall time, and
allocations with worst-case regressions against the baseline: no
node regression in any configuration (worst case x1.00), and the
techniques add only bounded bookkeeping cost. On these held-out
graphs the search is already nearly trivial (the greedy incumbent
and the lower bound close the gap at the root), so dominance
prunes rarely and decomposition fires on many small components
without changing node counts; the techniques are exactness
insurance for harder graphs, not a speedup claim at this scale.

### CoverageCurve (heuristic)

At each step, evaluates every unmemorized formula's marginal
closure gain and memorizes the best (ties by smallest id). At most
`V` steps; each step runs up to `V` closures, so the worst case is
`O(V^3 * P)`: the most expensive routine in this package relative
to `V`, and another reason it is a display tool for sheet-scale
inputs. Invariants: `K` increases by 1 per point, fractions are
finite, lie in `[0, 1]`, and never decrease. Zero-node contract: an
empty graph returns the single point `(0, 1.0)` (vacuously covered)
instead of dividing by the node count.

### Stats

Bundles node/edge counts (edges = certified union prerequisite
count), the conceptual edge count, depth, wave count, root/leaf
counts, the top-5 leverage ranking, and `MinMemorizeSet`. Rejects
cyclic union graphs via `AssertAcyclic`.

### Engine (incremental recompute)

`Engine` (`internal/graph/incremental.go`) keeps a sheet, a known
set, and the derived state (derivable set, levels, one witness
path per derived formula) live across edits: learn, forget,
replace certified derivation paths, add a formula, and remove an
unreferenced formula. Construction validates the sheet as strictly
as `models.Load`, rejects a cyclic union graph with a
`*CycleError`, and computes the initial state in full. Each edit
is transactional: it is validated first, including a cycle check
that names the cycle the edit would close, and a rejected edit
changes nothing. Path edits replace only the certified paths;
unreviewed paths and their rules are preserved and still grant
nothing, so an edit can never silently certify a derivation under
review.

Locality is exact, not approximate. An edit to formula X
re-evaluates only X and the formulas that transitively depend on
it, in topological order; every other formula keeps its paths and
reads only prerequisites outside that cone, so its state cannot
change. Adding a formula evaluates only the new formula, removing
an unreferenced formula evaluates nothing, and a no-op edit
evaluates nothing. The report lists the evaluated formulas, the
derivability flips, and the level changes, so the affected set is
checkable. After any edit sequence the engine state equals
`Closure`, `Levels`, and `Witnesses` computed from scratch on the
edited sheet and known set; randomized parity tests pin that,
including forgetting and path removal, where derivability can be
lost and an alternative path must take over. The `recompute`
command exposes the same edits on the command line and writes
nothing back to the sheet file.

## Witness interpretation

A *witness* for a target is the evidence that a memorize set covers
it. Read a result of `MinMemorizeFor` (memorize set `M`, prior `Pr`)
as follows: a formula `n` is witnessed when

- `n` is in `M` or `Pr` (a leaf witness), or
- one of `n`'s derivation paths has every member witnessed
  (recursively).

The witness is therefore a tree whose internal nodes pick one path
each and whose leaves are exactly the memorized or prior formulas
relied on. A claimed witness that bottoms out anywhere else is
invalid: in particular, witnessing a node through a path requires
witnesses for *all* members of that path (the AND rule), and one
fully witnessed path is enough (the OR rule). The FO7 fixtures check
this interpretation with an independent recursive checker, including
the negative cases: knowing only `a` does not witness `t` on
`fo7OrSheet`, and the empty set witnesses nothing it does not
contain. `Closure(M + Pr)` containing every target is the
corresponding decision procedure; a witness is the per-target
explanation of that fact.

## Cycles

Validation (`models.Load`) rejects the degenerate cycle: a formula
may not list itself as a prerequisite.

Beyond that, "cycle" in this engine means a cycle in the **union**
graph, and cycles through non-chosen alternatives are *unsupported*
by the ordering layer. Counterexample (fixture
`fo7AltCycleSheet`): `a` derives from `[b]` or, alternatively, from
`[c]`; `b` derives from `[a]`; `c` is a root. Under AND/OR semantics
the sheet is fully derivable from `{c}` (take `a`'s alternative
path, then `b` from `a`). But the union graph contains the cycle
`a, b, a`, so:

- `FindCycle` reports the cycle and `AssertAcyclic` fails;
- `TopoOrder`, `Levels`, `Waves`, `Depth`, and `Stats` fail, and
  every CLI command that builds a graph (`graph`, `study-order`,
  `practice`) exits with the cycle error;
- while `Closure`, `MinMemorizeSet`, and `MinMemorizeFor` still
  answer, because they work on the paths directly:
  `Closure({c})` covers the sheet and `MinMemorizeFor([b])` is
  `[c]`.

Sheet authors must keep the union of all paths acyclic, including
paths they expect solvers to ignore. Supporting
alternative-path-aware ordering is a separate, larger change and is
not promised by this contract.

## Complexity summary

| Routine | Worst case | Exact? |
| --- | --- | --- |
| New | O(P log P) | n/a |
| FindCycle | O(V + E) | n/a |
| TopoOrder | O(V log V + E) | n/a |
| Levels / Waves / Depth | O(V log V) | n/a |
| Descendants / Ancestors | O(V + E) | n/a |
| LeverageRanking / FoundationRanking | O(V * (V + E)) | n/a |
| Closure | O(P + I) | yes (fixed point) |
| Engine.Apply | O(cone paths + cone edges) | yes (equals full recompute) |
| MinMemorizeSet | O(P + I) | yes |
| MinMemorizeFor | exponential in unresolved targets/paths | yes |
| MinMemorizeForBounded | exponential in unresolved targets/paths, capped by budget | yes when complete, bounded otherwise |
| CoverageCurve | O(V^3 * P) | no (greedy heuristic) |

## Dependency pins

The module targets `go 1.24.6`. Dependencies are pinned to exact
versions in `go.mod`, with hashes in `go.sum`; `go mod tidy` is
clean and `go mod verify` passes. Direct dependencies:
`github.com/fogleman/gg v1.3.0` (GIF rendering),
`github.com/golang/freetype v0.0.0-20170609003504-e2365dfdc4a0`
(GIF font parsing),
`golang.org/x/image v0.0.0-20190910094157-69e4b8554b2a`
(embedded GIF fonts),
`github.com/jung-kurt/gofpdf v1.16.2` (PDF export),
`github.com/spf13/cobra v1.10.2` (CLI), and
`gopkg.in/yaml.v3 v3.0.1` (sheet parsing). Indirect pins:
`github.com/inconshreveable/mousetrap v1.1.0` and
`github.com/spf13/pflag v1.0.9`. The FO7
fixtures fail if a pinned version changes or a direct dependency is
marked indirect again, so a dependency bump must update this
contract in the same change.

## CLI examples

These examples run against the embedded `psy103` sheet (22
formulas, 26 union edges; the eight shipped sheets total 265
formulas and 284 union edges). The FO7 fixtures execute the real
binary and pin the outputs quoted here.

Graph statistics and the exact whole-sheet memorize set:

```
$ formulaforge graph psy103
PSY 103 Introduction to Psychology
  formulas:   22
  derivations:26
  study waves:6 (longest chain: 5)
  roots: 5, leaves: 11
  highest leverage (unlocks the most):
    Mean: 17
    ...
  minimum memorize set (5):
    - Chi-square statistic
    - Mean
    - Median
    - Mode
    - Range
```

An exact target query. Both targets sit downstream of the single
root `mean`, so the exact covering set has size 1:

```
$ formulaforge graph psy103 --target regression-line,p-value
  ...
  smallest set covering targets (1):
    - Mean
```

Errors are stable strings on stderr with exit status 1:

```
$ formulaforge graph psy103 --target regression_line
error: unknown formula id: regression_line
$ formulaforge graph nosuchsheet
error: no sheet named "nosuchsheet"
```
