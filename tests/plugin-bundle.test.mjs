import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { pluginBundle, PLUGIN_ARCHIVE, PLUGIN_RECEIPT } from '../scripts/build-plugin.mjs'
import { releasePluginFiles } from '../scripts/release-assets.mjs'
import { coreManifest } from '../scripts/native-source.mjs'
import { CORE_TARGETS, coreAsset } from '../plugin/scripts/core-assets.mjs'
import { publishedArchive } from '../scripts/marketplace-source.mjs'
import { runPython } from '../scripts/python-interpreter.mjs'
import { remove } from './helpers/remove.mjs'
import { world } from './helpers/release-world.mjs'

function fixture(t, manifest = { version: '1.2.3' }) {
  const top = mkdtempSync(path.join(os.tmpdir(), 'qh plugin bundle '))
  t.after(() => remove(top))
  const root = path.join(top, 'source'), assets = path.join(top, 'assets'), dist = path.join(top, 'dist')
  for (const dir of [path.join(root, 'plugin', '.claude-plugin'), assets, dist]) mkdirSync(dir, { recursive: true })
  writeFileSync(path.join(root, 'plugin', '.claude-plugin', 'plugin.json'), JSON.stringify({ name: 'quality-harness', ...manifest }) + '\n')
  writeFileSync(path.join(root, 'plugin', 'README.md'), 'Only the committed plugin ships.\n')
  mkdirSync(path.join(root, 'plugin', 'agents'))
  writeFileSync(path.join(root, 'plugin', 'agents', 'qh-fixture.md'), 'A shipped agent fixture.\n')
  writeFileSync(path.join(root, 'private.txt'), 'repository-only')
  const git = (...args) => {
    const answer = spawnSync('git', args, { cwd: root, encoding: 'utf8', timeout: 10_000, windowsHide: true })
    assert.equal(answer.status, 0, answer.stderr)
    return answer.stdout.trim()
  }
  git('init', '-q'); git('config', 'user.email', 'fixture@example.invalid'); git('config', 'user.name', 'Fixture')
  git('config', 'core.autocrlf', 'false')
  git('add', '.'); git('commit', '-qm', 'fixture')
  const at = git('rev-parse', 'HEAD'), run = '123'
  const sums = CORE_TARGETS.map(([os, arch]) => {
    const name = coreAsset(os, arch), bytes = Buffer.from(name)
    writeFileSync(path.join(assets, name), bytes)
    return [name, createHash('sha256').update(bytes).digest('hex')]
  })
  writeFileSync(path.join(assets, 'SHA256SUMS.txt'), coreManifest({ at, sources: 'b'.repeat(64), run }, sums))
  // The release source stays frozen even when HEAD and the working tree move on.
  writeFileSync(path.join(root, 'plugin', 'README.md'), 'later commit')
  git('add', 'plugin/README.md'); git('commit', '-qm', 'later source')
  writeFileSync(path.join(root, 'plugin', 'README.md'), 'uncommitted edit')
  writeFileSync(path.join(root, 'plugin', 'private.txt'), 'untracked')
  return { top, root, assets, dist, at, run, git, output: path.join(dist, PLUGIN_ARCHIVE) }
}

test('the bundle contains exactly the committed plugin and all verified native targets with executable modes', t => {
  const f = fixture(t)
  const receipt = pluginBundle(f.assets, f.output, f)
  writeFileSync(path.join(f.dist, PLUGIN_RECEIPT), JSON.stringify(receipt))
  assert.deepEqual(releasePluginFiles(f.dist, f.assets, f), [f.output, path.join(f.dist, PLUGIN_RECEIPT)])
  assert.equal(receipt.files, 15)
  assert.equal(receipt.version, '1.2.3')
  const checked = runPython(['-c', [
    'import sys,zipfile',
    'with zipfile.ZipFile(sys.argv[1]) as z:',
    ' assert z.read("README.md") == b"Only the committed plugin ships.\\n"',
    ' assert "private.txt" not in z.namelist()',
    ' assert "core" not in z.namelist()',
    ' assert z.getinfo("native/qh-darwin-arm64").external_attr >> 16 & 0o111 == 0o111',
    ' assert z.read("native/qh-windows-amd64.exe") == b"qh-windows-amd64.exe"',
  ].join('\n'), f.output], { encoding: 'utf8', timeout: 10_000, windowsHide: true })
  assert.equal(checked.status, 0, checked.stderr)
  assert.throws(() => pluginBundle(f.assets, f.output, { ...f, at: 'f'.repeat(40) }), /expected source commit/)
  writeFileSync(path.join(f.dist, PLUGIN_RECEIPT), JSON.stringify({ ...receipt, run: '456' }))
  assert.throws(() => releasePluginFiles(f.dist, f.assets, f), /receipt differs/)
  writeFileSync(path.join(f.assets, 'qh-linux-amd64'), 'altered native bytes')
  assert.throws(() => pluginBundle(f.assets, path.join(f.top, 'invalid.zip'), f), /checksum/)
})

test('bundle source bytes and modes ignore checkout line endings and tar umask', t => {
  const f = fixture(t)
  f.git('config', 'core.autocrlf', 'true')
  f.git('config', 'tar.umask', '0077')
  pluginBundle(f.assets, f.output, f)
  const checked = runPython(['-c', [
    'import sys,zipfile',
    'with zipfile.ZipFile(sys.argv[1]) as z:',
    ' assert z.read("README.md") == b"Only the committed plugin ships.\\n"',
    ' assert z.getinfo("README.md").external_attr >> 16 & 0o777 == 0o644',
  ].join('\n'), f.output], { encoding: 'utf8', timeout: 10_000, windowsHide: true })
  assert.equal(checked.status, 0, checked.stderr)
})

test('missing, duplicate, injected, altered and nonexecutable archive entries are refused before release', t => {
  const f = fixture(t)
  pluginBundle(f.assets, f.output, f)
  for (const kind of ['missing', 'duplicate', 'injected', 'altered', 'mode', 'source']) {
    const changed = path.join(f.dist, kind + '.zip')
    copyFileSync(f.output, changed)
    const altered = runPython(['-c', [
      'import sys,zipfile',
      'file,kind=sys.argv[1:]',
      'with zipfile.ZipFile(file) as z: entries=[(i,z.read(i)) for i in z.infolist()]',
      'with zipfile.ZipFile(file,"w") as z:',
      ' for info,data in entries:',
      '  if info.filename=="native/qh-linux-amd64":',
      '   if kind=="missing": continue',
      '   if kind=="mode": info.external_attr=(0o100644 << 16)',
      '   if kind=="altered": data=data.upper()',
      '   if kind=="duplicate": z.writestr(info,data)',
      '  if kind=="source" and info.filename=="README.md": data=b"x"*len(data)',
      '  z.writestr(info,data)',
      ' if kind=="injected": z.writestr("../escape",b"injected")',
    ].join('\n'), changed, kind], { encoding: 'utf8', timeout: 10_000, windowsHide: true })
    assert.equal(altered.status, 0, altered.stderr)
    assert.throws(() => pluginBundle(f.assets, changed, { ...f, verify: true }), /archive/, kind)
  }
  const missing = world({ assetFiles: ['qh-assets/SHA256SUMS.txt'] })
  assert.equal(missing.run(), 1)
  assert.ok(!missing.calls.some(call => call.startsWith('gh release create')))
})

test('a marketplace pin is produced only for a complete public immutable bundle whose checksum verifies', async () => {
  const bytes = Buffer.from('published archive'), sha256 = createHash('sha256').update(bytes).digest('hex')
  const at = 'a'.repeat(40), version = '1.2.3', calls = []
  const release = { tag_name: 'v' + version, draft: false, prerelease: false, target_commitish: at }
  const receipt = { schema: 'qh-plugin-bundle-v1', at, version, run: '123', files: 13, sha256 }
  const request = async url => {
    calls.push(url)
    return new Response(url.includes('api.github.com') ? JSON.stringify(release)
      : url.endsWith('.json') ? JSON.stringify(receipt) : bytes)
  }
  const source = await publishedArchive(version, { request })
  assert.deepEqual(source, { source: 'archive', url: 'https://github.com/D3-lt/quality-harness/releases/download/v1.2.3/quality-harness.zip', sha256 })
  assert.equal(calls.length, 3)
  await assert.rejects(publishedArchive(version, { request: async () => new Response('', { status: 404 }) }), /HTTP 404/)
  release.draft = true
  await assert.rejects(publishedArchive(version, { request }), /public/)
  release.draft = false; receipt.at = 'b'.repeat(40)
  await assert.rejects(publishedArchive(version, { request }), /receipt/)
  receipt.at = at; receipt.sha256 = '0'.repeat(64)
  await assert.rejects(publishedArchive(version, { request }), /checksum/)
  await assert.rejects(publishedArchive(version, { request: async () => new Response('x'.repeat((1 << 20) + 1)) }), /size bound/)
})

function assertReleaseSource(entry) {
  assert.match(entry.version, /^\d+\.\d+\.\d+$/)
  const source = entry.source
  assert.equal(typeof source, 'object', 'a live checkout must not advertise an unpublished plugin version')
  if (source.source === 'archive') {
    assert.equal(source.url, 'https://github.com/D3-lt/quality-harness/releases/download/v' + entry.version + '/quality-harness.zip')
    assert.match(source.sha256, /^[0-9a-f]{64}$/)
    assert.deepEqual(Object.keys(source).sort(), ['sha256', 'source', 'url'])
  } else {
    // Initial migration and rollback may pin a previously published directory-based release.
    assert.equal(source.source, 'git-subdir')
    assert.equal(source.url, 'D3-lt/quality-harness')
    assert.equal(source.path, 'plugin')
    assert.equal(source.ref, 'v' + entry.version)
    assert.match(source.sha, /^[0-9a-f]{40}$/)
    assert.deepEqual(Object.keys(source).sort(), ['path', 'ref', 'sha', 'source', 'url'])
  }
}

test('the catalogue selects one immutable release package and cannot expose the repository or a live checkout', () => {
  const marketplace = JSON.parse(readFileSync(fileURLToPath(new URL('../.claude-plugin/marketplace.json', import.meta.url)), 'utf8'))
  const entries = marketplace.plugins.filter(entry => entry.name === 'quality-harness')
  assert.equal(entries.length, 1)
  assertReleaseSource(entries[0])
  for (const surface of ['.claude-plugin/plugin.json', 'README.md', 'agents', 'bin', 'evals', 'hooks/hooks.json', 'lib', 'scripts', 'skills', 'templates', 'workflows']) {
    assert.ok(existsSync(fileURLToPath(new URL('../plugin/' + surface, import.meta.url))), surface + ' remains in the product source')
  }
  for (const source of ['.', './plugin', { ...entries[0].source, path: '.' }]) {
    assert.throws(() => assertReleaseSource({ ...entries[0], source }))
  }
  assertReleaseSource({ version: '1.2.3', source: { source: 'archive',
    url: 'https://github.com/D3-lt/quality-harness/releases/download/v1.2.3/quality-harness.zip', sha256: 'a'.repeat(64) } })
})

test('a tracked file outside the declared plugin surfaces cannot enter a bundle', t => {
  const f = fixture(t)
  f.git('add', 'plugin/private.txt'); f.git('commit', '-qm', 'unexpected surface')
  f.at = f.git('rev-parse', 'HEAD')
  const manifest = path.join(f.assets, 'SHA256SUMS.txt')
  writeFileSync(manifest, readFileSync(manifest, 'utf8').replace(/^# qh-core-source-v1 [0-9a-f]{40}/, '# qh-core-source-v1 ' + f.at))
  assert.throws(() => pluginBundle(f.assets, f.output, f), /unsupported plugin source entry/)
})

test('a published release stays incomplete until the public catalogue advertises the verified bundle', () => {
  const pending = world({ marketplace: 2 })
  assert.equal(pending.run(), 2)
  assert.ok(pending.state.released)
  assert.match(pending.said.join('\n'), /published.*cold archive install/)
  const resumed = world({ tags: ['v1.0.1'], released: true, marketplace: 2 })
  assert.equal(resumed.run(), 2)
  assert.equal(resumed.calls.some(call => call.startsWith('gh release create')), false)
  const current = world({ tags: ['v1.0.1'], released: true, marketplace: 0 })
  assert.equal(current.run(), 0)
})

test('the marketplace CLI checks the public catalogue instead of trusting an unlanded local pin', t => {
  const top = mkdtempSync(path.join(os.tmpdir(), 'qh marketplace cli '))
  t.after(() => remove(top))
  for (const dir of ['scripts', 'plugin/scripts', '.claude-plugin']) mkdirSync(path.join(top, dir), { recursive: true })
  for (const file of ['scripts/marketplace-source.mjs', 'plugin/scripts/main-module.mjs']) {
    copyFileSync(fileURLToPath(new URL('../' + file, import.meta.url)), path.join(top, file))
  }
  const version = '1.2.3', at = 'a'.repeat(40), bytes = 'published archive'
  const sha256 = createHash('sha256').update(bytes).digest('hex')
  const source = { source: 'archive', url: 'https://github.com/D3-lt/quality-harness/releases/download/v1.2.3/quality-harness.zip', sha256 }
  const current = { name: 'quality-harness', owner: { name: 'Fixture' }, plugins: [{ name: 'quality-harness', version, source }] }
  writeFileSync(path.join(top, '.claude-plugin', 'marketplace.json'), JSON.stringify(current))
  const preload = path.join(top, 'fetch.mjs')
  writeFileSync(preload, [
    'const current = JSON.parse(process.env.QH_PUBLIC_CATALOGUE)',
    'globalThis.fetch = async url => {',
    ' if (process.env.QH_PUBLIC_MISSING === "1") return new Response("", {status:404})',
    ' return new Response(url.includes("api.github.com") ? JSON.stringify(' + JSON.stringify({ tag_name: 'v' + version, target_commitish: at, draft: false, prerelease: false }) + ')',
    ' : url.includes("raw.githubusercontent.com") ? JSON.stringify(current)',
    ' : url.endsWith(".json") ? JSON.stringify(' + JSON.stringify({ schema: 'qh-plugin-bundle-v1', version, at, run: '123', files: 14, sha256 }) + ')',
    ' : ' + JSON.stringify(bytes) + ')',
    '}',
  ].join('\n'))
  const invoke = (catalogue, args, missing = '') => spawnSync(process.execPath,
    ['--import', pathToFileURL(preload).href, path.join(top, 'scripts', 'marketplace-source.mjs'), version, ...args],
    { encoding: 'utf8', timeout: 10_000, windowsHide: true,
      env: { ...process.env, QH_PUBLIC_CATALOGUE: JSON.stringify(catalogue), QH_PUBLIC_MISSING: missing } })
  const old = { ...current, plugins: [{ name: 'quality-harness', version: '1.2.2', source: './plugin' }] }
  const pending = invoke(old, ['--check'])
  assert.equal(pending.status, 2, pending.stderr)
  assert.match(pending.stdout, /pending/)
  const verified = invoke(current, ['--check'])
  assert.equal(verified.status, 0, verified.stderr)
  assert.match(verified.stdout, /advertised/)
  const failed = invoke(current, ['--check'], '1')
  assert.equal(failed.status, 1)
  assert.match(failed.stderr, /HTTP 404/)
  const generated = invoke(old, [])
  assert.equal(generated.status, 0, generated.stderr)
  assert.deepEqual(JSON.parse(generated.stdout), current)
})

test('archive packages retain eval-ignore and LF checkout anchors', t => {
  const f = fixture(t)
  for (const name of ['.gitignore', '.gitattributes']) {
    copyFileSync(fileURLToPath(new URL('../' + name, import.meta.url)), path.join(f.root, name))
  }
  f.git('config', 'core.excludesFile', os.devNull)
  const options = { cwd: f.root, encoding: 'utf8', timeout: 10_000, windowsHide: true }
  const ignored = spawnSync('git', ['check-ignore', '-q', 'plugin/evals/results/probe.json'], options)
  assert.equal(ignored.status, 0, 'eval results stay ignored under the product source')
  const ordinary = spawnSync('git', ['check-ignore', '-q', 'plugin/evals/probe.mjs'], options)
  assert.equal(ordinary.status, 1, 'an ordinary shipped eval is not ignored')
  assert.match(f.git('check-attr', 'eol', '--', 'plugin/bin/adr-lint'), /eol: lf$/)
  assert.match(f.git('check-attr', 'eol', '--', 'LICENSE'), /eol: unspecified$/)
})

test('only legacy manifests can be packaged without a native stager', t => {
  for (const manifest of [{ version: '4.0.0' }, { version: ['1.2.3'] }, { version: '3.0.0', license: 'Apache-2.0' }]) {
    const f = fixture(t, manifest)
    assert.throws(() => pluginBundle(f.assets, f.output, f), /missing native stager/)
    assert.equal(existsSync(f.output), false)
  }
})

test('a native release binds launcher generation to its revision and excludes maintainer implementations', t => {
  const f = fixture(t)
  const pin = () => {
    f.git('commit', '-qm', 'freeze packaging sources')
    const sums = path.join(f.assets, 'SHA256SUMS.txt')
    const next = f.git('rev-parse', 'HEAD')
    writeFileSync(sums, readFileSync(sums, 'utf8').replace(f.at, next))
    f.at = next
  }
  writeFileSync(path.join(f.root, 'LICENSE'), 'release license')
  writeFileSync(path.join(f.root, 'NOTICE'), 'release notice')
  f.git('add', 'LICENSE', 'NOTICE')
  for (const relative of ['core/cmd/qh-stage/main.go', 'core/cmd/qh-stage/install.go',
    'core/cmd/qh-stage/profile.go', 'core/cmd/qh-stage/THIRD_PARTY_NOTICES.txt',
    'core/internal/plugin/gates.go', 'core/go.mod', 'core/go.sum',
    'scripts/plugin-bundle.py', 'plugin/scripts/qh-hook.sh', 'plugin/hooks/hooks.json',
    'plugin/scripts/host-review.mjs', 'plugin/bin/qh-mcp', 'plugin/skills/codex-advise/SKILL.md',
    'plugin/workflows/quality-cycle.js']) {
    const file = path.join(f.root, relative)
    mkdirSync(path.dirname(file), { recursive: true })
    copyFileSync(fileURLToPath(new URL('../' + relative, import.meta.url)), file)
    f.git('add', '--', relative)
  }
  pin()
  writeFileSync(path.join(f.root, 'LICENSE'), 'uncommitted license')
  writeFileSync(path.join(f.root, 'NOTICE'), 'uncommitted notice')
  writeFileSync(path.join(f.root, 'plugin/scripts/qh-hook.sh'), 'uncommitted edit')
  const built = pluginBundle(f.assets, f.output, f)
  assert.deepEqual(pluginBundle(f.assets, f.output, { ...f, verify: true }), built)
  const checked = runPython(['-c', [
    'import sys,zipfile',
    'with zipfile.ZipFile(sys.argv[1]) as z:',
    ' assert z.read("LICENSE") == b"release license"',
    ' assert z.read("NOTICE") == b"release notice"',
    ' assert "scripts/host-review.mjs" not in z.namelist()',
    ' assert z.read("bin/qh-mcp").startswith(b"#!/bin/sh")',
    ' assert b"Get-FileHash" in z.read("bin/qh-mcp.cmd")',
    ' assert z.getinfo("bin/qh").external_attr >> 16 & 0o111 == 0o111',
    ' assert z.read("scripts/qh-hook.sh").startswith(b"#!/bin/sh")',
    ' assert b"host-review.mjs" not in z.read("workflows/quality-cycle.js")',
    ' assert b"host-review --host codex" in z.read("skills/codex-advise/SKILL.md")',
  ].join('\n'), f.output], { encoding: 'utf8', timeout: 10_000, windowsHide: true })
  assert.equal(checked.status, 0, checked.stderr)
  // The committed version alone selects marketplace defaults. A different
  // working copy cannot turn on skills or lifecycle hooks in the release.
  const manifest = 'plugin/.claude-plugin/plugin.json'
  writeFileSync(path.join(f.root, manifest), '{"name":"quality-harness","version":"5.0.0","license":"Apache-2.0"}\n')
  f.git('add', manifest)
  pin()
  // Advance HEAD without changing the release revision or its checksums.
  f.git('commit', '-qm', 'change notices after the release', '--', 'LICENSE', 'NOTICE')
  writeFileSync(path.join(f.root, manifest), '{"name":"quality-harness","version":"4.0.0"}\n')
  const core = path.join(f.dist, 'core.zip')
  const receipt = pluginBundle(f.assets, core, f)
  assert.equal(receipt.version, '5.0.0')
  assert.deepEqual(pluginBundle(f.assets, core, { ...f, verify: true }), receipt)
  const minimal = runPython(['-c', [
    'import json,sys,zipfile',
    'with zipfile.ZipFile(sys.argv[1]) as z:',
    ' assert json.loads(z.read(".claude-plugin/plugin.json"))["license"] == "Apache-2.0"',
    ' with zipfile.ZipFile(sys.argv[2]) as full:',
    '  for name in ("LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.txt"):',
    '   assert z.read(name) == full.read(name) and z.read(name), name',
    ' hooks = json.loads(z.read("hooks/hooks.json"))["hooks"]',
    ' assert list(hooks) == ["PreToolUse"] and hooks["PreToolUse"][0]["hooks"][0]["args"][-1] == "--guards"',
    ' assert not any(n.startswith(("skills/", "agents/", "workflows/", "templates/", "evals/")) for n in z.namelist())',
    ' assert {n for n in z.namelist() if n.startswith("bin/")} == {"bin/" + gate + ext for gate in ("qh", "adr-verify", "adr-lint", "adr-next", "qh-check") for ext in ("", ".cmd")}',
  ].join('\n'), core, f.output], { encoding: 'utf8', timeout: 10_000, windowsHide: true })
  assert.equal(minimal.status, 0, minimal.stderr)
  f.git('rm', '-f', 'NOTICE')
  pin()
  assert.throws(() => pluginBundle(f.assets, core, { ...f, verify: true }), /source could not be archived/)
  const stager = 'core/cmd/qh-stage/main.go'
  writeFileSync(path.join(f.root, stager), 'unrelated code')
  f.git('add', stager)
  pin()
  assert.throws(() => pluginBundle(f.assets, f.output, { ...f, verify: true }), /packaging sources differ/)
})
