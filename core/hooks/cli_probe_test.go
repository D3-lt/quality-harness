package hooks

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCorpusProbeScrubsAbsolutePaths(t *testing.T) {
	scrub := probeScrubber("/srv/project", "/srv/plugin", "/tmp", "/srv/home")
	for in, want := range map[string]string{
		"read /srv/project/docs/a.md":                           "read ./docs/a.md",
		"from /srv/plugin/bin/tool":                             "from <plugin>/bin/tool",
		"docs/tmp/x ./tmp/x /tmp/qh/x /srv/home/y":              "docs/tmp/x ./tmp/x <tmp>/qh/x <home>/y",
		"file:///srv/else/x and ~/secret/work":                  "<path> and ~<path>",
		"error:/opt/private/file":                               "error:<path>",
		"at \"/opt/Example's secret/private/task.md\"":          "at \"<path>\"",
		"D:\\Projects\\Example Person\\private\\task.md failed": "<path> failed",
		"//server/share/private/task.md":                        "<path>",
		"https://example.invalid/?q=/api/v1":                    "https://example.invalid/?q=<path>",
		"a / b and ./x/y and T.md:9":                            "a / b and ./x/y and T.md:9",
	} {
		if got := scrub(in); got != want {
			t.Errorf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestCorpusProbeLintBatch(t *testing.T) {
	names := []string{"a.md", "b.md"}
	text := "==> a.md exit=0\n[PASS] a.md\n  advice: x\n==> b.md exit=1\n[FAIL] b.md\n  unrelated\n  file holds NUL bytes\n"
	for _, broken := range []string{"", strings.Replace(text, "b.md exit", "wrong exit", 1), strings.Replace(text, "exit=1", "exit=x", 1)} {
		if got := probeParseBatch(broken, names); got != nil {
			t.Errorf("accepted incomplete batch: %v", got)
		}
	}
	got := probeParseBatch(text, names)
	if len(got) != 2 || got["a.md"].Code != 0 || got["b.md"].Code != 1 {
		t.Fatalf("%v", got)
	}
	p := corpusProbe{scrub: func(s string) string { return s }}
	first := p.lintResult("a.md", got["a.md"])
	second := p.lintResult("b.md", got["b.md"])
	if first["verdict"] != "PASS" || !reflect.DeepEqual(first["advice"], []any{"advice: x"}) || second["verdict"] != "FAIL" || second["reason"] != "file holds NUL bytes" {
		t.Fatalf("%v %v", first, second)
	}
}

func TestCorpusProbeDiff(t *testing.T) {
	before := probeParse(`{"look":"ok","corpora":["docs"],"workNext":{"ready":[],"next":{"id":"a"}},"adrLint":[{"file":"a.md","verdict":"PASS","advice":[]}],"timings":[{"reader":"adr-next","ms":1000}],"load":{"start":2,"end":2,"cores":10}}`)
	after := probeParse(`{"look":"ok","corpora":["docs"],"workNext":{"ready":["T.md"],"next":{"id":"b"}},"adrLint":[{"file":"a.md","verdict":"FAIL","reason":"no /opt/hidden/x\nwhy"}],"timings":[{"reader":"adr-next","ms":3000}],"load":{"start":2,"end":12,"cores":10}}`)
	scrub := probeScrubber("", "", "", "")
	if got := probeDiff(before, before, scrub); !reflect.DeepEqual(got, []string{"nothing changed"}) {
		t.Fatal(got)
	}
	want := []string{"workNext.ready: + T.md", "workNext.next.id: a → b", "adrLint a.md: PASS → FAIL — no <path>\\nwhy", "slower: adr-next 1000 → 3000 ms — unattributable: the after run had load 12 on 10 cores"}
	if got := probeDiff(before, after, scrub); !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	after["look"] = "UNPROVEN"
	if got := probeDiff(before, after, scrub); !reflect.DeepEqual(got, []string{"look: ok → UNPROVEN: not compared"}) {
		t.Fatal(got)
	}
}

func TestCorpusProbeAttest(t *testing.T) {
	before := probeParse(`{"probe":{"readers":{"sha256":"old"}},"look":"PARTIAL","corpora":["docs"],"adrLint":[{"file":"good","verdict":"PASS"},{"file":"nul","verdict":"unread"}]}`)
	after := probeParse(`{"probe":{"readers":{"sha256":"new","git":"head","dirty":false},"native":{"look":"ok","at":"head"}},"sessionStart":{"exit":0},"look":"PARTIAL","corpora":["docs"],"workNext":{"tasks":4,"records":3},"adrLint":[{"file":"good","verdict":"FAIL"},{"file":"nul","verdict":"unread"}]}`)
	out := func() map[string]any {
		data, err := json.Marshal(probeAttest(after, "review", before))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "docs") {
			t.Fatalf("corpus names in attestation: %s", data)
		}
		return probeParse(string(data))
	}
	a := out()
	if a["look"] != "PARTIAL" || a["at"] != "head" || a["notCompared"] != float64(1) || probeObject(a["verdictChanges"])["passToFail"] != float64(1) {
		t.Fatalf("%v", a)
	}
	after["sessionStart"] = nil
	if a = out(); a["at"] != nil || a["look"] != "UNPROVEN" {
		t.Fatal(a)
	}
	before = after
	if a = out(); a["verdictChanges"] != nil || a["notCompared"] != nil {
		t.Fatal(a)
	}
}
