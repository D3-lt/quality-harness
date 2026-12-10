package adr

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"adrlint/adrdoc"
	tio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/inputs"
	"adrlint/ixfile"
)

// The facts the markdown cannot hold (docs/port/adr-state.md), in two N-Quads files that only this tool writes:
//
//	<dir>/state.nq (tracked, so one copy per branch): <state> (done_by, done_at, stolen; an agent's stopped_at and
//	  next) and <knowledge> (a lesson tied to a node). Sorted unique lines: a union merge of two branches is the set
//	  union, and a reader takes the lines in any order.
//	$(git common dir)/quality-harness/claims.nq (untracked, one copy for every worktree of the clone): <claim>, who
//	  holds which task now. A claim made in one worktree is seen by the next caller in any other at once.
//
// One lock file beside claims.nq serialises every writer of both files; a reader takes no lock and maps the file as
// the last rename left it, so it always sees one whole version. adr.index never holds these lines: deleting it loses
// nothing here.

const (
	gState = "<state>"
	gKnow  = "<knowledge>"
	gClaim = "<claim>"
)

var agentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// agentPreds are the single-valued facts `adr state set` writes about an agent.
var agentPreds = map[string]bool{"stopped_at": true, "next": true}

func (a *app) statePath() string  { return filepath.Join(a.dir, "state.nq") }
func (a *app) claimsPath() string { return filepath.Join(a.qh, "claims.nq") }

// quads is one file's statements: sorted, unique, each a whole line without its newline.
type quads []string

type quad struct{ s, p, o, g string }

func parseLine(l string) quad {
	s, p, o, g, _ := ixfile.ParseQuad(l)
	return quad{s, p, o, g}
}

// readQuads maps a file and checks every line; a missing file is an empty one. It takes no lock.
func readQuads(path string) (quads, error) {
	data, release, err := ixfile.MapFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	text := string(data)
	release()
	var out quads
	for i, l := range strings.Split(text, "\n") {
		if l == "" {
			continue
		}
		if _, _, _, g, err := ixfile.ParseQuad(l); err != nil || g == "" {
			return nil, fmt.Errorf("%s line %d is not an N-Quads statement with a graph: %q", path, i+1, l)
		}
		out = append(out, l)
	}
	return out, nil
}

func (q quads) canonical() quads {
	sort.Strings(q)
	out := q[:0]
	for i, l := range q {
		if i == 0 || l != q[i-1] {
			out = append(out, l)
		}
	}
	return out
}

func (q quads) text() string {
	if len(q) == 0 {
		return ""
	}
	return strings.Join(q, "\n") + "\n"
}

// one is the object of the first statement with this subject, predicate and graph.
func (q quads) one(s, p, g string) (string, bool) {
	for _, l := range q {
		if x := parseLine(l); x.s == s && x.p == p && x.g == g {
			return x.o, true
		}
	}
	return "", false
}

// without drops every statement with this subject, predicate (any when "") and graph.
func (q quads) without(s, p, g string) quads {
	var out quads
	for _, l := range q {
		if x := parseLine(l); !(x.s == s && (p == "" || x.p == p) && x.g == g) {
			out = append(out, l)
		}
	}
	return out
}

func line(s, p, lit, g string) string { return fmt.Sprintf("%s %s %s %s .", s, p, ixfile.Lit(lit), g) }

// stateTx is the two files as they are once the lock is held, and whether a command changed them.
type stateTx struct {
	tracked, claims     quads
	trackedSet, claimed bool
	now                 string
}

func (t *stateTx) setTracked(q quads) { t.tracked, t.trackedSet = q, true }
func (t *stateTx) setClaims(q quads)  { t.claims, t.claimed = q, true }

// stateLocked runs f under the state lock over both files as read then, and writes what f changed (temp file, rename).
func (a *app) stateLocked(f func(*stateTx) (string, error)) (string, error) {
	if err := a.env.MkdirAll(corpus.MkdirAllIn{Path: a.qh}); err != nil {
		return "", err
	}
	unlock, err := ixfile.Lock(filepath.Join(a.qh, "state.lock"))
	if err != nil {
		return "", fmt.Errorf("the state lock: %w", err)
	}
	held := a.env.Now(corpus.NowIn{}).Time
	defer func() {
		unlock()
		a.noteHeld(a.env.Now(corpus.NowIn{}).Time.Sub(held))
	}()
	tx := &stateTx{now: a.env.Now(corpus.NowIn{}).Time.UTC().Format(time.RFC3339)}
	if tx.tracked, err = readQuads(a.statePath()); err != nil {
		return "", refuse("%v: mend it by hand (a merge conflict marker?), then run this again", err)
	}
	if tx.claims, err = readQuads(a.claimsPath()); err != nil {
		return "", refuse("%v: mend it by hand, then run this again", err)
	}
	out, err := f(tx)
	// Finding no successor is a completed search. A verified handback still commits.
	var none errNothingReady
	if err != nil && !errors.As(err, &none) {
		return "", err
	}
	if a.opts.dry {
		return out + "dry run: nothing written\n", err
	}
	for _, w := range []struct {
		set  bool
		path string
		q    quads
	}{{tx.trackedSet, a.statePath(), tx.tracked}, {tx.claimed, a.claimsPath(), tx.claims}} {
		if !w.set {
			continue
		}
		if err := a.env.MkdirAll(corpus.MkdirAllIn{Path: filepath.Dir(w.path)}); err != nil {
			return "", err
		}
		if err := a.env.AtomicWrite(corpus.AtomicWriteIn{Path: w.path, Data: []byte(w.q.canonical().text())}); err != nil {
			return "", err
		}
	}
	return out, err
}

// noteHeld reports how long the state lock was held: to a test's hook, and to the file QH_ADR_STATE_TIMES names (one
// line per hold, appended; never the command's own streams, save one line on standard error when that file cannot
// be written).
func (a *app) noteHeld(d time.Duration) {
	if a.lockHeld != nil {
		a.lockHeld(d)
	}
	if p := a.env.Getenv(corpus.GetenvIn{Name: "QH_ADR_STATE_TIMES"}); p.Set && p.Value != "" {
		f, err := os.OpenFile(p.Value, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err == nil {
			_, err = fmt.Fprintf(f, "held %dus\n", d.Microseconds())
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			_ = a.env.Write(corpus.WriteIn{Stream: corpus.Stderr, Text: fmt.Sprintf("adr: QH_ADR_STATE_TIMES: could not write the lock hold time: %v\n", err)})
		}
	}
}

// ---- claim, release ----

type claimIn struct {
	Node  node
	Agent string
	Steal string // the reason, when taking another agent's claim
}

type holder struct{ agent, at, in string }

func (h holder) String() string { return fmt.Sprintf("%s since %s (worktree %s)", h.agent, h.at, h.in) }

func holderOf(claims quads, subject string) (holder, bool) {
	ag, ok := claims.one(subject, "<qh:claimed_by>", gClaim)
	if !ok {
		return holder{}, false
	}
	at, _ := claims.one(subject, "<qh:claimed_at>", gClaim)
	in, _ := claims.one(subject, "<qh:claimed_in>", gClaim)
	return holder{ag, at, in}, true
}

// claim is the compare-and-set: it writes the claim only when nobody else holds the task, or with a steal reason.
func (a *app) claim(tx *stateTx, in claimIn) (string, error) {
	s := in.Node.subject()
	h, held := holderOf(tx.claims, s)
	switch {
	case held && h.agent == in.Agent:
		return fmt.Sprintf("%s: already held by %s\n", in.Node.name(), in.Agent), nil
	case held && in.Steal == "":
		return "", refuse("%s is held by %s: take it only with --steal \"<reason>\"", in.Node.name(), h)
	case held:
		tx.setTracked(append(tx.tracked, line(s, "<qh:stolen>", fmt.Sprintf("%s from %s at %s: %s", in.Agent, h.agent, tx.now, in.Steal), gState)))
	}
	c := tx.claims.without(s, "", gClaim)
	c = append(c, line(s, "<qh:claimed_by>", in.Agent, gClaim), line(s, "<qh:claimed_at>", tx.now, gClaim), line(s, "<qh:claimed_in>", a.top, gClaim))
	tx.setClaims(c)
	return fmt.Sprintf("claimed %s for %s\n", in.Node.name(), in.Agent), nil
}

func (a *app) release(tx *stateTx, n node, agent string) (string, error) {
	h, held := holderOf(tx.claims, n.subject())
	if !held {
		return "", refuse("%s is not claimed", n.name())
	}
	if h.agent != agent {
		return "", refuse("%s is held by %s, not %s", n.name(), h, agent)
	}
	tx.setClaims(tx.claims.without(n.subject(), "", gClaim))
	return fmt.Sprintf("released %s\n", n.name()), nil
}

// claimOfAgent is the first task an agent holds, by subject order.
func claimOfAgent(claims quads, agent string) (string, bool) {
	for _, l := range claims {
		if x := parseLine(l); x.p == "<qh:claimed_by>" && x.g == gClaim && x.o == agent {
			return x.s, true
		}
	}
	return "", false
}

// ---- next ----

type nextIn struct {
	Agent string
	Done  string // ADR-N/Tn the agent hands back, "" for none
}

// errNothingReady is a next that ran and found no task to hand out: exit 3, as adr-next says it.
type errNothingReady struct{ msg string }

func (e errNothingReady) Error() string { return e.msg }

// errStale is a readiness answer one of whose inputs answers otherwise once the lock is held: nothing was written,
// and cmdNext reads readiness again.
type errStale struct{ what string }

func (e errStale) Error() string { return "readiness changed: " + e.what }

// nextTries is how many readiness answers cmdNext reads before it says the corpus would not hold still.
const nextTries = 5

// cmdNext is the one call an agent makes between tasks. Readiness is adr-next's (package next, in this process), read
// BEFORE the lock, with every question it asked of the outside recorded (package inputs). Under the lock each of those
// questions is asked again (a read whose file keeps its stat signature answers as it did); one that answers otherwise
// means the answer may be stale, so nothing is written, the lock is let go and readiness is read again, at most
// nextTries times, the records read again with it (a task added meanwhile resolves). When all hold, the done check,
// the release, the done record and the pick run under the lock as
// before: of N callers at once no two take one task, and none picks from an answer the tree has moved past.
// A claim the agent already held when claims.nq was read is asked again under the lock too: one stolen meanwhile is
// not handed out again; the agent is told it lost it and next picks as if it held nothing.
func (a *app) cmdNext(in nextIn) (string, error) {
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	var done *node
	var observedClaim string
	lost := ""
	if in.Done != "" {
		n, err := resolve(recs, in.Done, 1)
		if err != nil {
			return "", err
		}
		done = &n
	} else if claims, err := readQuads(a.claimsPath()); err == nil {
		observedClaim, _ = claimOfAgent(claims, in.Agent)
		if observedClaim != "" && a.beforeLock != nil {
			a.beforeLock(0)
		}
	}
	last := ""
	for try := 1; try <= nextTries; try++ {
		if try > 1 {
			if recs, err = a.scan(); err != nil {
				return lost, err
			}
		}
		cands, asked, err := a.readiness(done)
		var rs errStale
		if errors.As(err, &rs) { // one question answered two ways while the answer was read: read it again
			last = rs.what
			continue
		}
		if err != nil {
			return lost, err
		}
		if a.beforeLock != nil {
			a.beforeLock(try)
		}
		out, err := a.stateLocked(func(tx *stateTx) (string, error) {
			if ch := inputs.Changed(inputs.ChangedIn{Env: a.env, Inputs: asked}); ch.Changed {
				return "", errStale{ch.ID.Kind + " " + ch.ID.Key}
			}
			if observedClaim != "" {
				if h, held := holderOf(tx.claims, observedClaim); !held || h.agent != in.Agent {
					lost = (errLost{subject: observedClaim, holder: h, held: held}).Error() + "\n"
				}
			}
			return a.pick(tx, recs, in, done, cands)
		})
		var stale errStale
		if !errors.As(err, &stale) {
			return lost + out, err
		}
		last = stale.what
	}
	return lost, refuse("nothing handed out: what readiness read changed before the lock was held, %d times in a row (last: %s); run it again once the tree is still", nextTries, last)
}

// errLost is a claim the agent held when next read claims.nq that, once the lock is held, it holds no more: another
// agent stole it, or it was released. Nothing is written; next goes on to pick.
type errLost struct {
	subject string
	holder  holder
	held    bool
}

func (e errLost) Error() string {
	name := strings.TrimSuffix(strings.TrimPrefix(e.subject, "<a:"), ">")
	if e.held {
		return fmt.Sprintf("lost %s: held by %s", name, e.holder)
	}
	return fmt.Sprintf("lost %s: no longer claimed", name)
}

// Read the complete candidate set before taking the state lock. Only under that lock
// do we know whether the ready tasks in the finished record are already claimed.
func (a *app) readiness(done *node) ([]readyRecord, []inputs.Recorded, error) {
	r, err := a.ready(readyIn{Dir: a.dir})
	if err != nil {
		return nil, nil, err
	}
	if done != nil {
		sort.SliceStable(r.Records, func(i, j int) bool {
			return r.Records[i].ID == done.rec.id && r.Records[j].ID != done.rec.id
		})
	}
	return r.Records, r.Inputs, nil
}

// pick is the part of next that runs under the lock once readiness holds: the done check and record, then the first
// ready task nobody holds and doneEvidence does not already call done.
func (a *app) pick(tx *stateTx, recs []record, in nextIn, done *node, cands []readyRecord) (string, error) {
	var out strings.Builder
	replayed := false
	if done != nil {
		text, err := a.read(done.task.path)
		if err != nil {
			return "", err
		}
		d, err := adrdoc.Parse(adrdoc.ParseIn{Text: text})
		if err != nil {
			return "", refuse("%s: %v", a.relOf(done.task.path), err)
		}
		if why := doneEvidence(text, d.Doc); why != "" {
			return "", refuse("not done: %s: %s; nothing handed out, the claim kept", done.name(), why)
		}
		s := done.subject()
		author, recorded := tx.tracked.one(s, "<qh:done_by>", gState)
		if recorded && author != in.Agent {
			return "", refuse("%s was completed by %s", done.name(), author)
		}
		if h, held := holderOf(tx.claims, s); held {
			if h.agent != in.Agent {
				return "", refuse("%s is held by %s, not %s; nothing handed out", done.name(), h, in.Agent)
			}
			tx.setClaims(tx.claims.without(s, "", gClaim))
		} else if recorded {
			replayed = true
		} else {
			return "", refuse("%s has no claim for %s", done.name(), in.Agent)
		}
		if !recorded {
			tx.setTracked(append(tx.tracked, line(s, "<qh:done_by>", in.Agent, gState), line(s, "<qh:done_at>", tx.now, gState)))
		}
		fmt.Fprintf(&out, "done %s by %s\n", done.name(), in.Agent)
	}
	ready := readyTasks(cands)
	if held, ok := claimOfAgent(tx.claims, in.Agent); ok {
		for _, candidate := range ready {
			if held == "<a:"+candidate.node+">" {
				next, err := a.handOut(tx, recs, in.Agent, held, "you already hold it")
				return out.String() + next, err
			}
		}
		return "", refuse("your held task %s is no longer ready; hand it back with --done if verified or release the claim", held)
	}
	if replayed {
		return out.String() + "handback already recorded; no current claim\n", errNothingReady{"no current claim"}
	}
	var claimedBy []string
	for _, c := range ready {
		n, err := resolve(recs, c.node, 1)
		if err != nil || (done != nil && n.subject() == done.subject()) {
			continue
		}
		if h, held := holderOf(tx.claims, n.subject()); held {
			claimedBy = append(claimedBy, n.name()+" by "+h.agent)
			continue
		}
		if text, err := a.read(n.task.path); err == nil {
			if d, err := adrdoc.Parse(adrdoc.ParseIn{Text: text}); err == nil && doneEvidence(text, d.Doc) == "" {
				continue // done by the rule `adr status set done` uses, though adr-next still lists it
			}
		}
		if _, err := a.claim(tx, claimIn{Node: n, Agent: in.Agent}); err != nil {
			return "", err
		}
		s, err := a.handOut(tx, recs, in.Agent, n.subject(), "")
		return out.String() + s, err
	}
	out.WriteString(nothingReady(in.Agent, cands, claimedBy))
	return out.String(), errNothingReady{"nothing ready"}
}

// handOut says what the agent needs to start a task: where it is, what it waits on, its Acceptance, what proves it.
func (a *app) handOut(tx *stateTx, recs []record, agent, subject, note string) (string, error) {
	n, err := resolve(recs, strings.TrimSuffix(strings.TrimPrefix(subject, "<a:"), ">"), 1)
	if err != nil {
		return "", err
	}
	text, err := a.read(n.task.path)
	if err != nil {
		return "", err
	}
	d, err := adrdoc.Parse(adrdoc.ParseIn{Text: text})
	if err != nil {
		return "", refuse("%s: %v", a.relOf(n.task.path), err)
	}
	rel := a.relOf(n.task.path)
	var b strings.Builder
	fmt.Fprintf(&b, "claimed %s for %s", n.name(), agent)
	if note != "" {
		b.WriteString(" (" + note + ")")
	}
	fmt.Fprintf(&b, "\npath: %s\n", rel)
	deps := "none"
	if h := adrdoc.Header(adrdoc.HeaderIn{Doc: d.Doc, Name: "Depends-on"}); h.Found {
		deps = h.Value
	}
	fmt.Fprintf(&b, "depends-on: %s\n", deps)
	proof := fmt.Sprintf("`adr-verify %s` records an exit-0 entry of this fence", rel)
	if at := adrdoc.Find(adrdoc.SectionIn{Doc: d.Doc, Heading: "Acceptance"}).Index; at >= 0 {
		if f := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Lines: d.Doc.Sections[at].Body}); f.Found {
			fmt.Fprintf(&b, "acceptance:\n```bash\n%s\n```\n", f.Body)
		} else {
			b.WriteString("acceptance: human-observed (no bash fence)\n")
			proof = fmt.Sprintf("`adr-verify %s --human \"<who observed what>\"` records the sign-off", rel)
		}
	}
	if tio.TaskNeedsMutant(tio.TaskNeedsMutantIn{Text: text}).Needs {
		proof += ", and `adr-verify --mutant` a killed mutant bound to it"
	}
	fmt.Fprintf(&b, "done when: %s\nthen: adr state next --agent %s --done %s\n", proof, agent, n.name())
	return b.String(), nil
}

// nothingReady says why no task was handed out, from adr-next's own answer and the claims.
func nothingReady(agent string, recs []readyRecord, claimedBy []string) string {
	var why []string
	if len(claimedBy) > 0 {
		why = append(why, "every ready task is claimed: "+capList(claimedBy))
	}
	var blocked, stopped, undecided []string
	for _, r := range recs {
		if r.Undecided == nil || *r.Undecided {
			if len(r.Ready) > 0 {
				st := "unreadable"
				if r.Status != nil {
					st = *r.Status
				}
				undecided = append(undecided, r.ID+" ("+st+")")
			}
			continue
		}
		for _, t := range r.Blocked {
			blocked = append(blocked, r.ID+"/"+t.ID+" waits on "+strings.Join(t.BlockedBy, ", "))
		}
		for _, t := range r.Stopped {
			stopped = append(stopped, r.ID+"/"+t.ID)
		}
	}
	if len(blocked) > 0 {
		why = append(why, "blocked: "+capList(blocked))
	}
	if len(stopped) > 0 {
		why = append(why, "stopped: "+capList(stopped))
	}
	if len(undecided) > 0 {
		why = append(why, "ready tasks of records not Accepted are not handed out: "+capList(undecided))
	}
	if len(why) == 0 {
		why = append(why, "every task carries exit-0 evidence for its current Acceptance")
	}
	return fmt.Sprintf("nothing ready for %s: %s\n", agent, strings.Join(why, "; "))
}

func capList(xs []string) string {
	if len(xs) > 8 {
		return strings.Join(xs[:8], ", ") + fmt.Sprintf(", and %d more", len(xs)-8)
	}
	return strings.Join(xs, ", ")
}

// ---- set, del, know, show ----

type stateSetIn struct{ Subject, Pred, Value string }

func agentSubject(s string) (string, error) {
	name, ok := strings.CutPrefix(s, "agent:")
	if !ok || !agentName.MatchString(name) {
		return "", refuse("%q is not agent:<name> (letters, digits, . _ -)", s)
	}
	return "<agent:" + name + ">", nil
}

func (a *app) stateSet(tx *stateTx, in stateSetIn) (string, error) {
	s, err := agentSubject(in.Subject)
	if err != nil {
		return "", err
	}
	if !agentPreds[in.Pred] {
		return "", refuse("an agent's facts are stopped_at and next, not %q", in.Pred)
	}
	if in.Value == "" {
		if _, ok := tx.tracked.one(s, "<qh:"+in.Pred+">", gState); !ok {
			return "", refuse("%s has no %s", in.Subject, in.Pred)
		}
		tx.setTracked(tx.tracked.without(s, "<qh:"+in.Pred+">", gState))
		return fmt.Sprintf("%s %s deleted\n", in.Subject, in.Pred), nil
	}
	if err := oneLine("the value", in.Value); err != nil {
		return "", err
	}
	tx.setTracked(append(tx.tracked.without(s, "<qh:"+in.Pred+">", gState), line(s, "<qh:"+in.Pred+">", in.Value, gState)))
	return fmt.Sprintf("%s %s set\n", in.Subject, in.Pred), nil
}

func (a *app) knowAdd(tx *stateTx, n node, text string) (string, error) {
	if err := oneLine("the lesson", text); err != nil {
		return "", err
	}
	tx.setTracked(append(tx.tracked, line(n.subject(), "<qh:lesson>", text, gKnow)))
	return fmt.Sprintf("%s: lesson added\n", n.name()), nil
}

type stateShowIn struct {
	Target string // ADR-N[/Tn], agent:<name>, or "" for every line
	Graph  string // only this graph, "" for all
}

// stateShow reads both files without the lock: whatever a writer is doing, each is one whole version. A line naming
// a node the corpus does not have is shown and flagged on stderr: history may name a task since renumbered.
func (a *app) stateShow(in stateShowIn) (string, string, error) {
	tracked, err := readQuads(a.statePath())
	if err != nil {
		return "", "", err
	}
	claims, err := readQuads(a.claimsPath())
	if err != nil {
		return "", "", err
	}
	recs, err := a.scan()
	if err != nil {
		return "", "", err
	}
	want := map[string]bool{}
	switch {
	case in.Target == "":
	case strings.HasPrefix(in.Target, "agent:"):
		s, err := agentSubject(in.Target)
		if err != nil {
			return "", "", err
		}
		want[s] = true
		for _, l := range claims {
			if x := parseLine(l); x.p == "<qh:claimed_by>" && "<agent:"+x.o+">" == s {
				want[x.s] = true
			}
		}
	default:
		n, err := resolve(recs, in.Target, 0)
		if err != nil {
			return "", "", err
		}
		want[n.subject()] = true
	}
	var out, warn strings.Builder
	for _, l := range append(append(quads{}, tracked...), claims...) {
		x := parseLine(l)
		if (len(want) > 0 && !want[x.s]) || (in.Graph != "" && x.g != in.Graph) {
			continue
		}
		if id, ok := strings.CutPrefix(x.s, "<a:"); ok {
			if _, err := resolve(recs, strings.TrimSuffix(id, ">"), 0); err != nil {
				fmt.Fprintf(&warn, "adr: flagged: %s names %s, which the corpus does not have\n", l, x.s)
			}
		}
		out.WriteString(l + "\n")
	}
	return out.String(), warn.String(), nil
}

// stateLines are the state, knowledge and claim statements about one node, for `adr show`.
func (a *app) stateLines(subject string) string {
	var b strings.Builder
	for _, p := range []string{a.statePath(), a.claimsPath()} {
		q, err := readQuads(p)
		if err != nil {
			fmt.Fprintf(&b, "# %v\n", err)
			continue
		}
		for _, l := range q {
			if parseLine(l).s == subject {
				b.WriteString(l + "\n")
			}
		}
	}
	return b.String()
}

// cmdIndex says where each store is and how much it holds, reading without any lock.
func (a *app) cmdIndex() (string, error) {
	var b strings.Builder
	rel := func(p string) string {
		if r, err := filepath.Rel(a.top, p); err == nil {
			return filepath.ToSlash(r)
		}
		return p
	}
	raw, err := a.env.ReadFile(corpus.ReadFileIn{Path: a.index})
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fmt.Fprintf(&b, "index: %s absent (derived: the next adr or adr-lint run builds it)\n", rel(a.index))
	case err != nil:
		return "", err
	default:
		body, err := ixfile.Open(raw.Data)
		if err != nil {
			fmt.Fprintf(&b, "index: %s corrupt (%v): the next write rebuilds it\n", rel(a.index), err)
			break
		}
		total, mine := 0, 0
		for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n")[1:] {
			total++
			if strings.HasSuffix(l, " "+a.wtNode+" .") {
				mine++
			}
		}
		fmt.Fprintf(&b, "index: %s whole, %d statements, %d in this worktree's graph %s\n", rel(a.index), total, mine, a.wtNode)
	}
	for _, f := range []struct{ what, path string }{{"state", a.statePath()}, {"claims", a.claimsPath()}} {
		q, err := readQuads(f.path)
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", f.what, err)
			continue
		}
		by := map[string]int{}
		for _, l := range q {
			by[parseLine(l).g]++
		}
		var gs []string
		for g, n := range by {
			gs = append(gs, fmt.Sprintf("%s %d", g, n))
		}
		sort.Strings(gs)
		fmt.Fprintf(&b, "%s: %s, %d statements (%s)\n", f.what, rel(f.path), len(q), strings.Join(gs, ", "))
	}
	return b.String(), nil
}
