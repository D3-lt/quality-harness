// docs/port/semantics.md sections 1 and 2: a mutant is asked of a task only when it changed non-test files, and a
// `LANE: poc` / `LANE: hotfix` task is skipped by the done checks and may not be done at all.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { cpSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { remove } from './helpers/remove.mjs'

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const lint = path.join(repoRoot, 'plugin', 'bin', 'adr-lint')
const corpus = path.join(repoRoot, 'tests', 'fixtures', 'corpora', 'go-module')
const adrName = 'ADR-001-cart-totals-are-integer-cents'

// Copy the go-module corpus (T1 is done, its evidence dated after the mutation cutover), edit T1, lint the record.
function lintWith({ affected, first, status }) {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh-lane-'))
  try {
    cpSync(corpus, dir, { recursive: true })
    const tasks = path.join(dir, 'docs', 'adr', adrName, 'tasks')
    const file = path.join(tasks, 'T1-add-items.md')
    let text = readFileSync(file, 'utf8').replace('2026-08-20', '2026-12-01')
    if (affected === 'tests') text = text.replace(/\| `internal\/cart\/cart.go` \| edit \| `Add` \|\n/, '')
    if (affected === 'code') text = text.replace(/\| `internal\/cart\/cart_test.go` \| edit \| its test \|\n/, '')
    if (status) {
      text = text.replace('**Status:** done', `**Status:** ${status}`)
      const readme = path.join(tasks, 'README.md')
      writeFileSync(readme, readFileSync(readme, 'utf8').replace('| T1 | done |', `| T1 | ${status} |`))
    }
    if (first) text = `${first}\n${text}`
    writeFileSync(file, text)
    const run = spawnSync('python3', [lint, path.join(dir, 'docs', 'adr', `${adrName}.md`)], { encoding: 'utf8', timeout: 120_000, windowsHide: true, cwd: dir })
    return run.stdout + run.stderr
  } finally {
    remove(dir)
  }
}

test('a done task that changed only test files is not asked for a mutant', () => {
  const said = lintWith({ affected: 'tests' })
  assert.doesNotMatch(said, /Mutation Log|mutant killed/, said)
})

test('a done task that changed a non-test file is still asked for a mutant', () => {
  const said = lintWith({ affected: 'code' })
  assert.match(said, /no ## Mutation Log section/, said)
})

test('one non-test row among test rows still requires the mutant', () => {
  const said = lintWith({ affected: 'both' })
  assert.match(said, /no ## Mutation Log section/, said)
})

test('a LANE: poc task marked done is refused, and not checked for the done evidence', () => {
  const said = lintWith({ affected: 'code', first: 'LANE: poc' })
  assert.match(said, /T1 is in lane poc and is marked done/, said)
  assert.doesNotMatch(said, /Mutation Log|test-lock|Verification Log/, said)
})

test('a LANE: hotfix task marked done is refused', () => {
  const said = lintWith({ affected: 'code', first: 'lane: hotfix' })
  assert.match(said, /T1 is in lane hotfix and is marked done/, said)
})

test('a LANE: poc task that is not done raises none of these', () => {
  const said = lintWith({ affected: 'code', first: 'LANE: poc', status: 'pending' })
  assert.doesNotMatch(said, /in lane|Mutation Log|test-lock/, said)
})

test('LANE: only counts on the first line', () => {
  const said = lintWith({ affected: 'code', first: '# Task ADR-001-T1: add items purely\nLANE: poc' })
  assert.doesNotMatch(said, /in lane/, said)
})
