package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// RunOrientationCLI renders the SessionStart brief without a session or any writes.
func RunOrientationCLI(args []string) int {
	directory := "."
	for _, arg := range args {
		if !strings.HasPrefix(arg, "--") {
			directory = arg
			break
		}
	}
	directory = resolvePath(directory)
	if !isDir(directory) {
		fmt.Fprintf(os.Stderr, "orientation: no such directory %s\n", directory)
		return 2
	}
	text := strings.TrimSpace(sessionOrientation(directory, func(string, string) bool { return true }, false))
	if text == "" {
		text = "Nothing to orient in " + directory + ": the orientation is empty for this directory."
	}
	fmt.Println(text)
	return 0
}

type decisionSummary struct {
	File       string   `json:"file"`
	Title      string   `json:"title"`
	Status     string   `json:"status,omitempty"`
	Governs    []string `json:"governs"`
	EnforcedBy []string `json:"enforcedBy,omitempty"`
	Why        string   `json:"why,omitempty"`
}

type decisions struct {
	Look      string             `json:"look,omitempty"`
	Read      *int               `json:"read"`
	Outside   []string           `json:"outside,omitempty"`
	Governing []decisionSummary  `json:"governing"`
	Graveyard []decisionSummary  `json:"graveyard"`
	Unproven  *[]decisionSummary `json:"unproven,omitempty"`
}

func printJSON(value any) {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

// RunContextCLI takes one snapshot for the entire query. An unlisted corpus, an
// outside target and a searched corpus with no hits have distinct answers.
func RunContextCLI(args []string) int {
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "adr-context:", err)
		return 2
	}
	if len(args) == 2 && args[0] == "--hook" {
		fmt.Print(dcDecisionContext(root, trackedPaths(root))(args[1]))
		return 0
	}
	asJSON := slices.Contains(args, "--json")
	if slices.Contains(args, "--index") || slices.Contains(args, "--audit") {
		return contextReportCLI(root, args, asJSON)
	}
	result := decisions{Governing: []decisionSummary{}, Graveyard: []decisionSummary{}}
	var targets []string
	base := canonical(root)
	for _, arg := range args {
		if strings.HasPrefix(arg, "--") {
			continue
		}
		targets = append(targets, arg)
		target := arg
		if !filepath.IsAbs(target) {
			target = filepath.Join(base, target)
		}
		rel, err := filepath.Rel(base, canonical(target))
		if err != nil || !filepath.IsLocal(rel) {
			result.Outside = append(result.Outside, arg)
		}
	}
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "usage: adr-context [--json] <path>...")
		return 2
	}
	if len(result.Outside) != 0 {
		if asJSON {
			printJSON(result)
		} else {
			verb := "is"
			if len(result.Outside) > 1 {
				verb = "are"
			}
			fmt.Printf("Outside this corpus: %s %s not under %s, so the records here say nothing about it. This is NOT \"no decision governs it\" — ask from that repository, where its own corpus can answer.\n", strings.Join(result.Outside, ", "), verb, root)
		}
		return 2
	}
	tracked := trackedPaths(root)
	if tracked == nil {
		result.Look = "UNPROVEN"
		if asJSON {
			printJSON(result)
		} else {
			fmt.Println("could-not-look: git could not list the tree (UNPROVEN).")
		}
		return 0
	}
	corpus := dcQueryCorpus(root, tracked)
	governing, graveyard, unproven := corpus.governingPaths(targets, root)
	count := len(corpus.records)
	result.Read = &count
	result.Look = corpus.look
	summarize := func(records []*dcRecord) []decisionSummary {
		summaries := make([]decisionSummary, 0, len(records))
		for _, r := range records {
			summaries = append(summaries, decisionSummary{File: posixListed(relPath(root, r.file)), Title: r.title, Status: r.standing.status, Governs: r.governs, EnforcedBy: r.enforcedBy})
		}
		return summaries
	}
	result.Governing = summarize(governing)
	result.Graveyard = summarize(graveyard)
	unknown := make([]decisionSummary, 0, len(unproven))
	for _, r := range unproven {
		unknown = append(unknown, decisionSummary{File: posixListed(relPath(root, r.file)), Title: r.title, Governs: r.governs, Why: r.unproven})
	}
	result.Unproven = &unknown
	if asJSON {
		printJSON(result)
		return 0
	}
	switch {
	case corpus.look == "PARTIAL" || len(corpus.unreadable) > 0 && count == 0:
		fmt.Println("could-not-look: a listed record could not be read, or its standing could not be established (PARTIAL). This is not \"no decision records found\".")
		for _, r := range unknown {
			fmt.Printf("UNPROVEN  %s — %s [%s]\n", filepath.FromSlash(r.File), r.Title, r.Why)
		}
	case count == 0:
		fmt.Println("No decision records found under this repository.")
	case len(governing) == 0 && len(graveyard) == 0:
		fmt.Printf("Read %d record(s); none governs %s.\n", count, strings.Join(targets, ", "))
	}
	for _, r := range result.Governing {
		enforced := ""
		if len(r.EnforcedBy) > 0 {
			enforced = "  [caught by: " + strings.Join(r.EnforcedBy, ", ") + "]"
		}
		fmt.Printf("GOVERNS   %s — %s%s\n", r.File, r.Title, enforced)
	}
	for _, r := range result.Graveyard {
		fmt.Printf("DECIDED AGAINST  %s — %s [%s]\n", r.File, r.Title, r.Status)
	}
	return 0
}
