# go-purity

`go-purity` is a linter that checks that specified functions are pure.

Go is not oriented toward functional programming (FP), but it is valuable to use the essence of FP.
Purity is one of the most important aspects of FP. It is easy to apply to Go projects partially, but it is hard to keep the style of pure functions consistent.
`go-purity` helps developers (human and AI) sustain a pure style.

> [!WARNING]
> `go-purity` is pre-1.0 (`v0.x`). The CLI, the `//purity:pure` directive, the
> `purity` / `analyzer` APIs, and the fact format may change in a breaking way
> in any release, including patch releases. Breaking changes are called out in
> [GitHub Releases](https://github.com/dondakeshimo/go-purity/releases); pin a
> version if you need stability.

## Install

Requires Go 1.26.0 or newer (see [`go.mod`](./go.mod)).

```sh
go install github.com/dondakeshimo/go-purity@latest
```

This installs the `go-purity` binary into the directory named by `GOBIN`, or
`$(go env GOPATH)/bin` when `GOBIN` is unset. To run it without installing:

```sh
go run github.com/dondakeshimo/go-purity@latest ./...
```

`go version -m <path-to-go-purity>` reports the module version the binary was
built from. (`-V=full` exists for `go vet`, but it prints a build ID, not the
module version.)

## Status

> Last updated: 2026-12-12

| Component | Status |
|---|---|
| Core purity analysis (`purity` package) | ✅ Implemented (tests passing) |
| Purity spec (`docs/purity-spec/`) | ✅ Documented |
| `go/analysis` analyzer (`analyzer` package) | ✅ Implemented |
| CLI (via `singlechecker`) | ✅ Implemented |
| Cross-package facts (`go/analysis`) | ✅ Implemented for direct static calls and immutable globals |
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

### Immutable package-level variables

Go cannot declare struct values as `const`, so package-level `var` sentinels
are common. Annotate such a declaration with `//purity:const` to use it like a
constant:

```go
type Point struct{ x int }

//purity:const
var Origin = Point{}

//purity:pure
func Sum(ps []Point) Point {
    total := Origin
    for _, p := range ps {
        total = Point{total.x + p.x}
    }
    return total
}
```

The analyzer verifies in the declaring package that the variable is never
written after package initialization (writes from the package initializer and
`init` functions are allowed) and that its address never escapes: taking
`&Origin`, passing it to a pointer-receiver method, storing it elsewhere, or
returning it is rejected. A declaration that fails verification is reported and
is not treated as immutable. Verified declarations export an
`ImmutableGlobalFact`, so other packages may read the variable but writes to it
or address-taking of it from another package are reported.

Reading through a reference value stored in an immutable variable (dereferencing
an immutable pointer, indexing an immutable slice or map, ranging over it) is
not treated as pure, because the referenced contents remain mutable. Comparing
an immutable pointer value or reading `len` of an immutable slice is pure
(the slice header lives in the variable). `len` of an immutable map or channel
stays impure (`RReadGlobal`) because it reads state reachable through the
reference.

The directive applies to a `var` declaration; when placed above a `var (...)`
block it applies to every spec in the block. It is opt-in: unannotated
package-level variables remain `RReadGlobal`.

### Cross-package resolution

Purity is analyzed one package at a time, but annotated functions publish
their verdict as a `go/analysis` object fact. When a package makes a direct
static call to an annotated function in a dependency, the analyzer imports
that fact and reuses the core verdict (`PURE`, `IMPURE`, or `UNKNOWN`)
instead of treating the call as unmodeled.

Facts are keyed by the declared function object and store the verdict, the
read policy, the fact version, and whether an impure verdict is provisional.
A fact produced under a different policy or version is not reused: the
callee is reported as `UNKNOWN` (`RCallsUnknown`) rather than falling back
to the coarse allowlist/denylist, so an annotated function is never silently
reclassified. It is never reinterpreted as pure. Only annotated functions
get facts, and a fact is the core analysis result rather than a promise that
the declaration is correct.

Remaining limits:

- Unannotated functions in other packages (including most of the standard
  library) still use the built-in allowlist/denylist, and otherwise remain
  `UNKNOWN` with `RExternalUnmodeled`.
- Calls through interface values or function parameters stay `UNKNOWN` in
  open-world mode. Facts only resolve direct static calls; they do not make
  dynamic dispatch resolvable.
- Whole-program analysis is not implemented.
- Generic instances share their origin declaration's fact, because the SSA
  object of an instance points at the origin. Type-parameter method calls are
  still dynamic dispatch and remain `UNKNOWN`, so an origin fact is never more
  permissive because of a particular instantiation.
- `//purity:const` variables also propagate as `ImmutableGlobalFact` across
  packages: reads become pure and writes/address-taking are reported. Facts are
  checked against a fact version; stale facts are ignored.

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

### Releasing

Releases are cut from `main` only. There is no `CHANGELOG.md`: GitHub Releases
are the single source of release notes.

1. Merge everything to be shipped into `main` and confirm CI is green.
2. Pick the next version. Tags are `vX.Y.Z` (SemVer, no build metadata):
   - `patch` (`v0.0.2`) — bug fixes, documentation, internal changes
   - `minor` (`v0.1.0`) — features. Before `v1.0.0`, breaking changes bump the
     minor version; while the project is still at `v0.0.x`, anything may change
   - `major` (`v1.0.0`) — breaking changes once the API is declared stable
     (after `v1.0.0`)

   Bumping `purityFactVersion` changes the fact payload, so treat it as a
   breaking change and describe the effect in the release notes.
3. Create an annotated tag on `main` and push it:

   ```sh
   git switch main && git pull
   git tag -a v0.0.1 -m "go-purity v0.0.1"
   git push origin v0.0.1
   ```

4. Create the GitHub Release as a draft, review it, then publish (published
   releases are immutable):

   ```sh
   gh release create v0.0.1 --draft --verify-tag --title "v0.0.1" \
     --notes-file release-notes.md
   gh release view v0.0.1
   gh release edit v0.0.1 --draft=false
   ```

   `--generate-notes` only lists squash-merged PRs, so write the summary by
   hand when a release includes commits that did not come through a PR.

5. Verify that the published module resolves from the proxy:

   ```sh
   GOPROXY=https://proxy.golang.org go list -m github.com/dondakeshimo/go-purity@v0.0.1
   ```

Tags and releases are immutable: never move or re-create a published version.
If a release is wrong, ship the next patch version instead. AI agents should
follow [`.agents/skills/release/SKILL.md`](./.agents/skills/release/SKILL.md).
