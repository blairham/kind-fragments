# AGENTS.md: kind-fragments

Guidance for AI coding agents working in this repo. `CLAUDE.md` imports it.

## Project overview

**Two generations live here.** `stack/<name>/fragment.yaml` are stack-fragments fragments
(`stack-fragments/v1alpha1`), the current format: each released by release-please at
`stack/<name>/vX.Y.Z` and published signed to `ghcr.io/blairham/fragments/<name>` by
`publish-stack-fragment.yml` (stack-fragments' `pack -sign -no-index`). That workflow's `index` job,
one run at a time across the repository, is the namespace index's only writer: it runs `index
rebuild` with every `stack/*` name, builds the static catalog (`catalog`, every version verified
as that workflow at its tag) and deploys it to GitHub Pages at
`https://blairham.github.io/kind-fragments/`. A new fragment needs nothing there: the job finds it
under `stack/`. Dispatching the workflow on `main` runs that job alone; a dispatch on a tag runs
the workflow file as it was at that tag. **Not yet proven:** so far the index job has run only as
a dispatch on `main` (the `stack/*/v0.1.0` tags predate it), so the next fragment release is the
first run of a publish followed by the index job. Check that run: the new version in the index
and on the catalog. Then delete this note. `stack/fragments_test.go` resolves
every one with stack-fragments and validates the merged stack with stack-spec; a new fragment is
added to its list. Everything below (the source plugin and `fragments/`) is **deprecated**: kept
published for kind-compose 0.19 and earlier and changed only for fixes. kind-compose 0.20 drops the
source plugin kind, and the index marks every version of the plugin deprecated.

kind-compose's fragments **source plugin**. kind-compose starts the binary through HashiCorp
go-plugin (gRPC, `kind-compose/pkg/plugin.SourceHandshake`) and calls `Inspect` and `Render`; the
contract is `proto/kindcompose/source/v1/source.proto` and `docs/design-fragments.md` in
blairham/kind-compose. A render turns a project's `fragments:` (each a pinned, verified fragment
layer) and its layered inputs into one compose model, its outputs and its provenance. Published as
the plugin `blairham/kind-compose/source/fragments`. Module `github.com/blairham/kind-fragments`,
Go 1.27.

## Quick reference

| | |
| --- | --- |
| `make build` | `build/kind-fragments` |
| `make install` | `go install` it, for `check` and `pack` |
| `make test` | `go test -race ./...` (Go only) |
| `make docs` | regenerate `docs/cli.md` |

## Structure

- `cmd/kind-fragments/`: `main`, one line: `command.Main`.
- `command/`: Nomad-style CLI (hashicorp/cli + go-flags + lipgloss): `check`, `pack`, `version`, and
  `Main`, which serves the plugin when kind-compose's handshake cookie is set
  (`LaunchedAsSource`) and runs the CLI otherwise. `plugin_test.go` serves the test binary itself
  through kind-compose's real `OpenSource` and renders the packed `fragments/`.
- `internal/manifest/`: `fragment.yml`, read from the layer tar (`Read`, `Open`) or a file map
  (`FromFiles`), decoded strictly and checked: names, input types and defaults, features' inputs,
  requirements' `from` and `version`, outputs.
- `internal/render/`: the renderer. `instances.go` builds the instance graph and layers each
  instance's features and inputs, recording provenance; `render.go` renders each template in
  dependency order, checks the model keeps to the instance's names, merges, and returns outputs;
  `patch.go` applies `patches:`; `funcs.go` is the whole template function set.
- `internal/server/`: the gRPC service, `Inspect` and `Render`.
- `internal/yamlx/`: YAML read as YAML 1.2 (go.yaml.in/yaml/v3), as compose-go reads it.
- `fragments/`: `zookeeper`, `kafka` (which requires it), `kafka-ui` (which requires the
  `kafka` capability, defaulting to `kafka`: the check for kind-compose #84 and #85), `postgres` and
  `postgres-exporter` (which requires the `postgres` capability and reads its `password` secret: the
  check for kind-compose #92), each versioned and released on its own as `<name>/vX.Y.Z` and published by `publish-fragment.yml` (see CI and release). Also the fixtures for the tests and the README.

## Design decisions (accepted on kind-compose #41)

- **Pure.** A render reads its request and the layers it names, nothing else; kind-compose caches on
  that. So: Go `text/template` with `missingkey=error` and a **fixed function set** (`default`,
  `required`, `quote`, `toYaml`, `indent`, `join`, `list`, `has`, `feature`), never sprig (`env`,
  `now`, `randAlpha`). Every map is walked sorted; the model is marshaled with sorted keys
  (`TestRenderIsDeterministic`). Adding a function is a design change: it must not reach the clock,
  environment, network, filesystem or randomness.
- **Layers, lowest first:** defaults < the requiring fragment's `with:` (an instance it made) <
  features (an on feature's `with:`) < the project's `with:` < preset < local < cli. Feature state
  is settled first, by the same order, so a feature's `with:` can apply. Provenance names each
  layer (`defaults`, the requirer's address, `features`, `project`, `preset`, `local`, `cli`) under
  `fragments.<instance>.with.<input>` and `.features.<name>`. **Patches** apply to the rendered
  model last; a patched path's provenance is `fragment` then `patches`, and a patch to a service is
  a warning on every render (a local fork).
- **Requirements share or make.** A requirement uses the project's instance of the same fragment
  address if there is one, else makes `<requirer>-<name>` (`_` as `-`). Requirements render first;
  `.Requires.<name>.Instance` and `.Outputs.<output>` read them. A fragment already on the chain is
  a cycle, whether shared or made (made ones would otherwise recurse forever). `from` resolves with
  plugin-registry's own `address.Parse`, defaulting to the requirer's registry and namespace, as
  the registry resolved it.
- **Capabilities (kind-compose #85).** `provides: {<capability>: {outputs: [...]}}` names what a
  fragment provides and the outputs it guarantees, each one of its own outputs; there is no shared
  definition of a capability. A requirement with `provides: <capability>` is filled by the project's
  one instance providing it (two is an error), else by `from`, the default, which must provide it.
  Its template sees only the guaranteed outputs. The choice is recorded as provenance at
  `fragments.<instance>.requires.<name>` (`project` or `defaults`). The registry is untouched: the
  default provider is still the `-requires-fragment` the registry pins.
- **Instances a target provides (kind-compose #84).** An `Instance` with `provided` has no fragment:
  it renders nothing, requires nothing, and its outputs are the values the request gave. It counts
  as a project instance for capability matching only (its `provides` is what the target declared),
  never for a requirement of a named fragment, which is matched by address and it has none. A
  preset, local file or CLI layer giving it inputs or features is refused, not dropped.
- **Secrets (kind-compose #92).** A fragment's `secrets: {<name>: {composeSecret: <template>}}`
  each name one of its own compose secrets (rendered after the model, which must define it), and
  `provides.<cap>.secrets` lists the ones a capability guarantees. A target's come in the request
  as `{secret, key}`. A template reads `.Requires.<r>.Secrets.<name>`, a map `secretEnv` takes as it
  is, and only the guaranteed ones for a capability. Secrets never reach the outputs.
- **Outputs are templates,** rendered with the compose template's data, returned keyed
  `<instance>.<output>`; kind-compose interpolates them as `${FRAGMENT_<INSTANCE>_<OUTPUT>}`.
- **An instance owns its names.** Every key under `services`, `volumes`, `networks`, `configs` and
  `secrets` must be the instance name or start with `<instance>-`; two instances may not define one
  key. Any other top-level key is refused here and by kind-compose.
- **YAML 1.2.** sigs.k8s.io/yaml reads YAML 1.1, where `n`, `y`, `on`, `off`, `yes`, `no` are
  booleans: an input named `n` or an environment variable `ON` would be renamed `false`/`true`.
  Everything this repo reads goes through `internal/yamlx` (`TestYAML11BooleanKeysStayStrings`).
- **`fragment.yml` names its requirements with a `version:`** because the registry records them from
  `plugin-registry publish fragment -requires-fragment` flags, not from the tar. `pack` prints those
  flags from `fragment.yml`, so the two cannot disagree; its tar is reproducible (sorted, no times,
  owners or modes).

## Conventions

- Go, gofumpt, golangci-lint v2 via the pre-commit hook (never by hand); SPDX header on every `.go`
  file.
- The manifest schema is a contract with every published fragment. A new field is additive; a
  changed meaning is `feat!:` and a new `schema:` number.

## CI and release

- CI, CodeQL, Scorecard and the synced config files come from **blairham/.github** (`repos.yml`
  governs kind-fragments). Never hand-edit a synced file (`.golangci.yml`, `.pre-commit-config.yaml`,
  `.gitleaks.toml`, `.yamllint.yml`, `.editorconfig`, `.github/renovate.json5`,
  `.github/CODEOWNERS`, `codeql.yml`, `scorecard.yml`); change the baseline and re-sync.
  `ci.yml`, `release.yml`, `release-please.yml`, `pr-title.yml`, `publish-plugin.yml` and
  `publish-fragment.yml` are this repo's.
- **release-please from the first commit**: the manifest starts empty and `initial-version: 0.0.0`
  makes the first release `v0.0.0`. Merging its PR tags and calls `release.yml` (GoReleaser:
  archives, signed checksums, provenance; no Homebrew formula, kind-compose fetches plugins through
  its registry). `publish-plugin.yml` then publishes the archives as
  `ghcr.io/blairham/kind-compose/source/fragments`, signed by that workflow at the `vX.Y.Z` tag,
  protocol 1.
- **Each fragment is its own release-please component** (`fragments/<name>` in
  `release-please-config.json`, `simple`, tagged `<name>/vX.Y.Z`), so a kafka fix releases kafka
  alone. The root component excludes `fragments/`. The two started at 0.1.0, the version all three
  shared until then. There was no `<name>/v0.1.0` release for release-please to start from, so the
  first per-fragment release (0.2.0) reads back through history and its changelog repeats work
  0.1.0 already shipped. A per-package `last-release-sha` did not prevent that. A fragment
  release's `published` event runs `publish-fragment.yml`, which builds `pack` from the tag and publishes
  `ghcr.io/blairham/kind-compose/fragment/<name>` at X.Y.Z, signed by that workflow at
  `refs/tags/<name>/vX.Y.Z`: a fragment's own tag, which the registry trusts for that fragment
  only (plugin-registry 0.4.0). `publish-plugin.yml` skips those releases. Versions 0.1.0 and
  earlier were published in lockstep, signed at `v<version>`.

## Testing

- `go test -race ./...` needs nothing but Go. The plugin test serves the test binary over real
  go-plugin, so the handshake and gRPC are covered without kind-compose installed.
- End to end with kind-compose: `kind-compose dev link` this build in place of the plugin, then
  `kind-compose config` a project whose `fragments:` use fragments published to a local
  `oci-layout://` mirror (`plugin-registry publish fragment -to=oci-layout:///...`).
