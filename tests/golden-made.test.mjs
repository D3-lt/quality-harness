// docs/port/golden/made.sh stages a fixture copy in a git of its own. Two routes wrote the fixture into the caller's
// index instead, and a commit took the staged renames: a copied tree that carried a `.git` naming the caller's git (the
// golden compare run over this checkout), and GIT_INDEX_FILE or GIT_DIR inherited from a git hook or a tool. Here an
// outer repository the test creates is that caller: its index must come out byte-identical, and the copy must still
// be staged in its own git. Both repositories are the test's (CLAUDE.md §9).
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { testBash } from './helpers/bash.mjs'
import { remove } from './helpers/remove.mjs'

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const madeScript = join(repoRoot, 'docs', 'port', 'golden', 'made.sh').replaceAll('\\', '/')
const git = (cwd, env, ...args) => spawnSync('git', args, { cwd, env, encoding: 'utf8', timeout: 30_000, windowsHide: true })

for (const route of ['GIT_INDEX_FILE', 'GIT_DIR', 'a .git in the fixture']) {
  test(`made.sh leaves the caller's index alone: ${route}`, t => {
    const dir = mkdtempSync(join(tmpdir(), 'qh-made-'))
    t.after(() => remove(dir))
    const outer = join(dir, 'outer')
    mkdirSync(outer)
    assert.equal(git(outer, process.env, 'init', '-q').status, 0)
    writeFileSync(join(outer, 'kept.md'), 'kept\n')
    assert.equal(git(outer, process.env, 'add', 'kept.md').status, 0)
    const index = join(outer, '.git', 'index')
    const before = readFileSync(index)
    const fixture = join(dir, 'fixture')
    mkdirSync(join(fixture, 'docs', 'adr'), { recursive: true })
    writeFileSync(join(fixture, 'docs', 'adr', 'ADR-001-a.md'), '# ADR-001: A\n')
    const env = { ...process.env }
    if (route === 'GIT_INDEX_FILE') env.GIT_INDEX_FILE = index
    if (route === 'GIT_DIR') env.GIT_DIR = join(outer, '.git')
    // what a worktree checkout holds: a gitfile naming the real git directory
    if (route === 'a .git in the fixture') writeFileSync(join(fixture, '.git'), `gitdir: ${join(outer, '.git')}\n`)
    const copy = join(dir, 'copy')
    const ran = spawnSync(testBash(), ['-c', '. "$1"; made "$2" "$3"', 'made', madeScript, fixture, copy],
      { cwd: outer, env, encoding: 'utf8', timeout: 60_000, windowsHide: true })
    assert.equal(ran.status, 0, ran.stdout + ran.stderr)
    assert.deepEqual(readFileSync(index), before, "the caller's index changed")
    const clean = { ...process.env }
    delete clean.GIT_INDEX_FILE
    delete clean.GIT_DIR
    assert.equal(git(copy, clean, 'ls-files').stdout, 'docs/adr/ADR-001-a.md\n')
  })
}
