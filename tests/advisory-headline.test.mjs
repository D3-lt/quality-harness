// ADR-130 retired publish warnings. The ledger guard still owes the agent a
// useful finding when a project explicitly requests a warning (ADR-117).
import assert from 'node:assert/strict'
import path from 'node:path'
import test from 'node:test'
import { fixtureRepo, runHook, sandbox } from './hook-golden.mjs'

test('a ledger warning identifies the file and keeps the reason for the guard', t => {
  const box = sandbox(t)
  const repo = fixtureRepo(box, 'headline', { '.quality-harness.json': '{"ledgers":"warn"}\n' })
  const hook = file => runHook(box, repo, 'headline', {
    hook_event_name: 'PreToolUse', tool_name: 'Write', tool_input: { file_path: file },
  })
  const result = hook(path.join(repo, '.git', 'quality-harness', 'checks.jsonl'))
  assert.equal(result.exit, 0, result.stderr)
  const out = result.stdout.hookSpecificOutput
  assert.notEqual(out.permissionDecision, 'deny')
  assert.match(out.additionalContext, /ledger guard: .*checks\.jsonl/)
  assert.match(out.additionalContext, /a row written by hand is still not evidence/)
  const other = hook(path.join(repo, 'checks.jsonl'))
  assert.equal(other.exit, 0, other.stderr)
  assert.doesNotMatch(JSON.stringify(other.stdout), /ledger guard/)
})
