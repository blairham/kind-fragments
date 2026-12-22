// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package manifest reads a fragment: its fragment.yml and the templates it
// names, from the tar the registry stores as the fragment's one layer.
package manifest

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/blairham/kind-fragments/internal/yamlx"
)

// File is the manifest's name at the root of a fragment's files.
const File = "fragment.yml"

// Schema is the one manifest schema this renderer reads.
const Schema = 1

// The input types a manifest may declare.
const (
	TypeString = "string"
	TypeInt    = "int"
	TypeBool   = "bool"
	TypeList   = "list"
	TypeMap    = "map"
	TypeAny    = "any"
)

var types = []string{TypeString, TypeInt, TypeBool, TypeList, TypeMap, TypeAny}

// A name is what an input, feature, requirement or output is called: a
// template reads it as .With.<name>, so it must be a Go identifier, and the
// project reads an output as part of a variable name.
var name = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// Manifest is fragment.yml.
type Manifest struct {
	Inputs   map[string]Input       `json:"inputs,omitempty"`
	Features map[string]Feature     `json:"features,omitempty"`
	Requires map[string]Requirement `json:"requires,omitempty"`
	Outputs  map[string]Output      `json:"outputs,omitempty"`
	// Secrets are the credentials it hands on (kind-compose #92), each one of its
	// own compose secrets: a reference, never a value.
	Secrets map[string]Secret `json:"secrets,omitempty"`
	// Provides names the capabilities this fragment provides ("kafka"), each
	// with the outputs it guarantees a requirer of that capability.
	Provides map[string]Capability `json:"provides,omitempty"`
	// Name is the fragment's own name, as its address ends.
	Name string `json:"name"`
	// Compose is the compose template, relative to the fragment's root.
	// Defaults to compose.yml.tmpl: a template is not YAML until it is rendered.
	Compose     string `json:"compose,omitempty"`
	Description string `json:"description,omitempty"`
	Schema      int    `json:"schema"`
}

// Input is one value a project passes with with:.
type Input struct {
	Default     any    `json:"default,omitempty"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// Feature is one of the owner's toggles. Turned on, its with: sets inputs
// above the defaults and below everything the project sets.
type Feature struct {
	With        map[string]any `json:"with,omitempty"`
	Description string         `json:"description,omitempty"`
	On          bool           `json:"on,omitempty"`
}

// Requirement is a fragment this one needs, by the name its templates use
// (.Requires.<name>). The registry pins its version; this says only which
// fragment it is and the inputs this one gives it.
type Requirement struct {
	With map[string]any `json:"with,omitempty"`
	// From is its address and Version the range this fragment accepts, as
	// -requires-fragment gives them to `plugin-registry publish fragment`
	// (`kind-fragments pack` prints that flag).
	From     string   `json:"from"`
	Version  string   `json:"version"`
	Features []string `json:"features,omitempty"`
	// Provides, when set, makes this a requirement of a capability: the
	// project's instance that provides it satisfies it, whatever its
	// fragment, and From is only the default provider. The requirer then
	// reads only the outputs the provider guarantees for that capability.
	Provides string `json:"provides,omitempty"`
}

// Capability is what a fragment guarantees for one capability it provides.
type Capability struct {
	// Outputs are the outputs a requirer of the capability may read; each is
	// one of the fragment's outputs.
	Outputs []string `json:"outputs"`
	// Secrets are the secrets a requirer may read; each is one of the
	// fragment's secrets.
	Secrets []string `json:"secrets,omitempty"`
}

// Output is one value the fragment hands on: a template rendered with the
// compose template's data.
type Output struct {
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

// Secret is one credential the fragment hands on: ComposeSecret is a template,
// rendered as an output is, naming one of the instance's own compose secrets.
type Secret struct {
	ComposeSecret string `json:"composeSecret"`
	Description   string `json:"description,omitempty"`
}

// Fragment is a read fragment: its manifest and its files.
type Fragment struct {
	Files    map[string][]byte
	Manifest Manifest
}

// Template is the compose template's text.
func (f *Fragment) Template() []byte { return f.Files[f.composePath()] }

func (f *Fragment) composePath() string {
	if f.Manifest.Compose == "" {
		return "compose.yml.tmpl"
	}
	return path.Clean(f.Manifest.Compose)
}

// Open reads the fragment whose files are the tar at p.
func Open(p string) (*Fragment, error) {
	b, err := os.ReadFile(p) //nolint:gosec // a layer the host verified
	if err != nil {
		return nil, err
	}
	return Read(bytes.NewReader(b))
}

// maxFile bounds one file, so a malformed layer cannot exhaust memory.
const maxFile = 16 << 20

// Read reads a fragment from a tar of its files.
func Read(r io.Reader) (*Fragment, error) {
	files := map[string][]byte{}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("fragment files: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size > maxFile {
			return nil, fmt.Errorf("fragment files: %s is over %d bytes", h.Name, maxFile)
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxFile))
		if err != nil {
			return nil, err
		}
		files[path.Clean(strings.TrimPrefix(h.Name, "./"))] = b
	}
	return FromFiles(files)
}

// FromFiles is the fragment whose files are files, by slash path.
func FromFiles(files map[string][]byte) (*Fragment, error) {
	raw, ok := files[File]
	if !ok {
		return nil, fmt.Errorf("the fragment has no %s at its root", File)
	}
	var m Manifest
	if err := yamlx.Unmarshal(raw, &m, true); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	f := &Fragment{Manifest: m, Files: files}
	if err := f.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	return f, nil
}

func (f *Fragment) check() error {
	m := f.Manifest
	if m.Schema != Schema {
		return fmt.Errorf("schema %d; this renderer reads schema %d", m.Schema, Schema)
	}
	if m.Name == "" {
		return errors.New("name: is required")
	}
	if _, ok := f.Files[f.composePath()]; !ok {
		return fmt.Errorf("compose: %s is not among the fragment's files", f.composePath())
	}
	var errs []error
	for _, n := range slices.Sorted(maps.Keys(m.Inputs)) {
		errs = append(errs, checkInput(n, m.Inputs[n]))
	}
	for _, n := range slices.Sorted(maps.Keys(m.Features)) {
		errs = append(errs, checkName("features", n))
		for in := range m.Features[n].With {
			if _, ok := m.Inputs[in]; !ok {
				errs = append(errs, fmt.Errorf("features.%s.with.%s: no input %s", n, in, in))
			}
		}
	}
	for _, n := range slices.Sorted(maps.Keys(m.Requires)) {
		errs = append(errs, checkName("requires", n))
		if m.Requires[n].From == "" {
			errs = append(errs, fmt.Errorf("requires.%s.from: is required", n))
		}
		if m.Requires[n].Version == "" {
			errs = append(errs, fmt.Errorf("requires.%s.version: is required", n))
		}
		if c := m.Requires[n].Provides; c != "" && !name.MatchString(c) {
			errs = append(errs, fmt.Errorf("requires.%s.provides: %q: a name is a letter, then letters, digits or _", n, c))
		}
	}
	errs = append(errs, checkProvides(m)...)
	for _, n := range slices.Sorted(maps.Keys(m.Outputs)) {
		errs = append(errs, checkName("outputs", n))
		if m.Outputs[n].Value == "" {
			errs = append(errs, fmt.Errorf("outputs.%s.value: is required", n))
		}
	}
	return errors.Join(errs...)
}

// checkProvides checks each capability's name and that the outputs it
// guarantees are the fragment's own.
func checkProvides(m Manifest) []error {
	var errs []error
	for _, c := range slices.Sorted(maps.Keys(m.Provides)) {
		errs = append(errs, checkName("provides", c))
		if len(m.Provides[c].Outputs) == 0 {
			errs = append(errs, fmt.Errorf("provides.%s.outputs: name at least one output", c))
		}
		for _, o := range m.Provides[c].Outputs {
			if _, ok := m.Outputs[o]; !ok {
				errs = append(errs, fmt.Errorf("provides.%s.outputs: %s is not one of the fragment's outputs", c, o))
			}
		}
		for _, s := range m.Provides[c].Secrets {
			if _, ok := m.Secrets[s]; !ok {
				errs = append(errs, fmt.Errorf("provides.%s.secrets: %s is not one of the fragment's secrets", c, s))
			}
		}
	}
	for _, n := range slices.Sorted(maps.Keys(m.Secrets)) {
		errs = append(errs, checkName("secrets", n))
		if m.Secrets[n].ComposeSecret == "" {
			errs = append(errs, fmt.Errorf("secrets.%s.composeSecret: is required", n))
		}
	}
	return errs
}

func checkName(section, n string) error {
	if !name.MatchString(n) {
		return fmt.Errorf("%s.%s: a name is a letter, then letters, digits or _", section, n)
	}
	return nil
}

func checkInput(n string, in Input) error {
	if err := checkName("inputs", n); err != nil {
		return err
	}
	if !slices.Contains(types, in.Type) {
		return fmt.Errorf("inputs.%s.type: %q is not one of %s", n, in.Type, strings.Join(types, ", "))
	}
	if in.Required && in.Default != nil {
		return fmt.Errorf("inputs.%s: a required input has no default", n)
	}
	if in.Default != nil {
		if err := CheckType(in.Type, in.Default); err != nil {
			return fmt.Errorf("inputs.%s.default: %w", n, err)
		}
	}
	return nil
}

// CheckType reports whether v, as JSON decoded it, is of type t.
func CheckType(t string, v any) error {
	ok := true
	switch t {
	case TypeString:
		_, ok = v.(string)
	case TypeInt:
		var f float64
		f, ok = v.(float64)
		ok = ok && f == float64(int64(f))
	case TypeBool:
		_, ok = v.(bool)
	case TypeList:
		_, ok = v.([]any)
	case TypeMap:
		_, ok = v.(map[string]any)
	}
	if !ok {
		return fmt.Errorf("%s is not of type %s", jsonish(v), t)
	}
	return nil
}

func jsonish(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
