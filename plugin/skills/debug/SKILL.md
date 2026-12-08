---
name: debug
description: Find and fix the cause of a bug or a failing test. Use when something fails or answers wrongly, before any fix.
---

# Debug

A fix written from a theory is a guess; three guesses in a row cost more than one proof. Work in this order.
The yardstick is `docs/port/our-rules.md` sections 1-5 and 8; the test budget is in `quality-policy`.

## Steps

1. Eyes first. Read what the system itself says (logs, trace, what each step received and sent) before any
   theory. One change, one measure; never guess a bottleneck or a cause. Why: the system already holds the
   answer, and a guess you act on hides it.
2. The real input. Take the input that broke from the source or the real pipeline; never invent it. Pipe it
   through the Ts offline with every queue between two Ts written to a file. The first T whose output is
   wrong is the place. Why: "what does step X receive" is answered by a file, not by reading code.
3. Red fixture. That input becomes a test of that T (input file -> T -> expected file). Run it once and see
   it fail. Why: a test never seen red proves nothing, and the case stays as the guard.
4. Fix only that T. Run the fixture to green, then the touched package once. Commit. Then try to disprove
   the fix (`execution` "Verify"). Why: a fix outside the failing T is a second bug.
5. The class. Name the property the bug broke; enumerate its members with a command; one red case per member;
   one fix in one shared place. Report the class line: `class: P, CMD = N, doing all`. Why: a bug is a member
   of a class, and twice is a class.
6. Real services last. A live service is only the final probe at the door, after the offline chain is green.
   A hotfix goes behind a reversible door (`lane-hotfix`). Why: real data and real hosts are slow, shared and
   unrepeatable; the offline chain answers the same every run.
7. The second time the same failure appears: no patch. The rule moves into the action (a gate, a check, a
   hook) that would have refused it, tested both ways. Why: a rule repeated only in text becomes noise.
