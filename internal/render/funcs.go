// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"text/template"

	"sigs.k8s.io/yaml"
)

// funcs is the whole function set a fragment's templates may use. It is fixed
// and small on purpose: no clock, environment, network or randomness, so the
// same request renders the same model on every machine (sprig's env, now and
// randAlpha are why sprig is not here).
func funcs(features map[string]bool) template.FuncMap {
	return template.FuncMap{
		"default": dflt,
		"required": func(msg string, v any) (any, error) {
			if empty(v) {
				return nil, errors.New(msg)
			}
			return v, nil
		},
		"quote": func(v any) (string, error) {
			b, err := json.Marshal(fmt.Sprint(v))
			return string(b), err
		},
		"toYaml": func(v any) (string, error) {
			b, err := yaml.Marshal(v)
			return strings.TrimSuffix(string(b), "\n"), err
		},
		"indent": func(n int, s string) string {
			pad := strings.Repeat(" ", n)
			return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
		},
		"join": func(sep string, v any) (string, error) {
			items, err := asList(v)
			if err != nil {
				return "", err
			}
			s := make([]string, len(items))
			for i, it := range items {
				s[i] = fmt.Sprint(it)
			}
			return strings.Join(s, sep), nil
		},
		"list": func(items ...any) []any { return items },
		"has": func(item, v any) (bool, error) {
			items, err := asList(v)
			if err != nil {
				return false, err
			}
			for _, it := range items {
				if reflect.DeepEqual(it, item) {
					return true, nil
				}
			}
			return false, nil
		},
		"feature": func(name string) (bool, error) {
			on, ok := features[name]
			if !ok {
				return false, fmt.Errorf("feature %q is not one the fragment declares", name)
			}
			return on, nil
		},
	}
}

// FuncNames is the function set, for parsing a template without rendering it.
func FuncNames() template.FuncMap { return funcs(nil) }

// dflt is `default d v`: v, or d when v is empty.
func dflt(d, v any) any {
	if empty(v) {
		return d
	}
	return v
}

// empty is nil, false, zero, "" or an empty list or map.
func empty(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Slice, reflect.Map, reflect.String, reflect.Array:
		return r.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return r.IsNil()
	default:
		return r.IsZero()
	}
}

func asList(v any) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	r := reflect.ValueOf(v)
	if r.Kind() != reflect.Slice && r.Kind() != reflect.Array {
		return nil, fmt.Errorf("%v is not a list", v)
	}
	out := make([]any, r.Len())
	for i := range out {
		out[i] = r.Index(i).Interface()
	}
	return out, nil
}
