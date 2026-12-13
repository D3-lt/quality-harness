// Launch the installed registration and the source bootstrap independently.
// A stub checker is used only in an isolated scripts directory without a launcher.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, statSync, utimesSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { testBash } from './helpers/bash.mjs'
import { remove } from './helpers/remove.mjs'
import { sourceCore } from './helpers/source-core.mjs'

const plugin = fileURLToPath(new URL('../plugin/', import.meta.url))
const read = file => readFileSync(file, 'utf8')
const registry = JSON.parse(read(path.join(plugin, 'hooks', 'hooks.json'))).hooks
const version = JSON.parse(read(path.join(plugin, '.claude-plugin', 'plugin.json'))).version
const temporary = t => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh launch '))
  t.after(() => remove(dir))
  return dir
}

test('one registered edit bridge runs both gates with one reply and a distinct lifecycle registration', t => {
  const group = registry.PostToolUse.find(row => row.matcher === 'Edit|Write|MultiEdit|NotebookEdit')
  const launch = group.hooks.filter(hook => hook.args.includes('shell-hook'))
  assert.equal(launch.length, 1)
  const args = launch[0].args.slice(1)
  const facts = 'facts-gate-dispatch.sh', syntax = 'post-edit-check.sh'
  assert.deepEqual(args, ['bridge', 'shell-hook', '--edit', facts, syntax])
  assert.equal(launch[0].timeout, 120)
  assert.ok(group.hooks.some(hook => hook.args.slice(1).join(' ') === 'hook PostToolUse'))

  const cwd = temporary(t), scripts = path.join(cwd, 'scripts')
  const env = { ...process.env, CLAUDE_PLUGIN_ROOT: cwd, QUALITY_HARNESS_STATE_DIR: '' }
  for (const key of Object.keys(env)) if (key.startsWith('GIT_')) delete env[key]
  const init = spawnSync('git', ['init', '-q', cwd], { env, timeout: 15_000, encoding: 'utf8', windowsHide: true })
  assert.equal(init.status, 0, init.stderr)
  mkdirSync(scripts)
  const file = path.join(cwd, 'a.md')
  writeFileSync(file, 'original')
  for (const [name, other] of [[facts, syntax], [syntax, facts]]) {
    writeFileSync(path.join(scripts, name), [
      'set -eu',
      'cat > ' + name + '.stdin',
      // Each must start before its sibling has finished.
      'while ! test -f ' + other + '.stdin; do sleep 0.1; done',
      'echo "' + name + ' diagnostic" >&2',
      'if test "$BREAK" = timeout && test "' + name + '" = facts-gate-dispatch.sh; then exec sleep 20; fi',
      'if test "$BREAK" = ' + name + '; then echo \'{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"failed output"}}\'; exit 7; fi',
      'echo "' + name + ' finding"',
    ].join('\n'))
  }
  const input = JSON.stringify({ hook_event_name: 'PostToolUse', tool_name: 'Edit', tool_input: { file_path: file }, session_id: 'pair', cwd })
  const run = (argv, broken = '') => spawnSync(sourceCore(), argv, { input, cwd, encoding: 'utf8', timeout: 25_000,
    windowsHide: true, env: { ...env, BREAK: broken, QUALITY_HARNESS_SHELL_TIMEOUT_MS: broken === 'timeout' ? '1500' : '10000' } })
  for (const bad of [
    [facts, syntax], ['--edit', facts], ['--edit', syntax, facts], ['--edit', facts, facts],
    ['--edit', facts, '../outside'], ['--edit', facts, syntax, '--batch'], [facts, '--batch', 'unknown'],
  ]) {
    const refused = run(['bridge', 'shell-hook', ...bad])
    assert.equal(refused.status, 2, refused.stderr)
    assert.match(refused.stderr, /unsupported shell hook/)
    assert.equal(existsSync(path.join(cwd, facts + '.stdin')), false)
  }
  for (const broken of ['', facts, syntax]) {
    const answer = run(args, broken)
    assert.equal(answer.status, 0, answer.stderr)
    assert.deepEqual(JSON.parse(answer.stdout), { hookSpecificOutput: { hookEventName: 'PostToolUse',
      additionalContext: [facts, syntax].filter(name => name !== broken).map(name => name + ' finding').join('\n') } })
    for (const name of [facts, syntax]) {
      assert.ok(answer.stderr.includes(name + ' diagnostic'))
      assert.equal(JSON.parse(read(path.join(cwd, name + '.stdin'))).session_id, 'pair')
    }
    if (broken) {
      assert.match(answer.stderr, /failed output/)
      assert.match(answer.stderr, /exited 7/)
    }
  }
  const delayed = run(args, 'timeout')
  assert.equal(delayed.status, 0, delayed.stderr)
  assert.equal(JSON.parse(delayed.stdout).hookSpecificOutput.additionalContext, syntax + ' finding')
  assert.match(delayed.stderr, /facts-gate-dispatch.sh timed out/)
  const rows = read(path.join(cwd, '.git', 'quality-harness', 'sessions', 'pair.jsonl')).trim().split('\n').map(line => JSON.parse(line))
  assert.deepEqual(rows.map(row => [row.event, row.complete]), [['artifact.gated', true], ['artifact.gated', false], ['artifact.gated', true], ['artifact.gated', false]])
})

function bootstrap(t, probe = 'echo "qh version ' + version + '"') {
  const cwd = temporary(t), asset = 'qh-linux-amd64'
  const script = (name, body) => writeFileSync(path.join(cwd, name), '#!/bin/sh\nset -eu\n' + body + '\n', { mode: 0o755 })
  script('uname', 'echo Linux x86_64')
  script('curl', [
    '[ "$1" = -q ]',
    'while [ "$1" != --max-time ]; do shift; done',
    'echo "$2" >> budgets',
    'while [ "$1" != --output ]; do shift; done',
    'cp "$PWD/${2##*/}" "$2"',
  ].join('\n'))
  script(asset, 'if [ "$1" = --version ]; then\n' + probe + '\nelse\ncat\nfi')
  const digest = createHash('sha256').update(read(path.join(cwd, asset))).digest('hex')
  writeFileSync(path.join(cwd, 'SHA256SUMS.txt'), digest + '  ' + asset + '\n')
  const directory = path.join(cwd, 'data', 'qh', version)
  const launch = (event = 'SessionStart') => spawnSync(testBash(), ['-c', [
    'export PATH="$PWD:$PATH" CLAUDE_PLUGIN_DATA="$PWD/data" QH_TEST_BOOT_OWNER=$$',
    '[ "$(command -v curl)" = "$PWD/curl" ] || exit 99',
    'exec sh "$@"',
  ].join('\n'), 'sh', path.join(plugin, 'scripts', 'qh-hook.sh').replaceAll('\\', '/'), 'hook', event], {
    cwd, env: { ...process.env, QUALITY_HARNESS_QH_FETCH: '' }, input: 'original hook stdin', encoding: 'utf8', timeout: 14_000, windowsHide: true,
  })
  return { cwd, script, directory, launch, asset }
}

test('source bootstrap shares one network deadline and reserves time for SessionStart', t => {
  const start = registry.SessionStart.flatMap(group => group.hooks).find(hook => hook.args.includes('SessionStart'))
  assert.equal(start.timeout, 30 + 15 + 5)
  const { cwd, script, launch } = bootstrap(t)
  script('date', 'if [ -f budgets ]; then echo 109; else echo 100; fi')
  const answer = launch()
  assert.equal(answer.status, 0, answer.stderr)
  assert.equal(answer.stdout, 'original hook stdin')
  assert.deepEqual(read(path.join(cwd, 'budgets')).trim().split('\n'), ['15', '6'])
})

test('an exhausted bootstrap deadline never starts the asset download', t => {
  const { cwd, script, directory, launch } = bootstrap(t)
  script('date', 'if [ -f budgets ]; then echo 116; else echo 100; fi')
  const answer = launch()
  assert.equal(answer.status, 1, answer.stderr)
  assert.match(answer.stderr, /15.second|timed out/)
  assert.match(answer.stderr, /qh-hook\.sh fetch/)
  assert.equal(read(path.join(cwd, 'budgets')).trim(), '15')
  assert.deepEqual(readdirSync(directory), [])
})

test('a version observed after the deadline never enters the cache', t => {
  const { directory, launch, script } = bootstrap(t, ': > late\necho "qh version ' + version + '"')
  script('date', 'if [ -f late ]; then echo 106; else echo 100; fi')
  const answer = launch()
  assert.equal(answer.status, 1, answer.stderr)
  assert.match(answer.stderr, /version probe timed out/)
  assert.deepEqual(readdirSync(directory), [])
})

test('a stalled version probe is reaped without publishing a partial cache', t => {
  const { cwd, directory, launch } = bootstrap(t, 'echo $$ > probe.pid\nexec sleep 20')
  const answer = launch()
  assert.equal(answer.error, undefined)
  assert.equal(answer.status, 1, answer.stderr)
  assert.match(answer.stderr, /version probe timed out/)
  assert.match(answer.stderr, /qh-hook\.sh fetch/)
  assert.equal(answer.stdout, '')
  assert.deepEqual(readdirSync(directory), [])
  assertProbeEnded(cwd)
})

function assertProbeEnded(cwd) {
  const pid = read(path.join(cwd, 'probe.pid')).trim()
  assert.match(pid, /^\d+$/)
  const alive = spawnSync(testBash(), ['-c', 'kill -0 "$1"', 'check', pid], { cwd, encoding: 'utf8', timeout: 5000, windowsHide: true })
  assert.equal(alive.status, 1, 'the version probe outlived the failed bootstrap')
}

test('a host interruption reaches the installer and reaps its active probe', {
  skip: process.platform === 'win32' && 'Windows has no POSIX host signals',
}, t => {
  const { cwd, directory, launch } = bootstrap(t, 'echo $$ > probe.pid\nkill -TERM "$QH_TEST_BOOT_OWNER"\nexec sleep 20')
  const answer = launch()
  assert.equal(answer.error, undefined)
  assert.equal(answer.status, 1, answer.stderr)
  assert.match(answer.stderr, /installation interrupted/)
  assert.deepEqual(readdirSync(directory), [])
  assertProbeEnded(cwd)
})

test('a same-size edit with the old timestamp still invalidates the source core', t => {
  const { cwd, directory, launch, asset } = bootstrap(t)
  const cold = launch()
  assert.equal(cold.status, 0, cold.stderr)
  const binary = path.join(directory, asset)
  const stamp = new Date('2025-01-01T00:00:00Z')
  utimesSync(binary, stamp, stamp)
  const prior = statSync(binary)
  const payload = read(binary)
  writeFileSync(binary, payload.replace('cat\n', 'pwd\n'))
  utimesSync(binary, stamp, stamp)
  const after = statSync(binary)
  assert.equal(after.size, prior.size)
  assert.equal(after.mtimeMs, prior.mtimeMs)
  const changed = launch('PreToolUse')
  assert.equal(changed.status, 1, changed.stderr)
  assert.equal(changed.stdout, '')
  assert.match(changed.stderr, /checksum/)
  assert.equal(read(path.join(cwd, 'budgets')).trim().split('\n').length, 2, 'a later event cannot fetch')
})
