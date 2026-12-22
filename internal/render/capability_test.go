// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
	"sigs.k8s.io/yaml"
)

const (
	brokerAddr   = "ghcr.io/acme/kind-compose/fragment/broker"
	redpandaAddr = "ghcr.io/acme/kind-compose/fragment/redpanda"
	plainAddr    = "ghcr.io/acme/kind-compose/fragment/plain"
	consumerAddr = "ghcr.io/acme/kind-compose/fragment/consumer"
)

// provider is a fragment named n that provides the kafka capability,
// guaranteeing bootstrap; extra outputs are its own.
func provider(n, extra string) map[string]string {
	return map[string]string{
		"fragment.yml": `
schema: 1
name: ` + n + `
provides:
  kafka: {outputs: [bootstrap]}
outputs:
  bootstrap: {value: "{{ .Instance }}-1:9092"}
` + extra,
		"compose.yml.tmpl": "services:\n  {{ .Instance }}-1: {image: " + n + "}\n",
	}
}

// consumer requires the kafka capability as broker, with the default
// provider from, and reads the output named read.
func consumer(from, read string) map[string]string {
	return map[string]string{
		"fragment.yml": `
schema: 1
name: consumer
requires:
  broker: {provides: kafka, from: ` + from + `, version: "^1"}
`,
		"compose.yml.tmpl": `
services:
  {{ .Instance }}-1:
    image: consumer
    environment: {KAFKA: "{{ .Requires.broker.Outputs.` + read + ` }}"}
`,
	}
}

var capabilityFragments = map[string]map[string]string{
	"broker":   provider("broker", "  admin: {value: \"{{ .Instance }}-1:9644\"}\n"),
	"redpanda": provider("redpanda", ""),
	"plain": {
		"fragment.yml":     "schema: 1\nname: plain\noutputs:\n  bootstrap: {value: \"{{ .Instance }}-1:9092\"}\n",
		"compose.yml.tmpl": "services:\n  {{ .Instance }}-1: {image: plain}\n",
	},
	"consumer":           consumer("kind-compose/fragment/broker", "bootstrap"),
	"consumer-admin":     consumer("kind-compose/fragment/broker", "admin"),
	"consumer-plain":     consumer("kind-compose/fragment/plain", "bootstrap"),
	"consumer-zookeeper": consumer("kind-compose/fragment/broker", "zookeeper"),
	"consumer-by-fragment": {
		"fragment.yml": "schema: 1\nname: consumer\nrequires:\n" +
			"  broker: {from: kind-compose/fragment/broker, version: \"^1\"}\n",
		"compose.yml.tmpl": "services:\n  {{ .Instance }}-1:\n    image: consumer\n" +
			"    environment: {KAFKA: \"{{ .Requires.broker.Outputs.bootstrap }}\"}\n",
	},
}

// capabilityRequest is a project whose app instance uses the consumer
// fragment in layer consumerLayer, plus instances of other fragments.
func capabilityRequest(consumerLayer string, more ...*sourcev1.Instance) *sourcev1.RenderRequest {
	return &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{
			{Address: consumerAddr, Version: "1.0.0", Layer: consumerLayer},
			{Address: brokerAddr, Version: "1.0.0", Layer: "broker"},
			{Address: redpandaAddr, Version: "1.0.0", Layer: "redpanda"},
			{Address: plainAddr, Version: "1.0.0", Layer: "plain"},
		},
		Instances: append([]*sourcev1.Instance{{Name: "app", Address: consumerAddr}}, more...),
	}
}

func renderCapability(t *testing.T, req *sourcev1.RenderRequest) (*sourcev1.RenderResponse, map[string]any, error) {
	t.Helper()
	resp, err := Render(req, opener(t, capabilityFragments))
	if err != nil {
		return nil, nil, err
	}
	var m map[string]any
	if err = yaml.Unmarshal(resp.GetCompose(), &m); err != nil {
		t.Fatal(err)
	}
	return resp, m, nil
}

// filledBy is the instance and layer provenance records for app's broker.
func filledBy(t *testing.T, resp *sourcev1.RenderResponse) (instance, layer string) {
	t.Helper()
	for _, p := range resp.GetProvenance() {
		if p.GetPath() != "fragments.app.requires.broker" {
			continue
		}
		s := p.GetSettings()
		if len(s) != 1 {
			t.Fatalf("provenance of app's broker: %v", s)
		}
		if err := json.Unmarshal(s[0].GetValueJson(), &instance); err != nil {
			t.Fatal(err)
		}
		return instance, s[0].GetLayer()
	}
	t.Fatal("no provenance for app's broker")
	return "", ""
}

// With no instance of the capability, the requirement makes its default.
func TestACapabilityFallsBackToItsDefault(t *testing.T) {
	resp, m, err := renderCapability(t, capabilityRequest("consumer"))
	if err != nil {
		t.Fatal(err)
	}
	if e := env(t, m, "app-1"); e["KAFKA"] != "app-broker-1:9092" {
		t.Fatalf("app reads %v, want its default's app-broker-1:9092", e["KAFKA"])
	}
	if inst, layer := filledBy(t, resp); inst != "app-broker" || layer != layerDefaults {
		t.Fatalf("app's broker filled by %s from %s", inst, layer)
	}
}

// The project's instance of another fragment providing the capability
// fills the requirement, and the default is never made.
func TestACapabilitySharesTheProjectsProvider(t *testing.T) {
	resp, m, err := renderCapability(
		t,
		capabilityRequest("consumer", &sourcev1.Instance{Name: "events", Address: redpandaAddr}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if e := env(t, m, "app-1"); e["KAFKA"] != "events-1:9092" {
		t.Fatalf("app reads %v, want the project's events-1:9092", e["KAFKA"])
	}
	if _, made := m["services"].(map[string]any)["app-broker-1"]; made {
		t.Fatal("the default was made beside the project's provider")
	}
	if inst, layer := filledBy(t, resp); inst != "events" || layer != layerProject {
		t.Fatalf("app's broker filled by %s from %s", inst, layer)
	}
}

func TestACapabilityRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  *sourcev1.RenderRequest
		want string
	}{
		{
			"two providers",
			capabilityRequest("consumer",
				&sourcev1.Instance{Name: "events", Address: redpandaAddr},
				&sourcev1.Instance{Name: "queue", Address: brokerAddr}),
			"instances events and queue all provide",
		},
		{
			"a default that does not provide it",
			capabilityRequest("consumer-plain"),
			"its default, " + plainAddr + ", does not provide it",
		},
		{
			// broker has admin, but does not guarantee it for kafka.
			"an output the capability does not guarantee",
			capabilityRequest("consumer-admin"),
			`map has no entry for key "admin"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := renderCapability(t, tc.req)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

// msk is events, an instance the aws target provides: kafka, guaranteeing
// bootstrap, with zookeeper as an output it does not guarantee.
func msk() *sourcev1.Instance {
	return &sourcev1.Instance{Name: "events", Provided: &sourcev1.Provided{
		Target: "aws", Service: "msk/events",
		Capabilities: map[string]*sourcev1.Capability{"kafka": {Outputs: []string{"bootstrap"}}},
		Outputs:      map[string]string{"bootstrap": "b-1.events:9092", "zookeeper": "z-1.events:2181"},
	}}
}

// An instance the target provides fills a requirement of a capability it
// provides, renders nothing, and hands on the values it was given.
func TestATargetProvidedInstanceFillsACapability(t *testing.T) {
	resp, m, err := renderCapability(t, capabilityRequest("consumer", msk()))
	if err != nil {
		t.Fatal(err)
	}
	if e := env(t, m, "app-1"); e["KAFKA"] != "b-1.events:9092" {
		t.Fatalf("app reads %v, want the target's b-1.events:9092", e["KAFKA"])
	}
	services, ok := m["services"].(map[string]any)
	if !ok || len(services) != 1 {
		t.Fatalf("services = %v; want app-1 alone: the provided instance renders none, and no default is made", services)
	}
	if inst, layer := filledBy(t, resp); inst != "events" || layer != layerProject {
		t.Fatalf("app's broker filled by %s from %s", inst, layer)
	}
	// Its outputs reach the project like any instance's, the unguaranteed
	// one included: the project names that service on purpose.
	if o := resp.GetOutputs(); o["events.bootstrap"] != "b-1.events:9092" || o["events.zookeeper"] != "z-1.events:2181" {
		t.Fatalf("outputs = %v", o)
	}
}

func TestATargetProvidedInstanceRefuses(t *testing.T) {
	withLayer := func(req *sourcev1.RenderRequest) *sourcev1.RenderRequest {
		req.Cli = &sourcev1.Cli{WithJson: map[string][]byte{"events": []byte(`{"a":1}`)}}
		return req
	}
	bad := msk()
	bad.Provided.Capabilities["kafka"].Outputs = []string{"admin"}
	for _, tc := range []struct {
		name string
		req  *sourcev1.RenderRequest
		want string
	}{
		{
			// A requirement of the capability reads only bootstrap.
			"an unguaranteed output", capabilityRequest("consumer-zookeeper", msk()),
			`map has no entry for key "zookeeper"`,
		},
		{
			"two providers, one of them the target's",
			capabilityRequest("consumer", msk(), &sourcev1.Instance{Name: "queue", Address: brokerAddr}),
			"instances events and queue all provide",
		},
		{"inputs from a layer", withLayer(capabilityRequest("consumer", msk())), "takes no inputs or features"},
		{"a guarantee with no output", capabilityRequest("consumer", bad), "guarantees admin for kafka and has no such output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := renderCapability(t, tc.req)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

// A requirement of a named fragment is never filled by an instance the
// target provides: the default is made beside it.
func TestATargetProvidedInstanceNeverFillsAFragmentRequirement(t *testing.T) {
	_, m, err := renderCapability(t, capabilityRequest("consumer-by-fragment", msk()))
	if err != nil {
		t.Fatal(err)
	}
	if e := env(t, m, "app-1"); e["KAFKA"] != "app-broker-1:9092" {
		t.Fatalf("app reads %v, want its own app-broker-1:9092", e["KAFKA"])
	}
}
