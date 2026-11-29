// Stage 3 FF-14 fixtures: performance observability and experiment
// runner.
//
// Before this change there was no saved, reproducible performance
// profile across graph families, allocations, branch expansions, or
// worst-case instances. Timing claims came from one-off runs, so
// nothing could be compared across changes. This test pins the
// harness that replaces them:
//
//   - Six predeclared graph families with seeded generation and
//     fixed target and prior distributions: sparse chains, dense
//     AND, multiple alternative OR paths, high shared
//     intermediates, disconnected components, adversarial broad
//     target sets.
//   - Every benchmark cell runs at least 5 independent repetitions,
//     split into separate warm and cold timing.
//   - Every reported timestamp and seed is present (0 missing).
//   - The instance SHA and the optimal objective are identical
//     across runs of the same cell.
//   - Correctness is checked independently of the production code:
//     closures against a rescan fixpoint written from the
//     semantics, solver optima against exhaustive subset
//     enumeration, curves against an independent greedy replay.
//   - Results use a canonical JSON/CSV schema with machine,
//     hardware, Go version, and commit annotations, plus a
//     plot-ready long-form CSV. No dashboard code is touched.
package research

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
)

func TestStage3Formulaforge14(t *testing.T) {
	cfg := DefaultConfig()
	run, err := Run(cfg)
	if err != nil {
		t.Fatalf("benchmark run failed: %v", err)
	}
	if err := Validate(run); err != nil {
		t.Fatalf("run failed schema validation: %v", err)
	}

	// Six families times three operations times two seeded instances
	// is the full cell set.
	wantCells := len(AllFamilies()) * 3 * len(cfg.Seeds)
	if len(run.Cells) != wantCells {
		t.Fatalf("cells = %d, want %d", len(run.Cells), wantCells)
	}

	totalReps := 0
	for _, cell := range run.Cells {
		if cell.Repetitions < 5 {
			t.Errorf("cell %s/%s: repetitions = %d, want at least 5", cell.Family, cell.Operation, cell.Repetitions)
		}
		if len(cell.Cold) != 5 || len(cell.Warm) != 5 {
			t.Errorf("cell %s/%s: cold = %d warm = %d reps, want 5 and 5", cell.Family, cell.Operation, len(cell.Cold), len(cell.Warm))
		}
		if cell.InstanceSHA256 == "" {
			t.Errorf("cell %s/%s: missing instance SHA", cell.Family, cell.Operation)
		}
		if cell.TimeoutFraction < 0 || cell.TimeoutFraction > 1 {
			t.Errorf("cell %s/%s: timeout fraction %v outside [0, 1]", cell.Family, cell.Operation, cell.TimeoutFraction)
		}
		if cell.Operation == "closure" && len(cell.Known) != cell.N/2 {
			t.Errorf("cell %s/%s: known set = %d ids, want first half (%d)", cell.Family, cell.Operation, len(cell.Known), cell.N/2)
		}
		switch cell.Operation {
		case "closure", "coverage-curve":
			if cell.Correctness != "verified" {
				t.Errorf("cell %s/%s: correctness = %q, want verified (%s)", cell.Family, cell.Operation, cell.Correctness, cell.CorrectnessDetail)
			}
		case "min-memorize-for":
			if cell.Correctness != "verified-optimal" && cell.Correctness != "verified-feasible" {
				t.Errorf("cell %s/%s: correctness = %q, want verified-optimal or verified-feasible (%s)", cell.Family, cell.Operation, cell.Correctness, cell.CorrectnessDetail)
			}
			if cell.OptimalObjective == nil {
				t.Errorf("cell %s/%s: missing optimal objective", cell.Family, cell.Operation)
			}
		default:
			t.Errorf("cell %s/%s: unknown operation %q", cell.Family, cell.Operation, cell.Operation)
		}
		// Every reported timestamp and seed must be present:
		// zero missing across the whole run.
		missing := 0
		for _, phase := range [][]RepResult{cell.Cold, cell.Warm} {
			for _, rep := range phase {
				totalReps++
				if rep.Timestamp == "" {
					missing++
				}
				if rep.Seed != cell.Seed {
					t.Errorf("cell %s/%s rep %d %s: seed = %d, want cell seed %d", cell.Family, cell.Operation, rep.Rep, rep.Phase, rep.Seed, cell.Seed)
				}
				if rep.WallNS < 0 || rep.BytesPerOp < 0 || rep.AllocsPerOp < 0 || rep.Expansions < 0 {
					t.Errorf("cell %s/%s rep %d %s: negative measurement %+v", cell.Family, cell.Operation, rep.Rep, rep.Phase, rep)
				}
			}
		}
		if missing != 0 {
			t.Errorf("cell %s/%s: %d reps missing a timestamp", cell.Family, cell.Operation, missing)
		}
	}
	if totalReps != wantCells*10 {
		t.Errorf("total reps = %d, want %d", totalReps, wantCells*10)
	}

	// The run is deterministic: a second run reproduces the same
	// instance SHA and the same optimal objective in every cell.
	again, err := Run(cfg)
	if err != nil {
		t.Fatalf("second benchmark run failed: %v", err)
	}
	if len(again.Cells) != len(run.Cells) {
		t.Fatalf("second run cells = %d, want %d", len(again.Cells), len(run.Cells))
	}
	for i, cell := range run.Cells {
		other := again.Cells[i]
		if cell.Family != other.Family || cell.Operation != other.Operation || cell.Seed != other.Seed {
			t.Fatalf("second run cell %d is %s/%s seed %d, want %s/%s seed %d", i, other.Family, other.Operation, other.Seed, cell.Family, cell.Operation, cell.Seed)
		}
		if cell.InstanceSHA256 != other.InstanceSHA256 {
			t.Errorf("cell %s/%s: instance SHA changed across runs: %s vs %s", cell.Family, cell.Operation, cell.InstanceSHA256, other.InstanceSHA256)
		}
		if (cell.OptimalObjective == nil) != (other.OptimalObjective == nil) {
			t.Errorf("cell %s/%s: optimal objective presence changed across runs", cell.Family, cell.Operation)
		} else if cell.OptimalObjective != nil && *cell.OptimalObjective != *other.OptimalObjective {
			t.Errorf("cell %s/%s: optimal objective changed across runs: %d vs %d", cell.Family, cell.Operation, *cell.OptimalObjective, *other.OptimalObjective)
		}
	}

	// JSON round trip: the schema survives marshal and unmarshal
	// with the same cells, and still validates.
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatalf("marshal run: %v", err)
	}
	var decoded RunResult
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal run: %v", err)
	}
	if err := Validate(&decoded); err != nil {
		t.Fatalf("decoded run failed schema validation: %v", err)
	}
	if len(decoded.Cells) != len(run.Cells) {
		t.Errorf("decoded cells = %d, want %d", len(decoded.Cells), len(run.Cells))
	}
	if decoded.Schema != SchemaVersion || decoded.Commit != run.Commit {
		t.Errorf("decoded schema/commit = %q/%q, want %q/%q", decoded.Schema, decoded.Commit, SchemaVersion, run.Commit)
	}

	// CSV and plot CSV: one row per repetition, every row carrying
	// its timestamp and seed, so nothing is silently dropped.
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "baseline-ff14.json")
	csvPath := filepath.Join(dir, "baseline-ff14.csv")
	plotPath := filepath.Join(dir, "plot-ff14.csv")
	if err := WriteJSON(jsonPath, run); err != nil {
		t.Fatalf("write JSON: %v", err)
	}
	if err := WriteCSV(csvPath, run); err != nil {
		t.Fatalf("write CSV: %v", err)
	}
	if err := WritePlotCSV(plotPath, run); err != nil {
		t.Fatalf("write plot CSV: %v", err)
	}
	for _, path := range []string{jsonPath, csvPath, plotPath} {
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			t.Errorf("artifact %s missing or empty: %v", path, err)
		}
	}
	rows := readCSV(t, csvPath)
	if len(rows) != 1+totalReps {
		t.Errorf("CSV rows = %d, want %d (header plus one per rep)", len(rows), 1+totalReps)
	}
	header := rows[0]
	tsIdx, seedIdx := indexOf(header, "timestamp"), indexOf(header, "seed")
	if tsIdx < 0 || seedIdx < 0 {
		t.Fatalf("CSV header %v lacks timestamp or seed columns", header)
	}
	for i, row := range rows[1:] {
		if row[tsIdx] == "" || row[seedIdx] == "" {
			t.Errorf("CSV row %d missing timestamp or seed: %v", i, row)
		}
	}
	plotRows := readCSV(t, plotPath)
	if len(plotRows) != 1+totalReps {
		t.Errorf("plot CSV rows = %d, want %d", len(plotRows), 1+totalReps)
	}
	for _, want := range []string{"family", "operation", "phase", "rep", "wall_ns"} {
		if indexOf(plotRows[0], want) < 0 {
			t.Errorf("plot CSV header %v lacks %q column", plotRows[0], want)
		}
	}

	// The timeout path is real: a two-node budget on an adversarial
	// instance must exhaust and report itself as timed out rather
	// than as an exact result. The instance needs far more than
	// two branch nodes: five disjoint OR triples, one memorization
	// each, with nothing shared between them.
	inst, err := BuildInstance(FamilyAdversarialTargets, 14001, 15)
	if err != nil {
		t.Fatalf("build adversarial instance: %v", err)
	}
	g := inst.Graph
	res, err := g.MinMemorizeForBounded(t.Context(), inst.Targets, inst.Prior, graph.SearchBudget{MaxNodes: 2})
	if err != nil {
		t.Fatalf("bounded search with two-node budget: %v", err)
	}
	if !res.BudgetExhausted {
		t.Error("two-node budget must exhaust the bounded search")
	}
	if res.Exact {
		t.Error("budget-exhausted search must not report exact")
	}
	if len(res.Set) == 0 {
		t.Error("budget-exhausted search must still return a feasible incumbent")
	}
}

func TestStage3Formulaforge14SchemaValidation(t *testing.T) {
	good := &RunResult{
		Schema:      SchemaVersion,
		GeneratedAt: "2026-11-28T12:00:00Z",
		Commit:      "f33638595e20288d5ad5898636bed8b1e827b00e",
		Machine:     MachineInfo{GOOS: "linux", GOARCH: "amd64", NumCPU: 2, GoVersion: "go1.24.0"},
		Cells: []CellResult{
			{
				Family: "sparse-chain", Operation: "closure", N: 28, Seed: 14001,
				InstanceSHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				Known:          []string{"n00", "n01", "n02", "n03", "n04", "n05", "n06", "n07", "n08", "n09", "n10", "n11", "n12", "n13"},
				Repetitions:    5, Correctness: "verified",
				Cold: []RepResult{
					{Rep: 0, Phase: "cold", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 100},
					{Rep: 1, Phase: "cold", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 100},
					{Rep: 2, Phase: "cold", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 100},
					{Rep: 3, Phase: "cold", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 100},
					{Rep: 4, Phase: "cold", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 100},
				},
				Warm: []RepResult{
					{Rep: 0, Phase: "warm", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 90},
					{Rep: 1, Phase: "warm", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 90},
					{Rep: 2, Phase: "warm", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 90},
					{Rep: 3, Phase: "warm", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 90},
					{Rep: 4, Phase: "warm", Timestamp: "2026-11-28T12:00:00Z", Seed: 14001, WallNS: 90},
				},
			},
		},
	}
	if err := Validate(good); err != nil {
		t.Errorf("hand-built valid run must validate: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*RunResult)
	}{
		{"wrong schema", func(r *RunResult) { r.Schema = "other/1" }},
		{"missing timestamp", func(r *RunResult) { r.GeneratedAt = "" }},
		{"missing commit", func(r *RunResult) { r.Commit = "" }},
		{"missing machine", func(r *RunResult) { r.Machine = MachineInfo{} }},
		{"no cells", func(r *RunResult) { r.Cells = nil }},
		{"missing instance SHA", func(r *RunResult) { r.Cells[0].InstanceSHA256 = "" }},
		{"missing correctness", func(r *RunResult) { r.Cells[0].Correctness = "" }},
		{"too few cold reps", func(r *RunResult) { r.Cells[0].Cold = r.Cells[0].Cold[:4] }},
		{"too few warm reps", func(r *RunResult) { r.Cells[0].Warm = r.Cells[0].Warm[:4] }},
		{"rep missing timestamp", func(r *RunResult) { r.Cells[0].Cold[0].Timestamp = "" }},
		{"rep wrong seed", func(r *RunResult) { r.Cells[0].Cold[0].Seed = 999 }},
		{"rep negative wall time", func(r *RunResult) { r.Cells[0].Cold[0].WallNS = -1 }},
		{"timeout fraction out of range", func(r *RunResult) { r.Cells[0].TimeoutFraction = 1.5 }},
	}
	for _, tc := range cases {
		bad := *good
		bad.Cells = append([]CellResult{}, good.Cells...)
		bad.Cells[0] = good.Cells[0]
		bad.Cells[0].Cold = append([]RepResult{}, good.Cells[0].Cold...)
		bad.Cells[0].Warm = append([]RepResult{}, good.Cells[0].Warm...)
		tc.mut(&bad)
		if err := Validate(&bad); err == nil {
			t.Errorf("case %q must fail validation", tc.name)
		}
	}
}

func TestStage3Formulaforge14FamiliesAreDistinct(t *testing.T) {
	// The six predeclared families must actually differ in shape:
	// a chain is a chain, a disconnected graph has components, an
	// adversarial target set covers the whole graph.
	seen := map[string]bool{}
	for _, family := range AllFamilies() {
		inst, err := BuildInstance(family, 14001, 12)
		if err != nil {
			t.Fatalf("family %s: %v", family, err)
		}
		if seen[inst.SHA256] {
			t.Errorf("family %s shares an instance SHA with another family", family)
		}
		seen[inst.SHA256] = true
		if got := inst.Graph.AssertAcyclic(); got != nil {
			t.Errorf("family %s: %v", family, got)
		}
		switch family {
		case FamilySparseChain:
			for _, paths := range inst.Graph.Paths {
				if len(paths) > 1 {
					t.Errorf("sparse chain: node has %d paths, want at most 1", len(paths))
				}
				for _, p := range paths {
					if len(p) > 1 {
						t.Errorf("sparse chain: path %v has %d members, want at most 1", p, len(p))
					}
				}
			}
		case FamilyDisconnected:
			if n := countComponents(inst.Graph); n < 2 {
				t.Errorf("disconnected family: %d components, want at least 2", n)
			}
		case FamilyAdversarialTargets:
			if len(inst.Targets) != len(inst.Graph.Nodes) {
				t.Errorf("adversarial family: %d targets for %d nodes, want all nodes", len(inst.Targets), len(inst.Graph.Nodes))
			}
			if len(inst.Prior) != 0 {
				t.Errorf("adversarial family: prior %v, want empty", inst.Prior)
			}
		}
	}
}

func TestStage3Formulaforge14InstanceSHAIsStable(t *testing.T) {
	// Same family and seed, built twice, must hash identically;
	// a different seed must hash differently.
	a, err := BuildInstance(FamilyDenseAND, 14001, 12)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildInstance(FamilyDenseAND, 14001, 12)
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != b.SHA256 {
		t.Errorf("same seed built twice: SHA %s vs %s", a.SHA256, b.SHA256)
	}
	c, err := BuildInstance(FamilyDenseAND, 14002, 12)
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 == c.SHA256 {
		t.Error("different seeds must hash differently")
	}
	if len(a.SHA256) != 64 {
		t.Errorf("SHA length = %d, want 64 hex chars", len(a.SHA256))
	}
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func indexOf(row []string, want string) int {
	for i, v := range row {
		if v == want {
			return i
		}
	}
	return -1
}

// countComponents counts disconnected components over the union of
// derivation paths, independently of how the instance was built.
func countComponents(g *graph.Graph) int {
	parent := map[string]string{}
	for _, n := range g.Nodes {
		parent[n] = n
	}
	var find func(string) string
	find = func(x string) string {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, n := range g.Nodes {
		for _, p := range g.Paths[n] {
			for _, m := range p {
				if _, ok := parent[m]; ok {
					ra, rb := find(n), find(m)
					if ra != rb {
						parent[ra] = rb
					}
				}
			}
		}
	}
	roots := map[string]bool{}
	for _, n := range g.Nodes {
		roots[find(n)] = true
	}
	return len(roots)
}
