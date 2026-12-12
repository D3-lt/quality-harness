// Command adr-lint is the standalone entry point for the same gate shipped in qh.
package main

import (
	"os"

	"adrlint/cli/lint"
)

func main() { os.Exit(lint.Main(os.Args[1:])) }
