// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package yamlx reads YAML as YAML 1.2, as compose-go does. sigs.k8s.io/yaml
// reads YAML 1.1, where a key such as n, y, on or off is a boolean: an input
// named n, or an environment variable named ON, would be renamed false or
// true without a word.
package yamlx

import (
	"bytes"
	"encoding/json"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// Unmarshal reads b into v by way of JSON, so v's json tags apply. With
// strict, a field v does not have is an error.
func Unmarshal(b []byte, v any, strict bool) error {
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return err
	}
	j, err := json.Marshal(jsonable(doc))
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(j))
	if strict {
		d.DisallowUnknownFields()
	}
	return d.Decode(v)
}

// jsonable turns YAML's map[any]any, for a key that is not a string, into a
// map JSON can carry.
func jsonable(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = jsonable(e)
		}
		return x
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[fmt.Sprint(k)] = jsonable(e)
		}
		return out
	case []any:
		for i, e := range x {
			x[i] = jsonable(e)
		}
		return x
	default:
		return v
	}
}
