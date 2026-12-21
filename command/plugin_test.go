// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kcplugin "github.com/blairham/kind-compose/pkg/plugin"
	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
)

// The test binary is also the plugin: kind-compose's OpenSource launches it
// with the source handshake set, and TestMain hands it to Main, which serves.
func TestMain(m *testing.M) {
	if kcplugin.LaunchedAsSource() {
		os.Exit(Main(nil))
	}
	os.Exit(m.Run())
}

// TestServesKindCompose renders the example fragments through the plugin as
// kind-compose starts it: the handshake, gRPC, and layers as packed tars.
func TestServesKindCompose(t *testing.T) {
	dir := t.TempDir()
	layer := func(name string) string {
		p := filepath.Join(dir, name+".tar")
		if r := run(t, "pack", "-o", p, "../fragments/"+name); r.code != 0 {
			t.Fatalf("pack %s: %s", name, r.err)
		}
		return p
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s, err := kcplugin.OpenSource(t.Context(), self, os.Environ(), os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	const kafka, zk = "ghcr.io/acme/kind-compose/fragment/kafka", "ghcr.io/acme/kind-compose/fragment/zookeeper"
	frags := []*sourcev1.Fragment{
		{Address: kafka, Version: "2.0.0", Layer: layer("kafka")},
		{Address: zk, Version: "3.0.0", Layer: layer("zookeeper")},
	}
	info, err := s.Inspect(t.Context(), &sourcev1.InspectRequest{Fragment: frags[0]})
	if err != nil {
		t.Fatal(err)
	}
	if len(info.GetInputs()) != 3 || info.GetFeatures()[0].GetName() != "ui" ||
		info.GetOutputs()[0].GetName() != "bootstrap" {
		t.Fatalf("Inspect: %v", info)
	}

	with, err := json.Marshal(map[string]any{"topics": []string{"orders"}})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := s.Render(t.Context(), &sourcev1.RenderRequest{
		Fragments: frags,
		Instances: []*sourcev1.Instance{{Name: "events", Address: kafka, WithJson: with, Features: []string{"+ui"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	model := string(resp.GetCompose())
	for _, want := range []string{
		"events-1:", "events-ui:", "events-zk-1:", "KAFKA_ZOOKEEPER_CONNECT: events-zk-1:2181",
		`ZOO_TICK_TIME: "3000"`, "events-topics:", `"orders" --partitions 1`,
	} {
		if !strings.Contains(model, want) {
			t.Errorf("the model lacks %q:\n%s", want, model)
		}
	}
	if resp.GetOutputs()["events.bootstrap"] != "events-1:9092" {
		t.Errorf("outputs: %v", resp.GetOutputs())
	}

	// A render error reaches kind-compose as an error, not a crash.
	_, err = s.Render(t.Context(), &sourcev1.RenderRequest{
		Fragments: frags,
		Instances: []*sourcev1.Instance{{Name: "events", Address: kafka, Features: []string{"+nope"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "has no feature nope") {
		t.Fatalf("a bad feature: %v", err)
	}
}
