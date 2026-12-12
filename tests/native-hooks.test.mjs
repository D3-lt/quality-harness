import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, writeFileSync } from 'node:fs'
import { createHash } from 'node:crypto'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { itemMarker } from '../plugin/scripts/said-per-context.mjs'
import { canonical, readEvents } from '../plugin/scripts/event-log.mjs'
import { TASKKILL_TIMEOUT_MS, CLEANUP_GRACE_MS, shellHookTimeoutMs } from '../plugin/scripts/run-shell-hook.mjs'
import { coreAsset } from '../plugin/scripts/core-assets.mjs'
import { sourceCore } from './helpers/source-core.mjs'
import { remove } from './helpers/remove.mjs'
import { testBash } from './helpers/bash.mjs'

const plugin = fileURLToPath(new URL('../plugin/', import.meta.url))
test('native hooks keep skill routing, context markers, and post-commit recording', t => {
  assert.equal(itemMarker('policy', 'retain the contract'), '<qh:policy@9269bf32>')
  const top = mkdtempSync(path.join(os.tmpdir(), 'qh-native-'))
  t.after(() => remove(top))
  const env = { ...process.env, CLAUDE_PLUGIN_ROOT: plugin, CLAUDE_PLUGIN_DATA: path.join(top, 'data'),
    CLAUDE_ENV_FILE: path.join(top, 'env'), CLAUDE_CODE_SESSION_ID: 'native', QUALITY_HARNESS_ARTIFACT_PASS_RUNNER: 'inline',
    GIT_AUTHOR_NAME: 'qh', GIT_AUTHOR_EMAIL: 'qh@example.invalid',
    GIT_COMMITTER_NAME: 'qh', GIT_COMMITTER_EMAIL: 'qh@example.invalid' }
  for (const key of Object.keys(env)) if (/^GIT_CONFIG_/.test(key)) delete env[key]
  // Git re-enters the verified launcher independently of the SessionStart process.
  const version = JSON.parse(readFileSync(path.join(plugin, '.claude-plugin', 'plugin.json'), 'utf8')).version
  const binary = path.join(env.CLAUDE_PLUGIN_DATA, 'qh', version, coreAsset(process.platform, process.arch))
  mkdirSync(path.dirname(binary), { recursive: true })
  copyFileSync(sourceCore(), binary)
  chmodSync(binary, 0o755)
  writeFileSync(binary + '.sha256', createHash('sha256').update(readFileSync(binary)).digest('hex') + '\n')
  const git = (...args) => spawnSync('git', ['-C', top, ...args], { env, encoding: 'utf8', timeout: 20_000, windowsHide: true })
  assert.equal(git('init', '-q').status, 0)
  const hook = (hook_event_name, extra = {}) => spawnSync(sourceCore(), ['hook', hook_event_name], {
    cwd: top, env, input: JSON.stringify({ cwd: top, session_id: 'native', hook_event_name, ...extra }),
    encoding: 'utf8', timeout: 30_000, windowsHide: true,
  })
  assert.equal(hook('SessionStart', { source: 'startup' }).status, 0)
  const hooks = JSON.parse(readFileSync(path.join(plugin, 'hooks', 'hooks.json'), 'utf8')).hooks
  const skill = hooks.PreToolUse.filter(row => new RegExp(`^(?:${row.matcher})$`).test('Skill'))
  assert.equal(skill.length, 1)
  assert.ok(skill[0].hooks.some(row => row.args[0].endsWith('/scripts/qh-hook.sh')))
  assert.equal(hook('PreToolUse', { tool_name: 'Skill', tool_input: { skill: 'quality-harness:review' } }).stdout, '')
  assert.equal(hook('PreToolUse', { tool_name: 'Skill', tool_input: { skill: 'another:review' } }).stdout, '')
  assert.deepEqual([...readEvents(top, 'native')].filter(row => row.event === 'skill.invoked').map(row => row.skill), ['quality-harness:review'])
  const probe = git('-c', 'hook.qhprobe.command=true', '-c', 'hook.qhprobe.event=pre-commit', 'hook', 'list', 'pre-commit')
  if (/\bqhprobe\b/.test(probe.stdout)) {
    assert.ok(existsSync(env.CLAUDE_ENV_FILE), 'a supported Git receives the post-commit exports')
    assert.match(readFileSync(env.CLAUDE_ENV_FILE, 'utf8'), /hook\.qh-commit-made/)
    writeFileSync(path.join(top, 'a.txt'), 'record the commit\n')
    const made = spawnSync(testBash(), ['-c', '. "$CLAUDE_ENV_FILE" && git add -A && git commit -qm native'], {
      cwd: top, env, encoding: 'utf8', timeout: 30_000, windowsHide: true,
    })
    assert.equal(made.status, 0, made.stdout + made.stderr)
    const sha = git('rev-parse', 'HEAD').stdout.trim()
    assert.ok([...readEvents(top, 'native')].some(row => row.event === 'commit.made' && row.sha === sha))
  } else t.diagnostic('post-commit recording cannot run: this Git has no config-based hooks')
  assert.equal(hook('SessionEnd', { reason: 'prompt_input_exit' }).status, 0)
  const ended = JSON.parse(readFileSync(path.join(env.CLAUDE_PLUGIN_DATA, 'sessions.jsonl'), 'utf8').trim().split('\n').at(-1))
  const real = realpathSync.native(top)
  assert.equal(ended.location, ['darwin', 'win32'].includes(process.platform) ? real.toLowerCase() : real)
})

test('native bridge deadlines leave room for CLI cleanup inside the host timeout', () => {
  const registry = JSON.parse(readFileSync(path.join(plugin, 'hooks', 'hooks.json'), 'utf8')).hooks
  const shell = readFileSync(new URL('../core/hooks/shellhook.go', import.meta.url), 'utf8')
  const branch = readFileSync(new URL('../core/hooks/branchstate_collect.go', import.meta.url), 'utf8')
  const shellMs = Number(shell.match(/shkDefaultTimeoutMs = ([\d_]+)/)[1].replaceAll('_', ''))
  const branchMs = Number(branch.match(/bsBudgetMs\s+= (\d+)/)[1])
  const outerCleanupMs = TASKKILL_TIMEOUT_MS + CLEANUP_GRACE_MS
  assert.equal(shellMs, shellHookTimeoutMs({}))
  const bridges = Object.values(registry).flat().flatMap(group => group.hooks).filter(hook => hook.args[1] === 'bridge')
  assert.ok(bridges.some(hook => hook.args[2] === 'shell-hook'))
  assert.ok(bridges.some(hook => hook.args[2] === 'branch-state'))
  for (const hook of bridges) assert.ok((hook.args[2] === 'shell-hook' ? shellMs : branchMs) + outerCleanupMs < hook.timeout * 1000)
})

test('the native artifact pass never credits bytes changed while the runner was gating them', t => {
  const top = realpathSync(mkdtempSync(path.join(os.tmpdir(), 'qh-native-artifact-')))
  t.after(() => remove(top))
  const repo = path.join(top, 'repo')
  const mini = path.join(top, 'plugin')
  mkdirSync(path.join(repo, 'docs', 'adr'), { recursive: true })
  mkdirSync(path.join(mini, 'scripts'), { recursive: true })
  const record = path.join(repo, 'docs', 'adr', 'ADR-001-fixture.md')
  writeFileSync(record, '# ADR-001: initial\n')
  writeFileSync(path.join(mini, 'scripts', 'facts-gate-dispatch.sh'),
    'printf "# ADR-001: changed during the gate\\n" > "$1"\n')
  const env = { ...process.env, CLAUDE_PLUGIN_ROOT: mini, CLAUDE_PLUGIN_DATA: path.join(top, 'data'), CLAUDE_ENV_FILE: '',
    QUALITY_HARNESS_ARTIFACT_PASS_RUNNER: 'inline', QUALITY_HARNESS_LEASE_DIR: path.join(top, 'leases'),
    GIT_AUTHOR_NAME: 'qh', GIT_AUTHOR_EMAIL: 'qh@example.invalid',
    GIT_COMMITTER_NAME: 'qh', GIT_COMMITTER_EMAIL: 'qh@example.invalid' }
  for (const key of Object.keys(env)) if (/^GIT_CONFIG_/.test(key)) delete env[key]
  const git = (...args) => {
    const ran = spawnSync('git', ['-C', repo, ...args], { env, encoding: 'utf8', timeout: 10_000, windowsHide: true })
    assert.equal(ran.status, 0, ran.stderr)
  }
  git('init', '-q')
  git('add', '-A')
  git('commit', '-qm', 'fixture')
  const hook = (hook_event_name, extra = {}) => {
    const ran = spawnSync(sourceCore(), ['hook', hook_event_name], {
      cwd: repo, env, input: JSON.stringify({ cwd: repo, session_id: 'identity', hook_event_name, ...extra }),
      encoding: 'utf8', timeout: 30_000, windowsHide: true,
    })
    assert.equal(ran.status, 0, ran.stderr)
  }
  hook('SessionStart', { source: 'startup' })
  writeFileSync(record, '# ADR-001: bytes submitted to the gate\n')
  const before = createHash('sha256').update(readFileSync(record)).digest('hex')
  // ADR-080: no hook starts the pass any more (a commit or push command does not), so the pass is run directly, as the detached
  // runner would run it: `qh hook --artifact-pass <request>`; its ledger carries what it gated.
  const ledger = path.join(top, 'pass-ledger.jsonl')
  const request = path.join(top, 'pass-request.json')
  writeFileSync(request, JSON.stringify({ session: 'identity', cwd: repo, ledger, lock: path.join(top, 'pass.lock'), token: 'tok',
    budgetMs: 30_000, bases: ['HEAD'], targets: [{ path: record, blob: before }] }))
  const ran = spawnSync(sourceCore(), ['hook', '--artifact-pass', request], { cwd: repo, env, encoding: 'utf8', timeout: 30_000, windowsHide: true })
  assert.equal(ran.status, 0, ran.stderr)
  const gated = readFileSync(ledger, 'utf8').split('\n').filter(Boolean).map(line => JSON.parse(line))
    .filter(row => row.event === 'pass.gated' && canonical(row.path) === canonical(record)).at(-1)
  assert.ok(gated, 'the native pass recorded the runner result')
  assert.equal(gated.blob, before)
  assert.equal(gated.complete, false, 'the changed content has not been checked')
  assert.notEqual(createHash('sha256').update(readFileSync(record)).digest('hex'), before)
})

test('registered native guard sees PowerShell and preserves role boundaries', t => {
  const top = mkdtempSync(path.join(os.tmpdir(), 'qh-native-role-'))
  t.after(() => remove(top))
  const registry = JSON.parse(readFileSync(path.join(plugin, 'hooks', 'hooks.json'), 'utf8')).hooks
  for (const [tool_name, tool_input] of [
    ['PowerShell', { command: 'git push' }],
    ['mcp__mrw__mrw_write', { plan: '@@ note.txt 0 create\nx\n' }],
  ]) {
    const selected = registry.PreToolUse.filter(row => new RegExp(`^(?:${row.matcher})$`).test(tool_name))
    assert.equal(selected.length, 1, tool_name)
    assert.ok(selected[0].hooks.some(row => row.args.slice(1).join(' ') === 'hook PreToolUse'))
    for (const agent_type of ['qh-correctness-reviewer', 'worker']) {
      const ran = spawnSync(sourceCore(), ['hook', 'PreToolUse'], {
        cwd: top, input: JSON.stringify({ cwd: top, session_id: 'roles', hook_event_name: 'PreToolUse',
          agent_type, tool_name, tool_input }),
        env: { ...process.env, CLAUDE_PLUGIN_ROOT: plugin, CLAUDE_PLUGIN_DATA: path.join(top, 'data') },
        encoding: 'utf8', timeout: 30_000, windowsHide: true,
      })
      assert.equal(ran.status, 0, ran.stderr)
      const decision = ran.stdout.trim() ? JSON.parse(ran.stdout).hookSpecificOutput?.permissionDecision : undefined
      if (agent_type === 'worker') assert.notEqual(decision, 'deny')
      else assert.equal(decision, 'deny', tool_name)
    }
  }
})

test('native index observation distinguishes staged code from working code', () => {
  const ran = spawnSync('go', ['test', '-p', '2', '-count=1', '-run', '^TestNativeIndexCodeTree$', './hooks'], {
    cwd: fileURLToPath(new URL('../core/', import.meta.url)),
    encoding: 'utf8', timeout: 120_000, windowsHide: true,
  })
  assert.equal(ran.status, 0, ran.stdout + ran.stderr)
})

function evidenceFixture(t) {
  const binary = sourceCore()
  const root = mkdtempSync(path.join(os.tmpdir(), 'qh-native-evidence-'))
  t.after(() => remove(root))
  const env = { ...process.env, CLAUDE_PLUGIN_ROOT: plugin, CLAUDE_PLUGIN_DATA: path.join(root, '.git', 'qh-data'),
    CLAUDE_ENV_FILE: path.join(root, '.git', 'hook-env'), CLAUDE_CODE_SESSION_ID: 'evidence',
    QUALITY_HARNESS_OBSERVE_BUDGET_MS: '60000', QUALITY_HARNESS_QH_BIN: binary,
    QUALITY_HARNESS_LEASE_DIR: path.join(root, '.git', 'leases'),
    GIT_AUTHOR_NAME: 'qh', GIT_AUTHOR_EMAIL: 'qh@example.invalid',
    GIT_COMMITTER_NAME: 'qh', GIT_COMMITTER_EMAIL: 'qh@example.invalid' }
  for (const key of Object.keys(env)) if (/^GIT_CONFIG_/.test(key)) delete env[key]
  delete env.NODE_TEST_CONTEXT
  delete env.QUALITY_HARNESS_CHECK_AGAIN
  const git = (...args) => {
    const ran = spawnSync('git', args, { cwd: root, env, encoding: 'utf8', timeout: 20_000, windowsHide: true })
    assert.equal(ran.status, 0, ran.stderr)
  }
  git('init', '-q')
  mkdirSync(path.join(root, 'docs', 'tasks'), { recursive: true })
  writeFileSync(path.join(root, '.quality-harness.json'), JSON.stringify({ check: 'node --test check.test.mjs', prose: ['docs/**'] }))
  writeFileSync(path.join(root, 'source.mjs'), 'one\n')
  writeFileSync(path.join(root, 'check.test.mjs'), "import test from 'node:test'; import assert from 'node:assert/strict'; import fs from 'node:fs'; test('fixture', () => assert.equal(fs.readFileSync('source.mjs', 'utf8'), 'one\\n'))\n")
  const task = path.join(root, 'docs', 'tasks', 'T1-fixture.md')
  writeFileSync(task, '# Task fixture\n')
  git('add', '-A')
  git('commit', '-qm', 'fixture')
  const hook = hook_event_name => {
    const ran = spawnSync(binary, ['hook', hook_event_name], { cwd: root, env,
      input: JSON.stringify({ cwd: root, session_id: 'evidence', hook_event_name, source: 'startup', last_assistant_message: 'Finished.' }),
      encoding: 'utf8', timeout: 60_000, windowsHide: true })
    assert.equal(ran.status, 0, ran.stderr)
    return ran.stdout + ran.stderr
  }
  hook('SessionStart')
  const checked = spawnSync(process.execPath, [path.join(plugin, 'scripts', 'qh-check.mjs')], {
    cwd: root, env, encoding: 'utf8', timeout: 60_000, windowsHide: true,
  })
  assert.equal(checked.status, 0, checked.stderr)
  return { root, task, git, hook, evidence: () => JSON.parse(readFileSync(path.join(env.CLAUDE_PLUGIN_DATA, 'claims.jsonl'), 'utf8').trim().split('\n').at(-1)).evidence }
}

test('native turn-end record nudges retain code-tree carry while checks remain optional', t => {
  for (const codeChanged of [false, true]) {
    const f = evidenceFixture(t)
    writeFileSync(f.task, '# Task edited after its check\n')
    if (codeChanged) writeFileSync(path.join(f.root, 'source.mjs'), 'two\n')
    const said = f.hook('Stop')
    assert.doesNotMatch(said, /work no .qh-check. has passed on|run the full check/)
    if (codeChanged) {
      assert.doesNotMatch(said, /Your check passed with/)
      assert.equal(f.evidence(), 'unverified')
    } else {
      assert.match(said, /Your check passed with/)
      assert.equal(f.evidence(), 'verified')
    }
  }
})

test('native claim evidence uses each committed code tree rather than working code', t => {
  for (const codeChanged of [false, true]) {
    const f = evidenceFixture(t)
    if (codeChanged) writeFileSync(path.join(f.root, 'source.mjs'), 'two\n')
    else writeFileSync(f.task, '# Prose-only commit\n')
    f.git('add', '-A')
    f.git('commit', '-qm', 'after the check')
    if (codeChanged) writeFileSync(path.join(f.root, 'source.mjs'), 'one\n')
    f.hook('Stop')
    assert.equal(f.evidence(), codeChanged ? 'unverified' : 'verified')
  }
})
