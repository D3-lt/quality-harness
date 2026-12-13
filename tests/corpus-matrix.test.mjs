// What every reader SAYS about a corpus shaped unlike this one — spawned, through
// a symlink, compared with a reviewed expectation.
//
// Every product defect that reached an adopter this month was in a reader's
// answer over a consumer-shaped corpus, and every one was found by a peer running
// the readers by hand: fixtures counted as records, retired records offered for
// retirement, a CLI silent through a symlink, a check that could not start under
// cmd.exe (BACKLOG §261, §263, §264). The one foreign fixture had not grown since
// 2026-08-30, its test imported `observe()` instead of spawning, and at one point
// it explicitly ALLOWED the answer that became v2.83.0's defect. So this file
// drives `plugin/scripts/corpus-probe.mjs` — the same command an adopter pastes —
// over every corpus under `tests/fixtures/corpora/` and the foreign one, on every
// CI platform, and holds each answer to
// `expected.json`, which was read and judged, not snapshotted (§112 rejected
// golden text; these are structured values with a reason beside each corpus).
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { cpSync, mkdtempSync, readFileSync, readdirSync, realpathSync, rmSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { after, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { linkDirectory } from './symlink-support.mjs'
import { sourceCore } from './helpers/source-core.mjs'
sourceCore()

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const corporaDir = path.join(repoRoot, 'tests', 'fixtures', 'corpora')
// `os.tmpdir()` unresolved on purpose: on macOS that is the symlinked spelling
// (`/var` → `/private/var`), which is one of the two conditions §264 needs.
const scratch = mkdtempSync(path.join(os.tmpdir(), 'qh-matrix-'))
after(() => rmSync(scratch, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }))

const GIT_ENV = { ...process.env, GIT_AUTHOR_NAME: 'T', GIT_AUTHOR_EMAIL: 't@example.invalid',
  GIT_COMMITTER_NAME: 'T', GIT_COMMITTER_EMAIL: 't@example.invalid' }

/** Copy a corpus into its own repository, then reach both it and the plugin through a symlink. */
function stage(name, source) {
  const real = path.join(scratch, `${name}-real`)
  cpSync(source, real, { recursive: true })
  for (const args of [['init', '-q', '-b', 'main', '.'], ['add', '.'], ['commit', '-qm', 'fixture']]) {
    const r = spawnSync('git', args, { cwd: real, env: GIT_ENV, encoding: 'utf8', timeout: 60_000 })
    assert.equal(r.status, 0, `git ${args.join(' ')}: ${r.stderr}`)
  }
  const corpus = path.join(scratch, `${name}-link`)
  linkDirectory(real, corpus)
  const plugin = path.join(scratch, `${name}-plugin`)
  linkDirectory(path.join(repoRoot, 'plugin'), plugin)
  assert.notEqual(realpathSync(corpus), corpus, 'the corpus really is reached through a link, or §264 is not under test')
  return { corpus, plugin }
}

function probe(name, source) {
  const { corpus, plugin } = stage(name, source)
  const run = spawnSync(process.execPath, [path.join(plugin, 'scripts', 'corpus-probe.mjs'), '--json', '--sweep', '--timeout', '120'],
    { cwd: corpus, encoding: 'utf8', timeout: 300_000 })
  assert.equal(run.status, 0, `${name}: corpus-probe exit ${run.status}\n${run.stderr}\n${run.stdout.slice(0, 2000)}`)
  let report
  try { report = JSON.parse(run.stdout) } catch { assert.fail(`${name}: corpus-probe printed no JSON:\n${run.stdout.slice(0, 2000)}`) }
  return report
}

// The values a reviewer judged, per corpus. Anything the probe reports that is
// not in here is not asserted; anything in here the probe does not report fails.
function expectations(dir) {
  return JSON.parse(readFileSync(path.join(dir, 'expected.json'), 'utf8'))
}

const corpora = [
  ...readdirSync(corporaDir, { withFileTypes: true }).filter(entry => entry.isDirectory()).map(entry => [entry.name, path.join(corporaDir, entry.name)]),
  ['foreign', path.join(repoRoot, 'tests', 'fixtures', 'foreign')],
]

// ADR-064 T6's three corpora are selected by the directory discovery above, and a
// test the lock can hash says so: the per-corpus tests below are named by a
// template, which no test lock can extract.
test('the matrix discovers the three ADR-064 corpora', () => {
  const names = corpora.map(([name]) => name)
  for (const name of ['rust-crate', 'php-multi-root', 'js-vitest-spa']) assert.ok(names.includes(name), `${name} is discovered: ${names}`)
})

// ADR-087 T5's corpus, said the same way: its per-corpus test is named by the template too.
test('the matrix discovers the yaml-frontmatter corpus', () => {
  assert.ok(corpora.some(([name]) => name === 'yaml-frontmatter'), `yaml-frontmatter is discovered: ${corpora.map(([name]) => name)}`)
})

// The UTF-16LE task in `undecided-records` is bytes, and a checkout that converted it
// as text would hand the readers something else (CLAUDE.md §7: asserted, never read).
test('the UTF-16 fixture task is not text to git', () => {
  const attr = spawnSync('git', ['-C', repoRoot, 'check-attr', 'text', '--',
    'tests/fixtures/corpora/undecided-records/docs/adr/ADR-002-a-task-saved-as-utf-16/tasks/T1-read-the-task.md'], { encoding: 'utf8', timeout: 60_000 })
  assert.match(attr.stdout, /text: unset$/m, attr.stdout)
})

for (const [name, dir] of corpora) {
  const answersAsReviewed = () => {
    const expected = expectations(dir)
    const report = probe(name, dir)
    // Nothing a reader could not do is allowed to pass as silence.
    assert.deepEqual(report.couldNotRun, expected.couldNotRun ?? [], `${name}: readers that could not run:\n${JSON.stringify(report.couldNotRun, null, 2)}`)
    assert.equal(report.look, expected.look, `${name}: look`)
    assert.deepEqual(report.corpora, expected.corpora, `${name}: corpus directories`)
    assert.deepEqual(report.records.map(r => [r.file, r.kind, r.frozen]), expected.records, `${name}: records read, with kind and frozen:\n${JSON.stringify(report.records, null, 2)}`)
    // BACKLOG §448: what a record says enforces it, where an expectation names it. Prose around the list is not a check.
    if (expected.enforcedBy !== undefined) {
      assert.deepEqual(Object.fromEntries(report.records.filter(r => r.enforcedBy).map(r => [r.file, r.enforcedBy])), expected.enforcedBy,
        `${name}: enforced-by:\n${JSON.stringify(report.records, null, 2)}`)
    }
    // The load the run shared the machine with (the corpus-probe load lead, 2026-10-14). Its values are the
    // machine's, so what is held is the shape: each sample a load average or null (not read), never absent.
    const sample = value => value === null || (Number.isFinite(value) && value >= 0)
    assert.ok(report.load && sample(report.load.start) && sample(report.load.end) && (report.load.cores === null || report.load.cores > 0),
      `${name}: load:\n${JSON.stringify(report.load)}`)
    // `readinessUnproven` is asserted: a valid exit-3 answer was read as unproven
    // for a whole review round because nothing here looked (Codex, bdeba73).
    const fixedWorkNext = ['records', 'accepted', 'tasks', 'ready', 'unbacked', 'retirable', 'readinessUnproven', 'next']
    assert.deepEqual({ records: report.workNext.records, accepted: report.workNext.accepted, tasks: report.workNext.tasks,
      ready: report.workNext.ready, unbacked: report.workNext.unbacked, retirable: report.workNext.retirable,
      readinessUnproven: report.workNext.readinessUnproven, next: report.workNext.next?.id ?? null },
    Object.fromEntries(Object.entries(expected.workNext).filter(([key]) => fixedWorkNext.includes(key))),
    `${name}: work-next:\n${JSON.stringify(report.workNext, null, 2)}`)
    // Any other work-next key is compared only where an expectation names it —
    // `unmarkedArchives` (§281 item 3), `readyButClaimedDone` (§280 item 4) — so a
    // corpus that names none answers exactly as before (ADR-064 T6).
    for (const [key, value] of Object.entries(expected.workNext).filter(([key]) => !fixedWorkNext.includes(key))) {
      assert.deepEqual(report.workNext[key], value, `${name}: work-next ${key}:\n${JSON.stringify(report.workNext, null, 2)}`)
    }
    assert.deepEqual({ read: report.adrState.read, governing: report.adrState.governing }, expected.adrState, `${name}: adr-state`)
    // A record whose status no reader could use is named, and only where an expectation
    // names it, so every other corpus answers as before (a Windows chaos round of
    // 626934a: a fullwidth colon made `records` 0 and was named nowhere).
    if (expected.undecided !== undefined) {
      assert.deepEqual(report.undecided.map(entry => entry.file), expected.undecided, `${name}: undecided records:\n${JSON.stringify(report.undecided, null, 2)}`)
    }
    // corpus-report's count of task files it could not read, which said 0 beside
    // adr-next naming one (a Windows chaos round of 916b515, G2 b).
    if (expected.corpusReportUnreadable !== undefined) {
      assert.equal(report.corpusReport.reduce((sum, entry) => sum + (entry.totals?.unreadable ?? 0), 0), expected.corpusReportUnreadable,
        `${name}: corpus-report unreadable tasks:\n${JSON.stringify(report.corpusReport, null, 2)}`)
    }
    assert.deepEqual(report.adrNext.map(entry => ({ tasksDir: entry.tasksDir, ready: entry.ready?.map(task => task.id) ?? null })), expected.adrNext.map(({ unreadable, duplicates, foreign, ...entry }) => entry), `${name}: adr-next:\n${JSON.stringify(report.adrNext, null, 2)}`)
    // The task files adr-next could not read, where an expectation names them (a Windows
    // chaos round of 626934a, F-2: a directory holding one read "fully evidenced").
    for (const { tasksDir, unreadable } of expected.adrNext.filter(entry => entry.unreadable !== undefined)) {
      assert.deepEqual(report.adrNext.find(entry => entry.tasksDir === tasksDir)?.unreadable, unreadable, `${name}: adr-next could not read, in ${tasksDir}`)
    }
    // BACKLOG §449: an id two files declare, with every such file, and the tasks a copied directory holds for another
    // record, where an expectation names them. Each was read and stopped, and was named nowhere.
    for (const key of ['duplicates', 'foreign']) {
      for (const entry of expected.adrNext.filter(e => e[key] !== undefined)) {
        assert.deepEqual(report.adrNext.find(e => e.tasksDir === entry.tasksDir)?.[key], entry[key], `${name}: adr-next ${key}, in ${entry.tasksDir}`)
      }
    }
    // The gate's own verdict per record — where ADR-038's `not-recognised` shows
    // beside readers that counted the same file. Declared in every expectation
    // and, until a review noticed, asserted by none (Codex, c1f546a).
    assert.deepEqual(report.adrLint.map(entry => ({ file: entry.file, verdict: entry.verdict })),
      expected.adrLint.map(({ reasonMatches, adviceMatches, ...entry }) => entry), `${name}: adr-lint:\n${JSON.stringify(report.adrLint, null, 2)}`)
    // A verdict can be right for the wrong reason. Where an expectation names the
    // reason, the report's must match it: a stale Tests row's FAIL names the row's
    // `file:line` (§280 item 2), and a different FAIL on the same record is not it.
    for (const { file, reasonMatches } of expected.adrLint.filter(entry => entry.reasonMatches !== undefined)) {
      const reason = report.adrLint.find(entry => entry.file === file)?.reason
      assert.ok(typeof reason === 'string' && new RegExp(reasonMatches).test(reason), `${name}: ${file} reason must match /${reasonMatches}/, got ${JSON.stringify(reason)}`)
    }
    // A PASS the gate advised on read as a bare PASS until the probe carried the advice (BACKLOG
    // §319's addendum). Where an expectation names advice, one of the entry's lines matches it.
    for (const { file, adviceMatches } of expected.adrLint.filter(entry => entry.adviceMatches !== undefined)) {
      const advice = report.adrLint.find(entry => entry.file === file)?.advice
      assert.ok(Array.isArray(advice) && advice.some(line => new RegExp(adviceMatches).test(line)),
        `${name}: ${file} advice must include /${adviceMatches}/, got ${JSON.stringify(advice)}`)
    }
    // A frozen record is still linted, and its entry says it is frozen, so a reader
    // can set an archive's verdicts aside. Reported from a Laravel corpus whose
    // archive read FAIL beside the live records (BACKLOG §279 item 4).
    const frozenFiles = new Set(report.records.filter(r => r.frozen).map(r => r.file))
    assert.deepEqual(report.adrLint.filter(entry => entry.frozen === true).map(entry => entry.file).sort(),
      report.adrLint.map(entry => entry.file).filter(file => frozenFiles.has(file)).sort(),
      `${name}: every frozen record's lint entry, and only those, carries frozen: true`)
    // Every file field joins with records[] exactly. adr-state prints native
    // separators; on Windows its governingNothing entries alone came back in
    // backslashes (BACKLOG §279 item 5). This bites on the Windows CI job.
    const recordFiles = new Set(report.records.map(r => r.file))
    for (const entry of report.adrState?.governingNothing ?? []) {
      assert.ok(recordFiles.has(entry.file), `${name}: governingNothing names ${entry.file}, which no record has`)
    }
    // A FAIL says why, so a runner can report the cause and not only the verdict
    // (BACKLOG §279 item 9). So does an UNPROVEN: a move to it said no reason (a stand-in review of
    // f8d1eaf). So does a not-recognised file since 3.8.10: what IT lacks (BACKLOG §354 item 1); no
    // corpus here held one until yaml-frontmatter's headingless `active` record (ADR-087 T5).
    for (const entry of report.adrLint.filter(e => e.verdict === 'FAIL' || e.verdict === 'UNPROVEN' || e.verdict === 'not-recognised')) {
      assert.ok(typeof entry.reason === 'string' && entry.reason.length > 0, `${name}: ${entry.file} ${entry.verdict}s with no reason`)
    }
    assert.ok(report.adrLint.filter(e => e.verdict !== 'FAIL' && e.verdict !== 'UNPROVEN' && e.verdict !== 'not-recognised').every(e => !('reason' in e)), `${name}: only a FAIL, an UNPROVEN or a not-recognised file carries a reason`)
    // Advice rides only under a verdict the gate reached: it prints advice below its [PASS] or
    // [FAIL] line and nowhere else, so a list on a record it never checked — madr's
    // not-recognised records here — would be an observation nobody made (ADR-005; the review of
    // BACKLOG §319's addendum fix).
    for (const entry of report.adrLint) {
      assert.equal('advice' in entry, entry.verdict === 'PASS' || entry.verdict === 'FAIL',
        `${name}: ${entry.file} is ${entry.verdict} and ${'advice' in entry ? 'carries' : 'lacks'} an advice list`)
    }
    assert.deepEqual(report.sweep.map(entry => ({ root: entry.root, claims: entry.claims, held: entry.held, false: entry.false, superseded: entry.superseded, unrunnable: entry.unrunnable })), expected.sweep, `${name}: sweep buckets:\n${JSON.stringify(report.sweep, null, 2)}`)
    assert.deepEqual(report.disagreements.map(d => ({ task: d.task, adrNext: d.adrNext, workNext: d.workNext })), expected.disagreements, `${name}: readers disagree:\n${JSON.stringify(report.disagreements, null, 2)}`)
    for (const line of expected.sessionStart.mustMatch ?? []) {
      assert.ok(report.sessionStart.lines.some(text => new RegExp(line).test(text)), `${name}: SessionStart must say /${line}/:\n${report.sessionStart.lines.join('\n')}`)
    }
    for (const line of expected.sessionStart.mustNotMatch ?? []) {
      assert.ok(!report.sessionStart.lines.some(text => new RegExp(line).test(text)), `${name}: SessionStart must not say /${line}/:\n${report.sessionStart.lines.join('\n')}`)
    }
    // Rules every corpus obeys, whatever its shape.
    const everything = JSON.stringify(report)
    for (const forbidden of expected.neverNamed ?? []) {
      assert.ok(!everything.includes(forbidden), `${name}: "${forbidden}" must not appear anywhere in the report`)
    }
    assert.ok(!/ADR-00\?/.test(everything), `${name}: no reader prints ADR-00? as a record id`)
    assert.ok(!everything.includes(scratch), `${name}: the report names no absolute path (§6)`)
  }
  // ADR-089 locks the go-module callback. The other literal names let the
  // mutation runner target the corpus that exposed the fault (ADR-072).
  if (name === 'go-module') test('corpus go-module: every reader answers as reviewed, through a symlink', () => { answersAsReviewed() })
  else if (name === 'ansible-nested-fixtures') test('corpus ansible-nested-fixtures: every reader answers as reviewed, through a symlink', answersAsReviewed)
  else if (name === 'dated-archive') test('corpus dated-archive: every reader answers as reviewed, through a symlink', answersAsReviewed)
  else test(`corpus ${name}: every reader answers as reviewed, through a symlink`, answersAsReviewed)
}
