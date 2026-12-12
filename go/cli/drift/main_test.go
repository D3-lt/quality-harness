package drift

import (
	"bytes"
	"strings"
	"testing"

	"adrlint/corpus"
)

func runWith(files map[string]string, args ...string) (int, string, string) {
	var so, se bytes.Buffer
	code := run(args, corpus.NewFake(corpus.NewFakeIn{Files: files}), &so, &se)
	return code, so.String(), se.String()
}

func TestExitCodes(t *testing.T) {
	code, out, _ := runWith(map[string]string{"/r/a.test.js": "fetch(u)\n"}, "static", "--repo", "/r")
	if code != 1 || out != "a.test.js:1: fetch in a unit test: wrap it (fake clock / fake service)\n" {
		t.Fatalf("%d %q", code, out)
	}
	code, out, err := runWith(map[string]string{"/r/a.test.js": "fake.fetch(u)\n"}, "static", "--repo", "/r")
	if code != 0 || out != "" || !strings.Contains(err, "0 findings") {
		t.Fatalf("%d %q %q", code, out, err)
	}
	if code, _, _ := runWith(nil, "static", "--repo", "/missing"); code != 2 {
		t.Fatalf("missing repo: %d", code)
	}
	if code, _, _ := runWith(nil); code != 2 {
		t.Fatalf("no args: %d", code)
	}
	if code, _, _ := runWith(nil, "dynamic", "one.json"); code != 2 { // drift is a comparison: fewer than two runs is a usage error
		t.Fatalf("dynamic with one run: %d", code)
	}
}
