# kind-fragments

[![CI](https://github.com/blairham/kind-fragments/actions/workflows/ci.yml/badge.svg)](https://github.com/blairham/kind-fragments/actions/workflows/ci.yml)
[![CodeQL](https://github.com/blairham/kind-fragments/actions/workflows/codeql.yml/badge.svg)](https://github.com/blairham/kind-fragments/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/blairham/kind-fragments/badge)](https://scorecard.dev/viewer/?uri=github.com/blairham/kind-fragments)
[![Go Reference](https://pkg.go.dev/badge/github.com/blairham/kind-fragments.svg)](https://pkg.go.dev/github.com/blairham/kind-fragments)
[![Go version](https://img.shields.io/github/go-mod/go-version/blairham/kind-fragments)](go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

kind-compose's **fragments** source plugin. A fragment is a service definition its owner publishes
(Kafka, Postgres, ZooKeeper, ...), so every project that needs the service pulls one definition
instead of keeping a copy. A project names the fragments it uses in `kind-compose.yml`, and
kind-compose hands them to this plugin, which renders them into ordinary compose services. The
design is kind-compose's [`docs/design-fragments.md`](https://github.com/blairham/kind-compose/blob/v0.19.0/docs/design-fragments.md)
(as of v0.19.0, the last release with source plugins).

These are not the Compose specification's *fragments* (YAML anchors and aliases within one file). A
kind-compose fragment is a published, versioned artifact that kind-compose resolves, verifies and
pins.

## Stack fragments (the new format)

> **The `fragments/` tree and this source plugin are deprecated.** Fragments moved to
> [stack-fragments](https://github.com/blairham/stack-fragments), and this repository now holds its
> content too: the same services, in the stack-fragments format, under `stack/`. The old fragments
> stay published and keep working for projects that have not moved yet.
>
> **kind-compose 0.20 retires this source plugin.** It removes the source plugin kind, and with it
> `fragments:`, `presets:`, `patches:`, `requires.sources` and `kind-compose.local.yml`; a project
> that still has them is refused with an error naming the replacement. Move each fragment instance
> to `use:` (stack fragments, below) before upgrading, or stay on kind-compose 0.19. The index marks
> every version of `kind-compose/source/fragments` deprecated.

| Fragment | Services | Notes |
|---|---|---|
| [`zookeeper`](stack/zookeeper/fragment.yaml) | `zookeeper` | |
| [`kafka`](stack/kafka/fragment.yaml) | `kafka`, `kafka-topics` | requires `zookeeper`; `topics` are created by the one-shot `kafka-topics` |
| [`kafka-ui`](stack/kafka-ui/fragment.yaml) | `kafka-ui` | `bootstrap` defaults to the `kafka` fragment's |
| [`postgres`](stack/postgres/fragment.yaml) | `postgres` | the password is a secret, `password_secret` |
| [`postgres-exporter`](stack/postgres-exporter/fragment.yaml) | `postgres-exporter` | the server defaults to the `postgres` fragment's |

Each is released on its own, by release-please, at `stack/<name>/vX.Y.Z`, and published signed to
`ghcr.io/blairham/fragments/<name>` by `publish-stack-fragment.yml`. A stack uses one from git or
from the registry:

```yaml
registries:
  kind-fragments:
    template: oci://ghcr.io/blairham/fragments/{name}
    issuer: https://token.actions.githubusercontent.com
    identity: https://github.com/blairham/kind-fragments/.github/workflows/publish-stack-fragment.yml@refs/tags/stack/{name}/v{version}
use:
  - source: kind-fragments/kafka
    version: ^0.1
    with: {topics: [orders]}
  - source: https://github.com/blairham/kind-fragments//stack/postgres
    version: ^0.1
```

**Browse them** in the catalog at <https://blairham.github.io/kind-fragments/>: each fragment's
inputs, requirements, versions and verified signer, and a `use:` snippet to copy. It is a static
site rebuilt after every publish. From a terminal, with nothing but the registry:

```sh
go install github.com/blairham/stack-fragments/cmd/stack-fragments@latest
stack-fragments list ghcr.io/blairham/fragments
stack-fragments show ghcr.io/blairham/fragments/kafka
```

What the old format had and this one does not (features, outputs, capabilities and templates)
is recorded in stack-fragments'
[RFC 0001](https://github.com/blairham/stack-fragments/blob/main/docs/rfcs/0001-fragment-format.md):
an optional part is a fragment of its own (`kafka-ui`), and a fragment that may talk to a service
a target provides takes its address as an input rather than requiring it.

## Why

Every project that needs Kafka or Postgres otherwise keeps its own copy of the service definition,
and the copies drift. A fragment is one definition, published and versioned by its owner, that a
project pulls with the inputs it wants, and the same request renders the same model on every
machine.

## What works

| | |
|---|---|
| Rendering | a project's `fragments:` into one compose model, its outputs (`${FRAGMENT_<INSTANCE>_<OUTPUT>}`) and its provenance |
| Inputs | typed inputs settled by layers (defaults, a requirer's `with:`, features, the project, preset, local file, `--set`), each recorded for `kind-compose fragments why` |
| Composition | requirements that share the project's instance or make their own, capabilities any matching instance fills, and instances a target provides (kind-aws's stand-ins) |
| Secrets | a fragment's compose secrets handed to a requirer through `x-kind-compose.secretEnv`, never as outputs |
| Authoring | `kind-fragments check` renders a fragment on its own; `pack` writes the reproducible tar to publish |
| Fragments | `zookeeper`, `kafka`, `kafka-ui`, `postgres` and `postgres-exporter`, published from [`fragments/`](fragments) ([catalog](docs/reference/fragments.md)) |

## Quick start

You do not install this plugin; kind-compose fetches, verifies and pins it like any other:

```yaml
# kind-compose.yml
requires:
  sources:
    kind-compose/source/fragments: "^0.6"
compose: compose.yaml                      # the project's own services
fragments:
  db:                                      # the instance name: it prefixes every service
    from: blairham/kind-compose/fragment/postgres
    version: "^0"
    with: {database: orders}
```

```yaml
# compose.yaml: the project's own service reads the fragment's output
services:
  api:
    image: nginx:1.27-alpine
    environment:
      DB_HOST: ${FRAGMENT_DB_HOST}
```

```sh
kind-compose init                          # pins the plugin and the fragment in kind-compose.lock
POSTGRES_PASSWORD=dev kind-compose config  # the project, with a db service rendered and DB_HOST: db
```

Every command that loads the project renders them. `kind-compose fragments list`, `show`, `why` and
`diff` explain what was rendered and why. [Getting started](docs/getting-started.md) walks through
it with the full output, then runs a local build in the plugin's place.

## How it runs

kind-compose starts the binary as a plugin (HashiCorp go-plugin over gRPC) and calls `Inspect` and
`Render`. A render reads only its request and the fragment layers it names, each pinned and verified
by kind-compose: it builds the instance graph, settles each instance's features and inputs layer by
layer, renders each `compose.yml.tmpl` in dependency order with Go `text/template` and a fixed
function set (nothing that reads the clock, environment, network, filesystem or randomness), checks
that every instance keeps to its own names, merges the result, applies `patches:` last, and returns
the model, the outputs and the provenance. kind-compose caches on that.

Run by hand, the binary is a fragment author's command line: `check`, `pack` and `version`
([docs/cli.md](docs/cli.md)). To publish, pack a fragment and publish it with
[plugin-registry](https://github.com/blairham/plugin-registry); see
[Writing a fragment](docs/writing-fragments.md).

## Documentation

| | |
|---|---|
| [Getting started](docs/getting-started.md) | a project with two published fragments, rendered; a local build linked in |
| [Writing a fragment](docs/writing-fragments.md) | `fragment.yml`, the template, layers, capabilities, secrets, publishing |
| [Fragment catalog](docs/reference/fragments.md) | every fragment this repository publishes |
| [Command reference](docs/cli.md) | `check`, `pack` and `version` |
| [Design decisions](AGENTS.md#design-decisions-accepted-on-kind-compose-41) | why the renderer is built this way |

### Known gaps

- `kind-fragments check` renders only a fragment that requires nothing; one that requires others is
  checked and its templates parsed, and renders only in a project, where the registry has pinned
  what it requires.
- The published fragments are single-node: one ZooKeeper node, one Kafka broker, one PostgreSQL
  server, and the `postgres` fragment serves no TLS.
- The template function set is fixed; adding a function is a design change.

## Tests

```sh
make test   # go test -race ./..., Go only
```

`go test -race ./...` needs nothing but Go. The plugin test serves the test binary over real
go-plugin, so the handshake and gRPC are covered without kind-compose installed. End to end with
kind-compose: `kind-compose dev link` this build in place of the plugin, then `kind-compose config` a
project whose `fragments:` use fragments published to a local `oci-layout://` mirror
(`plugin-registry publish fragment -to=oci-layout:///...`), or the published ones as in
[Getting started](docs/getting-started.md).

## Contributing

Contributions are welcome; read [CONTRIBUTING.md](CONTRIBUTING.md) first. Contributions require a
signed [CLA](CLA.md). This project follows a [Code of Conduct](CODE_OF_CONDUCT.md).

## Security

Report vulnerabilities privately, never in a public issue; see [SECURITY.md](SECURITY.md), which also
says what the plugin can and cannot do.

Releases are signed with cosign and carry build provenance; see
[Verifying a release](SECURITY.md#verifying-a-release).

## License

[Apache License 2.0](LICENSE). See [NOTICE](NOTICE).
