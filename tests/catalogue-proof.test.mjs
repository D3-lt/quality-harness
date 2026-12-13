import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import test from 'node:test'
import { main } from '../scripts/catalogue-proof.mjs'
import { remove } from './helpers/remove.mjs'

const repo = 'D3-lt/quality-harness'
const sha = 'd'.repeat(40)
const parent = 'b'.repeat(40)
const version = '5.0.0'
const archive = Buffer.from('exact bytes from CI')
const digest = createHash('sha256').update(archive).digest('hex')
const receipt = { schema: 'qh-plugin-bundle-v1', version, at: parent, run: '42', files: 2, sha256: digest }
const workflow = [
  'jobs:', '  windows:', '    name: windows', '  mutations:', '    name: mutations ${{ matrix.shard }}/2',
  '    strategy:', '      matrix:', '        shard: [0, 1]',
  "          QUALITY_HARNESS_FULL_CAMPAIGN: ${{ github.event_name == 'workflow_dispatch' || (github.event_name == 'push' && startsWith(github.ref, 'refs/heads/land/')) }}",
].join('\n')
const tree = (name, id, mode = '40000') => Buffer.concat([Buffer.from(mode + ' ' + name + '\0'), Buffer.alloc(20, id)])
const url = v => 'https://github.com/' + repo + '/releases/download/v' + v + '/quality-harness.zip'
const catalogue = (v, hash) => JSON.stringify({ plugins: [
  { name: 'quality-harness', version: v, source: { source: 'archive', url: url(v), sha256: hash } },
] }, null, 2) + '\n'

function fixture(t) {
  const cwd = mkdtempSync(path.join(tmpdir(), 'qh-promotion-'))
  t.after(() => remove(cwd))
  const output = path.join(cwd, 'output')
  const env = { GITHUB_REPOSITORY: repo, GITHUB_EVENT_NAME: 'push', GITHUB_REF: 'refs/heads/land/' + sha,
    GITHUB_SHA: sha, GITHUB_OUTPUT: output }
  const run = { id: 42, event: 'push', path: '.github/workflows/selftest.yml', head_sha: parent,
    status: 'completed', conclusion: 'success', run_attempt: 3, head_branch: 'land/' + parent,
    repository: { full_name: repo }, head_repository: { full_name: repo } }
  const jobs = ['windows', 'mutations 0/2', 'mutations 1/2'].map((name, i) => ({
    name, id: i + 1, run_id: 42, run_attempt: 3, head_sha: parent, status: 'completed', conclusion: 'success',
  }))
  const git = {
    'rev-parse HEAD': sha + '\n', 'rev-list --parents -n 1 HEAD': sha + ' ' + parent + '\n',
    'ls-remote origin refs/heads/main': parent + '\trefs/heads/main\n',
    ['cat-file tree ' + parent]: tree('.claude-plugin', 1), ['cat-file tree ' + sha]: tree('.claude-plugin', 2),
    ['cat-file tree ' + '01'.repeat(20)]: tree('marketplace.json', 3, '100644'),
    ['cat-file tree ' + '02'.repeat(20)]: tree('marketplace.json', 4, '100644'),
    ['cat-file blob ' + '03'.repeat(20)]: catalogue('4.0.0', '0'.repeat(64)),
    ['cat-file blob ' + '04'.repeat(20)]: catalogue(version, digest),
    'cat-file blob HEAD:plugin/.claude-plugin/plugin.json': JSON.stringify({ version }),
    ['ls-remote origin refs/tags/v' + version]: parent + '\trefs/tags/v' + version + '\n',
    ['show ' + parent + ':.github/workflows/selftest.yml']: workflow,
  }
  const f = { run, jobs, git, env, log: [], requests: [], downloads: [], archive, receipt: { ...receipt }, public: archive,
    output: () => existsSync(output) ? readFileSync(output, 'utf8') : '' }
  const request = async address => {
    f.requests.push(address)
    if (address === 'https://api.github.com/repos/' + repo + '/releases/tags/v' + version) {
      return Response.json({ tag_name: 'v' + version, draft: false, prerelease: false, target_commitish: parent })
    }
    if (address === url(version) + '.json') return Response.json(receipt)
    assert.equal(address, url(version))
    return new Response(f.public)
  }
  let views = 0
  const spawn = (cmd, args, options) => {
    assert.equal(options.cwd, cwd)
    assert.ok(options.timeout > 0)
    assert.equal(options.windowsHide, true)
    const result = text => ({ status: 0, stdout: options.encoding ? String(text) : Buffer.from(text) })
    if (cmd === 'git') {
      const key = args.join(' ')
      if (git[key] === null) return { status: 1 }
      assert.ok(Object.hasOwn(git, key), key)
      return result(git[key])
    }
    assert.equal(cmd, 'gh')
    const endpoint = 'repos/' + repo + '/actions/runs/42'
    if (args[0] === 'api' && args.includes(endpoint)) {
      views++
      return result(JSON.stringify(views > 1 && f.finalRun ? f.finalRun : run))
    }
    if (args[0] === 'api' && args.includes(endpoint + '/attempts/3/jobs?per_page=100')) {
      assert.ok(args.includes('--paginate') && args.includes('--slurp'))
      return result(JSON.stringify([jobs.slice(0, 2), jobs.slice(2)].map(list => ({ total_count: 3, jobs: list }))))
    }
    assert.deepEqual(args.slice(0, 6), ['run', 'download', '42', '--name', 'qh-plugin-3', '--dir'])
    const dir = args[6]
    f.downloads.push(dir)
    if (f.failed) return { status: 1, stderr: 'unavailable artifact' }
    writeFileSync(path.join(dir, 'quality-harness.zip'), f.archive)
    writeFileSync(path.join(dir, 'quality-harness.zip.json'), JSON.stringify(f.receipt))
    return result('')
  }
  f.call = (argv = ['--ci']) => main(argv, { cwd, env, spawn, request, log: line => f.log.push(line) })
  return f
}

test('a promotion matches a single public ZIP to the complete parent attempt and its artifact', async t => {
  const good = fixture(t)
  assert.equal(await good.call(), 0, good.log.join('\n'))
  const proof = JSON.parse(good.output().trim().replace(/^catalogue=/, ''))
  assert.deepEqual([proof.sha, proof.parent, proof.run, proof.attempt], [sha, parent, 42, 3])
  assert.deepEqual(proof.jobs, good.jobs.map(j => j.name))
  assert.equal(good.requests.length, 3)
  assert.equal(good.downloads.length, 1)
  assert.equal(existsSync(good.downloads[0]), false)
  const wrong = fixture(t)
  wrong.archive = Buffer.from('repacked after release')
  assert.notEqual(await wrong.call(), 0)
  assert.match(wrong.log.join('\n'), /archive|ZIP/)
  assert.equal(wrong.output(), '')
  assert.equal(existsSync(wrong.downloads[0]), false)
})

test('unrelated landings, unreadable Git state and other events keep the ordinary checks', async t => {
  for (const [label, change] of Object.entries({
    'pull request': f => { f.env.GITHUB_EVENT_NAME = 'pull_request' },
    'dispatch': f => { f.env.GITHUB_EVENT_NAME = 'workflow_dispatch' },
    'another repository': f => { f.env.GITHUB_REPOSITORY = 'elsewhere/fork' },
    'another landing': f => { f.env.GITHUB_REF = 'refs/heads/land/' + parent },
    'checkout differs': f => { f.git['rev-parse HEAD'] = parent + '\n' },
    'unreadable main': f => { f.git['ls-remote origin refs/heads/main'] = null },
    'main moved': f => { f.git['ls-remote origin refs/heads/main'] = sha + '\trefs/heads/main\n' },
    'two parents': f => { f.git['rev-list --parents -n 1 HEAD'] = sha + ' ' + parent + ' ' + parent + '\n' },
    'tag points elsewhere': f => { f.git['ls-remote origin refs/tags/v' + version] = sha + '\trefs/tags/v' + version + '\n' },
    'catalogue and code on a tagged version': f => {
      f.git['cat-file tree ' + sha] = Buffer.concat([tree('.claude-plugin', 2), tree('plugin', 7)])
    },
    'a fourth field': f => { f.git['cat-file blob ' + '04'.repeat(20)] = catalogue(version, digest).replace('"plugins":', '"extra": 1, "plugins":') },
    'rollback': f => { f.git['cat-file blob ' + '04'.repeat(20)] = catalogue('3.9.0', '8'.repeat(64)) },
  })) {
    const f = fixture(t)
    change(f)
    assert.equal(await f.call(), 0, label + ': ' + f.log)
    assert.equal(f.output(), '', label)
    assert.equal(f.requests.length, 0, label)
    assert.equal(f.downloads.length, 0, label)
  }
  const ordinary = fixture(t)
  ordinary.git['ls-remote origin refs/heads/main'] = null
  assert.equal(await ordinary.call([]), 2)
  assert.equal(ordinary.output(), '')
})

test('incomplete or conflicting evidence cannot approve a promotion', async t => {
  for (const [label, change] of Object.entries({
    'public archive replaced': f => { f.public = Buffer.from('other') },
    'wrong digest': f => { f.git['cat-file blob ' + '04'.repeat(20)] = catalogue(version, '9'.repeat(64)) },
    'foreign URL': f => { f.git['cat-file blob ' + '04'.repeat(20)] = catalogue(version, digest).replace('github.com', 'other.invalid') },
    'other repository': f => { f.run.repository.full_name = 'other/repository' },
    'other head repository': f => { f.run.head_repository.full_name = 'other/repository' },
    'wrong run': f => { f.run.id++ },
    'not a landing': f => { f.run.event = 'pull_request' },
    'branch mismatch': f => { f.run.head_branch = 'land/' + sha },
    'wrong workflow': f => { f.run.path = '.github/workflows/other.yml' },
    'not the tagged commit': f => { f.run.head_sha = sha },
    'unsuccessful run': f => { f.run.conclusion = 'cancelled' },
    'unknown attempt': f => { delete f.run.run_attempt },
    'incomplete pagination': f => { f.jobs.pop() },
    'duplicate job': f => { f.jobs[1].name = 'windows' },
    'duplicate job id': f => { f.jobs[1].id = 1 },
    'missing job id': f => { delete f.jobs[0].id },
    'other run job': f => { f.jobs[1].run_id++ },
    'previous attempt job': f => { f.jobs[1].run_attempt-- },
    'other head job': f => { f.jobs[1].head_sha = sha },
    'skipped job': f => { f.jobs[0].conclusion = 'skipped' },
    'failed shard': f => { f.jobs[1].conclusion = 'failure' },
    'unfinished job': f => { f.jobs[0].status = 'in_progress' },
    'cached campaign': f => { f.git['show ' + parent + ':.github/workflows/selftest.yml'] = workflow.replace('FULL_CAMPAIGN', 'OTHER') },
    'attempt changed after download': f => { f.finalRun = { ...f.run, run_attempt: 4 } },
    'unreadable CI artifact': f => { f.failed = true },
    'different receipt': f => { f.receipt.files++ },
    'run finished with failure while downloading': f => { f.finalRun = { ...f.run, conclusion: 'failure' } },
  })) {
    const f = fixture(t)
    change(f)
    assert.equal(await f.call(), 1, label + ': ' + f.log)
    assert.match(f.log.join('\n'), /proof failed/, label)
    assert.equal(f.output(), '', label)
    assert.ok(f.downloads.every(dir => !existsSync(dir)), label)
  }
})

test('each consumer checks its own job and checkout, and a local replay never writes CI outputs', async t => {
  const local = fixture(t)
  assert.equal(await local.call([]), 0)
  assert.equal(local.output(), '')
  local.git['ls-remote origin refs/heads/main'] = sha + '\trefs/heads/main\n'
  assert.equal(await local.call([]), 2)
  assert.equal(await local.call(['--replay']), 0)
  assert.match(local.log.at(-1), /Replay only/)
  assert.equal(await local.call(['--replay', '--ci']), 2)
  local.git['rev-parse ' + sha] = sha + '\n'
  local.git['rev-list --parents -n 1 ' + sha] = sha + ' ' + parent + '\n'
  local.git['cat-file blob ' + sha + ':plugin/.claude-plugin/plugin.json'] = JSON.stringify({ version })
  local.git['rev-parse HEAD'] = parent + '\n'
  assert.equal(await local.call(['--replay', sha]), 0)
  assert.equal(await local.call(['--ci', sha]), 2)
  assert.equal(await local.call(['--replay', sha, '--ci']), 2)
  assert.equal(local.output(), '')

  const producer = fixture(t)
  assert.equal(await producer.call(), 0)
  const proof = JSON.parse(producer.output().trim().slice('catalogue='.length))
  const confirm = async (input, name = 'windows', alter = () => {}) => {
    const f = fixture(t)
    f.env.QH_CATALOGUE_PROOF = JSON.stringify(input)
    alter(f)
    return [await f.call(['--confirm', name]), f.output()]
  }
  assert.deepEqual(await confirm(proof), [0, 'verified=true\n'])
  assert.deepEqual(await confirm(proof, 'unmeasured'), [1, ''])
  assert.deepEqual(await confirm({ ...proof, sha: parent }), [1, ''])
  assert.deepEqual(await confirm({ ...proof, parent: sha }), [1, ''])
  assert.deepEqual(await confirm({ ...proof, attempt: 0 }), [1, ''])
  assert.deepEqual(await confirm(proof, 'windows', f => { f.env.GITHUB_EVENT_NAME = 'workflow_dispatch' }), [1, ''])
  assert.deepEqual(await confirm(proof, 'windows', f => { f.git['rev-list --parents -n 1 HEAD'] = null }), [1, ''])
})
