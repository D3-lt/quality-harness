import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { pythonArgv } from '../scripts/python-interpreter.mjs'
import { remove } from './helpers/remove.mjs'

const selector = fileURLToPath(new URL('../scripts/pr-acceptance.py', import.meta.url))
const [python, ...prefix] = pythonArgv()

test('a PR replays the changed command even when the task already claims success', t => {
  const cwd = mkdtempSync(path.join(tmpdir(), 'qh-pr-acceptance-'))
  t.after(() => remove(cwd))
  const report = path.join(cwd, 'summary')
  const env = { ...process.env, GITHUB_STEP_SUMMARY: report }
  const run = (cmd, args) => spawnSync(cmd, args, { cwd, env, encoding: 'utf8', timeout: 30_000, windowsHide: true })
  const git = (...args) => {
    const result = run('git', ['-c', 'user.name=Test', '-c', 'user.email=test@example.invalid', ...args])
    assert.equal(result.status, 0, result.stderr)
    return result.stdout.trim()
  }
  const directory = 'docs/adr/ADR-001-sample/tasks'
  const task = directory + "/T1-owner's draft.md"
  const manual = directory + '/T2-human.md'
  const digest = cmd => createHash('sha256').update(cmd).digest('hex')
  const writeTask = cmd => writeFileSync(path.join(cwd, task), [
    '# Task ADR-001-T1: sample', '', '## Acceptance', '', '```bash', cmd, '```', '',
    '## Verification Log', '', `- 2026-01-01 · 123abcd · exit 0 · \`${cmd}\` · acceptance-sha256:${digest(cmd)} · ms:1`, '',
  ].join('\n'))
  git('init', '-q')
  git('config', 'core.symlinks', 'false')
  git('commit', '--allow-empty', '-qm', 'base')
  const base = git('rev-parse', 'HEAD')
  mkdirSync(path.join(cwd, directory), { recursive: true })
  writeFileSync(path.join(cwd, manual), '## Acceptance\n\nA human observes the outcome.\n')
  writeFileSync(path.join(cwd, directory, 'README.md'), '# Index\n')
  writeFileSync(path.join(cwd, directory, 'T3-comment.md'), '## Acceptance\n\n```bash\n # explanation\n```\n')
  writeFileSync(path.join(cwd, directory, 'T4-unreadable.md'), Buffer.from([0xff]))
  const link = directory + '/T5-symlink.md'
  writeFileSync(path.join(cwd, link), 'T2-human.md')
  for (const [command, exit] of [['test -f marker', 1], ['test -f marker', 0]]) {
    writeTask(command)
    if (exit === 0) writeFileSync(path.join(cwd, 'marker'), '')
    git('add', 'docs', ...(exit === 0 ? ['marker'] : []))
    git('update-index', '--cacheinfo', '120000', git('hash-object', '-w', link), link)
    git('commit', '-qm', 'candidate')
    const head = git('rev-parse', 'HEAD')
    git('checkout', '--detach', base)
    const selected = run(python, [...prefix, selector, base, head])
    git('checkout', '--detach', head)
    assert.equal(selected.status, 0, selected.stderr)
    assert.deepEqual(JSON.parse(selected.stdout.trim().slice('tasks='.length)), [{ path: task, digest: digest(command) }])
    const summary = readFileSync(report, 'utf8').replaceAll('\r\n', '\n')
    assert.ok(summary.includes('T3-comment.md"\n    UNRUN: no runnable Acceptance'))
    assert.ok(summary.includes('T4-unreadable.md"\n    UNRUN: task is not UTF-8'))
    assert.ok(summary.includes('T5-symlink.md"\n    UNRUN: not a regular task file'))
    for (const expected of [head, task, digest(command), command, manual, 'UNRUN']) {
      assert.ok(summary.includes(expected), expected)
    }
    const refused = run(python, [...prefix, selector, '--replay', task, digest('different command')])
    assert.notEqual(refused.status, 0)
    assert.match(refused.stderr, /UNRUN: checked-out Acceptance differs/)
    const observed = run(python, [...prefix, selector, '--replay', task, digest(command)])
    assert.equal(observed.status, exit, observed.stdout + observed.stderr)
    assert.ok(observed.stdout.includes(`· exit ${exit} ·`))
    assert.ok(observed.stdout.includes('acceptance-sha256:' + digest(command)))
  }
})
