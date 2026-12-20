// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
)

// Patch operations, as kind-compose.yml's patches: spell them.
const (
	opSet    = "set"
	opDelete = "delete"
	opAppend = "append"
	opRemove = "remove"
)

// patch applies p to model, recording its provenance. It returns a warning
// when p edits a fragment's service: a local fork of something its owner
// publishes.
func (g *graph) patch(model map[string]any, owner map[string]string, p *sourcev1.Patch) (string, error) {
	keys := strings.Split(p.GetPath(), ".")
	if len(keys) < 2 || slices.Contains(keys, "") {
		return "", fmt.Errorf("a path is <section>.<name>[.<key>...]")
	}
	var value any
	if p.GetOp() != opDelete {
		if err := json.Unmarshal(p.GetValueJson(), &value); err != nil {
			return "", fmt.Errorf("value: %w", err)
		}
	}
	parent, last, err := walk(model, keys, p.GetOp() == opSet)
	if err != nil {
		return "", err
	}
	old, had := parent[last]
	if aerr := apply(parent, last, p.GetOp(), value); aerr != nil {
		return "", aerr
	}
	path := p.GetPath()
	if had {
		g.provenance[path] = append(g.provenance[path], setting{layer: layerFragment, value: old})
	}
	g.provenance[path] = append(g.provenance[path], setting{layer: layerPatches, value: parent[last]})
	if keys[0] == "services" {
		if inst := owner["services."+keys[1]]; inst != "" {
			return fmt.Sprintf(
				"patch %s %s changes service %s of fragment instance %s: a local fork of what its owner publishes",
				p.GetOp(),
				path,
				keys[1],
				inst,
			), nil
		}
	}
	return "", nil
}

// apply does op to parent[last] with value.
func apply(parent map[string]any, last, op string, value any) error {
	old, had := parent[last]
	switch op {
	case opSet:
		parent[last] = value
	case opDelete:
		if !had {
			return errNoTarget
		}
		delete(parent, last)
	case opAppend:
		list, ok := old.([]any)
		if !had || !ok {
			return fmt.Errorf("%w: append needs a list", errNoTarget)
		}
		parent[last] = append(list, value)
	case opRemove:
		list, ok := old.([]any)
		if !had || !ok {
			return fmt.Errorf("%w: remove needs a list", errNoTarget)
		}
		kept := slices.DeleteFunc(slices.Clone(list), func(it any) bool { return reflect.DeepEqual(it, value) })
		if len(kept) == len(list) {
			return fmt.Errorf("%w: the list does not hold that value", errNoTarget)
		}
		parent[last] = kept
	default:
		return fmt.Errorf("unknown operation %q", op)
	}
	return nil
}

// walk finds the map holding keys' last key. With create, a missing map on
// the way is an error only where its parent is missing too: set may add one
// key, not a path.
func walk(model map[string]any, keys []string, create bool) (map[string]any, string, error) {
	cur := model
	for n, k := range keys[:len(keys)-1] {
		next, ok := cur[k].(map[string]any)
		if !ok {
			if cur[k] != nil || !create || n < len(keys)-2 {
				return nil, "", fmt.Errorf("%w: %s", errNoTarget, strings.Join(keys[:n+1], "."))
			}
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
	return cur, keys[len(keys)-1], nil
}
