package main

import (
	"os"

	"adrlint/cli/adr"
)

func main() {
	os.Exit(adr.Main(os.Args[1:]))
}
