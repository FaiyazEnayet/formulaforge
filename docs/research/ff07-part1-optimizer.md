# FF-07 part 1: search ordering heuristics, admissible lower bounds, and greedy upper bounds

Part 1 of FF-07 compares search ordering heuristics for the budgeted
target solver (`MinMemorizeForBounded`), adds a tighter admissible
lower bound and a greedy feasible upper bound, and benchmarks every
combination. Dominance pruning, memo state representations,
component decomposition, and the offline exact-solver cross-check
stay for part 2.

## What changed

All three heuristics are opt-in `SearchBudget` options. A zero
`SearchBudget` runs exactly the long-standing search, so the pinned
FO4/FF-06 budget behavior (all-roots incumbent, budget-exhaustion
reporting, node counters) is unchanged.

- **Orderings** (`SearchBudget.Order`): `OrderTopological` is the
  long-standing behavior, branching on the topologically earliest
  residual, ties by id. `OrderSharedGain` branches first on the
  residual whose derivation unlocks the most other residual
  subgoals (counted through transitive prerequisite supports).
  `OrderScarcity` branches first on the residual with the fewest
  derivation paths, roots first.
- **Packing lower bound** (`SearchBudget.PackingBound`): an
  admissible bound on further memorizations, used to prune.
- **Greedy feasible seed** (`SearchBudget.GreedySeed`): the
  incumbent starts at the smaller of a greedy feasible set and the
  all-roots set, so the seed is never worse than before.

## Why the packing bound is admissible

For a residual node r, let support(r) be r plus every node that can
appear on a derivation path below r. Deriving r requires
memorizing at least one still-unknown node in support(r): either r
itself, or, for one of its paths, every member must become known,
which bottoms out in a memorization inside support(r). So
residuals whose unknown supports are pairwise disjoint need at
least one distinct memorization each. The bound takes a greedy
packing of residuals in increasing unknown-support size, keeping
each one whose unknown support is disjoint from the supports
already taken. Any such packing is a valid lower bound; a larger
packing is a tighter one. The bound is only used to prune when
memorized plus bound reaches the incumbent size, which proves no
completion of that subtree can beat the incumbent. A pruned node
still counts as expanded, so the counters keep their pinned
meaning.

The bound is validated, not just argued: the harness checks it
never exceeds the exhaustive optimum from the same state, at the
root and after memorizing any single root, on every benchmark
graph.

## How the comparison is run

`internal/graph/opt_bench_test.go` (`TestStage3Formulaforge07Part1`)
runs all 12 combinations (3 orderings times packing off/on times
greedy off/on) on 17 benchmark cases: 10 seeded random DAGs from
the FF-06 generator (five families, two seeds, n=12), six
hand-built structured families (sparse chain, shared hub, OR
alternatives, disconnected components, broad target sets, AND
complementarity), and the pinned FO4 fixture. Every combination is
checked against exhaustive subset enumeration, rerun for
determinism, and relabeled twice (reversed lexicographic order and
a plain rename, with the node list reversed) to check the
permuted-ID regression under every ordering. Budgeted runs use a
one-node budget and must report an explicitly bounded status whose
interval brackets the oracle, unless the seed plus the bound
already prove the optimum.

Benchmarks (`BenchmarkStage3Formulaforge07*`) run the three
orderings on a seeded 24-node bottleneck graph with three targets
and report wall time and nodes per operation.

## Results

Every combination returns the same optimum as exhaustive
enumeration on every benchmark case, and every relabeling finds the
same optimum under every ordering. No heuristic changes what the
search proves.

Worst-case node counts against the baseline (topological, no
packing, no greedy seed) across the 17 cases:

- Topological with packing and greedy seed: 0.50x nodes (halves
  the worst case).
- Shared-gain with packing and greedy seed: 0.50x nodes.
- Scarcity with packing and greedy seed: 0.50x nodes.
- Shared-gain alone (no packing, no greedy seed): 1.50x nodes,
  the worst regression measured.
- Scarcity alone: 1.00x nodes.

Wall-time ratios on the 12-node matrix graphs are measurement
noise (sub-millisecond searches) and are not reported as cost
evidence. The timed benchmarks tell the real story, and it cuts
against the heuristics at this scale:

24-node bottleneck graph, three targets (1s benchtime):

| Ordering | Time | Nodes |
| --- | --- | --- |
| Topological (baseline) | 179 us/op | 15 |
| Shared-gain, packing, greedy seed | 515 us/op | 4 |
| Scarcity, packing, greedy seed | 784 us/op | 4 |

Harder probe, 32-node seeded graphs, five targets:

| Graph | Baseline | Shared-gain | Scarcity |
| --- | --- | --- | --- |
| Dense-mixed, n=32 | 53 nodes, 300 us | 28 nodes, 1.11 ms | 18 nodes, 958 us |
| Bottleneck, n=32 | 105 nodes, 318 us | 40 nodes, 989 us | 29 nodes, 687 us |
| Dense-mixed, n=48 | 5 nodes, 117 us | 1 node, 227 us | 1 node, 158 us |

The heuristics cut expanded nodes two to four times, but cost
two to three times the wall time on these graphs: the greedy seed
(a full greedy pass before the search starts) and the per-node
packing bound cost more than the small trees save. The search
trees here are tens of nodes; the savings would only pay for the
overhead on much larger trees. Switching the defaults is not
recommended on this evidence, and the defaults are unchanged.

## Deferred to part 2

Dominance pruning, memo state representations, component
decomposition when dependency subproblems are truly independent,
and the offline exact-solver cross-check harness for small and
medium benchmarks. Part 2 should also bring harder benchmark
families with larger search trees, where the node savings measured
here have room to pay for the per-node overhead.
