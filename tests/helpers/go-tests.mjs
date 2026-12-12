import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { required } from './require.mjs'

const coreDir = fileURLToPath(new URL('../../core/', import.meta.url))
const goVersion = spawnSync('go', ['version'], { encoding: 'utf8', timeout: 30_000, windowsHide: true })
export const noGo = required('go', goVersion.error || goVersion.status !== 0
  ? `go is not on PATH (${goVersion.error?.code ?? `exit ${goVersion.status}`}), so the Go core cannot be built here` : false)

// Go exits zero when a pattern matches nothing. Require a passing result for every selected name.
export function goTests(names, packages = ['./hooks/']) {
  const ran = spawnSync('go', ['test', '-p=1', '-count=1', '-v', '-run', `^(${names.join('|')})$`, ...packages], {
    cwd: coreDir, encoding: 'utf8', timeout: 600_000, windowsHide: true,
  })
  const said = `${ran.stdout}\n${ran.stderr}`
  assert.equal(ran.status, 0, said.split('\n').slice(-40).join('\n'))
  for (const name of names) assert.match(said, new RegExp(`^--- PASS: ${name} \\(`, 'm'), `${name} did not pass\n${said}`)
}
