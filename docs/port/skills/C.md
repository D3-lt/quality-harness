# C.md — the four skills checked against our-rules.md

Up: `docs/port/README.md`. Yardstick: `docs/port/our-rules.md` (sections 1-9). Scope: `plugin/skills/adr-write/SKILL.md`,
`plugin/skills/adr-write/references/lessons.md`, `plugin/skills/corpus-chaos/SKILL.md`, `plugin/skills/spec-write/SKILL.md`.
Read whole, at sha of the working tree. Kinds: contradicts / missing / agrees. Time costs are estimates, not measured.

| file:line | says (short quote) | rule (our-rules section) | kind | proposed change (one line) |
|---|---|---|---|---|
| adr-write/SKILL.md:100-119 | "Draft the ADR as `Proposed`... Create `tasks/README.md` plus one task file" | §5 order: record DRAFT -> PoC -> correct record -> lint | missing | add a PoC step between draft and lint; the skill has none |
| adr-write/SKILL.md:145-146 | "Run `adr-lint <adr.md>`... Exit 0 is the authoring gate" | §5 lint belongs to READY lane, not the PoC | contradicts | run lint at READY only; PoC lane gets a red test and a proof line |
| adr-write/SKILL.md:147-152 | "run one cold read-only review before presenting it" (split tasks, security, contracts) | §5 no review panel before PoC | contradicts | move the cold review to the READY lane |
| adr-write/SKILL.md:153 | "Stop for user review/acceptance; do not commit." | §4 commit after every small step; §9 reversible goes without asking | contradicts | commit the draft on a task branch; stop only at acceptance |
| adr-write/SKILL.md:156-169 | "Include every template section... Include at least one alternative" | §5 no accepted record for an idea not yet tried | contradicts | full record demanded only in READY lane; PoC record = Draft with the idea and its proof line |
| adr-write/SKILL.md:169 | "Each task needs: Goal, Affected Files, ... Tests, Invariants, Risks" (no wrapper field) | §2 outside calls behind Real/Fake; §3 fixture test | missing | add task fields: "outside calls: port + Fake named", "fixture: input -> T -> expected" |
| adr-write/SKILL.md:171-174 | "Each task file carries a `## Mutation Log`... `adr-lint` requires a `mutant killed` entry before a task can be `done`" | §4 one mutant at end, only when non-test code changed; §5 PoC has no mutant | contradicts | mutant required once per task at the end, only when non-test code changed; not for test-only or doc tasks |
| adr-write/SKILL.md:176-183 | "Every new task retains `**Proof map:** v1`... `[S<n>]`... exact header" | §5 ceremony waits until the idea works | contradicts | Proof map written in READY lane; PoC keeps one red test line |
| adr-write/SKILL.md:184 | "Ordered Steps start with the failing test (TDD red)" | §4 red once | agrees | keep; ensure the red run is counted once in the 3-run budget |
| adr-write/SKILL.md:202 | "If task A's `Produces` matches task B's `Consumes`, A must complete before B regardless of grouping" | §6 never "after X lands"; shared file is a rebase cost | contradicts | keep the edge only for a true data/contract dependency; shared files ordered last and rebased, never waited on |
| adr-write/SKILL.md:221-224 | "≤3 tasks: `tasks/` directory... the only shape the evidence chain can cover" | §5 small change gets small ceremony | contradicts | small change: one task file, the same exit line, no index README |
| adr-write/SKILL.md:118-119 | "README is a derived index" (tasks/README.md, written per task) | §6 one writer of every joined file | missing | README written by the one landing step; agents write only their own task file |
| adr-write/SKILL.md:80-98 | "These reads are independent... issue them in ONE call" | §4 fewer rounds; §6 parallel | agrees | keep |
| adr-write/SKILL.md:49-67 | "Audit the class, not the instance... enumerate it with a command... record the command and the count" | §8 class, never the instance | agrees | keep |
| adr-write/SKILL.md:23-47 | "Before drafting — check what your decision invalidates" (memory recall, adr-context graveyard) | §8 class; lessons 2026-08-20 | agrees | keep |
| adr-write/SKILL.md:233 | "`Ready for ... adr-execute` only after user marks the ADR `Accepted`" | §5 READY lane follows an accepted PoC | agrees | keep; the PoC lane it skips is row 1 |
| adr-write/references/lessons.md:88-92 | "2026-08-26 — this skill routed small work around the evidence chain" | §5 small change lane | contradicts | the lesson's fix added ceremony to small work; amend to "a cheap evidence line (exit line, one mutant if code changed)" |
| adr-write/references/lessons.md:44-54 | "an ADR built on a design comparison must record what tried to kill it" | §5 PoC shows how it fails | agrees | keep |
| adr-write/references/lessons.md:56-72 | "a review finding is a hypothesis"; "an empty reviewer response is a FAILED review" | §8; §3 real proof | agrees | keep |
| adr-write/references/lessons.md:74-86 | "fix the instance, then audit the class by RUNNING it" | §8 class, fixed once, count reported | agrees | keep |
| adr-write/references/lessons.md:24-42 | "a permanent entry names whether it is a chosen boundary or a factual premise" | §5 correct the record to what really works | agrees | keep |
| adr-write/references/lessons.md:8-9 | "an acceptance filter matching nothing exits 0" | §4 red once; §3 deterministic | agrees | keep |
| adr-write/references/lessons.md:94-97 | "the cost a user notices is the round trips" | §4 test budget spirit; §6 parallel | agrees | keep |
| spec-write/SKILL.md:13-16 | "The most expensive failure is building the wrong thing well"; chain spec -> adr -> execute | §5 order: draft -> PoC -> correct record | contradicts | spec is needed only when behaviour is undecided and a PoC cannot decide it; the PoC may be the spec |
| spec-write/SKILL.md:72-74 | "One question per message. Never batch topics." | §6 N agents; §1 scouting fans out | missing | scouting (Stage 0) runs one scout per area in parallel; the human grill stays one stream |
| spec-write/SKILL.md:90-94 | "The grill ends mechanically: run `spec-verify --draft` and paste the output" | §5 no gate before PoC | contradicts | run spec-verify at READY only |
| spec-write/SKILL.md:118-121 | "commit a collectable test stub... failing is fine... flip the tag to @spec" for every @draft fact | §5 PoC: one red test; §4 red once | contradicts | bind red tests only for facts the PoC must prove |
| spec-write/SKILL.md:125-127 | "Save ... Stop for user review." | §9 reversible goes without asking | contradicts | ask only at acceptance (irreversible) |
| spec-write/SKILL.md:162 | "User is in a hurry — skip the grill: The grill is the shortcut." | §5 HOTFIX lane must be fast | contradicts | hotfix lane: one fact at most, no spec file |
| spec-write/SKILL.md:164 | "spec-verify is too strict here... Fix the spec, not the gate." | §8 gate at the action | agrees | keep |
| spec-write/SKILL.md:166-176 | "red tests belong on their OWN branch until the ADR turns them green" | §6 one agent = one branch | agrees | keep |
| spec-write/SKILL.md:142-152 | "every behavioral decision MUST bind to a test ID" | §3 tests from real samples | agrees | keep |
| corpus-chaos/SKILL.md:10-12 | "readers in this plugin... run as processes over a real repository" | §3 unit = fixture through T; real corpus is last probe | missing | state this skill is the RC-only real-corpus lane; unit fixtures come first |
| corpus-chaos/SKILL.md:26-35 | "Run the probe once... from a plugin checkout at the release-candidate sha" | §4 once per RC; §6 gate once on stacked tip | agrees | keep |
| corpus-chaos/SKILL.md:111-128 | each perturbation run under `timeout 120` (gtimeout -s KILL) | §6 every wait bounded | agrees | keep |
| corpus-chaos/SKILL.md:135 | "a different answer from the same seed and the same copy" (checked by re-running) | §4 no rerun loops; §7 golden file | contradicts | check determinism once against a golden output file, not by a second run |
| corpus-chaos/SKILL.md:148-152 | "Stay bounded... about 30 minutes" over 7+ perturbations and 2 abominations | §4 no burners; test budget | contradicts | one run per perturbation, counted in the report; no reruns |
| corpus-chaos/SKILL.md:162-165 | "Ask when the batch's fixes are in, the release candidate is pushed, and... CI run is green" | §6 never "after X lands" | contradicts | runners probe the stacked tip once; no per-batch waiting |
| corpus-chaos/SKILL.md:92-94 | whole Chaos section, no lighter path | §5 HOTFIX lane | missing | hotfix: skip chaos; one probe after the door, chaos on the next RC |
| corpus-chaos/SKILL.md:99-105 | "Only ever a scratch copy" (`git clone --no-local`) | §2 wrap outside; §6 one worktree per agent | agrees | keep |
| corpus-chaos/SKILL.md:190-194 | "A confirmed finding changes... the expected.json fixture" | §3 a live bug becomes a red fixture, then stays | agrees | keep |
| corpus-chaos/SKILL.md:187-189 | "Every finding is a lead. Confirm it against source before acting" | §8 class; lessons 2026-08-20 | agrees | keep |
| corpus-chaos/SKILL.md:86-90 | "Edit, commit and push nothing in the probed repository" | §9 irreversible stops | agrees | keep |
| corpus-chaos/SKILL.md:32-35 | `--sweep` only with the corpus owner's approval | §9 outside write waits for a human | agrees | keep |
| corpus-chaos/SKILL.md:201-202 | "replaces neither the test suite nor a different-lineage review" | §3 suite is the floor; §5 review lane | agrees | keep |
| all four (no line) | no test-budget line in any of the four files | §4 test budget (red once, 3 runs per name, no reruns) | missing | add one shared line to adr-write and spec-write (the TDD steps); reference §4 from the others |

## The 3 most costly items (estimates, not measured)

1. Record-first ceremony before any PoC (adr-write:100-183, spec-write:90-121). Lint, judge, cold review, Proof map and red stubs are paid before the idea is proven; when the PoC kills it, the record is rewritten. Estimate: one full record cycle per mechanism, plus a rework cycle for each killed idea.
2. Mutant and "done" gating on every task (adr-write:171-174, 183). Each task, including test-only and doc tasks, pays a mutant run; §4 wants one at the end, only when non-test code changed. Estimate: N tasks x one mutant run, serial.
3. Serial ordering across agents: the contract "A before B" edge (adr-write:202), "fixes in before probing" (corpus-chaos:164-165), and one-question grill (spec-write:72-74). Estimate: each batch waits on its slowest member; with N agents this serialises the run.

Counts: 46 rows. contradicts 17, missing 7, agrees 22.
