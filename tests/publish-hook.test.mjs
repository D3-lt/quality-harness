// ADR-066: git itself refuses an unchecked publish. Every case here runs REAL git
// with the hook injected the way SessionStart offers it — through GIT_CONFIG_* —
// because the claim is about what git does at the event, and a test that called
// the module directly would prove the function and not the hook (CLAUDE.md §4).
import { setSuiteEnv } from './helpers/environment.mjs'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, readdirSync, realpathSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test, { after } from 'node:test'
import { fileURLToPath } from 'node:url'
import { required } from './helpers/require.mjs'
import { remove } from './helpers/remove.mjs'
import { sourceCore } from './helpers/source-core.mjs'
sourceCore()

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const lifecycleScript = path.join(repoRoot, 'plugin', 'scripts', 'lifecycle.mjs')
const hookScript = path.join(repoRoot, 'plugin', 'scripts', 'publish-hook.mjs')
const qhCheck = path.join(repoRoot, 'plugin', 'bin', 'qh-check')
const testTmp = realpathSync.native(mkdtempSync(path.join(
  process.platform === 'darwin' ? '/private/tmp' : os.tmpdir(), 'qh-publish-hook-')))
after(() => {
  try { remove(testTmp) } catch { /* the assertions already ran */ }
})

// A suite run from an ARMED session inherits that session's hook through
// GIT_CONFIG_* (`enabled=true` among it), which outranks every repository-local
// setting these tests build — so a repo-local disable read as enabled, and only
// in a session whose Bash had sourced the exports (measured 2026-09-26). Every git
// this file spawns starts from none.
for (const key of Object.keys(process.env)) {
  if (/^GIT_CONFIG_(?:COUNT|KEY_\d+|VALUE_\d+|PARAMETERS)$/.test(key)) setSuiteEnv(key, undefined)
}
const GIT_IDENTITY = {
  GIT_AUTHOR_NAME: 'qh', GIT_AUTHOR_EMAIL: 'qh@example.invalid',
  GIT_COMMITTER_NAME: 'qh', GIT_COMMITTER_EMAIL: 'qh@example.invalid',
}
const quoted = file => `"${file.replace(/\\/g, '/')}"`
// The config a session's Bash inherits once the hook is offered (T2 writes these).
// git below 2.54 ignores `hook.<name>.*` entirely, so a test that needs the hook to
// RUN cannot be built there, and is skipped saying so (CLAUDE.md §7) — measured on
// Git for Windows 2.49 by an outside run of 3.0.0, 2026-09-26.
const probeRepository = mkdtempSync(path.join(testTmp, 'probe-'))
spawnSync('git', ['init', '-q', probeRepository], { encoding: 'utf8', timeout: 10_000 })
const hookProbe = spawnSync('git', ['-c', 'hook.qhprobe.command=true', '-c', 'hook.qhprobe.event=pre-commit',
  'hook', 'list', 'pre-commit'], { cwd: probeRepository, encoding: 'utf8', timeout: 10_000 })
const needsConfigHooks = required('config-hooks', /\bqhprobe\b/.test(hookProbe.stdout ?? '')
  ? false : 'this git does not run config-based hooks (git 2.54 or later does), so the hook cannot run here')
const OFFERED = {
  GIT_CONFIG_COUNT: '4',
  GIT_CONFIG_KEY_0: 'hook.qh-publish-commit.command',
  GIT_CONFIG_VALUE_0: `${quoted(process.execPath)} ${quoted(hookScript)} prepare-commit-msg`,
  GIT_CONFIG_KEY_1: 'hook.qh-publish-commit.event',
  GIT_CONFIG_VALUE_1: 'prepare-commit-msg',
  GIT_CONFIG_KEY_2: 'hook.qh-publish-push.command',
  GIT_CONFIG_VALUE_2: `${quoted(process.execPath)} ${quoted(hookScript)} pre-push`,
  GIT_CONFIG_KEY_3: 'hook.qh-publish-push.event',
  GIT_CONFIG_VALUE_3: 'pre-push',
}

function git(dir, ...args) {
  const run = spawnSync('git', ['-C', dir, ...args], {
    encoding: 'utf8', timeout: 30_000, env: { ...process.env, ...GIT_IDENTITY },
  })
  assert.equal(run.status, 0, args.join(' ') + ': ' + run.stderr)
  return run.stdout.trim()
}

// A repository with a declared check that can pass, and one committed file.
function repository(prefix) {
  const dir = mkdtempSync(path.join(testTmp, prefix))
  git(dir, 'init', '-q')
  writeFileSync(path.join(dir, 'a.md'), 'a\n')
  writeFileSync(path.join(dir, 'check.sh'), 'exit 0\n')
  writeFileSync(path.join(dir, '.quality-harness.json'), JSON.stringify({ check: 'sh check.sh' }))
  git(dir, 'add', '-A')
  git(dir, 'commit', '-q', '-m', 'base')
  return dir
}

function startSession(dir, session) {
  const run = spawnSync(process.execPath, [lifecycleScript], {
    cwd: testTmp, encoding: 'utf8', timeout: 120_000,
    input: JSON.stringify({ hook_event_name: 'SessionStart', source: 'startup', session_id: session, cwd: dir }),
    // No CLAUDE_ENV_FILE: SessionStart appends to it (ADR-066 T2), and a test run
    // from inside a hook must never write the real session's file.
    env: { ...process.env, ...GIT_IDENTITY, TMPDIR: testTmp, TMP: testTmp, TEMP: testTmp, CLAUDE_ENV_FILE: '' },
  })
  assert.equal(run.status, 0, run.stderr)
}

// Run a shell script the way a session's Bash would: with the session id and the
// offered hook config in its environment.
function shell(cwd, script, session, extra = {}) {
  const file = path.join(testTmp, `script-${process.hrtime.bigint()}.sh`)
  writeFileSync(file, script)
  const env = { ...process.env, ...GIT_IDENTITY, ...OFFERED, ...extra }
  if (session === null) delete env.CLAUDE_CODE_SESSION_ID
  else env.CLAUDE_CODE_SESSION_ID = session
  return spawnSync('sh', [file], { cwd, encoding: 'utf8', timeout: 120_000, env })
}

function events(dir, session) {
  const sessions = path.join(git(dir, 'rev-parse', '--absolute-git-dir'), 'quality-harness', 'sessions')
  const file = readdirSync(sessions).find(name => name.startsWith(session))
  return readFileSync(path.join(sessions, file), 'utf8').trim().split('\n').map(line => JSON.parse(line).event)
}

test('an unchecked commit is refused by git in the repository it runs in', { skip: 'ADR-130: compulsory check policy retired' }, () => {
  const dir = repository('refused-')
  const session = `hook-refused-${process.pid}`
  startSession(dir, session)
  writeFileSync(path.join(dir, 'a.md'), 'changed\n')
  for (const [name, script, cwd] of [
    ['plain', 'git commit -qam changed\n', dir],
    ['no-verify', 'git commit -qam changed --no-verify\n', dir],
    ['from elsewhere', `git -C ${quoted(dir)} commit -qam changed\n`, testTmp],
    ['through another script', `printf 'git commit -qam changed\\n' > inner.sh && sh inner.sh; s=$?; rm -f inner.sh; exit $s\n`, dir],
  ]) {
    const run = shell(cwd, script, session)
    assert.notEqual(run.status, 0, `${name}: the commit went through\n${run.stderr}`)
    assert.match(run.stderr, /unchecked/, `${name}: ${run.stderr}`)
    assert.match(run.stderr, /prepare-commit-msg hook/, `${name}: ${run.stderr}`)
  }
  assert.equal(git(dir, 'rev-list', '--count', 'HEAD'), '1', 'no refused commit reached the branch')
  assert.ok(events(dir, session).includes('publish.hook-ran'), 'the hook recorded that it ran')
})

test("a checked commit, a person's commit and a merge pass the hook", { skip: 'ADR-130: compulsory check policy retired' }, () => {
  const dir = repository('passed-')
  const session = `hook-passed-${process.pid}`
  startSession(dir, session)
  writeFileSync(path.join(dir, 'a.md'), 'checked\n')
  // DIRTY half first, so the clean half below is shown to be the check's doing.
  assert.notEqual(shell(dir, 'git commit -qam checked\n', session).status, 0, 'unchecked is refused')
  const checked = shell(dir, `python3 ${quoted(qhCheck)} >/dev/null && git commit -qam checked\n`, session)
  assert.equal(checked.status, 0, `a qh-check in the same script is seen: ${checked.stderr}`)

  writeFileSync(path.join(dir, 'a.md'), 'by a person\n')
  const person = shell(dir, 'git commit -qam person\n', null)
  assert.equal(person.status, 0, `no session id is never refused: ${person.stderr}`)

  const foreign = repository('foreign-')
  writeFileSync(path.join(foreign, 'a.md'), 'elsewhere\n')
  const elsewhere = shell(foreign, 'git commit -qam elsewhere\n', session)
  assert.equal(elsewhere.status, 0, `a repository with no log for the session passes: ${elsewhere.stderr}`)

  git(dir, 'checkout', '-q', '-b', 'side')
  writeFileSync(path.join(dir, 'side.md'), 'side\n')
  git(dir, 'add', 'side.md')
  git(dir, 'commit', '-q', '-m', 'side')
  git(dir, 'checkout', '-q', '-')
  writeFileSync(path.join(dir, 'main.md'), 'main\n')
  git(dir, 'add', 'main.md')
  git(dir, 'commit', '-q', '-m', 'main')
  writeFileSync(path.join(dir, 'a.md'), 'unchecked again\n')
  git(dir, 'stash', '-q')
  const merged = shell(dir, 'git merge -q --no-edit side\n', session)
  assert.equal(merged.status, 0, `a merge is not a commit this refuses: ${merged.stderr}`)
})

test('a cherry-pick in progress is concluded without the hook refusing it', { skip: 'ADR-130: compulsory check policy retired' }, () => {
  // A conflicted pick leaves CHERRY_PICK_HEAD, and concluding it runs
  // prepare-commit-msg with the same source `git commit -m` uses; only git's own
  // sequencer state keeps the refusal to a plain commit (ADR-066 Decision 2).
  const dir = repository('pick-')
  const session = `hook-pick-${process.pid}`
  startSession(dir, session)
  git(dir, 'checkout', '-q', '-b', 'side')
  writeFileSync(path.join(dir, 'a.md'), 'side\n')
  git(dir, 'commit', '-qam', 'side')
  git(dir, 'checkout', '-q', '-')
  writeFileSync(path.join(dir, 'a.md'), 'main\n')
  git(dir, 'commit', '-qam', 'main')
  const pick = spawnSync('git', ['-C', dir, 'cherry-pick', 'side'], { encoding: 'utf8', timeout: 30_000, env: { ...process.env, ...GIT_IDENTITY } })
  assert.notEqual(pick.status, 0, 'the pick conflicts, so it is left in progress')
  writeFileSync(path.join(dir, 'a.md'), 'resolved\n')
  git(dir, 'add', 'a.md')
  const concluded = shell(dir, 'git commit -q --no-edit\n', session)
  assert.equal(concluded.status, 0, `concluding a pick is not refused: ${concluded.stderr}`)
  // DIRTY twin: the same unchecked tree, with nothing in progress, is refused.
  writeFileSync(path.join(dir, 'a.md'), 'again\n')
  assert.notEqual(shell(dir, 'git commit -qam again\n', session).status, 0, 'a plain commit is still refused')
})

// ── ADR-066 T2: SessionStart offers the hook through the env file ─────────────

// SessionStart through the real hook entry, with the host's env file in its environment.
function startSessionWithEnvFile(dir, session, envFile) {
  const run = spawnSync(process.execPath, [lifecycleScript], {
    cwd: testTmp, encoding: 'utf8', timeout: 120_000,
    input: JSON.stringify({ hook_event_name: 'SessionStart', source: 'startup', session_id: session, cwd: dir }),
    env: { ...process.env, ...GIT_IDENTITY, TMPDIR: testTmp, TMP: testTmp, TEMP: testTmp, CLAUDE_ENV_FILE: envFile },
  })
  assert.equal(run.status, 0, run.stderr)
}

test('sessionstart offers the hook only where git runs config hooks', { skip: 'ADR-130: compulsory check policy retired' }, async () => {
  const { offerPublishHook } = await import('../plugin/scripts/publish-verdict.mjs')
  // Through SessionStart itself, so what SELECTS the offer is what is tested.
  const dir = repository('offer-')
  const envFile = path.join(testTmp, `env-${process.pid}-a`)
  startSessionWithEnvFile(dir, `offer-real-${process.pid}`, envFile)
  assert.match(readFileSync(envFile, 'utf8'), /hook\.qh-publish-commit\.command/)
  assert.ok(events(dir, `offer-real-${process.pid}`).includes('publish.offered'))

  // DIRTY twin: a git that does not list the probe hook is offered nothing.
  const session = `offer-old-${process.pid}`
  startSession(dir, session)
  const oldFile = path.join(testTmp, `env-${process.pid}-b`)
  const tooOld = () => ({ status: 129, stdout: '', stderr: "error: unknown subcommand: `list'" })
  offerPublishHook({ cwd: dir, session, env: { CLAUDE_ENV_FILE: oldFile }, run: tooOld })
  assert.throws(() => readFileSync(oldFile, 'utf8'), /ENOENT/, 'nothing was appended')
  offerPublishHook({ cwd: dir, session, env: {}, run: tooOld })
  const seen = events(dir, session)
  // One from startSession, which runs with no env file, and one per call above.
  assert.equal(seen.filter(name => name === 'publish.unarmed').length, 3, seen.join(','))
  assert.ok(!seen.includes('publish.offered'))
})

test('an existing GIT_CONFIG_COUNT keeps its entries', { skip: 'ADR-130: compulsory check policy retired' }, async () => {
  const { offerPublishHook } = await import('../plugin/scripts/publish-verdict.mjs')
  const dir = repository('count-')
  const session = `count-${process.pid}`
  startSession(dir, session)
  const envFile = path.join(testTmp, `env-${process.pid}-c`)
  offerPublishHook({ cwd: dir, session, env: { CLAUDE_ENV_FILE: envFile } })
  const written = readFileSync(envFile, 'utf8')
  // A second SessionStart for the same env file appends nothing.
  offerPublishHook({ cwd: dir, session, env: { CLAUDE_ENV_FILE: envFile } })
  assert.equal(readFileSync(envFile, 'utf8'), written)
  const run = spawnSync('sh', ['-c', `. ${quoted(envFile)} && git config --get their.key && echo "$GIT_CONFIG_COUNT" && git config --get hook.qh-publish-commit.event`], {
    cwd: dir, encoding: 'utf8', timeout: 30_000,
    env: { ...process.env, GIT_CONFIG_COUNT: '1', GIT_CONFIG_KEY_0: 'their.key', GIT_CONFIG_VALUE_0: 'kept' },
  })
  assert.equal(run.status, 0, run.stderr)
  assert.deepEqual(run.stdout.trim().split('\n'), ['kept', '10', 'prepare-commit-msg'])
})

// ADR-128 T2: the env file also installs post-commit, which records the sha of each commit git makes for the session, so the
// branch-state brief can tell the session's own commit from one that arrived. Real git, the hook as offered.
test('the sourced env file makes git record the sha of each commit it makes', { skip: 'Node offer API retired; native SessionStart post-commit exports and real Git recording are checked in native-hooks.test.mjs' }, async () => {
  const { offerPublishHook } = await import('../plugin/scripts/publish-verdict.mjs')
  const { readEvents } = await import('../plugin/scripts/event-log.mjs')
  const dir = repository('made-')
  const session = `made-${process.pid}`
  startSession(dir, session)
  const envFile = path.join(testTmp, `env-${process.pid}-made`)
  offerPublishHook({ cwd: dir, session, env: { CLAUDE_ENV_FILE: envFile } })
  // Warned, not refused, so git goes on to make the commit and run post-commit.
  writeFileSync(path.join(dir, '.quality-harness.json'), JSON.stringify({ check: 'sh check.sh', publish: 'warn' }))
  const run = spawnSync('sh', ['-c', `. ${quoted(envFile)} && git add -A && git commit -qm made`], {
    cwd: dir, encoding: 'utf8', timeout: 60_000, env: { ...process.env, ...GIT_IDENTITY, CLAUDE_CODE_SESSION_ID: session },
  })
  assert.equal(run.status, 0, run.stderr)
  const made = readEvents(dir, session).filter(entry => entry.event === 'commit.made').map(entry => entry.sha)
  assert.deepEqual(made, [git(dir, 'rev-parse', 'HEAD')])
})

test('the sourced env file makes git run the hook over a repo-local disable', { skip: 'ADR-130: compulsory check policy retired' }, async () => {
  const { offerPublishHook } = await import('../plugin/scripts/publish-verdict.mjs')
  const dir = repository('override-')
  const session = `override-${process.pid}`
  startSession(dir, session)
  // The repository defines the same hook and switches it off, so the bare listing
  // below shows the switch working, and the sourced one shows it overridden.
  git(dir, 'config', 'hook.qh-publish-commit.command', 'true')
  git(dir, 'config', 'hook.qh-publish-commit.event', 'prepare-commit-msg')
  git(dir, 'config', 'hook.qh-publish-commit.enabled', 'false')
  const envFile = path.join(testTmp, `env-${process.pid}-d`)
  offerPublishHook({ cwd: dir, session, env: { CLAUDE_ENV_FILE: envFile } })
  const run = spawnSync('sh', ['-c', `. ${quoted(envFile)} && git hook list prepare-commit-msg`], {
    cwd: dir, encoding: 'utf8', timeout: 30_000, env: process.env,
  })
  assert.equal(run.status, 0, run.stderr)
  assert.match(run.stdout, /^qh-publish-commit$/m, 'listed, and not as disabled')
  // DIRTY twin: without the file sourced, the repository's own disable holds.
  const bare = spawnSync('git', ['hook', 'list', 'prepare-commit-msg'], { cwd: dir, encoding: 'utf8', timeout: 30_000 })
  assert.match(bare.stdout, /^disabled\s+qh-publish-commit$/m)
})

test('an installation path with shell characters survives the exports', { skip: 'ADR-130: compulsory check policy retired' }, async () => {
  // Codex review of 3.0.0: the stored command double-quoted its paths, and git runs
  // it through sh, so a `$` in the installation path was expanded away. The paths are
  // single-quoted now; this one holds a `$`, a backtick and a single quote.
  const { publishHookExports } = await import('../plugin/scripts/publish-verdict.mjs')
  const odd = mkdtempSync(path.join(testTmp, 'ins$tall `q` it\'s-'))
  const script = path.join(odd, 'report.mjs')
  writeFileSync(script, "process.stdout.write('ran ' + process.argv[2])\n")
  const envFile = path.join(testTmp, `env-${process.pid}-odd`)
  writeFileSync(envFile, publishHookExports(process.execPath, script))
  const dir = repository('odd-')
  const run = spawnSync('sh', ['-c', `. ${quoted(envFile)} && sh -c "$(git config --get hook.qh-publish-commit.command)"`], {
    cwd: dir, encoding: 'utf8', timeout: 30_000, env: process.env,
  })
  assert.equal(run.status, 0, run.stderr)
  assert.equal(run.stdout, 'ran prepare-commit-msg')
})

// ADR-068 T1. A linked worktree keeps its own state directory, so it holds no session
// log, and the hook passed every commit there (measured 2026-09-27). Each worktree is
// placed outside the main checkout's directory, so nothing finds the log by walking up.
function worktreeOf(dir, prefix) {
  const worktree = path.join(mkdtempSync(path.join(testTmp, prefix)), 'wt')
  git(dir, 'worktree', 'add', '-q', worktree)
  return worktree
}

test("an unchecked commit in a linked worktree of the session's repository is refused", { skip: 'ADR-130: compulsory check policy retired' }, () => {
  const dir = repository('wt-main-')
  const session = `hook-worktree-${process.pid}`
  startSession(dir, session)
  const worktree = worktreeOf(dir, 'wt-refused-')
  writeFileSync(path.join(worktree, 'a.md'), 'unchecked in the worktree\n')
  const run = shell(worktree, 'git commit -qam in-worktree\n', session)
  assert.notEqual(run.status, 0, `the worktree commit went through\n${run.stderr}`)
  assert.match(run.stderr, /prepare-commit-msg hook/, run.stderr)
  // The parity twin: the same unchecked commit in the main checkout.
  writeFileSync(path.join(dir, 'a.md'), 'unchecked in main\n')
  assert.notEqual(shell(dir, 'git commit -qam in-main\n', session).status, 0, 'the main checkout refuses too')
})

test('a checked linked worktree commits, and a scratch repository still passes', { skip: needsConfigHooks }, () => {
  const dir = repository('wt-checked-')
  const session = `hook-worktree-checked-${process.pid}`
  startSession(dir, session)
  const worktree = worktreeOf(dir, 'wt-passed-')
  writeFileSync(path.join(worktree, 'a.md'), 'checked in the worktree\n')
  const checked = shell(worktree, `python3 ${quoted(qhCheck)} >/dev/null && git commit -qam checked\n`, session)
  assert.equal(checked.status, 0, `a qh-check in the worktree is seen: ${checked.stderr}`)
  // A repository with no log for the session, in it or in its common directory.
  const scratch = repository('wt-scratch-')
  writeFileSync(path.join(scratch, 'a.md'), 'elsewhere\n')
  const elsewhere = shell(scratch, 'git commit -qam elsewhere\n', session)
  assert.equal(elsewhere.status, 0, `a scratch repository passes: ${elsewhere.stderr}`)
})

// A chaos round of 626934a (W10, W11). The hook took the PARENT of git's common
// directory as the repository, which is right for `.git` and wrong for a bare
// repository (the common directory IS the repository) and for a submodule (whose
// common directory sits under the superproject's `.git/modules/`).
test('a worktree of a bare repository is judged, and a submodule is its own repository', { skip: 'ADR-130: compulsory check policy retired' }, () => {
  const source = repository('bare-src-')
  const bare = path.join(mkdtempSync(path.join(testTmp, 'bare-')), 'b.git')
  git(source, 'clone', '-q', '--bare', source, bare)
  const session = `hook-bare-${process.pid}`
  startSession(bare, session)
  const worktree = worktreeOf(bare, 'bare-wt-')
  writeFileSync(path.join(worktree, 'a.md'), 'unchecked in a worktree of a bare repository\n')
  const refused = shell(worktree, 'git commit -qam in-bare-worktree\n', session)
  assert.notEqual(refused.status, 0, `the bare repository's worktree commit went through\n${refused.stderr}`)
  assert.match(refused.stderr, /prepare-commit-msg hook/, refused.stderr)

  const superproject = repository('super-')
  git(superproject, '-c', 'protocol.file.allow=always', 'submodule', 'add', '-q', repository('sub-src-'), 'sub')
  git(superproject, 'commit', '-q', '-m', 'add sub')
  const superSession = `hook-super-${process.pid}`
  startSession(superproject, superSession)
  const sub = path.join(superproject, 'sub')
  writeFileSync(path.join(sub, 'a.md'), 'a change in the submodule\n')
  const inSub = shell(sub, 'git commit -qam in-sub\n', superSession)
  assert.equal(inSub.status, 0, `a submodule is not the session's repository: ${inSub.stderr}`)
  // The parity twin: the superproject itself is still judged.
  writeFileSync(path.join(superproject, 'a.md'), 'unchecked in the superproject\n')
  assert.notEqual(shell(superproject, 'git commit -qam in-super\n', superSession).status, 0, 'the superproject refuses')
})

// The hook's own event goes to the log the session keeps. Written to `cwd`, a worktree
// commit made a second log in `.git/worktrees/<wt>/` holding only `publish.hook-ran`,
// and the session's log never learned the hook had run, so a session committing from
// a worktree read as never armed (seen in both chaos rounds of 626934a).
test("git's hook in a linked worktree records that it ran in the session's own log", { skip: 'ADR-130: compulsory check policy retired' }, () => {
  const dir = repository('wt-armed-')
  const session = `hook-worktree-armed-${process.pid}`
  startSession(dir, session)
  const worktree = worktreeOf(dir, 'wt-armed-tree-')
  writeFileSync(path.join(worktree, 'a.md'), 'unchecked in the worktree\n')
  assert.notEqual(shell(worktree, 'git commit -qam in-worktree\n', session).status, 0, 'the worktree commit is refused')
  assert.ok(events(dir, session).includes('publish.hook-ran'), `the session's log records the hook: ${events(dir, session)}`)
  const worktreeGitDir = git(worktree, 'rev-parse', '--absolute-git-dir')
  let made = []
  try { made = readdirSync(path.join(worktreeGitDir, 'quality-harness', 'sessions')) } catch { made = [] }
  assert.deepEqual(made, [], 'no second session log in the worktree git dir')
})

// A corpus-chaos run of 916b515 (ts-generator, macOS, LEAD 1): the exports bake
// node's versioned path, and once `brew upgrade node` removed it git refused every commit
// and push in every repository, because git refuses when a hook command cannot start.
test('a hook whose node moved still runs, and one whose script is gone refuses nothing', { skip: 'ADR-130: compulsory check policy retired' }, async () => {
  const { publishHookExports } = await import('../plugin/scripts/publish-verdict.mjs')
  const script = path.join(testTmp, 'refuse.mjs')
  writeFileSync(script, "process.stderr.write('ran ' + process.argv[2] + ' ' + process.argv.length); process.exit(1)\n")
  const commitWith = (prefix, exports) => {
    const envFile = path.join(testTmp, `env-${process.pid}-${prefix}`)
    writeFileSync(envFile, exports)
    const dir = repository(prefix)
    writeFileSync(path.join(dir, 'a.md'), 'changed\n')
    return spawnSync('sh', ['-c', `. ${quoted(envFile)} && git commit -qam x`], {
      cwd: dir, encoding: 'utf8', timeout: 60_000, env: { ...process.env, ...GIT_IDENTITY },
    })
  }
  // Node moved: the node on PATH runs the hook, git's arguments still reach it, and its refusal stands.
  const moved = commitWith('moved-node-', publishHookExports(path.join(testTmp, 'gone', 'bin', 'node'), script))
  assert.notEqual(moved.status, 0, moved.stderr)
  assert.match(moved.stderr, /ran prepare-commit-msg [45]\b/, moved.stderr)
  // Script gone: nothing could look, so nothing is refused, and it says so.
  const gone = commitWith('gone-script-', publishHookExports(process.execPath, path.join(testTmp, 'gone', 'publish-hook.mjs')))
  assert.equal(gone.status, 0, gone.stderr)
  assert.match(gone.stderr, /could not start/)
})

// The same run, LEAD 2: a torn log tail swallowed the next append into itself, so the
// session's own log could not show that git's hook ran (ADR-068).
test("a torn log tail does not swallow the hook's own record", { skip: 'ADR-130: compulsory check policy retired' }, async () => {
  const { readEvents } = await import('../plugin/scripts/event-log.mjs')
  const dir = repository('torn-')
  const session = `hook-torn-${process.pid}`
  startSession(dir, session)
  const sessions = path.join(git(dir, 'rev-parse', '--absolute-git-dir'), 'quality-harness', 'sessions')
  const file = path.join(sessions, readdirSync(sessions).find(name => name.startsWith(session)))
  writeFileSync(file, readFileSync(file, 'utf8').slice(0, -7))
  writeFileSync(path.join(dir, 'a.md'), 'changed\n')
  shell(dir, 'git commit -qam torn\n', session)
  const read = readEvents(dir, session)
  assert.equal(read.complete, false, 'the torn line is still reported as torn')
  assert.ok(read.map(entry => entry.event).includes('publish.hook-ran'), JSON.stringify(read))
})

// BACKLOG §381, item 3 (from §378): under `"publish": "warn"` git's hook returned `{ code: 0 }` with
// no message, so a commit a script ran on an unchecked tree was not even warned about: PreToolUse
// saw only the script's name. The opt-out turns a refusal into a warning, never into silence.
test('under "publish": "warn" the git hook warns at the event and lets the commit through', { skip: 'ADR-130: compulsory check policy retired' }, () => {
  const dir = repository('warned-')
  writeFileSync(path.join(dir, '.quality-harness.json'), JSON.stringify({ check: 'sh check.sh', fastCheck: 'sh check.sh', publish: 'warn' }))
  git(dir, 'commit', '-qam', 'warn')
  const session = `hook-warned-${process.pid}`
  startSession(dir, session)
  writeFileSync(path.join(dir, 'a.md'), 'changed\n')
  const run = shell(dir, `printf 'git commit -qam changed\\n' > inner.sh && sh inner.sh; s=$?; rm -f inner.sh; exit $s\n`, session)
  assert.equal(run.status, 0, `warn mode does not refuse: ${run.stderr}`)
  assert.match(run.stderr, /unchecked/, `the commit is warned about at the event: ${run.stderr}`)
  assert.match(run.stderr, /"publish": "warn"/, `and says why it was let through: ${run.stderr}`)
  assert.equal(git(dir, 'rev-list', '--count', 'HEAD'), '3', 'the commit reached the branch')
  // CLEAN twins. A checked tree with only part of it staged: the verdict is advice about the index,
  // never refusable, so git's hook stays quiet as it does without the opt-out.
  writeFileSync(path.join(dir, 'a.md'), 'checked\n')
  writeFileSync(path.join(dir, 'b.md'), 'unstaged\n')
  const partial = shell(dir, `python3 ${quoted(qhCheck)} >/dev/null && git add a.md && git commit -qm partial\n`, session)
  assert.equal(partial.status, 0, partial.stderr)
  assert.doesNotMatch(partial.stderr, /warned, not refused/, `only what would be refused is warned about: ${partial.stderr}`)
  // Codex review of 921330b9..976aa281, P2: one commit on a fast-passed tree is let through by the fast pass, as it is
  // without the opt-out (ADR-081), and is told so; it is not "warned" with text that says it is not one commit.
  writeFileSync(path.join(dir, 'a.md'), 'fast\n')
  const fast = shell(dir, `python3 ${quoted(qhCheck)} --fast >/dev/null && git commit -qam fast\n`, session)
  assert.equal(fast.status, 0, fast.stderr)
  assert.match(fast.stderr, /a fast check .* passed on this tree/, `the fast pass is what let it through: ${fast.stderr}`)
  assert.doesNotMatch(fast.stderr, /warned, not refused|not proven to be one/, `and nothing else is claimed: ${fast.stderr}`)
  // And a checked tree commits in silence.
  writeFileSync(path.join(dir, 'a.md'), 'checked again\n')
  const checked = shell(dir, `python3 ${quoted(qhCheck)} >/dev/null && git commit -qam checked\n`, session)
  assert.equal(checked.status, 0, checked.stderr)
  assert.doesNotMatch(checked.stderr, /quality-harness: |by git's/, `a checked commit is not warned about: ${checked.stderr}`)
})
