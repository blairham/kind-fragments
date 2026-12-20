# Contributing

Thank you for considering a contribution. Please read the rules below before opening a pull request.

## 1. Rendering is pure

kind-compose caches every render under a hash of this binary and the request, and serves the cached
model until either changes. So a render reads **only its request**: the fragment layers it was handed
and the project's inputs. No clock, environment, network, randomness or file outside those layers,
and the same request gives the same bytes on every machine. That is why the template function set is
fixed and small (no sprig: its `env`, `now` and `randAlpha` would break it), and why every map is
walked in sorted order. A change that lets a render read anything else is a security issue; see
[`SECURITY.md`](SECURITY.md).

## 2. The Contributor License Agreement

Contributions require a signed CLA; the text is in [`CLA.md`](CLA.md).

**Why.** The project may need to offer different licensing terms in future. That is only possible
if one party can license the whole work, and copyright in a contribution stays with its author
unless licensed onward.

The CLA does **not** take your copyright. You keep it; you grant a license broad enough to include
sublicensing, and you affirm the work is your own -- including that no employer holds rights to it.

## Practical

- Open an issue before a large change, so the design can be agreed first. The schema of
  `fragment.yml` is a contract with every published fragment: changing what an existing field means
  is a breaking change, whatever the title says.
- Work on a branch and open a pull request against `main`. Pull requests are squash-merged, with
  the title as the commit subject.
- **The pull request title is a [Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/)**,
  and it is the changelog entry and the version bump: release-please reads the squash-merged
  subjects. The required **PR title** check fails one that is not.

  | Title | Bump | [`CHANGELOG.md`](CHANGELOG.md) |
  |---|---|---|
  | `feat!:` / `fix!:` (any type with `!`) | minor before 1.0, then major | ⚠ Breaking Changes |
  | `feat:` | minor | Added |
  | `fix:` (a compatible security fix too) | patch | Fixed |
  | `perf:` / `revert:` | patch | Performance / Reverted |
  | `docs:` `ci:` `build:` `refactor:` `test:` `chore:` `style:` | none | hidden |

  The text after the colon is the entry, so write it for someone upgrading.
- Commit messages explain the **why**, not a restatement of the diff.
- Commits must be signed.
- Every `.go` file carries the two-line SPDX header; the pre-commit hook fails without it.
- A new or changed command needs `make docs`: `docs/cli.md` is generated from the commands' help,
  and `TestCLIReferenceIsCurrent` fails while it is out of date.
- `pre-commit install` once per checkout. The hooks format, lint and scan for secrets on every
  commit; never bypass them with `--no-verify`.
- `go test -race ./...` must pass with nothing but Go. **New functionality comes with tests in the
  same pull request.** A bug fix comes with the test that would have caught it.

## Releases

Releases are release-please's. Every merge to `main` updates one standing pull request,
`chore(main): release X.Y.Z`, with the next version and its `CHANGELOG.md` section. Merging it is
the release: it tags `vX.Y.Z`, and `release-please.yml` calls `release.yml`, which builds, signs and
attests the archives; `publish-plugin.yml` then publishes them as the kind-compose plugin
`blairham/kind-compose/source/fragments`. Never tag by hand. `Release-As: X.Y.Z` in a PR body forces
a version. A title that went wrong after the merge is fixed on the merged pull request: add the
messages it should have had between `BEGIN_COMMIT_OVERRIDE` and `END_COMMIT_OVERRIDE` in its body,
**separated by blank lines**. release-please starts at the first `BEGIN_COMMIT_OVERRIDE` anywhere
in the body, so never write that word elsewhere in a PR body.

Please also read the [Code of Conduct](CODE_OF_CONDUCT.md). Security issues go through
[SECURITY.md](SECURITY.md), never a public issue.
