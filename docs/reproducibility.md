# Reproducibility

What a fresh machine reproduces from this repo, and what it does not.

## Reproducible

- `formulaforge --version` prints the recorded release (see
  `internal/version`).
- The `.tex` export for a sheet is byte-identical across runs.
- The demo GIF (`docs/demo.gif`, built by `formulaforge demogif`)
  is byte-identical across runs and machines: it draws with the Go
  fonts embedded in the binary, never with host fonts. CI rebuilds
  it twice and compares hashes.
- `go vet`, the full test suite, and the `govulncheck` scan run in
  CI on `ubuntu-24.04` with Go 1.24 and TeX Live 2023 from the
  distribution packages, so the typeset test compiles against the
  same engine everywhere.

## Intentionally not reproducible

- The PDF export stamps the build time, so two PDFs of the same
  sheet differ byte for byte. The content is the same; only the
  timestamp differs. The PDF is a reading copy with math shown as
  LaTeX source, not typeset math. Use the `.tex` export for
  typeset math.
- The HTML export links the KaTeX stylesheet and scripts from a
  CDN, so rendering depends on the pinned KaTeX version
  (0.16.11) being reachable.
