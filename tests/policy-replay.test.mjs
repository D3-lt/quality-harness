import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { createReplayCorpus, registeredHooks, registeredProgram, replay } from '../scripts/policy-replay.mjs'
import { remove } from './helpers/remove.mjs'

test('policy replay follows every matching registration and excludes unmatched tools', () => {
  const registry = JSON.parse(readFileSync(new URL('../plugin/hooks/hooks.json', import.meta.url), 'utf8'))
  const launch = '${CLAUDE_PLUGIN_ROOT}/scripts/qh-hook.sh'
  const calls = (event, tool) => registeredHooks(registry, event, tool).map(hook => [hook.command, ...hook.args])
  const post = ['sh', launch, 'hook', 'PostToolUse']
  for (const tool of ['Edit', 'Write', 'MultiEdit', 'NotebookEdit']) {
    assert.deepEqual(calls('PostToolUse', tool), [
      ['sh', launch, 'bridge', 'shell-hook', '--edit', 'facts-gate-dispatch.sh', 'post-edit-check.sh'], post,
    ], tool)
  }
  assert.deepEqual(calls('PostToolUse', 'mcp__mrw__mrw_write'), [post])
  assert.deepEqual(calls('SessionStart'), [
    ['sh', launch, 'hook', 'SessionStart'], ['sh', launch, 'bridge', 'branch-state', '--cached', '120'],
  ])
  assert.deepEqual(calls('PreToolUse', 'Read'), [])
  assert.deepEqual(calls('NotAnEvent'), [])
})

test('the frozen replay corpus has a real check that passes and fails without a project suite', t => {
  const directory = mkdtempSync(path.join(os.tmpdir(), 'qh-policy-fixture-'))
  t.after(() => remove(directory))
  const marker = path.join(directory, 'checks.jsonl')
  const env = { ...process.env, HOME: path.join(directory, 'home'), USERPROFILE: path.join(directory, 'home'), QH_CHECK_RECEIPTS: marker }
  const repo = createReplayCorpus(directory, { governed: true, env })
  const run = () => spawnSync(process.execPath, ['check.mjs'], { cwd: repo, env, encoding: 'utf8', timeout: 10_000, windowsHide: true })
  const pass = run()
  assert.equal(pass.status, 0, pass.stdout + pass.stderr)
  writeFileSync(path.join(repo, 'src', 'value.cjs'), 'module.exports = ;\n')
  const fail = run()
  assert.equal(fail.status, 1, fail.stdout + fail.stderr)
  assert.match(fail.stdout + fail.stderr, /SyntaxError/)
  assert.deepEqual(readFileSync(marker, 'utf8').trim().split('\n').map(line => JSON.parse(line).phase), ['start', 'end', 'start', 'end'])
  const lint = spawnSync('python3', [fileURLToPath(new URL('../plugin/bin/adr-lint', import.meta.url)),
    path.join(repo, 'docs', 'adr', 'ADR-001-export-integers.md')], { cwd: repo, env, encoding: 'utf8', timeout: 20_000, windowsHide: true })
  assert.equal(lint.status, 0, lint.stdout + lint.stderr)
  assert.doesNotMatch(lint.stdout, /advice:/)
})

test('registered shell measurements use the Git Bash resolver on Windows and preserve POSIX sh', () => {
  const directory = path.win32.join('C:', 'Program Files', 'Git', 'bin')
  const selected = path.win32.join(directory, 'bash.exe')
  const env = { PATH: [path.win32.join('C:', 'Windows', 'System32'), directory].join(';') }
  assert.equal(registeredProgram('sh', { platform: 'win32', env, exists: file => file === selected }), selected)
  assert.equal(registeredProgram('sh', { platform: 'darwin', env }), 'sh')
  assert.equal(registeredProgram('node', { platform: 'win32', env }), process.execPath)
  assert.equal(registeredProgram('missing', { platform: 'win32', env }), 'missing')
})

// BACKLOG §433 (the Claude review of 30f7638b..a13a088e): replay seeds an explicit core through QUALITY_HARNESS_QH_BIN, but a
// plugin holding native/ or its bundle marker runs its bundled core from the shell hooks, so the replay described one binary
// while the hooks ran another. The combination is refused before anything runs; an unbundled plugin is still replayed with one.
test('an explicit core is refused for a bundled plugin, whose hooks run the bundled one', async t => {
  const directory = mkdtempSync(path.join(os.tmpdir(), 'qh-policy-bundled-'))
  t.after(() => remove(directory))
  for (const marker of [['native'], ['.claude-plugin', 'bundle.json']]) {
    const plugin = mkdtempSync(path.join(directory, 'plugin-'))
    mkdirSync(path.join(plugin, ...marker.slice(0, -1)), { recursive: true })
    if (marker.length === 1) mkdirSync(path.join(plugin, marker[0]))
    else writeFileSync(path.join(plugin, ...marker), '{}\n')
    await assert.rejects(replay({ plugin, binary: process.execPath, directory: path.join(plugin, 'run') }),
      /bundled.*explicit core|explicit core.*bundled/, marker.join('/'))
  }
  // The control: with no explicit core, a bundled plugin is not refused for this reason.
  const plugin = mkdtempSync(path.join(directory, 'plugin-'))
  mkdirSync(path.join(plugin, 'native'))
  await assert.rejects(replay({ plugin, directory: path.join(plugin, 'run') }), error => !/explicit core/.test(String(error)))
})
