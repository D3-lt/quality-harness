// A tool that walks the repository reads only the repository's own records and tasks. This repository keeps
// deliberately broken corpora under docs/port/golden/negative/ (a task that is a dangling link, a README that is a
// directory), and a fixture or golden tree holds no record of the repository (record.UNINTERESTING_DIRECTORY).
// scripts/test-locks.py read such a task and died with a traceback; `adr-debt docs/adr docs` stopped at exit 2 on such
// a README. Each case is built in a repository the test creates (CLAUDE.md §9), and each beside its dirty twin: a real
// lock is still found, a real task that cannot be read is still could-not-look, a real record's debt is still reported.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { copyFileSync, cpSync, mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { runPython } from '../scripts/python-interpreter.mjs'
import { remove } from './helpers/remove.mjs'

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const golden = join('docs', 'port', 'golden', 'negative')
const git = (cwd, ...args) => spawnSync('git', args, { cwd, encoding: 'utf8', timeout: 30_000, windowsHide: true })

// A file git lists and the disk does not hold: what a dangling link is to a reader, on every platform.
function listedAndMissing(dir, rel) {
  mkdirSync(join(dir, dirname(rel)), { recursive: true })
  writeFileSync(join(dir, rel), '# T1\n')
  assert.equal(git(dir, 'add', '--', rel).status, 0)
  rmSync(join(dir, rel))
}

test('test-locks skips a broken task under a golden tree and still names a real lock', t => {
  const dir = mkdtempSync(join(tmpdir(), 'qh-neg-locks-'))
  t.after(() => remove(dir))
  const adr = readdirSync(join(repoRoot, 'docs', 'adr')).find(name => /^ADR-068-/.test(name) && !name.endsWith('.md'))
  const task = join('docs', 'adr', adr, 'tasks', 'T2-sessionstart-says-git-not-armed.md')
  mkdirSync(join(dir, dirname(task)), { recursive: true })
  copyFileSync(join(repoRoot, task), join(dir, task))
  cpSync(join(repoRoot, 'docs', 'adr', 'locks'), join(dir, 'docs', 'adr', 'locks'), { recursive: true })
  assert.equal(git(dir, 'init', '-q').status, 0)
  listedAndMissing(dir, join(golden, 'task-dangling-link', 'docs', 'adr', 'ADR-001-x', 'tasks', 'T1-locked.md'))
  const run = () => runPython([join(repoRoot, 'scripts', 'test-locks.py'), 'tests/lifecycle.test.mjs', 'the nag says what changed', '--root', dir],
    { encoding: 'utf8', timeout: 60_000, windowsHide: true })
  const clean = run()
  assert.equal(clean.status, 0, clean.stderr)
  assert.doesNotMatch(clean.stdout + clean.stderr, /Traceback/)
  // A skip is said, with the path it left out: a real task under such a directory is never dropped silently.
  assert.match(clean.stdout, /^test-locks: 1 path\(s\) skipped under fixture or generated directories: docs\/port\/golden\/negative\/task-dangling-link\/docs\/adr\/ADR-001-x\/tasks\/T1-locked\.md$/m)
  assert.match(clean.stdout, /^reported: the nag says what changed in a form a person can read ← ADR-068 T2$/m)
  assert.match(clean.stdout, /^1 lock\(s\) on tests\/lifecycle\.test\.mjs$/m)
  // The twin: the same missing file in the real corpus is could-not-look, named, exit 2, never a traceback.
  listedAndMissing(dir, join('docs', 'adr', 'ADR-002-y', 'tasks', 'T1-gone.md'))
  const partial = run()
  assert.equal(partial.status, 2, partial.stderr)
  assert.doesNotMatch(partial.stderr, /Traceback/)
  assert.match(partial.stdout, /^1 lock\(s\) on tests\/lifecycle\.test\.mjs$/m)
  assert.match(partial.stdout, /^test-locks: could not read docs\/adr\/ADR-002-y\/tasks\/T1-gone\.md — /m)
  assert.match(partial.stdout, /^test-locks: PARTIAL — 1 task file\(s\) could not be read/m)
})

test('adr-debt over docs skips a golden fixture whose README is a directory and still reports a real record', t => {
  const dir = mkdtempSync(join(tmpdir(), 'qh-neg-debt-'))
  t.after(() => remove(dir))
  const docs = join(dir, 'docs')
  mkdirSync(join(dir, golden, 'readme-is-dir', 'docs', 'adr', 'ADR-001-x', 'tasks', 'README.md'), { recursive: true })
  writeFileSync(join(dir, golden, 'readme-is-dir', 'docs', 'adr', 'ADR-001-x.md'), '# ADR-001: X\n\n## Follow-ups\n- [ ] fixture follow-up\n')
  mkdirSync(join(docs, 'adr'), { recursive: true })
  writeFileSync(join(docs, 'adr', 'ADR-001-real.md'), '# ADR-001: Real\n\n## Follow-ups\n- [ ] real follow-up\n')
  const result = runPython([fileURLToPath(new URL('../plugin/bin/adr-debt', import.meta.url)), 'docs'], { cwd: dir, encoding: 'utf8', timeout: 30_000, windowsHide: true })
  assert.equal(result.status, 0, result.stderr)
  assert.doesNotMatch(result.stdout, /golden|fixture follow-up/)
  assert.doesNotMatch(result.stderr, /fixture follow-up|could not run/)
  // A skip is said on stderr, with the path it left out: a real record under such a directory is never dropped silently.
  assert.match(result.stderr, /^\[adr-debt\] 2 path\(s\) skipped under fixture or generated directories: .*docs\/port\/golden\/negative\/readme-is-dir\/docs\/adr\/ADR-001-x\.md$/m)
  assert.match(result.stdout, /real follow-up/)
  // The twin: the same directory-named README in the real corpus still stops the scan, named (ADR-092 Decision 10).
  mkdirSync(join(docs, 'adr', 'ADR-001-real', 'tasks', 'README.md'), { recursive: true })
  const stopped = runPython([fileURLToPath(new URL('../plugin/bin/adr-debt', import.meta.url)), 'docs'], { cwd: dir, encoding: 'utf8', timeout: 30_000, windowsHide: true })
  assert.equal(stopped.status, 2, stopped.stdout)
  assert.match(stopped.stderr, /could not run: .*adr\/ADR-001-real\/tasks\/README\.md/)
})
