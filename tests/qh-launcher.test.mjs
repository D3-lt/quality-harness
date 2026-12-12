import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, appendFileSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { installCore } from '../plugin/scripts/qh-fetch.mjs'
import { coreAsset } from '../plugin/scripts/core-assets.mjs'
import { testBash } from './helpers/bash.mjs'
import { remove } from './helpers/remove.mjs'
import { readEvents } from '../plugin/scripts/event-log.mjs'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const plugin = path.join(root, 'plugin')
const version = JSON.parse(readFileSync(path.join(plugin, '.claude-plugin', 'plugin.json'), 'utf8')).version
test('the hook registry selects Go, whose verified launcher preserves reviewer refusal and rejects tampering', async t => {
  const top = mkdtempSync(path.join(os.tmpdir(), 'qh-launcher-'))
  t.after(() => remove(top))
  const asset = coreAsset(process.platform, process.arch)
  const binary = path.join(top, 'qh', version, asset)
  mkdirSync(path.dirname(binary), { recursive: true })
  const built = path.join(top, process.platform === 'win32' ? 'candidate.exe' : 'candidate')
  const build = spawnSync('go', ['build', '-ldflags', `-X main.version=${version}`, '-o', built, './cmd/qh'], { cwd: path.join(root, 'core'), encoding: 'utf8', timeout: 120_000, windowsHide: true })
  assert.equal(build.status, 0, build.stderr)
  const bytes = readFileSync(built)
  const digest = createHash('sha256').update(bytes).digest('hex')
  const installed = await installCore({ version, platform: process.platform, arch: process.arch, dataHome: top,
    request: async url => new Response(url.endsWith('SHA256SUMS.txt') ? `${digest}  ${asset}\n` : bytes) })
  assert.equal(installed.binary, binary)
  const hooks = JSON.parse(readFileSync(path.join(plugin, 'hooks', 'hooks.json'), 'utf8')).hooks
  for (const groups of Object.values(hooks)) for (const group of groups) for (const hook of group.hooks) {
    assert.equal(hook.command, 'sh')
    assert.equal(hook.args[0], '${CLAUDE_PLUGIN_ROOT}/scripts/qh-hook.sh')
  }
  const input = JSON.stringify({ cwd: top, session_id: 'go-cutover', hook_event_name: 'PreToolUse', agent_type: 'qh-correctness-reviewer', tool_name: 'Write', tool_input: { file_path: path.join(top, 'x') } })
  const invoke = () => spawnSync(testBash(), [path.join(plugin, 'scripts', 'qh-hook.sh'), 'hook', 'PreToolUse'], {
    input, encoding: 'utf8', timeout: 30_000, windowsHide: true,
    env: { ...process.env, CLAUDE_PLUGIN_DATA: top, QUALITY_HARNESS_QH_FETCH: 'off' },
  })
  const guarded = invoke()
  assert.equal(guarded.status, 0, guarded.stderr)
  assert.equal(JSON.parse(guarded.stdout).hookSpecificOutput.permissionDecision, 'deny')
  const env = { ...process.env, CLAUDE_PLUGIN_DATA: top, QUALITY_HARNESS_QH_BIN: '' }
  const standalone = spawnSync(testBash(), [path.join(plugin, 'scripts', 'qh-hook.sh'), 'reviewer-guard'], { input, encoding: 'utf8', timeout: 30_000, windowsHide: true, env })
  assert.equal(standalone.status, 2, standalone.stderr)
  assert.match(standalone.stderr, /read-only/)
  const compatibilityGuard = spawnSync(process.execPath, [path.join(plugin, 'scripts', 'reviewer-guard.mjs')], { input, encoding: 'utf8', timeout: 30_000, windowsHide: true, env })
  assert.equal(compatibilityGuard.status, 2, compatibilityGuard.stderr)
  assert.match(compatibilityGuard.stderr, /read-only/)
  const scripts = path.join(top, 'scripts')
  mkdirSync(scripts)
  // An unsupported script cannot be forwarded to a different runtime.
  writeFileSync(path.join(scripts, 'run-shell-hook.mjs'), "process.exitCode = 7")
  for (const extra of [[], ['../other.sh']]) {
    const bridge = spawnSync(binary, ['bridge', 'shell-hook', ...extra], { input: 'bridge input', encoding: 'utf8', timeout: 30_000, windowsHide: true, env: { ...env, CLAUDE_PLUGIN_ROOT: top } })
    assert.equal(bridge.status, 2, bridge.stderr)
    assert.equal(bridge.stdout, '')
    assert.match(bridge.stderr, /unsupported shell hook/)
  }
  const unknown = spawnSync(binary, ['bridge', 'unknown'], { encoding: 'utf8', timeout: 30_000, windowsHide: true, env })
  assert.equal(unknown.status, 2)
  assert.match(unknown.stderr, /unknown hook CLI/)
  const legacy = () => spawnSync(process.execPath, [path.join(plugin, 'scripts', 'lifecycle.mjs')], { input, encoding: 'utf8', timeout: 30_000, windowsHide: true, env })
  const transported = legacy()
  assert.equal(transported.status, 0, transported.stderr)
  assert.equal(JSON.parse(transported.stdout).hookSpecificOutput.permissionDecision, 'deny')
  const mini = path.join(top, 'cold-plugin')
  mkdirSync(path.join(mini, 'scripts'), { recursive: true })
  mkdirSync(path.join(mini, '.claude-plugin'))
  writeFileSync(path.join(mini, '.claude-plugin', 'plugin.json'), JSON.stringify({ version }, null, 2) + '\n')
  writeFileSync(path.join(mini, 'scripts', 'qh-hook.sh'), readFileSync(path.join(plugin, 'scripts', 'qh-hook.sh')))
  const marker = path.join(top, 'bootstrap-called')
  writeFileSync(path.join(mini, 'scripts', 'qh-fetch.sh'), [
    'set -eu',
    'if [ -n "$(cat)" ]; then echo "bootstrap consumed the hook payload" >&2; exit 1; fi',
    'dir="$3/qh/$1"',
    'mkdir -p "$dir"',
    'cp "$QH_COLD_BINARY" "$dir/$2"',
    'chmod +x "$dir/$2"',
    'echo "$QH_COLD_DIGEST" > "$dir/$2.sha256"',
    'printf installed > "$QH_COLD_MARKER"',
  ].join('\n'))
  const initialized = spawnSync('git', ['init', '-q', top], { encoding: 'utf8', timeout: 10_000, windowsHide: true })
  assert.equal(initialized.status, 0, initialized.stderr)
  const cold = event => spawnSync(testBash(), [path.join(mini, 'scripts', 'qh-hook.sh'), 'hook', event], {
    input: JSON.stringify({ cwd: top, session_id: 'cold', hook_event_name: event, source: 'startup' }),
    encoding: 'utf8', timeout: 30_000, windowsHide: true,
    env: { ...process.env, CLAUDE_PLUGIN_DATA: path.join(top, 'cold-data'), CLAUDE_ENV_FILE: '',
      QUALITY_HARNESS_QH_FETCH: '', QH_COLD_BINARY: built.replaceAll('\\', '/'), QH_COLD_DIGEST: digest,
      QH_COLD_MARKER: marker.replaceAll('\\', '/') },
  })
  assert.notEqual(cold('PreToolUse').status, 0, 'an event after SessionStart cannot fetch')
  assert.equal(existsSync(marker), false)
  const startup = cold('SessionStart')
  assert.equal(startup.status, 0, startup.stderr)
  assert.equal(readFileSync(marker, 'utf8'), 'installed')
  assert.ok([...readEvents(top, 'cold')].some(row => row.event === 'session.started'), 'bootstrap leaves the payload for Go')
  appendFileSync(binary, 'tampered')
  const corrupt = invoke()
  assert.notEqual(corrupt.status, 0)
  assert.equal(corrupt.stdout, '')
  assert.match(corrupt.stderr, /checksum|verified/i)
  const unverified = legacy()
  assert.notEqual(unverified.status, 0)
  assert.match(unverified.stderr, /verified/i)
  rmSync(binary)
  const absent = invoke()
  assert.notEqual(absent.status, 0)
  assert.match(absent.stderr, /could.not.run|missing|verified/i)
  assert.equal(existsSync(path.join(plugin, 'scripts', 'on-pre-tool-use.mjs')), false, 'the redundant Node handler does not ship')
})

test('source bootstrap verifies the exact asset and version before using it and leaves stdin for the hook', t => {
  const top = mkdtempSync(path.join(os.tmpdir(), 'qh bootstrap '))
  t.after(() => remove(top))
  const asset = 'qh-linux-amd64'
  const payload = '#!/bin/sh\necho called >> "$PWD/executed"\nif [ "$1" = --version ]; then echo "qh version $VERSION"; else cat; fi\n'
  const digest = createHash('sha256').update(payload).digest('hex')
  const checksum = digest + '  ' + asset + '\r\n'
  const script = (name, body) => writeFileSync(path.join(top, name), '#!/bin/sh\nset -eu\n' + body + '\n', { mode: 0o755 })
  script('uname', 'printf "%s\\n" "Linux x86_64"')
  script('curl', [
    '[ "$1" = -q ]',
    'while [ "$1" != --output ]; do shift; done',
    '[ "$3" = "https://github.com/D3-lt/quality-harness/releases/download/v' + version + '/${2##*/}" ]',
    'echo "$3" >> "$PWD/downloaded"',
    'cp "$PWD/${2##*/}" "$2"',
  ].join('\n'))
  writeFileSync(path.join(top, asset), payload)
  const output = path.join(top, 'data dir', 'qh', version, asset)
  const launch = (args, sums, v = version, fetch = '') => {
    writeFileSync(path.join(top, 'SHA256SUMS.txt'), sums)
    return spawnSync(testBash(), ['-c', [
      'export PATH="$PWD:$PATH" CLAUDE_PLUGIN_DATA="$PWD/data dir"',
      '[ "$(command -v curl)" = "$PWD/curl" ] || exit 99',
      'exec sh "$@"',
    ].join('\n'), 'bash', path.join(plugin, 'scripts', 'qh-hook.sh').replaceAll('\\', '/'), ...args], {
      encoding: 'utf8', windowsHide: true, timeout: 15_000, cwd: top, input: 'original hook stdin',
      env: { ...process.env, VERSION: v, QUALITY_HARNESS_QH_FETCH: fetch },
    })
  }
  for (const args of [['fetch'], ['hook', 'SessionStart']]) {
    assert.equal(launch(args, checksum, version, 'off').status, 1)
  }
  assert.equal(existsSync(path.join(top, 'downloaded')), false)
  for (const [sums, reason] of [[checksum + checksum, /duplicate/], [checksum.replace(asset, 'some-other-file'), /no checksum/],
    [checksum.replace(digest, '0'.repeat(64)), /checksum mismatch/]]) {
    const bad = launch(['fetch'], sums)
    assert.equal(bad.status, 1, bad.stderr)
    assert.match(bad.stderr, reason)
    assert.equal(existsSync(output), false)
    assert.equal(existsSync(path.join(top, 'executed')), false)
  }
  const wrong = launch(['fetch'], checksum, '0.0.0')
  assert.equal(wrong.status, 1, wrong.stderr)
  assert.match(wrong.stderr, /wrong release version/)
  assert.equal(existsSync(output), false)
  const good = launch(['hook', 'SessionStart'], checksum)
  assert.equal(good.status, 0, good.stderr)
  assert.equal(good.stdout, 'original hook stdin')
  assert.equal(readFileSync(output, 'utf8'), payload)
  assert.equal(readFileSync(output + '.sha256', 'utf8').trim(), digest)
  assert.equal(readFileSync(path.join(path.dirname(output), 'SHA256SUMS.txt'), 'utf8'), checksum)
  assert.equal(launch(['fetch'], '', version, 'off').status, 0)
})
