package attempts

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var ff15Base = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func ff15Attempt(minutes int, formula string, correct bool, session string) Attempt {
	latency := int64(1500 + minutes)
	return NewAttempt(formula, ff15Base.Add(time.Duration(minutes)*time.Minute),
		ItemDerive, correct, &latency, SelfReportNone, session)
}

// TestStage3Formulaforge15Part1NoTelemetryBeforeOptIn pins the
// privacy floor: before explicit opt-in, recording is refused and
// zero telemetry files exist. Reading, exporting, and deleting an
// untouched store are defined empty results that also create
// nothing.
func TestStage3Formulaforge15Part1NoTelemetryBeforeOptIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")
	store := Open(dir, false)
	if store.OptedIn() {
		t.Fatal("store reports opted in without explicit opt-in")
	}
	err := store.Record(ff15Attempt(0, "chain_rule", true, "anon-session-a"))
	if !errors.Is(err, ErrNotOptedIn) {
		t.Fatalf("Record before opt-in: err = %v, want ErrNotOptedIn", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store directory exists before opt-in (stat err = %v), want 0 telemetry files", err)
	}
	list, err := store.Load()
	if err != nil || len(list) != 0 {
		t.Fatalf("Load of untouched store = %v, %v; want empty, nil", list, err)
	}
	exported, err := store.Export()
	if err != nil {
		t.Fatalf("Export of untouched store: %v", err)
	}
	if !strings.Contains(string(exported), `"attempts": []`) {
		t.Fatalf("empty export = %s, want an empty attempts list", exported)
	}
	removed, err := store.DeleteAll()
	if err != nil || removed != 0 {
		t.Fatalf("DeleteAll of untouched store = %d, %v; want 0, nil", removed, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read/export/delete created the store directory (stat err = %v)", err)
	}
}

// TestStage3Formulaforge15Part1ExportDeleteRoundTrip checks the
// numeric acceptance: deterministic export bytes regardless of
// recording order, then a delete that removes 100% of the user
// records under the documented scope and nothing outside it.
func TestStage3Formulaforge15Part1ExportDeleteRoundTrip(t *testing.T) {
	records := []Attempt{
		ff15Attempt(30, "integral_def", false, "anon-session-a"),
		ff15Attempt(0, "chain_rule", true, "anon-session-a"),
		ff15Attempt(10, "chain_rule", false, "anon-session-b"),
		ff15Attempt(20, "chain_rule", true, "anon-session-a"),
	}
	root := t.TempDir()
	dirA := filepath.Join(root, "a")
	dirB := filepath.Join(root, "b")
	storeA := Open(dirA, true)
	for _, r := range records {
		if err := storeA.Record(r); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	storeB := Open(dirB, true)
	for i := len(records) - 1; i >= 0; i-- {
		if err := storeB.Record(records[i]); err != nil {
			t.Fatalf("Record (reversed): %v", err)
		}
	}
	exportA, err := storeA.Export()
	if err != nil {
		t.Fatalf("Export A: %v", err)
	}
	exportB, err := storeB.Export()
	if err != nil {
		t.Fatalf("Export B: %v", err)
	}
	if string(exportA) != string(exportB) {
		t.Fatalf("export depends on recording order:\nA:\n%s\nB:\n%s", exportA, exportB)
	}
	again, err := storeA.Export()
	if err != nil || string(again) != string(exportA) {
		t.Fatalf("second export differs (err = %v)", err)
	}
	var doc struct {
		SchemaVersion int       `json:"schema_version"`
		Attempts      []Attempt `json:"attempts"`
	}
	if err := json.Unmarshal(exportA, &doc); err != nil {
		t.Fatalf("export is not valid JSON: %v", err)
	}
	if doc.SchemaVersion != SchemaVersion || len(doc.Attempts) != len(records) {
		t.Fatalf("export = schema %d with %d attempts, want schema %d with %d",
			doc.SchemaVersion, len(doc.Attempts), SchemaVersion, len(records))
	}
	for i := 1; i < len(doc.Attempts); i++ {
		if doc.Attempts[i].Timestamp.Before(doc.Attempts[i-1].Timestamp) {
			t.Fatalf("export not in timestamp order at %d", i)
		}
	}

	// A file outside the documented scope must survive the delete.
	outside := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Delete works after opting out again, so old records are
	// never stranded.
	removed, err := Open(dirA, false).DeleteAll()
	if err != nil {
		t.Fatalf("DeleteAll: %v", err)
	}
	if removed != len(records) {
		t.Fatalf("DeleteAll removed %d of %d records, want 100%%", removed, len(records))
	}
	if _, err := os.Stat(filepath.Join(dirA, StoreFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store file remains after delete (stat err = %v)", err)
	}
	if _, err := os.Stat(dirA); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty store directory remains after delete (stat err = %v)", err)
	}
	remaining, err := Open(dirA, false).Load()
	if err != nil || len(remaining) != 0 {
		t.Fatalf("records remain after delete: %v, %v", remaining, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("delete touched a file outside its scope: %v", err)
	}
}

// TestStage3Formulaforge15Part1Migration loads legacy schema
// version 0 records (no latency, no self-report, with and without
// an explicit version field) alongside a current record, and
// checks they migrate to "not measured" values rather than
// invented ones.
func TestStage3Formulaforge15Part1Migration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"schema_version":0,"formula_id":"chain_rule","timestamp":"2026-12-01T10:00:00Z","item_type":"derive","correct":true,"session_id":"anon-session-a"}`,
		`{"formula_id":"integral_def","timestamp":"2026-12-01T10:05:00Z","item_type":"state","correct":false,"session_id":"anon-session-a"}`,
		`{"schema_version":1,"formula_id":"chain_rule","timestamp":"2026-12-01T10:10:00Z","item_type":"order","correct":true,"latency_ms":900,"self_report":"known","session_id":"anon-session-a"}`,
	}
	if err := os.WriteFile(filepath.Join(dir, StoreFileName),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := Open(dir, false).Load()
	if err != nil {
		t.Fatalf("Load with legacy records: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("loaded %d records, want 3", len(list))
	}
	for i, a := range list {
		if a.SchemaVersion != SchemaVersion {
			t.Errorf("record %d schema_version = %d after migration, want %d", i, a.SchemaVersion, SchemaVersion)
		}
	}
	if list[0].LatencyMillis != nil || list[0].SelfReport != SelfReportNone {
		t.Errorf("legacy record migrated to latency %v, self_report %q; want nil, none",
			list[0].LatencyMillis, list[0].SelfReport)
	}
	if list[1].LatencyMillis != nil || list[1].SelfReport != SelfReportNone {
		t.Errorf("unversioned record migrated to latency %v, self_report %q; want nil, none",
			list[1].LatencyMillis, list[1].SelfReport)
	}
	if list[2].LatencyMillis == nil || *list[2].LatencyMillis != 900 || list[2].SelfReport != SelfReportKnown {
		t.Errorf("current record changed in migration: %+v", list[2])
	}
	exported, err := Open(dir, false).Export()
	if err != nil {
		t.Fatalf("Export after migration: %v", err)
	}
	if strings.Contains(string(exported), `"schema_version": 0`) {
		t.Fatalf("export still carries legacy schema:\n%s", exported)
	}
}

// TestStage3Formulaforge15Part1RejectsOutOfContractRecords checks
// that identity fields and other out-of-contract values cannot
// enter the store, on either the write path or the load path.
func TestStage3Formulaforge15Part1RejectsOutOfContractRecords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")
	store := Open(dir, true)
	bad := []Attempt{
		NewAttempt("chain_rule", ff15Base, ItemDerive, true, nil, SelfReportNone, "student@example.com"),
		NewAttempt("chain_rule", ff15Base, "essay", true, nil, SelfReportNone, "anon-session-a"),
		NewAttempt("chain rule", ff15Base, ItemDerive, true, nil, SelfReportNone, "anon-session-a"),
		NewAttempt("chain_rule", time.Time{}, ItemDerive, true, nil, SelfReportNone, "anon-session-a"),
	}
	negative := int64(-5)
	bad = append(bad, NewAttempt("chain_rule", ff15Base, ItemDerive, true, &negative, SelfReportNone, "anon-session-a"))
	for i, a := range bad {
		if err := store.Record(a); err == nil {
			t.Errorf("bad record %d recorded without error: %+v", i, a)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected records created the store (stat err = %v)", err)
	}

	stored := []string{
		`{"schema_version":1,"formula_id":"chain_rule","timestamp":"2026-12-01T10:00:00Z","item_type":"derive","correct":true,"self_report":"none","session_id":"anon-session-a","name":"A Student"}`,
		`{"schema_version":2,"formula_id":"chain_rule","timestamp":"2026-12-01T10:00:00Z","item_type":"derive","correct":true,"self_report":"none","session_id":"anon-session-a"}`,
		`{"schema_version":0,"formula_id":"chain_rule","timestamp":"2026-12-01T10:00:00Z","item_type":"derive","correct":true,"latency_ms":10,"session_id":"anon-session-a"}`,
	}
	for i, line := range stored {
		badDir := filepath.Join(t.TempDir(), "attempts")
		if err := os.MkdirAll(badDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(badDir, StoreFileName), []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(badDir, false).Load(); err == nil {
			t.Errorf("stored record %d loaded without error: %s", i, line)
		}
	}
}

// TestStage3Formulaforge15Part1DeleteSession removes exactly one
// session's records and leaves the other session's untouched.
func TestStage3Formulaforge15Part1DeleteSession(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")
	store := Open(dir, true)
	for _, r := range []Attempt{
		ff15Attempt(0, "chain_rule", true, "anon-session-a"),
		ff15Attempt(10, "chain_rule", true, "anon-session-b"),
		ff15Attempt(20, "integral_def", false, "anon-session-a"),
	} {
		if err := store.Record(r); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	removed, err := store.DeleteSession("anon-session-a")
	if err != nil || removed != 2 {
		t.Fatalf("DeleteSession = %d, %v; want 2, nil", removed, err)
	}
	remaining, err := store.Load()
	if err != nil || len(remaining) != 1 || remaining[0].SessionID != "anon-session-b" {
		t.Fatalf("remaining = %v, %v; want only anon-session-b", remaining, err)
	}
	removed, err = store.DeleteSession("anon-session-b")
	if err != nil || removed != 1 {
		t.Fatalf("DeleteSession last = %d, %v; want 1, nil", removed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, StoreFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store file remains after deleting every session (stat err = %v)", err)
	}
}
