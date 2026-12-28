# Fragment catalog

The fragments this repository publishes, each from its directory under [`fragments/`](../../fragments)
and released on its own as `<name>/vX.Y.Z`. A project names one by its address, for example
`from: blairham/kind-compose/fragment/postgres`. The source of truth for every entry is its
`fragment.yml`; how to write one is in [Writing a fragment](../writing-fragments.md).

| Fragment | What it is | Provides | Requires |
| --- | --- | --- | --- |
| [`zookeeper`](#zookeeper) | Apache ZooKeeper, one node | | |
| [`kafka`](#kafka) | Apache Kafka, one broker | `kafka` (`bootstrap`) | `zk`: the `zookeeper` fragment |
| [`kafka-ui`](#kafka-ui) | kafka-ui, a web UI for one Kafka cluster | | `kafka`: the `kafka` capability, defaulting to the `kafka` fragment |
| [`postgres`](#postgres) | PostgreSQL, one server | `postgres` (`host`, `port`, `user`; secret `password`) | |
| [`postgres-exporter`](#postgres-exporter) | Prometheus's postgres exporter, for one PostgreSQL server | | `db`: the `postgres` capability, defaulting to the `postgres` fragment |

## zookeeper

| Input | Type | Default | |
| --- | --- | --- | --- |
| `tick_ms` | int | `2000` | The basic time unit, in milliseconds. |

| Output | Value |
| --- | --- |
| `connect` | `<instance>-1:2181`, the ensemble's connect string |

## kafka

| Input | Type | Default | |
| --- | --- | --- | --- |
| `topics` | list | `[]` | Topics to create once the broker is up (a one-shot service, `<instance>-topics`). |
| `partitions` | int | `1` | Partitions per topic. |
| `heap` | string | `512m` | |

| Feature | |
| --- | --- |
| `ui` | A kafka-ui service beside the broker. |

| Output | Value |
| --- | --- |
| `bootstrap` | `<instance>-1:9092`, the broker's bootstrap address |

It requires `zk` from `kind-compose/fragment/zookeeper` (`^0`), with `tick_ms: 3000`.

## kafka-ui

| Input | Type | Default | |
| --- | --- | --- | --- |
| `publish` | int | `0` | A host port to publish the UI on (its port 8080); 0 publishes none. |

| Output | Value |
| --- | --- |
| `url` | `http://<instance>:8080`, the UI's address inside the project |

It requires the `kafka` capability, so the project's own Kafka-compatible instance fills it (a kafka
fragment, or a target's MSK stand-in), and with none it makes a `kind-compose/fragment/kafka` (`^0.3`)
of its own.

## postgres

| Input | Type | Default | |
| --- | --- | --- | --- |
| `version` | string | `"17"` | The postgres image tag (a major version). |
| `user` | string | `postgres` | The superuser postgres creates. |
| `database` | string | `postgres` | The database postgres creates. |
| `password_env` | string | `POSTGRES_PASSWORD` | The environment variable (or .env entry) holding the superuser's password. |

| Output | Value |
| --- | --- |
| `host` | `<instance>`, the server's address inside the project |
| `port` | `5432` |
| `user` | the `user` input |
| `database` | the `database` input |

| Secret | |
| --- | --- |
| `password` | the compose secret `<instance>-password`, read from the environment variable `password_env` names, so the value never enters the model |

## postgres-exporter

| Input | Type | Default | |
| --- | --- | --- | --- |
| `database` | string | `postgres` | The database the exporter connects to. |
| `sslmode` | string | `prefer` | libpq's sslmode for the connection: `prefer` tries TLS and falls back to plaintext, so it reaches both a postgres fragment, which serves no TLS, and an RDS for PostgreSQL 15 or later, which refuses plaintext. The server is not authenticated; `verify-ca` or `verify-full` does that, given its CA. Also `disable` or `require`. |

| Output | Value |
| --- | --- |
| `metrics` | `http://<instance>:9187/metrics`, the exporter's metrics endpoint inside the project |

It requires the `postgres` capability, so the project's own instance fills it (a postgres fragment, or a
target's RDS stand-in), and with none it makes a `kind-compose/fragment/postgres` (`^0.0`) of its own.
The password reaches it through `x-kind-compose.secretEnv`, never as a value.
