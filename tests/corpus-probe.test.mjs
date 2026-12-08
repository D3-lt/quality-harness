// corpus-probe's pure parts, driven directly: the redaction every emitted string
// passes through, the reader comparison, and the spawn-failure classifier. Each
// was found wrong by a different-lineage review of bdeba73 on inputs the matrix's
// five corpora never produce — a drive-rooted diagnostic, a relative path whose
// component is a root name, a directory one reader did not read.
import assert from 'node:assert/strict'
import test from 'node:test'
import { attestation, compareReaders, diffReports, failedToRun, lintBatch, probe, readerFingerprint, readersOfRun, scrubber } from '../plugin/scripts/corpus-probe.mjs'
import { existsSync, mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { remove } from './helpers/remove.mjs'
import { spawnSync } from 'node:child_process'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { stateDir } from '../plugin/scripts/event-log.mjs'
import { outsideRun } from '../scripts/release-evidence.mjs'
import { sourceCore } from './helpers/source-core.mjs'
import { spawnGate } from '../plugin/scripts/ready-lines.mjs'
import { pythonArgv } from '../scripts/python-interpreter.mjs'
sourceCore()

test('scrubber: every absolute path is a placeholder, and a repository-relative one is untouched', () => {
  const scrub = scrubber({ root: '/Users/alice/proj', pluginRoot: '/Users/alice/.claude/plugins/qh', tmp: '/var/folders/xy/T', home: '/Users/alice' })
  assert.equal(scrub('read /Users/alice/proj/docs/adr/x.md'), 'read ./docs/adr/x.md')
  assert.equal(scrub('at /Users/alice/.claude/plugins/qh/scripts/a.mjs:1'), 'at <plugin>/scripts/a.mjs:1')
  assert.equal(scrub('in /var/folders/xy/T/qh-1/x'), 'in <tmp>/qh-1/x')
  assert.equal(scrub('see /Users/bob/other/file.md'), 'see <path>')
  // A drive-rooted or UNC path went out whole before (P1): only five root names were known.
  assert.equal(scrub('hook: D:\\Projects\\Acme\\private-repo\\task.md failed'), 'hook: <path> failed')
  assert.equal(scrub('hook: D:/Projects/Acme/private-repo/task.md failed'), 'hook: <path> failed')
  assert.equal(scrub('share \\\\srv\\share\\repo\\x.md'), 'share <path>')
  // The other direction (P2): a relative path whose component happens to be a root name.
  assert.equal(scrub('docs/var/cache/tasks/T1.md'), 'docs/var/cache/tasks/T1.md')
  assert.equal(scrub('docs/tmp/cache/tasks/T2.md'), 'docs/tmp/cache/tasks/T2.md')
  assert.equal(scrub('./var/x'), './var/x')
  // Both separator spellings of a known prefix are the prefix.
  const win = scrubber({ root: 'C:\\repo', pluginRoot: 'C:\\plug', tmp: 'C:\\Temp', home: 'C:\\Users\\me' })
  assert.equal(win('C:/repo/docs/a.md and C:\\repo\\docs\\b.md'), './docs/a.md and .\\docs\\b.md')
  assert.equal(win('C:\\Users\\me\\x and E:\\else\\y'), '<home>\\x and <path>')
  // Codex review of 1032720: a colon before the path, a file: URL, a quoted path
  // holding a space, a POSIX root that is none of five names, a path in
  // parentheses — and `/tmp` as the host's real temp directory.
  assert.equal(scrub('error:/Users/example/x'), 'error:<path>')
  assert.equal(scrub('file:///Users/example/x'), '<path>')
  assert.equal(scrub('"D:\\Projects\\Example Person\\private-repo\\task.md"'), '"<path>"')
  assert.equal(scrub('"/Users/Example Person/private-repo/task.md"'), '"<path>"')
  assert.equal(scrub('at /opt/private-repo/task.md'), 'at <path>')
  assert.equal(scrub('(/Users/dev/y)'), '(<path>)')
  const prose = 'https://host/Users/x and T1.md:12 and E: drive and a / b'
  assert.equal(scrub(prose), prose, 'a URL, a line number, a bare drive letter and a slash between words are not paths')
  const linux = scrubber({ root: '/srv/repo', pluginRoot: '/srv/plug', tmp: '/tmp', home: '/home/me' })
  assert.equal(linux('docs/tmp/x ./tmp/x /tmp/qh-1/x /home/me/y'), 'docs/tmp/x ./tmp/x <tmp>/qh-1/x <home>/y')
  // Codex review of abd5a13: an apostrophe inside a quoted path, a quoted file:
  // URL, an UNQUOTED path with a space, a forward-slash UNC share, a `->` before
  // the path — and the over-scrub the design accepts, pinned so it is a decision
  // and not a surprise.
  assert.equal(scrub("\"/opt/Example's secret/private/task.md\""), '"<path>"')
  assert.equal(scrub('"file:///opt/Example Person/private/task.md"'), '"<path>"')
  assert.equal(scrub('D:\\Projects\\Example Person\\private\\task.md failed'), '<path> failed')
  assert.equal(scrub('/Users/Example Person/private/task.md was read'), '<path> was read')
  assert.equal(scrub('//server/share/private/task.md'), '<path>')
  assert.equal(scrub('at ->/opt/private/task.md'), 'at -><path>')
  assert.equal(scrub('Invalid regular expression: /foo\\/bar/i'), 'Invalid regular expression: <path>',
    'over-scrubbed on purpose: a slash-rooted token in free text is a path until proven otherwise (§6)')
  assert.equal(scrub('https://example.invalid/?q=/api/v1'), 'https://example.invalid/?q=<path>', 'same decision')
})

test('compareReaders: a directory work-next could not read is not a disagreement, and a crashed reader compares nothing', () => {
  const adrNext = [
    { tasksDir: 'docs/adr/A/tasks', ready: [{ id: 'T1', path: 'docs/adr/A/tasks/T1.md', unproven: null }] },
    { tasksDir: 'docs/adr/B/tasks', ready: [{ id: 'T2', path: 'docs/adr/B/tasks/T2.md', unproven: 'stale' }] },
    { tasksDir: 'docs/adr/C/tasks', ready: null },
  ]
  // B is unread by work-next: adr-next's T2 is not "not offered", it is unobserved.
  assert.deepEqual(compareReaders(adrNext, { ready: [], readinessUnproven: ['docs/adr/B/tasks'] }),
    [{ task: 'docs/adr/A/tasks/T1.md', adrNext: 'ready', workNext: 'not offered', adrNextSays: null }])
  // DIRTY: with B read, T2 IS a disagreement.
  assert.deepEqual(compareReaders(adrNext, { ready: [], readinessUnproven: [] }).map(d => d.task),
    ['docs/adr/A/tasks/T1.md', 'docs/adr/B/tasks/T2.md'])
  // work-next ready where adr-next answered otherwise; C answered nothing, so its task is not compared.
  const other = compareReaders(adrNext, { ready: ['docs/adr/A/tasks/T9.md', 'docs/adr/C/tasks/T3.md'], readinessUnproven: [] })
  assert.deepEqual(other.filter(d => d.workNext === 'ready').map(d => d.task), ['docs/adr/A/tasks/T9.md'])
  assert.deepEqual(compareReaders(adrNext, null), [], 'a crashed work-next made no observation')
})

test('failedToRun: a child killed at the deadline is said to have been killed, with the budget', () => {
  assert.match(failedToRun({ code: 'ETIMEDOUT' }, 120_000), /killed at the probe's 120s budget/)
  assert.match(failedToRun({ code: 'ETIMEDOUT' }), /killed at the probe's budget/)
  assert.equal(failedToRun({ code: 'ENOENT' }), 'did not start: ENOENT')
  assert.equal(failedToRun({ message: 'boom' }), 'did not start: boom')
})

// BACKLOG §270: five "disagreements" on an outside corpus were every one a task of
// a Superseded record. adr-next answers for a plan and says it is one; work-next
// offers only work orders. That is two readers answering different questions.
test('compareReaders: a task of a record that is not Accepted is not a disagreement', () => {
  const adrNext = [
    { tasksDir: 'docs/adr/S/tasks', undecided: true, ready: [{ id: 'T1', path: 'docs/adr/S/tasks/T1.md', unproven: null }] },
    { tasksDir: 'docs/adr/A/tasks', undecided: false, ready: [{ id: 'T2', path: 'docs/adr/A/tasks/T2.md', unproven: null }] },
    { tasksDir: 'docs/adr/U/tasks', undecided: null, ready: [{ id: 'T3', path: 'docs/adr/U/tasks/T3.md', unproven: null }] },
  ]
  // S is a plan; A and U are compared — U because "could not tell" is not "undecided".
  assert.deepEqual(compareReaders(adrNext, { ready: [], readinessUnproven: [] }).map(d => d.task),
    ['docs/adr/A/tasks/T2.md', 'docs/adr/U/tasks/T3.md'])
})

// Reported from a static-site repository's 2.107.0 run: the working tree was
// byte-identical before and after, but the SessionStart call appended
// `.git/quality-harness/sessions/corpus-probe-<pid>.jsonl`. The probe pointed its
// plugin data and temp directories at scratch and said nothing was written beside
// the corpus; the session log is resolved from the repository's git dir, which
// neither variable controls. A read-only probe leaves nothing in the corpus.
test('probe: a run leaves nothing in the probed repository, its git dir included', () => {
  const repo = mkdtempSync(path.join(os.tmpdir(), 'qh-probe-readonly-'))
  try {
    assert.equal(spawnSync('git', ['init', '-q'], { cwd: repo, encoding: 'utf8', timeout: 10_000 }).status, 0)
    const report = probe(repo)
    assert.deepEqual(report.couldNotRun, [], JSON.stringify(report.couldNotRun))
    // ADR-064 T1: every report says which readers answered.
    assert.match(report.probe.readers?.sha256 ?? '', /^[0-9a-f]{64}$/, JSON.stringify(report.probe))
    assert.ok(!existsSync(path.join(repo, '.git', 'quality-harness')),
      'the probe must not write quality-harness state into the probed repository')
  } finally {
    rmSync(repo, { recursive: true, force: true })
  }
})

// A Windows chaos round of 626934a. F-5a: adr-lint, run per record, wrote its
// advice-survival note into the probed repository's git dir. F-1 and F-2: a record
// whose status the readers could not read made `records` 0 with `look` ok and was
// never linted, so the probe said nothing about the one file it could not use.
test('probe: a corpus with records is linted without writing, and a record it cannot use is named', () => {
  const repo = mkdtempSync(path.join(os.tmpdir(), 'qh-probe-undecided-'))
  try {
    const adr = path.join(repo, 'docs', 'adr')
    mkdirSync(adr, { recursive: true })
    writeFileSync(path.join(adr, 'ADR-001-readable.md'), '# ADR-001: Readable\n\n**Status:** Accepted\n\n## Decision\n\nx\n')
    writeFileSync(path.join(adr, 'ADR-002-fullwidth.md'), '# ADR-002: Fullwidth\n\n**Status：** Accepted\n\n## Decision\n\ny\n')
    for (const args of [['init', '-q'], ['add', '.']]) {
      assert.equal(spawnSync('git', args, { cwd: repo, encoding: 'utf8', timeout: 10_000 }).status, 0)
    }
    const report = probe(repo)
    assert.deepEqual(report.undecided.map(entry => entry.file), ['docs/adr/ADR-002-fullwidth.md'], JSON.stringify(report.undecided))
    const linted = Object.fromEntries(report.adrLint.map(entry => [entry.file, entry.undecided ?? false]))
    assert.deepEqual(linted, { 'docs/adr/ADR-001-readable.md': false, 'docs/adr/ADR-002-fullwidth.md': true })
    assert.ok(!existsSync(path.join(repo, '.git', 'qh-advice-survival.json')),
      'adr-lint run by the probe must not record into the probed repository')
  } finally {
    rmSync(repo, { recursive: true, force: true })
  }
})

// BACKLOG §345: a fresh corpus's runner found every `undecided[].reason` null, so a plan, a status
// nobody here knows and a record with no status line all read alike. Each now says which.
test('probe: a record held back says why — a plan, an unknown status, or none read', () => {
  const repo = mkdtempSync(path.join(os.tmpdir(), 'qh-probe-reason-'))
  try {
    const adr = path.join(repo, 'docs', 'adr')
    mkdirSync(adr, { recursive: true })
    writeFileSync(path.join(adr, 'ADR-001-accepted.md'), '# ADR-001: Accepted\n\n**Status:** Accepted\n\n## Decision\n\nx\n')
    writeFileSync(path.join(adr, 'ADR-002-proposed.md'), '# ADR-002: Proposed\n\n**Status:** Proposed\n\n## Decision\n\nx\n')
    writeFileSync(path.join(adr, 'ADR-003-free-text.md'), '# ADR-003: Free text\n\n**Status:** Frontend-driven (no backend work required)\n\n## Decision\n\nx\n')
    writeFileSync(path.join(adr, 'ADR-004-fullwidth.md'), '# ADR-004: Fullwidth\n\n**Status：** Accepted\n\n## Decision\n\ny\n')
    for (const args of [['init', '-q'], ['add', '.']]) {
      assert.equal(spawnSync('git', args, { cwd: repo, encoding: 'utf8', timeout: 10_000 }).status, 0)
    }
    const reasons = Object.fromEntries(probe(repo).undecided.map(entry => [path.basename(entry.file), entry.reason]))
    assert.deepEqual(reasons, {
      'ADR-002-proposed.md': 'a plan, not yet decided',
      'ADR-003-free-text.md': 'a status this reader does not recognise',
      'ADR-004-fullwidth.md': 'no status line this reader can read',
    }, JSON.stringify(reasons))
  } finally {
    rmSync(repo, { recursive: true, force: true })
  }
})

// Codex review of 2.108.0: an override that is the SAME directory for every
// repository merged two worktrees' check records, so one read the other's pass as
// its own. The override is a root; each repository keeps its own place under it.
test('stateDir: an override keeps each repository apart', () => {
  const a = mkdtempSync(path.join(os.tmpdir(), 'qh-state-a-'))
  const b = mkdtempSync(path.join(os.tmpdir(), 'qh-state-b-'))
  const root = mkdtempSync(path.join(os.tmpdir(), 'qh-state-root-'))
  const saved = process.env.QUALITY_HARNESS_STATE_DIR
  try {
    for (const dir of [a, b]) assert.equal(spawnSync('git', ['init', '-q'], { cwd: dir, encoding: 'utf8', timeout: 10_000 }).status, 0)
    process.env.QUALITY_HARNESS_STATE_DIR = root
    const one = stateDir(a)
    const two = stateDir(b)
    assert.notEqual(one, two, 'two repositories under one override must not share state')
    assert.ok(one.startsWith(path.resolve(root)) && two.startsWith(path.resolve(root)), `${one} ${two}`)
  } finally {
    if (saved === undefined) delete process.env.QUALITY_HARNESS_STATE_DIR
    else process.env.QUALITY_HARNESS_STATE_DIR = saved
    for (const dir of [a, b, root]) rmSync(dir, { recursive: true, force: true })
  }
})

// ADR-064 T1. `probe.sha256` covers corpus-probe.mjs alone, so attestations at four
// different shas carried one hash while the readers changed. The fingerprint covers
// every reader file, and is built in a scratch plugin of its own (CLAUDE.md §9).
function scratchPlugin(prefix, nest = []) {
  const top = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), prefix)))
  const plugin = path.join(top, ...nest, 'plugin')
  const put = (rel, text) => {
    mkdirSync(path.dirname(path.join(plugin, rel)), { recursive: true })
    writeFileSync(path.join(plugin, rel), text)
  }
  put('bin/adr-lint', '#!/usr/bin/env python3\nprint(1)\n')
  put('hooks/hooks.json', '{}\n')
  put('lib/record.py', 'X = 1\n')
  put('scripts/a.mjs', 'export const a = 1\n')
  put('scripts/z.mjs', 'export const z = 1\n')
  writeFileSync(path.join(top, '.gitignore'), '__pycache__/\n')
  return { top, plugin, put }
}
const git = (cwd, ...args) => spawnSync('git', ['-c', 'user.name=T', '-c', 'user.email=t@example.invalid', ...args], { cwd, encoding: 'utf8', timeout: 30_000 })

test('the probe fingerprints the readers it ran', () => {
  const { top, plugin, put } = scratchPlugin('qh-fp-')
  try {
    const first = readerFingerprint(plugin).sha256
    assert.match(first, /^[0-9a-f]{64}$/)
    put('scripts/z.mjs', 'export const z = 2\n')
    const changed = readerFingerprint(plugin).sha256
    assert.notEqual(changed, first, 'a change to the LAST reader file in sort order moves the fingerprint')
    put('scripts/z.mjs', 'export const z = 2\r\n')
    assert.equal(readerFingerprint(plugin).sha256, changed, 'a CRLF copy hashes as its LF twin')
    put('lib/__pycache__/record.cpython-314.pyc', 'bytecode')
    put('scripts/.DS_Store', 'finder')
    assert.equal(readerFingerprint(plugin).sha256, changed, '__pycache__ and dotfiles are not readers')
    // The commit is never hashed in: the same files in a checkout hash the same.
    assert.equal(git(top, 'init', '-q').status, 0)
    assert.equal(git(top, 'add', '.').status, 0)
    assert.equal(git(top, 'commit', '-qm', 'x').status, 0)
    assert.equal(readerFingerprint(plugin).sha256, changed)
  } finally { rmSync(top, { recursive: true, force: true }) }
})

test('uncommitted reader edits mark the fingerprint dirty', () => {
  const { top, plugin, put } = scratchPlugin('qh-fp-dirty-')
  const nested = scratchPlugin('qh-fp-nested-', ['vendor'])
  try {
    for (const dir of [top, nested.top]) {
      assert.equal(git(dir, 'init', '-q').status, 0)
      assert.equal(git(dir, 'add', '.').status, 0)
      assert.equal(git(dir, 'commit', '-qm', 'x').status, 0)
    }
    const head = git(top, 'rev-parse', 'HEAD').stdout.trim()
    assert.deepEqual({ git: readerFingerprint(plugin).git, dirty: readerFingerprint(plugin).dirty }, { git: head, dirty: false })
    put('bin/adr-lint', '#!/usr/bin/env python3\nprint(2)\n')
    assert.equal(readerFingerprint(plugin).dirty, true, 'an uncommitted reader edit is dirty')
    const vendored = readerFingerprint(nested.plugin)
    assert.deepEqual({ git: vendored.git, dirty: vendored.dirty }, { git: null, dirty: null },
      'a plugin inside another repository is not that repository\'s checkout')
  } finally {
    rmSync(top, { recursive: true, force: true })
    rmSync(nested.top, { recursive: true, force: true })
  }
})

// ADR-064 T4. A disk walk that took minutes per record, and an adr-next run past
// work-next's 60 s budget, were found only because a peer noticed: the report had
// no timing. Every spawn is timed, including one that failed.
test('every reader spawn in the probe report is timed', () => {
  const repo = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), 'qh-probe-timed-')))
  try {
    mkdirSync(path.join(repo, 'docs', 'adr', 'ADR-001-x', 'tasks'), { recursive: true })
    writeFileSync(path.join(repo, 'docs', 'adr', 'ADR-001-x.md'), '# ADR-001: x\n\n**Status:** Accepted\n\n## Context\n\nx\n\n## Decision\n\ny\n')
    writeFileSync(path.join(repo, 'docs', 'adr', 'ADR-001-x', 'tasks', 'T1-a.md'), '# Task ADR-001-T1: a\n\n## Verification Log\n\n')
    assert.equal(git(repo, 'init', '-q').status, 0)
    const report = probe(repo)
    assert.ok(report.adrLint.length >= 1, 'the scratch corpus has a record, so adr-lint ran')
    assert.ok(['per-record', 'batch'].includes(report.probe.adrLintSource?.mode), 'the report identifies how this probe ran adr-lint')
    assert.equal(Object.hasOwn(report, 'adrLintSource'), false, 'batch timing belongs to the run metadata so it cannot change the comparison of reader results')
    const readers = new Set(report.timings.map(entry => entry.reader))
    for (const name of ['adr-lint', 'adr-next', 'work-next', 'adr-state', 'SessionStart', 'corpus-report']) {
      assert.ok(readers.has(name), `${name} is timed: ${JSON.stringify(report.timings)}`)
    }
    assert.ok(report.timings.every(entry => Number.isInteger(entry.ms) && entry.ms >= 0), JSON.stringify(report.timings))
    assert.ok(report.slowest.length <= 5 && report.slowest.every((entry, i, all) => i === 0 || all[i - 1].ms >= entry.ms), JSON.stringify(report.slowest))
    // A reader killed at its budget is timed too: a null reader still has its time.
    const starved = probe(repo, { timeoutMs: 1 })
    assert.ok(starved.couldNotRun.length > 0, 'a 1 ms budget kills the readers')
    assert.ok(starved.timings.some(entry => entry.reader === 'work-next'), JSON.stringify(starved.timings))
  } finally { rmSync(repo, { recursive: true, force: true }) }
})

// The fingerprint reads every reader directory, not only `scripts/`: a `record.py`
// change changes what adr-lint and adr-next decide, and `hooks` wires which reader
// runs when (plugin/scripts/reader-paths.mjs).
test('the reader fingerprint covers lib and hooks', () => {
  const { top, plugin, put } = scratchPlugin('qh-fp-dirs-')
  try {
    const before = readerFingerprint(plugin).sha256
    put('lib/record.py', 'X = 2\n')
    const afterLib = readerFingerprint(plugin).sha256
    assert.notEqual(afterLib, before, 'a lib/ change moves the fingerprint')
    put('hooks/hooks.json', '{"x": 1}\n')
    assert.notEqual(readerFingerprint(plugin).sha256, afterLib, 'a hooks/ change moves the fingerprint')
  } finally { rmSync(top, { recursive: true, force: true }) }
})

// ADR-064 T2. Every comparison between two runs of one corpus was done by a peer by
// hand: unbacked 15 → 47, readinessUnproven 3 → 2, an adrLint total 67/92 → 68/91.
// `--diff <before> <after>` reads two saved reports, runs nothing, and prints only
// what changed — scrubbed again, because an older probe's scrubber leaked paths.
const probeScript = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'plugin', 'scripts', 'corpus-probe.mjs')
const baseReport = () => ({
  probe: { version: '2.109.0', sha256: 'p'.repeat(64), readers: { sha256: 'a'.repeat(64), git: null, dirty: null } },
  root: '.', look: 'ok', corpora: ['docs/adr'],
  workNext: { records: 1, accepted: 1, tasks: 1, ready: [], unbacked: [], readinessUnproven: [] },
  adrState: { read: 1, governing: 1 },
  adrLint: [{ file: 'docs/adr/ADR-001-a.md', exit: 0, verdict: 'PASS' }],
  sessionStart: { exit: 0, lines: ['Verification: x'] },
  couldNotRun: [], disagreements: [],
  timings: [{ reader: 'adr-next', target: 'docs/adr/ADR-001-a/tasks', ms: 1000 }, { reader: 'work-next', target: null, ms: 100 }],
})
function diffOf(before, after) {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh-probe-diff-'))
  try {
    writeFileSync(path.join(dir, 'before.json'), JSON.stringify(before))
    writeFileSync(path.join(dir, 'after.json'), JSON.stringify(after))
    const run = spawnSync(process.execPath, [probeScript, '--diff', path.join(dir, 'before.json'), path.join(dir, 'after.json')], { encoding: 'utf8', timeout: 30_000 })
    return { status: run.status, lines: run.stdout.split('\n').filter(Boolean), stderr: run.stderr }
  } finally { remove(dir) }
}

test('corpus-probe --diff names what changed between two runs of one corpus', () => {
  const before = baseReport()
  const after = baseReport()
  after.probe.readers.sha256 = 'b'.repeat(64)
  after.adrLint[0] = { file: 'docs/adr/ADR-001-a.md', exit: 1, verdict: 'FAIL', reason: 'T1-a.md:12: a row' }
  after.workNext.unbacked = ['docs/adr/ADR-001-a/tasks/T1-a.md']
  after.timings = [{ reader: 'adr-next', target: 'docs/adr/ADR-001-a/tasks', ms: 3000 }, { reader: 'work-next', target: null, ms: 900 }]
  const { status, lines, stderr } = diffOf(before, after)
  assert.equal(status, 0, stderr)
  assert.deepEqual(lines, [
    `readers: ${'a'.repeat(12)}… → ${'b'.repeat(12)}…`,
    'workNext.unbacked: + docs/adr/ADR-001-a/tasks/T1-a.md',
    'adrLint docs/adr/ADR-001-a.md: PASS → FAIL — T1-a.md:12: a row',
    'slower: adr-next docs/adr/ADR-001-a/tasks 1000 → 3000 ms',
  ], 'work-next went 100 → 900 ms, doubled by under a second: no line')
})

test('corpus-probe --diff over two identical reports says nothing changed', () => {
  assert.deepEqual(diffOf(baseReport(), baseReport()).lines, ['nothing changed'])
  const older = baseReport()
  delete older.workNext.unbacked
  delete older.timings
  const { lines } = diffOf(older, baseReport())
  assert.deepEqual(lines, ['before lacks workNext.unbacked', 'before lacks timings'])
})

// The corpus-probe load lead (BACKLOG, 2026-10-14): seven probes sent at once drove the load to about
// 22 on 10 cores, and every "slower" line of those rounds compared timings taken under different
// contention. A report says the load it ran under; --diff marks a slower line it cannot attribute.
test('a probe records the load it ran under, at its start and its end', () => {
  const repo = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), 'qh-probe-load-')))
  try {
    assert.equal(git(repo, 'init', '-q').status, 0)
    const samples = [{ load: 2, cores: 10 }, { load: 12.5, cores: 10 }]
    const report = probe(repo, { timeoutMs: 1, sampler: () => samples.shift() })
    assert.deepEqual(report.load, { start: 2, end: 12.5, cores: 10 })
    // DIRTY twin: a platform with no load average (Windows) is unread, never a quiet 0.
    const unread = probe(repo, { timeoutMs: 1, sampler: () => ({ load: null, cores: 10 }) })
    assert.deepEqual(unread.load, { start: null, end: null, cores: 10 })
  } finally { remove(repo) }
})

test('corpus-probe --diff marks a slower line it cannot attribute to a reader', () => {
  const quiet = { start: 1, end: 1.5, cores: 10 }
  const slowerAfter = (beforeLoad, afterLoad) => {
    const before = { ...baseReport(), load: beforeLoad }
    const after = { ...baseReport(), load: afterLoad }
    if (beforeLoad === undefined) delete before.load
    after.timings = [{ reader: 'adr-next', target: 'docs/adr/ADR-001-a/tasks', ms: 3000 }, { reader: 'work-next', target: null, ms: 100 }]
    const { status, lines, stderr } = diffOf(before, after)
    assert.equal(status, 0, stderr)
    return lines
  }
  const slower = 'slower: adr-next docs/adr/ADR-001-a/tasks 1000 → 3000 ms'
  // CLEAN: both runs on a quiet machine, so the line stands as it is.
  assert.deepEqual(slowerAfter(quiet, quiet), [slower])
  // DIRTY: either run contended, and the line says which, with the load it saw.
  assert.deepEqual(slowerAfter(quiet, { start: 3, end: 22, cores: 10 }),
    [`${slower} — unattributable: the after run had load 22 on 10 cores`])
  assert.deepEqual(slowerAfter({ start: 15, end: 2, cores: 10 }, { start: 3, end: 10.001, cores: 10 }),
    [`${slower} — unattributable: the before run had load 15 on 10 cores, the after run had load 10.001 on 10 cores`])
  // Could not look: a load that was not read, or a report from before the field, is unknown, never quiet.
  assert.deepEqual(slowerAfter({ start: null, end: null, cores: 10 }, quiet),
    [`${slower} — load unknown for the before run, so this may be the machine`])
  assert.deepEqual(slowerAfter(undefined, quiet),
    ['before lacks load', `${slower} — load unknown for the before run, so this may be the machine`])
})
test('corpus-probe --diff re-scrubs its inputs and never compares an unreadable run', () => {
  const before = baseReport()
  const after = baseReport()
  after.adrLint[0] = { file: 'docs/adr/ADR-001-a.md', exit: 1, verdict: 'FAIL', reason: 'C:\\Users\\Someone\\repo\\x.md and /home/someone/repo/y.md' }
  const leaked = diffOf(before, after).lines.join('\n')
  assert.match(leaked, /PASS → FAIL/)
  assert.doesNotMatch(leaked, /Someone|someone/, leaked)
  const moved = baseReport()
  moved.corpora = ['docs/decisions']
  assert.deepEqual(diffOf(baseReport(), moved).lines, ['corpora differ (docs/adr → docs/decisions): not compared'])
  const blind = baseReport()
  blind.look = 'UNPROVEN'
  assert.deepEqual(diffOf(baseReport(), blind).lines, ['look: ok → UNPROVEN: not compared'])
  const broken = diffOf(baseReport(), baseReport())
  assert.equal(broken.status, 0)
})

// ADR-064 T3. Eight attestations were transcribed by hand, and seven of the eleven
// written on 2026-09-24 carry null counts because the report had no scalar to copy.
// `--attest <label> <report>` writes it from the saved report. Its `at` is a commit
// only when the reader files match that commit: release-evidence compares commits
// and cannot see a runner's working tree.
function attestOf(report, label = 'macos-rust') {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh-probe-attest-'))
  try {
    writeFileSync(path.join(dir, 'new.json'), JSON.stringify(report))
    const run = spawnSync(process.execPath, [probeScript, '--attest', label, path.join(dir, 'new.json')], { encoding: 'utf8', timeout: 30_000 })
    assert.equal(run.status, 0, run.stderr)
    return JSON.parse(run.stdout)
  } finally { remove(dir) }
}
const attestable = () => {
  const report = baseReport()
  report.probe = { ...report.probe, date: '2026-09-25', platform: 'Darwin 27.0.0', node: '24.11.1', python: '3.14.7',
    readers: { sha256: 'a'.repeat(64), git: 'c'.repeat(40), dirty: false } }
  report.adrNext = [{ tasksDir: 'docs/adr/ADR-001-a/tasks', ready: [{ id: 'T1', path: 'docs/adr/ADR-001-a/tasks/T1-a.md' }] }]
  report.frozenTaskDirs = ['docs/adr-archive/ADR-000-old/tasks']
  report.workNext.readinessUnproven = ['docs/adr/ADR-002-b/tasks']
  report.couldNotRun = [{ reader: 'adr-state', why: 'x' }]
  return report
}

test('corpus-probe --attest writes an attestation release-evidence accepts', () => {
  const attestation = attestOf(attestable())
  assert.equal(attestation.at, 'c'.repeat(40))
  assert.equal(outsideRun(['plugin/scripts/lifecycle.mjs'], [{ file: 'x.json', ...attestation }], () => true).verdict, 'attested')
  assert.deepEqual({ date: attestation.date, plugin: attestation.plugin, kind: attestation.kind, probeSha256: attestation.probeSha256,
    readers: attestation.readers, platform: attestation.platform, node: attestation.node, python: attestation.python,
    corpus: attestation.corpus, couldNotRun: attestation.couldNotRun, disagreements: attestation.disagreements,
    readinessUnproven: attestation.readinessUnproven, runner: attestation.runner, found: attestation.found }, {
    date: '2026-09-25', plugin: '2.109.0', kind: 'probe', probeSha256: 'p'.repeat(64), readers: 'a'.repeat(64),
    platform: 'Darwin 27.0.0', node: '24.11.1', python: '3.14.7', corpus: { records: 1, tasks: 1, taskDirectories: 2 },
    couldNotRun: 1, disagreements: 0, readinessUnproven: 1, runner: 'macos-rust', found: '',
  })
  const text = JSON.stringify(attestation)
  assert.doesNotMatch(text, /docs\/|ADR-001|T1-a/, `counts only, nothing from the corpus: ${text}`)
})

test('corpus-probe --attest leaves at null over uncommitted readers', () => {
  const dirty = attestable()
  dirty.probe.readers.dirty = true
  const edited = attestOf(dirty)
  assert.equal(edited.at, null)
  assert.match(edited.atReason, /reader files modified at HEAD/)
  const cached = attestable()
  cached.probe.readers = { sha256: 'a'.repeat(64), git: null, dirty: null }
  const installed = attestOf(cached)
  assert.equal(installed.at, null)
  assert.match(installed.atReason, /not a git checkout/)
  for (const attestation of [edited, installed]) {
    assert.notEqual(outsideRun(['plugin/scripts/lifecycle.mjs'], [{ file: 'x.json', ...attestation }], () => true).verdict, 'attested')
  }
  const unread = attestable()
  unread.workNext = null
  assert.deepEqual(attestOf(unread).corpus, { records: null, tasks: null, taskDirectories: 2 }, 'a reader that did not answer is null, never 0')
})

// A Windows chaos round of 916b515 (lexical-mango, an NTFS junction loop): a probe whose
// listing failed attested zero counts at a commit, which release-evidence read as a run.
test('corpus-probe --attest leaves at null over a probe that could not look', () => {
  for (const blind of [report => { report.look = 'UNPROVEN' }, report => { report.workNext.look = 'UNPROVEN' }]) {
    const report = attestable()
    blind(report)
    const attested = attestOf(report)
    assert.equal(attested.at, null)
    assert.match(attested.atReason, /could not look at the corpus/)
    assert.notEqual(outsideRun(['plugin/scripts/lifecycle.mjs'], [{ file: 'x.json', ...attested }], () => true).verdict, 'attested')
  }
  // Clean twin: a PARTIAL look still ran every reader over what it listed.
  const partial = attestable()
  partial.look = 'PARTIAL'
  assert.equal(attestOf(partial).at, 'c'.repeat(40))
})

// Cold review of 833ea52. The fingerprint was taken once, after every reader ran, so a
// run whose readers moved under it — a commit mid-run, a mutation campaign restoring
// files — reported the commit it ENDED at, which release-evidence would accept. And a
// dirty check that could not run was worded as an observation of modified files.
test('an attestation has no commit when the readers moved during the run, and says why it has none', () => {
  const same = { sha256: 'a'.repeat(64), git: 'c'.repeat(40), dirty: false }
  assert.deepEqual(readersOfRun(same, { ...same }), same)
  const moved = readersOfRun(same, { ...same, sha256: 'b'.repeat(64) })
  assert.equal(moved.moved, true)
  const committed = readersOfRun(same, { ...same, git: 'd'.repeat(40) })
  assert.equal(committed.moved, true, 'a commit during the run moves the readers too')
  const reason = readers => {
    const attested = attestation({ probe: { readers } }, 'x')
    assert.equal(attested.at, null)
    return attested.atReason
  }
  assert.match(reason(moved), /readers changed while the probe ran/)
  assert.match(reason({ ...same, dirty: null }), /could not be checked/)
  assert.match(reason({ ...same, dirty: true }), /reader files modified at HEAD/)
  assert.match(reason({ sha256: 'a'.repeat(64), git: null, dirty: null }), /not a git checkout/)
})

// Codex review of 833ea52. A FAIL that stays a FAIL for a DIFFERENT reason — one defect
// fixed, another exposed — printed "nothing changed". And a saved file that is not a
// report was echoed into the error (a JSON parse message quotes the input) or, as
// `null`, crashed with a stack full of absolute paths.
test('corpus-probe --diff names a changed FAIL reason, and a file that is not a report is refused cleanly', () => {
  const before = baseReport()
  before.adrLint[0] = { file: 'docs/adr/ADR-001-a.md', exit: 1, verdict: 'FAIL', reason: 'T1-a.md:12: first defect' }
  const after = baseReport()
  after.adrLint[0] = { file: 'docs/adr/ADR-001-a.md', exit: 1, verdict: 'FAIL', reason: 'T1-a.md:30: second defect' }
  assert.deepEqual(diffOf(before, after).lines, ['adrLint docs/adr/ADR-001-a.md: FAIL, reason changed — T1-a.md:30: second defect'])
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh-probe-notreport-'))
  try {
    // An invalid token, which V8's parse error quotes back ("…" is not valid JSON).
    writeFileSync(path.join(dir, 'secret.json'), 'SECRET-VALUE-123 is not json')
    writeFileSync(path.join(dir, 'null.json'), 'null')
    writeFileSync(path.join(dir, 'ok.json'), JSON.stringify(baseReport()))
    for (const bad of ['secret.json', 'null.json']) {
      for (const args of [['--diff', path.join(dir, bad), path.join(dir, 'ok.json')], ['--attest', 'x', path.join(dir, bad)]]) {
        const run = spawnSync(process.execPath, [probeScript, ...args], { encoding: 'utf8', timeout: 30_000 })
        assert.equal(run.status, 2, `${args.join(' ')}: ${run.stderr}`)
        assert.match(run.stderr, bad === 'null.json' ? /is not a report \(not a JSON object\)/ : /is not a report \(not valid JSON\)/)
        // /SECRET/, not the whole value: V8 truncates the excerpt it quotes ("SECRET-VAL"...).
        assert.doesNotMatch(run.stderr, /SECRET|at .*\.mjs:\d+|TypeError/, run.stderr)
      }
    }
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

// BACKLOG §289 item 6. Standalone rather than added to the diff tests above, which
// ADR-064 T2/T3 lock: a reader that did not answer on one side is ONE line, not one
// per field (the locked twin shows a missing single FIELD is still named).
test('corpus-probe --diff names a reader absent on one side once', () => {
  const unanswered = baseReport()
  unanswered.workNext = null
  const missing = diffOf(baseReport(), unanswered).lines
  assert.deepEqual(missing.filter(line => /workNext/.test(line)),
    ['workNext: after has no answer from this reader (see couldNotRun), so its fields are not compared'], missing.join('\n'))
})

// BACKLOG §289 item 5: when work-next did not answer and corpus-report DID count,
// those counts are used and say where from, rather than null beside a report that
// holds both. Null stays null when neither answered (the locked test above).
test('an attestation falls back to corpus-report counts when work-next did not answer', () => {
  const unread = attestable()
  unread.workNext = null
  // The real reader's shape: `records` is a count (corpus-report.mjs recordCount).
  unread.corpusReport = [{ root: 'docs/adr', totals: { tasks: 3 }, records: 2 }, { root: 'x', totals: null, records: null }]
  assert.deepEqual(attestOf(unread).corpus, { records: 2, tasks: 3, taskDirectories: 2, countsFrom: 'corpusReport' })
})

// A Windows chaos round of 916b515 (scalable-badger C-5): adr-lint over a locked task
// gave `{"verdict":"exit 1","reason":""}`, a failure with nothing behind it. An exit-code
// verdict now carries what the gate said. A directory named like a task stands in for
// the lock on every platform.
test('an adr-lint verdict that is only an exit code carries what the gate said', () => {
  const root = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), 'qh-probe-exit-')))
  try {
    mkdirSync(path.join(root, 'docs', 'adr', 'ADR-001-a', 'tasks', 'T1-locked.md'), { recursive: true })
    writeFileSync(path.join(root, 'docs', 'adr', 'ADR-001-a.md'), '# ADR-001: a\n\n**Status:** Accepted\n\n## Context\n\nc\n')
    spawnSync('git', ['init', '-q'], { cwd: root, encoding: 'utf8', timeout: 30_000 })
    const run = spawnSync(process.execPath, [probeScript, '--json'], { cwd: root, encoding: 'utf8', timeout: 300_000 })
    assert.equal(run.status, 0, run.stderr)
    const [lint] = JSON.parse(run.stdout).adrLint
    assert.equal(lint.verdict, 'exit 2', JSON.stringify(lint))
    assert.match(lint.reason ?? '', /could not run: \S*T1-locked\.md/, JSON.stringify(lint))
  } finally { rmSync(root, { recursive: true, force: true }) }
})

// A corpus-chaos run of 916b515 (ts-generator, a sparse checkout): the probe spawned
// adr-lint once per record git lists and the disk lacks, 164 of them, 48 s against 4 s,
// for a verdict that could never be reached. Such a file is named `unread`, with its reason.
test('a record the corpus reader never opened is named unread, not linted', () => {
  const root = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), 'qh-probe-unread-')))
  try {
    mkdirSync(path.join(root, 'docs', 'adr'), { recursive: true })
    writeFileSync(path.join(root, 'docs', 'adr', 'ADR-001-gone.md'), '# ADR-001: gone\n\n**Status:** Accepted\n')
    const git = (...args) => spawnSync('git', ['-c', 'user.name=T', '-c', 'user.email=t@example.invalid', ...args], { cwd: root, encoding: 'utf8', timeout: 30_000 })
    git('init', '-q'); git('add', '-A'); git('commit', '-qm', 'base', '--no-verify')
    rmSync(path.join(root, 'docs', 'adr', 'ADR-001-gone.md'))
    const run = spawnSync(process.execPath, [probeScript, '--json'], { cwd: root, encoding: 'utf8', timeout: 300_000 })
    assert.equal(run.status, 0, run.stderr)
    const report = JSON.parse(run.stdout)
    assert.deepEqual(report.adrLint.map(({ file, verdict, reason }) => ({ file, verdict, reason })),
      [{ file: 'docs/adr/ADR-001-gone.md', verdict: 'unread', reason: 'ENOENT' }])
  } finally { rmSync(root, { recursive: true, force: true }) }
})

// ADR-082 (docs/specs/2026-10-02-an-attestation-says-what-changed.md, BACKLOG §338): an
// attestation carries how many adr-lint verdicts moved since the runner's earlier report.
// Bound red as node:test `todo`; each task removed `todo` from its own tests.
const probeReport = verdicts => ({
  look: 'ok', corpora: ['fixture'], probe: { readers: {} },
  adrLint: Object.entries(verdicts).map(([file, verdict]) => ({ file, verdict })),
})

test('an attestation counts the adr-lint verdicts that moved since an earlier report', () => {
  const before = probeReport({ 'a.md': 'PASS', 'b.md': 'FAIL', 'c.md': 'PASS', 'd.md': 'PASS', 'gone.md': 'PASS' })
  const after = probeReport({ 'a.md': 'FAIL', 'b.md': 'PASS', 'c.md': 'PASS', 'd.md': null, 'new.md': 'FAIL' })
  // PASS → could not run counts as a regression too; a record in only one report is not compared.
  assert.deepEqual(attestation(after, 'x', { since: before }).verdictChanges, { compared: 4, passToFail: 2, failToPass: 1 })
  // One comparison: every record the attestation counts is a line --diff prints.
  const lines = diffReports(before, after)
  for (const file of ['a.md', 'b.md', 'd.md']) assert.ok(lines.some(line => line.startsWith(`adrLint ${file}: `)), lines.join('\n'))
})

test('an attestation that compared nothing says null, never zero', () => {
  const report = probeReport({ 'a.md': 'PASS' })
  assert.equal(attestation(report, 'x').verdictChanges, null)
  assert.equal(attestation(report, 'x', { since: { ...report, corpora: ['other'] } }).verdictChanges, null)
  assert.equal(attestation(report, 'x', { since: { ...report, look: 'UNPROVEN' } }).verdictChanges, null)
})

// BACKLOG §346: --diff compared no `undecided[]` and no environment, so a record that became
// undecided, or whose undecided reason moved, and an interpreter that changed between two runs
// (python 3.14.7 → 3.14.8, a 3.8.4 run) all printed "nothing changed".
test('--diff names undecided records that came, went or changed reason, and an environment change', () => {
  const base = { look: 'ok', corpora: ['fixture'], adrLint: [] }
  const before = { ...base, probe: { readers: {}, platform: 'Darwin 27.0.0', node: '26.10.0', python: '3.14.7' },
    undecided: [{ file: 'a.md', status: null, reason: 'no status line' }, { file: 'b.md', status: 'Draft', reason: 'not acted on' }] }
  const after = { ...base, probe: { readers: {}, platform: 'Darwin 27.0.0', node: '26.10.0', python: '3.14.8' },
    undecided: [{ file: 'a.md', status: null, reason: 'it holds a NUL byte' }, { file: 'c.md', status: null, reason: 'unreadable' }] }
  const lines = diffReports(before, after)
  assert.ok(lines.includes('environment: python 3.14.7 → 3.14.8'), lines.join('\n'))
  assert.ok(lines.includes('undecided: + c.md'), lines.join('\n'))
  assert.ok(lines.includes('undecided: - b.md'), lines.join('\n'))
  assert.ok(lines.includes('undecided a.md: reason changed — it holds a NUL byte'), lines.join('\n'))
  // The control: two identical reports still say nothing changed.
  assert.deepEqual(diffReports(before, before), ['nothing changed'])
})

test('corpus-probe --attest --since prints the verdict changes', () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh-attest-since-'))
  try {
    writeFileSync(path.join(dir, 'before.json'), JSON.stringify(probeReport({ 'a.md': 'PASS' })))
    writeFileSync(path.join(dir, 'after.json'), JSON.stringify(probeReport({ 'a.md': 'FAIL' })))
    const cli = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'plugin', 'scripts', 'corpus-probe.mjs')
    const run = spawnSync(process.execPath, [cli, '--attest', 'x', path.join(dir, 'after.json'), '--since', path.join(dir, 'before.json')],
      { encoding: 'utf8', timeout: 30_000, windowsHide: true })
    assert.equal(run.status, 0, run.stderr)
    assert.deepEqual(JSON.parse(run.stdout).verdictChanges, { compared: 1, passToFail: 1, failToPass: 0 })
    const missing = spawnSync(process.execPath, [cli, '--attest', 'x', path.join(dir, 'after.json'), '--since', path.join(dir, 'absent.json')],
      { encoding: 'utf8', timeout: 30_000, windowsHide: true })
    assert.equal(missing.status, 2, 'an unreadable --since is an unreadable report')
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

// The stand-in review of ADR-082 (2026-10-02): a report compared against one taken by the same
// readers compares nothing, and a record listed twice counts once, as --diff reads it.
test('an attestation compares only an earlier reading, and counts each record once', () => {
  const readers = sha256 => ({ probe: { readers: { sha256 } } })
  const earlier = { ...probeReport({ 'a.md': 'PASS', 'b.md': 'FAIL' }), ...readers('aaa') }
  const same = { ...probeReport({ 'a.md': 'FAIL', 'b.md': 'FAIL' }), ...readers('aaa') }
  assert.equal(attestation(same, 'x', { since: earlier }).verdictChanges, null, 'the same readers say nothing about a change')
  const twice = { ...probeReport({}), adrLint: [{ file: 'd.md', verdict: 'FAIL' }, { file: 'd.md', verdict: 'PASS' }], ...readers('bbb') }
  assert.deepEqual(attestation(twice, 'x', { since: { ...probeReport({ 'd.md': 'PASS' }), ...readers('aaa') } }).verdictChanges,
    { compared: 1, passToFail: 0, failToPass: 0 })
})

// BACKLOG §350 C1: with TEMP naming a directory that does not exist, `corpus-probe --json` died
// in mkdtemp with an ENOENT stack trace and no JSON. Where there is nowhere to put its scratch,
// it says so in one line and exits 3, could not run.
test('probe: a temp directory that does not exist is said, not a stack trace', () => {
  const missing = path.join(os.tmpdir(), 'qh-probe-no-such-temp-dir', 'deeper')
  const env = { ...process.env, TMPDIR: missing, TEMP: missing, TMP: missing }
  const run = spawnSync(process.execPath, [probeScript, '--json'], { cwd: path.join(path.dirname(fileURLToPath(import.meta.url)), '..'), env, encoding: 'utf8', timeout: 120_000, windowsHide: true })
  assert.equal(run.status, 3, run.stderr)
  assert.doesNotMatch(run.stderr, /\n\s+at /, 'no stack trace')
  assert.match(run.stderr, /corpus-probe: could not run: the temp directory .* could not be used/)
  // Whose need it is: the probe's own scratch, where it keeps adr-lint's note so it writes nothing into
  // the corpus. adr-lint run alone needs no temp directory, and PASSes (BACKLOG §350 item 6, js-spa-windows).
  assert.match(run.stderr, /the probe keeps adr-lint's advice note and the SessionStart hook's state in its own scratch directory/)
  assert.doesNotMatch(run.stderr, /nowhere to put adr-lint's state/)
})

// adr-lint asked once for the whole corpus (`--batch LIST`, the Go build) instead of once per record.
// The batch counts only when every listed record has its `==> PATH exit=N` line; else the caller
// lints one process per record, as before. A fake adr-lint in a temp bin dir stands for the gate.
// The fake is Python, as the gate is: on Windows spawnGate runs it through the interpreter, never by
// its shebang. It writes bytes, so its newlines stay `\n` on Windows, as the Go build's own do.
function fakeLint(body) {
  const dir = realpathSync.native(mkdtempSync(path.join(os.tmpdir(), 'qh-fake-lint-')))
  const tool = path.join(dir, 'adr-lint')
  writeFileSync(tool, `#!/usr/bin/env python3\n${body}\n`, { mode: 0o755 })
  return { dir, tool }
}
const fakeBatchBody = (cut = Infinity, mode = 'go') => `
import os, sys
a = sys.argv[1:]
if not a or a[0] != '--batch': sys.exit(9)
if os.environ.get('QH_ADR_LINT') != '${mode}': sys.exit(8)
names = [f for f in open(a[1], encoding='utf-8').read().split('\\n') if f]
for i, f in enumerate(names[:${cut === Infinity ? 'None' : cut}]):
    bad = i == 1
    sys.stdout.buffer.write(('==> ' + f + ' exit=' + ('1' if bad else '0') + '\\n[' + ('FAIL' if bad else 'PASS') + '] ' + f + '\\n  finding of ' + str(i) + '\\n').encode('utf-8'))
sys.exit(1 if len(names) > 1 else 0)
`

test('lintBatch: one spawn, QH_ADR_LINT=go, the output split into one run per record', () => {
  const { dir, tool } = fakeLint(fakeBatchBody())
  try {
    const { QH_ADR_LINT: _ignored, ...env } = process.env // the test pins its own answer: an operator's QH_ADR_LINT=py must not turn the batch off here
    const out = lintBatch({ tool, files: ['/r/a.md', '/r/b.md', '/r/c.md'], cwd: dir, env, timeoutMs: 30_000, outputLimit: 1 << 20 })
    assert.ok(out.runs, 'complete batch is accepted')
    assert.deepEqual([...out.runs.keys()], ['/r/a.md', '/r/b.md', '/r/c.md'])
    assert.deepEqual(out.runs.get('/r/b.md'), { status: 1, stdout: '[FAIL] /r/b.md\n  finding of 1\n', stderr: '' })
    assert.equal(out.runs.get('/r/c.md').status, 0)
  } finally { remove(dir) }
})
// The platform as a parameter (CLAUDE.md §7): on Windows the gate is spawned through the Python
// interpreter (`python adr-lint --batch LIST`), never by its shebang. A fake that is not Python is
// then a syntax error, the batch says nothing, and this test is the one that sees it on Linux.
test('lintBatch: the Windows spawn (interpreter + tool) accepts the same complete batch', () => {
  const { dir, tool } = fakeLint(fakeBatchBody())
  try {
    const { QH_ADR_LINT: _ignored, ...env } = process.env
    const spawn = (command, args, options) => spawnGate(command, args, options, 'win32', pythonArgv())
    const out = lintBatch({ tool, files: ['/r/a.md', '/r/b.md', '/r/c.md'], cwd: dir, env, timeoutMs: 30_000, outputLimit: 1 << 20, spawn })
    assert.ok(out.runs, 'complete batch is accepted through the interpreter')
    assert.deepEqual(out.runs.get('/r/b.md'), { status: 1, stdout: '[FAIL] /r/b.md\n  finding of 1\n', stderr: '' })
  } finally { remove(dir) }
})

test('lintBatch: an incomplete batch, a refused one and a missing tool all fall back (runs null)', () => {
  for (const body of [fakeBatchBody(2), 'import sys\nsys.stderr.write("[adr-lint] could not run: no fresh Go build\\n")\nsys.exit(2)', fakeBatchBody(Infinity, 'py')]) {
    const { dir, tool } = fakeLint(body)
    try {
      const out = lintBatch({ tool, files: ['/r/a.md', '/r/b.md', '/r/c.md'], cwd: dir, env: process.env, timeoutMs: 30_000, outputLimit: 1 << 20 })
      assert.equal(out.runs, null, body.slice(0, 40))
    } finally { remove(dir) }
  }
  {
    const { dir, tool } = fakeLint(fakeBatchBody())
    try { assert.equal(lintBatch({ tool, files: ['/r/a.md'], cwd: dir, env: { ...process.env, QH_ADR_LINT: 'py' }, timeoutMs: 30_000, outputLimit: 1 << 20 }).runs, null, 'QH_ADR_LINT=py: no batch') } finally { remove(dir) }
  }
  assert.equal(lintBatch({ tool: '/nonexistent/adr-lint', files: ['/r/a.md'], cwd: '/', env: process.env, timeoutMs: 5_000, outputLimit: 1 << 20 }).runs, null)
})
