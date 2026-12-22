// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
	"github.com/blairham/plugin-registry/address"

	"github.com/blairham/kind-fragments/internal/manifest"
)

// The layers, lowest first, as provenance names them. A requirement's layer
// is named by the requiring fragment's address instead.
const (
	layerDefaults = "defaults"
	layerFeatures = "features"
	layerProject  = "project"
	layerPreset   = "preset"
	layerLocal    = "local"
	layerCLI      = "cli"
	layerFragment = "fragment"
	layerPatches  = "patches"
)

// instance is one rendered use of a fragment: the project's, or one a
// requirement made.
type instance struct {
	frag     *manifest.Fragment
	with     map[string]any
	features map[string]bool
	// requires is each requirement's instance, by the name the manifest
	// gives it.
	requires map[string]*instance
	outputs  map[string]string
	name     string
	address  string
	// madeBy is the instance whose requirement made this one; empty for
	// the project's own.
	madeBy string
	// provides is each capability the instance provides, with the outputs
	// it guarantees: its fragment's provides:, or what its target declared.
	provides map[string][]string
	// providesSecrets is each capability's guaranteed secrets, as provides is
	// its outputs.
	providesSecrets map[string][]string
	// secrets are its credentials as secretEnv takes them (kind-compose #92):
	// {secret, key} for a target's, {composeSecret} for a fragment's, set
	// when it renders.
	secrets map[string]map[string]string
	// target is set for an instance the target provides (kind-compose
	// #84), which has no fragment: it renders nothing, and its outputs
	// are the values the request gave.
	target string
}

// where names i in errors.
func (i *instance) where() string {
	if i.target != "" {
		return i.name + " (" + i.target + ")"
	}
	return i.name + " (" + i.frag.Manifest.Name + ")"
}

// setting is one layer's value for one path, for provenance.
type setting struct {
	value any
	layer string
}

// graph holds every instance a render makes, and the provenance of their
// inputs and features.
type graph struct {
	req       *sourcev1.RenderRequest
	fragments map[string]*manifest.Fragment
	byName    map[string]*instance
	byAddress map[string]*instance // the project's own, for sharing
	// byCapability is the project's own instances that provide each
	// capability, for sharing by capability.
	byCapability map[string][]*instance
	provenance   map[string][]setting
	order        []*instance // requirements before what requires them
}

// build makes the project's selected instances, and every instance their
// requirements need, with their inputs and features layered.
func build(req *sourcev1.RenderRequest, fragments map[string]*manifest.Fragment) (*graph, error) {
	g := &graph{
		req: req, fragments: fragments,
		byName: map[string]*instance{}, byAddress: map[string]*instance{},
		byCapability: map[string][]*instance{}, provenance: map[string][]setting{},
	}
	selected, err := g.selected()
	if err != nil {
		return nil, err
	}
	// The project's own instances first, so a requirement shares one of
	// them, whichever order they come in.
	for _, in := range req.GetInstances() {
		i, err := g.projectInstance(in)
		if err != nil {
			return nil, err
		}
		g.byName[i.name] = i
		if _, dup := g.byAddress[i.address]; !dup && i.address != "" {
			g.byAddress[i.address] = i
		}
		for _, c := range slices.Sorted(maps.Keys(i.provides)) {
			g.byCapability[c] = append(g.byCapability[c], i)
		}
	}
	for _, in := range req.GetInstances() {
		if selected[in.GetName()] {
			if err := g.visit(g.byName[in.GetName()], nil); err != nil {
				return nil, err
			}
		}
	}
	return g, nil
}

// projectInstance is one of the request's instances: of a pinned fragment,
// or one the target provides.
func (g *graph) projectInstance(in *sourcev1.Instance) (*instance, error) {
	if p := in.GetProvided(); p != nil {
		i := &instance{
			name: in.GetName(), target: "target " + p.GetTarget() + ": " + p.GetService(),
			provides: map[string][]string{}, outputs: map[string]string{},
			providesSecrets: map[string][]string{}, secrets: map[string]map[string]string{},
		}
		maps.Copy(i.outputs, p.GetOutputs())
		for k, s := range p.GetSecrets() {
			i.secrets[k] = map[string]string{"secret": s.GetSecret(), "key": s.GetKey()}
		}
		for c, guaranteed := range p.GetCapabilities() {
			for _, o := range guaranteed.GetOutputs() {
				if _, ok := i.outputs[o]; !ok {
					return nil, fmt.Errorf("%s guarantees %s for %s and has no such output", i.where(), o, c)
				}
			}
			for _, s := range guaranteed.GetSecrets() {
				if _, ok := i.secrets[s]; !ok {
					return nil, fmt.Errorf("%s guarantees secret %s for %s and has no such secret", i.where(), s, c)
				}
			}
			i.provides[c] = guaranteed.GetOutputs()
			i.providesSecrets[c] = guaranteed.GetSecrets()
		}
		return i, nil
	}
	f, ok := g.fragments[in.GetAddress()]
	if !ok {
		return nil, fmt.Errorf("instance %s: fragment %s is not in the request", in.GetName(), in.GetAddress())
	}
	return fragmentInstance(in.GetName(), in.GetAddress(), f), nil
}

// fragmentInstance is an instance of the fragment f, at addr.
func fragmentInstance(name, addr string, f *manifest.Fragment) *instance {
	i := &instance{
		name: name, address: addr, frag: f,
		provides: map[string][]string{}, providesSecrets: map[string][]string{},
	}
	for c, guaranteed := range f.Manifest.Provides {
		i.provides[c] = guaranteed.Outputs
		i.providesSecrets[c] = guaranteed.Secrets
	}
	return i
}

// selected are the instances the preset runs; every one without a preset,
// or with one that names none.
func (g *graph) selected() (map[string]bool, error) {
	all := map[string]bool{}
	for _, in := range g.req.GetInstances() {
		all[in.GetName()] = true
	}
	names := g.req.GetPreset().GetFragments()
	if len(names) == 0 {
		return all, nil
	}
	out := map[string]bool{}
	for _, n := range names {
		if !all[n] {
			return nil, fmt.Errorf("preset %s: no instance %s", g.req.GetPreset().GetName(), n)
		}
		out[n] = true
	}
	return out, nil
}

// visit settles i after everything it requires: its requirements' instances,
// then its features and inputs. path is the chain of instances that led to
// i, for naming a cycle.
func (g *graph) visit(i *instance, path []*instance) error {
	// A fragment already on the path is a cycle, whether the requirement
	// shares that instance or would make another of the same fragment.
	for _, p := range path {
		if p == i || (p.address != "" && p.address == i.address) {
			names := make([]string, 0, len(path)+1)
			for _, q := range path {
				names = append(names, q.name)
			}
			return fmt.Errorf("fragments require each other: %s", strings.Join(append(names, i.name), " → "))
		}
	}
	if i.requires != nil {
		return nil // settled already
	}
	path = append(path, i)
	i.requires = map[string]*instance{}
	if i.target != "" {
		// Provided: it requires nothing and takes no inputs or features.
		if err := g.refuseLayers(i); err != nil {
			return err
		}
		g.order = append(g.order, i)
		return nil
	}
	for _, n := range slices.Sorted(maps.Keys(i.frag.Manifest.Requires)) {
		dep, err := g.requirement(i, n)
		if err != nil {
			return err
		}
		if err := g.visit(dep, path); err != nil {
			return err
		}
		i.requires[n] = dep
	}
	if err := g.layer(i); err != nil {
		return err
	}
	g.order = append(g.order, i)
	return nil
}

// requirement is the instance that satisfies i's requirement n. For a
// requirement of a capability, that is the project's one instance providing
// it, if there is one. Otherwise it is the project's own instance of the
// fragment the requirement names, else one made for i, named <i>-<n>; for a
// capability that fragment is the default provider and must provide it.
func (g *graph) requirement(i *instance, n string) (*instance, error) {
	c := i.frag.Manifest.Requires[n].Provides
	if c == "" {
		return g.byFragment(i, n)
	}
	switch providers := g.byCapability[c]; len(providers) {
	case 0:
	case 1:
		g.note(i, "requires."+n, layerProject, providers[0].name)
		return providers[0], nil
	default:
		names := make([]string, 0, len(providers))
		for _, p := range providers {
			names = append(names, p.name)
		}
		slices.Sort(names)
		return nil, fmt.Errorf("%s requires %s (as %s), which instances %s all provide: keep one",
			i.name, c, n, strings.Join(names, " and "))
	}
	dep, err := g.byFragment(i, n)
	if err != nil {
		return nil, err
	}
	if _, ok := dep.provides[c]; !ok {
		return nil, fmt.Errorf("%s requires %s (as %s), and its default, %s, does not provide it",
			i.name, c, n, dep.address)
	}
	// The default made for i, or the project's own instance of it.
	layer := layerDefaults
	if dep.madeBy == "" {
		layer = layerProject
	}
	g.note(i, "requires."+n, layer, dep.name)
	return dep, nil
}

// byFragment is the instance of the fragment i's requirement n names: the
// project's own instance of it if it has one, else one made for i, named
// <i>-<n>.
func (g *graph) byFragment(i *instance, n string) (*instance, error) {
	r := i.frag.Manifest.Requires[n]
	self, err := address.Parse(i.address, address.Defaults{})
	if err != nil {
		return nil, fmt.Errorf("instance %s: %w", i.name, err)
	}
	a, err := address.Parse(r.From, address.Defaults{Registry: self.Registry, Namespace: self.Namespace})
	if err != nil {
		return nil, fmt.Errorf("%s requires.%s: %w", i.address, n, err)
	}
	addr := a.String()
	if shared, ok := g.byAddress[addr]; ok {
		return shared, nil
	}
	f, ok := g.fragments[addr]
	if !ok {
		return nil, fmt.Errorf("%s requires %s (as %s), which the request does not pin: run kind-compose update",
			i.address, addr, n)
	}
	name := i.name + "-" + strings.ToLower(strings.ReplaceAll(n, "_", "-"))
	if made, ok := g.byName[name]; ok {
		if made.madeBy == i.name && made.address == addr {
			return made, nil
		}
		return nil, fmt.Errorf("%s's requirement %s would be instance %s, which is already %s's",
			i.name, n, name, made.address)
	}
	made := fragmentInstance(name, addr, f)
	made.madeBy = i.name
	g.byName[name] = made
	return made, nil
}

// layer sets i's features, then its inputs, from every layer in order, and
// records each setting's provenance.
func (g *graph) layer(i *instance) error {
	if err := g.layerFeatures(i); err != nil {
		return err
	}
	return g.layerInputs(i)
}

// refuseLayers refuses inputs or features any layer gives i, an instance
// the target provides: it has none, and silently dropping them would hide
// a mistake. kind-compose.yml cannot give them; a preset, the local file
// and --set or --feature can.
func (g *graph) refuseLayers(i *instance) error {
	for _, l := range []struct {
		layer    string
		with     []byte
		features []string
	}{
		{layerPreset, g.req.GetPreset().GetWithJson()[i.name], g.req.GetPreset().GetFeatures()[i.name].GetFeatures()},
		{layerLocal, g.req.GetLocal().GetWithJson()[i.name], g.req.GetLocal().GetFeatures()[i.name].GetFeatures()},
		{layerCLI, g.req.GetCli().GetWithJson()[i.name], g.req.GetCli().GetFeatures()[i.name].GetFeatures()},
	} {
		if len(l.with) > 0 || len(l.features) > 0 {
			return fmt.Errorf("%s: %s is provided by its target, and takes no inputs or features", l.layer, i.where())
		}
	}
	return nil
}

// toggles is one layer's feature toggles for i: +name or -name.
type toggles struct {
	layer string
	list  []string
}

func (g *graph) layerFeatures(i *instance) error {
	m := i.frag.Manifest
	i.features = map[string]bool{}
	for _, n := range slices.Sorted(maps.Keys(m.Features)) {
		i.features[n] = m.Features[n].On
		g.note(i, "features."+n, layerDefaults, m.Features[n].On)
	}
	var layers []toggles
	if i.madeBy != "" {
		layers = append(layers, toggles{g.byName[i.madeBy].address, g.requirementOf(i).Features})
	} else {
		layers = append(layers, toggles{layerProject, g.instanceRequest(i.name).GetFeatures()})
	}
	layers = append(layers,
		toggles{layerPreset, g.req.GetPreset().GetFeatures()[i.name].GetFeatures()},
		toggles{layerLocal, g.req.GetLocal().GetFeatures()[i.name].GetFeatures()},
		toggles{layerCLI, g.req.GetCli().GetFeatures()[i.name].GetFeatures()},
	)
	for _, l := range layers {
		for _, t := range l.list {
			if len(t) < 2 || (t[0] != '+' && t[0] != '-') {
				return fmt.Errorf("%s: feature %q of %s is not +name or -name", l.layer, t, i.name)
			}
			n := t[1:]
			if _, ok := m.Features[n]; !ok {
				return fmt.Errorf("%s: %s (%s) has no feature %s%s", l.layer, i.name, m.Name, n,
					suggest(n, slices.Collect(maps.Keys(m.Features))))
			}
			i.features[n] = t[0] == '+'
			g.note(i, "features."+n, l.layer, t[0] == '+')
		}
	}
	return nil
}

// inputs is one layer's inputs for i.
type inputs struct {
	with  map[string]any
	layer string
}

func (g *graph) layerInputs(i *instance) error {
	m := i.frag.Manifest
	i.with = map[string]any{}
	for _, n := range slices.Sorted(maps.Keys(m.Inputs)) {
		i.with[n] = m.Inputs[n].Default
		if m.Inputs[n].Default != nil {
			g.note(i, "with."+n, layerDefaults, m.Inputs[n].Default)
		}
	}
	layers, err := g.inputLayers(i)
	if err != nil {
		return err
	}
	for _, l := range layers {
		if aerr := g.applyInputs(i, l); aerr != nil {
			return aerr
		}
	}
	var errs []error
	for _, n := range slices.Sorted(maps.Keys(m.Inputs)) {
		if m.Inputs[n].Required && i.with[n] == nil {
			errs = append(errs, fmt.Errorf("%s (%s) needs input %s: give it in the project's with", i.name, m.Name, n))
		}
	}
	return errors.Join(errs...)
}

// inputLayers is every layer of inputs above the defaults for i, lowest
// first.
func (g *graph) inputLayers(i *instance) ([]inputs, error) {
	m := i.frag.Manifest
	layers := []inputs{}
	if i.madeBy != "" {
		layers = append(layers, inputs{g.requirementOf(i).With, g.byName[i.madeBy].address})
	}
	for _, n := range slices.Sorted(maps.Keys(m.Features)) {
		if i.features[n] {
			layers = append(layers, inputs{m.Features[n].With, layerFeatures})
		}
	}
	for _, l := range []struct {
		layer string
		raw   []byte
	}{
		{raw: g.instanceRequest(i.name).GetWithJson(), layer: layerProject},
		{raw: g.req.GetPreset().GetWithJson()[i.name], layer: layerPreset},
		{raw: g.req.GetLocal().GetWithJson()[i.name], layer: layerLocal},
		{raw: g.req.GetCli().GetWithJson()[i.name], layer: layerCLI},
	} {
		if len(l.raw) == 0 {
			continue
		}
		var with map[string]any
		if err := json.Unmarshal(l.raw, &with); err != nil {
			return nil, fmt.Errorf("%s: inputs of %s: %w", l.layer, i.name, err)
		}
		layers = append(layers, inputs{with, l.layer})
	}
	return layers, nil
}

// applyInputs sets one layer's inputs on i, checking each is declared and of
// its type.
func (g *graph) applyInputs(i *instance, l inputs) error {
	m := i.frag.Manifest
	for _, n := range slices.Sorted(maps.Keys(l.with)) {
		in, ok := m.Inputs[n]
		if !ok {
			return fmt.Errorf("%s: %s (%s) has no input %s%s", l.layer, i.name, m.Name, n,
				suggest(n, slices.Collect(maps.Keys(m.Inputs))))
		}
		v := normalize(l.with[n])
		if err := manifest.CheckType(in.Type, v); err != nil {
			return fmt.Errorf("%s: %s.%s: %w", l.layer, i.name, n, err)
		}
		i.with[n] = v
		g.note(i, "with."+n, l.layer, v)
	}
	return nil
}

// normalize gives a value the shapes JSON decoding gives it, so a feature's
// or requirement's with: (read as YAML) type-checks like a project's.
func normalize(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return v
	}
	return out
}

func (g *graph) instanceRequest(name string) *sourcev1.Instance {
	for _, in := range g.req.GetInstances() {
		if in.GetName() == name {
			return in
		}
	}
	return nil
}

func (g *graph) requirementOf(i *instance) manifest.Requirement {
	by := g.byName[i.madeBy]
	for _, n := range slices.Sorted(maps.Keys(by.frag.Manifest.Requires)) {
		if by.name+"-"+strings.ToLower(strings.ReplaceAll(n, "_", "-")) == i.name {
			return by.frag.Manifest.Requires[n]
		}
	}
	return manifest.Requirement{}
}

// note records one layer's setting of one of i's values.
func (g *graph) note(i *instance, what, layer string, v any) {
	p := "fragments." + i.name + "." + what
	g.provenance[p] = append(g.provenance[p], setting{layer: layer, value: v})
}

// suggest is ", did you mean <closest>?" when one is close enough.
func suggest(n string, names []string) string {
	best, dist := "", -1
	for _, c := range slices.Sorted(slices.Values(names)) {
		if d := editDistance(n, c); dist < 0 || d < dist {
			best, dist = c, d
		}
	}
	if best == "" || dist > max(2, len(n)/3) {
		return ""
	}
	return "; did you mean " + best + "?"
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
