// A host with no hooks environment still starts a session. A host that
// supplies one receives no pre-commit or pre-push refusal (ADR-130).
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fixtureRepo, ledgers, runHook, sandbox } from './hook-golden.mjs'

test('a session with or without a host env file starts without a publish warning', t => {
  const box = sandbox(t)
  const file = path.join(box.top, 'env')
  writeFileSync(file, 'export KEEP=unchanged\n')
  for (const [id, env] of [['without', {}], ['with', { CLAUDE_ENV_FILE: file }]]) {
    const repo = fixtureRepo(box, id, { 'notes.txt': 'ready\n' })
    const run = runHook(box, repo, id, { hook_event_name: 'SessionStart', source: 'startup' }, env)
    assert.equal(run.exit, 0, run.stderr)
    assert.doesNotMatch(JSON.stringify(run.stdout) + run.stderr, /is not armed in this session/)
    const events = ledgers(repo)[`sessions/${id}.jsonl`]
    assert.ok(events.some(row => row.event === 'session.started'), JSON.stringify(events))
    // The diagnostic for optional post-commit tracking stays in the ledger.
    const unavailable = events.find(row => row.event === 'publish.unarmed')
    if (id === 'without') assert.equal(unavailable?.reason, 'CLAUDE_ENV_FILE is not set')
    else if (unavailable) assert.match(unavailable.reason, /git here does not list a config-based hook/)
    else assert.ok(events.some(row => row.event === 'publish.offered'))
  }
  const exports = readFileSync(file, 'utf8')
  assert.match(exports, /^export KEEP=unchanged\n/)
  assert.doesNotMatch(exports, /prepare-commit-msg|pre-push|qh-publish-(?:commit|push)/)
})
