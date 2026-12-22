// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"archive/tar"
	"bytes"
	"strings"
	"testing"
)

func files(m string) map[string][]byte {
	return map[string][]byte{File: []byte(m), "compose.yml.tmpl": []byte("services: {}\n")}
}

func TestFromFilesRefuses(t *testing.T) {
	cases := map[string]string{
		"this renderer reads schema 1":                                 "schema: 2\nname: a\n",
		"name: is required":                                            "schema: 1\n",
		"compose: other.yml is not among":                              "schema: 1\nname: a\ncompose: other.yml\n",
		`"number" is not one of`:                                       "schema: 1\nname: a\ninputs: {n: {type: number}}\n",
		"a required input has no default":                              "schema: 1\nname: a\ninputs: {n: {type: int, required: true, default: 1}}\n",
		`default: "x" is not of type int`:                              "schema: 1\nname: a\ninputs: {n: {type: int, default: x}}\n",
		"features.f.with.m: no input m":                                "schema: 1\nname: a\nfeatures: {f: {with: {m: 1}}}\n",
		"a name is a letter":                                           "schema: 1\nname: a\ninputs: {bad-name: {type: int}}\n",
		"requires.zk.version: is required":                             "schema: 1\nname: a\nrequires: {zk: {from: kind-compose/fragment/zk}}\n",
		"outputs.o.value: is required":                                 "schema: 1\nname: a\noutputs: {o: {description: x}}\n",
		`unknown field "input"`:                                        "schema: 1\nname: a\ninput: {}\n",
		"provides.kafka.outputs: name at least one output":             "schema: 1\nname: a\nprovides: {kafka: {outputs: []}}\n",
		"provides.kafka.outputs: admin is not one of":                  "schema: 1\nname: a\nprovides: {kafka: {outputs: [admin]}}\n",
		"provides.bad-cap: a name is a letter":                         "schema: 1\nname: a\nprovides: {bad-cap: {outputs: [o]}}\noutputs: {o: {value: x}}\n",
		`requires.b.provides: "bad-cap"`:                               "schema: 1\nname: a\nrequires: {b: {provides: bad-cap, from: x/fragment/y, version: '^1'}}\n",
		"provides.pg.secrets: pw is not one of the fragment's secrets": "schema: 1\nname: a\nprovides: {pg: {outputs: [o], secrets: [pw]}}\noutputs: {o: {value: x}}\n",
		"secrets.pw.composeSecret: is required":                        "schema: 1\nname: a\nsecrets: {pw: {}}\n",
		"secrets.bad-name: a name is a letter":                         "schema: 1\nname: a\nsecrets: {bad-name: {composeSecret: x}}\n",
	}
	for want, m := range cases {
		if _, err := FromFiles(files(m)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", m, err, want)
		}
	}
	if _, err := FromFiles(
		map[string][]byte{"compose.yml.tmpl": nil},
	); err == nil ||
		!strings.Contains(err.Error(), "no fragment.yml") {
		t.Errorf("no manifest: %v", err)
	}
}

func TestReadATar(t *testing.T) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for name, body := range map[string]string{
		"./fragment.yml":   "schema: 1\nname: a\ninputs: {n: {type: int, default: 1}}\n",
		"compose.yml.tmpl": "services: {}\n",
	} {
		if err := tw.WriteHeader(
			&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	if f.Manifest.Name != "a" || f.Manifest.Inputs["n"].Default != 1.0 || string(f.Template()) != "services: {}\n" {
		t.Fatalf("read %+v", f.Manifest)
	}
}
