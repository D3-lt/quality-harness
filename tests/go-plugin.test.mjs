import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { appendFileSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, realpathSync, symlinkSync, unlinkSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { coreAsset } from '../plugin/scripts/core-assets.mjs'
import { parseCoreManifest } from '../plugin/scripts/native-provenance.mjs'
import { check } from '../scripts/attest-import.mjs'
import { coreManifest, nativeSourceIdentity } from '../scripts/native-source.mjs'
import { testBash } from './helpers/bash.mjs'
import { goTests, noGo } from './helpers/go-tests.mjs'
import { remove } from './helpers/remove.mjs'
import { sourceCore } from './helpers/source-core.mjs'

const plugin = fileURLToPath(new URL('../plugin', import.meta.url))
const gates = readdirSync(path.join(plugin, 'bin'), { withFileTypes: true })
  .filter(entry => entry.isFile() && !entry.name.includes('.')).map(entry => entry.name).sort()
const { version } = JSON.parse(readFileSync(path.join(plugin, '.claude-plugin', 'plugin.json'), 'utf8'))

test('the standard suite runs native CLI, gate, MCP and verification tests', { skip: noGo }, () => {
  // ADR-113 counts a Go file through a named test. Batch the portable cases in
  // one invocation so the compiler and package loader can share their work.
  const names = [
    'TestStageRejectsIncompleteOrAmbiguousTrees', 'TestADRStatePartialAndQuoting', 'TestLandingPaths',
    'TestLandingRequiresAStablePass', 'TestFactsLockPath', 'TestCorpusProbeBatchReadiness', 'TestCorpusProbeDiff',
    'TestReviewCLIValidation', 'TestStatusCLICacheSeparatesCheckouts', 'TestStatusCLIReadings',
    'TestWorkNextSingleReadPerObservation', 'TestDecisionCorpusQueryBudget', 'TestWorkNextAcceptedOwnership',
    'TestWorkNextCarriesThePendingDecisionWithoutOfferingTheTask', 'TestHistoryChunks',
    'TestArchSymbolReachability', 'TestDebtMalformedAndBalancedTags', 'TestFailuresAndAdvice',
    'TestDebtReceiptIndexMatchesNumberPattern', 'TestDebtReceiptIndexScopeAndContainment',
    'TestRetireCanonicalBytesAndFirstReplacement', 'TestPythonSelectors', 'TestSpecNeverRunsWithoutExecutionMode',
    'TestCheckCLICommitJobOwnership', 'TestSpecOverrideRequiresNamedEvidence',
    'TestFlagLikePathCannotEnableAWrite', 'TestProposeRoutingClauses', 'TestStandaloneResolver', 'TestSyntax',
    'TestPlanAndInverse', 'TestWorktreeCLI', 'TestExcerptKeepsTabLayoutAndEscapesControls', 'TestForegroundReceipts',
    'TestCoreProfile', 'TestCoreProfileGuards', 'TestGateExitHelp', 'TestGateExitCases', 'TestEditHooksBOM', 'TestDebtArchiveLinkAliases',
    'TestDecisionStatusReadings', 'TestDecisionStatusFrontmatterFences', 'TestDecisionStatusPreservesNames',
    'TestContextAudit', 'TestContextAuditUncertain', 'TestContextAuditDeclarationBoundaries', 'TestContextIndex',
    'TestContextIndexScale', 'TestContextAuditIgnoresComments', 'TestContextAuditLooseList', 'TestContextAuditNeedsCatalogTable',
    'TestContextIndexUnreadableTask', 'TestContextReportsFromSubdirectory', 'TestReproduceCommittedClaim',
    'TestReproduceRefusesUncommittedOrStaleInput', 'TestReproduceRequiresCompleteRun', 'TestReproduceRequiresAnActualRun',
    'TestReproduceRefusesInvalidClaims', 'TestReproduceSeparatesOutputStreams', 'TestNodeEmptyScore',
    'TestGateCI', 'TestCheckCI', 'TestCheckCIUsage', 'TestCIRecordGates', 'TestCISpecEvidence', 'TestNextCompactTools',
    'TestStepDispatch', 'TestPreviewUsesReadinessAndShowsOnlyOneStep', 'TestPreviewNamesMissingOwner',
    'TestResumeAfterInterruption', 'TestResumeIsExplicit', 'TestResumePrefix', 'TestResumeRequiresProof',
    'TestGoResultsRequireCompletedNamedTests', 'TestGoCheckGroupsAndContains', 'TestGoCheckUsesActiveGoPackageFiles',
    'TestGoCheckInterleavedPackages', 'TestGoCheckStopsAtNestedCheckout',
    'TestCheckVerificationLatestAcceptance', 'TestLatestAcceptanceEligibility', 'TestLatestAcceptanceLazyFormat',
    'TestVerificationRows', 'TestFastPassingRunIsNotProofOfFabrication', 'TestLockInputsKeepLogContext',
    'TestRunnableAcceptanceCannotBecomeHuman', 'TestOrderedChecks', 'TestOrderedChecksStopAtFirstOutstandingStep',
    'TestReadProofMap', 'TestReadProofMapRefusesPartialPlans', 'TestLatestAcceptanceRequiredForHandoff',
    'TestInspectTaskKeepsOnlySelectedReadySource', 'TestLatestAcceptanceReadiness', 'TestLatestAcceptanceEvidence',
    'TestExamplesCannotChangeTaskEvidence',
  ]
  // The benchmark reads Unix rusage fields and builds only on these hosts.
  if (process.platform === 'linux' || process.platform === 'darwin') names.push('TestCorpusBenchmarkKeepsVerdicts', 'TestCorpusBenchmarkChecksNextModes')
  // POSIX toolchain stub and SIGTERM to one process.
  if (process.platform !== 'win32') names.push('TestSpecCollectorAndRunner', 'TestEditHooksInterrupted')
  // Creating symlinks can require extra privileges on Windows, where C: cannot be a literal directory either.
  if (process.platform !== 'win32') names.push('TestTaskAndCorpusMustShareCheckout', 'TestForeignDrivePrefixIsNotARepositoryPath')
  goTests(names, ['./cmd/...', './hooks/', './internal/...', 'adrlint/checks/io', 'adrlint/checks/task', 'adrlint/cli/adr', 'adrlint/next'])
})

test('every gate is built into qh and identifies the local plugin with an empty PATH', t => {
  const cwd = mkdtempSync(path.join(os.tmpdir(), 'qh native CLI '))
  t.after(() => remove(cwd))
  assert.ok(gates.includes('adr-lint') && gates.includes('qh-check') && gates.includes('qh-mcp'))
  for (const name of gates) {
    const reply = spawnSync(sourceCore(), [name, '--version'], {
      cwd, env: { ...process.env, PATH: cwd, CLAUDE_PLUGIN_ROOT: plugin }, encoding: 'utf8',
      timeout: 10_000, windowsHide: true,
    })
    assert.equal(reply.status, 0, name + ': ' + (reply.error ?? reply.stderr))
    assert.ok(reply.stdout.startsWith(name + ' ' + version + ' ('), reply.stdout)
    assert.equal(reply.stderr, '')
  }
})

test('native adr-lint finds adr-verify receipts under the state override and in the worktree', t => {
  const home = mkdtempSync(path.join(os.tmpdir(), 'qh receipt '))
  t.after(() => remove(home))
  const cwd = path.join(home, 'adopter')
  cpSync(path.join(plugin, '..', 'tests', 'fixtures', 'ok'), cwd, { recursive: true })
  const task = path.join(cwd, 'tasks', 'T1-fixture.md')
  const fence = ['```bash', 'if [[ $(< ADR-001-selftest.md) == *"## Decisiun"* ]]; then echo "1 failed in 0.01s"; exit 1; fi', 'echo "1 passed in 0.01s"', '```'].join('\n')
  writeFileSync(task, readFileSync(task, 'utf8').replace(/```bash\n[\s\S]*?```/, fence))
  appendFileSync(task, '\n## Mutation Log\n')
  const env = { ...process.env, HOME: home, USERPROFILE: home, CLAUDE_PLUGIN_ROOT: plugin,
    GIT_CONFIG_GLOBAL: path.join(home, 'gitconfig'), GIT_CONFIG_NOSYSTEM: '1',
    QUALITY_HARNESS_STATE_DIR: path.join(home, 'state') }
  cleanGitEnvironment(env)
  const run = (exe, args, expected = 0) => {
    const r = spawnSync(exe, args, { cwd, env, encoding: 'utf8', windowsHide: true, timeout: 60_000 })
    assert.equal(r.status, expected, [exe, ...args, r.error, r.stdout, r.stderr].join(' '))
    return r.stdout + r.stderr
  }
  run('git', ['init', '-q'])
  run('git', ['add', '.'])
  run('git', ['-c', 'user.name=QH', '-c', 'user.email=qh@example.invalid', 'commit', '-qm', 'init'])
  const qh = sourceCore()
  const lint = status => run(qh, ['adr-lint', 'ADR-001-selftest.md', 'tasks'], status)
  assert.match(run(qh, ['adr-verify', task, '--cwd', '.']), /WROTE this entry/)
  run(qh, ['adr-verify', task, '--cwd', '.', '--mutant', 'ADR-001-selftest.md', '--from', '## Decision', '--to', '## Decisiun', '--why', 'the fence notices the missing Decision heading'])
  assert.doesNotMatch(lint(0), /no adr-verify receipt/)
  const state = path.join(realpathSync.native(path.join(cwd, '.git')), 'quality-harness')
  const key = createHash('sha256').update(state).digest('hex').slice(0, 16)
  const receipt = readFileSync(path.join(env.QUALITY_HARNESS_STATE_DIR, key, 'receipts.jsonl'))
  env.QUALITY_HARNESS_STATE_DIR = path.join(home, 'other state')
  assert.match(lint(1), /no adr-verify receipt names it/)
  mkdirSync(state, { recursive: true })
  writeFileSync(path.join(state, 'receipts.jsonl'), receipt)
  assert.doesNotMatch(lint(0), /no adr-verify receipt/)
})

function fingerprint(dir) {
  const hash = createHash('sha256')
  for (const entry of readdirSync(dir, { recursive: true, withFileTypes: true })
      .filter(e => e.isFile()).map(e => path.join(e.parentPath, e.name)).sort()) {
    hash.update(path.relative(dir, entry) + '\0').update(readFileSync(entry))
  }
  return hash.digest('hex')
}

test('the native MCP server reads every tool without touching the project, index or diagnostic sinks', t => {
  const home = mkdtempSync(path.join(os.tmpdir(), 'qh MCP '))
  t.after(() => remove(home))
  const repo = path.join(home, 'adopter')
  const fixture = path.join(home, 'reference')
  const graph = path.join(home, 'graph')
  const fixtures = path.join(plugin, '..', 'tests', 'fixtures')
  cpSync(path.join(fixtures, 'corpora', 'php-multi-root'), repo, { recursive: true })
  cpSync(path.join(fixtures, 'ok'), fixture, { recursive: true })
  mkdirSync(graph)
  const env = { ...process.env, HOME: home, USERPROFILE: home, XDG_CACHE_HOME: home,
    CLAUDE_PLUGIN_ROOT: plugin, CLAUDE_PLUGIN_DATA: path.join(home, 'plugin-data'),
    GIT_CONFIG_GLOBAL: path.join(home, 'gitconfig'), GIT_CONFIG_NOSYSTEM: '1' }
  cleanGitEnvironment(env)
  const run = (cwd, command, args, input) => {
    const child = spawnSync(command, args, { cwd, env, input, encoding: 'utf8', windowsHide: true, timeout: 60_000 })
    assert.equal(child.status, 0, String(child.error ?? child.stdout) + child.stderr)
    return child.stdout
  }
  for (const dir of [repo, graph]) {
    run(dir, 'git', ['init', '-q'])
    run(dir, 'git', ['add', '-A'])
    run(dir, 'git', ['-c', 'user.name=QH', '-c', 'user.email=qh@example.invalid', 'commit', '-qm', 'init', '--allow-empty'])
  }
  const qh = sourceCore()
  run(graph, qh, ['adr', 'new', 'Shared work'])
  run(graph, qh, ['adr', 'task', 'add', 'ADR-1', 'One'])
  const adr = path.join(fixture, 'ADR-001-selftest.md')
  const requests = {
    qh_adr_lint: { adr, tasks_dir: path.join(fixture, 'tasks') },
    qh_adr_next: { path: path.join(repo, 'docs', 'adr'), all: true },
    qh_adr_debt: { dirs: [fixture] },
    qh_adr_judge: { adr },
    qh_arch_lint: { doc: path.join(fixture, 'architecture.md') },
    qh_adr_retire_check: { archive_readme: path.join(fixture, 'adr-archive', 'README.md') },
    qh_postmortem_verify: { files: [path.join(fixture, 'postmortem-selftest.md')] },
    qh_adr_context: { paths: [path.join(repo, 'tests', 'Feature', 'NoteTest.php')] },
    qh_orientation: { directory: repo },
    qh_adr_show: { repo: graph, node: 'ADR-1/T1' },
    qh_adr_state: { repo: graph },
    qh_adr_graph_conflicts: { repo: graph },
    qh_adr_graph_candidates: { repo: graph },
    qh_adr_index_status: { repo: graph },
  }
  Object.assign(env, {
    QH_ADR_LINT_INDEX: 'on', QH_ADR_LINT_INDEX_FILE: path.join(home, 'index'),
    QH_ADR_LINT_INDEX_DEBUG: path.join(home, 'debug'),
    QUALITY_HARNESS_TRACE_FILE: path.join(home, 'trace.jsonl'), QUALITY_HARNESS_TRACE_UNTIL: String(Date.now() + 120_000),
    QUALITY_HARNESS_TRACE_TRIAL: 'mcp-read', ADR_LINT_CPUPROFILE: path.join(home, 'profile'),
    ADR_LINT_TRACE: path.join(home, 'profile.trace'),
  })
  const before = fingerprint(home)
  const rpc = (id, method, params) => JSON.stringify({ jsonrpc: '2.0', id, method, params }) + '\n'
  const handle = request => JSON.parse(run(home, qh, ['qh-mcp'], request))
  const list = handle(rpc(1, 'tools/list')).result.tools
  assert.deepEqual(list.map(t => t.name).sort(), Object.keys(requests).sort())
  for (const tool of list) {
    assert.equal(tool.annotations.readOnlyHint, true)
    const name = tool.name
    const reply = handle(rpc(name, 'tools/call', { name, arguments: requests[name] }))
    assert.equal(reply.id, name)
    assert.equal(reply.error, undefined, name + ': ' + JSON.stringify(reply.error))
    assert.equal(reply.result.isError, false)
    const text = reply.result.content[0].text
    assert.match(text, / exit \d+\nread: /)
    if (name === 'qh_adr_next') assert.match(text, /ADR-002-a-note-needs-a-title\s+done\s+T1\b/)
    assert.equal(fingerprint(home), before, name + ' wrote to the test home or project')
  }
})

function cleanGitEnvironment(env) {
  for (const key of Object.keys(env)) {
    if (/^GIT_(?:DIR|WORK_TREE|COMMON_DIR|INDEX_FILE|OBJECT_DIRECTORY|ALTERNATE_OBJECT_DIRECTORIES|CONFIG_(?:KEY_\d+|VALUE_\d+|COUNT|PARAMETERS))$/.test(key)) delete env[key]
  }
}

function pathForInstall(home) {
  if (process.platform === 'win32') return process.env.PATH
  // Deliberately omit curl, node, python and package managers. Drop Go as
  // well before invoking the installed commands.
  const tools = path.join(home, 'tools')
  mkdirSync(tools)
  for (const name of ['go', 'git', 'sh', 'bash', 'uname', 'dirname', 'sha256sum', 'shasum']) {
    const found = spawnSync(testBash(), ['-c', 'type -P "$1"', 'bash', name], { encoding: 'utf8', timeout: 10_000 })
    if (found.status === 0) symlinkSync(found.stdout.trim(), path.join(tools, name))
  }
  return tools
}

test('the installed plugin runs its launchers, hooks, gate and MCP server offline without language runtimes', t => {
  const home = realpathSync(mkdtempSync(path.join(os.tmpdir(), 'qh native install ')))
  t.after(() => remove(home))
  const target = path.join(home, 'local copy')
  const tools = pathForInstall(home)
  const opts = { encoding: 'utf8', windowsHide: true, timeout: 180_000 }
  const conflict = spawnSync(testBash(), [path.join(path.dirname(plugin), 'go', 'install.sh').replaceAll('\\', '/'), '--core', '--full'], {
    ...opts, cwd: home,
  })
  assert.equal(conflict.status, 2, conflict.stderr)
  assert.match(conflict.stderr, /usage:/)
  assert.ok(!existsSync(path.join(home, '--full')))
  const install = () => spawnSync(testBash(), ['go/install.sh', '--full', target], {
    ...opts, cwd: path.dirname(plugin), env: { ...process.env, PATH: tools, CGO_ENABLED: '0' },
  })
  const build = install()
  assert.equal(build.status, 0, String(build.error ?? build.stdout) + build.stderr)
  const second = install()
  assert.notEqual(second.status, 0)
  assert.match(second.stderr, /choose a new destination/)
  if (process.platform !== 'win32') unlinkSync(path.join(tools, 'go'))

  const files = readdirSync(target, { recursive: true, withFileTypes: true })
    .filter(e => e.isFile()).map(e => path.relative(target, path.join(e.parentPath, e.name)).replaceAll('\\', '/'))
  assert.deepEqual(files.filter(name => /^(?:lib|node_modules)\/|\.(?:mjs|cjs|py|pyc)$|\/qh-fetch\.sh$/.test(name)), [])
  assert.deepEqual(files.filter(name => name.endsWith('.js') && !name.startsWith('workflows/')), [])
  const read = name => readFileSync(path.join(target, name), 'utf8')
  for (const name of files.filter(n => /^(?:bin|scripts|workflows|skills)\//.test(n))) {
    assert.doesNotMatch(read(name), /(?:^#!.*\b(?:node|python3?)\b|\bnode\s+["']?\$\{?CLAUDE_PLUGIN_ROOT|host-review\.mjs)/m, name)
  }
  for (const skill of ['codex-advise', 'codex-review', 'quality-policy', 'work']) {
    assert.match(read('skills/' + skill + '/SKILL.md'), /"\$\{CLAUDE_PLUGIN_ROOT\}\/bin\/qh" host-review --host codex .*--repo/)
  }
  assert.match(read('workflows/quality-cycle.js'), /"\$\{CLAUDE_PLUGIN_ROOT\}\/bin\/qh" host-review --host /)
  for (const name of ['qh', 'adr', ...gates]) {
    assert.ok(files.includes('bin/' + name), name)
    assert.match(read('bin/' + name + '.cmd'), /Get-FileHash/)
  }
  const cwd = path.join(home, 'project')
  mkdirSync(cwd)
  const env = { ...process.env, PATH: tools, HOME: home, USERPROFILE: home, TMPDIR: home, TEMP: home, TMP: home,
    GIT_CONFIG_GLOBAL: path.join(home, 'gitconfig'), GIT_CONFIG_NOSYSTEM: '1', CLAUDE_ENV_FILE: '',
    QUALITY_HARNESS_STATE_DIR: path.join(home, 'state'), QUALITY_HARNESS_LEASE_DIR: path.join(home, 'leases'),
    QUALITY_HARNESS_QH_FETCH: '', CLAUDE_PLUGIN_DATA: path.join(home, 'offline cache') }
  cleanGitEnvironment(env)
  for (const k of ['QH_PLUGIN_ROOT', 'CLAUDE_PLUGIN_ROOT', 'QUALITY_HARNESS_QH_BIN']) delete env[k]
  const run = (exe, args, input, status = 0) => {
    const r = spawnSync(exe, args, { ...opts, env, cwd, input, timeout: 60_000 })
    assert.equal(r.status, status, [exe, ...args, r.error, r.stdout, r.stderr].join(' '))
    return r
  }
  const cmd = (name, args, input, status) => run(testBash(), [path.join(target, name), ...args], input, status)
  const qh = (...args) => cmd('bin/qh', args).stdout
  assert.equal(qh('--version').trim(), 'qh version ' + version)
  assert.equal(realpathSync(qh('qh-root').trim()), target)
  env.QH_PLUGIN_ROOT = path.join(home, 'pre-migration')
  mkdirSync(path.join(env.QH_PLUGIN_ROOT, 'bin'), { recursive: true })
  assert.equal(realpathSync(qh('qh-root').trim()), target, 'a stale session pin cannot point skills at a plugin without bin/qh')
  delete env.QH_PLUGIN_ROOT
  assert.match(cmd('bin/adr-lint', ['--version']).stdout, /adr-lint \d+\./)
  const request = JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list' }) + '\n'
  assert.ok(JSON.parse(cmd('bin/qh-mcp', [], request).stdout).result.tools.some(t => t.name === 'qh_adr_next'))
  const windows = (name, args, input, status) =>
    run(process.env.ComSpec, ['/d', '/c', 'call', path.join(target, 'bin', name + '.cmd'), ...args], input, status)
  if (process.platform === 'win32') {
    assert.equal(windows('qh', ['--version']).stdout.trim(), 'qh version ' + version)
    assert.ok(JSON.parse(windows('qh-mcp', [], request).stdout).result.tools.some(t => t.name === 'qh_adr_next'))
  }
  const input = JSON.stringify({ cwd, session_id: 'offline', hook_event_name: 'PreToolUse', agent_type: 'qh-correctness-reviewer', tool_name: 'Write', tool_input: { file_path: path.join(cwd, 'x') } })
  const hook = cmd('scripts/qh-hook.sh', ['hook', 'PreToolUse'], input)
  assert.equal(JSON.parse(hook.stdout).hookSpecificOutput.permissionDecision, 'deny')
  for (const [file, contents] of [['bad.py', 'def f(:'], ['bad.mjs', 'export const = 1']]) {
    const p = path.join(home, file)
    writeFileSync(p, contents)
    const issue = cmd('scripts/post-edit-check.sh', ['Landing', p]).stdout
    assert.ok(issue.trim(), file)
    assert.doesNotMatch(issue, /UNRUN/)
  }
  const git = (...args) => run('git', ['-c', 'user.name=QH', '-c', 'user.email=qh@example.invalid', ...args])
  git('init', '-q')
  git('commit', '-qm', 'base', '--allow-empty')
  writeFileSync(path.join(cwd, 'ready'), 'ready')
  writeFileSync(path.join(cwd, '.quality-harness.json'), JSON.stringify({ check: 'test -s ready && printf "native-check\\n"' }))
  git('add', '.')
  git('commit', '-qm', 'tip')
  assert.match(qh('qh-check'), /native-check/)
  assert.match(qh('pre-merge-gate', cwd, 'HEAD', 'HEAD~1'), /pre-merge-gate: GREEN/)
  assert.equal(git('worktree', 'list', '--porcelain').stdout.match(/^worktree /gm).length, 1)
  unlinkSync(path.join(cwd, 'ready'))
  cmd('bin/qh-check', [], '', 1)
  const asset = files.find(f => /^native\/qh-[^/]+$/.test(f) && !f.endsWith('.sha256'))
  appendFileSync(path.join(target, asset), 'corrupt')
  assert.match(cmd('bin/qh', ['--version'], '', 1).stderr, /checksum differs/)
  if (process.platform === 'win32') {
    assert.match(windows('qh', ['--version'], '', 1).stderr, /checksum differs/)
  }
  unlinkSync(path.join(target, asset))
  assert.match(cmd('scripts/qh-hook.sh', ['hook', 'SessionStart'], '{}', 1).stderr, /reinstall/)
  assert.equal(existsSync(env.CLAUDE_PLUGIN_DATA), false)
})

test('the installed Go corpus probe binds both reader digests to the exact CI binary on import', t => {
  const home = mkdtempSync(path.join(os.tmpdir(), 'qh probe import '))
  t.after(() => remove(home))
  const env = { ...process.env, HOME: home, USERPROFILE: home, GIT_CONFIG_GLOBAL: path.join(home, 'gitconfig'),
    GIT_CONFIG_NOSYSTEM: '1', CLAUDE_ENV_FILE: '', CLAUDE_PLUGIN_ROOT: path.join(home, 'standalone') }
  cleanGitEnvironment(env)
  const source = path.join(home, 'maintainer')
  const corpus = path.join(home, 'project')
  const bundle = env.CLAUDE_PLUGIN_ROOT
  const run = (cwd, command, args) => {
    const child = spawnSync(command, args, { cwd, env, encoding: 'utf8', windowsHide: true, timeout: 60_000 })
    assert.equal(child.status, 0, String(child.error ?? child.stdout) + child.stderr)
    return child.stdout
  }
  for (const relative of ['core/hooks/cli_probe.go', 'plugin/.claude-plugin/plugin.json', 'plugin/scripts/native-provenance.mjs']) {
    mkdirSync(path.dirname(path.join(source, relative)), { recursive: true })
    cpSync(path.join(plugin, '..', relative), path.join(source, relative))
  }
  cpSync(path.join(plugin, '..', 'tests', 'fixtures', 'corpora', 'php-multi-root'), corpus, { recursive: true })
  for (const cwd of [source, corpus]) {
    run(cwd, 'git', ['init', '-q'])
    run(cwd, 'git', ['add', '-A'])
    run(cwd, 'git', ['-c', 'user.name=QH', '-c', 'user.email=qh@example.invalid', 'commit', '-qm', 'fixture'])
  }
  const asset = coreAsset(process.platform, process.arch)
  const exe = path.join(bundle, 'native', asset)
  mkdirSync(path.dirname(exe), { recursive: true })
  cpSync(sourceCore(), exe)
  cpSync(path.join(plugin, '.claude-plugin'), path.join(bundle, '.claude-plugin'), { recursive: true })
  writeFileSync(path.join(bundle, '.claude-plugin', 'bundle.json'), JSON.stringify({ schema: 'qh-plugin-bundle-v1', version }))
  const sha = createHash('sha256').update(readFileSync(exe)).digest('hex')
  const identity = { ...nativeSourceIdentity(source), run: '123' }
  assert.ok(identity.at, identity.reason)
  const manifest = coreManifest(identity, [[asset, sha]])
  const sums = path.join(bundle, 'native', 'SHA256SUMS.txt')
  const report = path.join(home, 'report.json')
  const probe = () => JSON.parse(run(corpus, exe, ['corpus-probe', '--json']))
  const attest = data => {
    writeFileSync(report, JSON.stringify(data))
    return JSON.parse(run(corpus, exe, ['corpus-probe', '--attest', 'local-fixture', report]))
  }
  assert.equal(attest(probe()).at, null, 'a private build has no CI identity')
  writeFileSync(sums, manifest)
  const observation = probe()
  assert.equal(observation.probe.native.look, 'ok')
  assert.equal(observation.probe.readers.git, null, 'there is no source checkout beside the executable')
  assert.equal(observation.probe.readers.bundled, true)
  const unknown = structuredClone(observation)
  delete unknown.probe.readers.bundled
  unknown.probe.readers.gitReason = 'failed to inspect the source checkout'
  assert.equal(attest(unknown).at, null)
  const att = attest(observation)
  assert.equal(att.at, identity.at, att.atReason)
  assert.equal(att.readers, sha)
  assert.equal(att.probeSha256, sha)
  const verify = (item, content = manifest) => check(JSON.stringify(item), source, {
    nativeManifest: () => ({ manifest: parseCoreManifest(content) }),
  })
  const imported = verify(att)
  assert.deepEqual(imported.attestation, att, JSON.stringify(imported))
  for (const bad of [{ readers: '0'.repeat(64) }, { probeSha256: '0'.repeat(64) },
    { native: undefined }, { platform: 'unknown' }, { go: {} }, { native: { ...att.native, sources: '0'.repeat(64) } }]) {
    assert.ok(verify({ ...att, ...bad }).refused, JSON.stringify(bad))
  }
  assert.ok(verify(att, manifest.replace(sha, 'a'.repeat(64))).refused)
  observation.probe.readers.moved = true
  assert.equal(attest(observation).at, null, 'changing the reader invalidates the run')
})

test('maintainer checks honor a native rerun that could not observe the tree', t => {
  const home = realpathSync(mkdtempSync(path.join(os.tmpdir(), 'qh rerun ')))
  t.after(() => remove(home))
  const cwd = path.join(home, 'adopter')
  mkdirSync(cwd)
  const native = sourceCore()
  const env = { ...process.env, HOME: home, USERPROFILE: home, CLAUDE_PLUGIN_ROOT: plugin, QUALITY_HARNESS_WAIT: '0',
    QUALITY_HARNESS_CHECK_AGAIN: '0', QUALITY_HARNESS_LEASE_DIR: path.join(home, 'leases'),
    QUALITY_HARNESS_STATE_DIR: path.join(home, 'state'), GIT_CONFIG_GLOBAL: path.join(home, 'gitconfig'), GIT_CONFIG_NOSYSTEM: '1' }
  cleanGitEnvironment(env)
  const run = (exe, args, expected = 0, overrides = {}) => {
    const r = spawnSync(exe, args, { cwd, env: { ...env, ...overrides }, encoding: 'utf8', windowsHide: true, timeout: 60_000 })
    assert.equal(r.status, expected, [exe, ...args, r.error, r.stdout, r.stderr].join(' '))
    return r
  }
  run('git', ['init', '-q'])
  writeFileSync(path.join(cwd, '.gitignore'), 'ready\n')
  const command = 'test -s ready && cat ready'
  writeFileSync(path.join(cwd, '.quality-harness.json'), JSON.stringify({ check: command, fastCheck: command }))
  run('git', ['add', '.'])
  run('git', ['-c', 'user.name=QH', '-c', 'user.email=qh@example.invalid', 'commit', '-qm', 'tip'])
  const tree = run('git', ['write-tree']).stdout.trim()
  const ready = path.join(cwd, 'ready')
  writeFileSync(ready, 'yes')
  run(native, ['qh-check'])
  run(native, ['qh-check', '--fast'])
  const landing = [path.join(plugin, 'scripts', 'qh-check.mjs')]
  const ledger = new URL('../plugin/scripts/check-ledger.mjs', import.meta.url)
  const fast = ['--input-type=module', '-e',
    `import { latestFastPass } from ${JSON.stringify(ledger.href)}; console.log(!!latestFastPass(process.cwd(), process.argv[1]))`, tree]
  assert.match(run(process.execPath, landing).stderr, /already passed/)
  assert.equal(run(process.execPath, fast).stdout.trim(), 'true')
  writeFileSync(ready, 'command still running')
  run(native, ['qh-check', '--fast'])
  assert.equal(run(process.execPath, fast).stdout.trim(), 'false', 'a background check did not finish')
  const missing = path.join(home, 'missing')
  const state = env.QUALITY_HARNESS_STATE_DIR
  const dir = path.join(state, readdirSync(state).find(name => existsSync(path.join(state, name, 'checks.jsonl'))))
  if (process.platform !== 'win32') {
    writeFileSync(ready, 'yes')
    run(native, ['qh-check', '--fast'])
    const sessions = path.join(dir, 'sessions')
    symlinkSync(missing, sessions)
    assert.equal(run(process.execPath, fast).stdout.trim(), 'false', 'a hidden session log may contain a veto')
    assert.doesNotMatch(run(native, ['qh-check']).stderr, /already passed/)
    unlinkSync(sessions)
  }
  for (const broken of [{ TMPDIR: missing, TEMP: missing, TMP: missing }, { GIT_DIR: missing }]) {
    writeFileSync(ready, 'yes')
    run(native, ['qh-check', '--again'])
    run(native, ['qh-check', '--fast'])
    unlinkSync(ready)
    run(native, ['qh-check', '--again'], 1, broken)
    run(native, ['qh-check', '--fast'], 1, broken)
    for (const file of ['checks.jsonl', 'fast-checks.jsonl']) {
      const rows = readFileSync(path.join(dir, file), 'utf8').trim().split('\n').map(line => JSON.parse(line))
      assert.equal(rows.at(-2).retracts, rows.at(-3).id)
      assert.equal(rows.at(-1).git, true)
      assert.equal(rows.at(-1).exit, 1)
    }
    assert.doesNotMatch(run(process.execPath, landing, 1).stderr, /already passed/)
    assert.equal(run(process.execPath, fast).stdout.trim(), 'false')
  }
  writeFileSync(ready, 'yes')
  run(native, ['qh-check', '--again'])
  unlinkSync(ready)
  run(native, ['qh-check'], 1, { GIT_DIR: missing })
  assert.doesNotMatch(run(native, ['qh-check'], 1).stderr, /already passed/)

  // A native write with an unknown fast count must also be recoverable
  // through the maintainer CLI, but only on the fresh check that saw it.
  run('git', ['config', 'user.name', 'QH'])
  run('git', ['config', 'user.email', 'qh@example.invalid'])
  const log = path.join(dir, 'sessions', 'recovery.jsonl')
  mkdirSync(path.dirname(log), { recursive: true })
  const unknown = JSON.stringify({ event: 'file.written', observable: false, path: ready, fastSeen: null, at: '2021-01-01T00:00:00Z' }) + '\n'
  writeFileSync(log, unknown)
  writeFileSync(ready, unknown)
  const fastCheck = 'test -s ready && if test -n "$QH_REPLAY"; then cat ready >> "$QH_REPLAY"; fi'
  writeFileSync(path.join(cwd, '.quality-harness.json'), JSON.stringify({ check: command, fastCheck }))
  run('git', ['add', '.'])
  const commit = [...landing, '--commit', '-m', 'checked']
  const refused = run(process.execPath, commit, 1, { QH_REPLAY: log.replaceAll('\\', '/') })
  assert.match(refused.stderr, /ledger did not certify/)
  assert.equal(readFileSync(log, 'utf8'), unknown + unknown)
  run(process.execPath, commit, 0, { QH_REPLAY: '' })
  const committedTree = run('git', ['rev-parse', 'HEAD^{tree}']).stdout.trim()
  assert.equal(run(process.execPath, [...fast.slice(0, -1), committedTree]).stdout.trim(), 'false', 'the proof was for one check only')
})
