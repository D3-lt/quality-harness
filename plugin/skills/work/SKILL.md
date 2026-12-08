---
name: work
description: Main-session coordinator for substantive development goals. Use when the user invokes /quality-harness:work, sets a development goal and wants the lifecycle handled end to end, or requests non-trivial implementation without naming a narrower skill. Classifies once, freezes scope, routes only the necessary stages, and owns final evidence. Never invoke inside a spawned agent or workflow role; do not use for conversational questions.
---

# Work

**Resolving `${CLAUDE_PLUGIN_ROOT}`.** Paths below use it. If it reaches you as
literal text rather than a directory, this skill was loaded under its bare name
from a personal skills directory — which is not a plugin, so the placeholder is
never substituted there. Run `qh-root` and use what it prints in place of it.

You are the main coordinator, not middleware that every child repeats. Classify once, freeze the
goal and non-goals, then run only the stages justified by uncertainty and risk. Apply the installed
`quality-harness:quality-policy` skill in this session. Spawned agents receive narrow leaf roles and
must not invoke `/quality-harness:work` or restart the lifecycle.

## Where this repository is

Run `node ${CLAUDE_PLUGIN_ROOT}/scripts/work-next.mjs` first, every time. It reads the corpus and
says which lifecycle stage is waiting and why, with the files that put it there — a task claiming
done with no exit-0 entry, an Accepted ADR whose tasks are not executed, a superseded record still
sitting in the active corpus.

The lifecycle is a DAG and the edges are static; only the STATE is derived, and it is derived from
the corpus rather than kept beside it. Routing from what is actually there beats routing from what
this file happens to say: a stage no skill description claims still shows up in the corpus.

It reads, suggests, and exits 0 whatever it finds. Disagree with it when you have reason; say why.

## 0. Ground the current project

Before classifying:

1. Recall the goal and subsystem from team-memory and read this wing's inbox.
2. Confirm the current repository and stay inside it.
3. Load repository-owned intent, scoped instructions, the active ADR catalog, relevant governing
   ADRs/contracts, and checked-in validation commands. Read archived records only when the active
   catalog identifies one as governing or the task concerns its history. Project policy stays in
   the project; never dispatch by repository name.
4. Search the actual code and tests. Surface conflicts between intent, code, and memory.
5. When a gate behaves unexpectedly, or the plugin was just updated, load
   `/quality-harness:operating` before trusting what the gate says.
6. Ask one classify question: is the change a pure T with a fixture, or does it touch an outside call
   (file, git, env, time, process, network) that needs a wrapper? A bug found live becomes a red fixture
   case first; the case stays. The shape rules are in `quality-harness:quality-policy`.

## 1. Freeze and classify

Restate one outcome, explicit non-goals, and observable completion evidence. Choose the lane first (below), then classify by first fit:

| Class | Signal | Route |
|---|---|---|
| P — FIX / PoC | A bug, a spike, a new mechanism not yet shown to work, any change the user wants proven first. The DEFAULT lane | `quality-harness:lane-poc`: red fixture case, smallest change, one proof run, how it fails; ends "waits main", never "done" |
| H — HOTFIX | Production is broken now | `quality-harness:lane-hotfix`: smallest reversible change behind a door, one probe at the door, record and tests the same day |
| R — record retirement | Archive, retire, freeze, supersede, or reduce current ADR corpus noise | `adr-retire`; preserve governing discovery and active obligation receipts |
| A — bug | Reproducible unexpected behavior | P first (red fixture case, smallest change, proof) → READY only after the user accepts the result → `postmortem` only when material, recurrent, production-relevant, or the second member of one class |
| B — question | Explanation, investigation, or status only | Read and answer; do not edit until asked |
| C — undecided | Required behavior or product choice is genuinely unresolved | `spec-write` → user Ready-for-ADR gate when a durable decision follows |
| D — durable decision | New public contract, persistent-state shape, trust boundary, cross-component ownership, costly-to-reverse architecture, or reversal of an accepted ADR | `/quality-harness:arch-write` first when the change is structural and the repository has no architecture document → the Open decision route in `quality-harness:quality-policy` when two credible designs remain (a cheap PoC comes first) → Draft record + PoC (P) → correct the record to what really works → `adr-write` → user Accepted gate → `adr-execute` (READY) |
| E — bounded change | Requirements are decided and no durable decision is being introduced | P when the change is unproven; READY when the user already accepted it: `execution`, then the task-end budget in `quality-harness:quality-policy` |
| F — review | Verdict or audit requested | `/quality-harness:review`. When Codex is installed, `node ${CLAUDE_PLUGIN_ROOT}/scripts/host-review.mjs --host codex --repo <repository root> --scope <uncommitted, commit SHA, or base REF> --requirements <text> --evidence <caller-observed JSON>` and pass that JSON as `externalReviews`. On Cursor use `--host cursor`. Repeated fix loop only when explicitly requested. |
| N — north star | Several independently shippable outcomes | milestone ledger; classify and finish one milestone at a time |

File count alone does not create an ADR, panel, or workflow. A large mechanical migration may be
class E; a one-line public-contract change may be class D. Ask one question only when a material
choice cannot be discovered from the project.

**Lanes.** The coordinator writes the lane on line 1 of the task file; P is the default for any bug or
new mechanism. Ceremony grows with the lane, not with the change:

- **P (FIX / PoC):** no ADR lint, spec-verify, scout of siblings, review panel, mutant or gate. PoC commits
  stay on the task branch and never reach the landing step. Ends "PoC result: works / fails how; waits main".
- **READY:** entered when the user accepts the PoC result. Correct the record and tasks to what really works,
  then `adr-lint` once, `spec-verify` once if a spec exists, run the tasks side by side, per task the touched
  packages plus root rules plus ONE mutant (only when non-test code changed), one review pass for the
  change (`quality-harness:review`; the Codex route of quality-policy applies here only), one fix, one revalidation. Ends
  "ready for gate": the branch goes to the landing step. "Done" is written only after the gate row.
- **H (HOTFIX):** never held behind a record, review or the full suite; the follow-up is due the same day.

The test budget (red once, no test runs while coding, commit per small step, a test name at most three
runs, full suite once at the gate) is written once in `quality-harness:quality-policy`; apply it, do not
restate it.

**Classification is the decision, not a proposal.** Having classified, invoke the routed skill in
the same turn. Do not present the classification for approval, and do not wait to be told the next
stage by name — being asked to name it means this skill failed. A route containing arrows is one
chain this coordinator drives end to end: C runs `spec-write` and then continues into D's route;
D runs `arch-write` first when it is structural and no architecture document exists, then a Draft record
and a PoC (P), then `adr-write` to correct the record, and once the user marks the record Accepted, continues into `adr-execute` and
its verification; A and E go straight to `execution` in their lane and then to §3 evidence. The only pauses are
the three gates in §5.

A P chain needs no gate: it ends at "waits main" with its proof and its failure mode. Reversible steps
(a branch, a commit, a door, a backup) never wait for a question.

Requirements discovery inside this lifecycle belongs to `spec-write`, whose grill mints falsifiable
facts bound to tests. Never route a goal given to this skill into a general brainstorming or
ideation skill instead — that substitutes an open question loop for a verifiable artifact and
strands the run before any stage produces evidence.

## 2. Route quality by risk

Load `quality-harness:quality-policy` by invoking it with the Skill tool, not by reading its file, and route by its risk table. It is the only copy: the tiers,
the reviewer each tier spawns, and the condition that picks a Codex route are read there, never
restated here, so they cannot drift apart.

Fan out by default: N agents at once, each with its own worktree and branch, one writer for its files.
Split at a real boundary (a package, a module, a file, a record) so parts share no state. There is no
wave barrier except a real Produces/Consumes edge on a contract; a task that consumes another codes against
the stated contract at once, and only the LANDING is ordered. A shared file is a rebase cost, never a reason
to wait: order the files so the overlap lands last. Do not use a reviewer panel for routine work.
The coordinator is the one writer of whatever joins the parts (the integration, a shared index, the
release) and the only landing writer.

## 3. Evidence before verdicts

Each agent proves only its own change: the touched packages once, plus the repository-wide root rules, plus one mutant when non-test code changed. The coordinator—not the reviewer—runs that command after the final edit; the full suite, race and browser tests run once, at the gate (Landing). Capture an immutable object:
final edit. Capture an immutable object:

```text
status: executed | unavailable
command: exact command, or empty
exitCode: integer, or null
summary: useful output or the concrete limitation
```

A nonzero command stops the chain. `unavailable` makes the result evidence-limited, never clean.
Guard against false green: confirm the check ran something and, for load-bearing custom gates,
that a relevant rejected fixture or mutation can make it fail — `/quality-harness:mutation-audit`
measures exactly that.
No mutant for a pure test change: the same tests passing, and relocked, is its proof.
Before a release that changes what a reader says about a corpus, one run from outside — another
session, another platform, a corpus this repository does not own, everything it printed pasted
back verbatim — is the check the suite cannot be: `/quality-harness:corpus-chaos` carries the
protocol for both the runner and the asker, and its Chaos section goes further, breaking a scratch
copy of the corpus on purpose from a seed the runner prints, so the round can be replayed.
For an explicit until-clean request, invoke `/quality-harness:review-ring` with this evidence. The workflow may make
one minimal fix and then returns `revalidation-required`; revalidate once, with the touched packages only,
never the full suite, and invoke the ring once more with that evidence. A material finding that remains or repeats without new
evidence goes to the coordinator: surface it, do not loop into speculative redesign.

## 4. Delegation contract

Every child prompt names:

- assigned role and owned scope;
- non-goals and prohibited side effects;
- repository paths and applicable project rules;
- expected output and executed evidence;
- for an implementer, the `execution` skill's "Read and edit in batches".
- its own worktree and branch, and the lane;
- a timeout on every wait, and long steps in the background.

Children are leaf roles unless explicitly assigned coordination. Reviewers are read-only. Fixers
touch only confirmed blocking findings. Explorers do not turn memories into tasks or edit another
project. The plugin's `SubagentStart` hook reinforces this compact contract automatically.

### Landing

When the children finish, the coordinator stacks the finished READY branches onto the release tip and runs
the pre-merge gate ONCE on the stacked tip, spread over hosts and cores. Each agent's branch does not repeat
it. A red landing is refused; a red WIP commit on a task branch is fine. Push and merge stay gated (§5).

## 5. Human gates and stopping conditions

Only these decisions inherently require the user:

1. Requirements accepted as Ready-for-ADR when a spec stage was needed.
2. A durable ADR accepted before execution.
3. Merge, push, deploy, migration execution, or another externally consequential action not already
   authorized.

Stop earlier for a missing business choice, authorization boundary, critical invariant, or the same
failed stage after three evidence-backed attempts. Do not manufacture a spec/ADR gate for a bounded
change.

Reversible (a branch, a door, a generation, a backup) goes without a question per step. A delete, a
production write outside an agreed plan, or anything a user will feel waits for a human's word.

A gate is a pause, not a handoff. The moment the user answers one — requirements accepted, ADR
marked Accepted, push authorized — resume the routed chain in the same turn and carry it to the
next gate or to completion. Nothing else in this lifecycle waits for a further instruction.

## 6. Completion proof

For READY and HOTFIX work, before reporting completion, check relevant reachability rungs (a PoC reports its proof and how it fails, and waits main):

1. Behavior exists and a check drives it.
2. Production wiring selects it.
3. Intended caller can discover contract/option.
4. Real usage can be observed, or absence of telemetry stated.

If output is a built/deployed artifact, verify the running artifact rather than the build log.
Write only reusable decisions and lessons back to the team-memory MCP the host provides, if any (say
so when there is none): project facts scoped to the project, cross-project craft kept apart.

## Completion report

Read and apply [completion proof](references/completion-proof.md) for READY and HOTFIX completion reports and explicit status requests. A PoC report is: result, proof run, how it fails, "waits main".

- Classification, frozen scope/non-goals, and risk tier.
- Stages run and why skipped stages were unnecessary.
- Exact verification commands, exit codes, and evidence limitations.
- The promise, what is deferred, and the answer to the question in `execution` "Return".
- Review result and confirmed remaining risk; no style-nit backlog.
- Commits created; never claim push/deploy unless observed.
