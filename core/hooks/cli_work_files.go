package hooks

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

type workIssue struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

func (c *dcCorpus) workRead(file string) string {
	text, _ := c.raw.read(file)
	return text
}

func workCandidateProblem(file string) (string, bool) {
	info, err := os.Stat(file)
	if err != nil && dcErrorCode(err) == "ENOENT" {
		return "git lists it and it is absent from the working tree, so it could not be read", true
	}
	if err == nil {
		if !info.Mode().IsRegular() {
			return "it is not a regular file, so it was never opened", false
		}
		var handle *os.File
		handle, err = os.Open(file)
		if err == nil {
			handle.Close()
			return "", false
		}
	}
	return "it could not be read (" + dcErrorCode(err) + ")", false
}

var (
	workNumbered         = regexp.MustCompile(`^[A-Za-z]*-?\d{2,}[-_]`)
	workNumberedInCorpus = regexp.MustCompile(`^[A-Za-z]*-?\d+[-_]`)
	workLetterPrefix     = regexp.MustCompile(`^[A-Za-z]+-?\d`)
	workTaskName         = regexp.MustCompile(`(?:^|/)tasks/[^/]+$`)
	workFlatSpec         = regexp.MustCompile(`(?:^|/)docs/specs/[^/]+\.md$`)
	workNestedSpec       = regexp.MustCompile(`(?s)(?:^|/)docs/specs/.+\.md$`)
)

// Record-shaped files beyond the normal discovery arms need an explicit
// observation. Keep unreadable candidates separate from opened non-records.
func workNotRead(root string, c *dcCorpus) (found []string, failed []workIssue) {
	found = append(found, c.notRecognised...)
	listed := map[string]bool{}
	counted := map[string]bool{}
	for _, file := range found {
		listed[file] = true
	}
	for _, record := range c.records {
		listed[record.file] = true
		if record.hasID {
			counted[record.id] = true
		}
	}
	for _, entry := range c.unreadable {
		listed[entry.file] = true
	}
	for _, rel := range c.tracked.files {
		norm := listedPath(rel, dcPlatform())
		file := dcListedAbsolute(root, norm)
		if listed[file] {
			continue
		}
		dir, base := path.Split(norm)
		kept := dcAnyRecordDirectory(strings.Split(dir, "/"))
		numbered := workNumbered
		if kept {
			numbered = workNumberedInCorpus
		}
		ext := asciiLower(path.Ext(base))
		if ext == ".rst" || ext == ".adoc" || ext == ".txt" {
			if kept && numbered.MatchString(base) && dcCorpusEligible(dir+"x.md") {
				id, _ := dcRecordID(base, "", false)
				if !counted[id] {
					failed = append(failed, workIssue{file, "its format (" + ext + ") is one no reader parses, so whether it is a record was not read"})
				}
			}
			continue
		}
		trimmed := strings.TrimRightFunc(base, func(r rune) bool { return r == '.' || dcJSSpace(r) })
		if trimmed != base && strings.HasSuffix(asciiLower(trimmed), ".md") && dcCorpusEligible(dir+trimmed) && numbered.MatchString(trimmed) {
			tail := "whitespace"
			if dcJSTrim(base[len(trimmed):]) != "" {
				tail = "a dot"
			}
			failed = append(failed, workIssue{file, "its name ends in " + tail + " after .md, so no reader reads it as a record"})
			continue
		}
		if !dcCorpusEligible(norm) || !numbered.MatchString(base) {
			continue
		}
		if kept || workLetterPrefix.MatchString(base) {
			if _, read := c.raw.lookup(file); !read {
				if reason, _ := workCandidateProblem(file); reason != "" {
					failed = append(failed, workIssue{file, reason})
					continue
				}
			}
			found = append(found, file)
			continue
		}
		text, err := c.raw.read(file)
		if err != nil {
			reason := fmt.Sprintf("it runs past %d KiB, so whether it carries a status was not read", dcRecordLimit/1024)
			if !errors.Is(err, errDcTooBig) {
				problem, absent := workCandidateProblem(file)
				if absent {
					continue
				}
				reason = problem
				if reason == "" {
					reason = "it could not be read (" + dcErrorCode(err) + ")"
				}
			}
			failed = append(failed, workIssue{file, reason})
		} else if _, ok := dcRecordStatus(text); ok {
			found = append(found, file)
		}
	}
	return found, failed
}

type workFiles struct {
	tasks, notOnDisk, uninspected, archiveUnknown, specs, nested []string
	aliases                                                      []*dcAlias
}

func workList(root string, listing []string) workFiles {
	files := workFiles{}
	listed := make([]string, 0, len(listing))
	for _, rel := range listing {
		listed = append(listed, listedPath(rel, dcPlatform()))
	}
	listed = dcOrdered(listed)
	cache := map[string]frozen{}
	readmes := archiveReadmes(listed)
	var taskPaths []string
	for _, rel := range listed {
		lower := asciiLower(rel)
		if !strings.HasSuffix(lower, ".md") {
			continue
		}
		parts := strings.Split(rel, "/")
		dirs := parts[:len(parts)-1]
		file := dcListedAbsolute(root, rel)
		if workTaskName.MatchString(rel) && !strings.HasSuffix(lower, "readme.md") {
			switch underFrozenArchive(root, dirs, cache, readmes) {
			case isFrozen:
				continue
			case frozenUnknown:
				files.archiveUnknown = append(files.archiveUnknown, filepath.Dir(file))
				continue
			}
			if !listedUnderUninterestingDirectory(dirs) {
				taskPaths = append(taskPaths, file)
			}
		}
		if listedUnderUninterestingDirectory(dirs) {
			continue
		}
		switch {
		case workFlatSpec.MatchString(lower):
			files.specs = append(files.specs, file)
		case workNestedSpec.MatchString(lower):
			files.nested = append(files.nested, file)
		}
	}
	kept, aliases := dcOnceByRealPath(taskPaths, func(string) bool { return false })
	files.aliases = aliases
	for _, file := range kept {
		if _, err := os.Stat(file); err != nil {
			switch dcErrorCode(err) {
			case "ENOENT", "ENOTDIR":
				files.notOnDisk = append(files.notOnDisk, file)
			default:
				files.uninspected = append(files.uninspected, file)
			}
		} else {
			files.tasks = append(files.tasks, file)
		}
	}
	return files
}

func workDangling(root string) []string {
	var found []string
	for _, dir := range corpusDirNames {
		file := filepath.Join(root, filepath.FromSlash(dir))
		info, err := os.Lstat(file)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if _, err := os.Stat(file); err != nil {
			found = append(found, file)
		}
	}
	return found
}
