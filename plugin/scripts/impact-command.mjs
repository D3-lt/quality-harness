// impactCommand (docs/port/impact.md): with no declared fastCheck, `qh-check --fast` runs the tests the change can reach.
// `qh-impact` prints the shell for them and exits 3 when it does not apply (no Go module changed, base unresolved, no
// test would run, a test was found that only the full check can run, or a changed file no selected test reaches); a
// missing binary is the same answer. Null then means today's behaviour. The binary is found where go/install.sh puts it
// (plugin/bin/go/, beside the gates), else on PATH.
import { spawnSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const BUILT = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'bin', 'go', process.platform === 'win32' ? 'qh-impact.exe' : 'qh-impact')
const quote = (s) => `'${s.replaceAll("'", "'\\''")}'`

// A probe that failed (any exit but 0 and 3, or a spawn error other than a missing binary) still means null, so the full
// check runs; one advice line on stderr names its exit and its first stderr line, so that fallback is visible.
export function impactCommand(root, run = spawnSync, exe = existsSync(BUILT) ? BUILT : 'qh-impact', warn = (s) => process.stderr.write(s)) {
  const probe = run(exe, ['--repo', root], { encoding: 'utf8', timeout: 30_000, windowsHide: true })
  if (probe.status !== 0 && probe.status !== 3 && probe.error?.code !== 'ENOENT') {
    const first = String(probe.stderr ?? '').trim().split('\n')[0] || probe.error?.message || 'no stderr'
    warn(`qh-check: qh-impact probe failed (exit ${probe.status ?? probe.signal ?? 'none'}: ${first}); running the full check\n`)
  }
  if (probe.error || probe.status !== 0 || !String(probe.stdout ?? '').trim()) return null
  // The check runs qh-impact again; its own failure there is the check's failure, never an empty script that passes, and
  // `set -e` makes the first failing line of the script the check's exit, not only the last line's.
  return `qh_impact_script=$(${exe === 'qh-impact' ? exe : quote(exe)} --repo ${quote(root)}) || exit $?; set -e; eval "$qh_impact_script"`
}
