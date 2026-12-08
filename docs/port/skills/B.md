# B.md: our-rules.md checked against four skills (mutation-audit, review, operating, arch-write)

Yardstick: `docs/port/our-rules.md` (sections 1-9, cited as §n). Files read whole at the qh-fork tree as of this check. Lines are file:line in `plugin/skills/`. Estimates are marked (est.); none is measured.

| file:line | says (short quote) | rule (our-rules section) | kind | proposed change |
|---|---|---|---|---|
| mutation-audit/SKILL.md:3 | "wants confidence before trusting a passing run" | §4 one mutant at task end, once | contradicts | trigger on an explicit request or a red-to-green change to non-test code only; run one mutant at the end of the task |
| mutation-audit/SKILL.md:24-26 | "Before trusting a passing run on something that matters" | §5 lanes (PoC has no mutant) | missing | state that the PoC and HOTFIX lanes never run this skill |
| mutation-audit/SKILL.md:76-96 | hand-written mutation classes (tool names, paths, flags, orders) | §2 unwrapped outside call | missing | add the class "outside call not behind a Real/Fake port" and a guard that counts direct calls to zero |
| mutation-audit/SKILL.md:110-115 | sequence test: run ordinary, disable, repeat, restore, run again | §4 a test name runs at most 3 times | contradicts | one red run and one green run of the named test; drop the repeat |
| mutation-audit/SKILL.md:117-129 | observer probe: three paths, "Replay on both revisions" | §4 observed result is evidence once | contradicts | one replay per revision, and only when a finding needs attribution |
| mutation-audit/SKILL.md:212-215 | "A campaign costs mutants x (setup + test time)" | §4 one mutant, once, when non-test code changed | contradicts | the campaign is a separate opt-in run, never the default step of a task |
| mutation-audit/SKILL.md:236-237 | "prove the narrowed run still kills the mutant before you trust it" | §4 no reruns, no burners | contradicts | prove the narrowed filter once, inside the one mutant run |
| mutation-audit/SKILL.md:260-262 | "one coverage run before the campaign" | §4 full suite once per release candidate, in the gate | contradicts | take coverage from the gate run, not from an extra run |
| mutation-audit/SKILL.md:217-222 | a mutant's tests is the narrowest set that can observe the line | §4 touched packages only | agrees | keep; this is the per-task test budget in miniature |
| mutation-audit/SKILL.md:199-202 | platform vocabulary in a classifier, test the table directly | §1 pure T, §3 fixture through a T | agrees | keep as the model for pure-T fixture tests |
| mutation-audit/SKILL.md:319-325 | "One runner at a time, via a pid lock" | §6 one agent = one worktree | missing | scope the lock to the worktree path, so N agents in N worktrees do not serialise |
| mutation-audit/SKILL.md:326-332 | "Refuse a dirty working tree for the files the run will touch" | §4 commit after every small step | agrees | keep; WIP commits make the tree clean |
| mutation-audit/SKILL.md:38-50 | a contract string in no test is already unasserted; mutate-propose reads, writes nothing | §7 pure checks over a model; §8 enumerate the class by a command | agrees | keep |
| mutation-audit/SKILL.md:136-195 | "a gate earns its place when it asserts an observable property"; control is the target | §8 the class, not the instance | agrees | keep |
| mutation-audit/SKILL.md:340-345 | "Give the count and the survivors" | §8 count the class | agrees | keep |
| review/SKILL.md:8-9, 23-30 | "no verdict on read-only evidence"; run the smallest test scope, paste command and exit code | §4 no tests while coding; reviewer runs add to the budget | contradicts | take the coordinator's gate evidence; a reviewer runs a test only when it has no evidence and names the one test |
| review/SKILL.md:27 | "If the change belongs to an ADR task, run its Acceptance command" | §5 PoC lane: no ADR lint, no gate | contradicts | skip for the PoC and HOTFIX lanes; run in the READY lane only |
| review/SKILL.md:10-16 | "Route by Risk" from quality-policy | §5 four lanes (PoC, READY, HOTFIX, order) | missing | route by lane first, risk second |
| review/SKILL.md:73-74, 83, 101-102 | "after fixes rerun Pass 1", "rerun 1->2->3" | §4 no rerun loops | contradicts | a fix reruns only the pass that found it, once; the gate runs once after the last fix |
| review/SKILL.md:117-121 | Loop Protocol: "Stop when one full cycle produces no new material findings" | §4 no rerun loops; §6 each agent proves its own change once | contradicts | one review pass plus one fix, then the caller revalidates once; no until-clean loop by default |
| review/SKILL.md:123-131 | "For every blocking finding: ... 5 Whys" | §5 no ceremony before a PoC proves the idea | contradicts | 5 Whys only for a finding that will be a record or a gate change |
| review/SKILL.md:104-115 | "Reject test plans that never try to break the code" | §4 pure test refactor proves itself by the same tests passing | contradicts | exempt a pure test refactor; demand a break only for new non-test behaviour |
| review/SKILL.md:113 | "Flag flaky time-, order-, or network-dependent tests" | §3 no real clock or network in a unit test | agrees | keep |
| review/SKILL.md:114 | "Flag over-mocking that hides integration gaps" | §2 Real and Fake through one port, passed in | missing | ask for the Real/Fake port and the guard, not only for fewer mocks |
| review/SKILL.md:106-109 | "reproduce the bug or failure mode" first | §3 a bug found live becomes a red fixture | agrees | keep |
| review/SKILL.md:15-19 | "Parallel reviewers are justified only for genuinely independent concerns"; leaf is read-only | §6 one writer per file; split at a boundary | agrees | keep |
| review/SKILL.md:85-92 | complexity is a question, never a number | §8 the class; no metric gate | agrees | keep |
| review/references/performance-mode.md:6-27 | "Evidence First — run, don't read"; "No baseline -> measure one before recommending" | §4 an observed result is evidence once; no burners | contradicts | take a measurement the gate already produced; one run per variant, never re-measure |
| review/references/security-mode.md:24-30 | grep-only checks on the diff | §4 no test runs; §7 pure checks | agrees | keep |
| operating/SKILL.md:79-83 | "Read every advise line. Act." | §5 PoC lane: no gate, no ceremony | contradicts | act on advice in the READY lane; a PoC lists advice and moves on |
| operating/SKILL.md:13-19 | "Ask, do not remember" (qh-doctor prints the inventory) | §7 reproducible answer | agrees | keep |
| operating/SKILL.md:29-44 | a forwarder is never deleted; a copy is repaired | §9 reversible goes without asking; delete waits | agrees | keep |
| operating/SKILL.md:71-77 | severity is a word, checkable with errors.append vs advise | §8 refuse at the action | agrees | keep |
| operating/SKILL.md:94-100 | ledger-report prints counts only | §7 reproducible output | agrees | keep |
| operating/SKILL.md:17-19 | qh-doctor prints the inventory; no gate runtime | §7 speed of gates is measured | missing | add the gate's wall time to qh-doctor output |
| arch-write/SKILL.md:60-67 | "Check doesn't exist yet -> write it now if cheap" | §5 draft, PoC, then correct the record, then lint | contradicts | record the check as deferred during the PoC; write it in the READY lane |
| arch-write/SKILL.md:40-58 | grill: five lenses, every question a proposed fact, before any code | §5 order: draft -> PoC -> correct the record | missing | run the grill after the PoC works; before it, a draft with its open questions |
| arch-write/SKILL.md:71-77 | "Run arch-lint ... Run the Gate command itself" | §4 no tests while coding; §5 lint only in READY | contradicts | arch-lint in the READY lane; the gate command once per release candidate |
| arch-write/SKILL.md:80-84 | "Red proof for every new check: deliberately violate the rule ... observe the check FAIL" | §4 one mutant at task end, once; §5 no mutant in PoC | contradicts | one red proof for the whole document at the end, not one per check |
| arch-write/SKILL.md:86-99 | grill-only: "run every check cell and the Gate command" | §4 full suite once per release candidate | contradicts | audit by reading the cells; run the gate only in the gate |
| arch-write/SKILL.md:101-106 | "After adr-execute completes a structural ADR: re-run arch-lint + the Gate command" | §4 gate once per release, never per task | contradicts | re-run at the gate, once, for the release candidate |
| arch-write/SKILL.md:34-36 | subagents "only for independent, bounded areas ... without shared edits" | §6 one writer; split at a boundary | agrees | keep |
| arch-write/SKILL.md:34-36 (missing side) | the architecture doc has no named single writer when N agents scout | §6 one writer of the joint file | missing | the coordinator is the only writer of architecture.md; scouts return text |
| arch-write/SKILL.md:55 | test architect lens: "double substitutability, where each gate lives" | §2 Real and Fake passed in | agrees | keep |
| arch-write/SKILL.md:108-114 | "Check cell that says keep in sync ... not a check" | §8 each rule bound to an executable check | agrees | keep |
| arch-write/SKILL.md:51, 111 | "one-reason-to-change per module"; split a module with two reasons | §1 one reason to change per part | agrees | keep |

Kinds: contradicts 19, missing 8, agrees 19 (46 rows, counted from the table).

Top 3 costly items (all estimates, nothing measured):
1. review/SKILL.md:117-121 and :23-30: every blocking fix reruns passes 1-2-3 and the scope tests, times one review per agent. (est.) 2-4 extra test runs per finding per task, the largest share of the budget.
2. arch-write/SKILL.md:80-84, :71-77, :101-106: one red proof per new check, the gate command at authoring, and the gate again after every structural ADR. (est.) a 20-40 minute gate tail per structural task before any PoC answers.
3. mutation-audit/SKILL.md:3, :212-215, :260-262: the trigger is "any passing run worth trusting", and the cost is mutants x test time, as the skill's own formula says. (est.) a full campaign per task is the biggest single time sink; the lane rule (§5) would cut it to zero in the PoC.
