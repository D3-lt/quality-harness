// A session the plugin began watching late is not a session that did unchecked work.
//
// Every "is this tree unchecked" test compares it with the `session.started`
// observation — and with NO such event, `baseline?.ok !== true` made every tree
// unchecked. So a Stop on a PRISTINE tree, in a session that had edited nothing,
// said:
//
//   this turn ends with work no `qh-check` has passed on. Git reports no changed
//   path in the working tree. Run `qh-check` — it runs `docker compose run …`
//
// — a sentence that contradicts itself, and a container boot asked of a session
// that read two files and answered a question. A peer reproduced it on 2026-09-19
// with six bounded Stops in a throwaway clone.
//
// A session lacks that event whenever the plugin is installed, enabled or UPGRADED
// mid-session, which is every adopter's first contact with a release. The first
// observation becomes a LATE baseline, and the one thing that really is unknown —
// what happened before anyone was looking — is said once, as a limit on what could
// be seen (ADR-005), instead of as an accusation.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, realpathSync, writeFileSync } from 'node:fs'
import { remove } from './helpers/remove.mjs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { hookSaid } from './hook-env.mjs'
import { fileURLToPath } from 'node:url'

const lifecycleScript = join(resolve(dirname(fileURLToPath(import.meta.url)), '..'), 'plugin', 'scripts', 'lifecycle.mjs')
const IDENTITY = { GIT_AUTHOR_NAME: 'qh', GIT_AUTHOR_EMAIL: 'qh@example.invalid',
  GIT_COMMITTER_NAME: 'qh', GIT_COMMITTER_EMAIL: 'qh@example.invalid' }

function fixture(top, label) {
  const repo = join(top, label)
  // ADR-080's `inline` seam: the artifact pass runs in the hook, so its verdict is read on return.
  const env = { ...process.env, ...IDENTITY, CLAUDE_PLUGIN_DATA: join(top, `${label}-data`), TMPDIR: top, TMP: top, TEMP: top, QUALITY_HARNESS_ARTIFACT_PASS_RUNNER: 'inline' }
  const run = (command, args, options = {}) => {
    const out = spawnSync(command, args, { encoding: 'utf8', timeout: 120_000, env, ...options })
    assert.equal(out.status, 0, `${command} ${args.join(' ')}: ${out.stderr}`)
    return out
  }
  const git = (...args) => run('git', ['-C', repo, ...args])
  const session = `late-${label}-${process.pid}`
  const hook = payload => {
    const out = run(process.execPath, [lifecycleScript], { cwd: top, input: JSON.stringify({ ...payload, session_id: session, cwd: repo }) })
    return hookSaid(out.stdout, out.stderr).text
  }
  run('mkdir', ['-p', repo])
  git('init', '-q')
  writeFileSync(join(repo, 'a.md'), 'a\n')
  writeFileSync(join(repo, '.quality-harness.json'), JSON.stringify({ check: 'sh check.sh' }))
  writeFileSync(join(repo, 'check.sh'), 'exit 0\n')
  git('add', '-A')
  git('commit', '-q', '-m', 'base')
  const log = () => readFileSync(join(repo, '.git', 'quality-harness', 'sessions', `${session}.jsonl`), 'utf8')
    .split('\n').filter(Boolean).map(line => JSON.parse(line))
  return { repo, hook, log }
}

test('a session that did start normally gets no late baseline and no note about one', () => {
  const top = realpathSync.native(mkdtempSync(join(tmpdir(), 'qh-late-ctl-')))
  try {
    const { hook, log } = fixture(top, 'normal')
    hook({ hook_event_name: 'SessionStart', source: 'startup' })
    assert.equal(hook({ hook_event_name: 'Stop' }), '')
    const started = log().filter(entry => entry.event === 'session.started')
    assert.equal(started.length, 1)
    assert.notEqual(started[0].late, true)
  } finally { remove(top) }
})

// ADR-061's warning arm: a Bash command that MENTIONS commit or push without
// invoking it (a grep) is prepared exactly as a publish request — the late baseline
// and the check-source import — and appended as nothing. Codex review of f67cede:
// the first shape observed a fresh tree against a stale ledger and accused a
// tree whose check had passed.
const MENTION = { hook_event_name: 'PreToolUse', tool_name: 'Bash', tool_input: { command: 'grep -rn "git push" docs/' } }

test('a first mention with no SessionStart adopts the late baseline instead of accusing a pristine tree', () => {
  const top = realpathSync.native(mkdtempSync(join(tmpdir(), 'qh-mention-late-')))
  try {
    const { hook, log } = fixture(top, 'mention-late')
    const first = hook(MENTION)
    assert.doesNotMatch(first, /no `qh-check` has passed on/, `a pristine tree is not unchecked work: ${first.slice(0, 300)}`)
    const started = log().filter(entry => entry.event === 'session.started')
    assert.equal(started.length, 1, 'the mention took the late baseline a publish request would')
    assert.equal(started[0].late, true)
    assert.equal(log().filter(entry => entry.event === 'publish.requested').length, 0, 'a mention is not a publish request')
  } finally { remove(top) }
})

test('a mention or a publish request runs no artifact gate in the hook', () => {
  const top = realpathSync.native(mkdtempSync(join(tmpdir(), 'qh-mention-artifact-')))
  try {
    const { repo, hook, log } = fixture(top, 'mention-artifact')
    hook({ hook_event_name: 'SessionStart', source: 'startup' })
    // A record adr-lint cannot pass, so the gate has something to say if it runs.
    mkdirSync(join(repo, 'docs', 'adr'), { recursive: true })
    writeFileSync(join(repo, 'docs', 'adr', 'ADR-001-broken.md'), '# ADR-001: broken\n\nStatus: Accepted\n')
    const mention = hook(MENTION)
    assert.doesNotMatch(mention, /Artifact validation/, `a grep gets no publish-time artifact findings: ${mention.slice(0, 300)}`)
    assert.equal(log().filter(entry => entry.event === 'artifact.gated').length, 0, 'a mention dispatched no artifact gate')
    // The artifact pass moved from the per-turn hooks into plugin/scripts/pre-merge-gate.sh, so a publish request no longer dispatches it either.
    hook({ hook_event_name: 'PreToolUse', tool_name: 'Bash', tool_input: { command: 'git commit -m x' } })
    assert.equal(log().filter(entry => entry.event === 'artifact.gated').length, 0, 'the hook no longer gates artifacts; the pre-merge gate does')
  } finally { remove(top) }
})
