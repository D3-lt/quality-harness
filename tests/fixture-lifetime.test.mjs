import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, renameSync, writeFileSync, existsSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { remove } from './helpers/remove.mjs'
import { waitForChange } from './helpers/wait-for-change.mjs'
import { setSuiteEnv, withEnv } from './helpers/environment.mjs'

test('a fixture wait sees an existing result and an atomic replacement after subscribing', async t => {
  const root = mkdtempSync(path.join(os.tmpdir(), 'qh-events-'))
  t.after(() => remove(root))
  const row = path.join(root, 'tasks', 'result')
  mkdirSync(path.dirname(row))
  const pending = waitForChange(root, () => existsSync(row) && 'recorded', 'the row')
  writeFileSync(row + '.new', 'ok')
  renameSync(row + '.new', row)
  assert.equal(await pending, 'recorded')
  assert.equal(await waitForChange(root, () => existsSync(row) && 42, 'an earlier row'), 42)
  await assert.rejects(waitForChange(root, () => { throw new Error('unreadable') }, 'a row'), /unreadable/)
})

test('the fixture deadline fails a missing event without a real sleep', async t => {
  const root = mkdtempSync(path.join(os.tmpdir(), 'qh-missing-'))
  t.after(() => remove(root))
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const failed = assert.rejects(waitForChange(root, () => false, 'a receipt', 3000), /a receipt.*3000/)
  t.mock.timers.tick(3000)
  await failed
})

test('a fixture restores missing, empty and set variables even after an assertion throws', async t => {
  const key = 'QH_ENVIRONMENT_FIXTURE'
  for (const before of [undefined, '', 'set']) {
    await t.test(String(before), () => {
      setSuiteEnv(key, before)
      assert.throws(() => withEnv(key, 'inside', () => {
        assert.equal(process.env[key], 'inside')
        throw new Error('failed check')
      }), /failed check/)
      assert.equal(process.env[key], before)
      assert.equal(withEnv(key, undefined, () => Object.hasOwn(process.env, key)), false)
      assert.equal(process.env[key], before)
    })
  }
})
