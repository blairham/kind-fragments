// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"os"
	"strings"
)

// PackCommand writes a fragment's layer.
type PackCommand struct{ Meta }

// PackOptions are pack's options.
type PackOptions struct {
	Output string `long:"output" short:"o" default:"fragment.tar"`
}

// Name is the command's name.
func (c *PackCommand) Name() string { return cmdPack }

// Synopsis implements cli.Command.
func (c *PackCommand) Synopsis() string { return "Write a fragment's files as the tar to publish" }

// Help implements cli.Command.
func (c *PackCommand) Help() string {
	return helpText(`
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
`)
}

// Run implements cli.Command.
func (c *PackCommand) Run(args []string) int {
	var o PackOptions
	rest, ok := c.Parse(c.Name(), &o, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		c.UI.Error(c.Help())
		return 1
	}
	f, err := load(rest[0])
	var b []byte
	if err == nil {
		b, err = pack(f.Files)
	}
	if err == nil {
		err = os.WriteFile(o.Output, b, 0o644) //nolint:gosec // a tar to publish
	}
	if err != nil {
		c.UI.Error(Name + " " + cmdPack + ": " + err.Error())
		return 1
	}
	c.UI.Output(strings.Join(publishFlags(f.Manifest), " "))
	return 0
}
