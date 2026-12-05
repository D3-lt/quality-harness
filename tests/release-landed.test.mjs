// A release resumed after its landing took the full check and the dead-code scan again before asking for its outside run:
// v3.8.67 ran the gate four more times after landing, at load 20-35, and a contended retake stopped it twice with nothing
// left to push (the owner, 2026-11-03). A sha whose check passed here and that is on main takes neither again; every other
// sha still does. Against the shared fake world, which never writes this repository (CLAUDE.md §9).
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { checkedPasses } from '../scripts/release.mjs'
import { remove } from './helpers/remove.mjs'
import { landPush, pushed, SHA, tagged, world } from './helpers/release-world.mjs'

const checked = calls => calls.filter(line => line.startsWith('node plugin/scripts/qh-check.mjs')).length
const scanned = calls => calls.includes('bash scripts/dead-code-scan.sh')

test('a release candidate commits on the fast check and runs the full check once on its commit before landing', t => {
  const repo = mkdtempSync(path.join(os.tmpdir(), 'qh-release-candidate-'))
  t.after(() => remove(repo))
  const cli = fileURLToPath(new URL('../plugin/scripts/qh-check.mjs', import.meta.url))
  const env = { ...process.env, QUALITY_HARNESS_STATE_DIR: path.join(repo, '.git', 'qh-state'),
    QUALITY_HARNESS_LEASE_DIR: path.join(repo, '.git', 'leases') }
  const run = (cmd, args, extra = {}) => spawnSync(cmd, args, {
    cwd: repo, env: { ...env, ...extra }, encoding: 'utf8', timeout: 30_000, windowsHide: true,
  })
  const git = (...args) => {
    const result = run('git', args)
    assert.equal(result.status, 0, result.stderr)
    return result.stdout.trim()
  }
  git('init', '-q')
  git('config', 'user.name', 'Release test')
  git('config', 'user.email', 'release@example.test')
  git('commit', '--allow-empty', '-qm', 'base')
  const project = JSON.parse(readFileSync(new URL('../.quality-harness.json', import.meta.url), 'utf8'))
  assert.ok(project.fastCheck && project.fastCheck !== project.check, 'without a separate fast check, commit falls back to the full one')
  writeFileSync(path.join(repo, '.quality-harness.json'), JSON.stringify({
    fastCheck: 'node probe.cjs fast', check: 'node probe.cjs full',
  }))
  writeFileSync(path.join(repo, 'probe.cjs'), [
    "const lane = process.argv[2]",
    "const sha = require('node:child_process').execFileSync('git', ['rev-parse', 'HEAD'], { encoding: 'utf8', timeout: 5000 }).trim()",
    "require('node:fs').appendFileSync('.git/runs', lane + ' ' + sha + '\\n')",
    "if (lane === 'full' && process.env.QUALITY_HARNESS_REQUIRE_CLI !== '1') process.exit(1)",
    "if (lane === 'full' && process.env.QH_SELFTEST_DRY === '1') process.exit(1)",
  ].join('\n'))
  git('add', '.')
  const parent = git('rev-parse', 'HEAD')
  const commit = run(process.execPath, [cli, '--commit', '-m', 'candidate'])
  assert.equal(commit.status, 0, commit.stderr)
  const candidate = git('rev-parse', 'HEAD')
  const runs = () => readFileSync(path.join(repo, '.git', 'runs'), 'utf8').trim().split('\n')
  assert.notEqual(candidate, parent)
  assert.deepEqual(runs(), ['fast ' + parent])

  const dry = process.env.QH_SELFTEST_DRY
  t.after(() => dry === undefined ? delete process.env.QH_SELFTEST_DRY : process.env.QH_SELFTEST_DRY = dry)
  process.env.QH_SELFTEST_DRY = '1'
  const release = world({ sha: candidate, origin: parent, runFull: (args, { env: childEnv }) =>
    run(process.execPath, [cli, ...args.slice(1)], {
      QUALITY_HARNESS_REQUIRE_CLI: childEnv.QUALITY_HARNESS_REQUIRE_CLI, QH_SELFTEST_DRY: childEnv.QH_SELFTEST_DRY,
    }) })
  assert.equal(release.run(), 0, release.said.join('\n'))
  assert.deepEqual(runs(), ['fast ' + parent, 'full ' + candidate])
  assert.ok(release.calls.includes(`git push origin ${candidate}:refs/heads/main`))
})

test('a change of HEAD after the release check stops landing before a push or receipt', () => {
  const release = world({ origin: 'b'.repeat(40), runFull() {
    release.state.head = 'c'.repeat(40)
    return { status: 0 }
  } })
  const status = release.run()
  assert.ok(!release.calls.some(call => call.startsWith('git push ')), 'no push of a different SHA')
  assert.equal(status, 2)
  assert.ok(release.said.some(line => line.includes('candidate') && line.includes(release.state.head)))
  assert.equal(release.state.recorded, undefined)
})

test('a landed sha whose check passed here takes no second check or scan, and every other sha still does', () => {
  const resumed = world({ checkedPasses: [SHA], runs: [[landPush()]] })
  assert.equal(resumed.run(), 0, resumed.said.join('\n'))
  assert.equal(checked(resumed.calls), 0, 'no second full check')
  assert.ok(!scanned(resumed.calls), 'no second dead-code scan')
  assert.ok(tagged(resumed.calls) && !pushed(resumed.calls))
  assert.match(resumed.said.join('\n'), /already on main and its full check and dead-code scan passed here/)
  // On main but never checked here (landed by land.mjs alone): the check and the scan are taken.
  const unchecked = world({ runs: [[landPush()]] })
  assert.equal(unchecked.run(), 0, unchecked.said.join('\n'))
  assert.equal(checked(unchecked.calls), 1)
  assert.ok(scanned(unchecked.calls))
  // Checked here but not yet on main: the check is taken right before the push, as before.
  const unlanded = world({ checkedPasses: [SHA], origin: 'b'.repeat(40) })
  assert.equal(unlanded.run(), 0, unlanded.said.join('\n'))
  assert.equal(checked(unlanded.calls), 1)
  assert.ok(pushed(unlanded.calls))
})

test('a sha is recorded only after its check and scan passed uncontended', () => {
  const fresh = world({ origin: 'b'.repeat(40) })
  assert.equal(fresh.run(), 0, fresh.said.join('\n'))
  assert.deepEqual(fresh.state.recorded, [SHA])
  const red = world({ origin: 'b'.repeat(40), check: 1 })
  assert.equal(red.run(), 1)
  assert.equal(red.state.recorded, undefined, 'a red check records nothing')
  const dead = world({ origin: 'b'.repeat(40), deadCode: 1 })
  assert.equal(dead.run(), 1)
  assert.equal(dead.state.recorded, undefined, 'a dead-code finding records nothing')
  const twice = world({ origin: 'b'.repeat(40), loads: [12, 3, 2, 12] })
  assert.equal(twice.run(), 2)
  assert.equal(twice.state.recorded, undefined, 'a pass contended twice records nothing')
})

test('the record lives in the state directory, and an unreadable line in it records nothing', () => {
  const repo = mkdtempSync(path.join(os.tmpdir(), 'qh-release-checks-'))
  try {
    assert.equal(spawnSync('git', ['init', '-q', repo], { timeout: 30_000, windowsHide: true }).status, 0)
    const env = process.env.QUALITY_HARNESS_STATE_DIR
    delete process.env.QUALITY_HARNESS_STATE_DIR
    try {
      const store = checkedPasses(repo)
      assert.equal(store.has(SHA), false)
      store.add(SHA)
      assert.equal(store.has(SHA), true)
      assert.equal(checkedPasses(repo).has('b'.repeat(40)), false)
      writeFileSync(path.join(repo, '.git', 'quality-harness', 'release-checks.jsonl'), `not json\n{"sha":"${'c'.repeat(40)}"}\n`)
      assert.equal(checkedPasses(repo).has('c'.repeat(40)), true)
      assert.equal(checkedPasses(repo).has(SHA), false)
    } finally {
      if (env === undefined) delete process.env.QUALITY_HARNESS_STATE_DIR
      else process.env.QUALITY_HARNESS_STATE_DIR = env
    }
  } finally { remove(repo) }
})
