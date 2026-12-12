package report

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"adrlint/corpus"
)

// NoteName is the file git is asked for (ADVICE_SURVIVAL_NAME).
const NoteName = "qh-advice-survival.json"

type IdentityIn struct{ Key, Message string }
type IdentityOut struct{ ID string }

// AdviceIdentity is the first 16 hex characters of sha256(key + "\n" + message): the whole message,
// counts included, so a changed count is a new finding.
func AdviceIdentity(in IdentityIn) IdentityOut {
	return IdentityOut{ID: hashKey(in.Key + "\n" + in.Message)}
}

func hashKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:16]
}

type SurvivalPathIn struct {
	Env   corpus.Env
	Start string // the record's directory
}
type SurvivalPathOut struct {
	Path string
	OK   bool // false: git could not say where its metadata directory is
}

// SurvivalPath asks git for the note's place (`rev-parse --git-path`, which handles worktrees and
// submodules); under QUALITY_HARNESS_STATE_DIR it is that directory plus a key of the git dir's parent.
func SurvivalPath(in SurvivalPathIn) SurvivalPathOut {
	out, err := in.Env.Git(corpus.GitIn{Dir: in.Start, Args: []string{"rev-parse", "--git-path", NoteName}})
	if err != nil || out.Code != 0 || strings.TrimSpace(out.Stdout) == "" {
		return SurvivalPathOut{}
	}
	rel := strings.TrimSpace(out.Stdout)
	own := rel
	if !filepath.IsAbs(rel) {
		own = filepath.Join(in.Start, rel)
	}
	state := in.Env.Getenv(corpus.GetenvIn{Name: "QUALITY_HARNESS_STATE_DIR"})
	if !state.Set || state.Value == "" {
		return SurvivalPathOut{Path: own, OK: true}
	}
	parent, err := in.Env.Resolve(corpus.ResolveIn{Path: filepath.Dir(own)})
	if err != nil {
		return SurvivalPathOut{}
	}
	base, err := in.Env.Resolve(corpus.ResolveIn{Path: state.Value})
	if err != nil {
		return SurvivalPathOut{}
	}
	keyed := filepath.Join(base.Path, hashKey(parent.Path))
	if err := in.Env.MkdirAll(corpus.MkdirAllIn{Path: keyed}); err != nil {
		return SurvivalPathOut{}
	}
	return SurvivalPathOut{Path: filepath.Join(keyed, NoteName), OK: true}
}

// Pair is a finding and the number of runs it has survived unchanged.
type Pair struct {
	Message string
	Runs    int64
}

type RecordSurvivalIn struct {
	Env corpus.Env
	// Path is the note; empty means git has no metadata directory here.
	Path     string
	Key      string // the record's path in the repository, posix separators
	Messages []string
}
type RecordSurvivalOut struct {
	Pairs []Pair // in the order of Messages
	OK    bool   // false is UNKNOWN: no path, an unreadable or other-version note, or a failed write
}

// RecordSurvival folds this run's advice into the note and writes it back atomically. A finding not
// seen this run is dropped; a record with no findings is removed. A missing note is a first run.
func RecordSurvival(in RecordSurvivalIn) RecordSurvivalOut {
	return RecordSurvivalBatch(RecordSurvivalBatchIn{Env: in.Env, Path: in.Path, Updates: []SurvivalUpdate{{Key: in.Key, Messages: in.Messages}}})
}

type SurvivalUpdate struct {
	Key      string
	Messages []string
}

type RecordSurvivalBatchIn struct {
	Env     corpus.Env
	Path    string
	Updates []SurvivalUpdate
}

// RecordSurvivalBatch applies updates in list order, including repeated records.
// Only the last update's pairs are returned. The whole note is encoded and
// replaced once, so a large batch costs one pass through the other records.
func RecordSurvivalBatch(in RecordSurvivalBatchIn) RecordSurvivalOut {
	if in.Path == "" || len(in.Updates) == 0 {
		return RecordSurvivalOut{}
	}
	data, ok := readNote(in)
	if !ok {
		return RecordSurvivalOut{}
	}
	records, _ := data["records"].(map[string]any)
	if records == nil {
		records = map[string]any{}
	}
	var pairs []Pair
	for _, update := range in.Updates {
		previous, _ := records[update.Key].(map[string]any)
		seen := map[string]any{}
		pairs = pairs[:0]
		for _, message := range update.Messages {
			ident := AdviceIdentity(IdentityIn{Key: update.Key, Message: message}).ID
			runs := int64(1)
			if before, isMap := previous[ident].(map[string]any); isMap {
				n, err := strconv.ParseInt(string(before["runs"].(json.Number)), 10, 64)
				if err != nil {
					return RecordSurvivalOut{}
				}
				runs = n + 1
			}
			seen[ident] = map[string]any{"runs": json.Number(strconv.FormatInt(runs, 10)), "message": message}
			pairs = append(pairs, Pair{Message: message, Runs: runs})
		}
		if len(seen) > 0 {
			records[update.Key] = seen
		} else {
			delete(records, update.Key)
		}
	}
	var buf bytes.Buffer
	encode(&buf, map[string]any{"records": records})
	if err := in.Env.AtomicWrite(corpus.AtomicWriteIn{Path: in.Path, Data: buf.Bytes()}); err != nil {
		return RecordSurvivalOut{}
	}
	return RecordSurvivalOut{Pairs: pairs, OK: true}
}

// readNote returns the note as a JSON object ({} when there is none) or false when it cannot be used.
func readNote(in RecordSurvivalBatchIn) (map[string]any, bool) {
	raw, err := in.Env.ReadFile(corpus.ReadFileIn{Path: in.Path})
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, true
	}
	if err != nil || !utf8.Valid(raw.Data) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw.Data))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF { // trailing data
		return nil, false
	}
	data, isMap := value.(map[string]any)
	if !isMap || !validNote(data) {
		return nil, false
	}
	return data, true
}

// validNote is _valid_survival_note: only a "records" key, objects all the way down, every entry with an
// integer runs >= 1 (not a float, not a bool) and a string message.
func validNote(data map[string]any) bool {
	for key := range data {
		if key != "records" {
			return false
		}
	}
	records, present := data["records"]
	if !present {
		return true
	}
	byRecord, ok := records.(map[string]any)
	if !ok {
		return false
	}
	for _, entries := range byRecord {
		byIdent, ok := entries.(map[string]any)
		if !ok {
			return false
		}
		for _, entry := range byIdent {
			e, ok := entry.(map[string]any)
			if !ok {
				return false
			}
			runs, ok := e["runs"].(json.Number)
			if !ok || strings.ContainsAny(string(runs), ".eE") {
				return false
			}
			if n, err := strconv.ParseInt(string(runs), 10, 64); err != nil || n < 1 {
				return false
			}
			if _, ok := e["message"].(string); !ok {
				return false
			}
		}
	}
	return true
}

// encode writes v as Python's json.dumps(v, sort_keys=True) does: ", " and ": " separators, keys in code
// point order, non-ASCII as \uXXXX (surrogate pairs above U+FFFF).
func encode(buf *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		buf.WriteString(strconv.FormatBool(x))
	case json.Number:
		buf.WriteString(string(x))
	case string:
		encodeString(buf, x)
	case []any:
		buf.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				buf.WriteString(", ")
			}
			encode(buf, item)
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteString(", ")
			}
			encodeString(buf, k)
			buf.WriteString(": ")
			encode(buf, x[k])
		}
		buf.WriteByte('}')
	}
}

func encodeString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			buf.WriteString(`\"`)
		case r == '\\':
			buf.WriteString(`\\`)
		case r == '\n':
			buf.WriteString(`\n`)
		case r == '\r':
			buf.WriteString(`\r`)
		case r == '\t':
			buf.WriteString(`\t`)
		case r == '\b':
			buf.WriteString(`\b`)
		case r == '\f':
			buf.WriteString(`\f`)
		case r >= 0x20 && r <= 0x7e:
			buf.WriteRune(r)
		case r > 0xffff:
			r -= 0x10000
			fmt.Fprintf(buf, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			fmt.Fprintf(buf, `\u%04x`, r)
		}
	}
	buf.WriteByte('"')
}

type SurvivalLinesIn struct {
	Pairs []Pair
	OK    bool
	// NoteSet says git named a note; NoteName is its file name, shown when the note could not be used.
	NoteSet  bool
	NoteName string
}
type SurvivalLinesOut struct{ Lines []string }

// SurvivalLines is what --advice-survival prints: the findings by runs survived, most first (stable),
// or UNKNOWN with its cause. UNKNOWN is never "every finding is new" (ADR-005).
func SurvivalLines(in SurvivalLinesIn) SurvivalLinesOut {
	if !in.OK {
		where := "no git metadata directory here"
		if in.NoteSet {
			where = "the note at " + oneLine(in.NoteName) + " could not be read as this version's, or not stored"
		}
		return SurvivalLinesOut{Lines: []string{"  survival: UNKNOWN — " + where + `. Nothing has been shown to be seen before or not, which is NOT "every finding is new" (ADR-005).`}}
	}
	pairs := append([]Pair(nil), in.Pairs...)
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].Runs > pairs[j].Runs })
	lines := make([]string, 0, len(pairs))
	for _, p := range pairs {
		lines = append(lines, fmt.Sprintf("  survival: %d run(s) unchanged · %s", p.Runs, oneLine(p.Message)))
	}
	return SurvivalLinesOut{Lines: lines}
}
