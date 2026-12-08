# proposal.md: change plan for the Quality Harness fork

Up: `docs/port/README.md`. Sources: `docs/port/our-rules.md` (the yardstick, cited as §n),
`docs/port/skills/A.md` ... `D.md` (skill reviews), `docs/port/skills/hooks.md` (hook review).
Row cites are `file:line` in `plugin/` (skills = `plugin/skills/`). All time and saving numbers are
ESTIMATES unless marked measured. Nothing here is applied yet.

## 1. Summary

- Today every change walks one heavy path: Accepted record, lint, spec-verify, scout of all siblings,
  review, a mutant per test, a full check per commit, an artifact pass at every turn end.
- The fork adds three lanes (FIX/PoC, READY, HOTFIX). Ceremony moves to READY. PoC ends "waits main".
- The test budget (§4) is written once in `quality-policy` and pointed to from every skill: no test
  runs while coding, commit per small step, at task end the touched packages plus root rules plus ONE
  mutant (only when non-test code changed), full suite once at the pre-merge gate.
- The artifact pass (re-lints the whole shared dirty list at every Stop, SubagentStop, TaskCompleted,
  PreCompact and commit) leaves the hooks and runs once on the stacked tip (hooks.md:25-28, 34, 41).
- `qh-check --commit` stops running the full check per commit (hooks.md:45, 52).
- N agents: one worktree, branch, writer each; one writer for each joined index; no wave barrier except a
  real Produces/Consumes edge; gate once on the stacked tip.
- ETL rule (section 4) joins `quality-policy` so every task is a pure T + wrapped outside calls + fixture.
- Counts from the reviews: A 66 rows (33 contradicts), B 46 (19), C 46 (17), D 47 rows (14 contradicts, my count)
  About 80 skill rows say "contradicts"; most collapse into 6 classes (section 6).
- Estimated saving per task (est., not measured): PoC task 20-40 min of ceremony removed; READY task 2-4
  fence runs saved (adr-execute lessons.md:163-171 measured 94 of 281 fence runs as duplicates);
  per commit one full check removed; per Stop one artifact pass removed (up to 300 s, artifact.go:23).
- Quality is kept: red test first, one mutant, lint, review and the gate all still run, in READY and at merge.

## 2. Lanes

Order of a new mechanism (§5): record + task DRAFT -> PoC -> correct the record to how it really works
-> lint -> ready. No Accepted record for an idea not yet tried (adr-write:100-169, adr-execute:23-26).

Lane choice goes first in `work/SKILL.md:47-58` class table (two new rows before A) and in
`quality-policy:29-34` (two new tier rows). Route by lane first, risk second (review/SKILL.md:10-16).

### 2.1 FIX / PoC lane (new skill text outline)

When: a bug, a spike, a new mechanism not yet shown to work, any change the user wants proven first.
Runs, in this order:
1. Draft record: Status Draft, the idea in words, one proof line ("what shows it works"), one failure line
   ("how it may fail"). One task file at most. No Proof map, no Mutation Log, no alternatives list.
2. Red test: a fixture case from a real sample through the T (§3). See it fail ONCE.
3. Smallest change. Commit after every small step on the task branch (WIP allowed).
4. Proof: the one run of the touched package, green. Then one probe of how it fails (the break case).
5. Correct the draft record to what really happens (what worked, what failed).
Skips: adr-lint, spec-verify, adr-context, sibling scout, cold review, review panel, Proof map, mutant,
mutation-audit, codex-advise, arch-lint, corpus-chaos, Verification Log, completion proof, postmortem
(unless material or the second member of one class).
Ends: report "PoC result: works / fails how; waits main". Never "done", never "Accepted".
Stops for a human only for an irreversible step (§9). Branch, commit, door: no asking.

### 2.2 READY lane (new skill text outline)

When: the user accepted the PoC result (the human gate "ADR accepted" of work/SKILL.md:126-141 sits here).
Runs: corrected record -> `adr-lint` once -> `spec-verify` once if a spec exists -> split into task files
(only if more than 3 tasks, adr-write:221-224) -> tasks run side by side (section 5) -> per task: the
touched packages once + root rules + ONE mutant if non-test code changed -> one review pass (one Sonnet
plus the Haiku angles per the review flow; reviewer takes the coordinator's evidence, review/SKILL.md:22-30)
-> one fix, one revalidation (quality-policy:56-59) -> Verification Log row -> commit.
Skips: per-test mutants, `--inverse`, `--break-invariants` (opt-in only), repeated review laps, the second
plain `adr-verify`, a re-run of the suite at completion (adr-execute:437-444).
Ends: "ready for gate": the branch goes to the landing step (section 5), the gate runs once on the stacked tip.
"done" is written only after the gate row.

### 2.3 HOTFIX lane (new skill text outline)

When: production is broken now.
Runs: the smallest reversible change behind a door (blue/green, a switch back in one step); one probe at
the door; the same-day follow-up: red fixture case, short postmortem (symptom, cause, fix, lesson, gate),
then the change enters READY like any other.
Skips: record before code, lint, spec, review panel, codex-review per commit, corpus-chaos, the release
gate for this commit (codex-review:139-147 gets a same-day review row instead), full suite.
Ends: "live, probed at the door; follow-up due today". Never skips the door or the rollback step.

## 3. Test budget in the harness

Rule (§4): red once; no test runs while coding; commit per small step; at task end touched packages +
repo-wide root rules + ONE mutant when non-test code changed; a test name runs at most 3 times (red, green,
final), a 4th stops and says why; no -count>1, no reruns; full suite, race, browser once at the gate.
Where it is written: ONE block in `quality-policy` (new section, ~8 lines); every other skill points at it.

| where runs today (file:line) | what runs | moves to |
|---|---|---|
| adr-execute:17-21, 66-72 | adr-lint, spec-verify before the first task | READY lane, once, after record correction |
| adr-execute:76-82 | adr-context on every Affected File before editing | READY, as a read step; PoC reads what it touches |
| adr-execute:168-170 | "project's required check at the scope the change needs" | task end, touched packages, once |
| adr-execute:188-193, 254-267 | mutant per new test, "neither optional" | ONE mutant at task end, only if non-test code changed |
| adr-execute:216-221 | `--inverse`, `--break-invariants` | opt-in tool, removed from the default step |
| adr-execute:290, 388 | "iterate until exit 0", "max 3 loops" | per-name run count (red, green, final) |
| adr-execute:313-317 | done needs "mutant killed" entry for every task | required only when non-test code changed |
| adr-execute:437-444 | spec-verify --implemented at completion (a second suite run) | folded into the task-end run; removed |
| adr-execute lessons.md:47-56, 212-218 | new unit alone, then regression; `mutate --stale` before mutants | one touched-package run; `--stale` folded in |
| adr-execute lessons.md:41-46 | re-run review over review fixes, Lap 2, Lap 3 | one fix, one revalidation; third lap to coordinator |
| adr-write:145-146, 171-174, 183 | adr-lint at authoring; Mutation Log needs `mutant killed` before done | lint at READY; mutant only for non-test change |
| adr-write:147-152 | cold read-only review before presenting | READY only |
| spec-write:90-94 | `spec-verify --draft` ends the grill | READY only |
| mutation-audit:3, 110-115, 117-129, 212-215, 236-237, 260-262 | any-passing-run trigger, repeat runs, campaign, extra coverage run | explicit request or non-test change only; one run per variant; coverage from the gate run |
| review:23-30, 73-74, 117-121 | reviewer runs tests; reruns 1-2-3; until-clean loop | reviewer takes the coordinator's evidence; fix reruns its own pass once |
| arch-write:71-77, 80-84, 86-99, 101-106 | arch-lint + Gate command at authoring; red proof per check; audit runs every cell; re-run after each structural ADR | arch-lint at READY; one red proof per document; audit reads cells; Gate command once at the gate |
| corpus-chaos:135, 148-152 | determinism by a second run; ~30 min of perturbations | golden output file; one run per perturbation |
| work:107-110 | review-ring: one fix, "rerun the command" | one fix, one revalidation of touched packages |
| codex-review:109-111 | focused tests and lint before the verdict | reuse the executed result of the same SHA |
| adr-retire:70-79 | adr-retire-check, adr-debt, lint every ADR per record | once per batch |
| hooks: artifact pass (hooks.md:41) | whole dirty list linted at Stop, SubagentStop, TaskCompleted, PreCompact, commit | pre-merge gate on the stacked tip, once |
| hooks: lock drift (hooks.md:42) | repo-wide `git grep` + self-exec per owning task, inside the artifact pass | gate only; the one scan builds an in-memory model (§7) |
| hooks: `qh-check --commit` (hooks.md:45, plugin/bin/qh-check:43-50) | full check per commit when no fastCheck | per commit: fastCheck or nothing; full check at the gate |
| hooks: PostToolUse per-file gate and syntax (hooks.md:30-31) | one-file lint, one-file syntax | stays (cheap, one file) |

A mutant runs only when non-test code changed. A pure test refactor proves itself by the same tests passing
and relocked (§4, lesson mutant-on-test-refactor). The doc and test-only task pays no mutant.

## 4. ETL rule: text to add to `quality-policy` (<= 25 lines)

```
## Shape of the code (ETL)
- Think in pipes: read a queue, transform (T), write a queue. A T is pure: one value in, one value out,
  no clock, no env, no file, no network, no store, no random.
- Everything outside (files, git, env, time, processes, network, stdin, random) is reached only through a
  wrapper: one interface with a Real and a Fake, passed in like a clock. Never call it directly.
- Two parts of unlike shape never call each other: put a translator between them, T1(T3(T2())). A new
  need is usually one more step between two unchanged parts.
- An exported function takes one input struct and returns one output struct (+ error). A new need adds a
  field; the zero value is the default; callers do not break. Small private helpers keep plain arguments.
- Nothing eats its own output: a step does not write into its own input or call itself to go again.
  Repetition is an outside loop that feeds the step.
- A unit test is a fixture through a T: input file -> T -> expected file. Fixtures are samples taken from
  the real source or pipeline, never invented. Milliseconds, offline, same answer every run and host.
- Every queue between two Ts can be written out as a file. "What does step X receive" is answered by
  piping a fixture through the Ts and reading the files, not by reading code.
- A bug found live becomes a red fixture case first; then the fix; the case stays.
- A test that needs sleep, a real port, real env or a real store is a missing wrapper. Add the wrapper,
  do not rerun until green.
- Guard: a check counts direct outside calls and exported functions with more than two parameters;
  target 0.
```
Where it is read: `execution` (new section after 23-31), `adr-write` task fields (adr-write:169, add
"outside calls: port + Fake named" and "fixture: input -> T -> expected"), `review` test-quality pass
(review:104-115, ask for the Real/Fake port and the guard, not only for fewer mocks), `mutation-audit`
class list (mutation-audit:76-96, add "outside call not behind a port").

## 5. N agents in parallel

| what breaks today (cite) | change |
|---|---|
| Shared dirty list: every session's turn end gates the whole shared worktree, N sessions gate the same files N times (hooks.md:25, 27, 54; artifact.go:248, 560) | one agent = one worktree = one branch; the artifact pass leaves the turn hooks; the gate lints the stacked tip once |
| Whole-corpus lint per Stop, up to 300 s per pass (artifact.go:23; hooks.md:50) | per-edit one-file gate stays; whole-corpus lint only at gate and READY |
| Lock drift: repo-wide `git grep` plus a self-exec per owning task per commit (hooks.md:42, 51) | moved into the gate; built once from an in-memory model |
| Serial waves: ">5 tasks ... do not start the next wave until the current wave is fully committed" (adr-execute:365-367) | barrier only on a real Produces/Consumes edge; other tasks start at once on their own branch |
| "implement and commit A before B" (adr-execute:372); adr-write:202 "A must complete before B" | B codes against A's stated contract; only the LANDING is ordered; shared files are a rebase cost |
| "Never commit while a gate is red" (adr-execute:376-381); "Do not commit yet" (adr-execute:188-189); "do not commit" (execution:57, adr-write:153, postmortem:122) | commit WIP on the task branch always; forbid a red LANDING, not a red WIP commit; push and merge stay gated |
| Scout every sibling task before executing any (adr-execute:90-105) | scout only the task and its Consumes; siblings when their own wave starts |
| `tasks/README.md` and `BACKLOG.md` and postmortem index written by every agent (adr-write:118-119, adr-retire:30-32, 63-66, postmortem:25-31) | agents write only their own file; ONE landing writer merges the index |
| mutation-audit "One runner at a time, via a pid lock" (mutation-audit:319-325) | lock scoped to the worktree path |
| No worktree or branch per child in work, quality-policy, adr-execute (work:83-84, quality-policy:61-65, adr-execute:321-327) | state it: each child gets its own worktree and branch; coordinator is the only landing writer |
| "Do not fan out tightly coupled implementation" (work:83-84) | split by file or package boundary; coupling is solved by ordering the landing |
| No landing step; each agent's branch repeats the gate (work/SKILL.md whole, D.md) | add landing stage: coordinator stacks finished branches, runs the gate once on the tip, spread over hosts |
| No bounded wait or background rule (work whole, codex-advise:76-77) | one line in the delegation contract: timeouts on every wait, long steps in background |
| branch-state cache write race, session log lock unverified (hooks.md:22, 24) | not verified; to check before claiming a fix (open item) |

## 6. Per-skill change list

Grouped by skill. Contradicts first, then missing, then keep. "change" = one line.

### adr-execute (A.md)
Contradicts, change:
- :17-26 preconditions bind READY only; PoC runs on a Draft.
- :66-72 adr-lint, spec-verify move to READY.
- :76-82 adr-context becomes a READY read step.
- :90-105 scout only the current task and its Consumes.
- :112-128 Verification Log row is a READY requirement.
- :188-189, :319 commit each small step; final commit after the one run.
- :191-193, :254-267, :269-274 ONE mutant at task end; fold "which line selects this" into the mutant choice.
- :216-221 `--inverse` and `--break-invariants` become opt-in.
- :290, :388 count runs per test name.
- :313-317 killed entry only when non-test code changed.
- :347-363 class sweep on the second occurrence of a class.
- :365-372 barrier only on a real edge; B codes against A's contract.
- :376-381 forbid a red landing.
- :437-444 completion is folded into the one run.
- lessons.md:41-46, 63-66, 67-76, 109-129, 47-56, 212-218: see section 3 (one lap, one mutant, Status binds READY, split at READY).
Missing: :168-170 add the budget; :318 add "PoC ends waits main"; :321-327 worktree per child.
Keep: :278-288, :331-345, :136-146, :405-424, lessons.md:163-171, 89-93, 132-154, 32-40, 192-200, 57-62.

### execution (A.md)
Change: :57 commit WIP per step (push/merge gated). Missing: :23-31 add the ETL shape (section 4); :42-48
add the budget lines. Keep: :13-15, :17-18, :23-31 base, :33-41, :42-48, :8-9.

### quality-policy (A.md)
Change: :24 evidence = the one run at task end; :32 reviewer only in READY or on request; :33 HOTFIX row
(change behind a door, one probe, review same day); :34 PoC before consensus when a PoC is cheap.
Missing: :29-34 add PoC and HOTFIX tier rows; add the test budget block (section 3) and ETL block
(section 4); :61-65 worktree per child. Keep: :31, :36-37, :41-49, :51-52, :56-59, :61-65.

### codex-advise (A.md)
Missing: :76-77 run in background; :55-68 no advisor in PoC or HOTFIX, xhigh/ultra only for an irreversible
choice. Keep: :41-42, :21-23, :100-102.

### adr-write (C.md)
Change: :145-146 lint at READY; :147-152 cold review at READY; :153 commit the draft on the task branch;
:156-169 full template only at READY (PoC record = Draft + proof line); :171-174 mutant only for non-test
change; :176-183 Proof map at READY; :202 edge only for a true contract dependency; :221-224 small change
= one task file; lessons.md:88-92 small work gets "a cheap evidence line" not the full chain.
Missing: :100-119 add the PoC step between draft and lint; :169 add task fields (wrapper, fixture); :118-119
README written by the landing step.
Keep: :80-98, :49-67, :23-47, :184 (count the red run once), :233, lessons.md:44-54, 56-72, 74-86, 24-42, 8-9, 94-97.

### spec-write (C.md)
Change: :13-16 a spec only when behaviour is undecided and a PoC cannot decide it; :90-94 spec-verify at
READY; :118-121 red stubs only for facts the PoC must prove; :125-127 stop only at acceptance; :162 hotfix:
one fact at most, no spec file. Missing: :72-74 Stage 0 scouting one scout per area in parallel.
Keep: :164, :166-176, :142-152.

### corpus-chaos (C.md)
Change: :135 golden output file; :148-152 one run per perturbation; :162-165 probe the stacked tip once.
Missing: :10-12 say it is the RC-only real-corpus lane; :92-94 hotfix skips chaos. Keep: :26-35, :111-128,
:99-105, :190-194, :187-189, :86-90, :32-35, :201-202.

### mutation-audit (B.md)
Change: :3 trigger on explicit request or non-test change; :110-115 one red, one green; :117-129 one replay
per revision; :212-215 campaign is opt-in; :236-237 prove the narrowed run inside the one mutant run;
:260-262 coverage from the gate run. Missing: :24-26 PoC and HOTFIX never run it; :76-96 add the
unwrapped-outside-call class; :319-325 lock per worktree. Keep: :217-222, :199-202, :326-332, :38-50, :136-195, :340-345.

### review (B.md)
Change: :22-30 take the coordinator's evidence; :27 Acceptance command only in READY; :73-74, :83, :101-102
fix reruns its own pass once; :117-121 one pass plus one fix, no until-clean loop; :123-131 5 Whys only for
a record or gate change; :104-115 exempt a pure test refactor; performance-mode:6-27 use the gate's
measurement. Missing: :10-16 route by lane first; :114 ask for Real/Fake. Keep: :113, :106-109, :15-19, :85-92, security-mode:24-30.

### operating (B.md)
Change: :79-83 act on advice in READY; a PoC lists advice and moves on. Missing: :17-19 print the gate's wall
time in qh-doctor. Keep: :13-19, :29-44, :71-77, :94-100.

### arch-write (B.md)
Change: :60-67 record the check as deferred in a PoC; :71-77 arch-lint at READY; :80-84 one red proof per
document; :86-99 audit by reading cells; :101-106 re-run at the gate once. Missing: :40-58 grill after the
PoC works; :34-36 coordinator is the only writer of architecture.md. Keep: :34-36, :55, :108-114, :51, :111.

### work (D.md)
Change: :52 bug row routes to FIX/PoC; :55, :68 draft + PoC before adr-write, Accepted after; :83-84
split by boundary; :107-110 one fix, one revalidation; :145-150, :160-164 completion proof for READY and
HOTFIX only. Missing: :47-58 add FIX/PoC and HOTFIX rows, split class E; :64-70 PoC chain may end "waits
main"; :83-84 worktree per child; :88-101 test budget; add landing stage, bounded-wait line, classify
question (T with fixture, or outside call needing a wrapper). Keep: :84, :88-89 (say "touched packages"),
:99-101 (add "no mutant for a pure test change"), :122-124, :126-141 (add the reversible list).

### codex-review (D.md)
Change: :56-57 review per commit only at READY; :120-124, :149-163 effort follows the lane, no second run
of the same range; :139-147 hotfix exempt with a same-day review row, gate reads the tip once; :168-172
per agent its own diff only. Missing: :186-190 rubric line: tests are fixtures through a T. Keep: :109-111
(reuse same-SHA result), :39-41, :42-43, :18-19, :46-47, :194-196.

### postmortem (D.md)
Change: :111-113 one postmortem per CLASS with member list and count; :37-93 short form for HOTFIX;
:122 commit on the branch without asking. Missing: :88-92 lesson names the gate that refuses it (or "none
yet"); :76-84 Fix names the fixture case that stays; :25-31 one index writer. Keep: :10-23 (add "second
member of one class"), :117-120.

### adr-retire (D.md)
Change: :70-79 lint once per batch; :120 drop "commit" from the prohibition. Missing: :63-66 and :30-32 one
writer merges README and BACKLOG; :41-44 adr-state once per batch. Keep: :81-97, :97, :111-117, :19-21.

Spot check of the reviews (done for this plan): rows adr-execute:188-189, :319, :365-367, :372, :376-377;
adr-write:145-146, :153, :171-172, :202; review:117-121; work:52, :83-84; execution:57; quality-policy:32-33;
postmortem:111-113, :122; hooks.json:147-199 (PostToolUse matchers, mrw entry at :185-186);
plugin/bin/qh-check:43-50 all match the cited text. No row dropped or fixed as wrong. Not re-verified:
hooks.md Go-code cites (artifact.go, lifecycle.go, publish.go); they are taken from the hook review.

## 7. Hooks (hooks.md)

| hook entry | verdict | note |
|---|---|---|
| SessionStart standing text + git hook probe | keep | cheap (hooks.md:21) |
| SessionStart / UserPromptSubmit branch-state (cached 120 s) | keep | per git dir cache; write race unverified (hooks.md:22) |
| SubagentStart contract | keep | add "one worktree, one branch" line to the contract text |
| SubagentStop completion text | keep text; DROP artifact pass | pass moves to the gate (hooks.md:25) |
| TaskCompleted | keep text; DROP artifact pass | same |
| Stop | keep completion text; DROP artifact pass | same (hooks.md:27) |
| PreToolUse reviewer guard (publish.go:205-211) | keep | read-only roles |
| PreToolUse ledger write refusal (publish.go:214-223) | keep | write-once rule, sound for N agents |
| PreToolUse edit decision context (publish.go:224-228) | keep | advisory |
| PreToolUse commit/push artifact pass (publish.go:233-234) | MOVE to gate | one pass on the stacked tip |
| PreToolUse Skill record | keep | |
| PostToolUse facts gate, one file | keep | per edit, cheap (hooks.md:30) |
| PostToolUse syntax check | keep | |
| PostToolUse session log record | keep; check log read size | reads whole log each call (hooks.md:32) |
| PostToolUse mcp__mrw__mrw_write | CHANGE | add the mrw matcher to the facts and syntax entry (hooks.json:147-184); else an mrw edit gets no per-file gate |
| PreCompact | keep state note; DROP artifact pass | a compaction is not a gate (hooks.md:34) |
| SessionEnd row | keep | append only |
| `qh-check --commit` (not a hook; qh-check:43-50) | CHANGE | per commit: fastCheck or nothing; full check once at the gate |
| lock drift scan | MOVE to gate | one scan, in memory |

Also: the gate (new, one writer) runs artifact pass + lock drift + full check once on the stacked tip,
spread over hosts (§6, §7). Its output is reproducible and a golden file proves the port changed nothing.

## 8. Open questions — all five recommendations adopted as written

1. Where does the pre-merge gate live? Recommend: one script in `plugin/scripts/` that the landing step
   calls (stack branches, run artifact pass + lock drift + qh-check full once). It reuses the existing
   facts gates, no new engine. Alternative: leave the artifact pass in the hooks but run it only for the
   commit session. Not recommended: still N repeats.
2. Is the lane chosen by the coordinator or by a flag on the task? Recommend: the coordinator writes the
   lane in the first line of the task file; PoC is the default for any bug or new mechanism.
3. May a PoC commit land on main-bound branches? Recommend: PoC commits stay on the task branch and
   never reach the gate; only READY enters the landing step.
4. Do the HOTFIX same-day follow-ups need a hard check? Recommend: a ledger row "followup due" written at
   hotfix time and read by the gate; without it, the lane is only a note (rule 8: the action refuses).
5. Is the Haiku review panel part of the harness or of the project? Recommend: project; the harness
   ships "one fresh reviewer per READY change" (quality-policy:32) and projects add angles.
