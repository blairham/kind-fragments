// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package stack_test checks the stack fragments under stack/: each one
// resolves with stack-fragments, alone and with its requirements, and the
// overlays merge into a stack stack-spec validates.
package stack_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/blairham/stack-fragments/resolve"
	"github.com/blairham/stack-spec/stack"
)

// fragments are every stack fragment, and the services each one's stack
// ends up with, requirements included.
var fragments = map[string][]string{
	"zookeeper":         {"zookeeper"},
	"kafka":             {"kafka", "kafka-topics", "zookeeper"},
	"kafka-ui":          {"kafka-ui"},
	"postgres":          {"postgres"},
	"postgres-exporter": {"postgres-exporter"},
}

func resolveUse(t *testing.T, use string) *stack.Stack {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "stack.yaml")
	if err = os.WriteFile(file, []byte("use:\n"+use), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := resolve.Resolve(t.Context(), resolve.Options{}, resolve.Request{
		StackFile: file, RepoRoot: root, Mode: resolve.Ensure,
	})
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{}
	files := make([]string, 0, len(res.Overlays))
	for i, o := range res.Overlays {
		name := fmt.Sprintf("%02d-%s.yaml", i, o.Name)
		fsys[name] = &fstest.MapFile{Data: o.Content}
		files = append(files, name)
	}
	s, err := stack.Load(t.Context(), stack.LoadOptions{Root: fsys, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	if err = stack.Validate(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func services(s *stack.Stack) []string {
	names := make([]string, 0, len(s.Services))
	for n := range s.Services {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func TestEachFragmentResolvesAndValidates(t *testing.T) {
	for name, want := range fragments {
		t.Run(name, func(t *testing.T) {
			s := resolveUse(t, "  - source: self\n    path: stack/"+name+"\n")
			slices.Sort(want)
			if got := services(s); !slices.Equal(got, want) {
				t.Fatalf("services %v, want %v", got, want)
			}
		})
	}
}

func TestEveryDirectoryIsListed(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, ok := fragments[e.Name()]; e.IsDir() && !ok {
			t.Errorf("stack/%s is not in this test's fragments", e.Name())
		}
	}
}

func TestKafkaWaitsForZookeeperAndTakesInputs(t *testing.T) {
	s := resolveUse(t, "  - source: self\n    path: stack/kafka\n    with: {topics: [orders, payments], heap: 1g}\n")
	kafka := s.Services["kafka"]
	if dep, ok := kafka.DependsOn["zookeeper"]; !ok || dep.Condition != stack.Ready {
		t.Errorf("kafka dependsOn %v: want zookeeper ready, from its requirement", kafka.DependsOn)
	}
	if got := kafka.Environment["KAFKA_HEAP_OPTS"]; got != "-Xmx1g -Xms1g" {
		t.Errorf("heap %q", got)
	}
	if got := s.Services["kafka-topics"].Environment["TOPICS"]; got != "orders,payments," {
		t.Errorf("topics %q", got)
	}
	if got := s.Services["zookeeper"].Environment["ZOO_TICK_TIME"]; got != "3000" {
		t.Errorf("kafka's requirement sets zookeeper's tick to 3000, got %q", got)
	}
}

func TestPostgresPasswordIsASecret(t *testing.T) {
	s := resolveUse(t, "  - source: self\n    path: stack/postgres\n    with: {password_secret: db-pw}\n")
	pg := s.Services["postgres"]
	if ref := pg.Secrets["POSTGRES_PASSWORD"].Ref; ref != "db-pw" {
		t.Errorf("secret ref %q", ref)
	}
	for k, v := range pg.Environment {
		if strings.Contains(strings.ToLower(k+v), "password") {
			t.Errorf("a password reached the environment: %s=%s", k, v)
		}
	}
}
