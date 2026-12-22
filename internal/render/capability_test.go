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
	"consumer":       consumer("kind-compose/fragment/broker", "bootstrap"),
	"consumer-admin": consumer("kind-compose/fragment/broker", "admin"),
	"consumer-plain": consumer("kind-compose/fragment/plain", "bootstrap"),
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
