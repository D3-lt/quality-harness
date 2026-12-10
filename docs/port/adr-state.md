# adr state: who works on what, and what was learned, beside the corpus (PoC)

Up: `docs/port/00-index.md`. Lane: PoC, branch `poc/adr-state` (on `poc/adr-crud`). Code: `go/cli/adr/state.go` (the
files, the lock, the commands), `go/cli/adr/ready.go` (adr-next's answer, read as JSON), `plugin/bin/qh-mcp` (the read
tools), `plugin/skills/adr-execute/SKILL.md` (the loop). Tests: `go/cli/adr/state_test.go`, the last test of
`tests/mcp-server.test.mjs`. Measured 2026-12-08 on the shared 32-core host.

## Promise

(1) `docs/adr/state.nq` is the tracked, primary store of facts the md records cannot hold: who works on which task
(`<state>`: agent working_on ADR-N/Tn, stopped_at, next), lessons and gotchas tied to a node (`<knowledge>`); N-Quads
with the graph label; `adr state set|del|show` and `adr know add|show` are its only writer (flock, atomic rename, sorted
canonical lines so git merges stay line-local); adr.index merges `<adr>` (derived) with these graphs for queries;
deleting adr.index never loses state; (2) qh-mcp (`plugin/bin/qh-mcp`, ADR-012, stdio JSON-RPC, read-only) gains read
tools adr_show, adr_next, adr_state, adr_graph_conflicts, adr_graph_candidates, adr_index_status, each calling the Go
`adr` binary the same way `plugin/bin/adr-lint` finds its Go build, keeping ADR-012's guarantee that no tool executes
corpus text (`tests/mcp-server.test.mjs` must still pass); (3) write tools over MCP need an amendment to ADR-012, which
this work does not write. Deferred: that amendment, write tools.

Added during the PoC: N agents at once (several worktrees, several MCP servers, atomic claims, readers that
never block, no cache across processes); one call between tasks, `adr state next --agent A [--done ADR-N/Tn]`, which
checks the done task by the rule `adr status set done` uses and hands out the next ready task by adr-next's rule; the
adr-execute skill's loop uses it.

As built, the promise is narrower or different in four places:

- **working_on is not in state.nq.** A claim lives in `$(git rev-parse --git-common-dir)/quality-harness/claims.nq`, one
  untracked file for every worktree of the clone. A claim in a tracked file reaches another worktree only after a commit
  and a merge, so two worktrees could each claim one task; the shared file makes the claim visible to the next caller in
  any worktree at once, and keeps one writer (the same lock serves both files). state.nq keeps what should travel with
  the branch: done_by/done_at, a steal and its reason, an agent's stopped_at and next, and every lesson.
- **adr.index does not hold these graphs.** `adr show ADR-N/Tn` prints the node's `<adr>` statements and then its
  state, knowledge and claim lines, read from the two files at query time. Nothing is copied into the index, so
  deleting it loses nothing and there is no second copy to go stale.
- **adr_next is the existing `qh_adr_next`.** A second "what is ready" tool would be a second copy of adr-next's rules;
  the server keeps one. The new tools are prefixed `qh_` like the others: `qh_adr_show`, `qh_adr_state`,
  `qh_adr_graph_conflicts`, `qh_adr_graph_candidates`, `qh_adr_index_status`.
- **"line-local" needs `merge=union` when two branches add beside each other.** Additions apart in sorted order merge
  with no attribute (tested); two lessons added to one node on two branches touch adjacent lines, which git calls a
  conflict unless `.gitattributes` says `docs/adr/state.nq merge=union` (tested). A union can leave two values of a
  single-valued fact (two `next` for one agent); `show` prints both and the next `set` of it replaces both.

## The two files

| file | tracked | graphs | holds | lines |
|---|---|---|---|---|
| `<corpus dir>/state.nq` | yes, one copy per branch | `<state>`, `<knowledge>` | `<a:ADR-001/T2> <qh:done_by> "a" <state> .`, `done_at`, `stolen "b from a at <time>: <reason>"`; `<agent:a> <qh:stopped_at>/<qh:next> "..." <state> .`; `<a:ADR-001/T2> <qh:lesson> "..." <knowledge> .` | sorted, unique |
| `$(git common dir)/quality-harness/claims.nq` | no, one copy per clone | `<claim>` | `<a:ADR-001/T2> <qh:claimed_by> "a" <claim> .`, `claimed_at` (UTC), `claimed_in` (the worktree's top) | sorted, unique |

No checksum line: state.nq is merged by git, and a seal would conflict on every merge. Every line must parse as a quad
with a graph; a file with one that does not is refused by every writer (exit 1, the line number named: a merge conflict
marker is the likely cause) and is a could-not-run for every reader (exit 2).

## Concurrency: N agents, N worktrees, N MCP servers

- **One writer, one lock.** Every command that writes either file takes `quality-harness/state.lock` (flock, beside
  claims.nq in the git common dir, so every worktree takes the same one), reads both files as they are then, and
  writes what changed by temp file and rename. Windows uses LockFileEx on the same lock file.
- **Claim is compare-and-set.** Under the lock: nobody holds the task, or the caller does, so it is written; another
  agent holds it, so it is refused with who, since when and in which worktree. `--steal "<reason>"` takes it anyway
  and writes the steal to `<state>`; there is no timeout, a stale claim is taken only by someone who says why.
  `release` is the holder's alone.
- **Readers take no lock.** `state show`, `know show`, `show`, `index` map the file the last rename left (or read the
  index whole); a rename never changes an open file, so a reader sees one whole version while a writer works.
  `adr show` refreshes the structure in memory and no longer saves adr.index: a read writes nothing.
- **No cache across processes.** qh-mcp starts `adr` per call with the repository as its working directory; neither
  the server nor `adr` keeps anything between calls, so N servers on one repository read the same files.
- **Worktrees.** Claims are shared at once (claims.nq). state.nq and the task files are per branch: a task's evidence
  and its done_by reach another worktree when its branch is merged, and only then does adr-next there count the task
  done and its dependants ready.

## `adr state next --agent A [--done ADR-N/Tn]`

1. Before the lock, readiness is adr-next's: package next answers `adr-next <dir> --json` in the same process (no
   python3, nothing found on disk), over the corpus, with the completed task's record first, over package inputs' recorder, so every question the answer asked of the outside (each file read, stat,
   listing, git call) comes back with it. Under the lock each of those questions is asked again (a read whose file
   keeps its stat signature answers as it did); one that answers otherwise means the answer may be stale: nothing is
   written, the lock is let go and readiness is read again (the records read again with it), at most 5 times, then
   exit 1 with `adr: refused: nothing handed out: what readiness read changed before the lock was held, 5 times in
   a row (last: <kind> <key>); run it again once the tree is still`, where `<kind> <key>` is the last question that
   answered otherwise (`read /repo/docs/adr/.../T1-x.md`). So no agent picks from an answer the tree has
   moved past, and a corpus pass no longer serialises callers. Only records adr-next reports as decided
   (`undecided: false`, Accepted) are handed out.
2. Then `--done` reads the task file and applies `doneEvidence`, the function `adr status set done` uses
   (exit-0 Verification Log entry of the current fence's digest; a killed mutant bound to it unless the task is
   test-only; a human sign-off for a human-observed Acceptance). Missing: exit 1, "not done: <what>", nothing handed
   out, the claim kept. Present: the holder releases the claim and records done_by/done_at even when no successor is ready. Repeating the handback preserves its author and timestamp.
3. The first ready task in adr-next's order that nobody holds and that `doneEvidence` does not already call done is
   claimed and printed: path, Depends-on, the whole Acceptance fence, what proves it done, and the `--done` call to make.
4. Nothing: exit 3 and why (every ready task claimed, by whom; blocked tasks and what they wait on; stopped tasks;
   ready tasks of records not Accepted). An agent that already holds a claim and passes no `--done` gets it again while it is ready in an Accepted record.

It writes no markdown: the README's status cell is still `adr status set ADR-N/Tn done`, which checks the same evidence.

## Kept lock answers

A corpus query of adr-next spends most of its time in the lock reader (LockFindings), once per task with an
exit-0 row for its current fence. Each answer is computed over a recorder of its own (package inputs; the World's
memos are content-keyed and shared, its Env is the recorder) and kept in `adr.index` under a key of the binary, the
kind, the git root and the task file, the text's digest in the value with exactly the inputs that answer asked; it is
reused while the text is that text and each of them answers the same (adr-lint's validation). A new answer replaces
the task file's old one, so the index holds one entry per task file and kind, not one per text it ever had. The
value is a JSON object: an older adr-lint reads it as an entry, and what it writes back (its own fields only) is a
miss here, never an answer. One task's change re-reads that task alone; a one-record query does
not open the index (it costs more than it saves there). In `adr state next` a kept answer's inputs are adopted by
the readiness recorder, so the re-check under the lock asks them too. `QH_ADR_LINT_INDEX=off` turns it off with
adr-lint's.

## MCP

Five read tools, each `{repo, ...}`: `qh_adr_show` (node), `qh_adr_state` (node or agent:<name>, optional),
`qh_adr_graph_conflicts`, `qh_adr_graph_candidates`, `qh_adr_index_status`. The binary is `bin/go/adr`, built by
`go/install.sh` beside adr-lint's Go build; absent, every tool says so on the error channel. adr's exit 2 (not a
repository, an unreadable state file) is relayed as could-not-run, its exit 1 (no such node) as content. The two graph
tools probe `adr graph --help` first: a build without that command (it is built on `poc/adr-conflicts`) answers "not
available". A node starting with `-` is refused before anything runs. The writing commands (claim, release, next, set,
del, know add) are not exposed: an amendment to ADR-012 would have to allow them first.

## Proved (run for real, once each)

- `go test ./cli/adr`: 8 concurrent claims of one task, exactly 1 winner and 7 refusals naming the holder; 8 claims of
  8 tasks, 24 claim lines; 8 writers x 10 lessons while 2 readers loop `state show`, every answer parses, 80 lessons,
  state.nq sorted; 8 agents call `next` on 6 ready tasks, 6 distinct tasks and 2 exit 3 "every ready task is claimed";
  `next --done` on an unverified task exits 1 "not done", claims byte-identical; with the evidence rows written, done_by
  recorded, the claim moved to the next task, and a second agent told who holds it; steal without and with a reason;
  release by a non-holder refused; two branches' lessons merged by git (apart: no attribute; adjacent: merge=union); a
  claim made in a second worktree refuses a claim in the first; adr-lint output byte-identical with state.nq present
  and absent; `adr show` carries the lesson and leaves adr.index byte-identical.
- `tests/mcp-server.test.mjs`, last test: adr built into a copy of the plugin, a scratch repository, 4 writer processes x
  15 `know add` while one server answers 30 `qh_adr_state` calls: every answer exit 0 and every line a quad; then 60
  lessons, the claim, the index status line, graph "not available", a directory outside any repository and a `--dir`
  node on the error channel. Whether the 30 reads overlapped the writes in time was not measured; the Go test is the
  one that interleaves them.
- Mutant, one run each: the state lock removed fails the one-task, eight-task, reads-during-writes and both
  eight-agents `next` tests (readiness is read before the lock now, so the agents reach the critical section together);
  the re-check under the lock disabled fails the stopped-in-the-window and never-holds-still tests.
- Optimistic hand-out (`go test ./cli/adr`): a task withdrawn between reading readiness and taking the lock is not
  handed out, readiness is read twice and the next task taken; a task another agent claims in that window is skipped
  without a second read (a claim is checked under the lock, it is not a readiness input); an edit before every try
  gives exit 1 after 5 reads and writes no claim.

## Falsification

| attempt | result |
|---|---|
| claim ADR-1/T9 (no such task) | refused, "has no task T9"; nothing written |
| a hand line in state.nq naming `<a:ADR-009/T4>` | shown, and flagged on stderr; exit 0 (history may name a renumbered task) |
| a conflict marker line in state.nq | a writer refuses naming "line 2", the file untouched; `state show` exits 2 |
| `--agent ../x`, no `--agent` | refused |
| `state set agent:a colour blue` | refused: an agent's facts are stopped_at and next |
| MCP `repo` outside any git repository | error channel, "adr exit 2 — adr: not inside a git repository" |
| MCP node `--dir` | error channel, "is not a node"; adr never started |
| `next --done` on a task with no evidence | exit 1 "not done: ...", nothing handed out, the claim kept |

What could have made this look green while wrong: the Go tests run the writers as goroutines of one process (flock is
per open file, so they contend as processes do; the MCP test uses processes); the evidence in the `--done` test is
written by the test in adr-verify's row shape, not by adr-verify; adr-next's readiness is trusted as is.

## Known limits, deferred

- Write tools over MCP (the amendment).
- A claim has no expiry; a crashed agent's claim stays until stolen with a reason or released.
- The re-check asks every input of the readiness answer again, not only the chosen task's: the read models adr-next
  shares between tasks (the tracked list, the test lookups) do not say which task asked what, so a change anywhere in
  what the pass read means a re-read. Its cost is the git calls among them (one `ls-files` per tasks directory and per
  lock file): over this repository 2867 inputs, 271 of them git calls, asked again in about 110 ms. A markdown write
  by a command that does not take the state lock (`adr status set`, an editor) can still land between the re-check
  and the claim; the lock orders adr's state writers only.
- adr-next's order is the hand-out order (records by directory name, tasks as adr-next lists them); waves and the
  README's Execution Order are not read.
- `next` does not set the README status; `adr status set ... done` does.
