// Package version holds the single source of truth for the recorded
// release version of formulaforge.
//
// The value here is the version the CLI reports and the version the
// changelog records. Change it only when a release is approved, and
// change the changelog heading in the same commit; the CLI test in
// cmd/formulaforge fails if the two drift apart.
package version

// Version is the recorded release version, without a leading "v".
const Version = "1.4.0"
