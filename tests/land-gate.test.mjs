// The landing runs the pre-merge gate (plugin/scripts/pre-merge-gate.sh) before it pushes anything: the artifact pass left
// the turn end for that gate, so a landing that skipped it let a malformed record reach main unjudged.
// Driven through land's export with a real git in a directory this test made, against a bare origin it also made; the forge
// reads as unprotected, so nothing here asks gh (CLAUDE.md §9).
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import test from 'node:test'
import { land } from '../scripts/land.mjs'
import { remove } from './helpers/remove.mjs'
import { archivedRecord } from './helpers/archive-catalog.mjs'

const env = { ...Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^GIT_|^NODE_TEST_CONTEXT$|^CLAUDE_CODE_SESSION_ID$|^QUALITY_HARNESS_STATE_DIR$/.test(key))),
  GIT_AUTHOR_NAME: 'qh', GIT_AUTHOR_EMAIL: 'qh@example.invalid', GIT_COMMITTER_NAME: 'qh', GIT_COMMITTER_EMAIL: 'qh@example.invalid' }

// A clone whose main is one commit ahead of its bare origin; `change` is what that commit adds (null deletes the path), and
// `seed` is what the pushed base already holds.
function ahead(change, { shell = 'sh', seed = {} } = {}) {
  const top = realpathSync.native(mkdtempSync(join(tmpdir(), 'qh-land-gate-')))
  const origin = join(top, 'origin.git')
  const repo = join(top, 'repo')
  const git = (cwd, ...args) => {
    const out = spawnSync('git', args, { cwd, env, encoding: 'utf8', windowsHide: true, timeout: 30_000 })
    assert.equal(out.status, 0, `git ${args.join(' ')}: ${out.stderr}`)
    return out.stdout.trim()
  }
  git(top, 'init', '-q', '--bare', '-b', 'main', origin)
  git(top, 'clone', '-q', origin, repo)
  git(repo, 'checkout', '-q', '-B', 'main')
  git(repo, 'config', 'commit.gpgsign', 'false')
  writeFileSync(join(repo, 'check.mjs'), 'process.exit(0)\n')
  writeFileSync(join(repo, '.quality-harness.json'), JSON.stringify({ check: 'node check.mjs' }))
  writeFileSync(join(repo, 'a.txt'), 'one\n')
  for (const [name, text] of Object.entries(seed)) {
    mkdirSync(join(repo, name, '..'), { recursive: true })
    writeFileSync(join(repo, name), text)
  }
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'base')
  git(repo, 'push', '-q', 'origin', 'main')
  for (const [name, text] of Object.entries(change)) {
    if (text === null) { rmSync(join(repo, name)); continue }
    mkdirSync(join(repo, name, '..'), { recursive: true })
    writeFileSync(join(repo, name), text)
  }
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'the change to land')
  const said = []
  const exec = (cmd, args, { timeout }) => {
    const out = spawnSync(cmd === 'sh' ? shell : cmd, args, { cwd: repo, env, encoding: 'utf8', windowsHide: true, timeout })
    said.push(out.stdout ?? '', out.stderr ?? '')
    return { status: out.error ? 1 : out.status ?? 1, stdout: out.stdout ?? '', stderr: out.stderr ?? '', error: out.error?.code }
  }
  const go = () => land({ exec, log: line => said.push(line), sleep: () => {}, protection: () => ({ state: 'unprotected', text: 'forge: main requires no check' }) })
  return { go, said, origin: () => git(repo, 'ls-remote', 'origin', 'refs/heads/main').split(/\s/)[0], lands: () => git(repo, 'ls-remote', 'origin', 'refs/heads/land/*'), head: () => git(repo, 'rev-parse', 'HEAD'), cleanup: () => remove(top) }
}

test('a malformed committed ADR stops the landing at the pre-merge gate, which names the file, and nothing is pushed', () => {
  const w = ahead({ 'docs/adr/ADR-900-malformed.md': '# ADR-900: a record with no sections\n' })
  try {
    const before = w.origin()
    const code = w.go()
    const said = w.said.join('\n')
    assert.equal(code, 1, said)
    assert.match(said, /pre-merge-gate: RED .*artifact\+lock-drift=FAIL\(findings\)/, said)
    assert.match(said, /adr-lint is not satisfied for [^\n]*docs[\\/]adr[\\/]ADR-900-malformed\.md/, said)
    assert.match(said, /land: the pre-merge gate exited 1/, said)
    assert.equal(w.origin(), before, "the forge's main did not move")
    assert.equal(w.lands(), '', 'no land/* branch reached the forge')
  } finally { w.cleanup() }
})

test('a landing whose change the pre-merge gate passes is pushed to main', () => {
  const w = ahead({ 'a.txt': 'two\n' })
  try {
    const code = w.go()
    const said = w.said.join('\n')
    assert.equal(code, 0, said)
    assert.match(said, /pre-merge-gate: GREEN /, said)
    assert.equal(w.origin(), w.head())
  } finally { w.cleanup() }
})

// A landing that only deletes a catalogued record: the gate judges the deleted path too, against the catalog the base held,
// so the archive check names the missing record, and nothing is pushed.
test('a deletion-only landing of a catalogued ADR stops at the pre-merge gate, which names the file, and nothing is pushed', () => {
  const w = ahead({ 'docs/adr-archive/ADR-040-old.md': null }, { seed: archivedRecord() })
  try {
    const before = w.origin()
    const code = w.go()
    const said = w.said.join('\n')
    assert.equal(code, 1, said)
    assert.match(said, /pre-merge-gate: RED .*files=1 artifact\+lock-drift=FAIL\(findings\)/, said)
    assert.match(said, /adr-retire-check is not satisfied for [^\n]*docs[\\/]adr-archive[\\/]ADR-040-old\.md/, said)
    assert.match(said, /archive catalog lists ADR-040, but no archived ADR file exists/, said)
    assert.match(said, /land: the pre-merge gate exited 1/, said)
    assert.equal(w.origin(), before, "the forge's main did not move")
    assert.equal(w.lands(), '', 'no land/* branch reached the forge')
  } finally { w.cleanup() }
})

test('a host that cannot spawn sh is told so: the landing names the spawn error, and nothing is pushed', () => {
  const w = ahead({ 'a.txt': 'two\n' }, { shell: 'qh-no-such-shell' })
  try {
    const before = w.origin()
    const code = w.go()
    const said = w.said.join('\n')
    assert.equal(code, 1, said)
    assert.match(said, /land: could not run `sh` for the pre-merge gate \(ENOENT\); put Git for Windows' usr\/bin on PATH/, said)
    assert.doesNotMatch(said, /pre-merge gate exited/, said)
    assert.equal(w.origin(), before, "the forge's main did not move")
    assert.equal(w.lands(), '', 'no land/* branch reached the forge')
  } finally { w.cleanup() }
})
