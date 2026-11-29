# Performance benchmarks (FF-14)

A saved, reproducible performance profile for the graph engine:
closure, greedy coverage curve, and exact target solver, measured
on six predeclared graph families with seeded generation and fixed
target, prior, and known distributions. No number here is quoted
from a one-off run: every cell has 5 cold and 5 warm repetitions,
and the full baseline is retained in `baseline-ff14.json` (canonical
schema `formulaforge-bench/1`), `baseline-ff14.csv`, and the
plot-ready long-form `plot-ff14.csv`.

## Reproduce

```sh
go run ./cmd/formulaforge-research -out docs/research
```

That reruns the whole profile (36 cells, 5 repetitions each) and
rewrites the three artifacts. The commit measured is recorded in
each file. To check a saved run instead of rerunning it:

```sh
go test ./... -run TestStage3Formulaforge14
```

That test reruns the profile in-process and validates the schema,
the repetition counts, the timestamps and seeds (0 missing), the
identical instance SHA and optimal objective across runs, and the
independent correctness checks. The `go test -bench` form of the
same families lives in `internal/graph/benchmark_test.go`:

```sh
go test ./internal/graph/ -run '^$' -bench 'Stage3Formulaforge14'
```

## Families

Six predeclared families, built by `internal/research` from a seed
(14001 and 14002 in the baseline). The seed only shuffles the
identifier labels and the formula order; the structure is fixed
per family. Every instance is acyclic by construction.

| Family | Shape | Size |
| --- | --- | --- |
| sparse-chain | each formula derives from the previous one only | closure/curve n=28, solver n=12 |
| dense-and | each formula needs up to four earlier formulas at once | closure/curve n=28, solver n=12 |
| or-paths | each formula has up to three single-prerequisite alternatives | closure/curve n=28, solver n=12 |
| shared-intermediates | most paths funnel through one of two hub formulas | closure/curve n=28, solver n=12 |
| disconnected | three components, no path crossing between them | closure/curve n=28, solver n=12 |
| adversarial-targets | disjoint OR triples (each target has two single prerequisites, triples share nothing), targets are every node, prior is empty | closure/curve n=28, solver n=15 |

Fixed distributions: closure cells start from the first half of
the nodes in index space as known; solver cells target the last
three nodes with no prior knowledge (all nodes, no prior, for the
adversarial family); the curve has no inputs. Solver cells run the
bounded search with a 5000-node budget (500 for the adversarial
family); the timeout fraction is the share of repetitions that
exhausted the budget.

## What is collected

Per repetition: wall time in nanoseconds (the operation call only,
not the graph build), bytes allocated per operation and allocations
per operation (from runtime memory statistics around the call),
expansions (derivation paths fired for closure, closure
evaluations for the curve, branch nodes visited for the solver),
sampled heap allocation after the call (a sampled post-run figure,
not a true peak), whether the repetition timed out, and its
timestamp and seed. Each run is annotated with the machine
(`GOOS`/`GOARCH`, CPU count, Go version, CPU model, memory),
hostname, and commit.

## Correctness

Every cell is checked independently of the production code before
its repetitions are trusted. Closures are compared with a rescan
fixpoint written from the semantics; curves with an independent
greedy replay through that fixpoint; solver optima with exhaustive
subset enumeration (all solver cells are small enough for it).
Labels: `verified` (closure and curve cells),
`verified-optimal` (solver optimum matches enumeration),
`verified-feasible` (solver set derives every target under the
independent closure but the optimum was not independently
confirmed, for example when the search stopped on its budget).
A mismatch fails the run instead of writing a profile.

## Baseline (2026-11-29, commit f33638595e20288d5ad5898636bed8b1e827b00e)

Machine: linux/amd64, 4 CPUs visible to Go, go1.24.2, AMD EPYC
9D25 126-Core Processor, 7934 MiB. Medians across both seeds (10
repetitions per phase). All 36 cells verified or
verified-optimal; timeout fraction 0.00 everywhere; 0 missing
timestamps or seeds.

| Family | Operation | n | Cold median (ns) | Warm median (ns) | B/op | Allocs/op | Expansions | Optimum |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| sparse-chain | closure | 28 | 11,387 | 10,356 | 2,512 | 37 | 14 | - |
| sparse-chain | coverage-curve | 28 | 79,128 | 75,563 | 44,072 | 190 | 30 | - |
| sparse-chain | min-memorize-for | 12 | 29,800 | 28,914 | 10,288 | 226 | 10 | 1 |
| dense-and | closure | 28 | 13,405 | 9,720 | 2,512 | 37 | 14 | - |
| dense-and | coverage-curve | 28 | 35,328 | 35,414 | 44,072 | 190 | 30 | - |
| dense-and | min-memorize-for | 12 | 20,506 | 20,146 | 8,064 | 149 | 4 | 1 |
| or-paths | closure | 28 | 13,630 | 13,911 | 2,960 | 37 | 14 | - |
| or-paths | coverage-curve | 28 | 77,542 | 75,372 | 57,512 | 190 | 30 | - |
| or-paths | min-memorize-for | 12 | 323,235 | 311,687 | 77,584 | 4,363 | 326 | 1 |
| shared-intermediates | closure | 28 | 9,529 | 8,934 | 2,512 | 37 | 14 | - |
| shared-intermediates | coverage-curve | 28 | 55,603 | 55,102 | 44,072 | 190 | 30 | - |
| shared-intermediates | min-memorize-for | 12 | 24,397 | 21,202 | 7,272 | 122 | 3 | 1 |
| disconnected | closure | 28 | 9,074 | 8,563 | 2,512 | 37 | 14 | - |
| disconnected | coverage-curve | 28 | 201,262 | 198,242 | 124,768 | 527 | 85 | - |
| disconnected | min-memorize-for | 12 | 50,621 | 40,676 | 23,224 | 492 | 30 | 3 |
| adversarial-targets | closure | 28 | 6,240 | 5,689 | 1,968 | 24 | 1 | - |
| adversarial-targets | coverage-curve | 28 | 848,246 | 876,449 | 640,912 | 2,854 | 381 | - |
| adversarial-targets | min-memorize-for | 15 | 47,912 | 31,973 | 15,736 | 191 | 10 | 10 |

Reading the table: the exact solver is cheapest on the
shared-intermediates family (3 branch nodes) and most expensive
on or-paths (326 branch nodes, about 320 us), even though both
have optimum 1; the alternative paths are what the search has to
work through. The coverage curve is most expensive on the
adversarial family (381 closure evaluations, about 850 us) and
cheapest on dense-and (30 evaluations, about 35 us), because the
greedy replay evaluates every unmemorized candidate at each step
and the adversarial graph needs many steps to cover. Closures sit
between 6 and 14 us at n=28 on every family. Cold and warm
medians are close on every cell: the compiled closure holds no
state across calls, so a cold call on a freshly built graph costs
about the same as a warm one. The separation is kept so a future
stateful change shows up as a cold/warm gap instead of hiding in
one number.

## Plotting

`plot-ff14.csv` is the plot-ready long form: one row per
repetition with family, operation, phase, rep, wall time,
bytes and allocations per operation, and expansions. Plot wall
time by family and operation from it with any external tool. No
dashboard file is read or written by the harness, and no
dashboard code was changed for these numbers.

## CI artifacts

CI runs `go test ./...`, which includes `TestStage3Formulaforge14`
and the `BenchmarkStage3Formulaforge14*` benchmarks, so the
schema, determinism, and correctness checks run on every push.
Saving the JSON/CSV artifacts from a CI run needs a one-line
workflow addition (run the research command and upload
`docs/research/` as an artifact); the workflow file cannot be
edited through the GitHub App used for pushes, so that step is a
separate browser-route change and is not part of this unit.

## Limitations

- FF-06 (the benchmark-oracle family definitions this unit was
  ideally to build on) was not merged when this ran; the families
  here are defined in `internal/research` itself and cross-checked
  against the existing FO6 generators only where the shapes
  overlap. Nothing from FF-06 is assumed.
- Timings come from a shared VM and vary run to run by tens of
  percent on the slower cells; compare medians across repeated
  runs, never single numbers. No speed claim is made here: this
  unit adds observability only, and the engine code is unchanged
  apart from the counting instrumentation (`ClosureCounted`,
  `CoverageCurveCounted`), which the FF-05 pinned tests cover.
- Peak memory is a sampled post-run heap figure, not a true
  peak. Timeout fraction is 0.00 in this baseline; the timeout
  path itself is exercised by a dedicated test with a two-node
  budget on the adversarial family.
