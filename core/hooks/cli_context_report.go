package hooks

import (
	"fmt"
	"os"
	"path/filepath"
)

// These are explicit queries. Keep their work (including retaining raw text
// for the audit) out of every edit hook and ordinary path lookup.
func contextReportCLI(root string, args []string, asJSON bool) int {
	mode := ""
	for _, arg := range args {
		if arg == "--json" {
			continue
		}
		if mode != "" || arg != "--index" && arg != "--audit" {
			fmt.Fprintln(os.Stderr, "usage: adr-context (--index | --audit) [--json]")
			return 2
		}
		mode = arg
	}
	// A subdirectory listing can omit the entire decision corpus.
	root = gitRepositoryRoot(root)
	var tracked []string
	if root != "" {
		tracked = trackedPaths(root)
	}
	var raw *dcRawTexts
	if mode == "--audit" {
		raw = &dcRawTexts{}
	}
	reader := newDcCorpusReader()
	reader.textOnly = mode == "--index"
	c := reader.readCorpus(root, tracked, dcScreenBudget, dcQueryBudget, dcPlatform(), raw)
	snapshot := contextSnapshot{Look: "UNPROVEN", Unproven: []contextFinding{}}
	if tracked != nil {
		snapshot.Look = "ok"
		count := len(c.records)
		snapshot.Read = &count
	}
	for _, u := range c.unreadable {
		if dcRecordStatusKind(u.status) == "pending" || mode == "--audit" && u.reason == "" && specName(filepath.Base(u.file)) {
			continue
		}
		why := u.reason
		if why == "" {
			why = dcUndecidedReason(u)
		}
		snapshot.unknown(contextFinding{File: posixListed(relPath(root, u.file)), Kind: "record", Reason: why})
	}
	if mode == "--audit" {
		report := auditRecords(root, c, snapshot)
		if asJSON {
			printJSON(report)
		} else {
			report.summary()
			if report.Read != nil {
				fmt.Printf("Checked %d invalidation(s), %d missing target(s) or notice(s).\n", report.Checked, len(report.Missing))
			}
			for _, item := range report.Missing {
				item.print("MISSING")
			}
			for _, item := range report.Enforcement {
				if item.Kind == "explained" {
					item.print("NONE")
				} else {
					item.print("ADVICE")
				}
			}
		}
		if len(report.Missing) > 0 {
			return 1
		}
		return report.code()
	}
	report := indexRecords(root, c, snapshot)
	if asJSON {
		printJSON(report)
	} else {
		report.summary()
		for _, row := range report.Paths {
			for _, file := range row.Governing {
				fmt.Printf("GOVERNS  %q  %q\n", row.Path, file)
			}
			for _, file := range row.Graveyard {
				fmt.Printf("DECIDED AGAINST  %q  %q\n", row.Path, file)
			}
			for _, file := range row.Unproven {
				fmt.Printf("UNPROVEN  %q  %q\n", row.Path, file)
			}
		}
		for _, item := range report.Unresolved {
			item.print("UNRESOLVED")
		}
	}
	return report.code()
}

type contextFinding struct {
	File   string `json:"file"`
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"`
	Target string `json:"target,omitempty"`
	Reason string `json:"reason"`
}

func (item contextFinding) print(label string) {
	edge := ""
	if item.Target != "" {
		edge = "  " + item.Source + " → " + item.Target
	}
	fmt.Printf("%s  %q%s  %s\n", label, item.File, edge, quotedCorpusText(item.Reason))
}

type contextSnapshot struct {
	Look     string           `json:"look"`
	Read     *int             `json:"read"`
	Unproven []contextFinding `json:"unproven"`
}

func (s *contextSnapshot) unknown(item contextFinding) {
	s.Look = "PARTIAL"
	s.Unproven = append(s.Unproven, item)
}

func (s contextSnapshot) code() int {
	if s.Look != "ok" {
		return 3
	}
	return 0
}

func (s contextSnapshot) summary() {
	if s.Read == nil {
		fmt.Println("UNPROVEN  Git could not list the tree.")
		return
	}
	fmt.Printf("Read %d record(s) (%s).\n", *s.Read, s.Look)
	for _, item := range s.Unproven {
		item.print("UNPROVEN")
	}
}
