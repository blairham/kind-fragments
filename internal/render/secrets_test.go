// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"reflect"
	"strings"
	"testing"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
	"sigs.k8s.io/yaml"
)

const (
	pgAddr       = "ghcr.io/acme/kind-compose/fragment/pg"
	exporterAddr = "ghcr.io/acme/kind-compose/fragment/exporter"
)

// pg provides postgres, guaranteeing host and the password secret; admin is
// a secret of its own it does not guarantee. secret is the compose secret its
// password names.
func pg(secret string) map[string]string {
	return map[string]string{
		"fragment.yml": `
schema: 1
name: pg
provides:
  postgres: {outputs: [host], secrets: [password]}
outputs:
  host: {value: "{{ .Instance }}"}
secrets:
  password: {composeSecret: "` + secret + `"}
  admin: {composeSecret: "{{ .Instance }}-admin"}
`,
		"compose.yml.tmpl": `
services:
  {{ .Instance }}:
    image: postgres
    secrets: [{{ .Instance }}-password]
secrets:
  {{ .Instance }}-password: {environment: PG_PASSWORD}
  {{ .Instance }}-admin: {environment: PG_ADMIN}
`,
	}
}

// exporter requires postgres as db, defaulting to pg, and reads the secret
// named read into secretEnv.
func exporter(read string) map[string]string {
	return map[string]string{
		"fragment.yml": `
schema: 1
name: exporter
requires:
  db: {provides: postgres, from: kind-compose/fragment/pg, version: "^1"}
`,
		"compose.yml.tmpl": `
services:
  {{ .Instance }}:
    image: exporter
    environment: {HOST: "{{ .Requires.db.Outputs.host }}"}
    x-kind-compose:
      secretEnv:
        PASS:
{{ toYaml .Requires.db.Secrets.` + read + ` | indent 10 }}
`,
	}
}

var secretFragments = map[string]map[string]string{
	"pg":             pg("{{ .Instance }}-password"),
	"pg-undefined":   pg("{{ .Instance }}-nope"),
	"exporter":       exporter("password"),
	"exporter-admin": exporter("admin"),
}

// rds is a target's postgres, whose password is a key of its own Secret.
func rds() *sourcev1.Instance {
	return &sourcev1.Instance{Name: "orders", Provided: &sourcev1.Provided{
		Target: "aws", Service: "rds/orders",
		Capabilities: map[string]*sourcev1.Capability{"postgres": {Outputs: []string{"host"}, Secrets: []string{"password"}}},
		Outputs:      map[string]string{"host": "orders.abc123.us-east-1.rds.amazonaws.com"},
		Secrets:      map[string]*sourcev1.SecretKey{"password": {Secret: "orders", Key: "POSTGRES_PASSWORD"}},
	}}
}

func secretRequest(exporterLayer, pgLayer string, more ...*sourcev1.Instance) *sourcev1.RenderRequest {
	return &sourcev1.RenderRequest{
		Fragments: []*sourcev1.Fragment{
			{Address: exporterAddr, Version: "1.0.0", Layer: exporterLayer},
			{Address: pgAddr, Version: "1.0.0", Layer: pgLayer},
		},
		Instances: append([]*sourcev1.Instance{{Name: "app", Address: exporterAddr}}, more...),
	}
}

func renderSecret(t *testing.T, req *sourcev1.RenderRequest) (*sourcev1.RenderResponse, map[string]any, error) {
	t.Helper()
	resp, err := Render(req, opener(t, secretFragments))
	if err != nil {
		return nil, nil, err
	}
	var m map[string]any
	if err = yaml.Unmarshal(resp.GetCompose(), &m); err != nil {
		t.Fatal(err)
	}
	return resp, m, nil
}

// pass is app's secretEnv PASS.
func pass(t *testing.T, m map[string]any) any {
	t.Helper()
	ext, ok := service(t, m, "app")["x-kind-compose"].(map[string]any)
	if !ok {
		t.Fatalf("app has no x-kind-compose: %v", service(t, m, "app"))
	}
	se, ok := ext["secretEnv"].(map[string]any)
	if !ok {
		t.Fatalf("app has no secretEnv: %v", ext)
	}
	return se["PASS"]
}

// A requirer reads a fragment's secret as {composeSecret}, naming the
// compose secret the made instance defines, and a target's as {secret, key}:
// either way a reference that secretEnv takes as it is, and never a value or
// an output.
func TestASecretReachesTheRequirerAsAReference(t *testing.T) {
	for _, tc := range []struct {
		req  *sourcev1.RenderRequest
		want map[string]any
		name string
	}{
		{name: "the default's", req: secretRequest("exporter", "pg"), want: map[string]any{"composeSecret": "app-db-password"}},
		{
			name: "the target's", req: secretRequest("exporter", "pg", rds()),
			want: map[string]any{"secret": "orders", "key": "POSTGRES_PASSWORD"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, m, err := renderSecret(t, tc.req)
			if err != nil {
				t.Fatal(err)
			}
			if got := pass(t, m); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("PASS = %v, want %v", got, tc.want)
			}
			for k, v := range resp.GetOutputs() {
				if strings.Contains(k, "password") || strings.Contains(v, "POSTGRES_PASSWORD") {
					t.Fatalf("a secret reached the outputs: %s = %s", k, v)
				}
			}
		})
	}
	_, m, err := renderSecret(t, secretRequest("exporter", "pg"))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := m["secrets"].(map[string]any); s["app-db-password"] == nil {
		t.Fatalf("the made instance's compose secret is not in the model: %v", m["secrets"])
	}
}

func TestASecretRefuses(t *testing.T) {
	unguaranteed := rds()
	unguaranteed.GetProvided().Secrets = nil
	for _, tc := range []struct {
		name string
		req  *sourcev1.RenderRequest
		want string
	}{
		{
			name: "an unguaranteed secret", req: secretRequest("exporter-admin", "pg"),
			want: `map has no entry for key "admin"`,
		},
		{
			name: "a compose secret its model lacks", req: secretRequest("exporter", "pg-undefined"),
			want: `secrets.password names compose secret "app-db-nope", which its model does not define`,
		},
		{
			name: "a target's guarantee with no secret", req: secretRequest("exporter", "pg", unguaranteed),
			want: "orders (target aws: rds/orders) guarantees secret password for postgres and has no such secret",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := renderSecret(t, tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
