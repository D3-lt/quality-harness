// Command qh-drift is the standalone entry point for the same gate shipped in qh.
package main

import (
	"os"

	"adrlint/cli/drift"
)

func main() { os.Exit(drift.Main(os.Args[1:])) }
