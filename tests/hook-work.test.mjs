import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { cpSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { remove } from './helpers/remove.mjs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { sourceCore } from './helpers/source-core.mjs'
sourceCore()

import { archiveHistory } from '../plugin/scripts/run-shell-hook.mjs'
const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const pluginRoot = path.join(repoRoot, 'plugin')

function scratch(t) {
  const root = mkdtempSync(path.join(os.tmpdir(), 'qh-hook-work-'))
  t.after(() => rmSync(root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 }))
  return root
}

function run(argv, cwd, env, input) {
  const result = spawnSync(argv[0], argv.slice(1), {
    cwd, env: { ...process.env, ...env }, input, encoding: 'utf8', timeout: 60_000,
  })
  assert.ifError(result.error)
  assert.equal(result.status, 0, result.stderr)
  return result
}

test('edits do not launch project-wide compilers that remain available explicitly', t => {
  const root = scratch(t)
  const bin = path.join(root, 'bin')
  mkdirSync(bin)
  for (const tool of ['npx', 'cargo', 'go']) {
    writeFileSync(path.join(bin, tool), '#!/usr/bin/env bash\nprintf "PROJECT_COMPILER_RAN\\n"\n', { mode: 0o755 })
  }
  const env = { PATH: [bin, process.env.PATH].join(path.delimiter), TMPDIR: root, TEMP: root, TMP: root }
  // Prove the stand-ins are reachable; an unavailable compiler cannot prove it was skipped.
  for (const tool of ['npx', 'cargo', 'go']) {
    assert.match(run(['bash', '-c', '"$1" --version', 'compiler-probe', tool], root, env).stdout,
      /PROJECT_COMPILER_RAN/)
  }
  for (const [extension, manifest] of [['ts', 'tsconfig.json'], ['tsx', 'tsconfig.json'],
    ['rs', 'Cargo.toml'], ['go', 'go.mod']]) {
    const project = path.join(root, extension)
    mkdirSync(project)
    writeFileSync(path.join(project, manifest), '{}\n')
    const file = path.join(project, 'changed.' + extension)
    writeFileSync(file, 'edited source\n')
    const got = run([process.execPath, path.join(pluginRoot, 'scripts', 'run-shell-hook.mjs'),
      'post-edit-check.sh'], project, env, JSON.stringify({
      hook_event_name: 'PostToolUse', tool_name: 'Edit', tool_input: { file_path: file },
    }))
    assert.equal(got.stdout + got.stderr, '', extension + ' edit must leave project checks to explicit verification')
  }
})

test('artifact passes check equivalent ADR inputs once and check fresh changes on the next pass', t => {
  const root = scratch(t)
  const project = path.join(root, 'project with spaces')
  const fixture = path.join(repoRoot, 'tests', 'fixtures', 'ok')
  cpSync(fixture, project, { recursive: true })
  const taskDir = path.join(project, 'tasks')
  const first = path.join(taskDir, 'T1-fixture.md')
  const second = path.join(taskDir, 'T2-fixture.md')
  writeFileSync(second, readFileSync(first, 'utf8').replaceAll('T1-fixture', 'T2-fixture'))
  const index = path.join(taskDir, 'README.md')
  writeFileSync(index, readFileSync(index, 'utf8') +
    '| 2 | [T2-fixture](T2-fixture.md) | S | none | pending |\n')
  const temp = path.join(root, 'tmp')
  const spy = path.join(root, 'spy')
  mkdirSync(temp)
  mkdirSync(spy)
  const log = path.join(root, 'gate-runs.jsonl')
  writeFileSync(path.join(spy, 'sitecustomize.py'), [
    'import json, os, sys',
    'with open(os.environ["QH_TEST_GATE_LOG"], "a", encoding="utf-8") as log:',
    '    log.write(json.dumps(sys.argv) + "\\n")',
    '',
  ].join('\n'))
  const env = {
    CLAUDE_PLUGIN_ROOT: pluginRoot, TMPDIR: temp, TEMP: temp, TMP: temp,
    PYTHONPATH: [spy, process.env.PYTHONPATH].filter(Boolean).join(path.delimiter),
    PYTHONDONTWRITEBYTECODE: '1', QH_TEST_GATE_LOG: log,
  }
  const check = paths => {
    writeFileSync(log, '')
    const code = 'const {runArtifactGates}=await import(' +
      JSON.stringify(pathToFileURL(path.join(repoRoot, 'tests', 'helpers', 'node-hooks', 'artifact-pass.mjs')).href) +
      '); process.stdout.write(JSON.stringify(runArtifactGates(' +
      JSON.stringify(paths) + ',' + JSON.stringify(project) + ')));'
    const got = run([process.execPath, '--input-type=module', '-e', code], project, env)
    const calls = readFileSync(log, 'utf8').trim().split('\n').filter(Boolean)
      .map(line => JSON.parse(line)).filter(args => /[\\/]adr-lint$/.test(args[0]))
    assert.equal(readdirSync(temp).filter(name => name.startsWith('quality-harness-gates-')).length, 0,
      'the pass must release its temporary deduplication state')
    return { finding: JSON.parse(got.stdout), calls }
  }

  const healthy = check([first, second])
  assert.equal(healthy.finding, null, healthy.finding)
  assert.equal(healthy.calls.length, 1, 'two tasks with identical resolved ADR inputs need one lint')

  // A new boundary must recheck, and a finding must survive deduplication.
  writeFileSync(second, readFileSync(second, 'utf8').replace('## Acceptance', '## Missing acceptance'))
  const broken = check([first, second])
  assert.match(broken.finding, /Acceptance/)
  assert.equal(broken.calls.length, 1)
  writeFileSync(second, readFileSync(second, 'utf8').replace('## Missing acceptance', '## Acceptance'))
  assert.equal(check([first, second]).finding, null)

  // Equal basenames in different directories are different gate inputs. The other project sits inside this one: a temp
  // path outside the session's directory is a scratch corpus and is not gated at all (BACKLOG §409).
  const other = path.join(project, 'other project')
  cpSync(fixture, other, { recursive: true })
  const distinct = check([first, path.join(other, 'tasks', 'T1-fixture.md')])
  assert.equal(distinct.finding, null, distinct.finding)
  assert.equal(distinct.calls.length, 2, 'different owning ADRs must never share a result')
})

test('already-shown edit context skips discovery without hiding a later first match', t => {
  const root = scratch(t)
  const directory = path.join(root, 'project')
  run(['git', 'init', '-q', directory], root)
  // Use Git's root spelling; a Windows temp alias is not part of this workload test.
  const project = path.resolve(run(['git', 'rev-parse', '--show-toplevel'], directory).stdout.trim())
  const docs = path.join(project, 'docs', 'adr')
  const temp = path.join(root, 'tmp')
  mkdirSync(docs, { recursive: true })
  mkdirSync(temp)
  const first = path.join(project, 'first.js')
  const later = path.join(project, 'later.js')
  writeFileSync(first, 'export const a = 1\n')
  writeFileSync(later, 'export const b = 1\n')
  const record = path.join(docs, 'ADR-001-context.md')
  const recordFor = file => '# ADR-001: Retain the contract\n\n**Status:** Accepted\n**Governs:** ' + file + '\n'
  writeFileSync(record, recordFor('first.js'))
  const trace = path.join(root, 'git.trace')
  const context = (file, session = 'same-session') => {
    writeFileSync(trace, '')
    const got = run([process.execPath, path.join(pluginRoot, 'scripts', 'lifecycle.mjs')],
      project, { CLAUDE_PLUGIN_ROOT: pluginRoot, TMPDIR: temp, TEMP: temp, TMP: temp, GIT_TRACE: trace },
      JSON.stringify({ hook_event_name: 'PreToolUse', tool_name: 'Edit', cwd: project,
        session_id: session, tool_input: { file_path: file } }))
    return { text: got.stdout, git: readFileSync(trace, 'utf8'), stderr: got.stderr }
  }
  const initial = context(first)
  assert.match(initial.text, /Retain the contract/, JSON.stringify({ project, ...initial }))

  assert.match(initial.git, /built-in: git/, 'the control must actually discover the repository')
  const repeated = context(first)
  assert.equal(repeated.text, '')
  assert.equal(repeated.git, '', 'already-emitted context must not rebuild the corpus')
  assert.match(context(first, 'new-session').text, /Retain the contract/, 'a new session gets its context')

  assert.equal(context(later).text, '', 'unmatched files have no context yet')
  writeFileSync(record, recordFor('later.js'))
  assert.match(context(later).text, /Retain the contract/, 'a no-match must not consume the first mention')
})

test('corpus scans read shared inputs once and see fresh changes on the next scan', t => {
  const root = scratch(t)
  const project = path.join(root, 'project')
  const docs = path.join(project, 'docs', 'adr')
  const tasks = path.join(docs, 'tasks')
  mkdirSync(tasks, { recursive: true })
  const record = (id, status = 'Accepted') =>
    '# ' + id + ': Probe\n\n**Status:** ' + status + '\n\n## Decision\nKeep the contract.\n'
  const task = (id, affected) => '# Task ' + id + ': Probe\n\n## Affected Files\n' +
    '| File | Change |\n| --- | --- |\n| ' + affected + ' | modify |\n'
  writeFileSync(path.join(docs, 'ADR-001.md'), record('ADR-001'))
  writeFileSync(path.join(docs, 'ADR-002.md'), record('ADR-002'))
  writeFileSync(path.join(docs, 'ADR-003.md'), record('ADR-003', 'Unknown'))
  writeFileSync(path.join(docs, '2026-01-01-dated.md'), record('Dated decision'))
  const first = path.join(tasks, 'T1-first.md')
  const second = path.join(tasks, 'T2-second.md')
  writeFileSync(first, task('ADR-001-T1', 'src/first.js'))
  writeFileSync(second, task('ADR-002-T2', 'src/second.js'))
  const listed = [
    'docs/adr/ADR-001.md', 'docs/adr/ADR-002.md', 'docs/adr/ADR-003.md',
    'docs/adr/2026-01-01-dated.md', 'docs/adr/tasks/T1-first.md', 'docs/adr/tasks/T2-second.md',
  ]
  const listedAfter = [
    'docs/adr/ADR-001.md', 'docs/adr/ADR-002.md', 'docs/adr/ADR-003.md',
    'docs/adr/2026-01-01-dated.md', 'docs/adr/tasks/T1-first.md', 'docs/adr/tasks/T3-added.md',
  ]
  const probe = async (moduleUrl, project, first, second, replacement, added, listed, listedAfter) => {
    const fs = await import('node:fs')
    const path = await import('node:path')
    const { syncBuiltinESMExports } = await import('node:module')
    const counts = { files: {}, directories: {} }
    // `openSync` too: a record is read through a bounded descriptor read since a review of ADR-092's
    // execution (finding 12), and a read the probe cannot see is a read it cannot count.
    for (const [method, bucket] of [['readFileSync', 'files'], ['openSync', 'files'], ['readdirSync', 'directories']]) {
      const original = fs.default[method]
      fs.default[method] = function(file, ...args) {
        const relative = path.relative(project, String(file))
        if (!relative.startsWith('..') && !path.isAbsolute(relative)) {
          counts[bucket][relative] = (counts[bucket][relative] ?? 0) + 1
        }
        return original.call(this, file, ...args)
      }
    }
    syncBuiltinESMExports()
    const { adrCorpus } = await import(moduleUrl)
    const scan = tracked => {
      counts.files = {}
      counts.directories = {}
      const corpus = adrCorpus(project, { tracked })
      return {
        counts: structuredClone(counts),
        records: corpus.map(entry => ({
          file: path.basename(entry.file), governs: entry.governs,
          tasks: entry.taskFiles.map(file => path.basename(file)),
        })),
        unreadable: corpus.unreadable.map(entry => path.basename(entry.file)),
      }
    }
    const before = scan(listed)
    fs.writeFileSync(first, replacement)
    fs.rmSync(second)
    fs.writeFileSync(path.join(path.dirname(second), 'T3-added.md'), added)
    const after = scan(listedAfter)
    process.stdout.write(JSON.stringify({ before, after }))
  }
  const code = '(' + probe.toString() + ')(...' + JSON.stringify([
    pathToFileURL(path.join(pluginRoot, 'scripts', 'decision-corpus.mjs')).href,
    project, first, second,
    task('ADR-001-T1', 'src/changed.js'), task('ADR-002-T3', 'src/added.js'),
    listed, listedAfter,
  ]) + ')'
  const { before, after } = JSON.parse(run([process.execPath, '--input-type=module', '-e', code], project).stdout)
  const entry = (scan, name) => scan.records.find(record => record.file === name)
  assert.deepEqual(entry(before, 'ADR-001.md').governs, ['src/first.js'])
  assert.deepEqual(entry(before, 'ADR-002.md').governs, ['src/second.js'])
  assert.deepEqual(entry(before, '2026-01-01-dated.md').tasks, [], 'shared tasks need explicit ownership')
  assert.deepEqual(before.unreadable, ['ADR-003.md'], 'unclassified records remain visible')
  assert.deepEqual(entry(after, 'ADR-001.md').governs, ['src/changed.js'], 'a new scan sees edited task contents')
  assert.deepEqual(entry(after, 'ADR-002.md').governs, ['src/added.js'], 'a new scan sees additions and deletions')
  assert.deepEqual(entry(after, 'ADR-002.md').tasks, ['T3-added.md'])
  for (const scan of [before, after]) {
    assert.ok(Object.keys(scan.counts.files).length >= 6, 'the probe must observe actual file reads')
    assert.ok(Object.keys(scan.counts.directories).length >= 1, 'the probe must observe actual directory reads')
    assert.equal(Math.max(...Object.values(scan.counts.files)), 1, 'each file is read at most once per scan')
    assert.equal(Math.max(...Object.values(scan.counts.directories)), 1, 'each directory is listed at most once per scan')
  }
})

test('artifact batches use one runner and keep findings on both sides of a timed-out file', t => {
  const root = realpathSync(scratch(t))
  const scripts = path.join(root, 'plugin', 'scripts')
  mkdirSync(scripts, { recursive: true })
  cpSync(path.join(pluginRoot, 'scripts', 'run-shell-hook.mjs'), path.join(scripts, 'run-shell-hook.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'performance-trace.mjs'), path.join(scripts, 'performance-trace.mjs'))
  // ADR-060 T6: the runner records what the per-edit gate answered, so a staged
  // copy needs the event log and the git-directory walk it uses.
  cpSync(path.join(pluginRoot, 'scripts', 'event-log.mjs'), path.join(scripts, 'event-log.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'git-directory.mjs'), path.join(scripts, 'git-directory.mjs'))
  // The runner's entry guard (BACKLOG §264).
  cpSync(path.join(pluginRoot, 'scripts', 'main-module.mjs'), path.join(scripts, 'main-module.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'uninteresting.mjs'), path.join(scripts, 'uninteresting.mjs'))
  writeFileSync(path.join(scripts, 'facts-gate-dispatch.sh'), [
    '#!/bin/bash',
    'if [ "${QH_TEST_BULK-}" = 1 ]; then printf "%600000s\\n" "" >&2; fi',
    'if [ "${QH_TEST_FLOOD-}" = 1 ]; then case "$1" in *first.ts) printf "%4000000s\\n" "" >&2; sleep 20 ;; esac; fi',
    'case "$1" in',
    '  *slow.ts) [ -n "${QH_TEST_BULK-}${QH_TEST_FLOOD-}" ] || sleep 20 ;;',
    '  *) printf "CHECKED %s\\n" "$1" >&2 ;;',
    'esac',
    '',
  ].join('\n'))
  const files = ['first.ts', 'slow.ts', 'last.ts'].map(name => path.join(root, name))
  const probe = async (moduleUrl, files, root) => {
    const cp = await import('node:child_process')
    const { syncBuiltinESMExports } = await import('node:module')
    const original = cp.default.spawnSync
    let runners = 0
    cp.default.spawnSync = function(command, args, options) {
      if (command === process.execPath && args[0]?.endsWith('run-shell-hook.mjs')) runners++
      return original.call(this, command, args, options)
    }
    syncBuiltinESMExports()
    const { runArtifactGates } = await import(moduleUrl)
    const finding = runArtifactGates(files, root, 20_000)
    process.stdout.write(JSON.stringify(process.env.QH_TEST_BULK === '1' || process.env.QH_TEST_FLOOD === '1'
      ? { length: finding?.length, last: /CHECKED .*last\.ts/.test(finding),
        unchecked: /may be unchecked/.test(finding), limited: /output limit/.test(finding), runners,
        stopped: /batch stopped after unconfirmed process cleanup/.test(finding),
        remaining: finding?.split('UNRUN artifacts:\n')[1] ?? '' }
      : { finding, runners }))
  }
  const code = '(' + probe.toString() + ')(...' + JSON.stringify([
    pathToFileURL(path.join(repoRoot, 'tests', 'helpers', 'node-hooks', 'artifact-pass.mjs')).href, files, root,
  ]) + ')'
  const performanceTrace = path.join(root, 'performance.jsonl')
  const result = JSON.parse(run([process.execPath, '--input-type=module', '-e', code], root, {
    CLAUDE_PLUGIN_ROOT: path.dirname(scripts), QUALITY_HARNESS_SHELL_TIMEOUT_MS: '2000',
    QUALITY_HARNESS_TRACE_FILE: performanceTrace, QUALITY_HARNESS_TRACE_UNTIL: String(Date.now() + 60_000),
  }).stdout)
  assert.equal(typeof result.finding, 'string', JSON.stringify(result))
  assert.match(result.finding, /CHECKED .*first\.ts/)
  assert.match(result.finding, /timed out after 2000ms/)
  assert.match(result.finding, /slow\.ts/)
  // CI 34199724037 observed unconfirmed Git Bash cleanup on Windows, a known
  // taskkill limitation (timeout-tree.test.mjs). In that case continuing would
  // be wrong. The simulated close-event test below proves continuation on every
  // host; this real-shell test asserts whichever cleanup outcome was observed.
  if (process.platform === 'win32' && /cleanup could not be confirmed/.test(result.finding)) {
    assert.doesNotMatch(result.finding, /CHECKED .*last\.ts/)
    assert.match(result.finding, /batch stopped after unconfirmed process cleanup/)
    // UNRUN means NOT ATTEMPTED. `slow.ts` is files[1] and it is the one that was
    // attempted and timed out, so production is right to report only what comes
    // after it — `batch.paths.slice(index + 1)`, i.e. `[last.ts]`. The test asked
    // for `slice(1)` and so demanded that the timed-out file be called unrun,
    // which contradicts the word the rename in this branch chose. Reported
    // 2026-09-18 by a Windows session; only win32 reaches this arm.
    const remaining = result.finding.split('UNRUN artifacts:\n')[1]
    assert.equal(remaining?.trim().replaceAll('\\', '/'), files.slice(2).join('\n').replaceAll('\\', '/'))
  } else {
    assert.match(result.finding, /CHECKED .*last\.ts/, 'confirmed cleanup must preserve later findings')
    assert.ok(result.finding.indexOf('budget, not a finding') < result.finding.lastIndexOf('CHECKED'),
      'timeout guidance must precede the later real finding it does not describe')
  }
  assert.match(result.finding, /budget, not a finding/)
  assert.equal(result.runners, 1, 'one boundary needs one Node runner')
  const operations = readFileSync(performanceTrace, 'utf8').trim().split('\n').map(JSON.parse)
  const timedOut = operations.find(row => row.phase === 'end' && row.timedOut)
  assert.ok(timedOut, 'a real shell timeout is observed despite advisory exit zero')
  assert.ok(['timeout', 'cleanup-unconfirmed'].includes(timedOut.outcome))
  assert.doesNotMatch(readFileSync(performanceTrace, 'utf8'), /first\.ts|slow\.ts|last\.ts/, 'artifact paths stay out of the trace')
  const bulk = JSON.parse(run([process.execPath, '--input-type=module', '-e', code], root, {
    CLAUDE_PLUGIN_ROOT: path.dirname(scripts), QH_TEST_BULK: '1',
  }).stdout)
  assert.equal(bulk.last, true, 'large combined output retains the last finding')
  assert.equal(bulk.unchecked, false, 'combined output must not kill a completed batch')
  assert.ok(bulk.length > 1024 * 1024, 'exercise more than the old single-file output limit')
  assert.equal(bulk.runners, 1)
  const flood = JSON.parse(run([process.execPath, '--input-type=module', '-e', code], root, {
    CLAUDE_PLUGIN_ROOT: path.dirname(scripts), QH_TEST_FLOOD: '1',
  }).stdout)
  if (process.platform === 'win32' && flood.stopped) {
    assert.equal(flood.last, false, 'unconfirmed cleanup must stop before the last artifact')
    assert.equal(flood.remaining.trim().replaceAll('\\', '/'), files.join('\n').replaceAll('\\', '/'))
  } else {
    assert.equal(flood.last, true, 'a noisy file with confirmed cleanup must preserve later findings')
    assert.equal(flood.stopped, false)
  }
  assert.equal(flood.limited, true, 'an output limit leaves the noisy artifact explicitly unchecked')
  assert.equal(flood.unchecked, false, 'only the noisy shell is stopped, not the batch runner')
})

test('historical archive discovery uses one scoped Git query and preserves nearest literal paths', t => {
  const root = realpathSync(scratch(t))
  const project = path.join(root, 'project')
  run(['git', 'init', '-q', project], root)
  const scripts = path.join(root, 'plugin', 'scripts')
  const bin = path.join(root, 'plugin', 'bin')
  mkdirSync(scripts, { recursive: true })
  mkdirSync(bin)
  cpSync(path.join(pluginRoot, 'scripts', 'facts-gate-dispatch.sh'), path.join(scripts, 'facts-gate-dispatch.sh'))
  writeFileSync(path.join(bin, 'adr-retire-check'), '#!/bin/bash\nprintf "CATALOG %s\\n" "$1"\nexit 1\n', { mode: 0o755 })
  const archive = path.join(project, 'docs', 'archive [x]')
  const nested = path.join(archive, 'nested space')
  for (const dir of [archive, nested]) {
    mkdirSync(dir, { recursive: true })
    writeFileSync(path.join(dir, 'README.md'), '**Lifecycle:** Frozen historical ADR records\n')
  }
  const sourceDir = path.join(project, 'src', 'deep', 'nested')
  mkdirSync(sourceDir, { recursive: true })
  const source = path.join(sourceDir, 'changed.ts')
  writeFileSync(source, 'source\n')
  writeFileSync(path.join(sourceDir, 'README.md'), '> **Lifecycle:** Frozen historical ADR records\n')
  run(['git', 'add', '.'], project)
  run(['git', '-c', 'user.name=Harness Test', '-c', 'user.email=harness@example.invalid',
    'commit', '-qm', 'archive fixture'], project)
  remove(archive)
  const trace = path.join(root, 'git.trace')
  const check = (file, boundary) => {
    writeFileSync(trace, '')
    const result = run(['bash', path.join(scripts, 'facts-gate-dispatch.sh').replaceAll('\\', '/'),
      file.replaceAll('\\', '/'), ...(boundary ? [boundary] : [])], project, { GIT_TRACE: trace })
    return { output: result.stderr + result.stdout, trace: readFileSync(trace, 'utf8') }
  }
  const gitOf = probe => probe.trace.split('\n').filter(line => line.includes('built-in: git'))
  assert.match(check(path.join(nested, 'record.md')).output, /CATALOG .*archive \[x\]\/nested space\/README\.md/)
  assert.match(check(nested).output, /CATALOG .*archive \[x\]\/nested space\/README\.md/,
    'a deleted directory is governed by its own historical catalog')
  assert.match(check(path.join(archive, 'record.md')).output, /CATALOG .*archive \[x\]\/README\.md/)
  // Per edit (PostToolUse): repository discovery plus one scoped history query, and nothing more.
  const ordinary = check(source, 'PostToolUse')
  assert.equal(ordinary.output, '', 'unrelated source must not acquire archive findings')
  const commands = gitOf(ordinary)
  assert.ok(commands.length > 0, 'the probe must observe actual Git work')
  assert.equal(commands.length, 2, `repository discovery plus one scoped history query:\n${commands.join('\n')}`)
  // At a commit or turn-end boundary ADR-120 T15's lock-drift scan adds its own discovery and one grep of the task files,
  // once per file and never per edit.
  const atBoundary = gitOf(check(source))
  assert.equal(atBoundary.length, 4, `the per-edit work plus the lock-drift discovery and grep:\n${atBoundary.join('\n')}`)
  assert.match(atBoundary.at(-1), /git grep --untracked -l -z -F .*-- 'tasks\/\*\.md'/)

  cpSync(path.join(pluginRoot, 'scripts', 'run-shell-hook.mjs'), path.join(scripts, 'run-shell-hook.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'performance-trace.mjs'), path.join(scripts, 'performance-trace.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'event-log.mjs'), path.join(scripts, 'event-log.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'git-directory.mjs'), path.join(scripts, 'git-directory.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'main-module.mjs'), path.join(scripts, 'main-module.mjs'))
  cpSync(path.join(pluginRoot, 'scripts', 'uninteresting.mjs'), path.join(scripts, 'uninteresting.mjs'))
  const files = [path.join(nested, 'first.md'), path.join(nested, 'second.md'), source,
    path.join(sourceDir, 'another.ts')]
  writeFileSync(trace, '')
  const batch = run([process.execPath, path.join(scripts, 'run-shell-hook.mjs'),
    'facts-gate-dispatch.sh', '--batch'], project, { GIT_TRACE: trace }, JSON.stringify({
    paths: files, deadline: Date.now() + 30_000, windowMs: 30_000, timeoutMs: 10_000,
  }))
  assert.equal(((batch.stdout + batch.stderr).match(/CATALOG .*nested space\/README\.md/g) ?? []).length, 2,
    'both deleted records still reach their nearest archive checker:\n' + batch.stdout + batch.stderr)
  assert.doesNotMatch(batch.stdout + batch.stderr, /CATALOG .*src/)
  const batchCommands = readFileSync(trace, 'utf8').split('\n').filter(line => line.includes('built-in: git'))
  // One history snapshot for the whole batch replaces the per-file probes; ADR-120 T15's lock-drift scan adds, per file it
  // reads, one discovery and one grep of the task files, and nothing else.
  const history = batchCommands.filter(line => /built-in: git (ls-tree|cat-file|log|show|grep -l -z -G)/.test(line))
  const lockGreps = batchCommands.filter(line => /built-in: git grep --untracked -l -z -F/.test(line))
  assert.ok(history.length <= 2, 'one history snapshot must replace repeated per-file probes:\n' + batchCommands.join('\n'))
  assert.ok(lockGreps.length <= 2, 'at most one lock-drift grep per file the batch reads:\n' + batchCommands.join('\n'))
  assert.ok(batchCommands.length <= 2 + history.length + 2 * lockGreps.length,
    'nothing beyond discovery, the snapshot and the lock-drift scan:\n' + batchCommands.join('\n'))
})

// BACKLOG §378: a deleted file whose name cannot be a record is passed in silence only when history held it as a file.
// At the boundary that answer comes from the batch's one history query, not from a `cat-file` per path, and a path
// git never held still says UNPROVEN.
test('a batch says which deleted paths were files from its one history query, not one probe per path', t => {
  const root = realpathSync(scratch(t))
  const project = path.join(root, 'project')
  run(['git', 'init', '-q', project], root)
  const scripts = path.join(root, 'plugin', 'scripts')
  mkdirSync(scripts, { recursive: true })
  for (const name of ['facts-gate-dispatch.sh', 'run-shell-hook.mjs', 'performance-trace.mjs', 'event-log.mjs',
    'git-directory.mjs', 'main-module.mjs', 'uninteresting.mjs']) {
    cpSync(path.join(pluginRoot, 'scripts', name), path.join(scripts, name))
  }
  const docs = path.join(project, 'docs')
  mkdirSync(docs, { recursive: true })
  writeFileSync(path.join(docs, 'gone.mjs'), 'export {}\n')
  run(['git', 'add', '.'], project)
  run(['git', '-c', 'user.name=Harness Test', '-c', 'user.email=harness@example.invalid',
    'commit', '-qm', 'a tracked script'], project)
  rmSync(path.join(docs, 'gone.mjs'))
  const trace = path.join(root, 'git.trace')
  writeFileSync(trace, '')
  const batch = run([process.execPath, path.join(scripts, 'run-shell-hook.mjs'),
    'facts-gate-dispatch.sh', '--batch'], project, { GIT_TRACE: trace }, JSON.stringify({
    paths: [path.join(docs, 'gone.mjs'), path.join(docs, 'never.mjs')],
    deadline: Date.now() + 30_000, windowMs: 30_000, timeoutMs: 10_000,
  }))
  const said = batch.stdout + batch.stderr
  assert.doesNotMatch(said, /could not classify .*gone\.mjs/, 'a deleted tracked script is passed in silence:\n' + said)
  assert.match(said, /UNPROVEN: could not classify .*never\.mjs/, 'a path git never held keeps its could-not-look:\n' + said)
  const commands = readFileSync(trace, 'utf8').split('\n').filter(line => line.includes('built-in: git'))
  assert.ok(commands.some(line => line.includes('ls-tree')), 'the batch read history:\n' + commands.join('\n'))
  assert.ok(!commands.some(line => / cat-file -t /.test(line)), 'no per-path probe:\n' + commands.join('\n'))
})

// Codex review, 2026-10-12: the batch read QUALITY_HARNESS_HISTORY_BASES split on commas and whitespace, the
// dispatcher on whitespace only, so `<unreadable>,HEAD` passed a deleted script in silence in a batch and said
// UNPROVEN standalone. Both read the one list now; each case runs through both entry points.
test('the batch and the standalone dispatcher read the same history bases', t => {
  const root = realpathSync(scratch(t))
  const project = path.join(root, 'project')
  run(['git', 'init', '-q', project], root)
  const scripts = path.join(root, 'plugin', 'scripts')
  const bin = path.join(root, 'plugin', 'bin')
  mkdirSync(scripts, { recursive: true })
  mkdirSync(bin)
  for (const name of ['facts-gate-dispatch.sh', 'run-shell-hook.mjs', 'performance-trace.mjs', 'event-log.mjs',
    'git-directory.mjs', 'main-module.mjs', 'uninteresting.mjs']) {
    cpSync(path.join(pluginRoot, 'scripts', name), path.join(scripts, name))
  }
  writeFileSync(path.join(bin, 'adr-retire-check'), '#!/bin/bash\nprintf "CATALOG %s\\n" "$1"\nexit 1\n', { mode: 0o755 })
  const docs = path.join(project, 'docs')
  const archive = path.join(docs, 'archive')
  mkdirSync(archive, { recursive: true })
  writeFileSync(path.join(docs, 'gone.mjs'), 'export {}\n')
  writeFileSync(path.join(docs, 'other.mjs'), 'export {}\n')
  writeFileSync(path.join(archive, 'README.md'), '**Lifecycle:** Frozen historical ADR records\n')
  writeFileSync(path.join(archive, 'ADR-001-x.md'), '# ADR-001: x\n')
  run(['git', 'add', '.'], project)
  run(['git', '-c', 'user.name=Harness Test', '-c', 'user.email=harness@example.invalid',
    'commit', '-qm', 'two tracked scripts and an archive'], project)
  rmSync(path.join(docs, 'gone.mjs'))
  rmSync(path.join(docs, 'other.mjs'))
  remove(archive)
  const gone = path.join(docs, 'gone.mjs')
  const record = path.join(archive, 'ADR-001-x.md')
  const standalone = (bases, file = gone) => run(['bash', path.join(scripts, 'facts-gate-dispatch.sh').replaceAll('\\', '/'),
    file.replaceAll('\\', '/')], project, { QUALITY_HARNESS_HISTORY_BASES: bases })
  const batch = (bases, paths = [gone, path.join(docs, 'other.mjs')]) => run([process.execPath,
    path.join(scripts, 'run-shell-hook.mjs'), 'facts-gate-dispatch.sh', '--batch'], project,
    { QUALITY_HARNESS_HISTORY_BASES: bases }, JSON.stringify({
      paths, deadline: Date.now() + 30_000, windowMs: 30_000, timeoutMs: 10_000,
    }))
  const unproven = /UNPROVEN: could not classify .*gone\.mjs/
  const catalog = /CATALOG .*archive\/README\.md/
  // CLEAN: a comma list, a newline list and a name the rule drops all still reach HEAD, which held the file, and
  // a deleted record still reaches the catalog HEAD held. CR, VT and FF separate too (Codex review): HEAD comes
  // first there, so a separator one side did not split would leave only the unreadable base on that side.
  for (const bases of ['no-such-ref,HEAD', 'no-such-ref\nHEAD', '* HEAD', '*', 'HEAD\r\nno-such-ref', 'HEAD\vno-such-ref', 'HEAD\fno-such-ref']) {
    for (const [entry, said] of [['standalone', standalone(bases)], ['batch', batch(bases)]]) {
      assert.doesNotMatch(said.stdout + said.stderr, unproven, `${entry} with ${JSON.stringify(bases)}`)
    }
    for (const [entry, said] of [['standalone', standalone(bases, record)], ['batch', batch(bases, [record, gone])]]) {
      assert.match(said.stdout + said.stderr, catalog, `${entry} with ${JSON.stringify(bases)}`)
    }
  }
  // DIRTY: no readable base held either, so neither entry point may pass the script in silence or find the catalog.
  for (const [entry, said] of [['standalone', standalone('no-such-ref')], ['batch', batch('no-such-ref')]]) {
    assert.match(said.stdout + said.stderr, unproven, entry)
  }
  for (const [entry, said] of [['standalone', standalone('no-such-ref', record)],
    ['batch', batch('no-such-ref', [record, gone])]]) {
    assert.doesNotMatch(said.stdout + said.stderr, catalog, entry)
  }
  // A script only the older base holds: deleted AND committed, so HEAD lacks it. Each separator must give both
  // bases on both sides; a side that kept `HEAD~1<sep>HEAD` as one name drops it, reads HEAD alone, and says
  // UNPROVEN. (A side that is left with no readable base falls back to the dispatcher's own lookup, which the
  // cases above cannot tell apart; this one can.)
  writeFileSync(path.join(docs, 'old.mjs'), 'export {}\n')
  run(['git', 'add', '.'], project)
  run(['git', '-c', 'user.name=Harness Test', '-c', 'user.email=harness@example.invalid', 'commit', '-qm', 'old'], project)
  run(['git', 'rm', '-q', path.join('docs', 'old.mjs')], project)
  run(['git', '-c', 'user.name=Harness Test', '-c', 'user.email=harness@example.invalid', 'commit', '-qm', 'old goes'], project)
  const old = path.join(docs, 'old.mjs')
  for (const separator of [',', '\n', '\r\n', '\r', '\v', '\f', ' ', '\t']) {
    const bases = `HEAD~1${separator}HEAD`
    for (const [entry, said] of [['standalone', standalone(bases, old)], ['batch', batch(bases, [old, gone])]]) {
      assert.doesNotMatch(said.stdout + said.stderr, /could not classify .*old\.mjs/, `${entry} with ${JSON.stringify(bases)}`)
    }
  }
})

test('artifact batch input and exhausted deadlines report unchecked work', async t => {
  const { runArtifactBatch } = await import('../plugin/scripts/run-shell-hook.mjs')
  let stderr = ''
  t.mock.method(process.stderr, 'write', chunk => { stderr += chunk; return true })
  const valid = { paths: ['unchecked.md', 'also-unchecked.md'].map(name => path.join(os.tmpdir(), name)), deadline: Date.now() - 1,
    windowMs: 1000, timeoutMs: 100 }
  for (const value of [null, {}, { ...valid, paths: [] }, { ...valid, paths: ['relative.md'] },
    { ...valid, paths: ['bad\0path'] }, { ...valid, deadline: null }, { ...valid, timeoutMs: 0 }]) {
    stderr = ''
    assert.equal(await runArtifactBatch(JSON.stringify(value)), 2)
    assert.match(stderr, /invalid artifact batch; the gates did not run/)
  }
  stderr = ''
  assert.equal(await runArtifactBatch('not JSON'), 2)
  assert.match(stderr, /invalid artifact batch/)
  stderr = ''
  assert.equal(await runArtifactBatch(JSON.stringify(valid)), 0)
  assert.match(stderr, /window was exhausted before .*unchecked\.md was gated/)
  assert.match(stderr, /also-unchecked\.md/, 'every artifact skipped by the deadline is identified')
  const { runArtifactGates } = await import('./helpers/node-hooks/artifact-pass.mjs')
  assert.match(runArtifactGates(valid.paths, os.tmpdir(), 500), /also-unchecked\.md/,
    'a deadline exhausted before runner startup also identifies every unchecked artifact')
})

test('an output limit terminates the noisy child and reports cleanup separately from timeout', async () => {
  const { runWithTimeout, terminateProcessTree } = await import('../plugin/scripts/run-shell-hook.mjs')
  let run
  try {
    run = await runWithTimeout(process.execPath, ['-e',
      // Its own exit too, so a test process that dies first cannot orphan it (BACKLOG §381).
      "process.stdout.write('x'.repeat(10000)); setInterval(() => {}, 1000); setTimeout(() => process.exit(0), 60000)"], {
      timeoutMs: 5000, maxOutputBytes: 1024,
    })
    assert.equal(run.outputLimitExceeded, true)
    assert.equal(run.timedOut, false, 'an output limit is not a time limit')
    // CI 34199724037: taskkill on Windows is not always a confirmed kill
    // (timeout-tree.test.mjs). The output limit is the mechanism; the kill
    // confirmation is observed, not required, on that platform.
    if (process.platform === 'win32' && run.killIssued !== true) {
      assert.equal(run.cleanupConfirmed, false)
    } else {
      assert.equal(run.killIssued, true)
      assert.equal(run.cleanupConfirmed, true)
    }
    assert.ok(Buffer.byteLength(run.stdout + run.stderr) <= 1024)
  } finally {
    // A failing mutation must not leave its synthetic child on the user's machine.
    if (run?.pid && !run.cleanupConfirmed) terminateProcessTree({ pid: run.pid }, process.platform)
  }
})

test('unconfirmed cleanup stops a batch while a direct hook stays advisory', t => {
  const root = scratch(t)
  const probe = async (moduleUrl, root) => {
    const cp = await import('node:child_process')
    const { EventEmitter } = await import('node:events')
    const { PassThrough } = await import('node:stream')
    const { syncBuiltinESMExports } = await import('node:module')
    let calls = 0
    let closeObserved = false
    let stallSyntax = false
    // Fault injection creates no OS process. The first arm never closes; the
    // second observes a close after the timeout, then normal later findings.
    cp.default.spawn = (command, args) => {
      calls++
      const child = new EventEmitter()
      child.stdout = new PassThrough()
      child.stderr = new PassThrough()
      child.stdin = new PassThrough()
      child.unref = () => {}
      if (closeObserved && !(stallSyntax && args[0].endsWith('post-edit-check.sh'))) {
        const slow = args[1].endsWith('current.md')
        const finish = () => {
          if (!slow && !stallSyntax) child.stderr.write('CHECKED ' + args[1] + '\n')
          child.emit('close', 0)
        }
        if (slow) setTimeout(finish, 250)
        else queueMicrotask(finish)
      }
      return child
    }
    syncBuiltinESMExports()
    const { runShellHook, runArtifactBatch } = await import(moduleUrl)
    let stderr = ''
    process.stderr.write = chunk => { stderr += chunk; return true }
    const paths = ['current.md', 'remaining.md'].map(name => root + '/' + name)
    const directStatus = await runShellHook('facts-gate-dispatch.sh',
      JSON.stringify({ tool_input: { file_path: paths[0] } }), { timeoutMs: 100 })
    const direct = { status: directStatus, calls, stderr }
    calls = 0
    stderr = ''
    const status = await runArtifactBatch(JSON.stringify({
      paths, deadline: Date.now() + 10_000, windowMs: 10_000, timeoutMs: 100,
    }))
    const batch = { status, calls, stderr }
    closeObserved = true
    calls = 0
    stderr = ''
    const confirmedStatus = await runArtifactBatch(JSON.stringify({
      paths, deadline: Date.now() + 10_000, windowMs: 10_000, timeoutMs: 100,
    }))
    const confirmed = { status: confirmedStatus, calls, stderr }
    const landing = await runArtifactBatch(JSON.stringify({
      paths, deadline: Date.now() + 10_000, windowMs: 10_000, timeoutMs: 100,
    }), true)
    calls = 0
    stderr = ''
    stallSyntax = true
    const codePaths = ['first.cjs', 'last.cjs'].map(name => root + '/' + name)
    const syntaxStatus = await runArtifactBatch(JSON.stringify({
      paths: codePaths, syntaxPaths: codePaths, deadline: Date.now() + 10_000, windowMs: 10_000, timeoutMs: 100,
    }), true)
    process.stdout.write(JSON.stringify({ direct, batch, confirmed, landing, syntax: { status: syntaxStatus, calls, stderr } }))
  }
  const code = '(' + probe.toString() + ')(...' + JSON.stringify([
    pathToFileURL(path.join(pluginRoot, 'scripts', 'run-shell-hook.mjs')).href, root,
  ]) + ')'
  // ADR-060 T6: the batch also writes one `{"gated":…}` line per path it
  // answered for, so the probe's own report is the LAST line of stdout.
  const said = run([process.execPath, '--input-type=module', '-e', code], root).stdout
  const { direct, batch, confirmed, landing, syntax } = JSON.parse(said.trim().split('\n').at(-1))
  assert.equal(syntax.status, 0, 'advisory cleanup cannot override the completed required checks')
  assert.equal(syntax.calls, 3, 'both required checks ran, then the first advisory stopped the loop')
  assert.match(syntax.stderr, /UNRUN|unchecked/i)
  assert.equal(landing, 3, 'a timed-out artifact makes the landing incomplete even alongside a finding')
  assert.match(said, /"gated":/, 'the per-path results reach the caller')
  assert.equal(direct.calls, 1, 'the control must exercise the injected child')
  assert.equal(direct.status, 0, 'direct edit hooks stay advisory')
  assert.equal(batch.status, 0, 'the batch reports unchecked work without blocking')
  assert.equal(batch.calls, 1, 'unconfirmed cleanup must prevent starting the next shell')
  assert.match(direct.stderr, /cleanup could not be confirmed/)
  assert.match(batch.stderr, /cleanup could not be confirmed/)
  assert.match(batch.stderr, /current\.md/)
  assert.match(batch.stderr, /remaining\.md/)
  assert.match(batch.stderr, /UNRUN artifacts/)
  assert.equal(confirmed.status, 0)
  assert.equal(confirmed.calls, 2, 'an observed close permits the next artifact on every platform')
  assert.match(confirmed.stderr, /timed out after 100ms/)
  assert.match(confirmed.stderr, /CHECKED .*remaining\.md/)
  assert.doesNotMatch(confirmed.stderr, /cleanup could not be confirmed|Unchecked artifacts/)
  assert.match(confirmed.stderr, /budget, not a finding/)
  assert.ok(confirmed.stderr.indexOf('budget, not a finding') < confirmed.stderr.indexOf('CHECKED'))
})

test('archive prefetch keeps incomplete history unknown and respects the shared deadline', t => {
  const root = realpathSync(scratch(t))
  const files = [path.join(root, 'archive', 'one.md'), path.join(root, 'archive', 'two.md')]
  const marker = '**Lifecycle:** Frozen historical ADR records\n'
  const oid = 'a'.repeat(40)
  const tree = Buffer.from('100644 blob ' + oid + '\tarchive/README.md\0')
  const data = Buffer.from(oid + ' blob ' + Buffer.byteLength(marker) + '\n' + marker + '\n')
  for (const failure of ['none', 'missing-tree', 'truncated-tree', 'failed-read', 'truncated-blob', 'wrong-id']) {
    let calls = 0
    const git = (_command, args, options) => {
      calls++
      assert.ok(options.timeout > 0 && options.timeout <= 3000)
      let stdout = args.includes('rev-parse') ? Buffer.from(root + '\n')
        : args.includes('ls-tree') ? tree : data
      if (args.includes('ls-tree') && failure === 'missing-tree') return { status: 1, stdout: Buffer.alloc(0) }
      if (args.includes('ls-tree') && failure === 'truncated-tree') stdout = tree.subarray(0, -1)
      if (args.includes('cat-file')) {
        if (failure === 'failed-read') return { status: null, error: new Error('ETIMEDOUT') }
        if (failure === 'truncated-blob') stdout = data.subarray(0, -1)
        if (failure === 'wrong-id') stdout = Buffer.from(data.toString().replace(oid, 'b'.repeat(40)))
      }
      return { status: 0, stdout }
    }
    const answer = archiveHistory(files, Date.now() + 10_000, git)
    assert.ok(calls > 0, 'the seam must actually exercise history reading')
    if (failure === 'none') {
      assert.equal(answer.size, 2)
      // Inputs may retain Windows short names; returned catalogs use the native root.
      assert.equal(answer.get(files[1]), path.join(realpathSync.native(root), 'archive', 'README.md'))
    } else assert.equal(answer.size, 0, failure + ' must fall back to ordinary per-file checks')
  }
  assert.equal(archiveHistory(files, Date.now() - 1, () => { throw new Error('budget spent') }).size, 0)
})

test('a gate the OS killed is not a gate that answered', t => {
  // ⚠ A SIGNALLED CHILD HAS `status: null`, WHICH IS NOT AN INTEGER — and the
  // completion guard tested `Number.isInteger(run.status) && run.status !== 0`.
  // So a gate killed by SIGTERM or SIGKILL sailed past it and `verdict.complete`
  // was set true, after which rule A treats the artifact as answered and does not
  // gate it again. A gate that was killed has made NO observation; ADR-005 calls
  // that could-not-look, and could-not-look must never wear a verdict's clothes
  // (CLAUDE.md §3).
  //
  // Found by a different-lineage review of this branch, which reproduced it with
  // a real `bash -c 'kill -TERM $$'`. Driven here through the spawn seam so it is
  // deterministic and creates no OS process.
  const probe = async moduleUrl => {
    const cp = await import('node:child_process')
    const { EventEmitter } = await import('node:events')
    const { PassThrough } = await import('node:stream')
    const { syncBuiltinESMExports } = await import('node:module')
    let signalled = true
    cp.default.spawn = () => {
      const child = new EventEmitter()
      child.stdout = new PassThrough()
      child.stderr = new PassThrough()
      child.stdin = new PassThrough()
      child.unref = () => {}
      // A signalled child: null status, and the signal beside it.
      queueMicrotask(() => child.emit('close', signalled ? null : 0, signalled ? 'SIGTERM' : null))
      return child
    }
    syncBuiltinESMExports()
    const { runShellHook } = await import(moduleUrl)
    let stderr = ''
    const original = process.stderr.write
    process.stderr.write = chunk => { stderr += chunk; return true }
    const killed = {}
    await runShellHook('facts-gate-dispatch.sh', JSON.stringify({ tool_input: { file_path: 'x.md' } }),
      { verdict: killed, timeoutMs: 5_000 })
    // ...and the same seam with a clean exit, so the assertion above is not
    // satisfied by a `complete` that is never set at all (CLAUDE.md §4).
    signalled = false
    const clean = {}
    await runShellHook('facts-gate-dispatch.sh', JSON.stringify({ tool_input: { file_path: 'x.md' } }),
      { verdict: clean, timeoutMs: 5_000 })
    process.stderr.write = original
    process.stdout.write(JSON.stringify({ killed: killed.complete ?? null, clean: clean.complete ?? null, stderr }))
  }
  const code = '(' + probe.toString() + ')(...' + JSON.stringify([
    pathToFileURL(path.join(pluginRoot, 'scripts', 'run-shell-hook.mjs')).href,
  ]) + ')'
  const run = spawnSync(process.execPath, ['--input-type=module', '-e', code],
    { encoding: 'utf8', timeout: 60_000, cwd: scratch(t) })
  assert.equal(run.status, 0, `${run.stdout}${run.stderr}`)
  const result = JSON.parse(run.stdout)
  assert.equal(result.killed, false, `a killed gate must not be complete: ${run.stdout}`)
  assert.equal(result.clean, true, 'and a clean one still is, or the check above asserts nothing')
  assert.match(result.stderr, /killed|signal/i, 'the kill is said out loud, not swallowed')
})
