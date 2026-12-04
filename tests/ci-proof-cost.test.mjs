import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

import { changedGuides } from '../scripts/landing-class.mjs'
import { cacheKey } from '../scripts/mutate.mjs'
const runner = fileURLToPath(new URL('../scripts/mutate.mjs', import.meta.url))

function campaignFixture(t, extraTest = '') {
  const cwd = mkdtempSync(path.join(tmpdir(), 'qh-cache-input-'))
  t.after(() => rmSync(cwd, { recursive: true, force: true }))
  mkdirSync(path.join(cwd, 'tests'))
  const write = (file, contents) => writeFileSync(path.join(cwd, file), contents)
  const read = file => readFileSync(path.join(cwd, file), 'utf8')
  write('subject.mjs', 'export const value = 1\n')
  const assertion = "import assert from 'node:assert/strict'\nexport const check = value => assert.equal(value, 1)\n"
  write('tests/helper.mjs', assertion)
  write('tests/value.test.mjs', "import test from 'node:test'\nimport { check } from './helper.mjs'\nimport { value } from '../subject.mjs'\ntest('expected value', () => check(value))\n" + extraTest)
  const entry = { label: 'wrong value', file: 'subject.mjs', from: 'value = 1', to: 'value = 2', tests: ['tests/value.test.mjs'] }
  write('tests/mutations.json', JSON.stringify({ mutations: [entry] }))
  for (const args of [['init', '-q'], ['add', '.'], ['commit', '-qm', 'fixture', '--no-verify']]) {
    const git = spawnSync('git', ['-c', 'user.name=QH', '-c', 'user.email=test@example.invalid', ...args], { cwd, encoding: 'utf8', timeout: 30_000 })
    assert.equal(git.status, 0, git.stderr)
  }
  const campaign = (args = [], env = {}) => spawnSync(process.execPath, [runner, '--root', cwd, ...args], {
    cwd, encoding: 'utf8', timeout: 60_000, env: { ...process.env, QUALITY_HARNESS_MUTATE_LOCK: '', GITHUB_ACTIONS: 'true', ...env },
  })
  return { write, read, entry, assertion, campaign }
}

test('a cached kill is measured again when only the imported assertion changes', t => {
  const { write, assertion, campaign } = campaignFixture(t)
  const first = campaign([], { GITHUB_RUN_ID: '101', GITHUB_RUN_ATTEMPT: '1' })
  assert.equal(first.status, 0, first.stderr)
  assert.match(first.stdout, /^RED\s+wrong value/m)
  const second = campaign([], { GITHUB_RUN_ID: '202', GITHUB_RUN_ATTEMPT: '2' })
  assert.equal(second.status, 0, second.stderr)
  assert.match(second.stdout, /^REUSED\s+wrong value/m)
  write('tests/helper.mjs', 'export const check = () => {}\n')
  const third = campaign()
  assert.equal(third.status, 1, third.stdout + third.stderr)
  assert.match(third.stdout, /^GREEN\s+wrong value/m)
  write('tests/helper.mjs', assertion)
  assert.match(campaign().stdout, /^RED\s+wrong value/m)
  const ignored = campaign([], { NODE_OPTIONS: '--test-skip-pattern=expected' })
  assert.doesNotMatch(ignored.stdout, /^REUSED\s/m)
  assert.match(ignored.stdout, /UNPROVEN|STALE/)
  write('tests/helper.mjs', "export const check = () => { throw Error('failed baseline') }\n")
  const unproven = campaign(['--require-red'])
  assert.equal(unproven.status, 1, unproven.stdout + unproven.stderr)
  assert.match(unproven.stdout, /^UNPROVEN\s+wrong value/m)
})

test('the runner measures only what it narrowed, fresh, with a matching cache record', t => {
  const { read, write, entry, campaign } = campaignFixture(t, "test('value is a number', () => check(typeof value === 'number' ? 1 : 0))\n")
  const first = campaign(['--in-place'])
  assert.equal(first.status, 0, first.stderr)
  const cache = JSON.parse(read('.mutation-cache.json'))
  const record = cache.entries[cacheKey(entry, read)]
  assert.deepEqual(record.killers, ['expected value'])
  // Keep the measured checkout and runtime intact. This proposed test passes
  // with either value, so only a new measurement can justify writing the pattern.
  record.killers = ['value is a number']
  const proposed = { ...entry, only: '^(?:value is a number)$' }
  cache.entries[cacheKey(proposed, read)] = { ...record }
  write('.mutation-cache.json', JSON.stringify(cache))
  const narrowed = campaign(['--narrow', '--write'])
  assert.equal(narrowed.status, 1, narrowed.stdout + narrowed.stderr)
  assert.match(narrowed.stdout, /^UNDONE\s+wrong value/m)
  assert.deepEqual(JSON.parse(read('tests/mutations.json')).mutations, [entry])
})

test('Windows requires the pinned CLI and validation precedes the mutation matrix', () => {
  const workflow = readFileSync(new URL('../.github/workflows/selftest.yml', import.meta.url), 'utf8')
  const windows = workflow.split('\n  windows:\n')[1].split('\n  mutation-cache-seed:\n')[0]
  assert.match(windows, /npm install -g @anthropic-ai\/claude-code@"\$CLAUDE_CODE_VERSION"/)
  assert.match(windows, /QUALITY_HARNESS_REQUIRE_CLI: '1'/)
  assert.match(workflow, /\n  mutation-cache-seed:\n(?:    .*\n)*?    needs: plugin-validate\n/)
})

test('the guide-only path requires the exact PR merge and regular guide modifications', () => {
  const cwd = mkdtempSync(path.join(tmpdir(), 'qh-guide-merge-'))
  try {
    const git = (...args) => {
      const result = spawnSync('git', ['-c', 'user.name=QH', '-c', 'user.email=test@example.invalid', ...args], { cwd, encoding: 'utf8', timeout: 30_000 })
      assert.equal(result.status, 0, result.stderr)
      return result.stdout.trim()
    }
    const write = (file, contents) => writeFileSync(path.join(cwd, file), contents)
    git('init', '-q', '-b', 'base')
    write('README.md', 'original')
    git('add', '.')
    git('commit', '-qm', 'base', '--no-verify')
    const base = git('rev-parse', 'HEAD')
    git('checkout', '-qb', 'topic')
    write('README.md', 'guide')
    git('commit', '-qam', 'guide', '--no-verify')
    const env = { GITHUB_EVENT_NAME: 'pull_request', GITHUB_EVENT_PATH: path.join(cwd, '.git', 'event.json') }
    const merge = () => {
      const head = git('rev-parse', 'topic')
      git('checkout', '-q', '-B', 'preview', base)
      git('merge', '--no-ff', '--no-edit', 'topic')
      env.GITHUB_SHA = git('rev-parse', 'HEAD')
      write('.git/event.json', JSON.stringify({ pull_request: { base: { sha: base }, head: { sha: head } } }))
    }
    merge()
    assert.deepEqual(changedGuides(cwd, env), ['README.md'])
    assert.equal(changedGuides(cwd, { ...env, GITHUB_SHA: base }), null)
    assert.equal(changedGuides(cwd, { ...env, GITHUB_EVENT_NAME: 'workflow_dispatch' }), null)
    git('checkout', '-q', 'topic')
    write('task.md', 'executable acceptance')
    git('add', '.')
    git('commit', '-qm', 'mixed', '--no-verify')
    merge()
    assert.equal(changedGuides(cwd, env), null)
  } finally { rmSync(cwd, { recursive: true, force: true }) }
})
