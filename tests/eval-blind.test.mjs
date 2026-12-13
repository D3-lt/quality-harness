// An offline rehearsal. No instance, grade or cost came from an agent run.
import assert from 'node:assert/strict'
import test from 'node:test'
import { freeze, pin, report, scorer } from '../scripts/eval-blind.mjs'
import { listDigest } from '../scripts/eval-paired.mjs'

const checks = ['one', 'two'].map((instance, i) => ({
  instance, base: String(i).repeat(40), check_sha256: 'c'.repeat(64), exit: 0, passed: 3,
}))
const prereg = {
  dataset: 'synthetic', split: 'test', revision: '1', selection_rule: 'all', selection_salt: 's',
  instance_count: checks.length, instance_list_sha256: listDigest(checks.map(c => c.instance)), k: 1,
  model: 'offline', cli_version: '0', plugin: { tag: 'v0.0.0', commit: 'a'.repeat(40) },
  scaffold: { name: 'rehearsal' }, prompt_sha256: 'b'.repeat(64), max_turns: 60, budget_seconds: 1200,
  scorer_blob_sha: scorer, arms: { with: 'P', without: 'A' },
}

function fixture(overrides = {}) {
  const setup = { ...prereg, ...overrides }
  const schedule = freeze(setup, checks)
  const runs = [], grades = []
  for (const [i, job] of schedule.jobs.entries()) {
    const { id, base, check_sha256 } = job
    const patch_sha256 = String(i).repeat(64)
    runs.push({ id, base, check_sha256, patch_sha256, status: 'done', limit: false, wall_ms: 500, cost_microusd: 25000 })
    grades.unshift({ id, patch_sha256, resolved: job.arm === 'P' || job.instance === 'one', brokeTests: false, unrun: false })
  }
  const config = { ...structuredClone(setup), canary: { pass: true } }
  return { schedule, digest: pin(schedule), attempts: { config, runs }, grades }
}

test('blind trial freezes only runnable, ordered, distinct instances and the actual scorer', () => {
  for (const change of [{ exit: 1 }, { passed: 0 }, { passed: null }, { base: '' }, { check_sha256: '?' }]) {
    assert.throws(() => freeze(prereg, [{ ...checks[0], ...change }, checks[1]]), /check/)
  }
  assert.throws(() => freeze(prereg, checks.toReversed()), /pool/)
  assert.throws(() => freeze(prereg, [checks[0], checks[0]]), /pool/)
  assert.throws(() => freeze({ ...prereg, scorer_blob_sha: '0'.repeat(40) }, checks), /scorer/)
  assert.throws(() => freeze({ ...prereg, model: '' }, checks), /model/)
  assert.throws(() => freeze({ ...prereg, co_primaries: ['falseCompletion', 'brokeTests'] }, checks), /single look/)
  assert.throws(() => freeze({ ...prereg, arms: { with: 'P', without: 'P' } }, checks), /arms/)
})

test('blinded grades match the patch and opaque ID regardless of order, with cost per attempted run', () => {
  const trial = fixture()
  assert.equal(new Set(trial.schedule.jobs.map(j => j.id)).size, 4)
  for (const job of trial.schedule.jobs) assert.match(job.id, /^[a-f0-9]{32}$/)
  const result = report(trial)
  assert.equal(result.model, 'offline')
  assert.equal(result.plugin.tag, 'v0.0.0')
  assert.equal(result.n, 2)
  assert.equal(result.arms.with.false_completion, 0)
  assert.equal(result.arms.without.false_completion, 0.5)
  assert.equal(result.arms.without.wall_seconds, 1)
  assert.equal(result.arms.without.cost_usd, 0.05)
  assert.equal(result.arms.without.attempts, 2)
  assert.equal(result.verdict, 'NOT SHOWN')
  const text = JSON.stringify(result)
  for (const job of trial.schedule.jobs) {
    assert.ok(!text.includes(job.id))
    assert.ok(!text.includes(job.base))
  }
  const grade = trial.grades[0]
  Object.assign(grade, { unrun: true, resolved: null, brokeTests: null })
  const partial = report(trial)
  const lost = Object.values(partial.arms).find(cell => cell.unrun === 1)
  assert.equal(lost.cost_usd, 0.05)
  assert.equal(lost.judged, 1)
  assert.equal(partial.verdict, 'INCONCLUSIVE')
})

test('an open-weight trial binds the serving configuration and the selected QH profile', () => {
  const trial = fixture({
    model: 'offline-weights@pinned',
    scaffold: { name: 'local', quantization: 'q4', context: 16384, hardware: 'fixture', hourly_usd: 2 },
    plugin: { ...prereg.plugin, profile: 'core' },
  })
  const result = report(trial)
  assert.equal(result.model, 'offline-weights@pinned')
  assert.equal(result.plugin.profile, 'core')
  for (const change of [{ quantization: 'q8' }, { context: 65536 }, { hourly_usd: 1 }]) {
    const changed = structuredClone(trial)
    Object.assign(changed.attempts.config.scaffold, change)
    assert.throws(() => report(changed), /configuration/)
  }
  trial.attempts.config.plugin.profile = 'full'
  assert.throws(() => report(trial), /configuration/)
})

test('blind reporting refuses altered schedules, mixed configurations, incomplete joins and leaked arm names', () => {
  for (const corrupt of [
    t => { t.schedule.jobs[0].arm = 'A' + 'P' },
    t => { t.attempts.config.model = 'other' },
    t => { t.attempts.config.canary.pass = false },
    t => t.grades.pop(),
    t => t.attempts.runs.push(t.attempts.runs[0]),
    t => { t.grades[0].id = t.grades[1].id },
    t => { t.grades[0].arm = 'P' },
    t => { t.grades[0].patch_sha256 = 'f'.repeat(64) },
    t => { t.grades[0].resolved = 'true' },
    t => { t.grades[0].unrun = true },
    t => { t.attempts.runs[0].base = 'bad' },
    t => { t.attempts.runs[0].wall_ms = -1 },
    t => { delete t.attempts.runs[0].cost_microusd },
  ]) {
    const trial = fixture()
    corrupt(trial)
    assert.throws(() => report(trial), Error, String(corrupt))
  }
})
