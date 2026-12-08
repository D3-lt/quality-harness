// proposal.md §7: the artifact pass is not run from Stop, SubagentStop, TaskCompleted, PreCompact or a commit/push command;
// it runs once, at the pre-merge gate (plugin/scripts/pre-merge-gate.sh). The per-edit facts gate and syntax check stay.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { sourceCore } from './helpers/source-core.mjs'

sourceCore() // lifecycle.mjs hands every hook to the native core built from this checkout

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const plugin = join(repoRoot, 'plugin')
const lifecycle = join(plugin, 'scripts', 'lifecycle.mjs')
const { NODE_TEST_CONTEXT: _nested, QUALITY_HARNESS_ARTIFACT_PASS_RUNNER: _runner, ...baseEnv } = process.env

// A runner that only records that it was started.
const FAKE_RUNNER = "import { appendFileSync } from 'node:fs'\nappendFileSync(process.env.FAKE_PASS_DIR + '/started', 'x')\n"

function repository() {
  const dir = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-nopass-')))
  const git = args => spawnSync('git', args, { cwd: dir, timeout: 10_000, windowsHide: true })
  git(['init', '-q'])
  writeFileSync(join(dir, '.quality-harness.json'), '{"check": "true"}\n')
  writeFileSync(join(dir, '.gitignore'), 'fake-*\nstarted\n')
  writeFileSync(join(dir, 'fake-runner.mjs'), FAKE_RUNNER)
  git(['add', '.quality-harness.json', '.gitignore'])
  git(['-c', 'user.name=fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-q', '-m', 'fixture'])
  mkdirSync(join(dir, 'docs', 'adr'), { recursive: true })
  writeFileSync(join(dir, 'docs', 'adr', 'ADR-001-pass-fixture.md'), '# ADR-001: Pass fixture\n\n**Status:** Proposed\n\n## Context\n\nFixture.\n')
  return dir
}
function hook(dir, payload) {
  return spawnSync(process.execPath, [lifecycle], {
    cwd: dir, input: JSON.stringify({ cwd: dir, ...payload }), encoding: 'utf8', timeout: 30_000, windowsHide: true,
    env: { ...baseEnv, CLAUDE_PLUGIN_ROOT: plugin, QUALITY_HARNESS_ARTIFACT_PASS_RUNNER: join(dir, 'fake-runner.mjs'), FAKE_PASS_DIR: dir },
  })
}
const BOUNDARIES = [
  ['a commit command', s => ({ hook_event_name: 'PreToolUse', tool_name: 'Bash', tool_input: { command: 'git commit -m x' }, session_id: s })],
  ['Stop', s => ({ hook_event_name: 'Stop', session_id: s, last_assistant_message: 'done' })],
  ['SubagentStop', s => ({ hook_event_name: 'SubagentStop', session_id: s, agent_id: 'a1', agent_type: 'general-purpose', last_assistant_message: 'done' })],
  ['TaskCompleted', s => ({ hook_event_name: 'TaskCompleted', session_id: s, task_id: 't1', task_subject: 'fixture' })],
  ['PreCompact', s => ({ hook_event_name: 'PreCompact', session_id: s, trigger: 'auto' })],
]

test('no turn, compaction or commit boundary starts the artifact pass', async () => {
  for (const [name, payload] of BOUNDARIES) {
    const dir = repository()
    try {
      hook(dir, payload(`nopass-${name.replace(/\W/g, '')}`))
      await new Promise(done => setTimeout(done, 1500)) // the pass is detached: give a started one time to leave its mark
      assert.equal(existsSync(join(dir, 'started')), false, `${name}: an artifact pass was started`)
    } finally { rmSync(dir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 }) }
  }
})
