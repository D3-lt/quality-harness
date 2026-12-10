// ADR-012 T1. The server is driven the way a client drives it — a real process,
// line-delimited JSON on its stdin, one JSON object per line back on stdout.
// Calling `dispatch()` directly would test the dispatch and not the transport,
// and the framing is exactly where a hand-written JSON-RPC server goes wrong.
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { coreAsset } from '../plugin/scripts/core-assets.mjs'
import { execFile, spawnSync } from 'node:child_process'
import { promisify } from 'node:util'
import { cpSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { remove } from './helpers/remove.mjs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { pythonArgv, runPython } from '../scripts/python-interpreter.mjs'

const testDir = dirname(fileURLToPath(import.meta.url))
const repoRoot = join(testDir, '..')
const server = join(repoRoot, 'plugin', 'bin', 'qh-mcp')

// Windows cannot exec a `#!` script — the spawn returns status `null`, which is
// neither an error nor a failure, and the test then dies on JSON.parse(undefined)
// rather than on the property it is about (CLAUDE.md §7). Name the interpreter.
function talk(requests) {
  const input = requests.map(request => JSON.stringify(request)).join('\n') + '\n'
  const result = runPython([server], { input, encoding: 'utf8', timeout: 60_000 })
  assert.equal(result.error, undefined, `the server did not start: ${result.error}`)
  assert.notEqual(result.status, null,
    `the server was not executed at all (status null); stderr:\n${result.stderr}`)
  const lines = (result.stdout ?? '').split('\n').filter(Boolean)
  return { result, lines, replies: lines.map(line => JSON.parse(line)) }
}

const INIT = {
  jsonrpc: '2.0',
  id: 1,
  method: 'initialize',
  params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'test', version: '0' } },
}

test('initialize returns a serverInfo over a real stdio pipe', () => {
  const { replies } = talk([INIT])
  assert.equal(replies.length, 1)
  const [reply] = replies
  assert.equal(reply.jsonrpc, '2.0')
  assert.equal(reply.id, 1)
  assert.equal(reply.error, undefined, JSON.stringify(reply.error))
  assert.equal(typeof reply.result.serverInfo.name, 'string')
  assert.ok(reply.result.serverInfo.name.length > 0)
  assert.equal(typeof reply.result.serverInfo.version, 'string')
  assert.ok('tools' in reply.result.capabilities, 'a server with no tools capability advertises no tools')
  // The client's protocol version is echoed rather than guessed. Pinning one a
  // client does not speak makes T4's Desktop measurement fail for a reason that
  // has nothing to do with this decision.
  assert.equal(reply.result.protocolVersion, '2025-06-18')
})

test('a client speaking a different protocol revision is answered in its own revision', () => {
  const { replies } = talk([{ ...INIT, params: { ...INIT.params, protocolVersion: '2024-11-05' } }])
  assert.equal(replies[0].result.protocolVersion, '2024-11-05')
  // …and a client that sends none at all still gets a usable handshake.
  const { replies: bare } = talk([{ jsonrpc: '2.0', id: 1, method: 'initialize', params: {} }])
  assert.equal(typeof bare[0].result.protocolVersion, 'string')
  assert.ok(bare[0].result.protocolVersion.length > 0)
})

test('every registered tool is annotated read-only, and nothing can register one that is not', () => {
  const { replies } = talk([INIT, { jsonrpc: '2.0', id: 2, method: 'tools/list' }])
  const listed = replies.find(reply => reply.id === 2)
  const tools = listed.result.tools
  // `every()` over an empty array is true. A server that registered nothing at
  // all would satisfy the read-only claim while providing no tools — the vacuous
  // pass CLAUDE.md §4 names, invisible at 100% coverage.
  assert.ok(tools.length > 0, 'tools/list returned nothing, so the claim below asserts nothing')
  for (const tool of tools) {
    assert.equal(tool.annotations?.readOnlyHint, true, `${tool.name} is not annotated read-only`)
    assert.equal(typeof tool.description, 'string')
    assert.ok(tool.description.length > 0, `${tool.name} has no description`)
    assert.equal(tool.inputSchema?.type, 'object', `${tool.name} declares no argument schema`)
  }

  // The annotation is DERIVED from the registrar, not written per tool. One
  // assignment in the source is what makes that true; a second occurrence means
  // somebody can now set it, and a sibling registrar means somebody can skip it.
  const source = readFileSync(server, 'utf8')
  assert.equal(source.match(/readOnlyHint/g).length, 1,
    'readOnlyHint is set in more than one place, so a tool can now disagree with its registration')
  const registrars = source.match(/^def \w*_?tool\(/gm) ?? []
  assert.deepEqual(registrars, ['def reading_tool('],
    'a second registrar exists, so a tool can be registered without the read-only annotation')
})

test('a malformed request is answered, not crashed on', () => {
  // Three shapes a real client produces when something upstream of it breaks.
  const input = '{not json\n' + JSON.stringify({ jsonrpc: '2.0', id: 2, method: 'no/such/method' })
    + '\n' + JSON.stringify({ jsonrpc: '2.0', id: 3, method: 'tools/call', params: { name: 'nope' } })
    + '\n' + JSON.stringify({ ...INIT, id: 4 }) + '\n'
  const result = runPython([server], { input, encoding: 'utf8', timeout: 60_000 })
  assert.notEqual(result.status, null, `the server was not executed: ${result.stderr}`)
  assert.equal(result.status, 0, `the server died: ${result.stderr}`)
  const replies = result.stdout.split('\n').filter(Boolean).map(line => JSON.parse(line))

  assert.equal(replies[0].error.code, -32700, 'unparseable input is a parse error')
  assert.equal(replies[1].error.code, -32601, 'an unknown method is method-not-found')
  assert.equal(replies[1].id, 2)
  assert.equal(replies[2].error.code, -32602, 'an unknown tool name is invalid params')
  // The server stayed up: the request AFTER the three bad ones is still served.
  assert.equal(replies[3].id, 4)
  assert.equal(replies[3].error, undefined)
})

test('a notification is not answered', () => {
  // A JSON-RPC notification carries no id and must draw no reply. Claude Desktop
  // sends `notifications/initialized` immediately after the handshake; a server
  // that answers it puts an id-less response on the wire and the client reports
  // a protocol violation for something it never asked about.
  const { replies } = talk([INIT, { jsonrpc: '2.0', method: 'notifications/initialized' }])
  assert.equal(replies.length, 1, 'the notification drew a reply')
  assert.equal(replies[0].id, 1)
})

test('nothing but JSON-RPC reaches stdout', () => {
  // A stray print corrupts the stream, and it is the one bug a client reports
  // only as "the server is broken". Assert lines exist first: `every()` over an
  // empty array is true, so a server that printed nothing would pass silently.
  const { lines, replies, result } = talk([
    INIT,
    { jsonrpc: '2.0', method: 'notifications/initialized' },
    { jsonrpc: '2.0', id: 2, method: 'tools/list' },
    { jsonrpc: '2.0', id: 3, method: 'tools/call', params: probeCall },
  ])
  assert.ok(lines.length >= 3, `expected a reply per request, got ${lines.length}`)
  assert.equal(replies.length, lines.length)
  assert.equal(result.status, 0, result.stderr)
})

// One real call, used by the transport tests above. T1 registered a probe tool
// here; T2 replaced it with the five gates, so this is one of those.
const probeCall = {
  name: 'qh_adr_lint',
  arguments: { adr: join(repoRoot, 'tests', 'fixtures', 'ok', 'ADR-001-selftest.md') },
}

test('a registered tool can be called and returns content', () => {
  const { replies } = talk([INIT, { jsonrpc: '2.0', id: 2, method: 'tools/call', params: probeCall }])
  const call = replies.find(reply => reply.id === 2)
  assert.equal(call.error, undefined, JSON.stringify(call.error))
  assert.equal(call.result.isError, false)
  assert.ok(Array.isArray(call.result.content))
  assert.equal(call.result.content[0].type, 'text')
  assert.ok(call.result.content[0].text.length > 0)
})

// --- ADR-012 T2, extended by T5: the reading gates, and the two that must be absent ---

const fixture = join(repoRoot, 'tests', 'fixtures', 'ok')
const bin = join(repoRoot, 'plugin', 'bin')
// T5 (2026-09-04) added the last two, which the record had deferred to BACKLOG
// §33. `qh-root` is the third gate the record calls safe and is deliberately NOT
// here: it answers "which installed copy is newest ON THIS MACHINE", and over MCP
// that machine is the SERVER's, not the caller's — an answer about a different
// thing than the caller believes, which is the defect ADR-031 exists to prevent.
const READING_GATES = ['qh_adr_lint', 'qh_adr_next', 'qh_adr_debt', 'qh_adr_judge', 'qh_arch_lint',
  'qh_adr_retire_check', 'qh_postmortem_verify', 'qh_adr_context', 'qh_orientation',
  'qh_adr_show', 'qh_adr_state', 'qh_adr_graph_conflicts', 'qh_adr_graph_candidates', 'qh_adr_index_status']

// The server captures the gate in Python's text mode, which translates CRLF to
// LF; Node's spawnSync captures the bytes as written. So on Windows the same
// output compares unequal, and `split('\n')[0]` leaves a trailing \r that is in
// one side and not the other. Both sides are normalized before comparison, and
// what "verbatim" therefore means is: the gate's own text, its line endings
// spelled the way the platform reading it spells them. Nothing else is touched.
// Found by CI on 2026-08-29 — two tests red on windows-latest and green on the
// two platforms a laptop can run (CLAUDE.md §7).
const lf = text => text.replace(/\r\n/g, '\n')

function list() {
  const { replies } = talk([INIT, { jsonrpc: '2.0', id: 2, method: 'tools/list' }])
  return replies.find(reply => reply.id === 2).result.tools
}

function call(name, args) {
  const { replies } = talk([INIT, { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name, arguments: args } }])
  return replies.find(reply => reply.id === 2)
}

test("every reading gate is listed, and calling it returns that gate's own output", () => {
  const listed = list().map(tool => tool.name).sort()
  assert.deepEqual(listed, [...READING_GATES].sort(),
    'tools/list must name exactly the gates that never execute corpus content')

  // One end-to-end call per tool, compared against the same gate run directly.
  // Deleting any single reading_tool() call turns exactly this assertion red.
  const invocations = [
    ['qh_adr_lint', { adr: join(fixture, 'ADR-001-selftest.md'), tasks_dir: join(fixture, 'tasks') },
      'adr-lint', [join(fixture, 'ADR-001-selftest.md'), join(fixture, 'tasks')]],
    ['qh_adr_next', { path: join(fixture, 'tasks'), all: true }, 'adr-next', [join(fixture, 'tasks'), '--all']],
    ['qh_adr_debt', { dirs: [fixture] }, 'adr-debt', [fixture]],
    ['qh_adr_judge', { adr: join(fixture, 'ADR-001-selftest.md') }, 'adr-judge', [join(fixture, 'ADR-001-selftest.md')]],
    ['qh_arch_lint', { doc: join(fixture, 'architecture.md') }, 'arch-lint', [join(fixture, 'architecture.md')]],
    ['qh_adr_retire_check', { archive_readme: join(fixture, 'adr-archive', 'README.md') },
      'adr-retire-check', [join(fixture, 'adr-archive', 'README.md')]],
    ['qh_postmortem_verify', { files: [join(fixture, 'postmortem-selftest.md')] },
      'postmortem-verify', [join(fixture, 'postmortem-selftest.md')]],
  ]
  for (const [tool, args, gate, argv] of invocations) {
    const reply = call(tool, args)
    assert.equal(reply.error, undefined, `${tool}: ${JSON.stringify(reply.error)}`)
    const text = reply.result.content.map(part => part.text).join('')
    const direct = runPython([join(bin, gate), ...argv], { encoding: 'utf8', timeout: 60_000 })
    assert.notEqual(direct.status, null, `${gate} was not executed`)
    assert.ok(lf(text).includes(lf(direct.stdout).trim().split('\n')[0]),
      `${tool} did not return the gate output\nMCP:\n${text}\ndirect:\n${direct.stdout}`)
  }
})

test('qh_adr_next advertises the corpus root and reports tasks across its records', () => {
  const tool = list().find(entry => entry.name === 'qh_adr_next')
  assert.match(tool.inputSchema.properties.path.description, /corpus root/i)
  const help = runPython([join(bin, 'adr-next'), '--help'], { encoding: 'utf8', timeout: 60_000 })
  assert.equal(help.status, 0, help.stderr)
  assert.match(help.stdout, /^Usage:.*corpus-root/m)

  const corpus = join(repoRoot, 'tests', 'fixtures', 'corpora', 'php-multi-root', 'docs', 'adr')
  const reply = call('qh_adr_next', { path: corpus, all: true })
  assert.equal(reply.error, undefined, JSON.stringify(reply.error))
  const text = reply.result.content[0].text
  assert.match(text, /^adr-next exit 0/)
  assert.match(text, /ADR-001-notes-can-be-pinned\s+READY\s+T1\b/)
  assert.match(text, /ADR-002-a-note-needs-a-title\s+done\s+T1\b/)
})

test('qh_orientation returns the SessionStart orientation for a directory, and names its absence (BACKLOG §136)', () => {
  const reply = call('qh_orientation', { directory: repoRoot })
  assert.equal(reply.error, undefined, JSON.stringify(reply.error))
  const text = reply.result.content.map(part => part.text).join('')
  assert.match(text, /^orientation\.mjs exit 0/)
  assert.match(text, /Verification: this project's own check is/)
  const direct = spawnSync(process.execPath, [join(repoRoot, 'plugin', 'scripts', 'orientation.mjs'), repoRoot], { encoding: 'utf8', timeout: 60_000 })
  assert.ok(lf(text).includes(lf(direct.stdout).trim().split('\n')[0]))
  // A directory with nothing to orient says so; a missing directory could not run.
  const bare = mkdtempSync(join(tmpdir(), 'qh-orient-'))
  assert.match(call('qh_orientation', { directory: bare }).result.content[0].text, /Nothing to orient in/)
  assert.match(JSON.stringify(call('qh_orientation', { directory: join(bare, 'nope') })), /could not run/)
  // The registrar validates `required` before the handler runs, so a missing
  // directory is the schema's refusal, not the tool's.
  assert.match(JSON.stringify(call('qh_orientation', {})), /requires 'directory'/)
})

// ADR-099 T1: the orientation names no ready task, so the description an MCP client reads before calling it must not
// promise one. The control: it still names what the orientation does say.
test("qh_orientation's description names what the orientation says, and no ready task", () => {
  const tool = list().find(entry => entry.name === 'qh_orientation')
  assert.ok(tool, 'qh_orientation is listed')
  assert.match(tool.description, /the project's own check and how the gates treat it/, tool.description)
  assert.match(tool.description, /stale standalone copy/, tool.description)
  assert.doesNotMatch(tool.description, /in flight|ready task/i, tool.description)
})

test('qh_adr_context answers which decisions govern a path, from the repository the path is in (BACKLOG §135)', () => {
  // The one JavaScript tool: run through node, with the corpus root derived from
  // the path, because the server's cwd is nobody's repository. Compared with the
  // script run directly from that root.
  const target = join(repoRoot, 'plugin', 'scripts', 'lifecycle.mjs')
  const reply = call('qh_adr_context', { paths: [target] })
  assert.equal(reply.error, undefined, JSON.stringify(reply.error))
  const text = reply.result.content.map(part => part.text).join('')
  const direct = spawnSync(process.execPath, [join(repoRoot, 'plugin', 'scripts', 'adr-context.mjs'), target],
    { cwd: repoRoot, encoding: 'utf8', timeout: 60_000 })
  assert.equal(direct.status, 0, direct.stderr)
  assert.match(direct.stdout, /GOVERNS/, 'the fixture must be governed by something for this to mean anything')
  assert.ok(lf(text).includes(lf(direct.stdout).trim().split('\n')[0]), `MCP:\n${text}\ndirect:\n${direct.stdout}`)
  assert.match(text, /^adr-context\.mjs exit 0/)

  // A path with no repository above it is a tool that could not run, not an
  // empty answer.
  const nowhere = call('qh_adr_context', { paths: [tmpdir()] })
  const said = JSON.stringify(nowhere)
  assert.match(said, /could not run/)
  // JSON output is the script's own JSON.
  const asJson = call('qh_adr_context', { paths: [target], json: true })
  assert.match(asJson.result.content[0].text, /"governing"/)
})

test('no tool executes text the corpus supplies', () => {
  const tools = list()
  // `not any(...)` over an empty registry is true, and a server that registered
  // nothing would satisfy the boundary while providing no boundary at all.
  assert.ok(tools.length > 0, 'the registry is empty, so the assertion below asserts nothing')
  assert.ok(tools.some(tool => tool.name === 'qh_adr_lint'), 'the registry is not the real one')

  for (const tool of tools) {
    for (const forbidden of ['adr-verify', 'spec-verify', 'adr_verify', 'spec_verify']) {
      assert.ok(!JSON.stringify(tool).includes(forbidden), `${tool.name} names ${forbidden}`)
    }
  }
  // Asserted against the source as well, so a future author cannot satisfy the
  // registry half by renaming the tool while still spawning the gate.
  const source = readFileSync(server, 'utf8')
  assert.ok(!/adr-verify|spec-verify/.test(source),
    'the server names a gate that executes text the corpus supplies; over MCP the client names the file')
})

test('a gate is spawned through the interpreter, never as a bare path', () => {
  // A `#!` spawn works on the developer's machine and returns status `null` on
  // the platform CI blocks on — neither an error nor a failure. Read the argv
  // the server would use rather than trusting the code to be right.
  const probe = [
    'import importlib.machinery, importlib.util, json, sys',
    `loader = importlib.machinery.SourceFileLoader("qh", ${JSON.stringify(server)})`,
    'spec = importlib.util.spec_from_loader("qh", loader)',
    'module = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(module)',
    'print(json.dumps([module._gate_argv("adr-lint", ["x"]), sys.executable]))',
  ].join('\n')
  // -B: importing the server as a module would otherwise leave a __pycache__
  // beside the gates, and a .pyc embeds the absolute source path — which is a
  // personal filesystem path inside the plugin tree (CLAUDE.md §6).
  const result = runPython(['-B', '-c', probe], { encoding: 'utf8', timeout: 60_000 })
  assert.notEqual(result.status, null, result.stderr)
  assert.equal(result.status, 0, result.stderr)
  const [argv, executable] = JSON.parse(result.stdout)
  assert.equal(argv[0], executable, 'the gate is spawned as a bare path, which returns null on Windows')
  assert.ok(argv[1].endsWith('adr-lint'), argv[1])
  assert.deepEqual(argv.slice(2), ['x'])
})

test('every argument a handler honours is declared in that tool schema', () => {
  // An argument the handler accepts and the schema never advertises works for
  // anyone who sends it and is invisible to anyone who reads the tool list.
  const declared = Object.fromEntries(list().map(tool => [tool.name, tool.inputSchema]))
  for (const name of READING_GATES) {
    assert.equal(declared[name].type, 'object', name)
    assert.equal(declared[name].additionalProperties, false,
      `${name} accepts arguments it does not declare`)
    assert.ok(Object.keys(declared[name].properties).length > 0, `${name} declares no arguments`)
  }
  // An undeclared argument is refused rather than silently honoured.
  const reply = call('qh_adr_lint', { adr: join(fixture, 'ADR-001-selftest.md'), bogus: 'x' })
  assert.ok(reply.error || reply.result.isError, 'an undeclared argument was accepted')
})

// --- ADR-012 T3: which channel a run uses -----------------------------------

// A finding is content; the error channel is reserved for a gate that could not
// run. Both halves are asserted here, and they must both run: a server hard-coded
// to `isError: false` passes the first alone, and one hard-coded to `true` passes
// the second alone. Only the pair measures the decision.
test('a gate that ran and found something returns content, and one that could not run does not', () => {
  const dir = mkdtempSync(join(tmpdir(), 'qh-mcp-'))
  const incomplete = join(dir, 'ADR-999-incomplete.md')
  // Enough of a record to be recognised and not enough to pass: adr-lint reports
  // findings and exits 1. That is a gate that WORKED.
  writeFileSync(incomplete, '# ADR-999: a record with nothing behind it\n\n**Status:** Proposed\n')

  const found = call('qh_adr_lint', { adr: incomplete })
  assert.equal(found.error, undefined, `a gate with findings must not reach the error channel: ${JSON.stringify(found.error)}`)
  assert.equal(found.result.isError, false, 'findings are advice, not a broken tool')
  const text = found.result.content.map(part => part.text).join('')
  assert.match(text, /exit 1/, 'the exit code must be stated, not left to be inferred from output')

  // The other half: a path that is not there. The gate could not run, and that is
  // not the same answer as "ran and found nothing" (ADR-005).
  const absent = call('qh_adr_lint', { adr: join(dir, 'ADR-000-not-here.md') })
  assert.ok(absent.error, 'a path that does not exist must not come back as a clean run')
  assert.match(absent.error.message, /could not|does not exist/i, absent.error.message)
  assert.doesNotMatch(absent.error.message, /\bfailed\b/i,
    'a gate that could not run must not borrow the vocabulary of one that ran (ADR-005)')
  assert.ok(absent.error.message.includes('ADR-000-not-here.md'), 'the error must name what was attempted')
})

// BACKLOG §409's sibling: the error names the path it could not reach, and one under the home directory as `~/…`.
test('a path the server could not reach is named under the home directory as ~', () => {
  const home = mkdtempSync(join(tmpdir(), 'qh-mcp-home-'))
  try {
    const input = [INIT, { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'qh_adr_lint', arguments: { adr: join(home, 'ADR-000-not-here.md') } } }]
      .map(request => JSON.stringify(request)).join('\n') + '\n'
    const result = runPython([server], { input, encoding: 'utf8', timeout: 60_000, env: { ...process.env, HOME: home, USERPROFILE: home } })
    const reply = (result.stdout ?? '').split('\n').filter(Boolean).map(line => JSON.parse(line)).find(answer => answer.id === 2)
    assert.match(reply.error.message, /no such path ~\/ADR-000-not-here\.md/, reply.error.message)
    assert.ok(!reply.error.message.includes(home), reply.error.message)
    // The rest of the class: a path with no repository above it, and a server copied without its gates or scripts.
    const plugin = join(home, 'plug')
    mkdirSync(join(plugin, 'bin'), { recursive: true })
    mkdirSync(join(plugin, 'lib'))
    mkdirSync(join(plugin, '.claude-plugin'))
    writeFileSync(join(home, 'g.md'), '# x\n')
    cpSync(server, join(plugin, 'bin', 'qh-mcp'))
    cpSync(join(repoRoot, 'plugin', 'lib', 'fence.py'), join(plugin, 'lib', 'fence.py'))
    cpSync(join(repoRoot, 'plugin', '.claude-plugin', 'plugin.json'), join(plugin, '.claude-plugin', 'plugin.json'))
    const ask = (binary, name, args) => {
      const asked = [INIT, { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name, arguments: args } }]
        .map(request => JSON.stringify(request)).join('\n') + '\n'
      const ran = runPython([binary], { input: asked, encoding: 'utf8', timeout: 60_000, env: { ...process.env, HOME: home, USERPROFILE: home } })
      return (ran.stdout ?? '').split('\n').filter(Boolean).map(line => JSON.parse(line)).find(answer => answer.id === 2).error.message
    }
    assert.match(ask(server, 'qh_adr_context', { paths: [home] }), /no repository root \(\.git or docs\/adr\) above ~$/)
    assert.match(ask(join(plugin, 'bin', 'qh-mcp'), 'qh_adr_lint', { adr: join(home, 'g.md') }), /gate is not installed at ~\/plug\/bin\/adr-lint/)
    assert.match(ask(join(plugin, 'bin', 'qh-mcp'), 'qh_orientation', { directory: home }), /is not installed at ~\/plug\/scripts\/orientation\.mjs/)
  } finally { remove(home) }
})

// ADR-046 T2. A gate that COMPLETED with its own could-not-run code — adr-next
// exit 2 for a missing plugin/lib/record.py (ADR-045 T4) — came back as
// `isError: false` content: "adr-next exit 2 · could not run …" wearing the shape
// of a gate that ran and found something. ADR-012 §2 reserves the error channel
// for exactly this. Driven against a server copied WITHOUT record.py, the shape
// that produces the code; the same copy with record.py beside it answers content.
test('a reading gate that exits its own could-not-run code reaches the client on the error channel, not as content', () => {
  const dir = mkdtempSync(join(tmpdir(), 'qh-mcp-nolib-'))
  try {
    mkdirSync(join(dir, 'lib'))
    mkdirSync(join(dir, '.claude-plugin'))
    cpSync(bin, join(dir, 'bin'), { recursive: true })
    cpSync(join(repoRoot, 'plugin', 'lib', 'fence.py'), join(dir, 'lib', 'fence.py'))
    cpSync(join(repoRoot, 'plugin', '.claude-plugin', 'plugin.json'), join(dir, '.claude-plugin', 'plugin.json'))
    const speak = (name, args) => {
      const input = [INIT, { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name, arguments: args } }]
        .map(request => JSON.stringify(request)).join('\n') + '\n'
      // The Go door needs no lib/record.py, so only the Python path can show the could-not-run code of a copy without it.
      const result = runPython([join(dir, 'bin', 'qh-mcp')], { input, encoding: 'utf8', timeout: 60_000, env: { ...process.env, QH_ADR_LINT: 'py' } })
      assert.equal(result.status, 0, result.stderr)
      return result.stdout.split('\n').filter(Boolean).map(line => JSON.parse(line)).find(reply => reply.id === 2)
    }
    for (const [name, args] of [
      ['qh_adr_next', { path: join(fixture, 'tasks'), json: true }],
      ['qh_adr_lint', { adr: join(fixture, 'ADR-001-selftest.md') }],
    ]) {
      const unrun = speak(name, args)
      assert.ok(unrun.error, `${name}: a gate that exited its could-not-run code is not content: ${JSON.stringify(unrun.result)}`)
      assert.match(unrun.error.message, /^could not run: adr-(next|lint) exit 2 — \[adr-(next|lint)\] could not run: plugin\/lib\/record\.py is not beside/,
        `${name}: the gate's code and its own sentence, verbatim: ${unrun.error.message}`)
      assert.doesNotMatch(unrun.error.message, /\bfailed\b|not satisfied/i, 'not the vocabulary of a gate that ran (ADR-005)')
    }
    // DIRTY: the same server with record.py beside it runs the gate and returns content.
    cpSync(join(repoRoot, 'plugin', 'lib', 'record.py'), join(dir, 'lib', 'record.py'))
    const ran = speak('qh_adr_next', { path: join(fixture, 'tasks'), json: true })
    assert.equal(ran.error, undefined, JSON.stringify(ran.error))
    assert.equal(ran.result.isError, false)
    assert.match(ran.result.content[0].text, /^adr-next exit [03]\n/, ran.result.content[0].text)
  } finally { remove(dir) }
})

test('gate output is returned verbatim', () => {
  // A second opinion about a gate's output is a second gate, and this one has no
  // mutations. Compare against the same gate run directly.
  const adr = join(fixture, 'ADR-001-selftest.md')
  const reply = call('qh_adr_lint', { adr, tasks_dir: join(fixture, 'tasks') })
  const text = reply.result.content.map(part => part.text).join('')
  const direct = runPython([join(bin, 'adr-lint'), adr, join(fixture, 'tasks')],
    { encoding: 'utf8', timeout: 60_000 })
  assert.ok(lf(text).includes(lf(direct.stdout)), 'the server modified, summarised or graded the gate output')
  assert.ok(text.includes('exit 0'))
  assert.ok(text.includes(adr), 'the result must name which tree was read')
})

test('a broken invocation is refused, not dressed up as a finding', () => {
  // adr-judge's verdicts are always exit 0; its only non-zero exit is a broken
  // invocation. Spawning it with neither argument would hand back a usage dump
  // with an exit code attached, which reads exactly like a gate that ran and
  // found something. It is the third reason T3's stop condition asks about, and
  // the server's answer is to never produce one.
  const reply = call('qh_adr_judge', {})
  assert.ok(reply.error, 'a broken invocation came back as content')
  assert.match(reply.error.message, /could not run/, reply.error.message)
  // …and the two shapes that ARE valid still reach the gate.
  const rubric = call('qh_adr_judge', { rubric: true })
  assert.equal(rubric.error, undefined, JSON.stringify(rubric.error))
  assert.equal(rubric.result.isError, false)
  const judged = call('qh_adr_judge', { adr: join(fixture, 'ADR-001-selftest.md') })
  assert.equal(judged.error, undefined, JSON.stringify(judged.error))
})

// ADR-012 T5. `adr-retire-check` is the second gate whose non-zero exit can mean
// "you called me wrong" rather than "I found something": given half the --adopt
// pair, or both modes at once, it prints usage and exits 1 — which over MCP is
// indistinguishable from a finding. Same answer as adr-judge: the server never
// produces one.
test('adr-retire-check is refused when the call names no single mode', () => {
  const readme = join(fixture, 'adr-archive', 'README.md')

  for (const [args, needle] of [
    [{}, /needs 'archive_readme'/],
    [{ active_root: fixture }, /needs BOTH/],
    [{ archive_root: fixture }, /needs BOTH/],
    [{ archive_readme: readme, active_root: fixture, archive_root: fixture }, /never both/],
  ]) {
    const reply = call('qh_adr_retire_check', args)
    assert.ok(reply.error, `${JSON.stringify(args)} came back as content, not a refusal`)
    assert.match(reply.error.message, /could not run/, reply.error.message)
    // Refused for THIS reason. A bare "could not run" check would pass on the
    // path-does-not-exist refusal too, which is a different mechanism.
    assert.match(reply.error.message, needle, reply.error.message)
  }

  // Shown capable of the other answer: both valid shapes still reach the gate,
  // so the guard refuses the ambiguity rather than the tool.
  const one = call('qh_adr_retire_check', { archive_readme: readme })
  assert.equal(one.error, undefined, JSON.stringify(one.error))
  assert.equal(one.result.isError, false)
  const pair = call('qh_adr_retire_check',
    { active_root: join(fixture, 'adr'), archive_root: join(fixture, 'adr-archive') })
  assert.equal(pair.error, undefined, JSON.stringify(pair.error))
  assert.equal(pair.result.isError, false)
})

// ADR-046 Follow-ups: adr-judge exits 2 for a named path that exists and could
// not be read (ADR-049), and `_paths` checks existence only — so a directory named
// as `adr` reached the gate and its could-not-run came back as `isError: false`
// content. The file control still answers content.
test('adr-judge that could not read its named path reaches the client as could-not-run', () => {
  const unreadable = call('qh_adr_judge', { adr: fixture })
  assert.ok(unreadable.error, `a gate that could not read its path is not content: ${JSON.stringify(unreadable.result)}`)
  assert.match(unreadable.error.message, /^could not run: adr-judge exit 2 — /, unreadable.error.message)
  const judged = call('qh_adr_judge', { adr: join(fixture, 'ADR-001-selftest.md') })
  assert.equal(judged.error, undefined, JSON.stringify(judged.error))
  assert.equal(judged.result.isError, false)
})

// docs/port/adr-state.md: the adr read tools over a scratch repository, with the adr binary built into a copy of the
// plugin. Writers run in other processes while the server reads: every answer must be whole N-Quads.
test('the adr read tools answer from a scratch repository, and reads during writes always parse', async (t) => {
  if (spawnSync('go', ['version'], { encoding: 'utf8', windowsHide: true, timeout: 60_000 }).status !== 0) {
    t.skip('go is not on PATH, so the adr binary cannot be built')
    return
  }
  const dir = mkdtempSync(join(tmpdir(), 'qh-mcp-adr-'))
  try {
    const plugin = join(dir, 'plugin')
    cpSync(bin, join(plugin, 'bin'), { recursive: true })
    cpSync(join(repoRoot, 'plugin', 'lib'), join(plugin, 'lib'), { recursive: true })
    cpSync(join(repoRoot, 'plugin', '.claude-plugin'), join(plugin, '.claude-plugin'), { recursive: true })
    cpSync(join(repoRoot, 'plugin', 'scripts'), join(plugin, 'scripts'), { recursive: true })
    mkdirSync(join(plugin, 'native'))
    const adrExe = join(plugin, 'native', coreAsset(process.platform, process.arch))
    const built = spawnSync('go', ['build', '-o', adrExe, './cmd/qh'], { cwd: join(repoRoot, 'core'), encoding: 'utf8', windowsHide: true, timeout: 170_000 })
    assert.equal(built.status, 0, built.stderr)
    writeFileSync(adrExe + '.sha256', createHash('sha256').update(readFileSync(adrExe)).digest('hex') + '\n')
    const env = { ...process.env }
    delete env.QUALITY_HARNESS_QH_BIN
    const repo = join(dir, 'a repo')
    mkdirSync(repo)
    const sh = (cmd, args) => {
      const r = spawnSync(cmd, args, { cwd: repo, encoding: 'utf8', windowsHide: true, timeout: 60_000 })
      assert.equal(r.status, 0, `${cmd} ${args.join(' ')}: ${r.stderr}`)
      return r.stdout
    }
    sh('git', ['init', '-q'])
    sh('git', ['-c', 'user.email=t@t', '-c', 'user.name=t', 'commit', '-q', '--allow-empty', '-m', 'init'])
    sh(adrExe, ['adr', 'new', 'Shared work'])
    sh(adrExe, ['adr', 'task', 'add', 'ADR-1', 'One'])
    sh(adrExe, ['adr', 'state', 'claim', 'ADR-1/T1', '--agent', 'a'])

    const ask = async calls => {
      const requests = [INIT, ...calls.map(([name, args], i) => ({ jsonrpc: '2.0', id: i + 2, method: 'tools/call', params: { name, arguments: args } }))]
      const input = requests.map(request => JSON.stringify(request)).join('\n') + '\n'
      const [python, ...prefix] = pythonArgv()
      const request = promisify(execFile)(python, [...prefix, join(plugin, 'bin', 'qh-mcp')], { env, encoding: 'utf8', windowsHide: true, timeout: 120_000 })
      request.child.stdin.end(input)
      const { stdout } = await request
      return stdout.split('\n').filter(Boolean).map(line => JSON.parse(line)).filter(reply => reply.id >= 2)
    }
    const quad = /^<[^>]+> <[^>]+> (<[^>]+>|"(?:[^"\\]|\\.)*") <[^>]+> \.$/
    const body = reply => reply.result.content[0].text.split('\n').slice(3).filter(Boolean)

    const writers = [0, 1, 2, 3].map(async w => {
      for (let k = 0; k < 15; k++) {
        await promisify(execFile)(adrExe, ['adr', 'know', 'add', 'ADR-1/T1', `w${w}.${k}`], { cwd: repo, windowsHide: true, timeout: 60_000 })
      }
    })
    const [replies] = await Promise.all([ask(Array.from({ length: 30 }, () => ['qh_adr_state', { repo }])), ...writers])
    assert.equal(replies.length, 30)
    for (const reply of replies) {
      assert.equal(reply.error, undefined, JSON.stringify(reply.error))
      assert.match(reply.result.content[0].text, /^adr exit 0\n/)
      for (const line of body(reply)) assert.match(line, quad, 'a read during writes saw a broken line')
    }
    const [state, show, index, conflicts, candidates, outside, flag] = await ask([
      ['qh_adr_state', { repo, node: 'agent:a' }],
      ['qh_adr_show', { repo, node: 'ADR-1/T1' }],
      ['qh_adr_index_status', { repo }],
      ['qh_adr_graph_conflicts', { repo }],
      ['qh_adr_graph_candidates', { repo }],
      ['qh_adr_state', { repo: dir }],
      ['qh_adr_show', { repo, node: '--dir' }],
    ])
    assert.equal(body(state).filter(line => line.includes('<qh:claimed_by> "a" <claim>')).length, 1, JSON.stringify(state))
    assert.equal(body(show).filter(line => line.includes('<qh:lesson>')).length, 60, 'every writer line is there and none twice')
    assert.match(show.result.content[0].text, /<qh:task_of> <a:ADR-001>/)
    assert.match(index.result.content[0].text, /state: docs\/adr\/state\.nq, 60 statements/)
    assert.equal(candidates.error, undefined, JSON.stringify(candidates.error))
    assert.match(candidates.result.content[0].text, /^adr exit 0\n/)
    assert.equal(conflicts.error, undefined, JSON.stringify(conflicts.error))
    assert.match(conflicts.result.content[0].text, /^adr exit [013]\n/, 'adr graph is built in, so the tool answers')
    assert.match(outside.error?.message ?? '', /^could not run: adr exit 2 — adr: not inside a git repository/, JSON.stringify(outside))
    assert.match(flag.error?.message ?? '', /is not a node/, JSON.stringify(flag))
    writeFileSync(adrExe + '.sha256', '0'.repeat(64))
    const [damaged] = await ask([['qh_adr_state', { repo }]])
    assert.match(damaged.error?.message ?? '', /checksum differs/)
  } finally { remove(dir) }
})
