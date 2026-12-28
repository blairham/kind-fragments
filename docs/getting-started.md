# Getting started

This walks through a kind-compose project that uses two published fragments, `postgres` and
`postgres-exporter`, and renders it with `kind-compose config`: no cluster is needed, because the
plugin's whole job is turning a project's `fragments:` into compose services. Then it runs a local
build of the plugin in place of the published one, and checks a fragment on its own.

## What you need

- [kind-compose](https://github.com/blairham/kind-compose) (`brew install blairham/tap/kind-compose`;
  this was run with v0.18.0). You do not install this plugin: kind-compose fetches, verifies and
  pins it.
- Go, for the local build in steps 3 and 4.

## 1. A project that uses fragments

In an empty directory, `kind-compose.yml`:

```yaml
requires:
  sources:
    kind-compose/source/fragments: "^0.6"
compose: compose.yaml
fragments:
  db:
    from: blairham/kind-compose/fragment/postgres
    version: "^0"
    with: {database: orders}
  metrics:
    from: blairham/kind-compose/fragment/postgres-exporter
    version: "^0"
```

and `compose.yaml`, the project's own service, reading the `db` instance's `host` output:

```yaml
services:
  api:
    image: nginx:1.27-alpine
    environment:
      DB_HOST: ${FRAGMENT_DB_HOST}
```

`kind-compose init` pins the plugin and both fragments in `kind-compose.lock`:

```sh
kind-compose init
```

```text
  ghcr.io/blairham/kind-compose/source/fragments 0.6.1
  ghcr.io/blairham/kind-compose/fragment/postgres 0.0.0
  ghcr.io/blairham/kind-compose/fragment/postgres-exporter 0.0.1
Wrote .../kind-compose.lock.
1 plugin(s) ready for darwin/arm64.
```

## 2. Render it

```sh
POSTGRES_PASSWORD=dev kind-compose config
```

`postgres` reads its password from the environment variable `password_env` names
(`POSTGRES_PASSWORD` by default) as a compose secret, so the value never enters the model. The
rendered project, named after its directory (here `proj`), with its `networks:` entries left out:

```yaml
name: proj
services:
  api:
    environment:
      DB_HOST: db
    image: nginx:1.27-alpine
  db:
    environment:
      POSTGRES_DB: orders
      POSTGRES_PASSWORD_FILE: /run/secrets/db-password
      POSTGRES_USER: postgres
    image: postgres:17-alpine
    secrets:
      - source: db-password
        target: /run/secrets/db-password
    volumes:
      - type: volume
        source: db-data
        target: /var/lib/postgresql/data
        volume: {}
    healthcheck:
      test:
        - CMD
        - pg_isready
        - -U
        - postgres
        - -d
        - orders
      timeout: 5s
      interval: 5s
      retries: 30
  metrics:
    environment:
      DATA_SOURCE_URI: db:5432/postgres?sslmode=prefer
      DATA_SOURCE_USER: postgres
    image: prometheuscommunity/postgres-exporter:v0.21.1
    x-kind-compose:
      secretEnv:
        DATA_SOURCE_PASS:
          composeSecret: db-password
volumes:
  db-data:
    name: proj_db-data
secrets:
  db-password:
    name: proj_db-password
    environment: POSTGRES_PASSWORD
```

`metrics` requires the `postgres` capability, and the project's own `db` instance filled it, so the
exporter points at `db` and reads its password through `x-kind-compose.secretEnv`. `api` got `db`
for `${FRAGMENT_DB_HOST}`. kind-compose explains what it rendered:

```sh
kind-compose fragments list
kind-compose fragments why fragments.db.with.database
```

```text
INSTANCE   FRAGMENT                                                   VERSION   FEATURES
db         ghcr.io/blairham/kind-compose/fragment/postgres            0.0.0
metrics    ghcr.io/blairham/kind-compose/fragment/postgres-exporter   0.0.1
fragments.db.with.database
  defaults   "postgres"
  project    "orders"   (wins)
```

`kind-compose up` deploys the same model to a cluster.

A fragment's inputs go under `with:` and its features under `features:`. For a Kafka fragment
published at an address of its owner's (`acme` here stands for one), with its `ui` feature on:

```yaml
# kind-compose.yml
fragments:
  events:                                  # the instance name: it prefixes every service
    from: acme/kind-compose/fragment/kafka
    version: "^2"
    with: {topics: [orders, refunds], partitions: 3}
    features: [+ui]
```

```yaml
# compose.yaml: the project's own service reads the fragment's output
services:
  api:
    image: api
    environment:
      KAFKA: ${FRAGMENT_EVENTS_BOOTSTRAP}
```

## 3. Run a local build of the plugin

From this checkout:

```sh
make build        # build/kind-fragments
```

then, in the project directory:

```sh
kind-compose dev link kind-compose/source/fragments <this checkout>/build/kind-fragments
POSTGRES_PASSWORD=dev kind-compose config
kind-compose dev unlink kind-compose/source/fragments
```

```text
ghcr.io/blairham/kind-compose/source/fragments now runs <this checkout>/build/kind-fragments (.../kind-compose/dev.yaml).
...
ghcr.io/blairham/kind-compose/source/fragments runs its pinned version again.
```

While linked, kind-compose prints a `DEV OVERRIDE` line naming the binary on every command, and
renders the project with it. The lock is never touched, and a frozen run (CI) refuses to start with
an override set.

## 4. Check a fragment on its own

`kind-fragments check` renders a fragment that requires nothing as one instance, and prints the
model and its outputs as a project would get them:

```sh
./build/kind-fragments check -set database=orders -instance db fragments/postgres
```

```text
secrets:
  db-password:
    environment: POSTGRES_PASSWORD
services:
  db:
    environment:
      POSTGRES_DB: orders
      POSTGRES_PASSWORD_FILE: /run/secrets/db-password
      POSTGRES_USER: postgres
    ...
    image: postgres:17-alpine
    ...
volumes:
  db-data: {}

# outputs
# db.database = orders
# db.host = db
# db.port = 5432
# db.user = postgres
```

## Next

- [Writing a fragment](writing-fragments.md): `fragment.yml`, the template, layers, capabilities,
  secrets, and publishing.
- [Fragment catalog](reference/fragments.md): every fragment this repository publishes.
- [Command reference](cli.md): `check`, `pack` and `version`.
