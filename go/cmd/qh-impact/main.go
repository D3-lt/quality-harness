// Command qh-impact is the standalone entry point for the same gate shipped in qh.
package main

import (
	"os"

	"adrlint/cli/impact"
)

func main() { os.Exit(impact.Main(os.Args[1:])) }
