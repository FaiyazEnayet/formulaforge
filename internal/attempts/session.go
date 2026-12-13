package attempts

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SessionFileName is the second and last file a store keeps: the
// stable anonymous session id, one line, no identity attached.
// It is inside the documented delete scope, so DeleteAll removes
// it along with the records and DeleteSession removes it when it
// names the session being deleted.
const SessionFileName = "session-id"

// DirEnvVar overrides the default store directory. It exists so a
// user can keep records somewhere explicit (a synced folder they
// chose, a test directory) without a flag on every command. It
// never enables recording by itself: opt-in is still required.
const DirEnvVar = "FORMULAFORGE_ATTEMPTS_DIR"

// DefaultDir is where the CLI keeps attempt records when the user
// opts in without naming a directory: the per-user config
// directory under formulaforge/attempts, or DirEnvVar when set.
// Resolving the path creates nothing.
func DefaultDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv(DirEnvVar)); dir != "" {
		return dir, nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config directory for attempt records: %w", err)
	}
	return filepath.Join(config, "formulaforge", "attempts"), nil
}

func (s *Store) sessionPath() string { return filepath.Join(s.dir, SessionFileName) }

// SessionID returns the store's stable anonymous session id,
// generating and persisting one on first use. It requires
// explicit opt-in: without it, it returns ErrNotOptedIn and
// creates no directory and no file, so merely asking who the
// session is cannot start telemetry. The id is 128 random bits
// in hex behind an "anon-" prefix; it encodes no name, account,
// machine, or timestamp.
func (s *Store) SessionID() (string, error) {
	if !s.optedIn {
		return "", ErrNotOptedIn
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, err := s.readSessionIDLocked(); err != nil || id != "" {
		return id, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate anonymous session id: %w", err)
	}
	id := "anon-" + hex.EncodeToString(raw)
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", fmt.Errorf("create attempt store directory: %w", err)
	}
	f, err := os.OpenFile(s.sessionPath(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		// Another process won the race; its id is the stable one.
		return s.readSessionIDLocked()
	}
	if err != nil {
		return "", fmt.Errorf("persist anonymous session id: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(id + "\n"); err != nil {
		return "", fmt.Errorf("persist anonymous session id: %w", err)
	}
	return id, nil
}

// PeekSessionID returns the persisted session id, or "" when none
// has been generated. It never creates anything and needs no
// opt-in, so export, delete, and evaluate can find the current
// session without starting recording.
func (s *Store) PeekSessionID() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readSessionIDLocked()
}

// readSessionIDLocked reads and validates the persisted id. A
// missing file is ("", nil). A present but invalid id is an
// error rather than a silent regeneration: quietly minting a new
// identity would split one learner's history in two.
func (s *Store) readSessionIDLocked() (string, error) {
	data, err := os.ReadFile(s.sessionPath())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read anonymous session id: %w", err)
	}
	id := strings.TrimSpace(string(data))
	if !validSessionID(id) {
		return "", fmt.Errorf("persisted session id in %s is not an anonymous session id; delete the store or fix the file", SessionFileName)
	}
	return id, nil
}
