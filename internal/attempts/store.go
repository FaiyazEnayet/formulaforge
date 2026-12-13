package attempts

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// StoreFileName is the one file a store keeps inside its
// directory: one JSON attempt record per line.
const StoreFileName = "attempts.jsonl"

// ErrNotOptedIn is returned by Record when the user has not
// explicitly opted in to local attempt recording. Nothing is
// written in that case, and no file or directory is created.
var ErrNotOptedIn = errors.New("attempt recording is off: explicit opt-in required")

// Store is a local-only attempt store rooted at one directory.
//
// The documented scope of the store is exactly two files,
// <dir>/attempts.jsonl and <dir>/session-id (the persisted
// anonymous session id, see session.go). Export reads the records
// file, DeleteAll removes both files (and the directory itself if
// it is then empty), and DeleteSession rewrites the records file
// without one session's records and removes the session id file
// when it names that session. Nothing outside that scope is read,
// written, or deleted, and no operation touches the network.
type Store struct {
	dir     string
	optedIn bool
	mu      sync.Mutex
}

// Open returns a store for dir. It creates nothing: the directory
// and file appear only when the first attempt is recorded after
// explicit opt-in. Reading, exporting, or deleting from a store
// that was never written to is a defined empty result, so a user
// who never opted in has zero telemetry files and a user who
// opted out again can still export and delete what is there.
func Open(dir string, optedIn bool) *Store {
	return &Store{dir: dir, optedIn: optedIn}
}

// OptedIn reports whether recording was explicitly enabled.
func (s *Store) OptedIn() bool { return s.optedIn }

// Dir returns the store directory, the documented scope of every
// operation on the store.
func (s *Store) Dir() string { return s.dir }

func (s *Store) path() string { return filepath.Join(s.dir, StoreFileName) }

// Record appends one attempt to the local store. Without explicit
// opt-in it returns ErrNotOptedIn and creates no directory, no
// file, and no record. The store directory is created with owner
// only permissions, as is the file.
func (s *Store) Record(a Attempt) error {
	if !s.optedIn {
		return ErrNotOptedIn
	}
	if err := a.Validate(); err != nil {
		return err
	}
	line, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("encode attempt record: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create attempt store directory: %w", err)
	}
	f, err := os.OpenFile(s.path(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open attempt store: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write attempt record: %w", err)
	}
	return nil
}

// Load reads every record in the store, migrating legacy records
// to the current schema, and returns them in deterministic order.
// A missing store file is an empty result, not an error, and Load
// never creates anything.
func (s *Store) Load() ([]Attempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *Store) loadLocked() ([]Attempt, error) {
	f, err := os.Open(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return []Attempt{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open attempt store: %w", err)
	}
	defer f.Close()
	out := []Attempt{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		a, err := decodeAttempt(line)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", StoreFileName, lineNo, err)
		}
		out = append(out, a)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read attempt store: %w", err)
	}
	SortAttempts(out)
	return out, nil
}

// exportDocument is the deterministic export shape. Attempts is
// always a list, never null, so an empty export is still a valid
// document a reader can diff against a full one.
type exportDocument struct {
	SchemaVersion int       `json:"schema_version"`
	Attempts      []Attempt `json:"attempts"`
}

// Export returns the whole store as one deterministic JSON
// document: records in SortAttempts order, timestamps in UTC, one
// trailing newline. The same records export to the same bytes
// regardless of the order they were recorded in.
func (s *Store) Export() ([]byte, error) {
	list, err := s.Load()
	if err != nil {
		return nil, err
	}
	doc := exportDocument{SchemaVersion: SchemaVersion, Attempts: list}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode attempt export: %w", err)
	}
	return append(out, '\n'), nil
}

// DeleteAll removes every user record under the documented scope:
// the store file and the persisted session id, and the store
// directory itself if nothing else is in it. It returns how many
// records were removed. Deleting an empty or never-created store
// removes zero records and is not an
// error. Delete works whether or not recording is currently opted
// in, so opting out never strands old records.
func (s *Store) DeleteAll() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return 0, err
	}
	if err := os.Remove(s.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("delete attempt store: %w", err)
	}
	if err := os.Remove(s.sessionPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("delete anonymous session id: %w", err)
	}
	// Remove the directory only if it is empty now; anything else
	// in it is outside the documented scope and stays untouched.
	_ = os.Remove(s.dir)
	return len(list), nil
}

// DeleteSession removes one anonymous session's records and
// rewrites the store with the rest, in deterministic order. It
// returns how many records were removed. If the persisted session
// id names this session, that file is removed too, so deleting a
// session deletes its identifier as well as its records. If no
// records remain, the store file is removed entirely.
func (s *Store) DeleteSession(sessionID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return 0, err
	}
	kept := make([]Attempt, 0, len(list))
	removed := 0
	for _, a := range list {
		if a.SessionID == sessionID {
			removed++
		} else {
			kept = append(kept, a)
		}
	}
	if id, err := s.readSessionIDLocked(); err != nil {
		return 0, err
	} else if id == sessionID {
		if err := os.Remove(s.sessionPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, fmt.Errorf("delete anonymous session id: %w", err)
		}
	}
	if removed == 0 {
		return 0, nil
	}
	if len(kept) == 0 {
		if err := os.Remove(s.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, fmt.Errorf("delete attempt store: %w", err)
		}
		_ = os.Remove(s.dir)
		return removed, nil
	}
	var buf bytes.Buffer
	for _, a := range kept {
		line, err := json.Marshal(a)
		if err != nil {
			return 0, fmt.Errorf("encode attempt record: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return 0, fmt.Errorf("rewrite attempt store: %w", err)
	}
	if err := os.Rename(tmp, s.path()); err != nil {
		_ = os.Remove(tmp)
		return 0, fmt.Errorf("rewrite attempt store: %w", err)
	}
	return removed, nil
}
