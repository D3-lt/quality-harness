// ADR-137 T2: a decision corpus read the way plugin/scripts/decision-corpus.mjs's adrCorpus reads it on the edit hook's path,
// and the text its decisionContext prints: discovery from the git listing (recordFilesFromListing and the streamed content
// screen), one read per real path (onceByRealPath), the record, screen and size budgets, task attribution, decisionsGoverning's
// path filter and the five-per-group text. T1's record rules (decisioncorpus.go) are what it composes.
package hooks

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const (
	dcRecordBudget = 200              // Hook budget (ADR-137).
	dcQueryBudget  = 2000             // Explicit queries can cover a larger corpus.
	dcScreenBudget = 64 * 1024 * 1024 // SCREEN_BUDGET: bytes the content screen streams in one look.
	dcRecordLimit  = 512 * 1024       // a record past this many bytes is not read.
	dcLinkLimit    = 32               // linksIn's limit.
	dcShown        = 5                // records named per group before `(+N more)`.
)

var errDcTooBig = errors.New("runs past the record limit")

// dcPlatform is process.platform for the platforms whose rules differ here.
func dcPlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

// dcErrorCode is the code Node gives a failed file call, `unreadable` where it gives none.
func dcErrorCode(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ENOENT:
			return "ENOENT"
		case syscall.EACCES:
			return "EACCES"
		case syscall.EPERM:
			return "EPERM"
		case syscall.ELOOP:
			return "ELOOP"
		case syscall.ENOTDIR:
			return "ENOTDIR"
		case syscall.ENAMETOOLONG:
			return "ENAMETOOLONG"
		case syscall.EISDIR:
			return "EISDIR"
		case syscall.EIO:
			return "EIO"
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "ENOENT"
	}
	return "unreadable"
}

// dcReadBounded is readRegularText(file, limit) with a lone CR made a line feed: a regular file's text, refused past limit bytes
// by the bytes read, never by a size asked first.
func dcReadBounded(file string, limit int64) (string, error) {
	text, err := dcReadRawBounded(file, limit)
	return dcNormaliseCR(text), err
}

func dcReadRawBounded(file string, limit int64) (string, error) {
	st, err := os.Stat(file)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > limit {
		return "", errDcTooBig
	}
	return dcDecodeUTF8(b), nil
}

// work-next consults the same records, tasks and specs after discovery. Reuse
// only complete regular-file reads within dcRecordLimit, before normalizing
// line endings. Other readers leave this nil and retain no extra text.
type dcRawTexts struct {
	files map[string]string
	used  int
}

func (s *dcRawTexts) keep(file, text string) {
	if s == nil {
		return
	}
	// Bound retention separately from the screen budget. A miss just reads
	// the file again, with the usual per-file limit.
	size := len(file) + len(text)
	if size > dcScreenBudget-s.used {
		return
	}
	if s.files == nil {
		s.files = map[string]string{}
	}
	if _, seen := s.files[file]; !seen {
		s.files[file] = text
		s.used += size
	}
}

func (s *dcRawTexts) lookup(file string) (string, bool) {
	if s == nil {
		return "", false
	}
	text, ok := s.files[file]
	return text, ok
}

func (s *dcRawTexts) read(file string) (string, error) {
	if text, ok := s.lookup(file); ok {
		return text, nil
	}
	text, err := dcReadRawBounded(file, dcRecordLimit)
	if err == nil {
		s.keep(file, text)
	}
	return text, err
}

// dcCorpusReader is corpusReader: one observation per file and per directory listing in one look.
type dcCorpusReader struct {
	*dcReader
	siblings map[string]dcSiblingTasks
	tasks    map[string][]string
	shared   map[string]*dcSharedTasks
	textOnly bool // The explicit index cannot attribute paths from a binary task.
}

func newDcCorpusReader() *dcCorpusReader {
	return &dcCorpusReader{
		dcReader: newDcReader(),
		siblings: map[string]dcSiblingTasks{},
		tasks:    map[string][]string{},
		shared:   map[string]*dcSharedTasks{},
	}
}

func (r *dcCorpusReader) taskText(file string) (string, error) {
	body, err := r.text(file)
	if r.textOnly && strings.ContainsRune(body, 0) {
		return "", errors.New("task contains a NUL byte")
	}
	return body, err
}

// --- The content screen (screenAdmits, lineStream) ----------------------------

// dcWalk is one walk of the screen: the fence open, and whether each discriminator was seen outside every fence.
type dcWalk struct {
	fence         string
	bold, heading bool
}

func (w *dcWalk) step(line string, frontmatter bool) {
	if !frontmatter {
		var fenced bool
		fenced, w.fence = dcFenceStep(line, w.fence)
		if fenced {
			return
		}
	}
	w.bold = w.bold || strings.HasPrefix(line, "**Status:**")
	w.heading = w.heading || dcRecordSection(line)
}

// dcLineStream is lineStream: lines out of text chunks, a CR ending one chunk and an LF starting the next one break.
type dcLineStream struct {
	part      strings.Builder
	pendingCR bool
	take      func(string)
}

func (s *dcLineStream) write(chunk string) {
	start := 0
	if s.pendingCR && strings.HasPrefix(chunk, "\n") {
		start = 1
	}
	s.pendingCR = false
	for i := start; i < len(chunk); i++ {
		c := chunk[i]
		if c != '\r' && c != '\n' {
			continue
		}
		s.part.WriteString(chunk[start:i])
		s.take(s.part.String())
		s.part.Reset()
		lone := c == '\r' && (i+1 == len(chunk) || chunk[i+1] != '\n')
		if c == '\r' && !lone {
			i++
		}
		start = i + 1
		if lone && start == len(chunk) {
			s.pendingCR = true
		}
	}
	s.part.WriteString(chunk[start:])
}

func (s *dcLineStream) end() {
	s.take(s.part.String())
	s.part.Reset()
}

// dcIncompleteTail is where an unfinished UTF-8 character starts at the end of b, len(b) when none does: StringDecoder holds
// those bytes for the next chunk.
func dcIncompleteTail(b []byte) int {
	for k := 1; k <= 3 && k <= len(b); k++ {
		c := b[len(b)-k]
		if c&0xc0 == 0x80 {
			continue
		}
		need := 1
		switch {
		case c >= 0xc0 && c < 0xe0:
			need = 2
		case c >= 0xe0 && c < 0xf0:
			need = 3
		case c >= 0xf0 && c < 0xf8:
			need = 4
		}
		if need > k {
			return len(b) - k
		}
		return len(b)
	}
	return len(b)
}

const (
	dcHeadUnread = iota // no line yet
	dcHeadOpen          // inside the assumed frontmatter
	dcHeadClosed        // the frontmatter closed
	dcHeadNone          // the file has none
)

// dcScreenAdmits is screenAdmits: whether the file holds a line-start `**Status:**` and a record heading outside every fence,
// streamed in 64 KiB reads. budget is spent by the bytes read; answered is false (Node's null) once it runs out.
func dcScreenAdmits(file string, budget *int, raw *dcRawTexts) (admitted, answered bool, err error) {
	f, err := os.Open(file)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	block, plain := &dcWalk{}, &dcWalk{}
	head := dcHeadUnread
	lines := &dcLineStream{take: func(line string) {
		switch head {
		case dcHeadUnread:
			head = dcHeadNone
			if dcFrontmatterOpen.MatchString(line) {
				head = dcHeadOpen
			}
			block.step(line, head == dcHeadOpen)
		case dcHeadOpen:
			if dcFrontmatterEnd.MatchString(line) {
				head = dcHeadClosed
			}
			block.step(line, true)
		default:
			block.step(line, false)
		}
		plain.step(line, false)
	}}
	decided := func() *dcWalk {
		switch head {
		case dcHeadClosed:
			return block
		case dcHeadNone:
			return plain
		}
		return nil
	}
	buf := make([]byte, 64*1024)
	var carry []byte
	for first := true; ; first = false {
		n, rerr := io.ReadFull(f, buf)
		if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
			return false, false, rerr
		}
		if budget != nil && n > 0 {
			*budget -= n
			if *budget < 0 {
				return false, false, nil
			}
		}
		if n > 0 {
			data := append(carry, buf[:n]...)
			cut := dcIncompleteTail(data)
			carry = append([]byte{}, data[cut:]...)
			text := dcDecodeUTF8(data[:cut])
			// A short first block reached EOF. Never retain a prefix, a
			// partial UTF-8 sequence or bytes refused by the screen budget.
			if first && n < len(buf) && cut == n {
				raw.keep(file, text)
			}
			lines.write(text)
		} else {
			lines.write(dcDecodeUTF8(carry))
			lines.end()
		}
		if walk := decided(); walk != nil && walk.bold && walk.heading {
			return true, true, nil
		}
		if n == 0 {
			break
		}
	}
	walk := decided()
	if walk == nil {
		walk = plain
	}
	return walk.bold && walk.heading, true, nil
}

// --- Discovery (recordFilesFromListing) and one read per file (onceByRealPath) ---

type dcDiscovery struct {
	files      []string
	byName     map[string]bool
	failed     []dcUnreadable
	unscreened string
}

func dcAnyRecordDirectory(parts []string) bool {
	for _, part := range parts {
		if dcRecordDirectory(part) {
			return true
		}
	}
	return false
}

// dcRecordFilesFromListing is recordFilesFromListing: every eligible listed path named like a record, under a record directory
// as listed or where it really is, or admitted by the content screen, in listing order.
func dcRecordFilesFromListing(root string, tracked []string, screenBudget int, platform string, raw *dcRawTexts) dcDiscovery {
	d := dcDiscovery{byName: map[string]bool{}}
	realRoot, rootErr := dcRealpath(root)
	// The running platform, not the parameter: decision-corpus.mjs:1372 splits a placed path with separatorsOf(process.platform)
	// whatever platform recordFilesFromListing was handed, and this mirrors that quirk exactly (ADR-137 T4).
	splitPlaced := func(placed string) []string {
		if dcPlatform() == "win32" {
			return dcSplitSlashes(placed)
		}
		return strings.Split(placed, "/")
	}
	placedDirectory := map[string]bool{}
	placedUnderRecordDirectory := func(directory string) bool {
		if answer, ok := placedDirectory[directory]; ok {
			return answer
		}
		answer := false
		if rootErr == nil {
			if real, err := dcRealpath(dcListedAbsolute(root, directory)); err == nil {
				if placed, ok := dcInside(realRoot, real); ok {
					answer = dcAnyRecordDirectory(splitPlaced(placed))
				}
			}
		}
		placedDirectory[directory] = answer
		return answer
	}
	placedFileUnderRecordDirectory := func(absolute string) bool {
		st, err := os.Lstat(absolute)
		if err != nil || st.Mode()&os.ModeSymlink == 0 || rootErr != nil {
			return false
		}
		real, err := dcRealpath(absolute)
		if err != nil {
			return false
		}
		placed, ok := dcInside(realRoot, real)
		// The running platform, as decision-corpus.mjs:1383's directoriesOf(placed) takes it by default (ADR-137 T4).
		return ok && dcAnyRecordDirectory(dcDirectoriesOf(placed, dcPlatform()))
	}
	budget := screenBudget
	for _, rel := range tracked {
		norm := listedPath(rel, platform)
		if !dcCorpusEligible(norm) {
			continue
		}
		base, dirNorm := norm, ""
		if slash := strings.LastIndex(norm, "/"); slash >= 0 {
			base, dirNorm = norm[slash+1:], norm[:slash]
		}
		absolute := dcListedAbsolute(root, norm)
		if dcAdrFile(base) || dcCanonicalName(base) || specName(base) {
			d.files = append(d.files, absolute)
			d.byName[absolute] = true
			continue
		}
		if dirNorm != "" && (dcAnyRecordDirectory(strings.Split(dirNorm, "/")) || placedUnderRecordDirectory(dirNorm)) ||
			placedFileUnderRecordDirectory(absolute) {
			d.files = append(d.files, absolute)
			continue
		}
		if d.unscreened != "" {
			continue
		}
		st, err := os.Stat(absolute)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				d.failed = append(d.failed, dcUnreadable{file: absolute, reason: dcErrorCode(err)})
			}
			continue
		}
		if !st.Mode().IsRegular() {
			d.failed = append(d.failed, dcUnreadable{file: absolute, reason: "not a regular file, so the content screen could not read it"})
			continue
		}
		admitted, answered, err := dcScreenAdmits(absolute, &budget, raw)
		switch {
		case err != nil:
			if !errors.Is(err, fs.ErrNotExist) {
				d.failed = append(d.failed, dcUnreadable{file: absolute, reason: dcErrorCode(err)})
			}
		case !answered:
			d.unscreened = absolute
		case admitted:
			d.files = append(d.files, absolute)
		}
	}
	return d
}

// dcLinksIn is linksIn: the links met resolving a path hop by hop, math.MaxInt (Infinity) at limit.
func dcLinksIn(file string, limit int) int {
	count := 0
	absolute, _ := filepath.Abs(file)
	root := filepath.VolumeName(absolute) + string(filepath.Separator)
	resolved := root
	split := func(s string) []string {
		out := []string{}
		for _, part := range dcSplitSlashes(s) {
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	pending := split(strings.TrimPrefix(absolute, root))
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		if part == "." {
			continue
		}
		if part == ".." {
			resolved = filepath.Dir(resolved)
			continue
		}
		at := filepath.Join(resolved, part)
		target, link := "", false
		if st, err := os.Lstat(at); err == nil && st.Mode()&os.ModeSymlink != 0 {
			if read, err := os.Readlink(at); err == nil {
				target, link = read, true
			}
		}
		if !link {
			resolved = at
			continue
		}
		count++
		if count >= limit {
			return math.MaxInt
		}
		rest := target
		if filepath.IsAbs(target) {
			resolved = filepath.VolumeName(target) + string(filepath.Separator)
			rest = strings.TrimPrefix(target, resolved)
		}
		pending = append(split(rest), pending...)
	}
	return count
}

type dcAlias struct{ file, sameAs string }

// dcOnceByRealPath is onceByRealPath: each real path read once, by the spelling a name arm prefers, then the one with fewer
// links, then the first listed; every other spelling an alias of it.
func dcOnceByRealPath(paths []string, prefer func(string) bool) (kept []string, aliases []*dcAlias) {
	firstPathTo := map[string]int{}
	aliasesOf := map[string][]*dcAlias{}
	counted := map[string]int{}
	linksOf := func(file string) int {
		if n, ok := counted[file]; ok {
			return n
		}
		counted[file] = dcLinksIn(file, dcLinkLimit)
		return counted[file]
	}
	better := func(file, first string) bool {
		if mine, theirs := prefer(file), prefer(first); mine != theirs {
			return mine
		}
		return linksOf(file) < linksOf(first)
	}
	alias := func(file, sameAs string) {
		entry := &dcAlias{file, sameAs}
		aliases = append(aliases, entry)
		aliasesOf[sameAs] = append(aliasesOf[sameAs], entry)
	}
	for _, file := range paths {
		real, err := dcRealpath(file)
		if err != nil {
			kept = append(kept, file)
			continue
		}
		at, seen := firstPathTo[real]
		if !seen {
			firstPathTo[real] = len(kept)
			kept = append(kept, file)
			continue
		}
		first := kept[at]
		if better(file, first) {
			kept[at] = file
			moved := aliasesOf[first]
			for _, entry := range moved {
				entry.sameAs = file
			}
			delete(aliasesOf, first)
			aliasesOf[file] = moved
			alias(first, file)
			continue
		}
		alias(file, first)
	}
	return kept, aliases
}

// dcAliasReason is aliasReason.
func dcAliasReason(root, sameAs string) string {
	return "another listed path to the same file on disk as " + shownPath(posixListed(relPath(root, sameAs))) +
		" (a link, a junction, or a spelling the file system folds together), so that file is read once"
}

// --- Task attribution (taskDirectoriesFor, taskFilesFor) ----------------------

// dcMarkdownName is `/\.md$/i`.
func dcMarkdownName(name string) bool {
	return len(name) >= 3 && asciiLower(name[len(name)-3:]) == ".md"
}

// dcOwnsNumber is `/^(?:adr[-_]?)?0*(\d{1,4})\b/i`, its letters spelled so no fold outside ASCII applies.
var dcOwnsNumber = regexp.MustCompile(`^(?:[aA][dD][rR][-_]?)?0*([0-9]{1,4})\b`)

// An ADR owns its exact stem and any numbered siblings that have no matching
// record. Build this once per directory, not once for every record in it.
type dcSiblingTasks struct {
	dirs     map[string]bool
	numbered map[int][]string
}

func dcIndexSiblings(directory string) dcSiblingTasks {
	siblings, err := os.ReadDir(directory)
	if err != nil {
		return dcSiblingTasks{}
	}
	index := dcSiblingTasks{dirs: map[string]bool{}, numbered: map[int][]string{}}
	stems := map[string]bool{}
	for _, entry := range siblings {
		if entry.Type().IsRegular() && dcMarkdownName(entry.Name()) {
			stems[entry.Name()[:len(entry.Name())-3]] = true
		}
	}
	for _, entry := range siblings {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		index.dirs[name] = true
		if !stems[name] {
			if m := dcOwnsNumber.FindStringSubmatch(name); m != nil {
				n, _ := strconv.Atoi(m[1])
				index.numbered[n] = append(index.numbered[n], name)
			}
		}
	}
	return index
}

func (r *dcCorpusReader) taskDirectories(file string, number int, hasNumber bool) (shared string, owned []string) {
	directory := filepath.Dir(file)
	index, ok := r.siblings[directory]
	if !ok {
		index = dcIndexSiblings(directory)
		r.siblings[directory] = index
	}
	stem := filepath.Base(file)
	if dcMarkdownName(stem) {
		stem = stem[:len(stem)-3]
	}
	var names []string
	if hasNumber {
		names = index.numbered[number]
	}
	// os.ReadDir orders entries by name. Insert only into a private slice,
	// keeping that order even when two records declare the same number.
	if index.dirs[stem] {
		if at, present := slices.BinarySearch(names, stem); !present {
			names = slices.Insert(slices.Clip(names), at, stem)
		}
	}
	for _, name := range names {
		owned = append(owned, filepath.Join(directory, name, "tasks"))
	}
	return filepath.Join(directory, "tasks"), owned
}

// Keep absolute paths in listing order, including shared directories read by
// proposed and unreadable records. Never include a tasks README.
func (r *dcCorpusReader) taskPaths(directory string) []string {
	if paths, ok := r.tasks[directory]; ok {
		return paths
	}
	var paths []string
	if entries, err := os.ReadDir(directory); err == nil {
		for _, entry := range entries {
			lower := dcJSLower(entry.Name())
			if strings.HasSuffix(lower, ".md") && lower != "readme.md" {
				paths = append(paths, filepath.Join(directory, entry.Name()))
			}
		}
	}
	r.tasks[directory] = paths
	return paths
}

func dcTaskFilesFor(file, text string, reader *dcCorpusReader) []string {
	number, hasNumber := dcAdrNumber(file, text)
	shared, owned := reader.taskDirectories(file, number, hasNumber)
	found := slices.Clip(reader.taskPaths(shared))
	for _, directory := range owned {
		found = append(found, reader.taskPaths(directory)...)
	}
	return found
}

type dcSharedTasks struct {
	readable, unread []string
	byNumber         map[int][]string
	byID             map[string][]string
}

// The shared-directory rule allows ADR7, ADR_007 and ADR 7. Like the original
// numeric matcher it requires only the trailing word boundary. ADR-000 and
// dated IDs use the separate, stricter reference grammar below.
var dcSharedNumber = regexp.MustCompile(`[aA][dD][rR][-_ ]?0*([1-9][0-9]{0,3})\b`)

func (r *dcCorpusReader) sharedTasks(directory string) *dcSharedTasks {
	if tasks := r.shared[directory]; tasks != nil {
		return tasks
	}
	tasks := &dcSharedTasks{byNumber: map[int][]string{}}
	r.shared[directory] = tasks
	for _, file := range r.taskPaths(directory) {
		body, err := r.taskText(file)
		if err != nil {
			tasks.unread = append(tasks.unread, file)
			continue
		}
		tasks.readable = append(tasks.readable, file)
		for _, m := range dcSharedNumber.FindAllStringSubmatch(body, -1) {
			n, _ := strconv.Atoi(m[1])
			claimed := tasks.byNumber[n]
			if len(claimed) == 0 || claimed[len(claimed)-1] != file {
				tasks.byNumber[n] = append(claimed, file)
			}
		}
	}
	return tasks
}

func (s *dcSharedTasks) claims(reader *dcCorpusReader, number int, id string, sole bool) []string {
	var claimed []string
	switch {
	case number != 0:
		claimed = s.byNumber[number]
	case id != "":
		if s.byID == nil {
			s.byID = map[string][]string{}
			for _, file := range s.readable {
				body, _ := reader.text(file)
				for _, ref := range dcReferencesIn(body) {
					s.byID[ref] = append(s.byID[ref], file)
				}
			}
		}
		claimed = s.byID[id]
	}
	if len(claimed) == 0 && sole {
		return s.readable
	}
	return claimed
}

// dcOrdered keeps the first of each string, in order, as `[...new Set(list)]`.
func dcOrdered(list []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// --- The corpus (adrCorpus) ----------------------------------------------------

// dcRecord is one record adrCorpus counted: its standing, what it governs and declares, and its unresolved list, computed on
// first read as Node's getter computes it.
type dcRecord struct {
	file, title, id               string
	number                        int
	hasNumber, hasID              bool
	standing                      dcStanding
	governs, enforcedBy, declares []string
	taskFiles, unreadTasks        []string
	declared, declaredUnresolved  []string
	unresolvedList                []string
	unresolvedRead                bool
}

// Compare many declarations against the same snapshot. Literal paths are
// case-sensitive and include directory descendants. Only glob queries need
// the UTF-16 paths and JS case folding, so construct those on first use.
type dcPathSet struct {
	files  []string
	sorted []string
	units  [][]uint16
	globs  map[string]bool
}

func (set *dcPathSet) matches(declaration string) bool {
	switch len(set.files) {
	case 0:
		return false
	case 1:
		return dcPathMatchesDeclaration(set.files[0], declaration)
	}
	declared := strings.TrimSuffix(dcMatchPath(declaration), "/")
	if declared == "" {
		return false
	}
	if !strings.ContainsAny(declared, "*?") {
		if set.sorted == nil {
			set.sorted = make([]string, len(set.files))
			for i, file := range set.files {
				set.sorted[i] = dcMatchPath(file)
			}
			slices.Sort(set.sorted)
		}
		if _, exact := slices.BinarySearch(set.sorted, declared); exact {
			return true
		}
		prefix := declared + "/"
		i, _ := slices.BinarySearch(set.sorted, prefix)
		return i < len(set.sorted) && strings.HasPrefix(set.sorted[i], prefix)
	}
	if found, ok := set.globs[declared]; ok {
		return found
	}
	if set.units == nil {
		set.globs = map[string]bool{}
		set.units = make([][]uint16, len(set.files))
	}
	tokens := dcGlobTokens(declared)
	for i, file := range set.files {
		if set.units[i] == nil {
			set.units[i] = dcUTF16(dcMatchPath(file))
		}
		if dcGlobMatch(tokens, set.units[i]) {
			set.globs[declared] = true
			return true
		}
	}
	set.globs[declared] = false
	return false
}

func (r *dcRecord) unresolved(tracked *dcPathSet) []string {
	if !r.unresolvedRead {
		r.unresolvedList = append([]string{}, r.declaredUnresolved...)
		if tracked != nil && tracked.files != nil {
			for _, declaration := range r.declared {
				if !tracked.matches(declaration) {
					r.unresolvedList = append(r.unresolvedList, "governs:"+declaration)
				}
			}
		}
		r.unresolvedRead = true
	}
	return r.unresolvedList
}

// dcUnreadable is an entry of adrCorpus's unreadable list: a file not read (reason), a record no reader acts on, or one whose
// standing is unproven, with what it would govern.
type dcUnreadable struct {
	file, status, id, reason, unproven, title string
	hasID, alias                              bool
	governs, taskFiles                        []string
}

func dcUndecidedReason(entry dcUnreadable) string {
	switch {
	case entry.unproven != "":
		return "its archive catalog does not establish its effect"
	case entry.status == "":
		return "no status line this reader can read"
	case dcRecordStatusKind(entry.status) == "pending":
		return "a plan, not yet decided"
	default:
		return "a status this reader does not recognise"
	}
}

type dcCorpus struct {
	records       []*dcRecord
	unreadable    []dcUnreadable
	notRecognised []string
	tracked       *dcPathSet
	raw           *dcRawTexts
	look          string
}

// dcAdrCorpus is adrCorpus with its seams (the listing, the screen budget, the platform): nil tracked is a look that could not
// happen and reads nothing.
func dcAdrCorpus(root string, tracked []string, screenBudget int, platform string) *dcCorpus {
	return dcReadCorpus(root, tracked, screenBudget, dcRecordBudget, platform, nil)
}

func dcQueryCorpus(root string, tracked []string) *dcCorpus {
	return dcReadCorpus(root, tracked, dcScreenBudget, dcQueryBudget, dcPlatform(), nil)
}

func dcReadCorpus(root string, tracked []string, screenBudget, recordBudget int, platform string, raw *dcRawTexts) *dcCorpus {
	return newDcCorpusReader().readCorpus(root, tracked, screenBudget, recordBudget, platform, raw)
}

func (reader *dcCorpusReader) readCorpus(root string, tracked []string, screenBudget, recordBudget int, platform string, raw *dcRawTexts) *dcCorpus {
	c := &dcCorpus{tracked: &dcPathSet{files: tracked}, raw: raw, look: "ok"}
	if tracked == nil {
		c.look = "UNPROVEN"
		return c
	}
	partial := func(entry dcUnreadable) {
		c.unreadable = append(c.unreadable, entry)
		c.look = "PARTIAL"
	}
	reader.raw = raw
	// Index only catalog spellings. Every record walks its ancestors, which otherwise rescan the whole listing.
	readmes := map[string][]string{}
	for _, rel := range tracked {
		norm := listedPath(rel, platform)
		name := path.Base(norm)
		if dcJSLower(name) != "readme.md" {
			continue
		}
		dir := filepath.Dir(dcListedAbsolute(root, norm))
		if !slices.Contains(readmes[dir], name) {
			readmes[dir] = append(readmes[dir], name)
		}
	}
	discovered := dcRecordFilesFromListing(root, tracked, screenBudget, platform, raw)
	for _, entry := range discovered.failed {
		partial(entry)
	}
	if discovered.unscreened != "" {
		partial(dcUnreadable{file: discovered.unscreened, reason: fmt.Sprintf(
			"content screen budget: %d bytes were streamed; this file and every later one only the screen could admit were not examined", screenBudget)})
	}
	files, aliases := dcOnceByRealPath(discovered.files, dcNameArmSpelling)
	for _, entry := range aliases {
		partial(dcUnreadable{file: entry.file, alias: true, reason: dcAliasReason(root, entry.sameAs)})
	}
	recordsPerDirectory := map[string]int{}
	for _, file := range files {
		recordsPerDirectory[filepath.Dir(file)]++
	}
	archiveEffects := map[string]*dcCatalog{}
	charged := 0
	for _, file := range files {
		if charged >= recordBudget {
			partial(dcUnreadable{file: file, reason: fmt.Sprintf(
				"record budget: %d records were read; this file and every later one in the listing were not examined", recordBudget)})
			break
		}
		text, err := raw.read(file)
		text = dcNormaliseCR(text)
		if err != nil {
			charged++
			reason := dcErrorCode(err)
			if errors.Is(err, errDcTooBig) {
				reason = "over 512 KiB"
			}
			partial(dcUnreadable{file: file, taskFiles: dcTaskFilesFor(file, "", reader), reason: reason})
			continue
		}
		if strings.Contains(text, "\x00") {
			charged++
			partial(dcUnreadable{file: file, taskFiles: dcTaskFilesFor(file, "", reader), reason: "it holds a NUL byte, so it is not text this reader can read"})
			continue
		}
		// The running platform, not adrCorpus's parameter: decision-corpus.mjs:1577 calls recognisedAsRecord(root, file, text)
		// and its platform defaults to process.platform; mirrored exactly (ADR-137 T4).
		if !dcRecognisedAsRecord(root, file, text, dcPlatform()).recognised {
			if discovered.byName[file] {
				c.notRecognised = append(c.notRecognised, file)
			}
			continue
		}
		charged++
		standing := dcRecordStanding(file, text, reader.dcReader, archiveEffects, readmes, root)
		if standing.unproven != "" {
			c.look = "PARTIAL"
		}
		title, hasTitle := dcTitleLine(text)
		id, hasID := dcRecordID(filepath.Base(file), title, hasTitle)
		paths, unresolved := dcDeclaredGoverns(text)
		if standing.kind == "" {
			entry := dcUnreadable{file: file, status: standing.status, id: id, hasID: hasID, taskFiles: dcTaskFilesFor(file, text, reader)}
			// A frozen record whose effect could not be established still says what it would govern: its Governs header and
			// every task file in its directories.
			if standing.unproven != "" {
				governs := append([]string{}, paths...)
				for _, task := range entry.taskFiles {
					if taskText, err := reader.taskText(task); err == nil {
						governs = append(governs, dcAffectedFiles(taskText)...)
					}
				}
				entry.unproven, entry.governs, entry.title = standing.unproven, dcOrdered(governs), dcRecordTitle(file, text)
			}
			c.unreadable = append(c.unreadable, entry)
			continue
		}
		governs := append([]string{}, paths...)
		number, hasNumber := dcAdrNumber(file, text)
		sharedDir, privateDirs := reader.taskDirectories(file, number, hasNumber)
		shared := reader.sharedTasks(sharedDir)
		unreadTasks := slices.Clip(shared.unread)
		var owned []string
		for _, directory := range privateDirs {
			owned = append(owned, reader.taskPaths(directory)...)
		}
		claimed := shared.claims(reader, number, id, recordsPerDirectory[filepath.Dir(file)] == 1)
		owned = append(owned, claimed...)
		for _, task := range owned {
			body, err := reader.taskText(task)
			if err != nil {
				// Only the directory can establish ownership for an unreadable task.
				unreadTasks = append(unreadTasks, task)
				continue
			}
			governs = append(governs, dcAffectedFiles(body)...)
		}
		c.records = append(c.records, &dcRecord{
			file: file, title: dcRecordTitle(file, text), id: id, hasID: hasID, number: number, hasNumber: hasNumber,
			standing: standing, governs: dcOrdered(governs), enforcedBy: dcDeclaredEnforcement(text), declares: dcOrdered(paths),
			declared: paths, declaredUnresolved: unresolved, taskFiles: dcOrdered(owned), unreadTasks: unreadTasks,
		})
	}
	return c
}

// --- decisionsGoverning and decisionContext ----------------------------------

// dcRelativeWithinRoot is relativeWithinRoot: the candidate relative to the root as spelled, then as both really are (folded
// where the filesystem folds case), then by prefix.
func dcRelativeWithinRoot(root, candidate string) string {
	posix := func(v string) string { return strings.ReplaceAll(v, `\`, "/") }
	inside := func(v string) bool {
		return v == "" || !strings.HasPrefix(v, "..") && !filepath.IsAbs(v) && !driveRelative.MatchString(posix(v))
	}
	fold := func(v string) string {
		if foldsCase() {
			return strings.ToLower(v)
		}
		return v
	}
	real := func(target string) string {
		if exists(target) {
			return fold(canonical(target))
		}
		if anchor := nearestExistingDirectory(target); anchor != "" {
			return fold(filepath.Join(canonical(anchor), relPath(anchor, target)))
		}
		return fold(target)
	}
	attempts := []string{relPath(root, candidate), relPath(real(root), real(candidate))}
	for _, attempt := range attempts {
		if inside(attempt) {
			return attempt
		}
	}
	rp := strings.TrimSuffix(posix(real(root)), "/")
	cp := posix(real(candidate))
	if rp != "" && strings.HasPrefix(cp, rp+"/") {
		return cp[len(rp)+1:]
	}
	if cp == rp {
		return ""
	}
	return attempts[len(attempts)-1]
}

// governing is decisionsGoverning for one path: the governing and graveyard records whose paths match it, and the unproven
// records that declare it.
func (c *dcCorpus) governing(file, root string) (governing, graveyard []*dcRecord, unproven []dcUnreadable) {
	return c.governingPaths([]string{file}, root)
}

// Filter in corpus order so a decision matching multiple targets appears once.
func (c *dcCorpus) governingPaths(files []string, root string) (governing, graveyard []*dcRecord, unproven []dcUnreadable) {
	var candidates []string
	for _, candidate := range files {
		if filepath.IsAbs(candidate) {
			candidate = dcRelativeWithinRoot(root, candidate)
		}
		candidate = posixListed(candidate)
		if candidate != "" && !strings.HasPrefix(candidate, "..") && !filepath.IsAbs(candidate) && !driveRelative.MatchString(candidate) {
			candidates = append(candidates, candidate)
		}
	}
	targets := dcPathSet{files: candidates}
	hits := func(governs []string) bool {
		return slices.ContainsFunc(governs, targets.matches)
	}
	for _, record := range c.records {
		switch {
		case record.standing.kind == "governing" && hits(record.governs):
			governing = append(governing, record)
		case record.standing.kind == "graveyard" && hits(record.governs):
			graveyard = append(graveyard, record)
		}
	}
	for _, entry := range c.unreadable {
		if entry.unproven != "" && entry.governs != nil && hits(entry.governs) {
			unproven = append(unproven, entry)
		}
	}
	return governing, graveyard, unproven
}

// dcGroup is one group of decisionContext's text: its heading, the first five names, and how many more.
func dcGroup(lines []string, heading string, names []string) []string {
	if len(names) == 0 {
		return lines
	}
	lines = append(lines, heading)
	for i, name := range names {
		if i == dcShown {
			break
		}
		lines = append(lines, "  "+name)
	}
	if len(names) > dcShown {
		lines = append(lines, fmt.Sprintf("  (+%d more)", len(names)-dcShown))
	}
	return lines
}

// context is decisionContext's text for one file, or "" when the corpus has nothing to say about it.
func (c *dcCorpus) context(file, root string) string {
	governing, graveyard, unproven := c.governing(file, root)
	if len(governing) == 0 && len(graveyard) == 0 && len(unproven) == 0 {
		return ""
	}
	name := func(file, title string) string {
		shown := relPath(root, file)
		if shown == "" {
			shown = file
		}
		return shown + " — " + title
	}
	names := []string{}
	for _, record := range governing {
		caught := ""
		if len(record.enforcedBy) > 0 {
			caught = "  [caught by: " + strings.Join(record.enforcedBy, ", ") + "]"
		}
		names = append(names, name(record.file, record.title)+caught)
	}
	lines := dcGroup(nil, "Decisions that govern what you are about to change:", names)
	names = []string{}
	for _, record := range graveyard {
		names = append(names, name(record.file, record.title)+" ["+record.standing.status+"]")
	}
	lines = dcGroup(lines, "Already decided against here — do not re-propose without saying why it is different now:", names)
	names = []string{}
	for _, entry := range unproven {
		names = append(names, name(entry.file, entry.title)+" ["+entry.unproven+"]")
	}
	lines = dcGroup(lines, "UNPROVEN — these records declare what you are about to change, and whether they still govern could not be established:", names)
	unresolved := []string{}
	for _, record := range append(append([]*dcRecord{}, governing...), graveyard...) {
		unresolved = append(unresolved, record.unresolved(c.tracked)...)
	}
	if unresolved = dcOrdered(unresolved); len(unresolved) > 0 {
		if len(unresolved) > 4 {
			unresolved = unresolved[:4]
		}
		lines = append(lines, "Recorded but not resolved by this tool: "+strings.Join(unresolved, ", ")+". "+
			"Only `type: path` matchers are matched against files; read those records yourself.")
	}
	return strings.Join(lines, "\n")
}

// dcDecisionContext returns a reader for one hook event. The first path builds the corpus inside
// the reader's time budget, and subsequent paths resolve against the same snapshot.
func dcDecisionContext(root string, tracked []string) func(string) string {
	var corpus *dcCorpus
	return func(file string) string {
		if corpus == nil {
			corpus = dcAdrCorpus(root, tracked, dcScreenBudget, dcPlatform())
		}
		return corpus.context(file, root)
	}
}
