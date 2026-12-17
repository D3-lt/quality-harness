package hooks

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	workRowTask      = regexp.MustCompile(`^\[?(t\d+)\b`)
	workFilenameTask = regexp.MustCompile(`^t\d+`)
	workHeadingTask  = regexp.MustCompile(`^#[\s\p{Z}\x{feff}]+(?:Task[\s\p{Z}\x{feff}]+)?[^\s\p{Z}\x{feff}]*?(T\d+)\b`)
	workDoneClaim    = regexp.MustCompile(`(?m)^[\t\v\f\p{Z}\x{feff}]*[-*]?[\t\v\f\p{Z}\x{feff}]*\*{0,2}(?:status|state):?\*{0,2}:?[\t\v\f\p{Z}\x{feff}]*done\b`)
	workMarkedDone   = regexp.MustCompile(`\bmarked[\s\p{Z}\x{feff}]+done\b`)
	workExitZero     = regexp.MustCompile(`(?m)^- \d{4}-\d{2}-\d{2} · [^\n\r\x{2028}\x{2029}]*· exit 0\b`)
	workBlocked      = regexp.MustCompile(`(?m)^\*\*blocked-on:\*\*[\s\p{Z}\x{feff}]*[^\s\p{Z}\x{feff}]`)
	workAcceptance   = regexp.MustCompile(`(?m)^##[\s\p{Z}\x{feff}]+acceptance`)
	workHuman        = regexp.MustCompile(`(?m)^[ \t]*acceptance is human-observed:`)
)

func workReadmeDone(dir string) map[string]bool {
	ids := map[string]bool{}
	text, _ := dcReadRawBounded(filepath.Join(dir, "README.md"), dcRecordLimit)
	for _, row := range dcGfmTableRows(strings.Split(text, "\n")) {
		for i, cell := range row.cells {
			match := workRowTask.FindStringSubmatch(asciiLower(cell))
			if match == nil {
				continue
			}
			for _, value := range row.cells[i+1:] {
				if asciiLower(value) == "done" {
					ids[match[1]] = true
					break
				}
			}
			break
		}
	}
	return ids
}

func workClaimedInReadme(cache map[string]map[string]bool, file, text string) bool {
	id := workFilenameTask.FindString(asciiLower(filepath.Base(file)))
	if id == "" {
		match := workHeadingTask.FindStringSubmatch(text)
		if match == nil {
			return false
		}
		id = asciiLower(match[1])
	}
	dir := filepath.Dir(file)
	if cache[dir] == nil {
		cache[dir] = workReadmeDone(dir)
	}
	return cache[dir][id]
}

func workUnfinished(lower, file string, hasLog bool, accepted, undecided workReadiness) bool {
	if hasLog || workBlocked.MatchString(lower) || !workAcceptance.MatchString(lower) {
		return false
	}
	if workHuman.MatchString(lower) {
		// A human-observed acceptance needs adr-next's judgement of the sign-off.
		// A STOP is unfinished even though the task carries a signature.
		for _, reading := range []workReadiness{accepted, undecided} {
			if reading.listed[file] {
				return !reading.done[file]
			}
		}
	}
	return true
}

// Undecided records include every task in their shared directory. Inspect each
// file once for readiness and coverage even if hundreds of plans name it.
func workPlanTasks(entries []dcUnreadable) []string {
	var plans []string
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.alias {
			continue
		}
		for _, file := range entry.taskFiles {
			if !seen[file] {
				seen[file] = true
				plans = append(plans, file)
			}
		}
	}
	return plans
}

func (s *workState) observeTasks(root string, c *dcCorpus, files workFiles, plans []string, run workNextRun) {
	s.Tasks = len(files.tasks)
	s.Missing = len(files.notOnDisk)
	s.Uninspected = len(files.uninspected)
	owner := map[string]string{}
	allowed := map[string]bool{}
	for _, file := range files.tasks {
		allowed[file] = true
	}
	var governing []string
	for _, record := range c.records {
		if record.standing.kind == "governing" && !record.standing.frozen {
			governing = append(governing, record.taskFiles...)
		}
		for _, file := range record.taskFiles {
			owner[file] = record.standing.kind
		}
		for _, file := range record.unreadTasks {
			owner[file] = record.standing.kind
		}
	}
	for _, file := range plans {
		if _, known := owner[file]; !known {
			owner[file] = ""
		}
	}
	accepted := workReadinessFrom(root, governing, allowed, run)
	undecided := workReadinessFrom(root, plans, allowed, run)
	readmes := map[string]map[string]bool{}
	withheld := map[string]bool{}
	claimedDone := map[string]bool{}
	var unopenable, ownerless, locks []string
	rel := func(file string) string { return listedPath(relPath(root, file), dcPlatform()) }
	for _, file := range files.tasks {
		kind, owned := owner[file]
		if !owned {
			ownerless = append(ownerless, filepath.Dir(file))
		}
		note := accepted.notes[file]
		if strings.Contains(note, "could not be read — the file is there") {
			withheld[file] = true
			s.LockUnreadable = append(s.LockUnreadable, rel(file))
			locks = append(locks, filepath.Dir(file))
		}
		text, err := c.raw.read(file)
		if err != nil && err != errDcTooBig {
			// A size limit alone is not evidence that the file could not be opened.
			if reason, _ := workCandidateProblem(file); reason != "" {
				unopenable = append(unopenable, filepath.Dir(file))
				continue
			}
		}
		lower := asciiLower(text)
		hasLog := workExitZero.MatchString(text)
		if hasLog {
			s.usesLog = true
		}
		if owned && kind != "governing" && workUnfinished(lower, file, hasLog, accepted, undecided) {
			s.NotYetDecided = append(s.NotYetDecided, rel(file))
		}
		if withheld[file] || accepted.unreadable[file] {
			continue
		}
		if !workDoneClaim.MatchString(lower) && !workMarkedDone.MatchString(lower) && !workClaimedInReadme(readmes, file, text) {
			continue
		}
		// Prefer adr-next's actual lock and evidence checks. Only when the task was
		// outside its reading can an exit-zero line stand in for that verdict.
		if accepted.listed[file] && accepted.done[file] || !accepted.listed[file] && hasLog {
			continue
		}
		claimedDone[file] = true
		s.Unbacked = append(s.Unbacked, rel(file))
		if strings.Contains(note, "--relock --replace-hashes") {
			s.relock = append(s.relock, rel(file))
		}
	}
	// Two records may share a task directory. Check each answer's actual owner,
	// even though the directory was reached from an Accepted record.
	for _, file := range accepted.decisions {
		if owner[file] == "governing" && !withheld[file] {
			s.Awaiting = append(s.Awaiting, rel(file))
		}
	}
	for _, file := range accepted.ready {
		if owner[file] != "governing" || withheld[file] {
			continue
		}
		s.Ready = append(s.Ready, rel(file))
		if claimedDone[file] {
			s.ReadyButClaimedDone = append(s.ReadyButClaimedDone, rel(file))
		}
	}
	for _, dir := range dcOrdered(ownerless) {
		s.Ownerless = append(s.Ownerless, rel(dir))
	}
	uncertain := append(accepted.unproven, files.archiveUnknown...)
	for _, file := range files.notOnDisk {
		uncertain = append(uncertain, filepath.Dir(file))
	}
	for _, file := range files.uninspected {
		uncertain = append(uncertain, filepath.Dir(file))
	}
	uncertain = append(uncertain, ownerless...)
	uncertain = append(uncertain, locks...)
	uncertain = append(uncertain, unopenable...)
	for _, dir := range dcOrdered(uncertain) {
		s.ReadinessUnproven = append(s.ReadinessUnproven, rel(dir))
	}
}
