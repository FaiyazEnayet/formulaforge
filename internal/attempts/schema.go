// Package attempts defines the local learning-telemetry contract:
// the per-attempt record a quiz session may store, and the local
// store that holds those records.
//
// Privacy is the design constraint, not a setting. Recording is
// off unless the user explicitly opts in, records stay in one
// local file, and there is no remote service and no sync of any
// kind. The schema carries no name, no account, and no free text:
// a stable anonymous session id is the only identifier, and
// unknown fields are rejected on load so identity data cannot be
// smuggled into a record.
//
// FF-15 part 1 is this contract, the store, and the transparent
// baseline in internal/planner. Part 2 wires recording into the
// practice command behind an explicit opt-in flag, adds the
// export, delete, and evaluate commands, and defines the default
// store location and the persisted anonymous session id in
// session.go. Without the flag the shipped binary records
// nothing and creates no telemetry file.
package attempts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Schema versions. Version 0 is the legacy shape without latency
// and self-report; it is migrated to version 1 on load. A record
// with no schema_version field is treated as version 0.
const (
	LegacySchemaVersion = 0
	SchemaVersion       = 1
)

// Item types. The values match the three quiz modes in
// internal/practice (derive, order, state).
const (
	ItemDerive = "derive"
	ItemOrder  = "order"
	ItemState  = "state"
)

// Self-report status. State questions are self-graded, so the
// learner's own report is part of the record; derive and order
// questions are graded by the program and normally carry
// SelfReportNone.
const (
	SelfReportNone    = "none"
	SelfReportKnown   = "known"
	SelfReportUnknown = "unknown"
)

// Attempt is one graded quiz attempt. LatencyMillis is optional:
// nil means latency was not measured, which is different from a
// measured latency of zero.
type Attempt struct {
	SchemaVersion int       `json:"schema_version"`
	FormulaID     string    `json:"formula_id"`
	Timestamp     time.Time `json:"timestamp"`
	ItemType      string    `json:"item_type"`
	Correct       bool      `json:"correct"`
	LatencyMillis *int64    `json:"latency_ms,omitempty"`
	SelfReport    string    `json:"self_report"`
	SessionID     string    `json:"session_id"`
}

// NewAttempt builds a current-schema attempt with the timestamp
// normalized to UTC. It does not validate; Record and Load do.
func NewAttempt(formulaID string, ts time.Time, itemType string, correct bool, latencyMillis *int64, selfReport, sessionID string) Attempt {
	if selfReport == "" {
		selfReport = SelfReportNone
	}
	return Attempt{
		SchemaVersion: SchemaVersion,
		FormulaID:     formulaID,
		Timestamp:     ts.UTC(),
		ItemType:      itemType,
		Correct:       correct,
		LatencyMillis: latencyMillis,
		SelfReport:    selfReport,
		SessionID:     sessionID,
	}
}

// Validate checks one current-schema attempt against the contract.
func (a Attempt) Validate() error {
	if a.SchemaVersion != SchemaVersion {
		return fmt.Errorf("attempt schema_version %d, want %d (migrate legacy records on load)", a.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(a.FormulaID) == "" || strings.ContainsAny(a.FormulaID, " \t\r\n") {
		return fmt.Errorf("attempt formula_id %q is not a formula id", a.FormulaID)
	}
	if a.Timestamp.IsZero() {
		return fmt.Errorf("attempt for %q has no timestamp", a.FormulaID)
	}
	switch a.ItemType {
	case ItemDerive, ItemOrder, ItemState:
	default:
		return fmt.Errorf("attempt item_type %q, want one of derive, order, state", a.ItemType)
	}
	if a.LatencyMillis != nil && *a.LatencyMillis < 0 {
		return fmt.Errorf("attempt latency_ms %d is negative", *a.LatencyMillis)
	}
	switch a.SelfReport {
	case SelfReportNone, SelfReportKnown, SelfReportUnknown:
	default:
		return fmt.Errorf("attempt self_report %q, want one of none, known, unknown", a.SelfReport)
	}
	if !validSessionID(a.SessionID) {
		return fmt.Errorf("attempt session_id %q is not an anonymous session id", a.SessionID)
	}
	return nil
}

// validSessionID accepts only opaque anonymous ids: 8 to 64
// characters of letters, digits, hyphen, and underscore. Anything
// that looks like an email address or a name with spaces is
// rejected, so the id cannot quietly become an identity.
func validSessionID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// rawAttempt mirrors Attempt with pointer fields so migration can
// tell a missing field apart from a zero value.
type rawAttempt struct {
	SchemaVersion *int      `json:"schema_version"`
	FormulaID     string    `json:"formula_id"`
	Timestamp     time.Time `json:"timestamp"`
	ItemType      string    `json:"item_type"`
	Correct       bool      `json:"correct"`
	LatencyMillis *int64    `json:"latency_ms"`
	SelfReport    *string   `json:"self_report"`
	SessionID     string    `json:"session_id"`
}

// decodeAttempt parses one stored record, migrating the legacy
// schema to the current one. Unknown fields are an error: the
// record has no place for names, answers in free text, or any
// other field outside the contract.
func decodeAttempt(line []byte) (Attempt, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var raw rawAttempt
	if err := dec.Decode(&raw); err != nil {
		return Attempt{}, fmt.Errorf("decode attempt record: %w", err)
	}
	version := LegacySchemaVersion
	if raw.SchemaVersion != nil {
		version = *raw.SchemaVersion
	}
	switch version {
	case LegacySchemaVersion:
		// Legacy records predate latency and self-report. Both
		// migrate to "not measured" rather than to a made-up
		// value: latency stays nil and self-report is none.
		if raw.LatencyMillis != nil || raw.SelfReport != nil {
			return Attempt{}, fmt.Errorf("legacy attempt record carries latency_ms or self_report, which version %d does not define", LegacySchemaVersion)
		}
	case SchemaVersion:
	default:
		return Attempt{}, fmt.Errorf("attempt schema_version %d is not supported (this build reads %d and %d)", version, LegacySchemaVersion, SchemaVersion)
	}
	selfReport := SelfReportNone
	if raw.SelfReport != nil {
		selfReport = *raw.SelfReport
	}
	a := Attempt{
		SchemaVersion: SchemaVersion,
		FormulaID:     raw.FormulaID,
		Timestamp:     raw.Timestamp.UTC(),
		ItemType:      raw.ItemType,
		Correct:       raw.Correct,
		LatencyMillis: raw.LatencyMillis,
		SelfReport:    selfReport,
		SessionID:     raw.SessionID,
	}
	if err := a.Validate(); err != nil {
		return Attempt{}, err
	}
	return a, nil
}

// SortAttempts orders records deterministically: by timestamp,
// then session, formula, and item type, with the remaining fields
// as tie-breakers so the order is total. Export relies on this to
// produce the same bytes for the same records every time.
func SortAttempts(list []Attempt) {
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if !a.Timestamp.Equal(b.Timestamp) {
			return a.Timestamp.Before(b.Timestamp)
		}
		if a.SessionID != b.SessionID {
			return a.SessionID < b.SessionID
		}
		if a.FormulaID != b.FormulaID {
			return a.FormulaID < b.FormulaID
		}
		if a.ItemType != b.ItemType {
			return a.ItemType < b.ItemType
		}
		if a.Correct != b.Correct {
			return !a.Correct && b.Correct
		}
		la, lb := latencyOr(a.LatencyMillis, -1), latencyOr(b.LatencyMillis, -1)
		if la != lb {
			return la < lb
		}
		return a.SelfReport < b.SelfReport
	})
}

func latencyOr(p *int64, fallback int64) int64 {
	if p == nil {
		return fallback
	}
	return *p
}
