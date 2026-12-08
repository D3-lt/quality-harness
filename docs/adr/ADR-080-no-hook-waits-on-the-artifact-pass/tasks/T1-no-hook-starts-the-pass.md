# Task ADR-080-T1: No hook starts the artifact pass

**Depends-on:** none
**Covers:** F-1, F-2, F-3, F-4, F-5, F-6, F-7, F-8, UC1-S1, UC1-S2, UC1-S3, UC1-S4, UC2-S1, UC2-S2, UC3-S1, UC3-S2
**Estimated scope:** S (one test)
**Owner:** unassigned
**Produces:** none
**Consumes:** none
**Data dependency:** hermetic
**Proof map:** v1
**Rests-on:** none — the one test starts each boundary hook against a runner that records its start

## Goal

No hook waits on the artifact pass, as the decision stands after the 2026-12-08 amendment: a commit command, Stop, SubagentStop, TaskCompleted and PreCompact start no pass at all (the pass, the lock-drift check and the full check run once, in `plugin/scripts/pre-merge-gate.sh`). The detached pass, its ledger and its lock that this task first built are gone; the first-draft tests of them (`tests/artifact-pass-behind.test.mjs`) were retired with them.

## Affected Files

| File | Change | Why |
|------|--------|-----|
| `core/hooks/lifecycle.go`, `core/hooks/artifact.go` | edit | no boundary calls the artifact pass |
| `plugin/scripts/pre-merge-gate.sh` | edit | the one place the pass runs |
| `tests/hook-no-artifact-pass.test.mjs` | create | the test below; it replaces the retired `tests/artifact-pass-behind.test.mjs` |

## Ordered Steps

1. [S1] Retire the pass machinery from the hooks and run it once in `pre-merge-gate.sh`. [proof: acceptance]

## Acceptance

```bash
set -o pipefail
T=$(mktemp)
node --test --test-reporter=tap tests/hook-no-artifact-pass.test.mjs 2>&1 | tee "$T" && test "$(grep -cxE "ok [0-9]+ - no turn, compaction or commit boundary starts the artifact pass" "$T")" -eq 1
```

## Tests

| Test name | File | Verifies | Covers | Steps |
|-----------|------|----------|--------|-------|
| `no turn, compaction or commit boundary starts the artifact pass` | `tests/hook-no-artifact-pass.test.mjs` | each of the five boundaries returns and the runner seam records no start | F-1, UC1-S1 | S1 |

## Reachability

| Rung | How this task shows it |
|------|------------------------|
| 1 — exists | the test |
| 2 — something selects it | the five boundary hooks |
| 3 — the caller can discover it | `plugin/scripts/pre-merge-gate.sh` is where the pass runs |
| 4 — it is used | every adopter commit, turn end and compaction |

## Mutation Log
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a boundary starts a pass and returns: every pass forced in-process, so the boundary waits on it · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · the lock is claimed exclusively and reclaimed by deadline: a held lock is reclaimed before its deadline · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a verdict and its findings are one ledger line: the verdict line drops its findings · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a pass that cannot start is said: a missing runner is released in silence · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a boundary starts a pass and returns: every pass forced in-process, so the boundary waits on it · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · covers:a boundary starts a pass and returns
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · the lock is claimed exclusively and reclaimed by deadline: a held lock is reclaimed before its deadline · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · covers:the lock is claimed exclusively and reclaimed by deadline
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a verdict and its findings are one ledger line: the verdict line drops its findings · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · covers:a verdict and its findings are one ledger line
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a pass that cannot start is said: a missing runner is released in silence · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · covers:a pass that cannot start is said
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · the lock is claimed exclusively and reclaimed by deadline: a held lock is reclaimed before its deadline (after the code review) · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · covers:the lock is claimed exclusively and reclaimed by deadline
- 2026-10-01 · 9ed651c* · mutant killed · exit 1 · `plugin/scripts/lifecycle.mjs` · a verdict and its findings are one ledger line: the verdict line drops its findings (after the code review) · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · covers:a verdict and its findings are one ledger line
- 2026-12-08 · c560dfe1* · mutant killed · exit 1 · `core/hooks/publish.go` · a commit command starts the artifact pass again · acceptance-sha256:37fb6d1d395e6ec9b0311f70eeb6d822f536dc83ca2912e1f9578cfec328c670

## Invariants

- What is gated, and each finding's severity, are unchanged (ADR-060).
- The publish refusal (ADR-061) is unchanged, and the pass never writes the session log.
- No locked test body changes.

## Risks

- A test that waits on a detached pass is timing-dependent; each wait has a deadline and asserts an end state, never a duration.

## Stop Condition

Stop and ask if the pass cannot be detached on a platform CI runs, if a locked test needs its body changed, or if the publish refusal's verdict changes in any test.

## Out of Scope

- Importing and saying findings at every hook — T2.

## Verification Log
- 2026-10-01 · 9ed651c* · exit 1 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:119878 · test-lock-sha256:6373f67f2ee58087440d8d760daabc46ffbf5e722780960c51ae08186d5b1a2a · test-lock-b64:Y2hlY2tAMglmN2UyNTFiNTAzY2FlZmVjYmExMTIyMWFkMmNjMjIyNzcwNjE0MDU3M2JlYTIwZDYxZDk5ODdkYTdiNjA1MjU2CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSBwYXNzIHRoYXQgY2Fubm90IHN0YXJ0IGlzIHNhaWQsIG5vdCBzaWxlbnQJNzI4MmI2MTQ5MGRhMGU5M2Y4NjAzYWFiNjllODczYWQzNzg4Mjg1MWI3NjA2ZWIyNTI2ZjI5YjQzMjZjZTBjMgpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgcGFzcydzIGZpbmRpbmdzIHJlYWNoIHRoZSBuZXh0IGhvb2sgb25jZSwgd2hpbGUgdGhlIHBhc3Mgc3RpbGwgcnVucwk4ZDIzNDVjODFmNTY4YmM3ZmNmOTEyNTliYjVhZGViNDhmNGEyMGE1YjA0ZTQ3NmVhN2ExNDU3MDcxYjdkYmZkCmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSByZWFkLW9ubHkgcmV2aWV3ZXIgbmVpdGhlciBpbXBvcnRzIG5vciBkZWxpdmVycyBhIHBhc3MgZmluZGluZwk1YmViYzQxYzhlNzUzNzkxNDY1MDNjM2U2MDkwYzE1ZmRjOGY2MzE4YmQ4YTEyOTE5YTM3YzZlZTU2OTEwMWQyCmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSByZWZ1c2VkIHB1Ymxpc2ggaXMgZGVuaWVkIGV2ZXJ5IHRpbWUJMzc3N2Y5NDU0NTAyMGJiYTE3MjMzYjk2ODA3YTJlYWU3MDdlMzcxZTIxMjBmMjExNjQzZWRlY2E0ZGJlYjRlNwpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgc3RvcHBlZCBwYXNzIHJlc3VtZXMgd2l0aCBleGFjdGx5IHRoZSBwYXRocyBpdCBkaWQgbm90IHJlYWNoCTIzNmQ4Y2Y5OGI0NzhhMGJiMThlNGFjZTU2ZDQwYTE4NTA5OTVmMDU3M2U4MWMzYmNjNTI4NzIwMDkwNjEzYmYKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwlubyBib3VuZGFyeSB3YWl0cyBmb3IgdGhlIGFydGlmYWN0IHBhc3MJNzgzMjQ1ODQ1MzBiYTQ1ZThkNDRmNzg3NzM2YTUzNGQyNzcyOGI2YWViNDJlYWI0MzM5OTgwYzcwMmZlYzc4Mwpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCW9uZSBhcnRpZmFjdCBwYXNzIHJ1bnMgcGVyIHNlc3Npb24gYXQgYSB0aW1lCTkzYWRjNjFhMDRiMjA1OTgyOTJjMTJlMzc1YzQ0YmYyZTIwYTYzMjdiNWQ4MWQ3N2Q2MDNlYzlmYWIwMzgzYmEKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwl0aGUgcGFzcyB3cml0ZXMgb25seSBpdHMgb3duIGxlZGdlcgk1ZmU0NmUxZDI4YWNmOGQxZmI2NWI0Mzc4NTEwZDdhMGJiNTA5MTMwNGIyM2ZkNGY3ZDE2ZDgwZjVmYzc1NmY0CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJdGhlIHVuY2hlY2tlZCBhZHZpc29yeSBpcyBzYWlkIG9uY2UgcGVyIHRyZWUgYW5kIGNoZWNrIHN0YXRlCTJhMmVjODBjNmZiNGIyNTA0M2VkZGI4Mjc1NWQzZWRhMTBlYTBmYzc1OGQyZmRmMzZiYzA2NTZhNTNjYjBlMTY
  ```
  --- last 10 line(s) of stdout (of 222 after folding 222 raw)
    ...
  1..9
  # tests 9
  # suites 0
  # pass 2
  # fail 5
  # cancelled 0
  # skipped 0
  # todo 2
  # duration_ms 119769.532916
  ```
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:16677
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:17890
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:18061
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:16857
- 2026-10-01 · 9ed651c* · exit 0 · `adr-verify --relock --replace-hashes` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:0 · test-lock-sha256:27b607ac4b10ebe97db2504e203b5a6e9ab2e770ac5f6cb44f7b5247df348064 · test-lock-b64:Y2hlY2tAMglmN2UyNTFiNTAzY2FlZmVjYmExMTIyMWFkMmNjMjIyNzcwNjE0MDU3M2JlYTIwZDYxZDk5ODdkYTdiNjA1MjU2CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSBwYXNzIHRoYXQgY2Fubm90IHN0YXJ0IGlzIHNhaWQsIG5vdCBzaWxlbnQJNzI4MmI2MTQ5MGRhMGU5M2Y4NjAzYWFiNjllODczYWQzNzg4Mjg1MWI3NjA2ZWIyNTI2ZjI5YjQzMjZjZTBjMgpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgcGFzcydzIGZpbmRpbmdzIHJlYWNoIHRoZSBuZXh0IGhvb2sgb25jZSwgd2hpbGUgdGhlIHBhc3Mgc3RpbGwgcnVucwk4ZDIzNDVjODFmNTY4YmM3ZmNmOTEyNTliYjVhZGViNDhmNGEyMGE1YjA0ZTQ3NmVhN2ExNDU3MDcxYjdkYmZkCmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSByZWFkLW9ubHkgcmV2aWV3ZXIgbmVpdGhlciBpbXBvcnRzIG5vciBkZWxpdmVycyBhIHBhc3MgZmluZGluZwk1YmViYzQxYzhlNzUzNzkxNDY1MDNjM2U2MDkwYzE1ZmRjOGY2MzE4YmQ4YTEyOTE5YTM3YzZlZTU2OTEwMWQyCmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSByZWZ1c2VkIHB1Ymxpc2ggaXMgZGVuaWVkIGV2ZXJ5IHRpbWUJMzc3N2Y5NDU0NTAyMGJiYTE3MjMzYjk2ODA3YTJlYWU3MDdlMzcxZTIxMjBmMjExNjQzZWRlY2E0ZGJlYjRlNwpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgc3RvcHBlZCBwYXNzIHJlc3VtZXMgd2l0aCBleGFjdGx5IHRoZSBwYXRocyBpdCBkaWQgbm90IHJlYWNoCThkMzUyNTBlYjRiZjdjNGVhYzExZjZkN2E2OWIwODgyZGUxMjdjNWU0Y2M5NDYxNGJjNjA2ZGJhZDI4ZmVlMjUKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwlubyBib3VuZGFyeSB3YWl0cyBmb3IgdGhlIGFydGlmYWN0IHBhc3MJNzgzMjQ1ODQ1MzBiYTQ1ZThkNDRmNzg3NzM2YTUzNGQyNzcyOGI2YWViNDJlYWI0MzM5OTgwYzcwMmZlYzc4Mwpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCW9uZSBhcnRpZmFjdCBwYXNzIHJ1bnMgcGVyIHNlc3Npb24gYXQgYSB0aW1lCTkzYWRjNjFhMDRiMjA1OTgyOTJjMTJlMzc1YzQ0YmYyZTIwYTYzMjdiNWQ4MWQ3N2Q2MDNlYzlmYWIwMzgzYmEKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwl0aGUgcGFzcyB3cml0ZXMgb25seSBpdHMgb3duIGxlZGdlcgk1ZWZmNzk3OWFmYTMwZGIxNGMyMGNlZDI2MGM2ODBiNzk0Y2NhZmExZTk2YTJkYWI5ZTJjYjMwM2EyODk0ZDg0CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJdGhlIHVuY2hlY2tlZCBhZHZpc29yeSBpcyBzYWlkIG9uY2UgcGVyIHRyZWUgYW5kIGNoZWNrIHN0YXRlCTJhMmVjODBjNmZiNGIyNTA0M2VkZGI4Mjc1NWQzZWRhMTBlYTBmYzc1OGQyZmRmMzZiYzA2NTZhNTNjYjBlMTY · test-lock-kind:replace
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:18698
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:18076
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:18935
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:16734
- 2026-10-01 · human-observed · observed and signed off. S4: no locked test body was edited; the four files select the inline runner through their helper environments only, and the selftest, which lints every record and its test locks, passed under qh-check on 2026-10-01. S6: a commit's PreToolUse replayed over an adopter's real 422 KB session log on a local clone took 44287 ms at 9ed651c (in line) and 164 ms with the pass behind; that detached pass then gated all 217 targets in 93 s, in one pass.
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:17120
- 2026-10-01 · 9ed651c* · exit 0 · `set -o pipefail …` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:17448
- 2026-10-01 · 7f0fd0f* · exit 0 · `adr-verify --relock --replace-hashes` · acceptance-sha256:c0911885613e6c903b9e5e82905085d64a23c5d4a079c1318789c9ea4b0298a1 · ms:0 · test-lock-sha256:2e3904fee2419db2b4bbeba2f9ea0d0eff25a30b058542781cf9eeb6ac8af5cc · test-lock-b64:Y2hlY2tAMglmN2UyNTFiNTAzY2FlZmVjYmExMTIyMWFkMmNjMjIyNzcwNjE0MDU3M2JlYTIwZDYxZDk5ODdkYTdiNjA1MjU2CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSBiYXRjaCB0aGF0IHN0b3BwZWQgb24gdW5jb25maXJtZWQgY2xlYW51cCBzdG9wcyB0aGUgd2hvbGUgcGFzcwk3ODM5YjY0YWEyY2ExN2IyOGNiYTdiMTgwZmY5ZjZkZjBiZTA1MTdjOTdhOGVmNDIwMWY0MjI0MmRkYmRlOTZjCmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSBwYXNzIHJlbGVhc2VzIGl0cyBsb2NrIGJlZm9yZSBpdHMgZGVhZGxpbmUsIGFuZCBuZXZlciBhZnRlcglhNDA5NGNmYmVmMzhlZDJlYzEwMGI4MzhjZjVmY2Y0MzY5OTM5OGRmYjVmNWY0YjNiZTg0MDNkODgwYWZjN2M0CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSBwYXNzIHRoYXQgY2Fubm90IHN0YXJ0IGlzIHNhaWQsIG5vdCBzaWxlbnQJNzI4MmI2MTQ5MGRhMGU5M2Y4NjAzYWFiNjllODczYWQzNzg4Mjg1MWI3NjA2ZWIyNTI2ZjI5YjQzMjZjZTBjMgpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgcGFzcyB0aGF0IGxlYXZlcyBubyBlbmQgaW4gaXRzIGxlZGdlciBpcyBzYWlkIFVOUlVOCTRlZTM0YjEwYzZmYjJmNWM1M2Q0MzNkMTc5Yjc3MTE3MmVmY2QyNmE2MmFmYzlmMThkMWIwNzZlMTY3MWFiODgKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwlhIHBhc3MncyBmaW5kaW5ncyByZWFjaCB0aGUgbmV4dCBob29rIG9uY2UsIHdoaWxlIHRoZSBwYXNzIHN0aWxsIHJ1bnMJOGQyMzQ1YzgxZjU2OGJjN2ZjZjkxMjU5YmI1YWRlYjQ4ZjRhMjBhNWIwNGU0NzZlYTdhMTQ1NzA3MWI3ZGJmZApib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgcmVhZC1vbmx5IHJldmlld2VyIG5laXRoZXIgaW1wb3J0cyBub3IgZGVsaXZlcnMgYSBwYXNzIGZpbmRpbmcJNWJlYmM0MWM4ZTc1Mzc5MTQ2NTAzYzNlNjA5MGMxNWZkYzhmNjMxOGJkOGExMjkxOWEzN2M2ZWU1NjkxMDFkMgpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCWEgcmVmdXNlZCBwdWJsaXNoIGlzIGRlbmllZCBldmVyeSB0aW1lCTcwYTlhZGRmZTNkYmE3Yzk4MWFjYmYzZjExNzRkZTliOTY3YzYyODA4NWYwNGRmODVmZjQwYzFhYzg1YTY5ZjQKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwlhIHN0b3BwZWQgcGFzcyByZXN1bWVzIHdpdGggZXhhY3RseSB0aGUgcGF0aHMgaXQgZGlkIG5vdCByZWFjaAk4ZDM1MjUwZWI0YmY3YzRlYWMxMWY2ZDdhNjliMDg4MmRlMTI3YzVlNGNjOTQ2MTRiYzYwNmRiYWQyOGZlZTI1CmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJYSB0aW1lb3V0IHNhaWQgZmlyc3QgZG9lcyBub3Qgc2lsZW5jZSBhIGxhdGVyIGZpbmRpbmcgYWJvdXQgdGhlIHNhbWUgYnl0ZXMJNDZjYjc4NzBkNzRhNTE1ZGY4NjZjZGNhZDk4ZThlMzY1ODBkYTE3ZGRkMmM1M2VlMjc4OWVhNTllY2ZjYTJlMQpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCW5vIGJvdW5kYXJ5IHdhaXRzIGZvciB0aGUgYXJ0aWZhY3QgcGFzcwk3ODMyNDU4NDUzMGJhNDVlOGQ0NGY3ODc3MzZhNTM0ZDI3NzI4YjZhZWI0MmVhYjQzMzk5ODBjNzAyZmVjNzgzCmJvZHkJdGVzdHMvYXJ0aWZhY3QtcGFzcy1iZWhpbmQudGVzdC5tanMJb25lIGFydGlmYWN0IHBhc3MgcnVucyBwZXIgc2Vzc2lvbiBhdCBhIHRpbWUJOTNhZGM2MWEwNGIyMDU5ODI5MmMxMmUzNzVjNDRiZjJlMjBhNjMyN2I1ZDgxZDc3ZDYwM2VjOWZhYjAzODNiYQpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCXRoZSBwYXNzIHdyaXRlcyBvbmx5IGl0cyBvd24gbGVkZ2VyCTVlZmY3OTc5YWZhMzBkYjE0YzIwY2VkMjYwYzY4MGI3OTRjY2FmYTFlOTZhMmRhYjllMmNiMzAzYTI4OTRkODQKYm9keQl0ZXN0cy9hcnRpZmFjdC1wYXNzLWJlaGluZC50ZXN0Lm1qcwl0aGUgdW5jaGVja2VkIGFkdmlzb3J5IGlzIHNhaWQgb25jZSBwZXIgdHJlZSBhbmQgY2hlY2sgc3RhdGUJMmEyZWM4MGM2ZmI0YjI1MDQzZWRkYjgyNzU1ZDNlZGExMGVhMGZjNzU4ZDJmZGYzNmJjMDY1NmE1M2NiMGUxNgpib2R5CXRlc3RzL2FydGlmYWN0LXBhc3MtYmVoaW5kLnRlc3QubWpzCXR3byBjbGFpbWFudHMgb2Ygb25lIHN0YWxlIGxvY2s6IGV4YWN0bHkgb25lIGhvbGRzIGl0CWNmNTVhZTU0MjA0M2JiMmIyMDc2ODQzOGY4YzViNDNmYTE0NDg4NTZmZGIxZmE1MWEwMzhhYTk3MzljYTUxYWQ · test-lock-kind:replace
- 2026-12-08 · c560dfe1* · exit 0 · `set -o pipefail …` · acceptance-sha256:37fb6d1d395e6ec9b0311f70eeb6d822f536dc83ca2912e1f9578cfec328c670 · ms:8960
- 2026-12-08 · c560dfe1* · exit 0 · `adr-verify --relock --replace-hashes` · acceptance-sha256:37fb6d1d395e6ec9b0311f70eeb6d822f536dc83ca2912e1f9578cfec328c670 · ms:7 · test-lock-sha256:d550d789e6588e5658f6b1599eb6b6b54860d69bfe66d5f2c0bc9221c37f15c9 · test-lock-file:docs/adr/locks/d550d789e6588e5658f6b1599eb6b6b54860d69bfe66d5f2c0bc9221c37f15c9.lock · test-lock-kind:replace
- 2026-12-08 · c560dfe1* · exit 0 · `set -o pipefail …` · acceptance-sha256:37fb6d1d395e6ec9b0311f70eeb6d822f536dc83ca2912e1f9578cfec328c670 · ms:9426
