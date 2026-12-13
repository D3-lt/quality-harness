package task

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/report"
)

const formatLine = "**Format:** compact"

func shortExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "SHORT-TASK.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, open := strings.Cut(strings.ReplaceAll(string(b), "\r\n", "\n"), "````markdown\n")
	example, _, closed := strings.Cut(rest, "\n````")
	if !open || !closed || !strings.Contains(example, formatLine) {
		t.Fatal("missing compact task in SHORT-TASK.md")
	}
	return example
}

func checkShort(text string) (CheckOut, *report.Findings) {
	errs := &report.Findings{}
	out := CheckTask(CheckIn{Name: "T1-add-items.md", Text: text, AllStems: []string{"T1-add-items"}, Errors: errs, World: checksio.World{Env: corpus.Real{}}})
	return out, errs
}

func TestCompactTaskExample(t *testing.T) {
	example := shortExample(t)
	out, errs := checkShort(example)
	if len(errs.Blocking)+len(errs.Unproven) != 0 || len(errs.Advice) != 1 || !strings.Contains(errs.Advice[0], "UNRUN — the proof-map") {
		t.Fatalf("expected just the ADR-018 notice, got %+v", errs)
	}
	if out.Info == nil || !out.Info.HasMLog || out.Info.AccAll == "" || len(out.Info.Tests) != 1 || out.Info.Tests[0].Name != "TestAdd" {
		t.Fatalf("lost acceptance or evidence inputs: %+v", out.Info)
	}
	for _, heading := range []string{"Goal", "Affected Files", "Acceptance", "Tests", "Verification Log", "Mutation Log"} {
		_, missing := checkShort(strings.Replace(example, "## "+heading, "## Other", 1))
		if !strings.Contains(strings.Join(missing.Advice, "\n"), "missing section ## "+heading) {
			t.Errorf("no advice for missing %s: %+v", heading, missing)
		}
		if heading == "Acceptance" && len(missing.Blocking) == 0 {
			t.Error("missing acceptance must still block")
		}
	}
}

func TestCompactTaskOptIn(t *testing.T) {
	example := shortExample(t)
	for _, other := range []string{"", "> " + formatLine, "    " + formatLine, "`" + formatLine + "`", "```md\n" + formatLine + "\n```", "~~~\n" + formatLine + "\n~~~", "<!--\n" + formatLine + "\n-->", "<!-- -->" + formatLine, "## Goal\n" + formatLine, formatLine + " extra", formatLine + "\n" + formatLine, "**Format:** unknown\n" + formatLine} {
		_, errs := checkShort(strings.Replace(example, formatLine, other, 1))
		advice := strings.Join(errs.Advice, "\n")
		for _, want := range []string{"missing section ## Invariants", "missing **Depends-on:** header", "Ordered Steps has no '1.'"} {
			if !strings.Contains(advice, want) {
				t.Errorf("%q activated compact mode, lost %q", other, want)
			}
		}
	}
	_, errs := checkShort("---\n" + formatLine + "\n---\n" + strings.Replace(example, formatLine, "", 1))
	if !strings.Contains(strings.Join(errs.Advice, "\n"), "missing section ## Invariants") {
		t.Error("frontmatter activated compact mode")
	}
}

func TestCompactTaskDeclarations(t *testing.T) {
	example := shortExample(t)
	for _, steps := range []string{"", "1. Implement Add."} {
		_, errs := checkShort(example + "\n\n## Ordered Steps\n" + steps)
		if !strings.Contains(strings.Join(errs.Advice, "\n"), "step 1 must establish the failing test") {
			t.Errorf("ignored Ordered Steps %q: %+v", steps, errs)
		}
	}
	out, errs := checkShort(strings.Replace(example, formatLine, formatLine+"\n**Proof map:** v1\n**Depends-on:** T9\n**Covers:** F-1\n**Produces:** cart", 1))
	for _, want := range []string{"no valid top-level Ordered Steps", "matches no sibling task file"} {
		if !strings.Contains(strings.Join(errs.Blocking, "\n"), want) {
			t.Errorf("lost %q: %+v", want, errs)
		}
	}
	if out.Info.Dep != "T9" || out.Info.Produces != "cart" || strings.Join(out.Covers, ",") != "F-1" {
		t.Errorf("lost declarations: %+v, %+v", out.Covers, out.Info)
	}
}

func TestCompactTaskEvidence(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "docs", "port", "golden", "negative", "code-done-without-mutant", "docs", "adr", "ADR-001-cart-totals-are-integer-cents", "tasks")
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	readme := read("README.md")
	out, _ := checkShort(shortExample(t))
	tasks := []checksio.Task{out.Info.IO("T1")}
	verified := checksio.CheckVerification(checksio.VerificationIn{World: checksio.World{Env: corpus.Real{}}, Tasks: tasks, Readme: readme})
	if !strings.Contains(strings.Join(verified.Findings.Blocking, "\n"), "marked done") {
		t.Fatalf("done without evidence: %+v", verified.Findings)
	}
	out, _ = checkShort(formatLine + "\n" + read("T1-add-items.md"))
	mutated := checksio.CheckMutationEvidence(checksio.MutationIn{Tasks: []checksio.Task{out.Info.IO("T1")}, Readme: readme})
	if !strings.Contains(strings.Join(mutated.Findings.Blocking, "\n"), "has no ## Mutation Log") {
		t.Fatalf("done without mutation evidence: %+v", mutated.Findings)
	}
}
