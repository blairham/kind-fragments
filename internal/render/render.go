// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package render turns a kind-compose render request into a compose model:
// each instance's fragment template, rendered over its layered inputs and
// features, merged, then patched. It is pure: the request is all it reads,
// and one request always gives one answer.
package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
	"sigs.k8s.io/yaml"

	"github.com/blairham/kind-fragments/internal/manifest"
	"github.com/blairham/kind-fragments/internal/yamlx"
)

// sections are the top-level keys a fragment's model may have; kind-compose
// refuses any other.
var sections = []string{"services", "volumes", "networks", "configs", "secrets"}

// Open reads the fragment at a pinned layer path. Tests replace it.
type Open func(layer string) (*manifest.Fragment, error)

// Render answers req.
func Render(req *sourcev1.RenderRequest, open Open) (*sourcev1.RenderResponse, error) {
	fragments := map[string]*manifest.Fragment{}
	for _, f := range req.GetFragments() {
		m, err := open(f.GetLayer())
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", f.GetAddress(), f.GetVersion(), err)
		}
		fragments[f.GetAddress()] = m
	}
	g, err := build(req, fragments)
	if err != nil {
		return nil, err
	}
	model := map[string]any{}
	owner := map[string]string{} // section.key → instance
	resp := &sourcev1.RenderResponse{Outputs: map[string]string{}}
	for _, i := range g.order {
		if rerr := renderInstance(i, model, owner); rerr != nil {
			return nil, rerr
		}
		for _, n := range slices.Sorted(maps.Keys(i.outputs)) {
			resp.Outputs[i.name+"."+n] = i.outputs[n]
		}
	}
	for n, p := range req.GetPatches() {
		warning, perr := g.patch(model, owner, p)
		if perr != nil {
			return nil, fmt.Errorf("patches[%d] (%s %s): %w", n, p.GetOp(), p.GetPath(), perr)
		}
		if warning != "" {
			resp.Warnings = append(resp.Warnings, warning)
		}
	}
	if resp.Compose, err = yaml.Marshal(model); err != nil {
		return nil, err
	}
	if resp.Provenance, err = g.provenanceOf(); err != nil {
		return nil, err
	}
	return resp, nil
}

// data is what a template sees.
type data struct {
	With     map[string]any
	Features map[string]bool
	Requires map[string]required
	Instance string
}

// required is what a template sees of one requirement.
type required struct {
	Outputs map[string]string
	// Secrets are its credentials by name, each a map secretEnv takes as it
	// is: {composeSecret} or {secret, key} (kind-compose #92).
	Secrets  map[string]map[string]string
	Instance string
}

// renderInstance renders i's compose template and outputs, checks the model
// keeps to i's names, and adds it to model.
func renderInstance(i *instance, model map[string]any, owner map[string]string) error {
	if i.target != "" {
		return nil // the target provides it: no model, and its outputs are given
	}
	d := data{Instance: i.name, With: i.with, Features: i.features, Requires: map[string]required{}}
	for n, dep := range i.requires {
		d.Requires[n] = required{Instance: dep.name, Outputs: outputsFor(i, n, dep), Secrets: secretsFor(i, n, dep)}
	}
	where := i.where()
	text, err := execute(i, "compose", string(i.frag.Template()), d)
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	var m map[string]any
	if uerr := yamlx.Unmarshal([]byte(text), &m, false); uerr != nil {
		return fmt.Errorf("%s: the rendered template is not YAML: %w", where, uerr)
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if merr := merge(i.name, k, m[k], model, owner); merr != nil {
			return fmt.Errorf("%s: %w", where, merr)
		}
	}
	i.outputs = map[string]string{}
	for _, n := range slices.Sorted(maps.Keys(i.frag.Manifest.Outputs)) {
		v, oerr := execute(i, "outputs."+n, i.frag.Manifest.Outputs[n].Value, d)
		if oerr != nil {
			return fmt.Errorf("%s: %w", where, oerr)
		}
		i.outputs[n] = v
	}
	return renderSecrets(i, m, d)
}

// renderSecrets renders each of i's secrets: the compose secret it names must
// be one the instance's own model defines, which kind-compose then renders
// and resolves for secretEnv.
func renderSecrets(i *instance, m map[string]any, d data) error {
	i.secrets = map[string]map[string]string{}
	defined, ok := m["secrets"].(map[string]any)
	if !ok {
		defined = nil // no secrets section: every secret is undefined
	}
	for _, n := range slices.Sorted(maps.Keys(i.frag.Manifest.Secrets)) {
		v, err := execute(i, "secrets."+n, i.frag.Manifest.Secrets[n].ComposeSecret, d)
		if err != nil {
			return fmt.Errorf("%s: %w", i.where(), err)
		}
		if _, ok := defined[v]; !ok {
			return fmt.Errorf("%s: secrets.%s names compose secret %q, which its model does not define", i.where(), n, v)
		}
		i.secrets[n] = map[string]string{"composeSecret": v}
	}
	return nil
}

// outputsFor is what i's requirement n may read of dep's outputs: all of
// them, or for a requirement of a capability only those dep guarantees for
// it, so a requirer never depends on what one provider happens to offer.
func outputsFor(i *instance, n string, dep *instance) map[string]string {
	c := i.frag.Manifest.Requires[n].Provides
	if c == "" {
		return dep.outputs
	}
	out := map[string]string{}
	for _, o := range dep.provides[c] {
		out[o] = dep.outputs[o]
	}
	return out
}

// secretsFor is what i's requirement n may read of dep's secrets, as
// outputsFor is for its outputs.
func secretsFor(i *instance, n string, dep *instance) map[string]map[string]string {
	c := i.frag.Manifest.Requires[n].Provides
	if c == "" {
		return dep.secrets
	}
	out := map[string]map[string]string{}
	for _, s := range dep.providesSecrets[c] {
		out[s] = dep.secrets[s]
	}
	return out
}

// merge adds the section k of instance inst's model to model, refusing a
// section a fragment may not have, a name that is not the instance's, and a
// name another instance already has.
func merge(inst, k string, v any, model map[string]any, owner map[string]string) error {
	if !slices.Contains(sections, k) {
		return fmt.Errorf("a fragment's model has only %s; it has %s", strings.Join(sections, ", "), k)
	}
	if v == nil {
		return nil
	}
	section, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s is not a map", k)
	}
	into, ok := model[k].(map[string]any)
	if !ok {
		into = map[string]any{}
		model[k] = into
	}
	for _, n := range slices.Sorted(maps.Keys(section)) {
		if n != inst && !strings.HasPrefix(n, inst+"-") {
			return fmt.Errorf("%s.%s does not start with the instance name, %s", k, n, inst)
		}
		if other, dup := owner[k+"."+n]; dup {
			return fmt.Errorf("%s.%s is %s's too", k, n, other)
		}
		owner[k+"."+n] = inst
		into[n] = section[n]
	}
	return nil
}

func execute(i *instance, name, text string, d data) (string, error) {
	t, err := template.New(name).Option("missingkey=error").Funcs(funcs(i.features)).Parse(text)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, d); err != nil {
		return "", err
	}
	return b.String(), nil
}

// provenanceOf is every recorded value's settings, by path.
func (g *graph) provenanceOf() ([]*sourcev1.Provenance, error) {
	out := make([]*sourcev1.Provenance, 0, len(g.provenance))
	for _, p := range slices.Sorted(maps.Keys(g.provenance)) {
		pr := &sourcev1.Provenance{Path: p}
		for _, s := range g.provenance[p] {
			b, err := json.Marshal(s.value)
			if err != nil {
				return nil, err
			}
			pr.Settings = append(pr.Settings, &sourcev1.Setting{Layer: s.layer, ValueJson: b})
		}
		out = append(out, pr)
	}
	return out, nil
}

// errNoTarget is a patch whose target is missing.
var errNoTarget = errors.New("no such value in the rendered model")
