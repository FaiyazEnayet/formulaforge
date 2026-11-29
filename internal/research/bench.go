package research

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FaiyazEnayet/formulaforge/internal/graph"
)

// SchemaVersion is the canonical result schema version. Bump it
// only when a field meaning changes; readers must reject unknown
// versions rather than guess.
const SchemaVersion = "formulaforge-bench/1"

// DefaultRepetitions is the minimum independent repetitions per
// benchmark cell, per the manager numeric check.
const DefaultRepetitions = 5

// Operations measured in every cell.
const (
	OpClosure        = "closure"
	OpCoverageCurve  = "coverage-curve"
	OpMinMemorizeFor = "min-memorize-for"
)

// Config controls one benchmark run. The defaults are the
// predeclared profile: 5 repetitions, two seeded instances per
// family, the solver node budgets below.
type Config struct {
	Repetitions           int
	Seeds                 []int64
	Commit                string
	SolverNodeBudget      int
	AdversarialNodeBudget int
}

// DefaultConfig returns the predeclared profile.
func DefaultConfig() Config {
	return Config{
		Repetitions:           DefaultRepetitions,
		Seeds:                 []int64{14001, 14002},
		Commit:                "unknown",
		SolverNodeBudget:      5000,
		AdversarialNodeBudget: 500,
	}
}

// MachineInfo annotates a run with transparent machine
// specifications. CPUModel and MemTotalBytes are best effort and
// stay empty or zero where the platform does not expose them.
type MachineInfo struct {
	GOOS          string `json:"goos"`
	GOARCH        string `json:"goarch"`
	NumCPU        int    `json:"num_cpu"`
	GoVersion     string `json:"go_version"`
	CPUModel      string `json:"cpu_model"`
	MemTotalBytes uint64 `json:"mem_total_bytes"`
	Hostname      string `json:"hostname"`
}

// CollectMachineInfo reads the current machine specifications.
func CollectMachineInfo() MachineInfo {
	info := MachineInfo{
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		NumCPU:    runtime.NumCPU(),
		GoVersion: runtime.Version(),
	}
	if host, err := os.Hostname(); err == nil {
		info.Hostname = host
	}
	if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "model name") {
				if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
					info.CPUModel = strings.TrimSpace(parts[1])
					break
				}
			}
		}
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
						info.MemTotalBytes = kb * 1024
					}
				}
				break
			}
		}
	}
	return info
}

// RepResult is one measured repetition of one benchmark cell.
// Every repetition carries its own timestamp and seed, so a missing
// value is detectable per row rather than per file.
type RepResult struct {
	Rep            int    `json:"rep"`
	Phase          string `json:"phase"` // "cold" or "warm"
	Timestamp      string `json:"timestamp"`
	Seed           int64  `json:"seed"`
	WallNS         int64  `json:"wall_ns"`
	BytesPerOp     int64  `json:"bytes_per_op"`
	AllocsPerOp    int64  `json:"allocs_per_op"`
	Expansions     int    `json:"expansions"`
	PeakAllocBytes uint64 `json:"peak_alloc_bytes"`
	Timeout        bool   `json:"timeout"`
}

// CellResult is one benchmark cell: one family, one operation, one
// seeded instance, with separate cold and warm repetitions.
// Correctness is one of "verified" (closure and curve cells),
// "verified-optimal" (solver cell whose optimum matches exhaustive
// enumeration), or "verified-feasible" (solver cell whose returned
// set derives every target under the independent closure, with the
// optimum not independently confirmed, for example when the search
// stopped on its node budget).
type CellResult struct {
	Family            string      `json:"family"`
	Operation         string      `json:"operation"`
	N                 int         `json:"n"`
	Seed              int64       `json:"seed"`
	InstanceSHA256    string      `json:"instance_sha256"`
	Targets           []string    `json:"targets"`
	Prior             []string    `json:"prior"`
	Known             []string    `json:"known"`
	Repetitions       int         `json:"repetitions"`
	Correctness       string      `json:"correctness"`
	CorrectnessDetail string      `json:"correctness_detail"`
	OptimalObjective  *int        `json:"optimal_objective,omitempty"`
	TimeoutFraction   float64     `json:"timeout_fraction"`
	Cold              []RepResult `json:"cold"`
	Warm              []RepResult `json:"warm"`
}

// RunResult is one full benchmark run: the schema, the generation
// timestamp, the commit measured, the machine specifications, and
// every cell.
type RunResult struct {
	Schema      string       `json:"schema"`
	GeneratedAt string       `json:"generated_at"`
	Commit      string       `json:"commit"`
	Machine     MachineInfo  `json:"machine"`
	Cells       []CellResult `json:"cells"`
}

// cellN returns the instance size for a cell: 28 nodes for closure
// and curve cells, 12 for solver cells, 15 for the adversarial
// solver cell (five disjoint OR triples, run under its tighter
// budget and still small enough for exhaustive verification).
func cellN(family Family, operation string) int {
	if operation == OpMinMemorizeFor {
		if family == FamilyAdversarialTargets {
			return 15
		}
		return 12
	}
	return 28
}

// solverBudget returns the node budget for a solver cell.
func (cfg Config) solverBudget(family Family) int {
	if family == FamilyAdversarialTargets {
		return cfg.AdversarialNodeBudget
	}
	return cfg.SolverNodeBudget
}

// Run executes the full predeclared profile: every family, every
// operation, every configured seed, with separate cold and warm
// repetitions. It returns an error when any cell fails its
// independent correctness check or when repetitions of a cell
// disagree, so a bad run fails loudly instead of writing a profile
// that looks measured.
func Run(cfg Config) (*RunResult, error) {
	if cfg.Repetitions < DefaultRepetitions {
		return nil, fmt.Errorf("repetitions = %d, want at least %d", cfg.Repetitions, DefaultRepetitions)
	}
	if len(cfg.Seeds) == 0 {
		return nil, fmt.Errorf("no instance seeds configured")
	}
	run := &RunResult{
		Schema:      SchemaVersion,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Commit:      cfg.Commit,
		Machine:     CollectMachineInfo(),
	}
	operations := []string{OpClosure, OpCoverageCurve, OpMinMemorizeFor}
	for _, family := range AllFamilies() {
		for _, operation := range operations {
			for _, seed := range cfg.Seeds {
				cell, err := runCell(cfg, family, operation, seed)
				if err != nil {
					return nil, err
				}
				run.Cells = append(run.Cells, *cell)
			}
		}
	}
	return run, nil
}

// runCell measures one benchmark cell.
func runCell(cfg Config, family Family, operation string, seed int64) (*CellResult, error) {
	n := cellN(family, operation)
	inst, err := BuildInstance(family, seed, n)
	if err != nil {
		return nil, err
	}
	cell := &CellResult{
		Family:         family.String(),
		Operation:      operation,
		N:              n,
		Seed:           seed,
		InstanceSHA256: inst.SHA256,
		Targets:        inst.Targets,
		Prior:          inst.Prior,
		Known:          inst.Known,
		Repetitions:    cfg.Repetitions,
	}
	// Correctness is checked once per instance against the
	// independent oracles; repetitions then check determinism.
	detail, objective, err := checkCell(cfg, inst, operation)
	if err != nil {
		return nil, fmt.Errorf("cell %s/%s seed %d: %w", family, operation, seed, err)
	}
	cell.Correctness, cell.CorrectnessDetail = detail.correctness, detail.detail
	cell.OptimalObjective = objective

	// Cold repetitions: a freshly built graph per repetition, so
	// the first call on new state is measured on its own.
	signatures := make([]string, 0, cfg.Repetitions*2)
	for r := 0; r < cfg.Repetitions; r++ {
		fresh, err := BuildInstance(family, seed, n)
		if err != nil {
			return nil, err
		}
		rep, sig, err := measureRep(cfg, fresh, operation, r, "cold")
		if err != nil {
			return nil, fmt.Errorf("cell %s/%s seed %d cold rep %d: %w", family, operation, seed, r, err)
		}
		cell.Cold = append(cell.Cold, rep)
		signatures = append(signatures, sig)
	}
	// Warm repetitions: the same graph reused, so later calls on
	// warm state are measured separately from the cold ones.
	for r := 0; r < cfg.Repetitions; r++ {
		rep, sig, err := measureRep(cfg, inst, operation, r, "warm")
		if err != nil {
			return nil, fmt.Errorf("cell %s/%s seed %d warm rep %d: %w", family, operation, seed, r, err)
		}
		cell.Warm = append(cell.Warm, rep)
		signatures = append(signatures, sig)
	}
	timeouts := 0
	for _, rep := range append(append([]RepResult{}, cell.Cold...), cell.Warm...) {
		if rep.Timeout {
			timeouts++
		}
	}
	cell.TimeoutFraction = float64(timeouts) / float64(len(cell.Cold)+len(cell.Warm))
	// Repetitions of a cell must agree on the answer: the same
	// closure, the same curve, the same solver set. A timing run
	// that disagrees is a defect, not noise.
	for _, sig := range signatures[1:] {
		if sig != signatures[0] {
			return nil, fmt.Errorf("cell %s/%s seed %d: repetition answers differ", family, operation, seed)
		}
	}
	return cell, nil
}

type cellCheck struct {
	correctness string
	detail      string
}

// checkCell verifies one cell against the independent oracles and
// returns its correctness label, a detail string, and the optimal
// objective for solver cells (nil otherwise).
func checkCell(cfg Config, inst *Instance, operation string) (cellCheck, *int, error) {
	g := inst.Graph
	switch operation {
	case OpClosure:
		known := map[string]bool{}
		for _, id := range inst.Known {
			known[id] = true
		}
		prod := g.Closure(known)
		ind := independentClosure(g, known)
		if fmt.Sprint(sortedKeys(prod)) != fmt.Sprint(sortedKeys(ind)) {
			return cellCheck{}, nil, fmt.Errorf("closure mismatch: production %v, independent %v", sortedKeys(prod), sortedKeys(ind))
		}
		return cellCheck{
			correctness: "verified",
			detail:      fmt.Sprintf("closure matches independent rescan fixpoint on %d nodes", len(g.Nodes)),
		}, nil, nil
	case OpCoverageCurve:
		prod := g.CoverageCurve()
		ind := independentCoverageCurve(g)
		if fmt.Sprint(prod) != fmt.Sprint(ind) {
			return cellCheck{}, nil, fmt.Errorf("coverage curve mismatch: production %v, independent %v", prod, ind)
		}
		return cellCheck{
			correctness: "verified",
			detail:      fmt.Sprintf("curve matches independent greedy replay on %d nodes (%d points)", len(g.Nodes), len(prod)),
		}, nil, nil
	case OpMinMemorizeFor:
		budget := graph.SearchBudget{MaxNodes: cfg.solverBudget(inst.Family)}
		res, err := g.MinMemorizeForBounded(context.Background(), inst.Targets, inst.Prior, budget)
		if err != nil {
			return cellCheck{}, nil, err
		}
		known := map[string]bool{}
		for _, p := range inst.Prior {
			known[p] = true
		}
		for _, m := range res.Set {
			known[m] = true
		}
		closed := independentClosure(g, known)
		for _, t := range inst.Targets {
			if !closed[t] {
				return cellCheck{}, nil, fmt.Errorf("solver set %v does not derive target %s under the independent closure", res.Set, t)
			}
		}
		objective := len(res.Set)
		if res.Exact && len(g.Nodes) <= 16 {
			oracle, err := independentBruteMinFor(g, inst.Targets, inst.Prior)
			if err != nil {
				return cellCheck{}, nil, err
			}
			if len(oracle) != objective {
				return cellCheck{}, nil, fmt.Errorf("solver optimum size %d, exhaustive optimum size %d", objective, len(oracle))
			}
			return cellCheck{
				correctness: "verified-optimal",
				detail:      fmt.Sprintf("optimum %d verified against exhaustive enumeration", objective),
			}, &objective, nil
		}
		if res.Exact {
			return cellCheck{
				correctness: "verified-feasible",
				detail:      fmt.Sprintf("exact search returned feasible set of size %d; optimum not independently confirmed above 16 nodes", objective),
			}, &objective, nil
		}
		return cellCheck{
			correctness: "verified-feasible",
			detail:      fmt.Sprintf("budget-exhausted search returned feasible incumbent of size %d; bounds [%d, %d]", objective, res.LowerBound, res.UpperBound),
		}, &objective, nil
	}
	return cellCheck{}, nil, fmt.Errorf("unknown operation %q", operation)
}

// measureRep measures one repetition of one operation on an
// instance, returning the measurement and a result signature: the
// sorted closure, the full curve, or the sorted solver set, so the
// caller can check that repetitions agree on the answer.
// Allocations come from the runtime memory statistics around the
// call; wall time covers the operation call only, not the graph
// build. PeakAllocBytes is the sampled heap allocation after the
// call, not a true peak.
func measureRep(cfg Config, inst *Instance, operation string, rep int, phase string) (RepResult, string, error) {
	g := inst.Graph
	// The known set is fixed per instance, so it is built once
	// outside the timed region: the measurement covers the
	// operation, not the setup.
	known := map[string]bool{}
	for _, id := range inst.Known {
		known[id] = true
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	var expansions int
	var timeout bool
	var signature string
	switch operation {
	case OpClosure:
		closed, firings := g.ClosureCounted(known)
		expansions = firings
		signature = fmt.Sprint(sortedKeys(closed))
	case OpCoverageCurve:
		curve, calls := g.CoverageCurveCounted()
		expansions = calls
		signature = fmt.Sprint(curve)
	case OpMinMemorizeFor:
		budget := graph.SearchBudget{MaxNodes: cfg.solverBudget(inst.Family)}
		res, err := g.MinMemorizeForBounded(context.Background(), inst.Targets, inst.Prior, budget)
		if err != nil {
			return RepResult{}, "", err
		}
		expansions = res.NodesVisited
		timeout = res.BudgetExhausted
		set := append([]string{}, res.Set...)
		sort.Strings(set)
		signature = fmt.Sprint(set)
	default:
		return RepResult{}, "", fmt.Errorf("unknown operation %q", operation)
	}
	wall := time.Since(start)
	runtime.ReadMemStats(&after)
	return RepResult{
		Rep:            rep,
		Phase:          phase,
		Timestamp:      time.Now().UTC().Format(time.RFC3339Nano),
		Seed:           inst.Seed,
		WallNS:         wall.Nanoseconds(),
		BytesPerOp:     int64(after.TotalAlloc - before.TotalAlloc),
		AllocsPerOp:    int64(after.Mallocs - before.Mallocs),
		Expansions:     expansions,
		PeakAllocBytes: after.Alloc,
		Timeout:        timeout,
	}, signature, nil
}

// sortedKeys returns the sorted ids in a known set.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Validate checks a run against the schema: version, timestamps,
// seeds, repetition counts, instance SHAs, correctness labels,
// and timeout fractions. It rejects anything incomplete rather
// than letting a partial profile pass as measured.
func Validate(run *RunResult) error {
	if run == nil {
		return fmt.Errorf("nil run")
	}
	if run.Schema != SchemaVersion {
		return fmt.Errorf("schema = %q, want %q", run.Schema, SchemaVersion)
	}
	if run.GeneratedAt == "" {
		return fmt.Errorf("missing generated_at timestamp")
	}
	if _, err := time.Parse(time.RFC3339Nano, run.GeneratedAt); err != nil {
		return fmt.Errorf("generated_at %q is not RFC3339: %v", run.GeneratedAt, err)
	}
	if run.Commit == "" {
		return fmt.Errorf("missing commit")
	}
	if run.Machine.GOOS == "" || run.Machine.GOARCH == "" || run.Machine.NumCPU <= 0 || run.Machine.GoVersion == "" {
		return fmt.Errorf("incomplete machine info: %+v", run.Machine)
	}
	if len(run.Cells) == 0 {
		return fmt.Errorf("no cells")
	}
	for _, cell := range run.Cells {
		if cell.Family == "" {
			return fmt.Errorf("cell missing family")
		}
		switch cell.Operation {
		case OpClosure, OpCoverageCurve, OpMinMemorizeFor:
		default:
			return fmt.Errorf("cell %s: unknown operation %q", cell.Family, cell.Operation)
		}
		if cell.N <= 0 {
			return fmt.Errorf("cell %s/%s: n = %d", cell.Family, cell.Operation, cell.N)
		}
		if cell.Operation == OpClosure && len(cell.Known) == 0 {
			return fmt.Errorf("cell %s/%s: missing known set", cell.Family, cell.Operation)
		}
		if len(cell.InstanceSHA256) != 64 {
			return fmt.Errorf("cell %s/%s: instance SHA %q is not 64 hex chars", cell.Family, cell.Operation, cell.InstanceSHA256)
		}
		if cell.Repetitions < DefaultRepetitions {
			return fmt.Errorf("cell %s/%s: repetitions = %d, want at least %d", cell.Family, cell.Operation, cell.Repetitions, DefaultRepetitions)
		}
		if len(cell.Cold) < DefaultRepetitions || len(cell.Warm) < DefaultRepetitions {
			return fmt.Errorf("cell %s/%s: cold = %d warm = %d reps, want at least %d each", cell.Family, cell.Operation, len(cell.Cold), len(cell.Warm), DefaultRepetitions)
		}
		if cell.Correctness == "" {
			return fmt.Errorf("cell %s/%s: missing correctness status", cell.Family, cell.Operation)
		}
		if cell.Operation == OpMinMemorizeFor && cell.OptimalObjective == nil {
			return fmt.Errorf("cell %s/%s: missing optimal objective", cell.Family, cell.Operation)
		}
		if cell.TimeoutFraction < 0 || cell.TimeoutFraction > 1 {
			return fmt.Errorf("cell %s/%s: timeout fraction %v outside [0, 1]", cell.Family, cell.Operation, cell.TimeoutFraction)
		}
		for _, phase := range [][]RepResult{cell.Cold, cell.Warm} {
			for _, rep := range phase {
				if rep.Timestamp == "" {
					return fmt.Errorf("cell %s/%s rep %d %s: missing timestamp", cell.Family, cell.Operation, rep.Rep, rep.Phase)
				}
				if _, err := time.Parse(time.RFC3339Nano, rep.Timestamp); err != nil {
					return fmt.Errorf("cell %s/%s rep %d %s: timestamp %q is not RFC3339: %v", cell.Family, cell.Operation, rep.Rep, rep.Phase, rep.Timestamp, err)
				}
				if rep.Seed != cell.Seed {
					return fmt.Errorf("cell %s/%s rep %d %s: seed = %d, want cell seed %d", cell.Family, cell.Operation, rep.Rep, rep.Phase, rep.Seed, cell.Seed)
				}
				if rep.WallNS < 0 || rep.BytesPerOp < 0 || rep.AllocsPerOp < 0 || rep.Expansions < 0 {
					return fmt.Errorf("cell %s/%s rep %d %s: negative measurement %+v", cell.Family, cell.Operation, rep.Rep, rep.Phase, rep)
				}
				if rep.Phase != "cold" && rep.Phase != "warm" {
					return fmt.Errorf("cell %s/%s rep %d: unknown phase %q", cell.Family, cell.Operation, rep.Rep, rep.Phase)
				}
			}
		}
	}
	return nil
}

// WriteJSON writes the canonical JSON result file.
func WriteJSON(path string, run *RunResult) error {
	raw, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0644)
}

// csvHeader is the shared column order for the CSV artifacts.
var csvHeader = []string{
	"schema_version", "generated_at", "commit", "goos", "goarch", "num_cpu",
	"go_version", "cpu_model", "family", "operation", "n", "seed",
	"instance_sha256", "phase", "rep", "timestamp", "wall_ns",
	"bytes_per_op", "allocs_per_op", "expansions", "peak_alloc_bytes",
	"timeout", "correctness", "optimal_objective", "known",
}

// WriteCSV writes one row per repetition: the full result table.
func WriteCSV(path string, run *RunResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write(csvHeader); err != nil {
		return err
	}
	for _, cell := range run.Cells {
		for _, phase := range [][]RepResult{cell.Cold, cell.Warm} {
			for _, rep := range phase {
				optimal := ""
				if cell.OptimalObjective != nil {
					optimal = strconv.Itoa(*cell.OptimalObjective)
				}
				row := []string{
					run.Schema, run.GeneratedAt, run.Commit,
					run.Machine.GOOS, run.Machine.GOARCH, strconv.Itoa(run.Machine.NumCPU),
					run.Machine.GoVersion, run.Machine.CPUModel,
					cell.Family, cell.Operation, strconv.Itoa(cell.N), strconv.FormatInt(cell.Seed, 10),
					cell.InstanceSHA256, rep.Phase, strconv.Itoa(rep.Rep), rep.Timestamp,
					strconv.FormatInt(rep.WallNS, 10), strconv.FormatInt(rep.BytesPerOp, 10),
					strconv.FormatInt(rep.AllocsPerOp, 10), strconv.Itoa(rep.Expansions),
					strconv.FormatUint(rep.PeakAllocBytes, 10), strconv.FormatBool(rep.Timeout),
					cell.Correctness, optimal, strings.Join(cell.Known, ";"),
				}
				if err := w.Write(row); err != nil {
					return err
				}
			}
		}
	}
	w.Flush()
	return w.Error()
}

// WritePlotCSV writes the plot-ready long-form table: one row per
// repetition with the measurements a plotting step needs, and
// nothing else. It is data for an external plot, not a dashboard
// change: no dashboard file is read or written.
func WritePlotCSV(path string, run *RunResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write([]string{"family", "operation", "phase", "rep", "wall_ns", "bytes_per_op", "allocs_per_op", "expansions"}); err != nil {
		return err
	}
	for _, cell := range run.Cells {
		for _, phase := range [][]RepResult{cell.Cold, cell.Warm} {
			for _, rep := range phase {
				row := []string{
					cell.Family, cell.Operation, rep.Phase, strconv.Itoa(rep.Rep),
					strconv.FormatInt(rep.WallNS, 10), strconv.FormatInt(rep.BytesPerOp, 10),
					strconv.FormatInt(rep.AllocsPerOp, 10), strconv.Itoa(rep.Expansions),
				}
				if err := w.Write(row); err != nil {
					return err
				}
			}
		}
	}
	w.Flush()
	return w.Error()
}
