package hooks

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

func (s adrState) text() string {
	const shown = 12
	var b strings.Builder
	say := func(format string, values ...any) { fmt.Fprintf(&b, format, values...) }
	more := func(n int) {
		if n > shown {
			say("  (+%d more; --json for all)\n", n-shown)
		}
	}
	notRead := func() {
		n := len(s.NotRead)
		if n == 0 {
			return
		}
		say("\n%d file(s) are not records adr-lint recognises (no Status, no `## Context` or `## Decision` heading, or a Status other than `**Status:**` outside an adr or decisions directory), so no reader counts them:\n", n)
		for _, entry := range s.NotRead[:min(n, shown)] {
			say("  %s\n", entry.File)
		}
		more(n)
	}
	if s.Read == 0 && (s.Look == "PARTIAL" || len(s.Unread) == 0) {
		if s.Look == "PARTIAL" {
			say("could-not-look: a listed record could not be read, or its standing could not be established (PARTIAL). This is not \"no decision records found\".\n")
		} else {
			say("No decision records found under this repository.\n")
		}
		notRead()
		return terminalText(b.String())
	}
	say("%d record(s) read; %d governing; %d path(s) touched by their tasks.\n", s.Read, s.Governing, s.Touched)
	var unopened, strange, nameless []adrUnread
	pending := 0
	for _, entry := range s.Unread {
		switch {
		case entry.Reason != nil:
			unopened = append(unopened, entry)
		case entry.Status == nil:
			nameless = append(nameless, entry)
		case dcRecordStatusKind(*entry.Status) == "pending":
			pending++
		default:
			strange = append(strange, entry)
		}
	}
	if n := len(unopened); n > 0 {
		say("\n%d listed file(s) could NOT be opened, so this is PARTIAL — nothing below says what they decide:\n", n)
		for _, entry := range unopened[:min(n, shown)] {
			say("  %s  [%s]\n", entry.File, *entry.Reason)
		}
	}
	if pending != 0 {
		say("\n%d record(s) are Proposed or Draft and govern nothing yet, which is correct — they are not counted above.\n", pending)
	}
	if n := len(strange) + len(nameless); n > 0 {
		say("\n%d file(s) were opened and could NOT be read as a record, so they govern nothing and nothing else will tell you that:\n", n)
		for _, entry := range append(strange, nameless...)[:min(n, shown)] {
			status := "no **Status:** line"
			if entry.Status != nil {
				status = truncateUTF16([]rune(*entry.Status), 44)
			}
			say("  %s  [%s]\n", entry.File, status)
		}
		if n > shown {
			say("  (+%d more)\n", n-shown)
		}
		if len(strange) > 0 {
			say("A status this reader does not know is a decision it cannot apply. Either\nspell it the way the corpus already spells its governing records, or say so here.\n")
		}
	}
	notRead()
	if len(s.Areas) == 0 && s.Touched != 0 {
		say("\nNo record declares a `Governs:` scope. That is normal and nothing is wrong:\nauthority is inferred from the paths each record's tasks touched, and every\nreader below works from that.\n")
		if len(s.widest) > 0 {
			say("Declaring one changes what `adr-context` hands the next session to edit those\npaths. These touch the most, so a declaration there is worth the most:\n")
			for _, record := range s.widest[:min(len(s.widest), 3)] {
				say("  %s  %d path(s)  %s\n", adrLabel(record), len(record.governs), quotedCorpusText(record.title))
			}
		}
		say("Ask about one path with `adr-context <path>`.\n")
	}
	if n := len(s.Areas); n > 0 {
		say("\nWhat governs what, as it stands now:\n")
		areas := slices.Clone(s.Areas)
		sort.SliceStable(areas, func(i, j int) bool { return utf16Less(areas[i].Path+",", areas[j].Path+",") })
		for _, area := range areas[:min(n, shown)] {
			holder := area.GovernedBy[0]
			say("  %s%s %s  %s\n", area.Path, strings.Repeat(" ", max(0, 32-utf16Len(area.Path))), holder.ID, quotedCorpusText(holder.Title))
			for _, old := range area.Replaced[:area.firstReplaced] {
				say("  %32s replaced %s — %s\n", "", old.ID, quotedCorpusText(old.Title))
			}
		}
		more(n)
	}
	if len(s.Contested) > 0 {
		say("\nContested — the corpus says two things about the same code:\n")
		for _, entry := range s.Contested {
			say("  %s: %s\n", entry.Path, strings.Join(entry.Records, " and "))
		}
	}
	if n := len(s.DuplicateIDs); n > 0 {
		say("\nOne id names more than one record — each is read on its own, and nothing here can\nsay which one a reference to that id means:\n")
		for _, entry := range s.DuplicateIDs[:min(n, shown)] {
			say("  %s  %s\n", entry.ID, strings.Join(entry.Files, ", "))
		}
	}
	if n := len(s.Orphans); n > 0 {
		say("\nGoverning nothing this tool can locate — no `Governs:` header and no task\n`Affected Files`, so nothing points these decisions at the code:\n")
		for _, entry := range s.Orphans[:min(n, shown)] {
			say("  %s  %s\n", entry.ID, entry.File)
		}
		more(n)
	}
	if n := len(s.UnknownScope); n > 0 {
		say("\nWhat these govern is UNPROVEN — a task file beside them could not be opened, so its\n`Affected Files` were never read:\n")
		for _, entry := range s.UnknownScope[:min(n, shown)] {
			say("  %s  %s\n", entry.ID, strings.Join(entry.UnreadTasks, ", "))
		}
	}
	if n := len(s.Unmatched); n > 0 {
		say("\nDeclared but matching nothing git tracks — these decisions govern no\nfile, and `adr-context` will answer \"none governs\" for the code they were\nwritten about:\n")
		for _, p := range s.Unmatched[:min(n, shown)] {
			say("  %s\n", p)
		}
		more(n)
	}
	if len(s.Dangling) > 0 {
		say("\nSuperseded by a record that is not in this corpus:\n")
		for _, entry := range s.Dangling {
			say("  %s  %s\n", entry.ID, entry.Status)
		}
	}
	if len(s.ByUnread) > 0 {
		say("\nSuperseded by a record that could not be read:\n")
		for _, entry := range s.ByUnread {
			say("  %s  %s → %s (%s)\n", entry.ID, entry.Status, entry.Target, entry.Reason)
		}
	}
	return terminalText(b.String())
}
