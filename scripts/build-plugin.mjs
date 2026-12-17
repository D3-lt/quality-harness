#!/usr/bin/env node
// Package the release commit's plugin and license notices with its verified native artifact.
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { lstatSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { isMainModule } from '../plugin/scripts/main-module.mjs'
import { releaseAssetFiles } from './core-release-assets.mjs'
import { pythonArgv } from './python-interpreter.mjs'

export const PLUGIN_ARCHIVE = 'quality-harness.zip'
export const PLUGIN_RECEIPT = 'quality-harness.zip.json'
const repository = fileURLToPath(new URL('..', import.meta.url))

// The stager generates executable bytes that are not in the plugin subtree.
// Compare the code we will run to the release revision. A different checkout
// may verify an archive only if it would generate the same launchers.
function stagePlugin(directory, at, options) {
  const packages = ['core/cmd/qh-stage', 'core/internal/plugin']
  const files = spawnSync('git', ['ls-tree', '-r', '-z', '--name-only', at, '--', ...packages], options)
  if (files.error || files.status !== 0) throw new Error('plugin packaging sources could not be read')
  const archive = (...paths) => {
    const source = path.join(directory, 'plugin.tar')
    const git = spawnSync('git', ['-c', 'core.autocrlf=false', '-c', 'tar.umask=0022', 'archive', '--format=tar', '--output', source, ...paths], options)
    if (git.error || git.status !== 0) throw new Error('plugin source could not be archived: ' + (git.error?.message ?? git.stderr))
    return source
  }
  // A damaged native revision must not silently ship the raw source tree.
  if (!files.stdout) {
    const manifest = spawnSync('git', ['show', at + ':plugin/.claude-plugin/plugin.json'], options)
    if (manifest.error || manifest.status !== 0) throw new Error('plugin manifest could not be read')
    const { version, license } = JSON.parse(manifest.stdout)
    const legacy = typeof version === 'string' && /^[0-3]\.\d+\.\d+$/.test(version) && (license === undefined || license === 'MIT')
    if (!legacy) throw new Error('missing native stager')
    return archive(at + ':plugin')
  }
  const production = file => !file.endsWith('_test.go')
  const expected = files.stdout.split('\0').filter(Boolean).filter(production).sort()
  const actual = packages.flatMap(pkg => readdirSync(path.join(repository, pkg)).map(file => pkg + '/' + file)).filter(production).sort()
  const mismatch = () => new Error('plugin packaging sources differ from the requested revision: use its checkout')
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw mismatch()
  for (const relative of [...expected, 'core/go.mod', 'core/go.sum', 'scripts/plugin-bundle.py']) {
    const file = path.join(repository, relative)
    const pinned = spawnSync('git', ['show', at + ':' + relative], { ...options, encoding: 'buffer' })
    if (!lstatSync(file).isFile() || pinned.error || pinned.status !== 0 || !readFileSync(file).equals(pinned.stdout)) throw mismatch()
  }
  // A tree ID avoids a commit-level pax header that the native stager rejects.
  const source = archive(at + '^{tree}', '--', 'LICENSE', 'NOTICE', 'plugin/')
  const runtime = path.join(directory, 'runtime.tar')
  const stage = spawnSync('go', ['run', '-C', path.join(repository, 'core'), '-mod=readonly', './cmd/qh-stage', 'archive', source, runtime],
    { ...options, timeout: 300_000, env: { ...process.env, GOWORK: 'off' } })
  if (stage.error || stage.status !== 0) throw new Error('plugin archive could not be staged: ' + (stage.error?.message ?? stage.stderr))
  return runtime
}

export function pluginBundle(assets, output, { root = repository, at, run, verify = false } = {}) {
  if (!/^[0-9a-f]{40}$/.test(at ?? '') || !/^[1-9][0-9]*$/.test(run ?? '')) throw new Error('plugin bundle requires a source commit and CI run')
  releaseAssetFiles(assets, { at, run })
  const directory = mkdtempSync(path.join(os.tmpdir(), 'qh-plugin-source-'))
  const options = { cwd: root, encoding: 'utf8', timeout: 60_000, maxBuffer: 1 << 20, windowsHide: true }
  try {
    const runtime = stagePlugin(directory, at, options)
    const [python, ...prefix] = pythonArgv()
    const packaged = spawnSync(python, [...prefix, fileURLToPath(new URL('plugin-bundle.py', import.meta.url)),
      verify ? 'verify' : 'build', runtime, path.resolve(assets), path.resolve(output)], options)
    if (packaged.error || packaged.status !== 0) throw new Error('plugin bundle did not verify: ' + (packaged.error?.message ?? packaged.stderr))
    const { version, files } = JSON.parse(packaged.stdout)
    if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error('plugin bundle version is invalid')
    return { schema: 'qh-plugin-bundle-v1', version, at, run, files, sha256: createHash('sha256').update(readFileSync(output)).digest('hex') }
  } finally {
    rmSync(directory, { recursive: true, force: true, maxRetries: 2, retryDelay: 20 })
  }
}

if (isMainModule(import.meta.url)) {
  try {
    const [assets, output] = process.argv.slice(2)
    if (!assets || !output) throw new Error('usage: build-plugin.mjs <native assets> <output.zip>')
    const head = spawnSync('git', ['rev-parse', 'HEAD'], { cwd: repository, encoding: 'utf8', timeout: 10_000, windowsHide: true })
    if (head.error || head.status !== 0) throw new Error('source commit could not be read')
    const receipt = pluginBundle(assets, output, { at: head.stdout.trim(), run: process.env.GITHUB_RUN_ID })
    writeFileSync(path.join(path.dirname(output), PLUGIN_RECEIPT), JSON.stringify(receipt, null, 2) + '\n', { flag: 'wx' })
    process.stdout.write(JSON.stringify(receipt) + '\n')
  } catch (error) {
    process.stderr.write('build-plugin: ' + error.message + '\n')
    process.exitCode = 1
  }
}
