// proposal.md §3, §7: `qh-check --commit` runs the declared `fastCheck` or nothing; the full check runs once, at the
// pre-merge gate (plugin/scripts/pre-merge-gate.sh), never per commit.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const qhCheck = join(repoRoot, 'plugin', 'scripts', 'qh-check.mjs')
const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^GIT_CONFIG|^CLAUDE_CODE_SESSION_ID$|^QUALITY_HARNESS_STATE_DIR$/.test(key)))
const git = (cwd, ...args) => {
  const run = spawnSync('git', args, { cwd, env, encoding: 'utf8', windowsHide: true, timeout: 30_000 })
  assert.equal(run.status, 0, `git ${args.join(' ')}: ${run.stderr}`)
  return run.stdout.trim()
}

// A repository whose declared check leaves `ran-<name>` behind when it runs; `fast` adds a fastCheck.
function project({ fast = false } = {}) {
  const dir = mkdtempSync(join(os.tmpdir(), 'qh-commit-nofull-'))
  git(dir, 'init', '-q')
  git(dir, 'config', 'user.email', 't@example.invalid')
  git(dir, 'config', 'user.name', 't')
  git(dir, 'config', 'commit.gpgsign', 'false')
  writeFileSync(join(dir, 'full.mjs'), "import fs from 'node:fs'\nfs.writeFileSync('ran-full', '')\n")
  writeFileSync(join(dir, 'fast.mjs'), "import fs from 'node:fs'\nfs.writeFileSync('ran-fast', '')\n")
  writeFileSync(join(dir, '.quality-harness.json'), JSON.stringify({ check: 'node full.mjs', ...(fast ? { fastCheck: 'node fast.mjs' } : {}) }))
  writeFileSync(join(dir, '.gitignore'), 'ran-*\n*.log\n')
  writeFileSync(join(dir, 'a.txt'), 'one\n')
  git(dir, 'add', '-A')
  git(dir, 'commit', '-q', '-m', 'start')
  return dir
}
const commit = (dir, message) => spawnSync(process.execPath, [qhCheck, '--commit', '-m', message], { cwd: dir, env, encoding: 'utf8', windowsHide: true, timeout: 120_000 })

test('--commit with no fastCheck commits and does not run the full check', () => {
  const dir = project()
  try {
    writeFileSync(join(dir, 'a.txt'), 'two\n')
    git(dir, 'add', 'a.txt')
    const run = commit(dir, 'two')
    assert.equal(run.status, 0, run.stdout + run.stderr)
    assert.equal(git(dir, 'log', '-1', '--format=%s'), 'two', 'the commit was made')
    assert.equal(existsSync(join(dir, 'ran-full')), false, 'the full check ran per commit')
    assert.match(run.stderr, /full check runs at the pre-merge gate/, 'it says where the full check went')
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('--commit with a fastCheck still runs the fastCheck and not the full check', () => {
  const dir = project({ fast: true })
  try {
    writeFileSync(join(dir, 'a.txt'), 'two\n')
    git(dir, 'add', 'a.txt')
    const run = commit(dir, 'two')
    assert.equal(run.status, 0, run.stdout + run.stderr)
    assert.equal(existsSync(join(dir, 'ran-fast')), true, 'the fastCheck ran')
    assert.equal(existsSync(join(dir, 'ran-full')), false, 'the full check ran per commit')
  } finally { rmSync(dir, { recursive: true, force: true }) }
})
