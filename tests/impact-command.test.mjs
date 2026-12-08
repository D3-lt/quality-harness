// docs/port/impact.md: `qh-check --fast` without a declared fastCheck asks `qh-impact` for the shell of the tests a change can
// reach. Anything but a clean exit 0 with a script is "does not apply" (null), so today's behaviour stays. The binary is a seam.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { chmodSync, mkdtempSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { impactCommand } from '../plugin/scripts/impact-command.mjs'
import { checkLaunch } from '../plugin/scripts/qh-check.mjs'
import { remove } from './helpers/remove.mjs'

const ran = (status, stdout = '', error) => () => ({ status, stdout, error })

test('impactCommand: exit 0 with a script is an eval line, a path is quoted; every other answer is null', () => {
  const line = (call) => `qh_impact_script=$(${call}) || exit $?; set -e; eval "$qh_impact_script"`
  assert.equal(impactCommand('/r', ran(0, 'go test ./a\n'), 'qh-impact'), line(`qh-impact --repo '/r'`))
  assert.equal(impactCommand("/r/it's", ran(0, 'go test ./a\n'), 'qh-impact'), line(`qh-impact --repo '/r/it'\\''s'`))
  assert.equal(impactCommand('/r', ran(0, 'go test ./a\n'), '/p/qh impact'), line(`'/p/qh impact' --repo '/r'`))
  for (const bad of [ran(3, 'go test ./a\n'), ran(1, 'go test ./a\n'), ran(null, '', new Error('ENOENT')), ran(0, '  \n'), ran(0)]) {
    assert.equal(impactCommand('/r', bad, 'qh-impact'), null)
  }
})

// A probe that fails (exit 2: Hunks could not read a path) falls back to the full check, and says so on stderr with its
// exit and first stderr line; exit 3 (does not apply), exit 0 and a missing binary say nothing.
test('impactCommand: a failing probe prints one advice line and still returns null', () => {
  const said = []
  const warn = (s) => said.push(s)
  assert.equal(impactCommand('/r', () => ({ status: 2, stdout: '', stderr: 'qh-impact: open x: no such file\nmore\n' }), 'qh-impact', warn), null)
  assert.deepEqual(said, ['qh-check: qh-impact probe failed (exit 2: qh-impact: open x: no such file); running the full check\n'])
  said.length = 0
  const enoent = Object.assign(new Error('ENOENT'), { code: 'ENOENT' })
  for (const quiet of [ran(3, ''), ran(0, 'go test ./a\n'), ran(null, '', enoent)]) impactCommand('/r', quiet, 'qh-impact', warn)
  assert.deepEqual(said, [])
})

// The outermost boundary: the line impactCommand returns, launched the way qh-check launches a check. A helper that prints a
// failing command and then a passing one, or that fails when the check runs it, fails the check; a passing script passes.
test('impactCommand: the fast check fails when any printed command fails or the helper itself fails', () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'qh-impact-cmd-'))
  try {
    const helper = (name, body) => {
      const file = path.join(dir, name)
      writeFileSync(file, `#!/bin/sh\n${body}\n`)
      chmodSync(file, 0o755)
      return file
    }
    const exitOf = (exe) => {
      const command = impactCommand(dir, ran(0, 'probe\n'), exe)
      const launch = checkLaunch(command)
      const r = spawnSync(launch.file, launch.args, { shell: launch.shell, cwd: dir, encoding: 'utf8', timeout: 30_000, windowsHide: true })
      assert.equal(r.error, undefined)
      return r.status
    }
    assert.equal(exitOf(helper('pass', "printf '%s\\n' true true")), 0)
    assert.notEqual(exitOf(helper('fail-first', "printf '%s\\n' false true")), 0)
    assert.notEqual(exitOf(helper('fail-sub', "printf '%s\\n' '(cd . && false)' '(cd . && true)'")), 0)
    assert.notEqual(exitOf(helper('helper-fails', "printf '%s\\n' true; exit 3")), 0)
  } finally {
    remove(dir)
  }
})
