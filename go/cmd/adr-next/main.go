// Command adr-next is the Go build of plugin/bin/adr-next: which task is ready to execute, and what proves it done.
// It is the process boundary: os.Args, standard input and the two streams; everything else is go/next over corpus.Real.
package main

import (
	"fmt"
	"os"

	"adrlint/corpus"
	"adrlint/next"
)

func main() {
	exe, _ := os.Executable()
	out := next.Main(next.MainIn{Env: corpus.Real{}, Args: os.Args[1:], Stdin: os.Stdin, Exe: exe})
	fmt.Fprint(os.Stdout, out.Stdout)
	fmt.Fprint(os.Stderr, out.Stderr)
	os.Exit(out.Code)
}
