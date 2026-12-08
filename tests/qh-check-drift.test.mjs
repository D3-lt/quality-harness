// docs/port/drift.md: qh-check reports tests that reach outside as advice after a full check, and fails a pass only when the
// project says {"drift": "block"}. The binary is a seam (`drift`), as `platform` is for the shell.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { after, test } from 'node:test'
import { driftReport } from '../plugin/scripts/drift-command.mjs'
import { runCheck } from '../plugin/scripts/qh-check.mjs'

const scratch = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), 'qh-check-drift-')))
after(() => rmSync(scratch, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }))
const sink = () => { const chunks = []; return { write: chunk => { chunks.push(String(chunk)); return true }, text: () => chunks.join('') } }

let n = 0
function project(config = {}) {
  const dir = path.join(scratch, `p${n++}`)
  mkdirSync(dir, { recursive: true })
  assert.equal(spawnSync('git', ['init', '-q', dir], { encoding: 'utf8', timeout: 10_000, windowsHide: true }).status, 0)
  writeFileSync(path.join(dir, 'check.mjs'), 'console.log("ok")\n')
  writeFileSync(path.join(dir, '.quality-harness.json'), JSON.stringify({ check: 'node check.mjs', ...config }))
  return dir
}
const found = { lines: ['a.test.js:1: fetch in a unit test: wrap it (fake clock / fake service)'], count: 1 }
async function run(dir, drift, extra = {}) {
  const err = sink()
  const exit = await runCheck({ cwd: dir, stdout: sink(), stderr: err, env: { ...process.env }, again: true, drift, ...extra })
  return { exit, said: err.text() }
}

test('a finding is advice: the passing check keeps exit 0 and the lines are said', async () => {
  const { exit, said } = await run(project(), () => ({ ...found, block: false }))
  assert.equal(exit, 0)
  assert.match(said, /qh-check: drift: 1 call\(s\)/)
  assert.match(said, /a\.test\.js:1: fetch in a unit test/)
})

test('"drift": "block" fails an otherwise passing check', async () => {
  const { exit, said } = await run(project({ drift: 'block' }), () => ({ ...found, block: true }))
  assert.equal(exit, 1)
  assert.match(said, /drift is "block"/)
})

// A pass is recorded only when the check's final exit is 0: a drift block decided after the ledger row left a pass behind,
// and the next run on the same tree reused it ("already passed") without scanning again.
test('"drift": "block" is not cached as a pass: a second run on the same tree runs and fails again', async () => {
  const dir = project({ drift: 'block' })
  let scans = 0
  const drift = () => { scans++; return { ...found, block: true } }
  const env = { ...process.env, QUALITY_HARNESS_CHECK_AGAIN: '0' }
  const first = await run(dir, drift, { again: false, env })
  const second = await run(dir, drift, { again: false, env })
  assert.equal(first.exit, 1)
  assert.equal(second.exit, 1)
  assert.doesNotMatch(second.said, /already passed/)
  assert.equal(scans, 2)
})

test('no finding, no line; a fast run does not look', async () => {
  assert.doesNotMatch((await run(project(), () => null)).said, /drift/)
  const dir = project({ fastCheck: 'node check.mjs' })
  let looked = false
  await run(dir, () => { looked = true; return found }, { fast: true })
  assert.equal(looked, false)
})

test('driftReport: exit 1 with lines is a report; 0, 2, an error and a missing binary are null; block comes from the config', () => {
  const dir = project({ drift: 'block' })
  const ran = (status, stdout = '', error) => () => ({ status, stdout, error })
  const r = driftReport(dir, ran(1, 'x.test.js:3: fetch in a unit test: wrap it\n'), 'qh-drift')
  assert.deepEqual(r, { lines: ['x.test.js:3: fetch in a unit test: wrap it'], count: 1, block: true })
  assert.equal(driftReport(project(), ran(1, 'x:1: fetch\n'), 'qh-drift').block, false)
  for (const bad of [ran(0, 'x\n'), ran(2, 'x\n'), ran(null, '', new Error('ENOENT')), ran(1, '')]) assert.equal(driftReport(dir, bad, 'qh-drift'), null)
  const many = driftReport(dir, ran(1, Array.from({ length: 25 }, (_, i) => `f:${i}: fetch`).join('\n')), 'qh-drift')
  assert.equal(many.count, 25)
  assert.equal(many.lines.length, 21)
  assert.equal(many.lines.at(-1), '+5 more')
})
