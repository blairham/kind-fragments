// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Command kind-fragments is kind-compose's fragments source plugin. Started
// by kind-compose it serves the plugin; run by a fragment's author it is a
// small command line (check, pack, version).
package main

import (
	"os"

	"github.com/blairham/kind-fragments/command"
)

func main() { os.Exit(command.Main(os.Args[1:])) }
