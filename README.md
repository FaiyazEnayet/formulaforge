<p align="center"><img src="docs/readme-banner.svg?v=type-20261017b" alt="FormulaForge: Mathematical dependencies, made inspectable" width="1200"></p>

<h1 align="center">FormulaForge</h1>

<p align="center">
  <a href="https://github.com/FaiyazEnayet/formulaforge/actions/workflows/ci.yml"><img src="https://github.com/FaiyazEnayet/formulaforge/actions/workflows/ci.yml/badge.svg?label=CI&labelColor=24292f" alt="CI"></a>
  <img src="https://img.shields.io/badge/license-MIT-71551e?labelColor=24292f" alt="License: MIT">
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?labelColor=24292f" alt="Go 1.24+">
  <img src="https://img.shields.io/badge/built%20with-Go%20%2B%20graph%20algorithms-182d4d?labelColor=24292f" alt="Built with Go + graph algorithms">
</p>

<p align="center">
  <a href="https://faiyazenayet.github.io/formulaforge/docs/dashboard.html"><img src="https://img.shields.io/badge/Open-Dashboard-71551e?style=for-the-badge&labelColor=f4edda" alt="Open Dashboard"></a>
  <a href="#method"><img src="https://img.shields.io/badge/Explore-Method-182d4d?style=for-the-badge&labelColor=f4edda" alt="Explore Method"></a>
  <a href="#run-locally"><img src="https://img.shields.io/badge/Run-Locally-566175?style=for-the-badge&labelColor=f4edda" alt="Run Locally"></a>
</p>

FormulaForge turns a formula sheet into a searchable dependency model. It shows which prerequisites support a result, what is already derivable and which concepts are useful to learn next.


<p align="center"><a href="https://faiyazenayet.github.io/formulaforge/docs/dashboard.html"><img src="docs/demo.gif?v=showcase-20261017b" alt="FormulaForge demo"></a></p>


Selecting a formula reveals the concepts that support it, and search and topic filters keep a large sheet navigable. The model keeps structural reach, valid derivability and memorization strategy as distinct views, so each question gets a direct answer from the graph.

```text
$ formulaforge units --expr N --expr "kg m/s^2" --expr "rad/s" --expr Hz
N = kg m s^-2  [M L T^-2]
kg m/s^2 = kg m s^-2  [M L T^-2]  same dimension as N
rad/s = s^-1 rad  [T^-1 ∠]  different dimension from N
Hz = s^-1  [T^-1]  different dimension from N
```

## Explore

- Search and filter eight dashboard sheets, then select a formula to inspect its prerequisites.
- Explore structural leverage and valid derivability as distinct views of the same graph.
- Use the coverage view to plan a study sequence around the formulas that unlock the most new material.
- Tell the graph what you already know with `--prior`: it reports what that knowledge already derives, ranks the best next formulas by what each one actually makes derivable, and narrows a target memorize set to what you do not already have.
- Bring your own course: every sheet command also accepts a path to your own YAML sheet file, so a course that is not one of the eight built-in sheets needs no fork and no rebuild.
- Check the units: `formulaforge units phy131` parses every declared unit signature into exact SI dimension vectors, groups formula outputs that share a dimension (torque in N m lands with energy in J, while rad/s stays apart from Hz), and fails on any signature that is prose rather than units. `--expr N --expr "kg m/s^2"` compares expressions directly.
- Edit and recompute: apply learn, forget, derivation path, add, and remove edits one at a time, and see exactly which formulas each edit re-evaluated and which ones flipped, with a final state identical to a full recompute.

## Method

Sheets declare formulas and derivation paths in YAML. A path requires all its prerequisites; alternative paths are OR choices. A formula can also list conceptual prerequisites: ideas worth learning first that never count as a derivation. Each derivation path can carry a rule statement with a reference and assumptions, and a path marked unreviewed stays out of closure and optimization until it is reviewed. The graph supports structural leverage, derivation closure, study order and target-set search.

## Evidence at a glance

| Scope | Recorded result or contract |
| :--- | :--- |
| Dashboard scope | Eight sheets |
| Derivation semantics | AND within each path; OR across alternative paths |
| Coverage curve | Engine-generated greedy heuristic; PHY 131 coverage at K=1 is 0.3922, and at K=6 is 0.9216 |
| Target-set solver | Exact branch and bound; exponential worst-case complexity |

The PHY 131 showcase in `scripts/showcase-data.json` is exported by the engine. The dashboard computes its sheet payload through the same derivation closure, so coverage follows the conjunctive prerequisite rules directly from the engine.

## Updating this project

Generator: `internal/dashboard/dashboard.go` via the CLI. The local interactive output is `docs/dashboard.html`.

## Run locally


```sh
go build -o formulaforge ./cmd/formulaforge
go test ./...
./formulaforge graph phy131
./formulaforge units phy131
./formulaforge graph phy131 --prior vel-def,kinematic --target projectile
./formulaforge dashboard -o docs/dashboard.html
```

## Bring your own sheet

Copy `examples/linear-algebra.yaml`, replace the formulas with your course's, and point any sheet command at the file:

```sh
./formulaforge graph ./my-course.yaml --target rank-nullity --prior vector,combination
./formulaforge study-order ./my-course.yaml
./formulaforge practice ./my-course.yaml --mode derive
./formulaforge export ./my-course.yaml --format anki
./formulaforge search span --sheet ./my-course.yaml
```

A bare name (`phy131`) always means a built-in sheet; an argument ending in `.yaml` or `.yml`, or containing a path separator, is read as a file. Your file gets the same checks as a built-in sheet: unknown fields, unknown dependency ids, duplicate ids, and extra YAML documents are errors that name the file, so a typo cannot silently drop a derivation. Default outputs are named from the file (`my-course.yaml` builds `my-course.html` in the working directory).

## Edit and recompute

The `recompute` command runs a what-if session over a sheet. Start from what you know, then apply edits in order. Each edit re-evaluates only the edited formula and the formulas that depend on it, and reports that affected set plus the formulas whose derivability flipped. Forgetting a formula falls back to any alternative derivation path that still works. An edit that would close a dependency cycle is rejected with the cycle named in order, and changes nothing. Nothing is written back to the sheet file.

```sh
./formulaforge recompute phy131 --known vel-def --edit learn:kinematic --edit forget:vel-def
./formulaforge recompute ./my-course.yaml --known vector --edit paths:span=vector --json
```

Edit forms are `learn:<id>`, `forget:<id>`, `paths:<id>=<a,b>;<c>` (commas join the prerequisites of one path, semicolons separate alternative paths, and `paths:<id>=` makes the formula a root), `add:<id>` or `add:<id>=<a,b>;<c>`, and `remove:<id>` for a formula nothing references. The engine behind it is `graph.Engine` in `internal/graph/incremental.go`, with the same edits available in code and randomized tests pinning exact parity with a full recompute after every edit.

## Dimensional analysis

A formula can declare its output units in the sheet YAML (`units: "kg m/s^2"`, or several outputs as `"m/s and m/s^2"`). The `units` command parses each signature with a real unit grammar (products, quotients, integer, decimal, and fractional exponents, parentheses, SI prefixes with exact scale, and the derived units N, J, W, Pa, Hz, and their peers) into dimension vectors over the seven SI base dimensions plus plane angle. Angle is explicit, so angular frequency in rad/s is not frequency in Hz, while torque in N m and energy in J share a dimension and are grouped together, which is exactly the coincidence dimensional analysis cannot resolve. The decibel parses only standing alone, as the logarithmic ratio it is. A signature that does not parse, including prose such as "velocity is fast", fails the command naming its formula, and the catalog audit holds the shipped sheets to the same parser.

```sh
./formulaforge units phy131
./formulaforge units ./my-course.yaml --json
./formulaforge units --expr N --expr "kg m/s^2" --expr "rad/s" --expr Hz
```

## Technical design

A formula can declare one or more derivation paths. Every prerequisite in a path is required; satisfying any alternative path is sufficient. The graph also stores the union of prerequisites for structural topology and leverage. This distinction keeps structural reach and immediate derivability clearly separate for every formula. Conceptual prerequisites are stored separately from derivation paths, so a helpful study hint never grants derivability on its own.

```mermaid
flowchart LR
  N0["YAML and LaTeX sheets"] --> N1["Validated derivation paths"]
  N1["Validated derivation paths"] --> N2["Structural DAG"]
  N1["Validated derivation paths"] --> N3["Derivation closure"]
  N2["Structural DAG"] --> N4["Leverage and study order"]
  N3["Derivation closure"] --> N5["Target search and coverage"]
```

## Evaluation protocol

Full-sheet and target-set questions each get a dedicated approach. A full-sheet memorize set is based on roots outside prior knowledge. The target-set solver uses exact branch and bound. The dashboard coverage curve follows a greedy sequence, and its closure calculation respects derivation semantics throughout.

![The eight dashboard source sheets](docs/results.png)

The dashboard is an exploration tool for authored mathematical relationships: its scope is the formulas and dependencies in the eight source sheets.

## Code and data

`internal/models/` loads embedded sheets. `internal/graph/` owns dependency semantics and graph algorithms. `internal/units/` owns dimensional analysis of declared unit signatures. `internal/search/` handles search. `internal/dashboard/` generates the HTML output.


## Package

Run formulaforge from the published container image `ghcr.io/faiyazenayet/formulaforge` or download a prebuilt cross-platform binary from the [`v1.5.0` release](https://github.com/FaiyazEnayet/formulaforge/releases/tag/v1.5.0).

```sh
docker pull ghcr.io/faiyazenayet/formulaforge:latest
docker run --rm ghcr.io/faiyazenayet/formulaforge:latest --help
```

Read the full [package manual](PACKAGE.md) for registry authentication, platform downloads, checksums, and source builds.

## Limitations

- Derivability follows the derivation paths: a structural descendant becomes derivable once a full path of prerequisites is satisfied.
- For dense target searches, a time or node budget keeps response times predictable.
- The PDF export provides a reading copy, and the LaTeX export provides typeset mathematics.

## License

[MIT](LICENSE). Third-party datasets, libraries and fonts retain their own terms.
