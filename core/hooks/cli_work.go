package hooks

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

type workStage struct {
	ID     string `json:"id"`
	Entry  string `json:"entry"`
	When   string `json:"when"`
	Remedy string `json:"remedy,omitempty"`
	why    string
	core   string
}

var workStages = []workStage{
	{ID: "adr-verify", Entry: "adr-verify <task file>", When: "a task is marked done, or claims passing work, with no tool-written exit-0 entry",
		why: "The corpus's whole claim is that `done` means a tool wrote the evidence. This is the stage no skill description claimed, and the one an eval caught firing nothing."},
	{ID: "adr-execute", Entry: "/quality-harness:adr-execute <adr>", When: "an Accepted ADR has tasks that are ready and not yet done",
		core: "implement a ready task, then run adr-verify <task file>",
		why:  "The decision is made and the work is not. Execute it task by task."},
	{ID: "adr-retire", Entry: "/quality-harness:adr-retire", When: "a record is Superseded or Withdrawn but still sits in the active corpus",
		core: "review retired decisions for archiving",
		why:  "A retired decision left active still governs, and adr-context will hand it to whoever edits those files next."},
	{ID: "arch-write", Entry: "/quality-harness:arch-write", When: "a structural decision lands and the repository has no architecture document — judged by the work skill's class D; this reader cannot tell a structural record from any other, so it never selects this stage itself",
		core: "update the architecture document",
		why:  "A structural decision with no map to change is a map nobody will write later."},
	{ID: "adr-write", Entry: "/quality-harness:adr-write", When: "a spec is Ready-for-ADR and no record Covers its facts",
		core: "draft an ADR for the uncovered requirements",
		why:  "Requirements are settled and nothing has decided how to meet them."},
	{ID: "adr-write-no-tasks", Entry: "/quality-harness:adr-write", When: "accepted records have no task files",
		core: "add tasks to the accepted ADR",
		why:  "The records are classified and there is no task inventory to execute."},
	{ID: "core", Entry: "verify or execute the current work", When: "no QH corpus is in use",
		why: "Claim verification does not require a decision corpus."},
	{ID: "spec-write", Entry: "/quality-harness:spec-write", When: "the work is not yet decided",
		core: "write down the requirements",
		why:  "Nothing downstream can be verified against requirements nobody wrote."},
}

type workState struct {
	Look                string       `json:"look"`
	Records             int          `json:"records"`
	Accepted            int          `json:"accepted"`
	Undecided           int          `json:"undecidedRecords"`
	UndecidedNamed      []workIssue  `json:"undecidedNamed"`
	NotRead             []corpusPath `json:"notRead"`
	PartialBecause      []workIssue  `json:"partialBecause"`
	Tasks               int          `json:"tasks"`
	Uninspected         int          `json:"tasksUninspected"`
	Missing             int          `json:"tasksNotOnDisk"`
	Unbacked            []string     `json:"unbackedDoneClaims"`
	Ready               []string     `json:"tasksWithoutEvidence"`
	Awaiting            []string     `json:"tasksAwaitingDecision,omitempty"`
	NotYetDecided       []string     `json:"tasksUnderAnUndecidedRecord"`
	Retirable           []string     `json:"retirableInActiveCorpus"`
	ReadinessUnproven   []string     `json:"readinessUnproven"`
	Ownerless           []string     `json:"ownerlessTaskDirectories"`
	LockUnreadable      []string     `json:"lockUnreadable"`
	UnmarkedArchives    []string     `json:"unmarkedArchives"`
	ReadyButClaimedDone []string     `json:"readyButClaimedDone"`
	Specs               int          `json:"specs"`
	NestedSpecs         []string     `json:"nestedSpecs"`
	Uncovered           []string     `json:"uncoveredReadySpecs"`
	UnprovenSpecs       []string     `json:"unprovenSpecs"`
	Next                *workStage   `json:"next"`
	Layer               string       `json:"layer,omitempty"`
	Stages              []workStage  `json:"stages"`
	usesLog             bool
	coreOnly            bool
	relock              []string
}

func (s workState) nextID() string {
	if s.Look != "ok" {
		return ""
	}
	switch {
	case s.usesLog && len(s.Unbacked) > 0:
		return "adr-verify"
	case s.usesLog && len(s.Ready) > 0:
		return "adr-execute"
	case len(s.Retirable) > 0:
		return "adr-retire"
	case len(s.Uncovered) > 0:
		return "adr-write"
	case s.Accepted > 0 && s.Tasks == 0 && len(s.ReadinessUnproven) == 0:
		return "adr-write-no-tasks"
	case s.Records == 0 && s.Specs == 0 && s.Tasks == 0 && s.Undecided == 0 && len(s.NestedSpecs) == 0:
		return "core"
	default:
		return ""
	}
}

var workSimpleArg = regexp.MustCompile(`^[A-Za-z0-9_./@%+=:,-]+$`)

func workShellArg(value string) string {
	if workSimpleArg.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func workObserve(root string, listing []string, run workNextRun) workState {
	c := dcReadCorpus(root, listing, dcScreenBudget, dcQueryBudget, dcPlatform(), &dcRawTexts{})
	files := workList(root, listing)
	dangling := workDangling(root)
	notRead, failed := workNotRead(root, c)
	state := workState{
		Look: c.look, Records: len(c.records), Specs: len(files.specs), Stages: workStages,
		UndecidedNamed: []workIssue{}, NotRead: []corpusPath{}, PartialBecause: []workIssue{},
		Unbacked: []string{}, Ready: []string{}, NotYetDecided: []string{}, Retirable: []string{},
		ReadinessUnproven: []string{}, Ownerless: []string{}, LockUnreadable: []string{}, UnmarkedArchives: []string{},
		ReadyButClaimedDone: []string{}, NestedSpecs: []string{}, Uncovered: []string{}, UnprovenSpecs: []string{},
	}
	// Both profiles use this binary. Keep stage IDs stable, but only offer
	// slash commands when the installed bundle includes the skills.
	bundle := pluginRoot()
	if exists(filepath.Join(bundle, ".claude-plugin", "bundle.json")) && !exists(filepath.Join(bundle, "skills")) {
		state.coreOnly = true
		state.Stages = slices.Clone(workStages)
		for i, stage := range state.Stages {
			if stage.core != "" {
				state.Stages[i].Entry = stage.core
			}
		}
	}
	if state.Look == "ok" && (len(files.aliases) > 0 || len(dangling) > 0 || len(failed) > 0) {
		state.Look = "PARTIAL"
	}
	relative := func(file string) string { return listedPath(relPath(root, file), dcPlatform()) }
	recognised := map[string]bool{}
	for _, record := range c.records {
		recognised[record.file] = true
		if record.standing.kind == "governing" {
			state.Accepted++
		}
		if record.standing.kind == "graveyard" && !record.standing.frozen {
			state.Retirable = append(state.Retirable, relative(record.file))
		}
	}
	for _, entry := range c.unreadable {
		if entry.reason == "" && !entry.alias {
			recognised[entry.file] = true
		}
		if !entry.alias {
			reason := entry.reason
			if reason == "" {
				reason = dcUndecidedReason(entry)
			}
			state.UndecidedNamed = append(state.UndecidedNamed, workIssue{relative(entry.file), reason})
		}
		if state.Look == "PARTIAL" && (entry.reason != "" || strings.Contains(entry.status, "effect UNPROVEN")) {
			reason := entry.reason
			if reason == "" {
				reason = entry.status
			}
			state.PartialBecause = append(state.PartialBecause, workIssue{relative(entry.file), reason})
		}
	}
	state.Undecided = len(state.UndecidedNamed)
	for _, file := range notRead {
		state.NotRead = append(state.NotRead, corpusPath{relative(file)})
	}
	if state.Look == "PARTIAL" {
		for _, alias := range files.aliases {
			state.PartialBecause = append(state.PartialBecause, workIssue{relative(alias.file), dcAliasReason(root, alias.sameAs)})
		}
		for _, file := range dangling {
			state.PartialBecause = append(state.PartialBecause, workIssue{relative(file), "a link whose target does not exist, so the corpus behind it could not be read"})
		}
		for _, issue := range failed {
			state.PartialBecause = append(state.PartialBecause, workIssue{relative(issue.File), issue.Reason})
		}
	}
	state.UnmarkedArchives = append(state.UnmarkedArchives, unmarkedArchivesFor(root, listing, recognised)...)
	sort.Slice(state.UnmarkedArchives, func(i, j int) bool { return utf16Less(state.UnmarkedArchives[i], state.UnmarkedArchives[j]) })
	plans := workPlanTasks(c.unreadable)
	state.observeTasks(root, c, files, plans, run)
	uncovered, unproven := workSpecCoverage(root, c, files.specs, plans)
	for _, file := range files.nested {
		state.NestedSpecs = append(state.NestedSpecs, relative(file))
	}
	for _, file := range uncovered {
		state.Uncovered = append(state.Uncovered, relative(file))
	}
	for _, file := range unproven {
		state.UnprovenSpecs = append(state.UnprovenSpecs, relative(file))
	}
	if state.Look == "ok" {
		state.Layer = "corpus"
		next := state.nextID()
		if next == "core" {
			state.Layer = "core"
		}
		for _, stage := range state.Stages {
			if stage.ID != next {
				continue
			}
			if next == "adr-verify" && len(state.relock) > 0 {
				stage.Remedy = "adr-verify --relock --replace-hashes " + workShellArg(state.relock[0]) + " — once the change to the test is reviewed"
			}
			state.Next = &stage
			break
		}
	}
	return state
}

// RunWorkNextCLI chooses a stage only when the repository listing and record
// discovery succeeded. The JSON view retains the evidence for every stage.
func RunWorkNextCLI(args []string) int {
	root, asJSON, ok := corpusQueryArgs("work-next", args)
	if !ok {
		return 2
	}
	state := workObserve(root, trackedPaths(root), workRunNext)
	if asJSON {
		printJSON(state)
	} else {
		fmt.Print(state.text())
	}
	return 0
}
