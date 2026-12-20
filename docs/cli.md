# Command reference

<!-- Generated from the commands' own help by `make docs`. Do not edit by hand. -->

```
kind-fragments <command> [options]
```

kind-compose starts the binary itself, to render a project's `fragments:`;
these commands are for a fragment's author. Errors go to standard error and the exit
code is 1.

| Command | What it does |
| --- | --- |
| [`check`](#check) | Check a fragment and print what it renders |
| [`pack`](#pack) | Write a fragment's files as the tar to publish |
| [`version`](#version) | Print the version |

## check

Check a fragment and print what it renders.

```text
Usage: kind-fragments check [options] <dir>

  Check the fragment whose files are in dir (fragment.yml at its root) and,
  when it requires no other fragment, render it as one instance and print
  the compose model and its outputs, as a project would get them. A
  fragment that requires others is checked and its templates parsed; render
  it in a project, where the registry has pinned what it requires.

Options:

  -instance=<name>
    The instance name to render as. Defaults to x.

  -set=<input>=<value>
    An input, read as YAML (3 is a number, [a, b] a list). Repeatable.

  -feature=+<name>
    Turn a feature on (+) or off (-). Repeatable.
```

## pack

Write a fragment's files as the tar to publish.

```text
Usage: kind-fragments pack [options] <dir>

  Check the fragment in dir, as check does, then write its files as one tar:
  the layer plugin-registry publishes. The tar depends only on the files
  (sorted, with no times, owners or modes of their own), so packing the
  same files twice gives the same digest. Dot-files are left out.

  It prints the -requires-fragment flags fragment.yml's requires: means,
  for plugin-registry publish fragment, so what the registry records and
  what the renderer reads cannot disagree:

    plugin-registry publish fragment -address=acme/kind-compose/fragment/kafka \
      -version=v2.1.0 -files=fragment.tar $(kind-fragments pack ./kafka)

Options:

  -o, -output=<path>
    Where to write the tar. Defaults to fragment.tar.
```

## version

Print the version.

```text
Usage: kind-fragments version
```
