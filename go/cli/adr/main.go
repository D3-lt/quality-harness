// Command adr is the one writer of an ADR corpus's structure (docs/port/adr-crud.md): every command writes
// markdown in the canonical layout (package adrdoc), updates the derived tasks/README.md row, and records what it
// wrote in the adr index (package ixfile), all under the index's lock. A file whose bytes differ from what the
// index recorded was changed by hand: no command overwrites it until `adr normalize <path>` has read it back.
package adr

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"adrlint/corpus"
)

const usage = `adr — the one writer of an ADR corpus's structure

usage: adr [--dir <corpus dir>] [--dry-run] <command> [arguments]

commands:
  new "<title>"                                   a record, next number, every section, Status Proposed
  task add ADR-N "<title>"                        the next task file Tn and its tasks/README.md row
  status set ADR-N[/Tn] <status>                  a legal status change (record: the Status header; task: the README cell)
  link ADR-N/Tn depends_on ADR-M/Tk               add to Depends-on; a cycle is refused
  tests add ADR-N/Tn <test-file> "<test name>"    a Tests table row; the test must exist in the file
  set-section ADR-N[/Tn] "<Section>" < text       the section's body from stdin; nothing else changes
  normalize <path>                                re-read a file changed by hand: canonical form, diff, index
  show ADR-N[/Tn]                                 the node, its edges, its state and lessons, as N-Quads (no lock)
  state claim ADR-N/Tn --agent A [--steal "<why>"]  take a task: exactly one of N callers at once wins
  state release ADR-N/Tn --agent A                give it back (only its holder)
  state next --agent A [--done ADR-N/Tn]          hand back a verified task, take the next ready one
  state set|del agent:A stopped_at|next ["<text>"]  where an agent stopped, what it does next
  state show [ADR-N[/Tn]|agent:A]                 state, lessons and claims, as N-Quads (no lock)
  know add ADR-N[/Tn] "<lesson>" | know show [ADR-N[/Tn]]   a lesson tied to a node
  index                                           where the index, state and claims are, and what they hold
  graph conflicts [--query <name>]                every structural contradiction the corpus proves (read only)
  graph candidates [--live]                       pairs that share a node, as JSON, for a later judge (read only)

  --dir       the corpus directory, relative to the repository's top (default docs/adr)
  --dry-run   print the diff of every file the command would write, write nothing
  <command> --help   that command's usage

exit: 0 done, 1 refused (the message says why and what to do), 2 usage or could not run, 3 state next: nothing ready.
`

var helps = map[string]string{
	"new":         "adr new \"<title>\"\n  Writes <dir>/ADR-<next>-<slug>.md with every section of the template, Status Proposed, today's date.\n",
	"task":        "adr task add ADR-N \"<title>\"\n  Writes <record>/tasks/T<next>-<slug>.md with every section and header of the template, and its row in tasks/README.md\n  (the README is created when the record has none).\n",
	"status":      "adr status set ADR-N <status>      Draft, Proposed, Accepted, Rejected, Withdrawn, Deprecated (Superseded: deferred)\nadr status set ADR-N/Tn <status>   pending, partial, blocked, done, withdrawn, superseded, abandoned, cancelled\n  Only a legal change is written. A task is done only with an exit-0 Verification Log entry and a killed mutant\n  bound to its current Acceptance fence (or a human-observed entry for a human-observed Acceptance); blocked needs a\n  Blocked-on header. A terminal word is written into the task file too.\n",
	"link":        "adr link ADR-N/Tn depends_on ADR-M/Tk\n  Adds the task to Tn's Depends-on (Tk in the same record, ADR-M/Tk across records). A cycle is refused.\n",
	"tests":       "adr tests add ADR-N/Tn <test-file> \"<test name>\" [--verifies <text>] [--steps <S1, S2>]\n  Adds a row to the Tests table. The file must exist in the repository and define the test.\n",
	"set-section": "adr set-section ADR-N[/Tn] \"<Section>\" < text\n  Replaces that section's body with stdin. Verification Log and Mutation Log are adr-verify's and are refused.\n",
	"normalize":   "adr normalize <path>\n  Reads a record, task file or tasks README, writes it in canonical form (blank lines only change), prints the diff,\n  and records its new sha in the index, so the other commands write it again.\n",
	"show":        "adr show ADR-N[/Tn]\n  Prints the node's statements and every edge into it (the index refreshed in memory, never written), then its\n  state, knowledge and claim lines. Takes no lock.\n",
	"state":       "adr state claim ADR-N/Tn --agent A [--steal \"<reason>\"]\n  Claims the task in $(git common dir)/quality-harness/claims.nq, shared by every worktree. Held by another agent:\n  refused with the holder, unless --steal names a reason (written to <state>).\nadr state release ADR-N/Tn --agent A\nadr state next --agent A [--done ADR-N/Tn]\n  --done: the task must carry the evidence `adr status set done` asks for, or nothing is handed out; its claim is\n  released and done_by/done_at written. Then the first task adr-next calls ready (same record first, Accepted records\n  only, unclaimed) is claimed and printed with its path, Depends-on, Acceptance and what proves it. Exit 3: nothing\n  ready, and why. An agent already holding a claim gets it again.\nadr state set agent:A stopped_at|next \"<text>\"   adr state del agent:A stopped_at|next\nadr state show [ADR-N[/Tn]|agent:A]\n  <dir>/state.nq is tracked (one copy per branch: merge it with merge=union); claims.nq is live.\n",
	"know":        "adr know add ADR-N[/Tn] \"<lesson>\"    adr know show [ADR-N[/Tn]]\n  A lesson tied to a node, in the <knowledge> graph of <dir>/state.nq.\n",
	"index":       "adr index\n  Says where adr.index, state.nq and claims.nq are and how many statements each holds. Takes no lock.\n",
	"graph":       "adr graph conflicts [--query status|tests|ownership|graph|evidence]\n  One line per contradiction: query, file:line, the two nodes, what contradicts. UNPROVEN marks a place it could\n  not look. Exit 0 none, 1 a contradiction, 3 none but something unproven, 2 could not run.\nadr graph candidates [--live]\n  JSON pairs of tasks (and Accepted records) that share a test, file, symbol, spec id or governed file: a place to\n  look, never a finding. --live leaves out withdrawn, superseded and dead-record tasks.\n",
}

// Main runs the ADR command with the caller's arguments and process streams.
func Main(args []string) int {
	stdin := ""
	code := run(runIn{Env: corpus.Real{}, Args: args, Ready: nextReady(corpus.Real{}), Stdin: func() string {
		if stdin == "" {
			b, _ := io.ReadAll(os.Stdin)
			stdin = string(b)
		}
		return stdin
	}})
	return code
}

type runIn struct {
	Env   corpus.Env
	Args  []string
	Stdin func() string
	Ready readiness
	// BeforeLock and LockHeld are test hooks (app.beforeLock, app.lockHeld); nil in the binary.
	BeforeLock func(try int)
	LockHeld   func(time.Duration)
}

// errRefused is a command that ran and said no: exit 1.
type errRefused struct{ msg string }

func (e errRefused) Error() string { return e.msg }

func refuse(format string, a ...any) error { return errRefused{fmt.Sprintf(format, a...)} }

func run(in runIn) int {
	env := in.Env
	say := func(s string) { _ = env.Write(corpus.WriteIn{Stream: corpus.Stdout, Text: s}) }
	warn := func(s string) { _ = env.Write(corpus.WriteIn{Stream: corpus.Stderr, Text: s}) }
	var args []string
	opts := options{dir: "docs/adr"}
	for i := 0; i < len(in.Args); i++ {
		a := in.Args[i]
		switch {
		case a == "--dry-run":
			opts.dry = true
		case a == "--dir" && i+1 < len(in.Args):
			opts.dir = in.Args[i+1]
			i++
		case a == "--verifies" && i+1 < len(in.Args):
			opts.verifies = in.Args[i+1]
			i++
		case (a == "--agent" || a == "--steal" || a == "--done") && i+1 < len(in.Args):
			switch a {
			case "--agent":
				opts.agent = in.Args[i+1]
			case "--steal":
				opts.steal = in.Args[i+1]
			default:
				opts.done = in.Args[i+1]
			}
			i++
		case a == "--steps" && i+1 < len(in.Args):
			opts.steps = in.Args[i+1]
			i++
		case a == "--query" && i+1 < len(in.Args):
			opts.query = in.Args[i+1]
			i++
		case a == "--live":
			opts.live = true
		case a == "--help" || a == "-h":
			opts.help = true
		default:
			args = append(args, a)
		}
	}
	if len(args) == 0 {
		if opts.help {
			say(usage)
			return 0
		}
		warn(usage)
		return 2
	}
	if opts.help {
		h, ok := helps[args[0]]
		if !ok {
			warn(usage)
			return 2
		}
		say(h)
		return 0
	}
	a, err := open(env, opts)
	if err != nil {
		warn("adr: " + err.Error() + "\n")
		return 2
	}
	a.ready, a.beforeLock, a.lockHeld = in.Ready, in.BeforeLock, in.LockHeld
	if args[0] == "graph" {
		return a.graph(args, say, warn)
	}
	out, err := a.dispatch(args, in.Stdin)
	say(out)
	var r errRefused
	var none errNothingReady
	switch {
	case err == nil:
		return 0
	case errors.As(err, &r):
		warn("adr: refused: " + r.msg + "\n")
		return 1
	case errors.As(err, &none):
		return 3
	default:
		warn("adr: " + err.Error() + "\n")
		return 2
	}
}

type options struct {
	dir, verifies, steps, query string
	agent, steal, done          string
	dry, help, live             bool
}

func (a *app) dispatch(args []string, stdin func() string) (string, error) {
	need := func(n int, form string) error {
		if len(args) != n {
			return fmt.Errorf("usage: adr %s (adr %s --help)", form, args[0])
		}
		return nil
	}
	switch args[0] {
	case "new":
		if err := need(2, `new "<title>"`); err != nil {
			return "", err
		}
		return a.locked(func(st *store) (string, error) { return a.cmdNew(st, newIn{Title: args[1]}) })
	case "task":
		if err := need(4, `task add ADR-N "<title>"`); err != nil || args[1] != "add" {
			return "", fmt.Errorf("usage: adr task add ADR-N \"<title>\"")
		}
		return a.locked(func(st *store) (string, error) { return a.cmdTaskAdd(st, taskAddIn{Record: args[2], Title: args[3]}) })
	case "status":
		if err := need(4, "status set ADR-N[/Tn] <status>"); err != nil || args[1] != "set" {
			return "", fmt.Errorf("usage: adr status set ADR-N[/Tn] <status>")
		}
		return a.locked(func(st *store) (string, error) { return a.cmdStatus(st, statusIn{Node: args[2], Status: args[3]}) })
	case "link":
		if err := need(4, "link ADR-N/Tn depends_on ADR-M/Tk"); err != nil {
			return "", err
		}
		if args[2] != "depends_on" {
			return "", refuse("only depends_on is a link this tool writes, not %q", args[2])
		}
		return a.locked(func(st *store) (string, error) { return a.cmdLink(st, linkIn{From: args[1], To: args[3]}) })
	case "tests":
		if err := need(5, `tests add ADR-N/Tn <test-file> "<test name>"`); err != nil || args[1] != "add" {
			return "", fmt.Errorf("usage: adr tests add ADR-N/Tn <test-file> \"<test name>\"")
		}
		return a.locked(func(st *store) (string, error) {
			return a.cmdTestsAdd(st, testsAddIn{Node: args[2], File: args[3], Name: args[4], Verifies: a.opts.verifies, Steps: a.opts.steps})
		})
	case "set-section":
		if err := need(3, `set-section ADR-N[/Tn] "<Section>" < text`); err != nil {
			return "", err
		}
		text := stdin()
		return a.locked(func(st *store) (string, error) {
			return a.cmdSetSection(st, setSectionIn{Node: args[1], Section: args[2], Text: text})
		})
	case "normalize":
		if err := need(2, "normalize <path>"); err != nil {
			return "", err
		}
		return a.locked(func(st *store) (string, error) { return a.cmdNormalize(st, normalizeIn{Path: args[1]}) })
	case "show":
		if err := need(2, "show ADR-N[/Tn]"); err != nil {
			return "", err
		}
		st, err := a.load()
		if err != nil {
			return "", err
		}
		return a.cmdShow(st, showIn{Node: args[1]})
	case "state":
		return a.dispatchState(args)
	case "know":
		switch {
		case len(args) == 4 && args[1] == "add":
			recs, err := a.scan()
			if err != nil {
				return "", err
			}
			n, err := resolve(recs, args[2], 0)
			if err != nil {
				return "", err
			}
			return a.stateLocked(func(tx *stateTx) (string, error) { return a.knowAdd(tx, n, args[3]) })
		case (len(args) == 2 || len(args) == 3) && args[1] == "show":
			return a.show(stateShowIn{Target: strings.Join(args[2:], ""), Graph: gKnow})
		}
		return "", fmt.Errorf("usage: adr know add ADR-N[/Tn] \"<lesson>\" | adr know show [ADR-N[/Tn]]")
	case "index":
		if err := need(1, "index"); err != nil {
			return "", err
		}
		return a.cmdIndex()
	}
	return "", fmt.Errorf("unknown command %q (adr --help)", args[0])
}

// dispatchState runs `adr state <verb>`.
func (a *app) dispatchState(args []string) (string, error) {
	agent := func() error {
		if !agentName.MatchString(a.opts.agent) {
			return refuse("--agent <name> is required: letters, digits, . _ - (got %q)", a.opts.agent)
		}
		return nil
	}
	task := func(id string) (node, error) {
		recs, err := a.scan()
		if err != nil {
			return node{}, err
		}
		return resolve(recs, id, 1)
	}
	verb := ""
	if len(args) > 1 {
		verb = args[1]
	}
	switch {
	case verb == "claim" && len(args) == 3:
		if err := agent(); err != nil {
			return "", err
		}
		if a.opts.steal != "" {
			if err := oneLine("the --steal reason", a.opts.steal); err != nil {
				return "", err
			}
		}
		n, err := task(args[2])
		if err != nil {
			return "", err
		}
		return a.stateLocked(func(tx *stateTx) (string, error) {
			return a.claim(tx, claimIn{Node: n, Agent: a.opts.agent, Steal: a.opts.steal})
		})
	case verb == "release" && len(args) == 3:
		if err := agent(); err != nil {
			return "", err
		}
		n, err := task(args[2])
		if err != nil {
			return "", err
		}
		return a.stateLocked(func(tx *stateTx) (string, error) { return a.release(tx, n, a.opts.agent) })
	case verb == "next" && len(args) == 2:
		if err := agent(); err != nil {
			return "", err
		}
		if a.ready == nil {
			return "", errors.New("no readiness reader (adr-next) is wired into this build")
		}
		return a.cmdNext(nextIn{Agent: a.opts.agent, Done: a.opts.done})
	case verb == "set" && len(args) == 5:
		return a.stateLocked(func(tx *stateTx) (string, error) {
			return a.stateSet(tx, stateSetIn{Subject: args[2], Pred: args[3], Value: args[4]})
		})
	case verb == "del" && len(args) == 4:
		return a.stateLocked(func(tx *stateTx) (string, error) { return a.stateSet(tx, stateSetIn{Subject: args[2], Pred: args[3]}) })
	case verb == "show" && len(args) <= 3:
		return a.show(stateShowIn{Target: strings.Join(args[2:], "")})
	}
	return "", fmt.Errorf("usage: adr state claim|release|next|set|del|show ... (adr state --help)")
}

// show prints a lock-free read of the state and its flags.
func (a *app) show(in stateShowIn) (string, error) {
	out, warn, err := a.stateShow(in)
	if warn != "" {
		_ = a.env.Write(corpus.WriteIn{Stream: corpus.Stderr, Text: warn})
	}
	return out, err
}

// clean refuses text that cannot sit on one line of a heading or a cell.
func oneLine(what, s string) error {
	if strings.TrimSpace(s) == "" {
		return refuse("%s is empty", what)
	}
	if strings.ContainsAny(s, "\n\r") {
		return refuse("%s is one line: %q", what, s)
	}
	return nil
}
