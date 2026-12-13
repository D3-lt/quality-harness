#!/usr/bin/env node
// A catalogue can follow a release. No other change, including code at an
// already tagged version, may use another commit's measurements.
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { appendFileSync, lstatSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { isDeepStrictEqual } from 'node:util'
import { isMainModule } from '../plugin/scripts/main-module.mjs'
import { PLUGIN_ARCHIVE, PLUGIN_RECEIPT } from './build-plugin.mjs'
import { landingClass, readFacts, readRelease } from './landing-class.mjs'
import { publishedBundle } from './marketplace-source.mjs'
import { downloadArtifact } from './release-assets.mjs'
import { declaredJobs, evaluateRun, landingIsFullAt, missingJobs } from './release-evidence.mjs'

const REPO = 'D3-lt/quality-harness'
const WORKFLOW = '.github/workflows/selftest.yml'
const positive = n => Number.isSafeInteger(n) && n > 0

function command(spawn, cwd, program, args) {
  const child = spawn(program, args, { cwd, windowsHide: true, timeout: 60_000, encoding: 'utf8', maxBuffer: 8 << 20 })
  if (child.error || child.status !== 0) throw new Error(program + ' could not read ' + args[0] + ': '
    + (child.error?.message ?? child.stderr ?? child.signal ?? child.status))
  return child.stdout
}

// A public checksum and a public receipt alone could agree on a repacked ZIP.
// Match the CI copy from exactly the attempt whose jobs we just checked.
function matchArtifact(receipt, attempt, cwd, spawn) {
  const dir = mkdtempSync(path.join(tmpdir(), 'qh-catalogue-'))
  try {
    downloadArtifact(receipt.run, attempt, 'qh-plugin', dir, spawn, { cwd, env: { ...process.env, GH_REPO: REPO } })
    const read = (file, limit) => {
      const name = path.join(dir, file)
      const stat = lstatSync(name)
      if (!stat.isFile() || stat.size > limit) throw new Error('unexpected CI file: ' + file)
      return readFileSync(name)
    }
    if (!isDeepStrictEqual(JSON.parse(read(PLUGIN_RECEIPT, 16 << 10)), receipt)) throw new Error('CI receipt differs from the release')
    const digest = createHash('sha256').update(read(PLUGIN_ARCHIVE, 64 << 20)).digest('hex')
    if (digest !== receipt.sha256) throw new Error('CI archive differs from the published ZIP')
  } finally {
    rmSync(dir, { recursive: true, force: true, maxRetries: 3 })
  }
}

function parentRun(receipt, cwd, spawn) {
  const parent = receipt.at
  const endpoint = 'repos/' + REPO + '/actions/runs/' + receipt.run
  const api = (...args) => JSON.parse(command(spawn, cwd, 'gh', ['api', ...args]))
  const observe = () => {
    const run = api(endpoint)
    if (!positive(run.id) || String(run.id) !== receipt.run || !positive(run.run_attempt)
      || run.repository?.full_name !== REPO || run.head_repository?.full_name !== REPO
      || run.path !== WORKFLOW || run.head_sha !== parent || run.event !== 'push' || run.head_branch !== 'land/' + parent
      || run.status !== 'completed' || run.conclusion !== 'success') throw new Error('expected a successful release landing for ' + parent)
    return run
  }
  const run = observe()
  const attempt = run.run_attempt
  const pages = api('--paginate', '--slurp', endpoint + '/attempts/' + attempt + '/jobs?per_page=100')
  const jobs = pages.flatMap(page => page.jobs)
  const workflow = command(spawn, cwd, 'git', ['show', parent + ':' + WORKFLOW])
  const expected = declaredJobs(workflow)
  if (!expected?.length || expected.length !== jobs.length || missingJobs(expected, jobs).length
    || pages.some(page => page.total_count !== jobs.length)
    || jobs.some(job => !positive(job.id) || job.head_sha !== parent || job.run_id !== run.id || job.run_attempt !== attempt)
    || new Set(jobs.map(job => job.id)).size !== jobs.length) throw new Error('release jobs are incomplete or from a different attempt')
  // Use one read of the parent's workflow for the matrix and campaign checks.
  const result = evaluateRun({ status: run.status, headSha: run.head_sha, headBranch: run.head_branch, event: run.event, jobs },
    { landingIsFull: landingIsFullAt(parent, () => workflow) })
  if (result.verdict !== 'success') throw new Error('release jobs: ' + result.reason)
  matchArtifact(receipt, attempt, cwd, spawn)
  if (observe().run_attempt !== attempt) throw new Error('release run changed while checking the archive')
  return { parent, run: run.id, attempt, jobs: expected }
}

function onLanding(env, sha) {
  return /^[a-f0-9]{40}$/.test(sha) && env.GITHUB_REPOSITORY === REPO && env.GITHUB_EVENT_NAME === 'push'
    && env.GITHUB_SHA === sha && env.GITHUB_REF === 'refs/heads/land/' + sha
}

// The only producer is the required plugin-validate job in this workflow.
// Each consumer checks its own checkout and job name before selecting a shorter step.
function confirm(job, env, cwd, spawn, log) {
  const proof = JSON.parse(env.QH_CATALOGUE_PROOF)
  const head = command(spawn, cwd, 'git', ['rev-list', '--parents', '-n', '1', 'HEAD']).trim()
  if (!onLanding(env, proof.sha) || head !== proof.sha + ' ' + proof.parent || !positive(proof.run) || !positive(proof.attempt)
    || !Array.isArray(proof.jobs) || !proof.jobs.includes(job)) throw new Error('catalogue proof does not cover this checkout and job')
  log(job + ': unchanged inputs measured at ' + proof.parent + ', run ' + proof.run + ' attempt ' + proof.attempt)
  appendFileSync(env.GITHUB_OUTPUT, 'verified=true\n')
}

export async function main(argv, { cwd = process.cwd(), env = process.env, spawn = spawnSync, request = fetch, log = console.log } = {}) {
  try {
    const [mode, arg] = argv
    if (mode === '--confirm' && arg && argv.length === 2) {
      confirm(arg, env, cwd, spawn, log)
      return 0
    }
    const ci = mode === '--ci' && argv.length === 1
    const replay = mode === '--replay' && (argv.length === 1 || (argv.length === 2 && /^[a-f0-9]{40}$/.test(arg)))
    if (argv.length && !ci && !replay) {
      log('usage: node scripts/catalogue-proof.mjs [--replay [PIN_SHA] | --ci | --confirm JOB]')
      return 2
    }
    if (ci && !onLanding(env, env.GITHUB_SHA)) {
      log('Full checks required. This is not a landing push.')
      return 0
    }
    const revision = replay && arg ? arg : 'HEAD'
    const facts = readFacts(env, cwd, spawn, revision)
    if (!ci) {
      facts.event = 'push'
      facts.sha = facts.head
      facts.ref = 'refs/heads/land/' + facts.head
      if (replay) facts.main = facts.parents?.[0]
    }
    const change = landingClass(facts)
    if (!change.catalogueOnly) {
      log('Full checks required. ' + change.reason)
      return ci ? 0 : 2
    }
    const { version, tags } = readRelease(cwd, spawn, revision)
    const parent = facts.parents[0]
    const entry = JSON.parse(facts.after).plugins.find(item => item.name === 'quality-harness')
    if (entry.version !== version || !tags?.includes(parent + '\trefs/tags/v' + version)) {
      log('Full checks required. The catalogue does not promote its tagged parent.')
      return ci ? 0 : 2
    }
    const { source, receipt } = await publishedBundle(version, { request })
    if (receipt.at !== parent || !isDeepStrictEqual(source, entry.source)) throw new Error('catalogue and published release disagree')
    const proof = { sha: facts.head, ...parentRun(receipt, cwd, spawn) }
    log((replay ? 'Replay only. ' : '') + 'Verified ' + version + ' at ' + proof.parent
      + ', run ' + proof.run + ' attempt ' + proof.attempt + ', ' + proof.jobs.length + ' jobs, SHA-256 ' + source.sha256)
    if (ci) appendFileSync(env.GITHUB_OUTPUT, 'catalogue=' + JSON.stringify(proof) + '\n')
    return 0
  } catch (error) {
    log('catalogue proof failed: ' + error.message)
    return 1
  }
}

if (isMainModule(import.meta.url)) process.exitCode = await main(process.argv.slice(2))
