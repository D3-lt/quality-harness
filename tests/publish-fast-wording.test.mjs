// ADR-130 removed the fast-check publish exception along with the refusal.
// A real fast pass still goes into its own ledger, even for a compound command.
import assert from 'node:assert/strict'
import { existsSync } from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fixtureRepo, runHook, runQhCheck, sandbox } from './hook-golden.mjs'

test('a compound commit receives no check demand before or after a fast pass', t => {
  const box = sandbox(t)
  const check = 'node check.mjs'
  const repo = fixtureRepo(box, 'fast-wording', {
    '.quality-harness.json': JSON.stringify({ check, fastCheck: check }),
    'check.mjs': 'console.log("checked")\n',
  })
  const publish = () => {
    const run = runHook(box, repo, 'fast-wording', {
      hook_event_name: 'PreToolUse', tool_name: 'Bash', tool_input: { command: 'git commit -m x && echo done' },
    })
    assert.equal(run.exit, 0, run.stderr)
    assert.notEqual(run.stdout?.hookSpecificOutput?.permissionDecision, 'deny')
    assert.doesNotMatch(JSON.stringify(run.stdout) + run.stderr, /not proven to be one commit|no .qh-check. has passed|run .qh-check. first/i)
  }
  publish()
  const fast = runQhCheck(box, repo, ['--fast'])
  assert.equal(fast.exit, 0, fast.stderr)
  const state = path.join(repo, '.git', 'quality-harness')
  assert.ok(existsSync(path.join(state, 'fast-checks.jsonl')))
  assert.ok(!existsSync(path.join(state, 'checks.jsonl')))
  publish()
})
