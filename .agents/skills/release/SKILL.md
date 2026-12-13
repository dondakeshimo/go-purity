---
name: release
description: Cut and publish a go-purity release (vX.Y.Z) by hand — verify main, choose the version, create and push the tag, write GitHub Release notes, and verify the module. Use when preparing, tagging, or publishing a release.
---

# Release go-purity

Releases are cut manually from `main`. There is no `CHANGELOG.md`: GitHub
Releases are the only release notes. Do not add one.

## Rules

- Tag format is `vX.Y.Z` (SemVer). No `v`-less tags, build metadata, or
  subdirectory prefixes.
- Tag `main` only, after the release PR has been squash-merged and CI is green.
- Tags are immutable: the `SevVer` ruleset on `refs/tags/v*` blocks updates,
  deletions, and force-pushes. Never move, delete, or recreate a published tag.
  If a release is wrong, ship the next version.
- `main` only accepts PRs and squash merges. Never push to `main` directly.
- Bumping `purityFactVersion` in `analyzer/facts.go` changes the fact payload;
  treat it as breaking and say so in the release notes.
- A version published to the module proxy can never be re-released. Verify
  before creating the release.

## 1. Pre-flight

```sh
git switch main
git pull --ff-only                 # main must match origin/main
git status --short                 # must be empty
gh run list --branch main --limit 5 # latest CI run must be success
```

If CI is red or the tree is dirty, stop and fix that first.

## 2. Run the checks CI runs

```sh
mise install --locked

go test -race -shuffle=on -covermode=atomic -coverprofile=coverage.out ./...
gofmt -l .                         # must print nothing
go vet ./...
golangci-lint run ./...
go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0 -fmt=text ./...

go mod tidy && git diff --exit-code go.mod go.sum
```

The module supports Go 1.26.0 or newer (declared in `go.mod`). If you raise
that directive, treat it as breaking and mention it in the notes.

## 3. Choose the version

- `patch` (`v0.0.2`) — bug fixes, documentation, internal changes
- `minor` (`v0.1.0`) — features; before `v1.0.0` breaking changes bump minor,
  and while at `v0.0.x` anything may change
- `major` (`v1.0.0`) — breaking changes once the API is stable

## 4. Tag and push

```sh
git tag -a vX.Y.Z -m "go-purity vX.Y.Z"
git push origin vX.Y.Z
```

Inside the sandbox the `origin` remote is SSH and may fail with
`Host key verification failed`. Push with the HTTPS URL instead:

```sh
git push https://github.com/dondakeshimo/go-purity.git vX.Y.Z
```

## 5. Create the GitHub Release

`--generate-notes` only lists merged PRs, so the first release and any release
with direct commits needs a hand-written summary. Create the release as a draft,
review it, then publish (published releases are immutable).

```sh
gh release create vX.Y.Z --draft --verify-tag \
  --title "vX.Y.Z" --notes-file /tmp/release-notes.md

gh release view vX.Y.Z            # review title, notes, and "Latest" status
gh release edit vX.Y.Z --draft=false
```

Draft the notes with these sections (drop empty ones):

```markdown
## Highlights

One or two sentences on what this release is for.

## Breaking changes

- ... (link the PR) — include Go directive and fact version changes.

## Features

- ... (#123)

## Fixes

- ... (#124)

## Internal

- CI, docs, dependency updates.
```

## 6. Verify the published module

```sh
GOPROXY=https://proxy.golang.org go list -m github.com/dondakeshimo/go-purity@vX.Y.Z
go list -m github.com/dondakeshimo/go-purity@latest   # must resolve to vX.Y.Z

bin="$(mktemp -d)"
GOBIN="$bin" go install github.com/dondakeshimo/go-purity@vX.Y.Z

# must print vX.Y.Z
go version -m "$bin/go-purity" |
  awk '$1 == "mod" && $2 == "github.com/dondakeshimo/go-purity" { print $3 }'

rm -rf "$bin"
```

Then open `https://pkg.go.dev/github.com/dondakeshimo/go-purity@vX.Y.Z` and
confirm the docs render (the proxy may take a few minutes to serve a new tag;
retry before concluding that anything is wrong).

## If something goes wrong

- **Wrong tag pushed, release not published** — leave the tag alone and ship a
  new patch version. Tags and proxy entries cannot be fixed in place.
- **Notes are wrong on a draft** — edit and re-publish.
- **Notes are wrong on a published release** — fix the next release's notes and
  mention the correction there; do not rewrite history.
- Clean up any temporary notes files you created.
