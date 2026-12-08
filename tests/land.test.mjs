// ADR-118 T1: `node scripts/land.mjs` puts a sha on main only after the forge's required checks passed at it on land/<sha>,
// against a fake git and gh: nothing here reaches a real remote, and land is driven through its export (CLAUDE.md §9).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { land, undeclared } from '../scripts/land.mjs'
import { declaredJobs, mainProtection } from '../scripts/release-evidence.mjs'

const SHA = 'a'.repeat(40)
const OTHER = 'b'.repeat(40)
const ACTIONS = 15368
const UBUNTU = 'selftest (ubuntu-latest)'
const WORKFLOW = [
  'jobs:',
  '  selftest:',
  '    name: selftest (${{ matrix.os }})',
  '    strategy:',
  '      matrix:',
  '        os: [ubuntu-latest, macos-latest]',
  '  windows:',
  '    name: windows',
  '',
].join('\n')
const REQUIRED = [{ context: UBUNTU, integration: ACTIONS }, { context: 'windows', integration: ACTIONS }]
const guarded = (required = REQUIRED) => ({ state: 'protected', text: `forge: main requires ${required.length} status check(s)`, required })
// The ruleset the fake commits and the forge applies, unless a test says otherwise (ADR-118 T2's dry run reads both).
const RULESET = {
  name: 'main requires the selftest checks', target: 'branch', enforcement: 'active',
  conditions: { ref_name: { include: ['~DEFAULT_BRANCH'], exclude: [] } }, bypass_actors: [],
  rules: [{ type: 'required_status_checks', parameters: { required_status_checks: REQUIRED.map(check => ({ context: check.context, integration_id: check.integration })) } }],
}
const TAG_RULESET = JSON.parse(readFileSync(new URL('../.github/rulesets/tags.json', import.meta.url), 'utf8'))
const LANDING = `git push origin ${SHA}:refs/heads/land/${SHA}`
const MAIN_PUSH = `git push origin ${SHA}:refs/heads/main`

// One check-run as the Checks API reports it.
function run(name, conclusion, { id = 1, started = '2026-10-20T10:00:00Z', app = ACTIONS, status = 'completed' } = {}) {
  return { id, name, status, conclusion: status === 'completed' ? conclusion : null, started_at: started, app: { id: app } }
}
const green = [[run(UBUNTU, 'success'), run('windows', 'success', { id: 2 })]]

// A world the fake answers from. `checkRuns` is a list of answers, each a list of pages, the last one repeated; null is
// an answer gh could not give.
function world(overrides = {}) {
  const state = { branch: 'main', origin: OTHER, workflow: WORKFLOW, protection: guarded(), checkRuns: [green], committed: RULESET, applied: { ...RULESET, id: 7 }, ...overrides }
  const calls = []
  let checkCalls = 0
  const exec = (cmd, args) => {
    const line = [cmd, ...args].join(' ')
    calls.push(line)
    const ok = (stdout = '') => ({ status: 0, stdout, stderr: '' })
    if (line === 'git rev-parse HEAD') return ok(`${SHA}\n`)
    if (line === 'git symbolic-ref --short HEAD') return state.branch ? ok(`${state.branch}\n`) : { status: 128, stdout: '', stderr: 'fatal: ref HEAD is not a symbolic ref' }
    if (line === 'git rev-parse refs/heads/main') return ok(`${state.mainMoves && checkCalls > 0 ? OTHER : SHA}\n`)
    if (line === 'git status --porcelain') return ok(state.porcelain ?? '')
    if (line === 'git fetch -q origin main') return ok()
    if (line === `git ls-remote --heads origin refs/heads/land/*`) return ok((state.landHeads ?? []).map(([ref, object]) => `${object}\trefs/heads/land/${ref}\n`).join(''))
    if (line.startsWith('git merge-base --is-ancestor') && args[3] !== 'origin/main') return { status: (state.contained ?? []).includes(args[2]) ? 0 : 1, stdout: '', stderr: '' }
    if (line.startsWith('git merge-base --is-ancestor')) return { status: state.origin === SHA ? 0 : 1, stdout: '', stderr: '' }
    if (line === `git show ${SHA}:.github/workflows/selftest.yml`) return state.workflow === null ? { status: 128, stdout: '', stderr: 'fatal' } : ok(state.workflow)
    if (cmd === 'sh' && /pre-merge-gate\.sh$/.test(args[0] ?? '')) return { status: state.gate ?? 0, stdout: '', stderr: '' }
    if (line === LANDING) { state.landBranch = true; return ok() }
    if (line.startsWith(`gh api repos/{owner}/{repo}/commits/${SHA}/check-runs`)) {
      const answer = state.checkRuns[Math.min(checkCalls, state.checkRuns.length - 1)]
      checkCalls += 1
      if (answer === null) return { status: 1, stdout: '', stderr: 'HTTP 502' }
      return ok(JSON.stringify(answer.map(page => ({ total_count: page.length, check_runs: page }))))
    }
    if (line === MAIN_PUSH) {
      state.mainPushedAfter = checkCalls
      if (!state.pushLeavesForge) state.origin = SHA
      return ok()
    }
    if (line === 'git ls-remote origin refs/heads/main') return ok(`${state.origin}\trefs/heads/main\n`)
    if (line === `git push origin --delete land/${SHA}`) { state.landBranch = false; return ok() }
    if (line.startsWith('git push origin --delete land/')) { (state.deleted ??= []).push(args[3].slice(5)); return ok() }
    // The ruleset as committed at the sha, and as the forge has it (ADR-118 T2's dry run).
    if (line === `git show ${SHA}:.github/rulesets/main.json`) return ok(JSON.stringify(state.committed))
    if (line === `git show ${SHA}:.github/rulesets/tags.json`) return ok(JSON.stringify(TAG_RULESET))
    if (line === 'gh api repos/{owner}/{repo}/rulesets --paginate --slurp') return ok(JSON.stringify([state.listed ?? [
      { id: 7, name: state.committed?.name }, { id: 8, name: TAG_RULESET.name },
    ]]))
    if (line === 'gh api repos/{owner}/{repo}/rulesets/7') return ok(JSON.stringify(state.applied))
    if (line === 'gh api repos/{owner}/{repo}/rulesets/8') return ok(JSON.stringify(state.appliedTags ?? TAG_RULESET))
    throw new Error(`the fake has no answer for: ${line}`)
  }
  let clock = 0
  const said = []
  const go = (extra = {}) => land({ exec, log: line => said.push(line), now: () => clock, sleep: ms => { clock += ms }, protection: () => state.protection, ...extra })
  return { state, calls, said, go }
}

const mainPushed = calls => calls.includes(MAIN_PUSH)
const anyPush = calls => calls.some(line => line.startsWith('git push'))

test('land pushes main only after every required check passed at the sha on land/<sha>', () => {
  const w = world({ checkRuns: [[[run(UBUNTU, null, { status: 'in_progress' })]], green] })
  assert.equal(w.go(), 0, w.said.join('\n'))
  assert.ok(w.calls.indexOf(LANDING) >= 0 && w.calls.indexOf(LANDING) < w.calls.indexOf(MAIN_PUSH), 'landed on land/<sha> first')
  assert.equal(w.state.mainPushedAfter, 2, 'main was pushed only after the read that found every check green')
  assert.equal(w.state.landBranch, false, 'the land branch is deleted once main moved')
  assert.equal(w.state.origin, SHA)
  // A failed required check stops the landing: main is not pushed, and the branch is kept for the run.
  const red = world({ checkRuns: [[[run(UBUNTU, 'failure'), run('windows', 'success', { id: 2 })]]] })
  assert.equal(red.go(), 1)
  assert.ok(!mainPushed(red.calls))
  assert.equal(red.state.landBranch, true)
  assert.match(red.said.join('\n'), /selftest \(ubuntu-latest\) concluded failure/)
})

test('land pushes nothing when the forge cannot be read or requires a check no job declares', () => {
  const unread = world({ protection: { state: 'unknown', text: "forge: COULD NOT LOOK at main's rules (HTTP 502)" } })
  assert.equal(unread.go(), 1)
  assert.ok(!anyPush(unread.calls), 'a forge it cannot read is not an unprotected one')
  assert.match(unread.said.join('\n'), /COULD NOT LOOK/)
  const never = world({ protection: guarded([...REQUIRED, { context: 'coverage floor', integration: ACTIONS }]) })
  assert.equal(never.go(), 1)
  assert.ok(!anyPush(never.calls))
  assert.match(never.said.join('\n'), /coverage floor/)
  const noWorkflow = world({ workflow: null })
  assert.equal(noWorkflow.go(), 1)
  assert.ok(!anyPush(noWorkflow.calls))
  const dry = world()
  assert.equal(dry.go({ dryRun: true }), 0, dry.said.join('\n'))
  assert.ok(!anyPush(dry.calls), 'a dry run pushes nothing')
})

test('land says an unprotected main and pushes it directly, and a wait past its deadline exits 3', () => {
  const open = world({ protection: { state: 'unprotected', text: "forge: main's rules require no status check", required: [] } })
  assert.equal(open.go(), 0, open.said.join('\n'))
  assert.ok(mainPushed(open.calls) && !open.calls.includes(LANDING))
  assert.match(open.said.join('\n'), /require no status check/)
  const slow = world({ checkRuns: [[[run(UBUNTU, null, { status: 'queued' }), run('windows', 'success', { id: 2 })]]] })
  assert.equal(slow.go({ waitMaxMinutes: 5 }), 3)
  assert.ok(!mainPushed(slow.calls) && slow.calls.includes(LANDING))
  assert.match(slow.said.join('\n'), /selftest \(ubuntu-latest\)/)
  // Running again resumes from what the forge shows.
  slow.state.checkRuns = [green]
  assert.equal(slow.go(), 0, slow.said.join('\n'))
  assert.ok(mainPushed(slow.calls))
  const done = world({ origin: SHA })
  assert.equal(done.go(), 0)
  assert.ok(!anyPush(done.calls))
  assert.match(done.said.join('\n'), /already on main/)
})

test('land picks the newest check-run of the required app for each context, over every page', () => {
  const windows = run('windows', 'success', { id: 2 })
  const cases = [
    ['cancelled, then re-run green', [[run(UBUNTU, 'cancelled', { id: 1 }), run(UBUNTU, 'success', { id: 5, started: '2026-10-20T11:00:00Z' }), windows]], 0],
    ['a partial re-run', [[run(UBUNTU, 'success'), run('windows', 'failure', { id: 2 }), run('windows', 'success', { id: 7, started: '2026-10-20T12:00:00Z' })]], 0],
    ['a newer failure after an older success', [[run(UBUNTU, 'success'), run(UBUNTU, 'failure', { id: 9, started: '2026-10-20T12:00:00Z' }), windows]], 1],
    ["another app's failure of the same name", [[run(UBUNTU, 'failure', { id: 20, app: 999, started: '2026-10-20T13:00:00Z' }), run(UBUNTU, 'success'), windows]], 0],
    ['a required run on a later page', [[run(UBUNTU, 'success')], [windows]], 0],
    ['skipped', [[run(UBUNTU, 'skipped'), windows]], 1],
    ['neutral', [[run(UBUNTU, 'neutral'), windows]], 1],
    ['the same start, where the id decides', [[run(UBUNTU, 'failure', { id: 3 }), run(UBUNTU, 'success', { id: 4 }), windows]], 0],
  ]
  for (const [name, pages, exit] of cases) {
    const w = world({ checkRuns: [pages] })
    assert.equal(w.go(), exit, `${name}: ${w.said.join(' | ')}`)
    assert.equal(mainPushed(w.calls), exit === 0, name)
  }
  // Another app's green is not the required check: it is still waited for.
  const foreign = world({ checkRuns: [[[run(UBUNTU, 'success', { app: 999 }), run('windows', 'success', { id: 2 })]]] })
  assert.equal(foreign.go({ waitMaxMinutes: 2 }), 3)
  assert.ok(!mainPushed(foreign.calls))
  // An answer gh could not give is waited past, never read as green.
  const blip = world({ checkRuns: [null, green] })
  assert.equal(blip.go(), 0, blip.said.join('\n'))
  assert.equal(blip.state.mainPushedAfter, 2)
})

test("land refuses off main or when main moved, and requires the forge's main to be the sha after the push", () => {
  for (const branch of ['feature', null]) {
    const w = world({ branch })
    assert.equal(w.go(), 2, String(branch))
    assert.ok(!anyPush(w.calls), String(branch))
  }
  const moved = world({ mainMoves: true })
  assert.equal(moved.go(), 2, moved.said.join('\n'))
  assert.ok(moved.calls.includes(LANDING) && !mainPushed(moved.calls), 'local main moved during the wait: main is not pushed')
  const elsewhere = world({ pushLeavesForge: true })
  assert.equal(elsewhere.go(), 1)
  assert.match(elsewhere.said.join('\n'), new RegExp(`forge's main is ${OTHER}`))
})

test('the committed ruleset requires only jobs the workflow declares', () => {
  const ruleset = JSON.parse(readFileSync(new URL('../.github/rulesets/main.json', import.meta.url), 'utf8'))
  const declared = declaredJobs(readFileSync(new URL('../.github/workflows/selftest.yml', import.meta.url), 'utf8'))
  const checks = ruleset.rules.find(rule => rule.type === 'required_status_checks').parameters.required_status_checks
  const required = checks.map(check => ({ context: check.context, integration: check.integration_id }))
  assert.ok(required.length > 0)
  assert.deepEqual(undeclared(required, declared), [])
  assert.ok(required.every(check => check.integration === ACTIONS), 'every required check comes from GitHub Actions')
  assert.deepEqual(ruleset.bypass_actors, [], 'no bypass actor (ADR-118 Decision 1)')
  // A required name no job declares is found, so the check above can fail.
  assert.deepEqual(undeclared([...required, { context: 'selftest (windows-latest)', integration: ACTIONS }], declared), ['selftest (windows-latest)'])
})

test('mainProtection hands land each required context with the app the rule binds it to', () => {
  const rules = [[{ type: 'required_status_checks', parameters: { required_status_checks: [{ context: 'windows', integration_id: ACTIONS }, { context: 'any source' }] } }]]
  const forge = mainProtection(() => JSON.stringify(rules))
  assert.equal(forge.state, 'protected')
  assert.deepEqual(forge.required, [{ context: 'windows', integration: ACTIONS }, { context: 'any source', integration: null }])
  assert.deepEqual(mainProtection(() => '[[]]').required, [])
})

test('land --dry-run passes only when main carries exactly the committed ruleset', () => {
  const committed = JSON.parse(readFileSync(new URL('../.github/rulesets/main.json', import.meta.url), 'utf8'))
  const workflow = readFileSync(new URL('../.github/workflows/selftest.yml', import.meta.url), 'utf8')
  const checks = committed.rules.find(rule => rule.type === 'required_status_checks').parameters.required_status_checks
  const required = checks.map(check => ({ context: check.context, integration: check.integration_id }))
  // The forge answers with fields the file does not carry, and its own order of checks.
  const applied = structuredClone({ ...committed, id: 7, source: 'D3-lt/quality-harness', current_user_can_bypass: 'never' })
  applied.rules.find(rule => rule.type === 'required_status_checks').parameters.required_status_checks.reverse()
  const dry = overrides => {
    const w = world({ workflow, protection: guarded(required), committed, applied, ...overrides })
    return { exit: w.go({ dryRun: true }), w }
  }
  const equal = dry({})
  assert.equal(equal.exit, 0, equal.w.said.join('\n'))
  assert.ok(!anyPush(equal.w.calls))
  assert.equal(dry({ protection: { state: 'unprotected', text: "forge: main's rules require no status check", required: [] } }).exit, 1, 'not applied')
  assert.equal(dry({ listed: [{ id: 9, name: 'something else' }] }).exit, 1, 'no ruleset of that name')
  const changed = edit => {
    const copy = structuredClone(applied)
    edit(copy)
    return dry({ applied: copy })
  }
  const statusChecks = copy => copy.rules.find(rule => rule.type === 'required_status_checks').parameters.required_status_checks
  for (const [name, edit] of [
    ['a context unlike the file', copy => { statusChecks(copy)[0].context = 'selftest (windows-latest)' }],
    ['an integration id unlike the file', copy => { statusChecks(copy)[0].integration_id = 999 }],
    ['a check fewer', copy => { statusChecks(copy).pop() }],
    ['a bypass actor', copy => { copy.bypass_actors = [{ actor_id: 5, actor_type: 'RepositoryRole', bypass_mode: 'always' }] }],
    ['enforcement not active', copy => { copy.enforcement = 'disabled' }],
    ['another target', copy => { copy.target = 'tag' }],
    ['a rule missing', copy => { copy.rules = copy.rules.filter(rule => rule.type !== 'non_fast_forward') }],
    ['a rule added', copy => { copy.rules.push({ type: 'required_linear_history' }) }],
  ]) {
    const { exit, w } = changed(edit)
    assert.equal(exit, 1, name)
    assert.ok(!anyPush(w.calls), name)
  }
})

test('land --dry-run checks the release tag ruleset against the forge', () => {
  const matches = world()
  assert.equal(matches.go({ dryRun: true }), 0, matches.said.join('\n'))
  assert.ok(matches.calls.includes('gh api repos/{owner}/{repo}/rulesets/8'))
  assert.ok(!anyPush(matches.calls))

  for (const change of [
    ruleset => { ruleset.rules = ruleset.rules.filter(rule => rule.type !== 'deletion') },
    ruleset => { ruleset.bypass_actors = [{ actor_type: 'RepositoryRole', actor_id: 5, bypass_mode: 'always' }] },
    ruleset => { ruleset.conditions.ref_name.include = ['refs/tags/test-*'] },
    ruleset => { ruleset.rules.find(rule => rule.type === 'update').parameters = { update_allows_fetch_and_merge: true } },
  ]) {
    const appliedTags = structuredClone(TAG_RULESET)
    change(appliedTags)
    const w = world({ appliedTags })
    assert.equal(w.go({ dryRun: true }), 1, w.said.join('\n'))
    assert.ok(w.said.some(line => line.includes('.github/rulesets/tags.json')), w.said.join('\n'))
    assert.ok(!anyPush(w.calls))
  }
})

// The Codex review of 477e8c1a: a sha already on main returned before the forge was read, so a dry run on a synchronized
// main passed with no ruleset at all.
test('land --dry-run reads the ruleset for a sha already on main', () => {
  const synced = world({ origin: SHA, protection: { state: 'unprotected', text: "forge: main's rules require no status check", required: [] } })
  assert.equal(synced.go({ dryRun: true }), 1, synced.said.join('\n'))
  const unread = world({ origin: SHA, protection: { state: 'unknown', text: "forge: COULD NOT LOOK at main's rules (HTTP 502)" } })
  assert.equal(unread.go({ dryRun: true }), 1)
  const carried = world({ origin: SHA })
  assert.equal(carried.go({ dryRun: true }), 0, carried.said.join('\n'))
  assert.ok(!anyPush(carried.calls))
  // A landing proper still stops there: nothing is pushed again.
  assert.equal(world({ origin: SHA }).go(), 0)
})

// The first landing through the ruleset, 2026-10-20: the tree was edited during the 47-minute wait, so git's pre-push hook
// (ADR-066), which judges the working tree, turned the final push to main away after every check had passed. An unclean
// tree is now said before anything is pushed; a dry run, which pushes nothing, still answers.
test('land starts only on a clean working tree, and a dry run answers on any', () => {
  const dirty = world({ porcelain: ' M scripts/land.mjs' })
  assert.equal(dirty.go(), 2, dirty.said.join('\n'))
  assert.ok(!anyPush(dirty.calls))
  assert.match(dirty.said.join('\n'), /not clean/)
  assert.equal(world({ porcelain: ' M scripts/land.mjs' }).go({ dryRun: true }), 0)
  assert.equal(world().go(), 0)
})
// 13 land/<sha> branches were on the forge on 2026-11-03: a landing that stopped keeps its branch for a rerun, and when a
// later sha landed instead nothing deleted it. A landing now deletes each land/<sha> it contains, and only those.
test('land deletes the land branches of earlier shas it contains, and no other', () => {
  const [kept, merged, stray, renamed] = ['c', 'd', 'e', 'f'].map(ch => ch.repeat(40))
  const w = world({ landHeads: [[SHA, SHA], [merged, merged], [stray, stray], [renamed, kept]], contained: [merged, renamed, kept] })
  assert.equal(w.go(), 0, w.said.join('\n'))
  assert.equal(w.state.landBranch, false)
  assert.deepEqual(w.state.deleted, [merged], 'only the contained branch whose name is its own sha')
  assert.match(w.said.join('\n'), new RegExp(`deleted land/${merged}, already on main`))
  // A landing that stopped deletes nothing: its own branch is kept for the run, and so is every other.
  const red = world({ checkRuns: [[[run(UBUNTU, 'failure'), run('windows', 'success', { id: 2 })]]], landHeads: [[merged, merged]], contained: [merged] })
  assert.equal(red.go(), 1)
  assert.equal(red.state.deleted, undefined)
})
// PR #55 review: the artifact pass left the turn end for the pre-merge gate, so the landing runs that gate, against the
// forge's main, before its first push; a gate that is not green pushes nothing, and a dry run does not run it.
test('land runs the pre-merge gate against origin/main before any push, and a red gate pushes nothing', () => {
  const w = world()
  assert.equal(w.go(), 0, w.said.join('\n'))
  const gate = w.calls.findIndex(line => /^sh \S*pre-merge-gate\.sh \. [0-9a-f]{40} origin\/main$/.test(line))
  assert.ok(gate >= 0 && gate < w.calls.indexOf(LANDING), `the gate ran before land/<sha> was pushed: ${w.calls.join('\n')}`)
  const red = world({ gate: 1 })
  assert.equal(red.go(), 1)
  assert.ok(!anyPush(red.calls), 'a red gate pushes nothing')
  assert.match(red.said.join('\n'), /pre-merge gate exited 1/)
  const dry = world()
  assert.equal(dry.go({ dryRun: true }), 0)
  assert.ok(!dry.calls.some(line => line.includes('pre-merge-gate')), 'a dry run does not run the gate')
})
