# Writing a fragment

A fragment is a directory with a `fragment.yml` and a compose template, `compose.yml.tmpl`
([`fragments/`](../fragments) has the ones this repository publishes: `blairham/kind-compose/fragment/zookeeper`,
`kafka`, `kafka-ui`, which requires the `kafka` capability rather than the kafka fragment, `postgres`,
and `postgres-exporter`, which requires the `postgres` capability and reads its `password` secret):

```yaml
# fragment.yml
schema: 1
name: kafka
inputs:
  partitions: {type: int, default: 1}        # string, int, bool, list, map or any
  topics: {type: list, default: []}
  password: {type: string, required: true}   # required inputs have no default
features:
  ui: {description: A kafka-ui service}      # off unless on: true
  sasl: {with: {heap: 1g}}                   # an on feature can set inputs
requires:
  zk: {from: kind-compose/fragment/zookeeper, version: "^3", with: {tick_ms: 3000}}
outputs:
  bootstrap: {value: "{{ .Instance }}-1:9092"}
provides:
  kafka: {outputs: [bootstrap]}              # a capability, and the outputs it guarantees
compose: compose.yml.tmpl                    # the default
```

The template is Go [`text/template`](https://pkg.go.dev/text/template) over compose YAML. It sees:

| | |
| --- | --- |
| `.Instance` | the instance name; every service, volume, network, config and secret must be it or start with `<instance>-` |
| `.With.<input>` | the input, after every layer; naming an undeclared input is an error |
| `.Features.<name>`, `feature "<name>"` | whether a feature is on |
| `.Requires.<name>.Instance`, `.Requires.<name>.Outputs.<output>` | a requirement's instance name and outputs |

The functions are exactly `default`, `required`, `quote`, `toYaml`, `indent`, `join`, `list`, `has`
and `feature`: nothing that reads the clock, the environment, the network or random numbers, because
the same request must render the same model on every machine.

A value is settled by these layers, lowest first: the input's default, the `with:` of the fragment
that requires it, an on feature's `with:`, the project's `with:`, the preset, `kind-compose.local.yml`,
then `--set`. `kind-compose fragments why fragments.<instance>.with.<input>` shows every layer that
set one. A requirement shares the project's own instance of that fragment if it has one, and
otherwise gets its own, named `<requirer>-<requirement>` (`events-zk`).

A requirement can ask for a capability instead of one fragment:
`broker: {provides: kafka, from: kind-compose/fragment/kafka, version: "^0"}`. Any project instance
whose fragment `provides: kafka` fills it, so a project that runs another Kafka-compatible fragment
swaps it in by naming its own instance; `from` is only the default provider, made when the project
has none, and it must provide the capability too. Two project instances providing it is an error.
The template then reads only the outputs the capability guarantees, so it works with any provider.
`kind-compose fragments why fragments.<instance>.requires.<requirement>` shows which instance filled
it: `project` for the project's own, `defaults` for one made.

The provider can also be the target's. On a target whose provider declares services (kind-aws's MSK
stand-in, say), the project names one as an instance, `events: {target: aws, service: msk/events}`,
and it fills a requirement of any capability it provides. It renders no services, and its outputs
are the target's values.

A credential is never an output (`kind-compose config` prints outputs). A fragment hands one on as
a **secret**, naming one of its own compose secrets, and a capability guarantees secrets as it does
outputs:

```yaml
provides:
  postgres: {outputs: [host, port, user], secrets: [password]}
secrets:
  password: {composeSecret: "{{ .Instance }}-password"}
```

A requirer reads `.Requires.<name>.Secrets.<secret>`, a reference that kind-compose's
`x-kind-compose.secretEnv` takes as it is: `{composeSecret}` for a fragment's, `{secret, key}` for a
target's Secret:

```yaml
    x-kind-compose:
      secretEnv:
        DATA_SOURCE_PASS:
{{ toYaml .Requires.db.Secrets.password | indent 10 }}
```

Check it, then pack and publish it with [plugin-registry](https://github.com/blairham/plugin-registry):

```sh
kind-fragments check -set partitions=3 ./kafka      # renders a fragment that requires nothing
plugin-registry publish fragment -address=acme/kind-compose/fragment/kafka \
  -version=v2.1.0 -files=fragment.tar $(kind-fragments pack ./kafka)
```

`pack` writes a reproducible tar and prints the `-requires-fragment` flags `fragment.yml` means, so
what the registry records and what the renderer reads agree. Every command is in
[the command reference](cli.md), and the fragments this repository publishes, with their inputs and
outputs, are in [the fragment catalog](reference/fragments.md).
