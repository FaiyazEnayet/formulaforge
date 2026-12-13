package attempts

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStage3Formulaforge15Part2SessionIDOptIn pins the session id
// lifecycle: asking for an id without opt-in creates zero files,
// the first opted-in ask generates a valid anonymous id, and
// later asks return the same stable id without rewriting it.
func TestStage3Formulaforge15Part2SessionIDOptIn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")
	if _, err := Open(dir, false).SessionID(); !errors.Is(err, ErrNotOptedIn) {
		t.Fatalf("SessionID before opt-in: err = %v, want ErrNotOptedIn", err)
	}
	if id, err := Open(dir, false).PeekSessionID(); err != nil || id != "" {
		t.Fatalf("PeekSessionID of untouched store = %q, %v; want empty, nil", id, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store directory exists before opt-in (stat err = %v), want 0 telemetry files", err)
	}

	id, err := Open(dir, true).SessionID()
	if err != nil {
		t.Fatalf("SessionID after opt-in: %v", err)
	}
	if !strings.HasPrefix(id, "anon-") || !validSessionID(id) {
		t.Fatalf("generated session id %q is not an anonymous session id", id)
	}
	again, err := Open(dir, true).SessionID()
	if err != nil || again != id {
		t.Fatalf("second SessionID = %q, %v; want stable %q", again, err, id)
	}
	peeked, err := Open(dir, false).PeekSessionID()
	if err != nil || peeked != id {
		t.Fatalf("PeekSessionID = %q, %v; want %q", peeked, err, id)
	}
	if fi, err := os.Stat(filepath.Join(dir, SessionFileName)); err != nil {
		t.Fatalf("session id file missing after opt-in: %v", err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("session id file permissions = %v, want owner-only 0600", fi.Mode().Perm())
	}

	// A different store gets a different id: the id is random, not
	// derived from the machine or the user.
	other, err := Open(filepath.Join(t.TempDir(), "attempts"), true).SessionID()
	if err != nil {
		t.Fatalf("SessionID other store: %v", err)
	}
	if other == id {
		t.Fatalf("two stores generated the same session id %q", id)
	}
}

// TestStage3Formulaforge15Part2DefaultDir checks the default store
// location rule and that resolving it creates nothing.
func TestStage3Formulaforge15Part2DefaultDir(t *testing.T) {
	override := filepath.Join(t.TempDir(), "chosen")
	t.Setenv(DirEnvVar, override)
	dir, err := DefaultDir()
	if err != nil || dir != override {
		t.Fatalf("DefaultDir with %s set = %q, %v; want %q", DirEnvVar, dir, err, override)
	}
	if _, err := os.Stat(override); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("DefaultDir created the directory (stat err = %v)", err)
	}

	t.Setenv(DirEnvVar, "")
	dir, err = DefaultDir()
	if err != nil {
		t.Fatalf("DefaultDir: %v", err)
	}
	if !strings.HasSuffix(dir, filepath.Join("formulaforge", "attempts")) {
		t.Fatalf("DefaultDir = %q, want it to end in formulaforge/attempts", dir)
	}
}

// TestStage3Formulaforge15Part2DeleteCoversSessionID checks the
// numeric acceptance with the session id file in scope: delete
// removes 100% of user records and the identifier, while a file
// outside the documented scope survives. Deleting one session
// removes its identifier only when the persisted id names it.
func TestStage3Formulaforge15Part2DeleteCoversSessionID(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "attempts")
	store := Open(dir, true)
	id, err := store.SessionID()
	if err != nil {
		t.Fatalf("SessionID: %v", err)
	}
	for _, r := range []Attempt{
		ff15Attempt(0, "chain_rule", true, id),
		ff15Attempt(10, "chain_rule", false, "anon-session-b"),
		ff15Attempt(20, "integral_def", true, id),
	} {
		if err := store.Record(r); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	outside := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Deleting the other session keeps this session's id file.
	removed, err := store.DeleteSession("anon-session-b")
	if err != nil || removed != 1 {
		t.Fatalf("DeleteSession other = %d, %v; want 1, nil", removed, err)
	}
	if peeked, err := store.PeekSessionID(); err != nil || peeked != id {
		t.Fatalf("session id after deleting other session = %q, %v; want %q", peeked, err, id)
	}

	// Deleting everything removes records, identifier, and the
	// then-empty directory: 100% under the documented scope.
	removed, err = Open(dir, false).DeleteAll()
	if err != nil || removed != 2 {
		t.Fatalf("DeleteAll = %d, %v; want 2, nil", removed, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store directory remains after delete (stat err = %v)", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("delete touched a file outside its scope: %v", err)
	}

	// Deleting the persisted session itself removes its identifier
	// even when other sessions' records remain.
	dir2 := filepath.Join(root, "attempts2")
	store2 := Open(dir2, true)
	id2, err := store2.SessionID()
	if err != nil {
		t.Fatalf("SessionID store2: %v", err)
	}
	for _, r := range []Attempt{
		ff15Attempt(0, "chain_rule", true, id2),
		ff15Attempt(10, "chain_rule", true, "anon-session-b"),
	} {
		if err := store2.Record(r); err != nil {
			t.Fatalf("Record store2: %v", err)
		}
	}
	if removed, err := store2.DeleteSession(id2); err != nil || removed != 1 {
		t.Fatalf("DeleteSession own = %d, %v; want 1, nil", removed, err)
	}
	if peeked, err := store2.PeekSessionID(); err != nil || peeked != "" {
		t.Fatalf("session id after deleting own session = %q, %v; want empty", peeked, err)
	}
	remaining, err := store2.Load()
	if err != nil || len(remaining) != 1 || remaining[0].SessionID != "anon-session-b" {
		t.Fatalf("remaining = %v, %v; want only anon-session-b", remaining, err)
	}
}

// TestStage3Formulaforge15Part2InvalidPersistedSessionID checks a
// corrupted or identity-like persisted id is an error, never a
// silent regeneration that would split a history.
func TestStage3Formulaforge15Part2InvalidPersistedSessionID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attempts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SessionFileName),
		[]byte("student@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, true).SessionID(); err == nil {
		t.Fatal("SessionID accepted an email-like persisted id")
	}
	data, err := os.ReadFile(filepath.Join(dir, SessionFileName))
	if err != nil || string(data) != "student@example.com\n" {
		t.Fatalf("invalid session id file was rewritten: %q, %v", data, err)
	}
}
