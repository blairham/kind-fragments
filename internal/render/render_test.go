// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
	"google.golang.org/protobuf/proto"
	"sigs.k8s.io/yaml"

	"github.com/blairham/kind-fragments/internal/manifest"
)

const (
	kafkaAddr = "ghcr.io/acme/kind-compose/fragment/kafka"
	zkAddr    = "ghcr.io/acme/kind-compose/fragment/zookeeper"
)

// kafka requires zookeeper, has a feature that sets an input, and hands its
// address on.
var kafka = map[string]string{
	"fragment.yml": `
schema: 1
name: kafka
inputs:
  partitions: {type: int, default: 1}
  topics: {type: list, default: []}
  heap: {type: string, default: 512m}
  password: {type: string}
features:
  sasl: {description: authenticate clients, with: {heap: 1g}}
requires:
  zk: {from: kind-compose/fragment/zookeeper, version: "^3", with: {ticks: 3}}
outputs:
  bootstrap: {value: "{{ .Instance }}-1:9092"}
`,
	"compose.yml.tmpl": `
services:
  {{ .Instance }}-1:
    image: kafka:3
    environment:
      PARTITIONS: {{ quote .With.partitions }}
      TOPICS: {{ join "," .With.topics | quote }}
      HEAP: {{ .With.heap }}
      ZK: {{ .Requires.zk.Outputs.connect }}
      SASL: {{ quote (feature "sasl") }}
{{- if feature "sasl" }}
      PASSWORD: {{ required "sasl needs a password" .With.password | quote }}
{{- end }}
    volumes: ["{{ .Instance }}-data:/var/lib/kafka"]
volumes:
  {{ .Instance }}-data: {}
`,
}

var zookeeper = map[string]string{
	"fragment.yml": `
schema: 1
name: zookeeper
inputs:
  ticks: {type: int, default: 2}
outputs:
  connect: {value: "{{ .Instance }}-1:2181"}
`,
	"compose.yml.tmpl": `
services:
  {{ .Instance }}-1:
    image: zookeeper:3
    environment: {TICKS: {{ quote .With.ticks }}}
`,
}

// opener serves fragments from memory, by layer path.
func opener(t *testing.T, frags map[string]map[string]string) Open {
	t.Helper()
	return func(layer string) (*manifest.Fragment, error) {
		files := map[string][]byte{}
		for name, body := range frags[layer] {
			files[name] = []byte(body)
		}
		return manifest.FromFiles(files)
	}
}

func j(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// request is a project with one kafka instance, events.
func request(t *testing.T) *sourcev1.RenderRequest {
	t.Helper()
	return &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{
			{Address: kafkaAddr, Version: "2.1.0", Layer: "kafka"},
			{Address: zkAddr, Version: "3.0.0", Layer: "zookeeper"},
		},
		Instances: []*sourcev1.Instance{
			{
				Name:     "events",
				Address:  kafkaAddr,
				WithJson: j(t, map[string]any{"partitions": 3, "topics": []string{"orders", "refunds"}}),
			},
		},
	}
}

func render(t *testing.T, req *sourcev1.RenderRequest) (*sourcev1.RenderResponse, map[string]any) {
	t.Helper()
	resp, err := Render(req, opener(t, map[string]map[string]string{"kafka": kafka, "zookeeper": zookeeper}))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err = yaml.Unmarshal(resp.GetCompose(), &m); err != nil {
		t.Fatal(err)
	}
	return resp, m
}

func service(t *testing.T, m map[string]any, svc string) map[string]any {
	t.Helper()
	services, ok := m["services"].(map[string]any)
	if !ok {
		t.Fatalf("no services in %v", m)
	}
	s, ok := services[svc].(map[string]any)
	if !ok {
		t.Fatalf("no service %s in %v", svc, services)
	}
	return s
}

func env(t *testing.T, m map[string]any, svc string) map[string]any {
	t.Helper()
	e, ok := service(t, m, svc)["environment"].(map[string]any)
	if !ok {
		return nil
	}
	return e
}

func TestRenderTemplatesRequirementsAndOutputs(t *testing.T) {
	resp, m := render(t, request(t))
	e := env(t, m, "events-1")
	if e["PARTITIONS"] != "3" || e["TOPICS"] != "orders,refunds" || e["HEAP"] != "512m" || e["SASL"] != "false" {
		t.Fatalf("events-1 environment: %v", e)
	}
	// The requirement made its own instance, with the input kafka gives it,
	// and kafka read its output.
	if zk := env(t, m, "events-zk-1"); zk["TICKS"] != "3" {
		t.Fatalf("events-zk-1 environment: %v", zk)
	}
	if e["ZK"] != "events-zk-1:2181" {
		t.Fatalf("kafka read zookeeper's connect as %v", e["ZK"])
	}
	if resp.GetOutputs()["events.bootstrap"] != "events-1:9092" ||
		resp.GetOutputs()["events-zk.connect"] != "events-zk-1:2181" {
		t.Fatalf("outputs: %v", resp.GetOutputs())
	}
	if _, ok := m["volumes"].(map[string]any)["events-data"]; !ok {
		t.Fatalf("volumes: %v", m["volumes"])
	}
}

func TestARequirementSharesTheProjectsInstance(t *testing.T) {
	req := request(t)
	req.Instances = append(req.Instances, &sourcev1.Instance{Name: "coord", Address: zkAddr})
	_, m := render(t, req)
	if _, made := m["services"].(map[string]any)["events-zk-1"]; made {
		t.Fatal("a requirement made its own zookeeper beside the project's")
	}
	if e := env(t, m, "events-1"); e["ZK"] != "coord-1:2181" {
		t.Fatalf("kafka reads %v, want the project's coord-1:2181", e["ZK"])
	}
	// The project's instance keeps the project's inputs: the requirer's
	// with: is for an instance it makes.
	if zk := env(t, m, "coord-1"); zk["TICKS"] != "2" {
		t.Fatalf("coord-1: %v", zk)
	}
}

func TestLayersInOrderWithProvenance(t *testing.T) {
	req := request(t)
	req.Instances[0].Features = []string{"+sasl"}
	req.Instances[0].WithJson = j(t, map[string]any{"partitions": 3, "password": "p"})
	req.Preset = &sourcev1.Preset{
		Name:     "big",
		WithJson: map[string][]byte{"events": j(t, map[string]any{"partitions": 6})},
	}
	req.Local = &sourcev1.Local{WithJson: map[string][]byte{"events": j(t, map[string]any{"partitions": 9})}}
	req.Cli = &sourcev1.Cli{
		WithJson: map[string][]byte{"events": j(t, map[string]any{"partitions": 12})},
		Features: map[string]*sourcev1.Features{"events": {Features: []string{"-sasl", "+sasl"}}},
	}
	resp, m := render(t, req)
	e := env(t, m, "events-1")
	if e["PARTITIONS"] != "12" || e["HEAP"] != "1g" || e["SASL"] != "true" || e["PASSWORD"] != "p" {
		t.Fatalf("environment: %v", e)
	}
	got := map[string]string{}
	for _, p := range resp.GetProvenance() {
		var layers []string
		for _, s := range p.GetSettings() {
			layers = append(layers, s.GetLayer()+"="+string(s.GetValueJson()))
		}
		got[p.GetPath()] = strings.Join(layers, " ")
	}
	for path, want := range map[string]string{
		"fragments.events.with.partitions": "defaults=1 project=3 preset=6 local=9 cli=12",
		"fragments.events.with.heap":       `defaults="512m" features="1g"`,
		"fragments.events.features.sasl":   "defaults=false project=true cli=false cli=true",
		"fragments.events-zk.with.ticks":   "defaults=2 " + kafkaAddr + "=3",
	} {
		if got[path] != want {
			t.Errorf("%s: %q, want %q", path, got[path], want)
		}
	}
}

func TestPatches(t *testing.T) {
	req := request(t)
	req.Patches = []*sourcev1.Patch{
		{Op: "set", Path: "services.events-1.environment.HEAP", ValueJson: j(t, "2g")},
		{Op: "append", Path: "services.events-1.volumes", ValueJson: j(t, "logs:/logs")},
		{Op: "remove", Path: "services.events-1.volumes", ValueJson: j(t, "events-data:/var/lib/kafka")},
		{Op: "delete", Path: "services.events-zk-1.environment"},
	}
	resp, m := render(t, req)
	s := service(t, m, "events-1")
	if env(t, m, "events-1")["HEAP"] != "2g" || fmt.Sprint(s["volumes"]) != "[logs:/logs]" {
		t.Fatalf("events-1: %v", s)
	}
	if _, kept := service(t, m, "events-zk-1")["environment"]; kept {
		t.Fatal("delete kept events-zk-1.environment")
	}
	if len(resp.GetWarnings()) != 4 || !strings.Contains(resp.GetWarnings()[0], "fragment instance events") {
		t.Fatalf("warnings: %v", resp.GetWarnings())
	}
	for _, p := range resp.GetProvenance() {
		if p.GetPath() == "services.events-1.environment.HEAP" {
			if l := p.GetSettings(); len(l) != 2 || l[0].GetLayer() != "fragment" || l[1].GetLayer() != "patches" {
				t.Fatalf("HEAP provenance: %v", l)
			}
			return
		}
	}
	t.Fatal("no provenance for the patched HEAP")
}

func TestRenderIsDeterministic(t *testing.T) {
	a, _ := render(t, request(t))
	for range 5 {
		if b, _ := render(t, request(t)); !proto.Equal(a, b) {
			t.Fatal("one request gave two answers")
		}
	}
}

func TestRenderRefuses(t *testing.T) {
	cases := map[string]func(*sourcev1.RenderRequest){
		"has no input partition; did you mean partitions?": func(r *sourcev1.RenderRequest) {
			r.Instances[0].WithJson = j(t, map[string]any{"partition": 3})
		},
		`"three" is not of type int`: func(r *sourcev1.RenderRequest) {
			r.Instances[0].WithJson = j(t, map[string]any{"partitions": "three"})
		},
		"has no feature sals; did you mean sasl?": func(r *sourcev1.RenderRequest) {
			r.Instances[0].Features = []string{"+sals"}
		},
		"sasl needs a password": func(r *sourcev1.RenderRequest) {
			r.Instances[0].Features = []string{"+sasl"}
		},
		"preset small: no instance nope": func(r *sourcev1.RenderRequest) {
			r.Preset = &sourcev1.Preset{Name: "small", Fragments: []string{"nope"}}
		},
		"no such value in the rendered model": func(r *sourcev1.RenderRequest) {
			r.Patches = []*sourcev1.Patch{{Op: "delete", Path: "services.events-9"}}
		},
		"which the request does not pin": func(r *sourcev1.RenderRequest) {
			r.Fragments = r.Fragments[:1]
		},
	}
	for want, mutate := range cases {
		req := request(t)
		mutate(req)
		_, err := Render(req, opener(t, map[string]map[string]string{"kafka": kafka, "zookeeper": zookeeper}))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestTemplatesKeepToTheirNames(t *testing.T) {
	bad := map[string]string{
		"fragment.yml":     "schema: 1\nname: bad\n",
		"compose.yml.tmpl": "services:\n  web: {image: x}\n",
	}
	req := &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{{Address: "ghcr.io/acme/kind-compose/fragment/bad", Layer: "bad"}},
		Instances: []*sourcev1.Instance{{Name: "b", Address: "ghcr.io/acme/kind-compose/fragment/bad"}},
	}
	_, err := Render(req, opener(t, map[string]map[string]string{"bad": bad}))
	if err == nil || !strings.Contains(err.Error(), "services.web does not start with the instance name, b") {
		t.Fatalf("a service outside the instance's names: %v", err)
	}
	bad["compose.yml.tmpl"] = "services:\n  b-1: {image: {{ .With.nope }}}\n"
	if _, err = Render(req, opener(t, map[string]map[string]string{"bad": bad})); err == nil ||
		!strings.Contains(err.Error(), `map has no entry for key "nope"`) {
		t.Fatalf("an undeclared input in a template: %v", err)
	}
}

func TestACycleIsRefused(t *testing.T) {
	a := map[string]string{
		"fragment.yml":     "schema: 1\nname: a\nrequires: {b: {from: kind-compose/fragment/b, version: '^1'}}\n",
		"compose.yml.tmpl": "services: {}\n",
	}
	b := map[string]string{
		"fragment.yml":     "schema: 1\nname: b\nrequires: {a: {from: kind-compose/fragment/a, version: '^1'}}\n",
		"compose.yml.tmpl": "services: {}\n",
	}
	req := &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{
			{Address: "ghcr.io/acme/kind-compose/fragment/a", Layer: "a"},
			{Address: "ghcr.io/acme/kind-compose/fragment/b", Layer: "b"},
		},
		Instances: []*sourcev1.Instance{{Name: "x", Address: "ghcr.io/acme/kind-compose/fragment/a"}},
	}
	_, err := Render(req, opener(t, map[string]map[string]string{"a": a, "b": b}))
	if err == nil || !strings.Contains(err.Error(), "require each other: x → x-b → x") {
		t.Fatalf("a cycle through the project's instance: %v", err)
	}
	// A cycle among fragments the project has no instance of: each would
	// make the other again, without end.
	c := map[string]string{
		"fragment.yml":     "schema: 1\nname: c\nrequires: {a: {from: kind-compose/fragment/a, version: '^1'}}\n",
		"compose.yml.tmpl": "services: {}\n",
	}
	req.Fragments = append(req.Fragments, &sourcev1.Fragment{Address: "ghcr.io/acme/kind-compose/fragment/c", Layer: "c"})
	req.Instances = []*sourcev1.Instance{{Name: "y", Address: "ghcr.io/acme/kind-compose/fragment/c"}}
	_, err = Render(req, opener(t, map[string]map[string]string{"a": a, "b": b, "c": c}))
	if err == nil || !strings.Contains(err.Error(), "require each other: y → y-a → y-a-b → y-a-b-a") {
		t.Fatalf("a cycle among made instances: %v", err)
	}
}

// Keys YAML 1.1 reads as booleans stay the strings they are, as compose-go
// (YAML 1.2) reads them.
func TestYAML11BooleanKeysStayStrings(t *testing.T) {
	f := map[string]string{
		"fragment.yml":     "schema: 1\nname: f\ninputs: {y: {type: string, default: yes}}\n",
		"compose.yml.tmpl": "services:\n  {{ .Instance }}-1:\n    image: x\n    environment: {ON: {{ quote .With.y }}, n: \"1\"}\n",
	}
	req := &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{{Address: "ghcr.io/acme/kind-compose/fragment/f", Layer: "f"}},
		Instances: []*sourcev1.Instance{{Name: "f", Address: "ghcr.io/acme/kind-compose/fragment/f"}},
	}
	resp, err := Render(req, opener(t, map[string]map[string]string{"f": f}))
	if err != nil {
		t.Fatal(err)
	}
	if c := string(resp.GetCompose()); !strings.Contains(c, `"ON": "yes"`) && !strings.Contains(c, "ON: \"yes\"") ||
		!strings.Contains(c, `n: "1"`) && !strings.Contains(c, `"n": "1"`) {
		t.Fatalf("keys renamed:\n%s", c)
	}
}
