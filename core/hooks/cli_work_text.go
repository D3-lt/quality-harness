package hooks

import (
	"fmt"
	"strings"
)

func (s workState) listedApart() string {
	var parts []string
	if s.Missing != 0 {
		parts = append(parts, fmt.Sprintf("%d that git lists and the disk does not hold", s.Missing))
	}
	if s.Uninspected != 0 {
		parts = append(parts, fmt.Sprintf("%d that git lists and could not be inspected", s.Uninspected))
	}
	if len(parts) == 0 {
		return ""
	}
	return " on disk, and " + strings.Join(parts, " and ")
}

func (s workState) text() string {
	var b strings.Builder
	say := func(format string, values ...any) { fmt.Fprintf(&b, format, values...) }
	const shown = 5
	more := func(n int) {
		if n > shown {
			say("  (+%d more; --json for all)\n", n-shown)
		}
	}
	paths := func(files []string, prefix string) {
		for _, file := range files[:min(shown, len(files))] {
			say("  %s%s\n", prefix, visiblePath(file))
		}
		more(len(files))
	}
	pick := func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	}
	switch s.Look {
	case "UNPROVEN":
		return "could-not-look: git could not list the tree (UNPROVEN). This is not an empty corpus and not a reason to begin at spec-write.\n"
	case "PARTIAL":
		say("could-not-look: part of the corpus could not be read (PARTIAL). This is not an empty corpus and not a reason to begin at spec-write.\n")
		for _, issue := range s.PartialBecause[:min(shown, len(s.PartialBecause))] {
			say("  %s: %s\n", visiblePath(issue.File), issue.Reason)
		}
		more(len(s.PartialBecause))
		paths(s.ReadinessUnproven, "readiness UNPROVEN: ")
		return terminalText(b.String())
	}
	say("%d record(s), %d accepted, %d task file(s)%s, %d spec(s).", s.Records, s.Accepted, s.Tasks, s.listedApart(), s.Specs)
	if s.Undecided > 0 {
		say(" %d further record(s) are not acted on: not yet Accepted, or with a Status this reader cannot read.", s.Undecided)
	}
	say("\n")
	unusual := 0
	for _, entry := range s.UndecidedNamed {
		if entry.Reason == "a plan, not yet decided" {
			continue
		}
		if unusual < shown {
			say("  not acted on: %s: %s\n", pathInCode(entry.File), entry.Reason)
		}
		unusual++
	}
	more(unusual)
	if n := len(s.NotRead); n > 0 {
		var names []string
		for _, entry := range s.NotRead[:min(3, n)] {
			names = append(names, pathInCode(entry.File))
		}
		say("  not read: %d file(s) are not records adr-lint recognises (a numbered file with a frontmatter status outside any adr or decisions directory, or one with no Status or no `## Context` or `## Decision` heading), so no reader reads them as records: %s", n, strings.Join(names, ", "))
		if n > 3 {
			say(" (+%d more; --json for all)", n-3)
		}
		say("\n")
	}
	if n := len(s.UnprovenSpecs); n > 0 {
		say("\n%d spec file(s) have an UNPROVEN Status (unreadable, binary, missing, unknown, or two different values). They are not counted as \"not Ready-for-ADR\".\n", n)
	}
	if n := len(s.NestedSpecs); n > 0 {
		say("\n%d spec file(s) sit in a subdirectory of docs/specs/, which this reader does not read, so their Status is UNPROVEN: not \"no spec\", and not an all-clear:\n", n)
		paths(s.NestedSpecs, "")
	}
	if s.Tasks != 0 && s.Records == 0 {
		say("\n%d task file(s) and NOT ONE record: this reader found no decision records at all, which over a corpus that plainly has task files is a discovery failure rather than an empty corpus. Records are found by filename (`0043-thing.md`, `ADR-12-thing.md`) or, inside an `adr` directory, by carrying both a Status line and a Context or Decision section. Read anything below as a reading of what this tool could find, which here is nothing.\n", s.Tasks)
	}
	if n := len(s.NotYetDecided); n > 0 {
		say("\n%d unfinished task file(s) belong to a record this reader cannot execute — Proposed, Draft, or a status it does not recognise. They are not counted as ready, because a record is a work order only once it is Accepted:\n", n)
		paths(s.NotYetDecided, "")
	}
	if n := len(s.Ownerless); n > 0 {
		say("\n%d task director%s no record owning %s: no record owning these tasks was found, so whether they are a work order is UNKNOWN. They are not counted as ready, and the readiness below names them too:\n", n, pick(n, "y has", "ies have"), pick(n, "it", "them"))
		paths(s.Ownerless, "")
	}
	if n := len(s.ReadinessUnproven); n > 0 {
		say("\n%d task director%s could not be read by adr-next, sit under a README whose archive marker could not be decided, hold a task git lists that is not on disk, have no record owning them, or hold a task withheld by a test lock over a file that could not be read, so readiness there is UNPROVEN — not \"nothing ready\" (ADR-005):\n", n, pick(n, "y", "ies"))
		paths(s.ReadinessUnproven, "")
	}
	if n := len(s.LockUnreadable); n > 0 {
		say("\n%d task%s withheld by a test lock over a file that could not be read: the evidence is there, but the locked test file is not UTF-8 text, or not openable by this process, so done is UNPROVEN. Make that file readable; re-running `adr-verify` cannot change it. `adr-lint` names the file:\n", n, pick(n, " is", "s are"))
		paths(s.LockUnreadable, "")
	}
	moved := map[string]bool{}
	for _, file := range s.relock {
		moved[file] = true
	}
	var held, claimed []string
	for _, file := range s.ReadyButClaimedDone {
		if moved[file] {
			held = append(held, file)
		} else {
			claimed = append(claimed, file)
		}
	}
	if n := len(claimed); n > 0 {
		say("\n%d task%s both READY and claimed done without evidence — `adr-verify` %s first (%s also counted among the ready tasks and the unbacked done claims):\n", n, pick(n, " is", "s are"), pick(n, "it", "them"), pick(n, "it is", "they are"))
		paths(claimed, "")
	}
	if n := len(held); n > 0 {
		say("\n%d ready task%s exit-0 evidence, held back only by a moved test lock — once the change to the test is reviewed, `adr-verify --relock --replace-hashes <task file>`; bare `adr-verify` is refused again:\n", n, pick(n, " carries", "s carry"))
		paths(held, "")
	}
	gatePrefix := ""
	if s.coreOnly {
		gatePrefix = "qh "
	}
	for _, archive := range s.UnmarkedArchives {
		say("\n%s looks like an archive but has no Lifecycle marker, so it is read as live; `%sadr-retire-check --adopt <active> <archive>` reports what adopting it needs; it changes nothing.\n", pathInCode(archive), gatePrefix)
	}
	if n := len(s.Awaiting); n > 0 {
		say("\n%d task%s a human choice. Read the Awaiting-decision header in each listed file.\n", n, pick(n, " needs", "s need"))
		paths(s.Awaiting, "")
		if s.Next == nil {
			if len(s.Ready) > 0 && !s.usesLog {
				say("\nNo exit-0 Verification Log entry was found. Check the project’s evidence before selecting an independent task.\n")
				paths(s.Ready, "")
			}
			return terminalText(b.String())
		}
	}
	if s.Next == nil {
		switch {
		case s.coreOnly && s.Tasks > 0 && !s.usesLog:
			say("\nNo exit-0 Verification Log entry was found in %d task file(s). Check the project’s evidence before selecting a task.\n", s.Tasks)
		case s.Tasks > 0 && !s.usesLog:
			say("\n%d task file(s) and not one exit-0 Verification Log entry: this corpus records evidence some other way, so the execution stages cannot see it. Everything below is still the flow; only the state reading is blind here.\n", s.Tasks)
		case s.Records == 0 && s.Undecided > 0:
			say("\nA QH corpus is in use here: %d record(s) were found, and none carries a status this reader acts on (unreadable, missing, or not yet Accepted), so this is not \"no corpus\" and not an all-clear. Read them with `%sadr-state` or `adr-lint <record>`.\n", s.Undecided, gatePrefix)
		case len(s.ReadinessUnproven) > 0 || len(s.NestedSpecs) > 0:
			what := "spec files"
			if len(s.ReadinessUnproven) > 0 {
				what = "directories"
			}
			say("\nNothing this reader could see is waiting; the %s above were not read, so this is not an all-clear.\n", what)
		default:
			say("\nNothing in the QH corpus is waiting.\n")
		}
		if s.coreOnly {
			return terminalText(b.String())
		}
		for _, stage := range s.Stages {
			say("  %-36s %s\n", stage.Entry, stage.When)
		}
		return terminalText(b.String())
	}
	when := s.Next.When
	var evidence []string
	switch s.Next.ID {
	case "core":
		if len(s.NotRead) > 0 {
			say("\nNo record this reader recognises is in use: the %d record-shaped file(s) named above were not read, so this is not \"no corpus\".\n", len(s.NotRead))
			when = "no record this reader recognises is in use"
		} else {
			say("\nNo QH corpus is in use.\n")
		}
	case "adr-verify":
		evidence = s.Unbacked
	case "adr-execute":
		evidence = s.Ready
	case "adr-retire":
		evidence = s.Retirable
	case "adr-write":
		evidence = s.Uncovered
	}
	say("\nNext: %s\n  because %s.\n  %s\n", s.Next.Entry, when, s.Next.why)
	for _, file := range evidence[:min(shown, len(evidence))] {
		say("    %s\n", visiblePath(file))
	}
	if n := len(evidence); n > shown {
		say("    (+%d more)\n", n-shown)
	}
	if s.Next.Remedy != "" {
		say("\n  %d of these carry a moved test lock, which bare `adr-verify` would refuse again: %s.\n", len(s.relock), visiblePath(s.Next.Remedy))
	}
	return terminalText(b.String())
}
