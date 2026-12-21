// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/cli"
)

// optionsOf lists every command's Options type, so TestHelpListsEveryOption
// covers them all; TestEveryOptionsTypeIsChecked fails when one is missing.
var optionsOf = map[string]any{
	cmdCheck: CheckOptions{},
	cmdPack:  PackOptions{},
}

type result struct {
	out, err string
	code     int
}

func run(t *testing.T, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(args, strings.NewReader(""), &out, &errb)
	return result{out: out.String(), err: errb.String(), code: code}
}

func command(t *testing.T, name string) cli.Command {
	t.Helper()
	c, err := Commands(Meta{UI: cli.NewMockUi()})[name]()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHelpListsEveryOption(t *testing.T) {
	for name, opts := range optionsOf {
		help := command(t, name).Help()
		typ := reflect.TypeOf(opts)
		for i := range typ.NumField() {
			if long := typ.Field(i).Tag.Get("long"); long != "" && !strings.Contains(help, "-"+long) {
				t.Errorf("%s: option -%s is not in its help", name, long)
			}
		}
	}
}

func TestEveryOptionsTypeIsChecked(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, o := range optionsOf {
		listed[reflect.TypeOf(o).Name()] = true
	}
	found := 0
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || !strings.HasSuffix(ts.Name.Name, "Options") {
				return true
			}
			found++
			if !listed[ts.Name.Name] {
				t.Errorf("%s (%s) is not in optionsOf, so nothing checks its help", ts.Name.Name, f)
			}
			return true
		})
	}
	// The guard must be able to fire: it has to have seen the types it guards.
	if found < len(optionsOf) {
		t.Fatalf("found %d options types in the source, fewer than the %d listed: the scan is broken", found, len(optionsOf))
	}
}

func TestEveryCommandDescribesItself(t *testing.T) {
	for name := range Commands(Meta{UI: cli.NewMockUi()}) {
		c := command(t, name)
		if c.Synopsis() == "" {
			t.Errorf("%s has no synopsis", name)
		}
		if !strings.Contains(c.Help(), "Usage: kind-fragments "+name) {
			t.Errorf("%s: help has no usage line", name)
		}
	}
}

func TestTopLevelHelpGroupsTheCommands(t *testing.T) {
	r := run(t, "-help")
	for _, want := range []string{"Common commands", "Other commands", "check", "pack", "version"} {
		if !strings.Contains(r.out+r.err, want) {
			t.Errorf("help lacks %q:\n%s", want, r.out+r.err)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	cases := map[string][]string{
		"check without a dir":   {"check"},
		"pack, two dirs":        {"pack", "a", "b"},
		"check, unknown flag":   {"check", "-nope", "x"},
		"check, a missing dir":  {"check", filepath.Join(t.TempDir(), "none")},
		"check, a bad -set":     {"check", "-set", "nope", "../fragments/zookeeper"},
		"check, a wrong type":   {"check", "-set", "tick_ms=x", "../fragments/zookeeper"},
		"check, a bad manifest": {"check", writeFragment(t, "schema: 2\nname: z\n")},
	}
	for name, args := range cases {
		if r := run(t, args...); r.code != 1 || r.err == "" {
			t.Errorf("%s: code %d, out %q, err %q; want 1 with an error", name, r.code, r.out, r.err)
		}
	}
}

func writeFragment(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"fragment.yml": manifest, "compose.yml.tmpl": "services: {}\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheck(t *testing.T) {
	r := run(t, "check", "-instance", "coord", "-set", "tick_ms=500", "../fragments/zookeeper")
	if r.code != 0 || !strings.Contains(r.out, "coord-1:") || !strings.Contains(r.out, `ZOO_TICK_TIME: "500"`) ||
		!strings.Contains(r.out, "# coord.connect = coord-1:2181") {
		t.Fatalf("check zookeeper: %d %s %s", r.code, r.out, r.err)
	}
	if r = run(t, "check", "../fragments/kafka"); r.code != 0 || !strings.Contains(r.out, "it requires zk") {
		t.Fatalf("check kafka: %d %s %s", r.code, r.out, r.err)
	}
}

func TestPackIsReproducibleAndPrintsTheRequirements(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.tar"), filepath.Join(dir, "b.tar")
	r := run(t, "pack", "-o", a, "../fragments/kafka")
	if r.code != 0 || strings.TrimSpace(r.out) != "-requires-fragment=zk=kind-compose/fragment/zookeeper@^0" {
		t.Fatalf("pack: %d %q %s", r.code, r.out, r.err)
	}
	run(t, "pack", "-o", b, "../fragments/kafka")
	ab, err := os.ReadFile(a) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	bb, err := os.ReadFile(b) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ab, bb) {
		t.Fatal("packing the same files twice gave two tars")
	}
}

func TestVersion(t *testing.T) {
	if r := run(t, "version"); r.code != 0 || strings.TrimSpace(r.out) != Name+" "+Version {
		t.Fatalf("version: %d %q %q", r.code, r.out, r.err)
	}
}

func TestNormaliseFlags(t *testing.T) {
	got := normaliseFlags([]string{"-instance=x", "-o", "--set", "k", "--", "-z"})
	want := []string{"--instance=x", "-o", "--set", "k", "--", "-z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normaliseFlags = %v, want %v", got, want)
	}
}

func TestCLIReferenceIsCurrent(t *testing.T) {
	path := filepath.Join("..", "docs", "cli.md")
	want := Reference()
	if os.Getenv("UPDATE_CLI_REFERENCE") != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // the docs dir
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path) //nolint:gosec // the repo's own docs
	if err != nil {
		t.Fatalf("%v (run `make docs`)", err)
	}
	if string(got) != want {
		t.Fatal("docs/cli.md is out of date: run `make docs`")
	}
}
