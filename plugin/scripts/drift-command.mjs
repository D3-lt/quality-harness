// driftReport (docs/port/drift.md): `qh-drift static` over the repository, said as advice after a full check. The binary is
// found where go/install.sh puts it (plugin/bin/go/, beside the gates), else on PATH; a missing binary, a run that could not
// start, or exit 2 is the same answer: null, nothing said. `{"drift": "block"}` in .quality-harness.json makes a finding
// fail an otherwise passing check; any other value (or none) leaves it advice.
import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const BUILT = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'bin', 'go', process.platform === 'win32' ? 'qh-drift.exe' : 'qh-drift')
const SHOWN = 20

export function driftBlocks(root) {
  try { return JSON.parse(readFileSync(path.join(root, '.quality-harness.json'), 'utf8'))?.drift === 'block' } catch { return false }
}

export function driftReport(root, run = spawnSync, exe = existsSync(BUILT) ? BUILT : 'qh-drift') {
  const probe = run(exe, ['static', '--repo', root], { encoding: 'utf8', timeout: 60_000, windowsHide: true })
  if (probe.error || probe.status !== 1) return null
  const found = String(probe.stdout ?? '').split('\n').filter(Boolean)
  if (!found.length) return null
  const lines = found.slice(0, SHOWN)
  if (found.length > SHOWN) lines.push(`+${found.length - SHOWN} more`)
  return { lines, count: found.length, block: driftBlocks(root) }
}
