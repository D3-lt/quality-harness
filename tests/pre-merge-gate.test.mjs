// proposal.md §3, §7, §8.1: the pre-merge gate is ONE script that runs the artifact pass (with its lock drift scan) and the
// full check once on the stacked tip, and prints one verdict line.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { archivedRecord } from './helpers/archive-catalog.mjs'

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const gate = join(repoRoot, 'plugin', 'scripts', 'pre-merge-gate.sh')
const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^GIT_CONFIG|^NODE_TEST_CONTEXT$|^CLAUDE_CODE_SESSION_ID$|^QUALITY_HARNESS_STATE_DIR$/.test(key)))
const git = (cwd, ...args) => {
  const run = spawnSync('git', args, { cwd, env, encoding: 'utf8', windowsHide: true, timeout: 30_000 })
  assert.equal(run.status, 0, `git ${args.join(' ')}: ${run.stderr}`)
  return run.stdout.trim()
}
const run = (dir, ...args) => spawnSync('sh', [gate, dir, ...args], { env, encoding: 'utf8', windowsHide: true, timeout: 200_000 })

// main holds a check that counts its runs in the shared `counter` directory and fails when the tree has `fail.txt`; `seed` is
// what main also holds, and a `files` entry of null deletes that path on the tip.
function stack({ files, seed = {} }) {
  const dir = mkdtempSync(join(os.tmpdir(), 'qh-gate-'))
  const counter = mkdtempSync(join(os.tmpdir(), 'qh-gate-count-'))
  git(dir, 'init', '-q', '-b', 'main')
  git(dir, 'config', 'user.email', 't@example.invalid')
  git(dir, 'config', 'user.name', 't')
  git(dir, 'config', 'commit.gpgsign', 'false')
  writeFileSync(join(dir, 'check.mjs'), `import fs from 'node:fs'\nfs.writeFileSync(${JSON.stringify(counter)} + '/run-' + Date.now() + '-' + process.pid, '')\nprocess.exit(fs.existsSync('fail.txt') ? 1 : 0)\n`)
  writeFileSync(join(dir, '.quality-harness.json'), JSON.stringify({ check: 'node check.mjs' }))
  writeFileSync(join(dir, 'a.txt'), 'one\n')
  for (const [name, text] of Object.entries(seed)) {
    mkdirSync(dirname(join(dir, name)), { recursive: true })
    writeFileSync(join(dir, name), text)
  }
  git(dir, 'add', '-A')
  git(dir, 'commit', '-q', '-m', 'start')
  git(dir, 'checkout', '-q', '-b', 'tip')
  for (const [name, text] of Object.entries(files)) {
    if (text === null) { rmSync(join(dir, name)); continue }
    mkdirSync(dirname(join(dir, name)), { recursive: true })
    writeFileSync(join(dir, name), text)
  }
  git(dir, 'add', '-A')
  git(dir, 'commit', '-q', '-m', 'stack')
  git(dir, 'checkout', '-q', 'main')
  return { dir, counter, cleanup: () => { rmSync(dir, { recursive: true, force: true }); rmSync(counter, { recursive: true, force: true }) } }
}

test('the gate runs the full check once on the stacked tip and prints one GREEN verdict line', () => {
  const s = stack({ files: { 'a.txt': 'two\n', 'b.txt': 'b\n' } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stdout.trim(), /^pre-merge-gate: GREEN tip=[0-9a-f]{12} files=2 artifact\+lock-drift=ok check=ok$/)
    assert.equal(out.stdout.trim().split('\n').length, 1, 'one verdict line')
    assert.equal(readdirSync(s.counter).length, 1, 'the full check ran exactly once')
    assert.equal(git(s.dir, 'worktree', 'list').split('\n').length, 1, 'the scratch worktree is gone')
  } finally { s.cleanup() }
})

test('a red full check at the tip is a RED verdict and exit 1', () => {
  const s = stack({ files: { 'fail.txt': 'x\n' } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 1, out.stdout + out.stderr)
    assert.match(out.stdout.trim(), /^pre-merge-gate: RED tip=[0-9a-f]{12} files=1 artifact\+lock-drift=ok check=FAIL\(exit 1\)$/)
    assert.equal(existsSync(join(s.dir, 'fail.txt')), false, 'the repository tree itself was not touched')
  } finally { s.cleanup() }
})

test('a broken ADR in the stack is a RED artifact verdict', () => {
  const s = stack({ files: { 'docs/adr/ADR-001-broken.md': '# ADR-001: Broken\n\n**Status:** Accepted\n\nno sections at all\n' } })
  try {
    const out = spawnSync('sh', [gate, s.dir, 'tip'], { env: { ...env, QH_ADR_LINT_DEFER: '1' }, encoding: 'utf8', windowsHide: true, timeout: 200_000 })
    assert.equal(out.status, 1, out.stdout + out.stderr)
    assert.match(out.stdout, /RED .* artifact\+lock-drift=FAIL/)
  } finally { s.cleanup() }
})

// A stack that deletes a whole archive, catalog and record: neither exists at the tip, so only the base can say the record was
// catalogued. Both deleted paths are judged against the base's catalog, never "could not classify".
test('a stack that deletes an archive and its catalog is judged against the base catalog: RED, both paths named', () => {
  const s = stack({ seed: archivedRecord(), files: { 'docs/adr-archive/ADR-040-old.md': null, 'docs/adr-archive/README.md': null } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 1, out.stdout + out.stderr)
    assert.match(out.stdout.trim(), /^pre-merge-gate: RED tip=[0-9a-f]{12} files=2 artifact\+lock-drift=FAIL\(findings\) check=ok$/)
    assert.match(out.stderr, /adr-retire-check is not satisfied for [^\n]*docs[\\/]adr-archive[\\/]ADR-040-old\.md/)
    assert.match(out.stderr, /adr-retire-check is not satisfied for [^\n]*docs[\\/]adr-archive[\\/]README\.md/)
    assert.doesNotMatch(out.stderr, /could not classify/)
  } finally { s.cleanup() }
})

// A rename away from the archive is its source deleted: the record is gone from the catalog's directory, and the gate says so.
test('a stack that renames a catalogued record out of its archive is RED and names the source', () => {
  const seed = archivedRecord()
  const s = stack({ seed, files: { 'docs/adr-archive/ADR-040-old.md': null, 'docs/moved/ADR-040-old.md': seed['docs/adr-archive/ADR-040-old.md'] } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 1, out.stdout + out.stderr)
    assert.match(out.stdout, / files=2 artifact\+lock-drift=FAIL\(findings\)/)
    assert.match(out.stderr, /archive catalog lists ADR-040, but no archived ADR file exists/)
  } finally { s.cleanup() }
})

test('landing reports syntax in committed edits once regardless of the writing tool', () => {
  const s = stack({ files: { "price list's copy.cjs": 'const = broken\n', 'ok.cjs': 'module.exports = 1\n' } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stderr, /price list's copy\.cjs:1/)
    assert.equal((out.stderr.match(/SyntaxError:/g) ?? []).length, 1)
    assert.doesNotMatch(out.stderr, /ok\.cjs:/)
  } finally { s.cleanup() }
})

test('a changed plain Markdown document passes alongside code', () => {
  const s = stack({ files: { 'README.md': '# Getting started\n', 'a.txt': 'two\n' } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stdout, /files=2 artifact\+lock-drift=ok check=ok/)
    assert.doesNotMatch(out.stderr, /not-recognised/)
  } finally { s.cleanup() }
})

// Keep the seal valid even in the changed-task case. A seal proves what is
// archived now. Only Git can establish whether it moved without an edit.
function retirement(kind = 'intact') {
  const example = archivedRecord()
  const record = example['docs/adr-archive/ADR-040-old.md']
  const copy = kind === 'record' ? record + 'changed\n' : record
  const unit = 'ADR-040-old'
  const task = '# Task ADR-040-T1: old\n'
  const archived = kind === 'task' ? task + 'changed\n' : task
  const hash = createHash('sha256')
  if (kind !== 'missing') hash.update(`${unit}/tasks/T1.md\0${archived}\0`)
  hash.update(`${unit}.md\0${copy}\0`)
  const catalog = example['docs/adr-archive/README.md']
    .replace('superseded by ADR-041', 'withdrawn')
    .replace('../adr', '../live')
    .replace(/[0-9a-f]{64}/, kind.endsWith('broken') ? '0'.repeat(64) : hash.digest('hex'))
  const from = kind === 'foreign' ? 'docs/other' : 'docs/live'
  const seed = {
    '.gitattributes': '*.md text eol=' + (kind.startsWith('checkout') ? 'crlf' : 'lf') + '\n',
    'docs/live/README.md': '# Decisions\n', [`${from}/${unit}.md`]: record, [`${from}/${unit}/tasks/T1.md`]: task,
  }
  const files = {
    [`${from}/${unit}.md`]: null,
    ...(kind !== 'left' && { [`${from}/${unit}/tasks/T1.md`]: null }),
    'docs/frozen/README.md': catalog, [`docs/frozen/${unit}.md`]: copy,
    ...(kind !== 'missing' && { [`docs/frozen/${unit}/tasks/T1.md`]: archived }),
  }
  if (kind === 'record') {
    // One intact move selects this archive. It cannot prove the other move.
    const peer = record.replace('ADR-040', 'ADR-041')
    const seal = createHash('sha256').update(`ADR-041-peer.md\0${peer}\0`).digest('hex')
    seed['docs/live/ADR-041-peer.md'] = peer
    files['docs/live/ADR-041-peer.md'] = null
    files['docs/frozen/ADR-041-peer.md'] = peer
    files['docs/frozen/README.md'] += `| [ADR-041](ADR-041-peer.md) | peer | withdrawn | 2026-09-01 | retired | none | ${seal} |\n`
  }
  return stack({ seed, files })
}

test('landing verifies an unchanged retirement with its tasks against the new catalog', () => {
  for (const kind of ['intact', 'checkout']) {
    const s = retirement(kind)
    try {
      assert.doesNotMatch(git(s.dir, 'show', 'tip:docs/frozen/README.md'), /\r/)
      const out = run(s.dir, 'tip')
      assert.equal(out.status, 0, kind + ': ' + out.stdout + out.stderr)
      assert.match(out.stdout, /GREEN .*files=5 artifact\+lock-drift=ok/)
      assert.doesNotMatch(out.stderr, /UNPROVEN/)
    } finally { s.cleanup() }
  }
})

test('landing rejects an edited or incomplete retirement, an unrelated move and a broken seal', () => {
  for (const kind of ['task', 'missing', 'left', 'record', 'foreign', 'broken', 'checkout-broken']) {
    const s = retirement(kind)
    try {
      const out = run(s.dir, 'tip')
      assert.equal(out.status, 1, kind + ': ' + out.stdout + out.stderr)
      assert.match(out.stdout, /RED .*artifact\+lock-drift=FAIL/)
      if (kind.endsWith('broken')) assert.match(out.stderr, /SHA-256 does not match/)
      else if (kind === 'left') assert.match(out.stderr, /could not classify .*ADR-040-old\.md/)
      else assert.match(out.stderr, /could not classify .*T1\.md/)
      if (kind === 'record') assert.doesNotMatch(out.stderr, /could not classify .*ADR-041|adr-retire-check is not satisfied/)
    } finally { s.cleanup() }
  }
})

// Both catalog lookups require an exact LF-delimited marker. If they
// cannot see the archive, ordinary ADR lint cannot prove its seal.
test('a CRLF marker cannot hide the deletion behind an unchecked archive seal', () => {
  const name = 'ADR-001-selftest.md'
  const fixture = file => readFileSync(join(repoRoot, 'tests', 'fixtures', 'ok', file), 'utf8')
  const catalog = archivedRecord()['docs/adr-archive/README.md']
    .replace('ADR-040-old.md', name).replace('[ADR-040]', '[ADR-001]')
    .replace('superseded by ADR-041', 'withdrawn')
    .replace(/[0-9a-f]{64}/, '0'.repeat(64)).replaceAll('\n', '\r\n')
  const seed = { '.gitattributes': '*.md -text\n', 'docs/adr/README.md': '# Decisions\n' }
  seed['docs/adr/' + name] = fixture(name)
  for (const file of ['spec-selftest.md', 'tasks/README.md', 'tasks/T1-fixture.md']) {
    seed['docs/frozen/' + file] = fixture(file)
  }
  const s = stack({ seed, files: {
    ['docs/adr/' + name]: null, ['docs/frozen/' + name]: fixture(name), 'docs/frozen/README.md': catalog,
  } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 1, out.stdout + out.stderr)
    assert.match(out.stderr, /could not classify .*adr[\\/]ADR-001-selftest\.md/)
  } finally { s.cleanup() }
})

test('a removed task is judged by its surviving record and index', () => {
  const seed = {}
  for (const name of ['ADR-001-selftest.md', 'spec-selftest.md', 'tasks/README.md', 'tasks/T1-fixture.md']) {
    seed[name] = readFileSync(join(repoRoot, 'tests', 'fixtures', 'ok', name), 'utf8')
  }
  const index = seed['tasks/README.md']
  seed['tasks/T2-extra.md'] = seed['tasks/T1-fixture.md'].replaceAll('T1-fixture', 'T2-extra')
  seed['tasks/README.md'] += '| 2 | [T2-extra](T2-extra.md) | S | none | pending |\n'
  for (const reconciled of [false, true]) {
    const files = { 'tasks/T2-extra.md': null }
    if (reconciled) files['tasks/README.md'] = index
    const s = stack({ seed, files })
    try {
      const out = run(s.dir, 'tip')
      assert.equal(out.status, reconciled ? 0 : 1, out.stdout + out.stderr)
      if (!reconciled) assert.match(out.stderr, /T2.*no task file matches/)
    } finally { s.cleanup() }
  }
})

// A deleted plain document has nothing to gate: its former text, read from the base, is no record, task, postmortem, spec or
// architecture, so the gate says nothing about it and stays GREEN.
test('a stack that deletes a plain markdown document is GREEN, files=1, and says nothing about it', () => {
  const s = stack({ seed: { 'notes.md': '# Notes\n\nsome prose\n' }, files: { 'notes.md': null } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stdout.trim(), /^pre-merge-gate: GREEN tip=[0-9a-f]{12} files=1 artifact\+lock-drift=ok check=ok$/)
    assert.doesNotMatch(out.stderr, /notes\.md/)
  } finally { s.cleanup() }
})

// The twin: a deleted record outside any archive catalog was an artifact, so its deletion is still not judged clean.
test('a stack that deletes a record-shaped markdown file outside an archive catalog is RED and names it', () => {
  const s = stack({ seed: { 'docs/decisions/choice.md': '# ADR-007: a choice\n\n**Status:** Accepted\n' }, files: { 'docs/decisions/choice.md': null } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 1, out.stdout + out.stderr)
    assert.match(out.stdout.trim(), /^pre-merge-gate: RED tip=[0-9a-f]{12} files=1 artifact\+lock-drift=FAIL\(incomplete\) check=ok$/)
    assert.match(out.stderr, /UNPROVEN: could not classify [^\n]*docs[\\/]decisions[\\/]choice\.md/)
  } finally { s.cleanup() }
})

test('usage and unknown refs are UNRUN with exit 2', () => {
  const s = stack({ files: { 'a.txt': 'two\n' } })
  try {
    assert.equal(spawnSync('sh', [gate], { env, encoding: 'utf8', timeout: 30_000, windowsHide: true }).status, 2)
    const out = run(s.dir, 'no-such-ref')
    assert.equal(out.status, 2)
    assert.match(out.stdout, /UNRUN unknown tip/)
  } finally { s.cleanup() }
})
const qhCheck = join(repoRoot, 'plugin', 'scripts', 'qh-check.mjs')
const quiet = Object.fromEntries(Object.entries(env).filter(([key]) => key !== 'QUALITY_HARNESS_CHECK_AGAIN'))
const gateAt = (dir, ...args) => spawnSync('sh', [gate, dir, ...args], { env: quiet, encoding: 'utf8', windowsHide: true, timeout: 200_000 })

// A release takes the full check at the sha in its own checkout (`qh-check --again`, recorded in that checkout's ledger), then
// lands it: the landing's gate reuses that recorded pass, says so, and the sha has had exactly one full run.
test('a release then its landing: the gate reuses the pass the release recorded for the tip, so the full check runs once', () => {
  const s = stack({ files: { 'a.txt': 'two\n' } })
  try {
    git(s.dir, 'checkout', '-q', 'tip')
    const released = spawnSync('node', [qhCheck, '--again'], { cwd: s.dir, env: quiet, encoding: 'utf8', windowsHide: true, timeout: 200_000 })
    assert.equal(released.status, 0, released.stdout + released.stderr)
    const out = gateAt(s.dir, 'tip', 'main')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stdout.trim(), /^pre-merge-gate: GREEN tip=[0-9a-f]{12} files=1 artifact\+lock-drift=ok check=ok\(reused\)$/, 'the verdict says the pass was reused')
    assert.match(out.stderr, /already passed on this tree/, 'a reused pass is labelled as reused')
    assert.equal(readdirSync(s.counter).length, 1, 'one full run for the sha: the release one')
  } finally { s.cleanup() }
})

// A landing with no recorded pass runs the full check once, in the checkout that is the tip, and records it there.
test('a landing alone with the tip checked out runs the full check once', () => {
  const s = stack({ files: { 'a.txt': 'two\n' } })
  try {
    git(s.dir, 'checkout', '-q', 'tip')
    const out = gateAt(s.dir, 'tip', 'main')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.doesNotMatch(out.stderr, /already passed/)
    assert.equal(readdirSync(s.counter).length, 1, 'the full check ran exactly once')
  } finally { s.cleanup() }
})

// Only qh-check's own line names a reuse: a check whose own output quotes the phrase is a fresh run, and says ok.
test('a fresh run whose check prints "already passed on this tree" is check=ok, not ok(reused)', () => {
  const s = stack({ files: { 'check.mjs': "console.log('test output: already passed on this tree')\nprocess.exit(0)\n" } })
  try {
    const out = run(s.dir, 'tip')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stderr, /test output: already passed on this tree/, 'the check printed the phrase')
    assert.match(out.stdout.trim(), /^pre-merge-gate: GREEN tip=[0-9a-f]{12} files=1 artifact\+lock-drift=ok check=ok$/)
  } finally { s.cleanup() }
})

// The twin: a prose-only reuse (qh-check's other reuse line) is a recorded pass, not a run, and says so.
test('a tip that only changes prose in a released tree reuses that pass: check=ok(reused), one full run', () => {
  const s = stack({ files: { '.quality-harness.json': JSON.stringify({ check: 'node check.mjs', prose: ['notes/'] }), 'notes/n.txt': 'one\n' } })
  try {
    git(s.dir, 'checkout', '-q', 'tip')
    const released = spawnSync('node', [qhCheck, '--again'], { cwd: s.dir, env: quiet, encoding: 'utf8', windowsHide: true, timeout: 200_000 })
    assert.equal(released.status, 0, released.stdout + released.stderr)
    writeFileSync(join(s.dir, 'notes', 'n.txt'), 'two\n')
    git(s.dir, 'commit', '-q', '-am', 'prose')
    const out = gateAt(s.dir, 'tip', 'main')
    assert.equal(out.status, 0, out.stdout + out.stderr)
    assert.match(out.stderr, /^qh-check: only prose changed /m)
    assert.match(out.stdout.trim(), / check=ok\(reused\)$/)
    assert.equal(readdirSync(s.counter).length, 1, 'one full run: the release one')
  } finally { s.cleanup() }
})
