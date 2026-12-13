// Reuse the JS job's LCOV stream. The aggregate floor already covers imported
// scripts, but cannot detect a file vanishing when its last importer goes away.
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { isMainModule } from '../plugin/scripts/main-module.mjs'

// Absent from the v4.0.0 CI report (job 150709467775). The runner is excluded
// from the aggregate by coverage.sh. A subprocess has no in-process coverage.
const outside = new Set([
  'scripts/claims-calibrate.mjs',
  'scripts/corpus-metrics.mjs',
  'scripts/eval-compare.mjs',
  'scripts/inverse-assertion-reporter.mjs',
  'scripts/mutate.mjs',
  'scripts/policy-batch.mjs',
  'scripts/policy-launcher.mjs',
  'scripts/policy-results.mjs',
  'scripts/unasserted.mjs',
])
const floor = 90

export function assess(files, lcov) {
  const sources = new Set(files.map(file => file.replaceAll('\\', '/')))
  const seen = new Set()
  let hits = 0, lines = 0, valid = true
  for (const block of lcov.split(/^end_of_record\r?$/m)) {
    const file = /^SF:(.+)$/m.exec(block)?.[1].replaceAll('\\', '/')
    if (!sources.has(file)) continue
    const hit = Number(/^LH:(\d+)$/m.exec(block)?.[1])
    const total = Number(/^LF:(\d+)$/m.exec(block)?.[1])
    if (seen.has(file) || !Number.isSafeInteger(hit) || !Number.isSafeInteger(total) || total < 1 || hit > total) {
      valid = false
      continue
    }
    seen.add(file)
    hits += hit
    lines += total
  }
  const unmeasured = [...sources].filter(file => !seen.has(file))
  const gaps = unmeasured.filter(file => !outside.has(file))
  const pct = lines ? 100 * hits / lines : null
  return { ok: valid && !gaps.length && pct !== null && pct >= floor, valid, pct, unmeasured, gaps }
}

if (isMainModule(import.meta.url)) {
  const files = execFileSync('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard', '--', 'scripts/*.mjs'],
    { encoding: 'utf8', timeout: 30_000, windowsHide: true }).split('\0').filter(Boolean)
  const result = assess(files, readFileSync(process.argv[2], 'utf8'))
  const rate = result.valid && result.pct !== null ? result.pct.toFixed(2) + '%' : 'UNPROVEN'
  console.log(`Maintainer scripts: ${rate} line coverage of measured files (floor ${floor}%).`)
  console.log('Outside the measurement:', result.unmeasured.join(', ') || 'none')
  if (result.gaps.length) console.error('New coverage gaps:', result.gaps.join(', '))
  if (!result.ok && process.argv[3] !== '--report') process.exitCode = 1
}
