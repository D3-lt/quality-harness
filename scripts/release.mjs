#!/usr/bin/env node
// release.mjs — CLAUDE.md §13's release chain as one command, for this repository only (ADR-100 T3).
//
// Every step is decided from what can be observed now, never from a state file, so a second run resumes where the first
// stopped: the clean tree, the version against the tags, a full `qh-check` taken here on a machine that was not contended
// across it, the dead-code scan, the push, the push's own run, the dispatched campaign, `release-evidence`, the tag. One
// exception: the shas whose full check and scan passed here uncontended are recorded (`checkedPasses`), so a release
// resumed after its landing does not take them again.
//
// Usage: node scripts/release.mjs [--wait-max <minutes>] [--notes-file <path>]
//
// Exit codes:
//   0  released and its verified bundle is advertised by the public marketplace
//   1  a step failed: a red check, a dead-code finding, a push or a gh call that failed, release-evidence exit 1
//   2  a step needs an action this command does not take: an unclean tree, a version to bump, release-evidence's
//      UNPROVEN (an outside run or a review to get), a tag without a release that the forge does not show at this sha, a
//      draft release an unfinished run left, a success that does not name the run it judged, a run re-run after it was
//      judged, or a catalogue pin still to promote
//   3  a wait reached its deadline; it names what it waited for, and running again resumes
import { spawnSync } from 'node:child_process'
import { appendFileSync, mkdirSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { stateDir } from '../plugin/scripts/event-log.mjs'
import { isMainModule } from '../plugin/scripts/main-module.mjs'
import { contention, sampleLoad } from '../plugin/scripts/load.mjs'
import { land } from './land.mjs'
import { CORE_TARGETS, coreAsset } from '../plugin/scripts/core-assets.mjs'
import { PLUGIN_ARCHIVE, PLUGIN_RECEIPT } from './build-plugin.mjs'

const MANIFEST = 'plugin/.claude-plugin/plugin.json'
const POLL_MS = 60_000
// Every child's bound: the full check and the dead-code scan are the longest, well under an hour (CLAUDE.md §2).
// ADR-115: after the check, the load is sampled this often, for at most this long, until it is at or below the core count. The
// 1-minute average keeps about 2% of a load that stopped 4 minutes earlier, so what is left at the bound is other work.
const SETTLE_POLL_MS = 30_000
const SETTLE_MS = 240_000
const CHILD_TIMEOUT_MS = 3_600_000
const runsOf = sha => ['run', 'list', '--commit', sha, '--workflow', 'selftest.yml', '--json', 'databaseId,event,status,conclusion,headSha,headBranch,createdAt']
const DISPATCHES = ['run', 'list', '--workflow', 'selftest.yml', '--event', 'workflow_dispatch', '--json', 'status,headSha', '--limit', '20']

function parsed(text) {
  try { return JSON.parse(text) } catch { return null }
}

/**
 * The shas whose full check and dead-code scan passed here on a machine that was not contended, in the clone's state
 * directory beside the check ledger. A line that cannot be read records nothing; a store that cannot be written loses the
 * record, and the next run takes the check again, the direction that costs time and never evidence.
 */
export function checkedPasses(cwd = process.cwd()) {
  const file = path.join(stateDir(cwd), 'release-checks.jsonl')
  const shas = () => {
    try { return readFileSync(file, 'utf8').split('\n').flatMap(line => { try { return [JSON.parse(line).sha] } catch { return [] } }) } catch { return [] }
  }
  return {
    has: sha => shas().includes(sha),
    add: sha => {
      try { mkdirSync(path.dirname(file), { recursive: true }); appendFileSync(file, `${JSON.stringify({ sha, at: new Date().toISOString() })}\n`) } catch { /* the next run checks again */ }
    },
  }
}

/**
 * The one push that makes a release's tag (ADR-147 Decision 6): unforced, so the forge creates the ref at `sha`, answers
 * that it is already there, or refuses. It never moves a tag that exists. The source is peeled to its commit: git tries
 * a bare sha as a ref name first, and a local branch named like it would be pushed in its place (the Codex review of
 * d94eb8047..abe4286cb).
 */
export const tagPush = (sha, tag) => ['push', 'origin', `${sha}^{commit}:refs/tags/${tag}`]

/**
 * The chain, with its world as seams: `exec(cmd, args, { stream })` answers `{ status, stdout }`, `now` and `sleep` are the
 * clock. Pure of everything else, so a test drives every branch with a fake git and gh (tests/release.test.mjs).
 */
export function release({ exec, log = console.log, now = Date.now, sleep, waitMaxMinutes = 90, notesFile = null, load = () => sampleLoad(), protection, passes = checkedPasses() }) {
  const ran = (cmd, args, stream = false, env) => exec(cmd, args, { stream, timeout: CHILD_TIMEOUT_MS, env })
  const text = (cmd, args) => {
    const answer = ran(cmd, args)
    return answer.status === 0 ? String(answer.stdout ?? '').trim() : null
  }
  // One poll at most a minute, and a deadline per wait: past it the wait is said and the run exits 3. Per wait, not per run
  // (ADR-126 T5): one bound over the landing and the campaign together ran out on 3.8.52 with nothing wrong.
  const waitFor = (what, probe) => {
    const deadline = now() + waitMaxMinutes * 60_000
    for (;;) {
      const found = probe()
      if (found) return found
      if (now() >= deadline) {
        log(`release: waited ${waitMaxMinutes} min for ${what} and it did not come; run again to resume`)
        return null
      }
      sleep(POLL_MS)
    }
  }

  // The sha, read once and named in every later step.
  const sha = text('git', ['rev-parse', 'HEAD'])
  if (!/^[0-9a-f]{40}$/.test(sha ?? '')) { log('release: HEAD could not be read as a full sha'); return 1 }
  const at = `at ${sha}`
  const porcelain = text('git', ['status', '--porcelain'])
  if (porcelain === null) { log(`release: git status failed ${at}`); return 1 }
  if (porcelain) {
    // An attestation attest-import wrote and nobody committed: on a sha already on main it is this release's evidence, and
    // nothing is pushed after the landing for git's pre-push hook to see (ADR-126 T4); before the landing it is a change.
    const attestations = porcelain.split('\n').every(line => /^\?\? docs\/corpus-reports\/[^/]+\.json$/.test(line))
    const landed = attestations && ran('git', ['merge-base', '--is-ancestor', sha, 'origin/main']).status === 0
    // Each one must be a file attest-import would have written, digests checked against its commit: an arbitrary JSON in
    // docs/corpus-reports is not evidence (the Codex review of v3.8.52..2ad118d0).
    const unverified = landed ? porcelain.split('\n').map(line => line.slice(3))
      .filter(file => ran('node', ['scripts/attest-import.mjs', '--verify', file]).status !== 0) : []
    if (unverified.length) {
      log(`release: ${unverified.join(', ')} is not an attestation attest-import would file ${at}; move it aside, then run again`)
      return 2
    }
    if (!landed) {
      log(attestations
        ? `release: the working tree holds an uncommitted attestation ${at} before ${sha} has landed; commit it (\`qh-check --fast --commit\`) or move it aside, then run again`
        : `release: the working tree is not clean ${at}; commit or stash, then run again`)
      return 2
    }
  }
  const version = parsed(text('git', ['show', `HEAD:${MANIFEST}`]) ?? '')?.version
  if (typeof version !== 'string' || !/^\d+\.\d+\.\d+$/.test(version)) { log(`release: ${MANIFEST} names no version ${at}`); return 1 }
  const tag = `v${version}`
  const catalogue = () => {
    const checked = ran('node', ['scripts/marketplace-source.mjs', version, '--check'])
    for (const line of String(checked.stdout ?? '').trim().split('\n')) if (line) log(line)
    if (checked.status === 0) return 0
    // BACKLOG §433: a public archive or pin that failed verification (exit 1) is not one awaiting promotion (exit 2), and was
    // told to verify a cold install and promote it all the same.
    if (checked.status === 2) log('release: ' + tag + ' is published; verify a cold archive install, then generate and land the catalogue pin with: node scripts/marketplace-source.mjs ' + version)
    else log(`release: ${tag} is published, but its public archive or catalogue pin failed verification (marketplace-source exited ${checked.status}); fix what it names above before promoting anything`)
    if (checked.stderr) log(String(checked.stderr).trim())
    return checked.status === 2 ? 2 : 1
  }
  // The forge's tags too: `gh release create` makes its tag there, and a clone that never fetched it reads the version as
  // unreleased (an advisor's review of e6a00957). The branch is fetched in the same call, for the push decision below.
  const fetched = ran('git', ['fetch', '-q', '--tags', 'origin', 'main']).status
  if (fetched !== 0) { log(`release: git fetch exited ${fetched} ${at}; whether ${tag} exists on the forge could not be read`); return 1 }
  // A catalogue that could not be read is not an empty one (the Codex review of ce54814c).
  const listed = text('git', ['tag', '--list', 'v*'])
  if (listed === null) { log(`release: git tag --list failed ${at}; the tags could not be read`); return 1 }
  const tags = listed.split('\n').filter(Boolean)
  // Where the forge shows this version's tag (ADR-147 Decision 6): 'here' when exactly one line names the ref and it is at
  // this sha, each line compared whole and untrimmed; 'elsewhere' for any other whole answer, no line included; null when
  // the forge could not be asked or its answer was cut short. An answer is whole lines, or nothing when no ref matched.
  const forgeTag = () => {
    const lookup = ran('git', ['ls-remote', 'origin', `refs/tags/${tag}`])
    const answer = lookup.status === 0 ? String(lookup.stdout ?? '') : null
    if (answer === null || (answer !== '' && !answer.endsWith('\n'))) return null
    const named = answer.split('\n').filter(line => line.split('\t')[1] === `refs/tags/${tag}`)
    return named.length === 1 && named[0] === `${sha}\trefs/tags/${tag}` ? 'here' : 'elsewhere'
  }
  if (tags.includes(tag)) {
    const view = ran('gh', ['release', 'view', tag, '--json', 'tagName,isDraft'])
    if (view.status === 0) {
      // A draft is what `gh release create` leaves when it stopped between its upload and its publication, beside the tag
      // this command pushed: it is not a release, and the catalogue is not asked about it (the same review).
      // The answer must be about this tag and say whether it is a draft, or nobody has said it is released (the
      // verification of that review: an answer of another shape was read as a release).
      const seen = parsed(String(view.stdout ?? ''))
      if (seen?.tagName !== tag || typeof seen.isDraft !== 'boolean') { log(`release: gh release view ${tag} answered nothing readable about it; whether it is released could not be read`); return 1 }
      if (seen.isDraft) { log(`release: ${tag} has a draft release an unfinished run left, and is not released; delete the draft (\`gh release delete ${tag} --yes\` keeps the tag), then run again`); return 2 }
      log(`release: ${tag} is already released`)
      return catalogue()
    }
    // Only gh's own "release not found" is absence; an auth or network failure is a question nobody answered.
    if (!/release not found/i.test(String(view.stderr ?? ''))) {
      log(`release: gh release view ${tag} failed (${String(view.stderr ?? '').trim().split('\n')[0] || `exit ${view.status}`}); whether it is released could not be read`)
      return 1
    }
    // ADR-147 Decision 6: a tag this command pushed whose release was then not created resumes, and only when the forge
    // shows that tag at this sha, as the lightweight tag `tagPush` makes. At any other commit the evidence below would
    // be for another commit than the one the tag names. A forge that could not be asked has shown no commit at all.
    const shown = forgeTag()
    if (shown === null) { log(`release: git ls-remote failed ${at}; where ${tag} points on the forge could not be read`); return 1 }
    if (shown !== 'here') {
      log(`release: ${tag} is already a tag and has no release, and the forge does not show it at ${sha}; bump ${MANIFEST} past it, or run this command at the commit the tag names, where release-evidence must answer SUCCESS`)
      return 2
    }
    log(`release: ${tag} is already a tag at ${sha} and has no release; the release resumes`)
  }


  // What release-evidence asks of this clone rather than of CI, asked before anything is checked or leaves this machine
  // (BACKLOG §406). Only the review question since ADR-126 T4: the outside run is asked for once the landing's run is green.
  const local = ran('node', ['scripts/release-evidence.mjs', '--review', sha])
  if (local.status !== 0) {
    for (const line of String(local.stdout ?? '').trim().split('\n')) if (line) log(line)
    log(`release: release-evidence --review exited ${local.status} ${at}; get what it names and commit it, then run again; nothing was checked or pushed`)
    return local.status === 1 ? 1 : 2
  }
  // The full check, then the dead-code scan, both before anything leaves this machine. The check runs here once per release
  // and is never reused (one push per release, one full check right before it: the owner, 2026-10-13); it is recorded in this
  // checkout's ledger, and the landing's pre-merge gate below reuses that pass for this sha instead of a second full run.
  // Its pass counts only if the machine was not contended across it, sampled with qh-check's own `contention`. v3.8.25 was
  // pushed on a pass qh-check had itself recorded as unattributable (CLAUDE.md §18, BACKLOG). A contended pass is taken again
  // once the load is below the core count; a second one stops the release with nothing pushed. A load that cannot be read
  // is not contended.
  // ADR-115: the sample at exit held the run's own load, so every pass on a busy machine read as contended. The end sample
  // is now taken once that load has decayed: the load is read every SETTLE_POLL_MS until it is at or below the core count, and
  // a load still above it at SETTLE_MS is other work.
  // A sha already on main whose full check and scan passed here uncontended has had its one check before its push, and its
  // landing's own run is the full campaign release-evidence reads (ADR-126); nothing leaves this machine after it but the
  // tag. The check and the scan are not taken again for it. Each resumed release re-ran them before asking for its outside
  // run: v3.8.67 ran the full gate four more times after its landing, at load 20-35, and a contended retake stopped the
  // release twice with nothing left to push (the owner, 2026-11-03: "fix this release.mjs"). Both halves are asked: a sha
  // landed by land.mjs alone was never checked here, and a recorded pass on a sha not yet landed is not its check.
  const landedAlready = passes.has(sha) && ran('git', ['merge-base', '--is-ancestor', sha, 'origin/main']).status === 0
  if (landedAlready) log(`release: ${sha} is already on main and its full check and dead-code scan passed here before its push; they are not taken again`)
  const quietNow = () => {
    const sample = load()
    return contention(sample.load, sample.load, sample.cores) !== true
  }
  // A sample is read only while the bound holds: a sleep that resumed late took one outside it (the Codex review of 0c137b89).
  const settled = () => {
    const until = now() + SETTLE_MS
    for (;;) {
      if (now() > until) return false
      if (quietNow()) return true
      sleep(SETTLE_POLL_MS)
    }
  }
  const fullCheck = () => {
    const start = load()
    // A developer selftest can exit zero as PARTIAL when Claude is absent. A release needs the manifest check too.
    const env = { ...process.env, QUALITY_HARNESS_REQUIRE_CLI: '1', QH_SELFTEST_DRY: '0' }
    const status = ran('node', ['plugin/scripts/qh-check.mjs', '--again'], true, env).status
    // A start that cannot be read leaves the pair unjudged, which is not contended, as it was before ADR-115: a settle sample
    // alone is half of a pair (the Codex review of 0c137b89).
    const atStart = contention(start.load, start.load, start.cores)
    return { status, contended: status === 0 && atStart !== null && (atStart || !settled()) }
  }
  let check = landedAlready ? { status: 0, contended: false } : fullCheck()
  if (check.status === 0 && check.contended) {
    log(`release: the check passed on a contended machine ${at}; it is taken again once the load is below the core count`)
    const quiet = waitFor('the load to fall below the core count', () => {
      const sample = load()
      return contention(sample.load, sample.load, sample.cores) === false
    })
    if (!quiet) return 3
    check = fullCheck()
    if (check.status === 0 && check.contended) {
      log(`release: the check passed on a contended machine twice ${at}; nothing was pushed: run again when it is quieter`)
      return 2
    }
  }
  if (check.status !== 0) { log(`release: qh-check exited ${check.status} ${at}; nothing was pushed`); return 1 }
  const scan = landedAlready ? 0 : ran('bash', ['scripts/dead-code-scan.sh'], true).status
  if (scan !== 0) { log(`release: the dead-code scan exited ${scan}${scan === 3 ? ' (a scanner could not run: UNPROVEN)' : ''} ${at}; nothing was pushed`); return 1 }

  // ADR-118: main takes only a sha its required checks passed at, so the sha lands through land/<sha> first. Whether main
  // already has it is land's question, asked once: a second copy here left the first one untested.
  const landed = land({ exec, log, now, sleep, deadline: now() + waitMaxMinutes * 60_000, protection, expectedSha: sha })
  if (landed !== 0) { log(`release: land exited ${landed} ${at}; nothing was dispatched`); return landed }
  if (!landedAlready) passes.add(sha)

  // ADR-126 T5: the landing's own push to land/<sha> is the release's run, and the workflow runs it as the full campaign
  // (a release lands a version with no tag yet, and more than a catalogue pin: the two landings ADR-147 and ADR-146 run
  // without a campaign are neither)
  // (T1), so nothing is dispatched for it; its every job is waited for, the mutation shards included, which land does not
  // wait for. A forge that requires no check takes main straight (ADR-118) and leaves no landing run: only then is the
  // campaign dispatched, on main, unless one already was.
  const listRuns = () => parsed(text('gh', runsOf(sha)) ?? '') ?? []
  const landingRun = run => run.event === 'push' && run.headBranch === `land/${sha}`
  const dispatchedRun = run => run.event === 'workflow_dispatch' && run.headBranch === 'main'
  const releaseRun = run => landingRun(run) || dispatchedRun(run)
  if (!listRuns().some(releaseRun)) {
    // A second dispatch cancels the first: the concurrency group keys on the event (.github/workflows/selftest.yml:20-22).
    const quiet = waitFor('the other dispatched campaign on main to finish', () => {
      const busy = parsed(text('gh', DISPATCHES) ?? '')
      return Array.isArray(busy) && !busy.some(run => run.status !== 'completed')
    })
    if (!quiet) return 3
    const dispatched = ran('gh', ['workflow', 'run', 'selftest.yml', '--ref', 'main']).status
    if (dispatched !== 0) { log(`release: gh workflow run exited ${dispatched} ${at}`); return 1 }
  }
  const done = waitFor(`every job of the release run of ${sha}`, () => {
    const run = listRuns().find(releaseRun)
    return run?.status === 'completed' ? run : null
  })
  if (!done) return 3

  let evidence = null
  const cleared = waitFor(`release-evidence to say the run of ${sha} is finished`, () => {
    evidence = ran('node', ['scripts/release-evidence.mjs', sha])
    return evidence.status === 3 ? null : evidence
  })
  if (!cleared) return 3
  for (const line of String(evidence.stdout ?? '').trim().split('\n')) if (line) log(line)
  if (evidence.status !== 0) {
    log(`release: release-evidence exited ${evidence.status} for ${sha}; ${tag} was not tagged`)
    // ADR-126 T5: the outside run is asked for once the landing's run is green, which is now. A script cannot reach another
    // session, so it says what to send (CLAUDE.md §18), and the release resumes when the attestation is filed.
    // ADR-138: the release run's own outside run answers when nothing the readers say changed; this request is for the case
    // it changed (release-evidence's reason above names the corpora and the lines) or the artifact could not be checked.
    if (/nobody outside has run the readers|What the readers say changed|outside run could not be checked/.test(String(evidence.stdout ?? ''))) {
      log(`release: ask an outside runner, on a corpus this repository does not own, to run at ${sha}: git fetch origin `
        + `land/${sha} (or main), check it out, then from their repository's root \`node <checkout>/plugin/scripts/corpus-probe.mjs `
        + `--json > new.json\` and \`node <checkout>/plugin/scripts/corpus-probe.mjs --attest <shape label> new.json --since `
        + `<their report at the last tag>\`, and read the changed lines named above with them. File what they paste with \`node scripts/attest-import.mjs <message>\`, then run again.`)
    }
    return evidence.status === 1 ? 1 : 2
  }
  // BACKLOG §475.2: release-evidence chooses its own run at the sha (the newest, a dispatch on a tie), which need not be the
  // run waited for above, nor the newest of any listing taken here: a tie, or a run deleted between listings, makes them
  // differ (the Codex review of 26dbf7dee). So the assets come from the run and attempt it says it judged, and a success that
  // names none, or names another sha, publishes nothing (ADR-126 Decision 1: one run per release).
  const judged = /^release-evidence judged run ([1-9]\d*) attempt ([1-9]\d*) at ([0-9a-f]{40})$/m.exec(String(evidence.stdout ?? ''))
  if (!judged || judged[3] !== sha) {
    log(`release: release-evidence cleared ${sha} without naming the run and attempt it judged at this sha ${at}; nothing was published`)
    return 2
  }
  const [, judgedRun, judgedAttempt] = judged
  const prepared = ran('node', ['scripts/release-assets.mjs', judgedRun, sha, judgedAttempt])
  const assets = prepared.status === 0 ? parsed(prepared.stdout) : null
  const expectedAssets = [...CORE_TARGETS.map(([os, arch]) => coreAsset(os, arch)), 'SHA256SUMS.txt', PLUGIN_ARCHIVE, PLUGIN_RECEIPT].sort()
  const names = Array.isArray(assets) && assets.every(file => typeof file === 'string')
    ? assets.map(file => file.split(/[\\/]/).pop()).sort() : []
  if (JSON.stringify(names) !== JSON.stringify(expectedAssets)) {
    log(`release: native assets could not be verified ${at}: ${String(prepared.stderr ?? '').trim() || 'the complete asset set was not returned'}`)
    return 1
  }
  // A re-run keeps the run id and adds an attempt, and a download takes the run's artifacts as they are then. Attempts only
  // grow, so the attempt it judged still being the run's latest once the assets are downloaded means no re-run touched them.
  const attempt = parsed(text('gh', ['run', 'view', judgedRun, '--json', 'attempt,headSha']) ?? '')
  if (String(attempt?.attempt) !== judgedAttempt || attempt?.headSha !== sha) {
    log(`release: run ${judgedRun} is at attempt ${attempt?.attempt ?? 'that could not be read'}, not the attempt ${judgedAttempt} release-evidence judged ${at}; nothing was published: run again`)
    return 2
  }
  const notes = notesFile ? ['--notes-file', notesFile] : ['--generate-notes']
  // ADR-147 Decision 6: the tag is made here, at the sha the evidence just cleared, by a push that cannot move a ref that
  // exists, and the release is created only from a tag the forge has. The forge ignores `--target` for such a tag. It
  // stays for one case: a tag deleted after gh's own lookup is made by the forge at this sha, not at main's tip.
  const tagPushed = ran('git', tagPush(sha, tag)).status
  if (tagPushed !== 0) { log(`release: git push of ${tag} at ${sha} exited ${tagPushed}: the forge has that tag at another commit, or refused it; nothing was published`); return 1 }
  // Whatever the push took its source to be, the release is created only once the forge shows the tag at this sha. This
  // is the bound on that question: two review rounds each found one more way git resolves a source (a ref named like
  // the sha, a replace ref), and what the forge then shows is the one answer that does not depend on how.
  if (forgeTag() !== 'here') { log(`release: after its push the forge does not show ${tag} at ${sha}, or could not be asked; nothing was published`); return 1 }
  const created = ran('gh', ['release', 'create', tag, '--target', sha, '--latest', '--verify-tag', ...notes, ...assets], true).status
  if (created !== 0) { log(`release: gh release create exited ${created} for ${tag} at ${sha}; the tag was pushed at that sha, and running again resumes or names what is in the way`); return 1 }
  log(`release: ${tag} released at ${sha}`)
  return catalogue()
}

function option(argv, name) {
  const index = argv.indexOf(name)
  return index >= 0 ? argv[index + 1] : undefined
}

if (isMainModule(import.meta.url)) {
  const argv = process.argv.slice(2)
  const known = new Set(['--wait-max', '--notes-file'])
  const unknown = argv.filter((word, index) => word.startsWith('--') && !known.has(word) && !known.has(argv[index - 1]))
  if (unknown.length || argv.includes('--help')) {
    process.stderr.write('usage: node scripts/release.mjs [--wait-max <minutes>] [--notes-file <path>]\n')
    process.exit(argv.includes('--help') ? 0 : 2)
  }
  const minutes = Number(option(argv, '--wait-max') ?? 90)
  const exec = (cmd, args, { stream, timeout, env }) => {
    const run = spawnSync(cmd, args, { encoding: 'utf8', stdio: stream ? 'inherit' : ['ignore', 'pipe', 'pipe'], env, timeout, windowsHide: true })
    return { status: run.error ? 1 : run.status ?? 1, stdout: run.stdout ?? '', stderr: run.stderr ?? '' }
  }
  const pause = new Int32Array(new SharedArrayBuffer(4))
  process.exit(release({
    exec, waitMaxMinutes: Number.isFinite(minutes) && minutes > 0 ? minutes : 90, notesFile: option(argv, '--notes-file') ?? null,
    sleep: ms => Atomics.wait(pause, 0, 0, ms),
  }))
}
