package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	checksio "adrlint/checks/io"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/textx"
)

const (
	verificationLog = "Verification Log"
	mutationLog     = "Mutation Log"
)

var (
	filledPlaceholder  = regexp.MustCompile(`(?m)^<Filled during execution:[^\n]*>\s*$`)
	writtenPlaceholder = regexp.MustCompile(`(?ms)^<Tool-written by.*?>\s*$`)
	exitField          = regexp.MustCompile(` · exit (\S+) · `)
	validSHA           = regexp.MustCompile("^" + rows.SHAField + "$")
	driveRoot          = regexp.MustCompile(`^[A-Za-z]:[/\\]?$`)
	tickRun            = regexp.MustCompile("`+")
)

// A command or a failed assertion may contain an absolute home directory.
// Match both path separators, without redacting someone else's longer path.
func redactHome(block string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" || home == "\\" || driveRoot.MatchString(home) {
		return block
	}
	spellings := []string{home, strings.ReplaceAll(home, "\\", "/"), strings.ReplaceAll(home, "/", "\\")}
	for i := range spellings {
		spellings[i] = regexp.QuoteMeta(spellings[i])
	}
	pattern := "(?:" + strings.Join(spellings, "|") + ")"
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		pattern = "(?i)" + pattern
	}
	var b strings.Builder
	start := 0
	for _, loc := range regexp.MustCompile(pattern).FindAllStringIndex(block, -1) {
		if loc[1] < len(block) && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-", rune(block[loc[1]])) {
			continue
		}
		b.WriteString(block[start:loc[0]])
		b.WriteByte('~')
		start = loc[1]
	}
	b.WriteString(block[start:])
	return b.String()
}

func (v *run) checkEntry(entry, sha string, kind rows.RowKind) int {
	if len(splitlines(entry)) == 1 && rows.MatchRow(rows.MatchIn{Kind: kind, Line: strings.TrimSpace(entry)}).Matched {
		return 0
	}
	reason := "one or more fields are malformed. Nothing was recorded; check the fields and run it again."
	if validSHA.MatchString(sha) {
		if m := exitField.FindStringSubmatch(entry); m != nil && strings.HasPrefix(m[1], "-") {
			reason = fmt.Sprintf("The exit field is `%s`: a fence ended by a signal has no exit status this grammar records. Nothing was recorded; run it again.", m[1])
		} else {
			reason = fmt.Sprintf("The sha field `%s` is well-formed, so another field is not; compare the entry with the evidence grammar.", sha)
		}
	} else if sha != "human-observed" {
		reason = fmt.Sprintf("The sha field is `%s` — git's `core.abbrev` decides its width, and this grammar accepts 4 to 64 hex characters (or `no-git`). Set `core.abbrev` to a width in that range.", sha)
	}
	return v.fail("refusing to write an entry the evidence grammar cannot read: `%s`. %s", entry, reason)
}

// The grammar reports offsets in Unicode code points. A byte slice here
// would corrupt a task as soon as the first non-ASCII heading or log row.
func appended(text, section, block string) (string, bool) {
	span := grammar.SectionSpan(grammar.SectionSpanIn{Text: text, Heading: section})
	if !span.Found {
		return "", false
	}
	start, bodyStart, end := textx.ByteOffset(text, span.Start), textx.ByteOffset(text, span.BodyStart), textx.ByteOffset(text, span.End)
	head := text[start:bodyStart]
	if !strings.HasSuffix(head, "\n") {
		head += "\n"
	}
	body := text[bodyStart:end]
	lead := len(body) - len(strings.TrimLeftFunc(body, textx.IsSpace))
	body = body[strings.LastIndexByte(body[:lead], '\n')+1:]
	body = filledPlaceholder.ReplaceAllString(body, "")
	body = writtenPlaceholder.ReplaceAllString(body, "")
	body = strings.Trim(body, "\n")
	if body != "" {
		body += "\n"
	}
	tail := text[end:]
	if tail != "" {
		tail = "\n" + tail
	}
	return text[:start] + head + body + block + "\n" + tail, true
}

func (v *run) appendEntry(section, block string, timing map[string]int64) int {
	block = redactHome(block)
	data, err := readFile(v.task)
	if err != nil {
		return v.couldNotRead(v.task, err)
	}
	if decode(data) != v.text {
		// Detached runs may outlast edits to the task. Re-read the validated
		// document and retain the original fence's digest on the appended row.
		if code := v.readTask(); code != 0 {
			return code
		}
	}
	updated, ok := appended(v.text, section, block)
	if !ok {
		return v.fail("%s: no ## %s section — add an empty `## %s` heading to the task file and re-run. This tool appends entries; it does not create the section, because a task file's shape is the author's.", v.name, section, section)
	}
	raw := updated
	if bytes.Contains(data, []byte("\r\n")) {
		raw = strings.ReplaceAll(raw, "\n", "\r\n")
	}
	if err := os.WriteFile(v.task, []byte(raw), 0644); err != nil {
		return v.couldNotRead(v.task, err)
	}
	v.text = updated
	entry, _, _ := strings.Cut(block, "\n")
	if err := writeReceipt(v.task, entry, timing); err != nil {
		fmt.Fprintf(v.errOut, "[adr-verify] the row is written, and its receipt is not (%v): adr-lint refuses it until it is committed (ADR-117)\n", err)
	}
	return 0
}

// ADR-117 receipts bind the exact redacted row on disk, never excerpt lines
// that happened to resemble evidence in an untrusted command's output.
func writeReceipt(task, entry string, timing map[string]int64) error {
	output, ok := git(filepath.Dir(task), "rev-parse", "--absolute-git-dir", "--show-prefix")
	lines := strings.Split(output, "\n")
	if !ok || len(lines) < 2 || strings.TrimSpace(lines[0]) == "" {
		return nil
	}
	dir := filepath.Join(resolved(strings.TrimSpace(lines[0])), "quality-harness")
	if root := os.Getenv("QUALITY_HARNESS_STATE_DIR"); root != "" {
		abs, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		dir = filepath.Join(abs, hash(dir)[:16])
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "receipts.jsonl")
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	receipt := struct {
		Task   string           `json:"task"`
		Digest string           `json:"sha256"`
		At     string           `json:"at"`
		Timing map[string]int64 `json:"timing,omitempty"`
	}{strings.TrimSpace(lines[1]) + filepath.Base(task), hash(strings.TrimSpace(entry)), time.Now().UTC().Format("2006-01-02T15:04:05-07:00"), timing}
	if err = json.NewEncoder(f).Encode(receipt); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (v *run) human() int {
	lines, ok := section(v.text, "Acceptance")
	bound := checksio.SignoffDigest(checksio.SignoffDigestIn{Lines: lines, Present: ok})
	entry := "- " + v.today + " · human-observed · " + strings.TrimSpace(v.opts["--human"])
	if bound.OK {
		entry += " · acceptance-sha256:" + bound.Digest
	}
	if code := v.checkEntry(entry, "human-observed", rows.Vlog); code != 0 {
		return code
	}
	if code := v.appendEntry(verificationLog, entry, nil); code != 0 {
		return code
	}
	fmt.Fprintln(v.out, entry)
	return 0
}
func span(text string) string {
	width := 1
	for _, run := range tickRun.FindAllString(text, -1) {
		width = max(width, len(run)+1)
	}
	fence := strings.Repeat("`", width)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return fence + text + fence
}
func (v *run) humanMutant() int {
	o := v.opts
	if o.has("--mutant") {
		return v.fail("--human-mutant cannot be combined with --mutant — one records a mutation a tool performed and the other one a person did, and a row cannot be both. If the fence can run, use --mutant: it is the stronger evidence.")
	}
	if o.has("--human") {
		return v.fail("--human-mutant cannot be combined with --human — they write different logs (Mutation Log and Verification Log). Run them separately.")
	}
	var missing []string
	for _, key := range []string{"--from", "--to", "--test", "--test-exit", "--why"} {
		if !o.has(key) {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return v.fail("--human-mutant needs %s. Every one of them is what makes the row checkable by a reader: the diff to re-apply, the test to re-run, the code it returned, and why the Acceptance fence could not run it itself.", strings.Join(missing, ", "))
	}
	target, old, replacement, test := o["--human-mutant"], o["--from"], o["--to"], strings.TrimSpace(o["--test"])
	path := from(v.cwd, target)
	data, err := readFile(path)
	if os.IsNotExist(err) {
		return v.fail("--human-mutant file not found: %s", target)
	}
	if err != nil {
		return v.couldNotRead(path, err)
	}
	body := decode(data)
	hits := strings.Count(body, old)
	if hits == 0 {
		return v.fail("--from matches nothing in %s: a row naming a change that is not there is not evidence. Paste the line exactly as it appears in the file.", target)
	}
	if hits > 1 {
		return v.fail("--from matches %d places in %s, so the row would identify none of them. Quote enough of the line to be unique — a reader has to be able to apply this diff without guessing which occurrence you meant.", hits, target)
	}
	if replacement != "" && strings.Contains(body, replacement) {
		return v.fail("--to is already present in %s, so a reader could not tell afterwards whether this mutation had been applied or reverted -- and a second reader re-applying it would double-mutate. Quote enough of the line that the mutated form is not already there.", target)
	}
	line := strings.Count(body[:strings.Index(body, old)], "\n") + 1
	rel := relative(path, v.cwd)
	entry := fmt.Sprintf("- %s · human-observed · mutant killed · test exit %s · `%s` · line %d · from %s · to %s · test `%s` · %s", v.today, o["--test-exit"], rel, line, span(old), span(replacement), test, strings.TrimSpace(o["--why"]))
	if code := v.checkEntry(entry, "human-observed", rows.MlogHuman); code != 0 {
		return code
	}
	if code := v.appendEntry(mutationLog, entry, nil); code != 0 {
		return code
	}
	fmt.Fprintln(v.out, entry)
	fmt.Fprintf(v.out, "[adr-verify] NOTHING WAS RUN. This row records what you report having observed: the diff above, applied at %s:%d, and `%s` returning %s. It is checkable because a reader can repeat it — that is what this lane trades for the tool-written guarantee it cannot give.\n", rel, line, test, o["--test-exit"])
	return 0
}
