# D.md: the four skills checked against our-rules.md

Yardstick: `docs/port/our-rules.md` (sections 1-9). Read whole: our-rules.md, work/SKILL.md (+ references/completion-proof.md), codex-review/SKILL.md, postmortem/SKILL.md, adr-retire/SKILL.md. Not walked: `quality-policy`, `execution`, `review-ring`, `mutation-audit`, `adr-execute` (named by these skills, bodies not read); `scripts/work-next.mjs`, `host-review.mjs`, `adr-state.mjs` (behaviour taken from the SKILL text only).

Line numbers are the SKILL.md files as served (sha in mrw read: work 8ec35cea, codex-review bc694a14, postmortem 6462c2ce, adr-retire 614d00f5).

| file:line | says (short quote) | rule (our-rules section) | kind | proposed change |
|---|---|---|---|---|
| work/SKILL.md:52 | "A bug: systematic debugging -> execution -> risk-routed review -> postmortem" | 5 FIX/PoC lane: no review panel, no mutant, no gate | contradicts | Add a FIX/PoC row: red test, smallest change, proof; ends "waits main"; review only at READY |
| work/SKILL.md:47-58 | class table A-F, N; no PoC or HOTFIX row | 5 lanes (FIX/PoC, READY, HOTFIX) | missing | Add two rows before A: FIX/PoC and HOTFIX (smallest reversible change behind a door, one probe, record the same day) |
| work/SKILL.md:55 and 68 | "D: arch-write -> adr-write -> user Accepted gate -> adr-execute" | 5 order: record DRAFT -> PoC -> correct record -> lint -> ready | contradicts | Insert "draft + PoC" before adr-write; Accepted gate only after the PoC has shown how it works |
| work/SKILL.md:64-70 | "invoke the routed skill in the same turn ... only pauses are the three gates" | 5 "Ends waits main, never done"; 9 reversible goes without asking | missing | Allow a PoC chain to end in "waits main" with no gate; name reversible steps (branch, commit, door) as no-ask |
| work/SKILL.md:83-84 | "Do not fan out tightly coupled implementation" | 6 split at a real boundary; "never after X lands" | contradicts | Replace with: split by file/package boundary; a shared file is ordered last and rebased once, not waited on |
| work/SKILL.md:84 | "One writer owns any shared file." | 6 one writer of joined parts | agrees | Name the landing writer (who stacks branches) as a role, not only file ownership |
| work/SKILL.md:83-84 | no worktree or branch per agent | 6 one agent = one worktree = one branch | missing | State: each child gets its own worktree and branch; the coordinator is the only landing writer |
| work/SKILL.md:88-89 | "runs the smallest repository-owned acceptance command after the final edit" | 4 touched packages + root rules + one mutant, once | agrees | Keep; say "touched packages" explicitly, not "smallest" alone |
| work/SKILL.md:88-101 | no test budget anywhere (no red/green/final cap, no ban on runs while coding) | 4 test budget | missing | Add: no test run while coding; a test name runs at most 3 times per task; 4th = stop |
| work/SKILL.md:99-101 | mutation-audit for "load-bearing custom gates" | 4 one mutant only when non-test code changed; test-only refactor needs no mutant | agrees | Add the clause: no mutant for a pure test change |
| work/SKILL.md:107-110 | review-ring: "one minimal fix ... rerun the command ... invoke the ring once more" | 4 no rerun loops; a check after each step | contradicts | Cap at one fix and one revalidation, rerun only the touched packages, never the full suite |
| work/SKILL.md:35-43 | ground step: read catalog, ADRs, code and tests, then classify | 1-3 pure T, wrappers, fixture tests | missing | Add a classify question: is the change a T with a fixture, or does it touch an outside call that needs a wrapper |
| work/SKILL.md (whole) | no mention of wrappers, fixtures, pure logic, or a red fixture case | 2, 3 | missing | One line in classify and in execution handoff: a bug becomes a red fixture case that stays |
| work/SKILL.md:145-150, 160-164 | "Before reporting completion, check ... reachability rungs"; completion report lists stages, review result | 5 PoC "waits main", not done | contradicts | Apply the completion proof to READY and HOTFIX only; PoC reports the proof and the failure mode |
| work/SKILL.md (whole) | no landing step: no stacked-tip gate run once across branches | 6 gate runs once on stacked tip; 7 gate spread over hosts | missing | Add a landing stage: coordinator stacks finished branches, runs the gate once on the tip, spread over hosts |
| work/SKILL.md (whole) | no bounded wait, no background rule for long steps | 6 every wait bounded; long steps in background | missing | Add one line in delegation contract: each wait has a timeout; long steps run in background |
| work/SKILL.md:122-124 | "Children are leaf roles ... Fixers touch only confirmed blocking findings" | 6 one writer per agent | agrees | Keep |
| work/SKILL.md:126-141 | three human gates: requirements, ADR accepted, merge/push/deploy | 9 irreversible stops; reversible without asking | agrees | Keep the three; add the reversible list next to them |
| work/SKILL.md:56 | class E "execution directly", then section 3 evidence | 4, 5 READY/FIX lane | missing | Split E into FIX/PoC and READY; name which budget each uses |
| codex-review/SKILL.md:56-57 | "review --uncommitted when dirty; otherwise --commit HEAD" | 5 PoC lane: no review panel; 6 gate once on the stacked tip | contradicts | Review per commit only at READY; PoC and per-agent changes get no review run |
| codex-review/SKILL.md:120-124, 149-163 | every review runs a fresh xhigh/max Codex session with a contract file | 5 lanes; 4 budget (no repeated runs) | contradicts | Effort follows lane: high for READY small change, skipped in PoC; no second run of the same range |
| codex-review/SKILL.md:139-147 | "release gate reads whether every shipped commit since the last tag was reviewed (ADR-100)" | 5 HOTFIX: a gate must not block a production fix; 6 gate once on the stacked tip | contradicts | Hotfix exempt from the gate with a same-day review row; the gate reads the tip once, not each commit |
| codex-review/SKILL.md:168-172 | "require git status, git diff HEAD, and inspection of every untracked path" | 6 each agent proves only its own change | contradicts | Per agent: its own diff only; full-tree inspection only on the stacked tip |
| codex-review/SKILL.md:109-111 | "focused tests ... normal lint/type/build checks" run before the verdict | 4 run once at end; observed result is evidence once | agrees | Add: reuse an executed result of the same SHA; do not rerun it for the review |
| codex-review/SKILL.md:39-41 | "kills the run at its budget; ... Never read a live log" | 6 every wait bounded | agrees | Keep |
| codex-review/SKILL.md:42-43 | "Reviewer prose saying a test passed is not execution evidence" | 4 observed result is evidence once | agrees | Keep |
| codex-review/SKILL.md:18-19 | "Prefer the minimum sufficient solution" | 5 smallest change; 8 class | agrees | Keep |
| codex-review/SKILL.md:46-47 | "Never branch on a project name ... discover from the repository" | 8 class, not instance | agrees | Keep |
| codex-review/SKILL.md:186-190 | required output: VERDICT, EXECUTED EVIDENCE, FINDINGS, INSPECTED, RESIDUAL RISKS | 3 fixture tests; test design not in output | missing | Add a rubric line: each test is a fixture through a T; flag tests that need real time, env, network |
| codex-review/SKILL.md:194-196 | "APPROVE is valid only when the coordinator-observed execution gate passed" | 3, 4 evidence | agrees | Keep |
| postmortem/SKILL.md:111-113 | "create ONE postmortem per bug. Each gets its own file" | 8 class: enumerate members, fix once, report the count | contradicts | One postmortem per class, with the member list and count; per-instance files only for distinct classes |
| postmortem/SKILL.md:88-92 | Lesson: "Write it as an instruction: Always X when Y" | 8 a rule only in text becomes noise; move it to the action | missing | Lesson must name the gate or check that refuses it, tested both ways; "none yet" is allowed and stated |
| postmortem/SKILL.md:37-93 | six fixed sections, mandatory Before/After blocks, invoked after resolution | 5 HOTFIX: record follows the same day, short form | contradicts | Full template only for READY; a short form for HOTFIX (symptom, cause, fix, lesson, gate) |
| postmortem/SKILL.md:76-84 | Before/After code blocks; no fixture | 3 a bug found live becomes a red fixture case; the case stays | missing | Fix section names the fixture case that stays in the suite |
| postmortem/SKILL.md:10-23 | invoke when material, recurrent or production-relevant; not for routine bugs | 8 twice is a class | agrees | Keep; add "or the second occurrence of one class" to Invoke When |
| postmortem/SKILL.md:117-120 | "postmortem-verify ... Run" once per document | 4 one run | agrees | Keep |
| postmortem/SKILL.md:122 | "Do NOT commit automatically -- the user may want to review first" | 9 reversible goes without asking | contradicts | Commit a doc on the branch without asking; ask only for push or deploy |
| postmortem/SKILL.md:25-31 | docs/postmortems/YYYY-MM-DD-<slug>.md | 6 N agents writing one index | missing | Name the writer of any shared index; N agents write distinct slugs, one index writer |
| adr-retire/SKILL.md:63-66 | archive README.md: "one row per archived ADR" | 6 one writer of joined parts | missing | Retirement agents emit a row file; one writer merges the README |
| adr-retire/SKILL.md:30-32, 57-58 | BACKLOG.md receives receipts "under ## Follow-ups" | 6 one writer; N agents append to one file | missing | Same: one writer for BACKLOG.md per batch |
| adr-retire/SKILL.md:70-79 | after each retirement: adr-retire-check, adr-debt, "lint every active ADR" | 4 run once at end of batch; 7 gate reads each file once | contradicts | Run the lint once after a batch of moves, not per record; read each file once |
| adr-retire/SKILL.md:41-44 | "adr-state.mjs first" for every retirement | 7 gate reads files once, checks in parallel | missing | Run adr-state once per batch; say the view is a snapshot |
| adr-retire/SKILL.md:81-97 | "Audit the class, not the instance: enumerate ... with a command" | 8 the class, never the instance | agrees | Keep; strongest agreement in the four files |
| adr-retire/SKILL.md:97 | "Members you keep active are a decision: say which and why" | 8 class: name each member | agrees | Keep |
| adr-retire/SKILL.md:111-117 | stop conditions: unclear replacement, governing ADR would disappear, obligation without receipt | 9 irreversible stops | agrees | Keep |
| adr-retire/SKILL.md:19-21 | "do not rerun acceptance merely to manufacture present-day evidence for old work" | 4 no reruns; evidence once | agrees | Keep |
| adr-retire/SKILL.md:120 | "Do not commit, push, or modify another project unless the user authorized it" | 9 push and other-project writes need authority | agrees | Keep the push and other-project part; drop "commit" as in postmortem |

## The three most costly items (estimates, my reading, not measured)

1. work/SKILL.md:52, 55, 64-70, 160-164: no FIX/PoC lane, so a bug fix or PoC walks review, ADR and completion-proof ceremony and waits at gates. Estimate: ceremony can dominate a small task's time (order of tens of minutes per task, not measured).
2. codex-review/SKILL.md:139-147 with 56-57 and 120-124: a per-commit xhigh review and a release gate over every shipped commit can hold a production hotfix behind review. Estimate: the hold is the review's wall time per commit, possibly an hour or more in an outage (not measured).
3. work/SKILL.md:83-84 and missing landing step: "do not fan out tightly coupled" serializes agents, and no stacked-tip gate means each agent's branch repeats the gate. Estimate: N agents idle behind the slowest serial step; cost grows with N (not measured).
