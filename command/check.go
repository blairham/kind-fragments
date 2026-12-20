// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"

	"github.com/blairham/kind-fragments/internal/manifest"
	"github.com/blairham/kind-fragments/internal/render"
	"github.com/blairham/kind-fragments/internal/yamlx"
)

// CheckCommand checks a fragment and renders it alone.
type CheckCommand struct{ Meta }

// CheckOptions are check's options.
type CheckOptions struct {
	Instance string   `long:"instance" default:"x"`
	Set      []string `long:"set"`
	Feature  []string `long:"feature"`
}

// Name is the command's name.
func (c *CheckCommand) Name() string { return cmdCheck }

// Synopsis implements cli.Command.
func (c *CheckCommand) Synopsis() string { return "Check a fragment and print what it renders" }

// Help implements cli.Command.
func (c *CheckCommand) Help() string {
	return helpText(`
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
`)
}

// Run implements cli.Command.
func (c *CheckCommand) Run(args []string) int {
	var o CheckOptions
	rest, ok := c.Parse(c.Name(), &o, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		c.UI.Error(c.Help())
		return 1
	}
	out, err := c.check(rest[0], o)
	if err != nil {
		c.UI.Error(Name + " " + cmdCheck + ": " + err.Error())
		return 1
	}
	c.UI.Output(strings.TrimRight(out, "\n"))
	return 0
}

func (c *CheckCommand) check(dir string, o CheckOptions) (string, error) {
	f, err := load(dir)
	if err != nil {
		return "", err
	}
	m := f.Manifest
	if len(m.Requires) > 0 {
		texts := map[string]string{"compose": string(f.Template())}
		for n, out := range m.Outputs {
			texts["outputs."+n] = out.Value
		}
		for _, n := range slices.Sorted(maps.Keys(texts)) {
			if _, perr := template.New(n).Funcs(render.FuncNames()).Parse(texts[n]); perr != nil {
				return "", perr
			}
		}
		return fmt.Sprintf("%s: checked; it requires %s, so render it in a project",
			m.Name, strings.Join(slices.Sorted(maps.Keys(m.Requires)), ", ")), nil
	}
	with := map[string]any{}
	for _, s := range o.Set {
		k, v, found := strings.Cut(s, "=")
		if !found || k == "" {
			return "", fmt.Errorf("-set %q: want <input>=<value>", s)
		}
		var val any
		if err = yamlx.Unmarshal([]byte(v), &val, false); err != nil {
			return "", fmt.Errorf("-set %s: %w", s, err)
		}
		with[k] = val
	}
	withJSON, err := json.Marshal(with)
	if err != nil {
		return "", err
	}
	const addr = "ghcr.io/local/kind-compose/fragment/check"
	req := &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{{Address: addr, Layer: dir}},
		Instances: []*sourcev1.Instance{{Name: o.Instance, Address: addr, WithJson: withJSON, Features: o.Feature}},
	}
	resp, err := render.Render(req, func(string) (*manifest.Fragment, error) { return f, nil })
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Write(resp.GetCompose())
	if len(resp.GetOutputs()) > 0 {
		b.WriteString("\n# outputs\n")
		for _, k := range slices.Sorted(maps.Keys(resp.GetOutputs())) {
			fmt.Fprintf(&b, "# %s = %s\n", k, resp.GetOutputs()[k])
		}
	}
	return b.String(), nil
}
