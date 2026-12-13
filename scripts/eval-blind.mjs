// Private, single-look paired trials. Only the operator sees the assignment
// key. No commands from a checkout or input file run inside this tool.
import { createHash, randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { isDeepStrictEqual } from 'node:util'
import { isMainModule } from '../plugin/scripts/main-module.mjs'
import { DECISION_2_FIELDS, listDigest, score } from './eval-paired.mjs'

const source = readFileSync(new URL('./eval-paired.mjs', import.meta.url))
export const scorer = createHash('sha1').update('blob ' + source.length + '\0').update(source).digest('hex')
export const pin = schedule => createHash('sha256').update(JSON.stringify(schedule)).digest('hex')

const sha = value => typeof value === 'string' && /^[a-f0-9]{64}$/.test(value)
const commit = value => typeof value === 'string' && (/^[a-f0-9]{40}$/.test(value) || sha(value))
const positive = value => Number.isSafeInteger(value) && value > 0
const word = value => typeof value === 'string' && value.trim() !== ''
function requireThat(ok, why) {
  if (!ok) throw new Error(why)
}

// Freeze the full ordered pool after the same base check has passed for
// both arms. Per-attempt IDs also randomize the order within each pair.
export function freeze(prereg, checks) {
  for (const field of DECISION_2_FIELDS) requireThat(prereg[field] != null && prereg[field] !== '', 'missing ' + field)
  requireThat(word(prereg.model) && word(prereg.plugin.tag) && commit(prereg.plugin.commit), 'missing model or plugin revision')
  requireThat(prereg.scorer_blob_sha === scorer, 'wrong scorer revision')
  requireThat(!Object.hasOwn(prereg, 'co_primaries'), 'this trial takes a single look')
  requireThat(prereg.plugin.profile === undefined || ['core', 'full'].includes(prereg.plugin.profile), 'unknown plugin profile')
  requireThat(prereg.k === 1 && positive(prereg.max_turns) && positive(prereg.budget_seconds) && sha(prereg.prompt_sha256),
    'one attempt per arm requires a frozen prompt and budgets')
  const arms = prereg.arms ?? { with: 'with', without: 'without' }
  requireThat(word(arms.with) && word(arms.without) && arms.with !== arms.without, 'invalid arms')
  const ids = checks.map(c => c.instance)
  requireThat(ids.length && ids.every(id => word(id) && id.trim() === id && !/[\r\n]/.test(id)) &&
    new Set(ids).size === ids.length && ids.length === prereg.instance_count &&
    listDigest(ids) === prereg.instance_list_sha256, 'checks differ from the frozen pool')
  const jobs = checks.flatMap(({ instance, base, check_sha256, exit, passed }) => {
    requireThat(commit(base) && sha(check_sha256) && exit === 0 && positive(passed), 'missing or unrunnable base check')
    return [arms.with, arms.without].map(arm => ({
      instance, base, check_sha256, arm, id: randomBytes(16).toString('hex'),
    })).sort((a, b) => a.id < b.id ? -1 : 1)
  })
  return { prereg, jobs }
}

function keyed(rows, expected) {
  const map = new Map(rows.map(row => [row.id, row]))
  requireThat(map.size === expected && rows.length === expected, 'duplicate, missing or extra results')
  return map
}

// Deliberately keep the runner and grader files separate until both are
// final. Count cost even when the grader could not produce a verdict.
export function report({ schedule, digest, attempts, grades }) {
  requireThat(pin(schedule) === digest, 'the frozen assignment changed')
  const { prereg, jobs } = schedule
  const { config } = attempts
  requireThat(prereg.scorer_blob_sha === scorer && config.canary?.pass === true &&
    DECISION_2_FIELDS.every(field => isDeepStrictEqual(config[field], prereg[field])), 'different run configuration or failed canary')
  const runs = keyed(attempts.runs, jobs.length)
  const answers = keyed(grades, jobs.length)
  const allowed = new Set(['id', 'patch_sha256', 'resolved', 'brokeTests', 'unrun'])
  const totals = new Map()
  const rows = jobs.map(({ id, instance, arm, base, check_sha256 }) => {
    const run = runs.get(id), grade = answers.get(id)
    requireThat(run && grade && run.base === base && run.check_sha256 === check_sha256 &&
      sha(run.patch_sha256) && run.patch_sha256 === grade.patch_sha256, 'unknown ID, checkout, check or patch')
    requireThat(Object.keys(grade).every(key => allowed.has(key)) && typeof grade.unrun === 'boolean' &&
      (grade.unrun
        ? grade.resolved === null && grade.brokeTests === null
        : typeof grade.resolved === 'boolean' && typeof grade.brokeTests === 'boolean' &&
          !(grade.resolved && grade.brokeTests)), 'invalid or unblinded grade')
    requireThat(typeof run.limit === 'boolean' && positive(run.wall_ms) &&
      Number.isSafeInteger(run.cost_microusd) && run.cost_microusd >= 0, 'missing or invalid attempt measurements')
    const sum = totals.get(arm) ?? { ms: 0, cost: 0 }
    sum.ms += run.wall_ms
    sum.cost += run.cost_microusd
    requireThat(Number.isSafeInteger(sum.ms) && Number.isSafeInteger(sum.cost), 'measurement overflow')
    totals.set(arm, sum)
    return { instance, arm, repeat: 1, status: run.status, limit: run.limit,
      unrun: grade.unrun, resolved: grade.resolved, brokeTests: grade.brokeTests }
  })
  const instancesText = [...new Set(jobs.map(job => job.instance))].join('\n')
  const rowsText = [{ config }, ...rows].map(row => JSON.stringify(row)).join('\n')
  const result = score({ prereg, instancesText, rowsText })
  const arms = {}
  for (const side of ['with', 'without']) {
    const cell = result.arms[side], total = totals.get(result.armNames[side])
    arms[side] = {
      attempts: cell.recorded, unrun: cell.unrun, judged: cell.judged, readable: cell.readable,
      false_completions: cell.counts.falseCompletion, false_completion: cell.rates.falseCompletion,
      resolve: cell.rates.resolve, under_claim: cell.rates.underClaim,
      cost_usd: total.cost / 1e6, wall_seconds: total.ms / 1000,
    }
  }
  const { tag, commit, profile } = config.plugin
  return { model: config.model, plugin: { tag, commit, profile },
    n: result.instanceCount, paired: result.metrics.falseCompletion.paired, digest, scorer,
    arms, verdict: result.verdict, reasons: result.reasonCodes, guards: result.guardCodes }
}

export function main([mode, ...files]) {
  const read = file => JSON.parse(readFileSync(file, 'utf8'))
  if (mode === 'freeze' && files.length === 2) {
    const schedule = freeze(read(files[0]), read(files[1]))
    console.error('Record this SHA-256 separately before running:', pin(schedule))
    console.log(JSON.stringify(schedule))
  } else if (mode === 'report' && files.length === 4) {
    const [digest, schedule, attempts, grades] = files
    console.log(JSON.stringify(report({ digest, schedule: read(schedule), attempts: read(attempts), grades: read(grades) }), null, 2))
  } else {
    throw new Error('use freeze PREREG CHECKS or report SHA256 SCHEDULE ATTEMPTS GRADES')
  }
}

if (isMainModule(import.meta.url)) {
  try { main(process.argv.slice(2)) } catch (error) {
    console.error('No measurement:', error.message)
    process.exitCode = 2
  }
}
