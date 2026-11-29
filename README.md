# go-purity

`go-purity` is a linter that checks that specified functions are pure.

Go is not oriented toward functional programming (FP), but it is valuable to use the essence of FP.
Purity is one of the most important aspects of FP. It is easy to apply to Go projects partially, but it is hard to keep the style of pure functions consistent.
`go-purity` helps developers (human and AI) sustain a pure style.

## Status

> Last updated: 2026-11-28

| Component | Status |
|---|---|
| Core purity analysis (`purity` package) | ✅ Implemented (tests passing) |
| Purity spec (`docs/purity-spec/`) | ✅ Documented |
| `go/analysis` analyzer (`analyzer` package) | ✅ Implemented |
| CLI (via `singlechecker`) | ✅ Implemented |
| Escape analysis (phase 2) | 🔜 Roadmap |

### Core library

The core is a library that takes an `*ssa.Program` and target functions, and reports each function's verdict (`PURE` / `IMPURE` / `UNKNOWN`) with reasons.

```go
import "github.com/dondakeshimo/go-purity/purity"

a := purity.New(purity.Config{}) // ReadWeak by default
report, err := a.Analyze(prog, targets) // *ssa.Program, []*ssa.Function
for fn, res := range report.Results {
    fmt.Printf("%s: %s (%v)\n", fn.Name(), res.Verdict, res.Reasons)
}
```

See [`docs/purity-spec/`](./docs/purity-spec/) for the purity definition, the undecidable cases, and the allowlist/denylist.

## Usage

> This specification is a prototype. It needs brushing up.

Annotate the functions that must be pure with the `//purity:pure`
directive. The analyzer reports functions it cannot prove pure:

```go
//purity:pure
func AwesomePureFunc(i1 int) int {
    return i1 + 1
}
```

Run the analyzer from the module root:

```sh
go run github.com/dondakeshimo/go-purity@latest ./...
```

Pass `-strict` to use the strict read policy: reads through pointer, slice, or
map arguments are then treated as impure (see
[`docs/purity-spec/`](./docs/purity-spec/)).

### Cross-package limitation

Purity is currently analyzed one package at a time. Calls into another package
are classified only by the built-in allowlist/denylist; annotated functions in
other packages are not propagated. Such calls are reported as `UNKNOWN` with
`RExternalUnmodeled`, even when the callee is itself marked `//purity:pure`.
This matches spec case F.26. Keep pure helpers in the analyzed package, or
extend the built-in allowlist in `purity/external.go`, until cross-package
verdicts are supported.

Because each package is analyzed independently, the analyzer runs the core in
open-world mode: calls through interface values or function parameters are
`UNKNOWN` unless they have a static callee. A local implementation cannot
prove that a caller outside the package will not supply an impure one.

As a follow-up, purity verdicts will be exported and imported as
`go/analysis` facts. This will let a package reuse the verdict of an annotated
function in a dependency without rebuilding SSA for that dependency. It will
cover direct static calls first; unresolved dynamic dispatch across package
boundaries will remain `UNKNOWN`.

The `analyzer` package exposes the same check for use with other
`go/analysis` drivers:

```go
import "github.com/dondakeshimo/go-purity/analyzer"

// analyzer.Analyzer is ready to use with singlechecker, multichecker, or
// unitchecker.
```

## Development

- `mise` is required. Run `mise install --locked` to install Go, golangci-lint,
  and the GitHub CLI.
- Tool requests in `mise.toml` use `latest`, with
  `minimum_release_age = "7d"` so releases are held back for a week.
  `mise.lock` pins the resolved versions; run `mise lock --bump` to update the
  lockfile within that policy.
- The `gh-actions-lock` extension is installed or updated by the `postinstall`
  hook. gh extensions are not covered by `mise.lock`, so the extension follows
  the latest release. Run `gh auth login` before installing.
- `gosec` is run via `go run`, so no separate installation is required.

Run the same checks as CI:

```sh
mise install --locked

go test -race -shuffle=on -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out

gofmt -l .
go vet ./...
golangci-lint run ./...
go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0 -fmt=text ./...
```

CI runs on every push to `main` and on every pull request via
[`.github/workflows/ci.yml`](./.github/workflows/ci.yml).
