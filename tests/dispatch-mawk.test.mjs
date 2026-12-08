// The commit dispatcher's fence scanner under mawk, the awk of Debian and Ubuntu. Its opener was /`{3,}/, and mawk before
// 2020-07 reads no interval expression: no fence was ever seen, so a tutorial showing an example task was routed as a task
// and told its owning ADR was missing. The Task Acceptance replay container (node:24-bookworm, mawk 1.3.4 20200120) found
// it. A newer mawk reads intervals, so the run below catches it only where the old one is installed; the source check
// beside it holds every shipped awk program on every machine.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, symlinkSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import { delimiter, dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { testBash } from './helpers/bash.mjs'
import { remove } from './helpers/remove.mjs'

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const dispatch = join(repoRoot, 'plugin', 'scripts', 'facts-gate-dispatch.sh')
const which = spawnSync('sh', ['-c', 'command -v mawk'], { encoding: 'utf8', timeout: 30_000, windowsHide: true })
const mawk = which.status === 0 ? which.stdout.trim() : ''

// Each single-quoted awk program in a shell script, and the interval expressions in it (`{3}`, `{3,}`, `{1,4}`).
const awkIntervals = text => [...text.matchAll(/\bawk\b[^'\n]*'([^']*)'/g)]
  .flatMap(([, program]) => [...program.matchAll(/\{[0-9]+(?:,[0-9]*)?\}/g)].map(([found]) => found))

test('no shipped awk program uses an interval expression, which an older mawk cannot read', () => {
  assert.deepEqual(awkIntervals("x | awk -v a=1 '\n  match($0, /^(`{3,}|~{3,})/) { print }'"), ['{3,}', '{3,}'],
    'the check sees an interval inside an awk program')
  assert.deepEqual(awkIntervals("awk '{ print $1 }' f; [[ $x =~ ^a{1,200}$ ]]"), [], 'and a block or a bash regex is not one')
  const listed = spawnSync('git', ['ls-files', '-z', '--', 'plugin/*.sh'], { cwd: repoRoot, encoding: 'utf8',
    timeout: 30_000, windowsHide: true })
  assert.equal(listed.status, 0, listed.stderr)
  const scripts = listed.stdout.split('\0').filter(Boolean)
  assert.ok(scripts.includes('plugin/scripts/facts-gate-dispatch.sh'), `the sweep reads the plugin's scripts: ${scripts}`)
  const offenders = scripts.flatMap(file => awkIntervals(readFileSync(join(repoRoot, file), 'utf8')).map(found => `${file}: ${found}`))
  assert.deepEqual(offenders, [])
})

test('a fenced example task is not routed when awk is mawk, and the same task unfenced still is', {
  skip: process.platform === 'win32' ? 'no mawk on Windows' : mawk ? false : 'mawk is not installed here',
}, () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-mawk-'))
  try {
    // awk on PATH is mawk, whatever this machine's default is.
    const shim = join(temp, 'shim')
    mkdirSync(shim)
    symlinkSync(mawk, join(shim, 'awk'))
    const project = join(temp, 'project')
    mkdirSync(join(project, 'docs'), { recursive: true })
    spawnSync('git', ['init', '-q', project], { timeout: 60_000, windowsHide: true })
    const env = { ...process.env, PATH: `${shim}${delimiter}${join(repoRoot, 'plugin', 'bin')}${delimiter}${process.env.PATH ?? ''}`,
      CLAUDE_PROJECT_DIR: project }
    const said = (name, body) => {
      writeFileSync(join(project, 'docs', name), body)
      const r = spawnSync(testBash(), [dispatch, join(project, 'docs', name)], { cwd: project, env, encoding: 'utf8',
        timeout: 120_000, windowsHide: true })
      return `${r.stdout}${r.stderr}`
    }
    const task = '# Task ADR-001-T1: parse seconds\n\n**Depends-on:** none\n'
    for (const marker of ['```', '````', '~~~']) {
      const out = said(`guide-${marker.length}${marker[0] === '~' ? 't' : 'b'}.md`, `# Guide\n\n${marker}markdown\n${task}${marker}\n`)
      assert.match(out, /^not-recognised: /m, `${marker}: ${out}`)
      assert.doesNotMatch(out, /ADR ownership/, `${marker}: ${out}`)
    }
    assert.match(said('task.md', task), /ADR ownership/, 'the same task outside a fence is still routed as a task')
  } finally {
    remove(temp)
  }
})
