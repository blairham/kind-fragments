// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package command is kind-fragments' command line, laid out as Nomad's is:
// one type per command, each embedding Meta, gathered by Commands into a
// hashicorp/cli factory. When kind-compose starts the binary, Main serves the
// source plugin instead.
package command

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	kcplugin "github.com/blairham/kind-compose/pkg/plugin"
	"github.com/hashicorp/cli"

	"github.com/blairham/kind-fragments/internal/server"
)

// Version is stamped via -ldflags at build time.
var Version = "dev"

// Name is the binary's name.
const Name = "kind-fragments"

// Command names, shared by the factory, each command's Name and the help.
const (
	cmdCheck   = "check"
	cmdPack    = "pack"
	cmdVersion = "version"
)

// Commands returns every command by name.
func Commands(meta Meta) map[string]cli.CommandFactory {
	m := func() Meta { return meta }
	return map[string]cli.CommandFactory{
		cmdCheck:   func() (cli.Command, error) { return &CheckCommand{Meta: m()}, nil },
		cmdPack:    func() (cli.Command, error) { return &PackCommand{Meta: m()}, nil },
		cmdVersion: func() (cli.Command, error) { return &VersionCommand{Meta: m()}, nil },
	}
}

// commonCommands lead the top-level help.
var commonCommands = []string{cmdCheck, cmdPack}

// Main serves the source plugin when kind-compose started this process (its
// handshake cookie is set), and runs the command line otherwise.
func Main(args []string) int {
	if kcplugin.LaunchedAsSource() {
		kcplugin.ServeSource(server.Server{})
		return 0
	}
	return Run(args, os.Stdin, os.Stdout, os.Stderr)
}

// Run runs the command line with the given streams and returns the exit code.
func Run(args []string, in io.Reader, out, errOut io.Writer) int {
	meta := Meta{UI: &cli.BasicUi{Reader: in, Writer: out, ErrorWriter: errOut}, Out: out, Err: errOut}
	c := &cli.CLI{
		Name:        Name,
		Version:     Version,
		Args:        args,
		Commands:    Commands(meta),
		HelpFunc:    helpFunc(),
		HelpWriter:  out,
		ErrorWriter: errOut,
	}
	code, err := c.Run()
	if err != nil {
		meta.UI.Error("Error executing CLI: " + err.Error())
		return 1
	}
	return code
}

// helpFunc lists the common commands first, then the rest, as Nomad does.
func helpFunc() cli.HelpFunc {
	return func(commands map[string]cli.CommandFactory) string {
		var b strings.Builder
		b.WriteString("Usage: kind-fragments [-version] [-help] <command> [args]\n\n")
		b.WriteString(styles.title.Render(Name) + ": kind-compose's fragments source plugin.\n")
		b.WriteString("\nkind-compose starts it to render a project's fragments:;\n" +
			"these commands are for a fragment's author.\n")
		common := map[string]bool{}
		for _, n := range commonCommands {
			common[n] = true
		}
		var other []string
		for n := range commands {
			if !common[n] {
				other = append(other, n)
			}
		}
		sort.Strings(other)
		helpList(&b, commands, "Common commands", commonCommands)
		helpList(&b, commands, "Other commands", other)
		return b.String()
	}
}

// helpList writes one titled group of commands with their synopses.
func helpList(b *strings.Builder, commands map[string]cli.CommandFactory, title string, names []string) {
	b.WriteString("\n" + styles.heading.Render(title) + ":\n")
	width := 0
	for _, n := range names {
		width = max(width, len(n))
	}
	for _, n := range names {
		f, ok := commands[n]
		if !ok {
			continue
		}
		c, err := f()
		if err != nil {
			continue
		}
		fmt.Fprintf(b, "    %s    %s\n", styles.accent.Render(pad(n, width)), c.Synopsis())
	}
}

// helpText trims a command's help.
func helpText(s string) string { return strings.TrimSpace(s) }

func pad(s string, n int) string {
	if w := len([]rune(s)); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
