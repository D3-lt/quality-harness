# A.md: five QH skills read against our-rules.md

Read whole: docs/port/our-rules.md; plugin/skills/adr-execute/SKILL.md (444 L); adr-execute/references/lessons.md (225 L);
execution/SKILL.md (57 L); quality-policy/SKILL.md (65 L); codex-advise/SKILL.md (102 L). Kinds: contradicts / missing / agrees.
Section numbers are our-rules.md sections. Line numbers are the served line numbers of each file.

| file:line | says (short quote) | rule (our-rules section) | kind | proposed change (one line) |
|---|---|---|---|---|
| adr-execute/SKILL.md:17-21 | "Check these before starting ... run them" (lint, spec, context before any work) | 5 (PoC before ceremony) | contradicts | Preconditions bind the READY lane only; a PoC starts with the red test |
| adr-execute/SKILL.md:23-26 | "ADR exists ... Status is Accepted" | 5 (no accepted record for an idea not yet tried) | contradicts | PoC may run on a Draft; Accepted is required before READY |
| adr-execute/SKILL.md:66-69 | "Run adr-lint and paste the run" before the first task | 5 (lint after the record is corrected) | contradicts | Move adr-lint to the READY lane, after the correction |
| adr-execute/SKILL.md:70-72 | "run spec-verify --spec and paste the run" | 5 | contradicts | Run spec-verify in READY only |
| adr-execute/SKILL.md:76-82 | run adr-context on every Affected File before editing | 5 | contradicts | Keep the read, but as a READY-lane step; PoC reads the code it touches |
| adr-execute/SKILL.md:90-105 | "Scout every sibling task before executing any of them" | 6 (agents side by side, never after X) and 5 | contradicts | Scout only the task at hand and its Consumes; siblings are read when their wave starts |
| adr-execute/SKILL.md:112-128 | Verification Log: exit-0 adr-verify row is the completion evidence | 5 (no gate in the PoC lane) | contradicts | PoC writes no log; the row is a READY-lane requirement |
| adr-execute/SKILL.md:168-170 | "Run the project's required check at the scope the change needs" | 4 (no test while coding; one run at end) | missing | Add: no test runs while coding; the red run, then one final run at task end |
| adr-execute/SKILL.md:188-189 | "3. Implement ... Do not commit yet." | 4 (commit after every small step) | contradicts | Commit each small step (WIP allowed); gate the landing, not the WIP commit |
| adr-execute/SKILL.md:191-193 | "Prove each new test can fail ... neither is optional" | 4 (one mutant at end, only when non-test code changed) | contradicts | One mutant per task at the end; none for a pure test refactor |
| adr-execute/SKILL.md:216-221 | "--inverse ... --break-invariants ... runs it backwards" | 4 (one mutant; no extra runs) | contradicts | Keep as opt-in tools, not a step of every task |
| adr-execute/SKILL.md:254-267 | "Do this through the tool even when you are sure" (mutant per mechanism) | 4 | contradicts | The one end-of-task mutant covers the mechanism; no per-test mutant |
| adr-execute/SKILL.md:269-274 | "Ask of every new symbol: what line selects this" | 4 (budget) and 8 (class, not instance) | contradicts | Fold the selection question into the one mutant choice |
| adr-execute/SKILL.md:278-288 | a plain adr-verify after --mutant is "the SAME fence ... a second time" | 4 (no re-run) | agrees | Keep |
| adr-execute/SKILL.md:290 and 388 | "Iterate until it exits 0" and "rerun. Max 3 loops per task" | 4 (no rerun loops; a test name runs at most 3 times) | contradicts | Count runs per test name (red, green, final); a 4th stops and says why |
| adr-execute/SKILL.md:313-317 | done needs "a mutant killed entry" for acceptance recorded from 2026-08-22 | 4 (pure test refactor proves itself by passing tests) | contradicts | Require the killed entry only when non-test code changed |
| adr-execute/SKILL.md:318 | "5. Review & Sign-off: Run git diff" for every task | 5 (review only in READY lane) | missing | Add: the PoC lane ends at "waits main"; review belongs to READY |
| adr-execute/SKILL.md:319 | "Commit: Once validated and reviewed, commit" | 4 (commit after every small step) | contradicts | Commit per small step; final commit after the one run |
| adr-execute/SKILL.md:321-327 | "dispatch one general-purpose subagent to research + implement + validate" | 6 (one agent = one worktree = one branch) | missing | Each dispatched agent gets its own worktree and branch and is the sole writer of its files |
| adr-execute/SKILL.md:331-345 | Subagent Discipline: one stage per dispatch, structured return, read budget | 6 (one agent one writer) | agrees | Keep |
| adr-execute/SKILL.md:347-363 | "Audit the class ... Before recording a task done" | 8 ("twice is a class") | contradicts | Trigger the class sweep on the second occurrence of a defect class, not on every task |
| adr-execute/SKILL.md:365-371 | ">5 tasks: ... do not start the next wave until the current wave is fully committed" | 6 (never after X lands) | contradicts | Barrier only on real Produces/Consumes edges; other tasks run at once on their own branch |
| adr-execute/SKILL.md:372 | "implement and commit A before B, even if ... same wave" | 6 (shared file is a rebase cost, not a reason to wait) | contradicts | For a real contract, B codes against A's stated contract; order only the landing |
| adr-execute/SKILL.md:376-381 | "Never commit while a gate is red" | 4 (WIP commits fine) | contradicts | Forbid a red landing, not a red WIP commit |
| adr-execute/SKILL.md:405-424 | "Close the loop ... change the gate ... rule at the action" | 8 (the action refuses a repeated mistake) | agrees | Keep |
| adr-execute/SKILL.md:136-146 | adr-next computes state; "task files win" over the derived README | 6 (one writer of a shared index) | agrees | Keep |
| adr-execute/SKILL.md:437-444 | completion: "run spec-verify --implemented ... Paste the run" | 4 (one run per release candidate; no duplicate of the fence) | contradicts | Fold into the one end-of-task run; no second suite run at completion |
| adr-execute/references/lessons.md:41-46 | "re-run the review over your review fixes ... Lap 2 found 5 more P1" | quality-policy:58 (one fix, one re-review) and 4 | contradicts | Bounded review: one fix, one re-review; a third lap goes to the coordinator |
| adr-execute/references/lessons.md:63-66 | "which test would go red if I reverted it?" for each review fix | 4 (one mutant at end of task) | contradicts | One mutant per task; a review fix is covered by that mutant or its test |
| adr-execute/references/lessons.md:109-129 | "every gate verifies a command succeeded ... never proved one could FAIL" (origin of the mutant on every acceptance) | 4 (one mutant, not one per test) | contradicts | Keep the one mutant at task end; drop the per-test mandate this lesson created |
| adr-execute/references/lessons.md:163-171 | "a second plain adr-verify ... was 94 of 281 fence executions" | 4 (no re-measure) | agrees | Keep; this is the measured case for the budget |
| adr-execute/references/lessons.md:89-93 | a mutation harness whose edit silently no-ops reports a clean pass | 2 (guard) and 3 (fail-able tests) | agrees | Keep |
| adr-execute/references/lessons.md:132-154 | asserting a configured property is not a behaviour: drive the real flow | 3 (tests from real samples and real flow) | agrees | Keep |
| adr-execute/references/lessons.md:32-40 | enumerate the shapes the creation path can produce before writing tests | 3 (fixtures from the source) | agrees | Keep |
| adr-execute/references/lessons.md:47-56 | "Run the new unit alone first, then the regression suites, as two chained commands" | 4 (touched packages once) | contradicts | Run the touched packages once; the new-unit-only run is a red-step choice, not a second run |
| adr-execute/references/lessons.md:67-72 | nothing read the ADR Status; bind it to a check | 5 (no accepted record before the PoC) | contradicts | Bind Status to the READY lane only |
| adr-execute/references/lessons.md:73-76 | "inline tasks cannot produce a tool-written Verification Log ... split even a 2-task ADR" | 5 (PoC needs no task files) | contradicts | Split into task files only at READY |
| adr-execute/references/lessons.md:192-200 | name a literal test before the red run; a relock is weaker | 4 (red once) | agrees | Keep |
| adr-execute/references/lessons.md:212-218 | "Run mutate --stale after touching any line ... before the mutants" | 4 (no extra runs; one final run) | contradicts | Fold into the one end-of-task run |
| adr-execute/references/lessons.md:57-62 | a template is not compiled until rendered; gate that renders every one | 3 (real samples through a T) | agrees | Keep |
| execution/SKILL.md:13-15 | restate scope; "create the smallest meaningful failing test when useful" | 4 (red once); 5 (FIX lane) | agrees | Keep |
| execution/SKILL.md:17-18 | stop and return unresolved product or contract choices | 9 (irreversible stops) | agrees | Keep |
| execution/SKILL.md:23-31 | smallest root-cause change; no speculative feature; DRY and SOLID as diagnostics | quality kernel; 1-2 | agrees | Keep, and add the pure-T / wrapper / fixture shape (next row) |
| execution/SKILL.md:23-31 (whole section) | no word on pure T, wrapper for outside calls, fixture tests | 1, 2, 3 | missing | Add: the change is a pure T plus wrapped outside calls, tested by fixture files |
| execution/SKILL.md:33-41 | "Plan the reads as one read ... one mrw write plan" | 6 (one writer) and 4 (batched work) | agrees | Keep |
| execution/SKILL.md:42-48 | "Run the smallest project-owned command after the final edit" | 4 (one run at end) | agrees | Keep |
| execution/SKILL.md:42-48 (whole section) | no rule against test runs while coding; no per-name run budget | 4 | missing | Add the budget lines from our-rules section 4 |
| execution/SKILL.md:57 | "Do not commit, push ... unless the caller explicitly authorized it" | 4 (commit after every small step) | contradicts | Commit WIP per step on the task branch; push/merge stay gated |
| execution/SKILL.md:8-9 | leaf role; the SubagentStart hook gives the contract | 6 (one agent one writer) | agrees | Keep |
| quality-policy/SKILL.md:24 | "Require fresh executed evidence before claiming success" | 4 (an observed result is evidence once, never re-measured) | contradicts | Evidence = the one run at task end; no fresh re-run for its own sake |
| quality-policy/SKILL.md:29-34 (table) | tiers Small/Moderate/High/Open decision; no PoC or hotfix tier | 5 (lanes) | missing | Add PoC and HOTFIX rows; Small/Moderate gate only the READY lane |
| quality-policy/SKILL.md:31 | Small: "One writer; targeted check; inline scope/simplicity pass" | 4, 6 | agrees | Keep |
| quality-policy/SKILL.md:32 | Moderate: "one fresh-context reviewer" on every change | 5 (no review panel in PoC) | contradicts | Reviewer only in READY lane or on request |
| quality-policy/SKILL.md:33 | High includes "production infrastructure"; Codex host-review or quality-cycle before fix | 5 (HOTFIX: one reversible change, one probe at the door) | contradicts | HOTFIX: change behind a door, one probe, review the same day |
| quality-policy/SKILL.md:34 | Open decision: "/quality-harness:codex-advise first, then consensus" before code | 5 (PoC first, then correct the record) | contradicts | When two designs remain and a PoC is cheap, run the PoC before consensus |
| quality-policy/SKILL.md:36-37 | "Parallelize only independent research or file ownership that can be isolated" | 6 (split at a real boundary) | agrees | Keep |
| quality-policy/SKILL.md:41-49 | evidence contract: status executed or unavailable, exitCode, summary | 3 and 4 (evidence as a run, not a claim) | agrees | Keep |
| quality-policy/SKILL.md:51-52 | qh-check optional; "hooks do not demand a check" | 5 (no gate in PoC) | agrees | Keep |
| quality-policy/SKILL.md:56-59 | "Permit one fix and one re-review; repeated ... return to the coordinator" | 4 (bounded loops) | agrees | Keep; this is the rule adr-execute lessons.md:41-46 breaks |
| quality-policy/SKILL.md:61-65 | spawned agents are leaf roles; do not invoke work inside a child | 6 (one agent one writer) | agrees | Keep |
| quality-policy/SKILL.md:61-65 (whole section) | no worktree or branch per child agent | 6 | missing | Each child gets its own worktree and branch; the coordinator is the only writer of the integration |
| codex-advise/SKILL.md:76-77 | launch host-review.mjs with --effort; no background or wait rule | 6 (long step in background; waits bounded) | missing | Run the advisor with background execution; read its output when it returns |
| codex-advise/SKILL.md:41-42 | "kills the run at its budget"; "require exit zero plus non-empty output" | 6 (every wait bounded) | agrees | Keep |
| codex-advise/SKILL.md:55-68 | effort tiers high to ultra; no rule about when advice is skipped | 5 (PoC first), 9 (irreversible only) | missing | Add: no advisor in PoC or HOTFIX; xhigh or ultra only for an irreversible choice |
| codex-advise/SKILL.md:21-23 | read-only advisor, "never authorizes implementation" | 9 (irreversible stops) | agrees | Keep |
| codex-advise/SKILL.md:100-102 | "Advice does not end in APPROVE/REJECT. The coordinator compares" | 9 | agrees | Keep |

Summary (rows by kind, counted from the table above):
contradicts 33, missing 9, agrees 24 (total 66 rows).

Three most costly items (time lost per task; estimates, not measured here unless marked):
1. Per-test mutants, --inverse/--break-invariants, and "killed mutant" for every done task (adr-execute:191-274, 313-317; lessons:109-129, 63-66). Each task pays a clean fence plus one mutant fence per new test. Measured: lessons:163-171, 94 of 281 fence runs were duplicates. Estimate: 2 to 4 extra fence runs per task.
2. Ceremony before any PoC: Accepted status, adr-lint, spec-verify, adr-context, scouting all siblings, a Verification Log row, task files (adr-execute:17-26, 66-105, 112-128; lessons:67-76). Estimate: a PoC of minutes waits behind lint and a sibling read first.
3. Serial waves and commit-after-validate: barrier between waves, "commit once validated", "never commit while red" (adr-execute:319, 365-372, 376-381; execution:57). With N agents a wave waits for its slowest task. Estimate: wave length = slowest task.
