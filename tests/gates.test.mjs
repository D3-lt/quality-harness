import assert from 'node:assert/strict'
import {
  chmodSync,
  cpSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  realpathSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from 'node:fs'
import os from 'node:os'
import { delimiter, dirname, join, resolve } from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { remove } from './helpers/remove.mjs'

const testDir = dirname(fileURLToPath(import.meta.url))
const repoRoot = resolve(testDir, '..')
const root = join(repoRoot, 'plugin')
const bin = join(root, 'bin')
const fixture = join(testDir, 'fixtures', 'ok')
// Gates run with implicit-encoding use promoted to a hard error. They decode
// arbitrary child output, so on a cp1252 Windows box a missing `encoding=` puts
// mojibake in the evidence log, or raises UnicodeDecodeError and kills the gate
// instead of letting it judge. Under these flags that class fails the test run.
const env = {
  ...process.env,
  PATH: `${bin}${delimiter}${process.env.PATH ?? ''}`,
  PYTHONWARNDEFAULTENCODING: '1',
  PYTHONWARNINGS: 'error::EncodingWarning',
}

// `tests/gate-regressions.py` is the harness, not a shipped gate: it writes its
// own ASCII fixtures and decodes nothing it did not create, so its implicit
// encoding is not a portability defect and it runs without the flags.
const harnessEnv = { ...env }
delete harnessEnv.PYTHONWARNDEFAULTENCODING
delete harnessEnv.PYTHONWARNINGS

// The gates ship as `#!/usr/bin/env python3` scripts, and Windows cannot exec a
// `#!` script: a bare-name spawn through PATH dies before the gate can judge
// anything, which is BACKLOG item 6 and is why the windows CI job was red for a
// reason that told us nothing about the gates. Production does not reach them by
// bare exec either — the hooks go through Git Bash — so naming the interpreter
// here makes the windows job measure the GATE. On POSIX the PATH lookup and the
// shebang are both real and both stay under test.
// The gates are the extensionless executables; the .cmd files beside them
// are Windows shims that invoke these.
const GATE_NAMES = new Set(readdirSync(bin, { withFileTypes: true })
  .filter(e => e.isFile() && !e.name.includes('.')).map(e => e.name))

function run(command, args, cwd = fixture, input = undefined, spawnEnv = env) {
  const [file, argv] = process.platform === 'win32' && GATE_NAMES.has(command)
    ? ['python3', [join(bin, command), ...args]]
    : [command, args]
  return spawnSync(file, argv, {
    cwd,
    env: spawnEnv,
    input,
    encoding: 'utf8',
    // A hang guard, not a performance assertion: gate-regressions.py took 12.7 s alone
    // at load 11 and passed 60 s twice in full gates at load 18-30 (2026-09-27), killed
    // with nothing on stderr. Sized to outlast contention, not a quiet machine.
    timeout: 180_000,
  })
}

function expectExit(result, status, label) {
  assert.equal(
    result.status,
    status,
    `${label}\nstdout:\n${result.stdout}\nstderr:\n${result.stderr}`,
  )
}

test('all bundled gates accept the conforming corpus', () => {
  expectExit(run('adr-lint', ['ADR-001-selftest.md', 'tasks']), 0, 'adr-lint')
  expectExit(run('spec-verify', ['--draft', 'spec-selftest.md']), 0, 'spec draft')
  expectExit(
    run('spec-verify', ['--spec', '--repo', fixture, 'spec-selftest.md']),
    0,
    'spec ready',
  )
  expectExit(run('arch-lint', ['architecture.md']), 0, 'architecture')
  expectExit(run('postmortem-verify', ['postmortem-selftest.md']), 0, 'postmortem')
  expectExit(run('adr-retire-check', ['adr-archive/README.md']), 0, 'archive')
})

test('placeholder and invalid artifacts are rejected', () => {
  // A template is never a record, whatever its name (ADR-092 Decision 1): not-recognised, exit 2.
  expectExit(run('adr-lint', [join(root, 'templates', 'adr-template.md')]), 2, 'ADR template')
  // Its twin outside a templates directory is linted for its placeholders, and fails.
  const looseTemplate = mkdtempSync(join(os.tmpdir(), 'quality-harness-adr-template-'))
  writeFileSync(join(looseTemplate, 'adr-template.md'), readFileSync(join(root, 'templates', 'adr-template.md')))
  expectExit(run('adr-lint', [join(looseTemplate, 'adr-template.md')], looseTemplate), 1, 'ADR template outside templates/')
  rmSync(looseTemplate, { recursive: true, force: true })
  expectExit(run('spec-verify', ['--spec', join(root, 'templates', 'spec-template.md')]), 1, 'spec template')
  expectExit(run('arch-lint', [join(root, 'templates', 'architecture-template.md')]), 1, 'architecture template')
  expectExit(run('postmortem-verify', [join(root, 'templates', 'adr-template.md')]), 1, 'non-postmortem')
  expectExit(run('adr-debt', [join(root, 'templates')]), 1, 'template debt')
})

test('adr-verify executes acceptance and writes digest-bound evidence', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-verify-'))
  const copy = join(temp, 'ok')
  cpSync(fixture, copy, { recursive: true })
  const result = run('adr-verify', ['tasks/T1-fixture.md', '--cwd', '.'], copy)
  expectExit(result, 0, 'adr-verify')
  const task = readFileSync(join(copy, 'tasks', 'T1-fixture.md'), 'utf8')
  assert.match(task, /exit 0 .* acceptance-sha256:[0-9a-f]{64}/)
})


test('adr-verify says before the run what a failure on an already-verified task will read as', () => {
  // docs/BACKLOG.md §174, reported 2026-09-08: "re-run adr-verify" is the migration
  // adr-lint names for pre-digest evidence, and on a done task whose fence dialled
  // an address only reachable outside its container, the migration appended a
  // FAILED run to a finished task. The log stays append-only; the notice is what
  // was missing, and it has to come BEFORE the run.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-prior-'))
  const copy = join(temp, 'ok')
  cpSync(fixture, copy, { recursive: true })
  const taskPath = join(copy, 'tasks', 'T1-fixture.md')
  const first = run('adr-verify', ['tasks/T1-fixture.md', '--cwd', '.'], copy)
  expectExit(first, 0, 'first run')
  assert.doesNotMatch(first.stdout, /already carries/, 'a task with no evidence gets no notice')
  const second = run('adr-verify', ['tasks/T1-fixture.md', '--cwd', '.'], copy)
  // The fixture's fence runs adr-lint over a task that now carries evidence and no
  // Mutation Log, so this second run FAILS — exactly the shape the report came in
  // with. The notice came first, and the failure was recorded anyway: a statement,
  // never a refusal, and the log stays append-only.
  assert.match(second.stdout, /already carries 1 exit-0 entry\. This run is appended whatever it exits/)
  assert.match(second.stdout, /fix the fence FIRST/)
  const rows = readFileSync(taskPath, 'utf8').match(/^- \d{4}-\d{2}-\d{2} · .* · exit \d+ · /gm) ?? []
  assert.equal(rows.length, 2, 'both runs are in the log')
  assert.ok(second.stdout.indexOf('already carries') < second.stdout.indexOf('WROTE this entry'),
    'the notice precedes the run, or it cannot change what the author does')
  rmSync(temp, { recursive: true, force: true })
})
test('the retirement seal survives a checkout that rewrote line endings', () => {
  // Reproduces, on this platform, what windows-latest reported on 2026-08-25:
  // git translates line endings on checkout, so an archive sealed here came back
  // with CRLF there and adr-retire-check accused an untouched decision unit of
  // tampering. A line ending is not a decision; anything else still is.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-seal-'))
  const copy = join(temp, 'ok')
  cpSync(fixture, copy, { recursive: true })
  const archive = join(copy, 'adr-archive')

  const asCrlf = text => text.replaceAll('\r\n', '\n').replaceAll('\n', '\r\n')
  for (const name of readdirSync(archive)) {
    const path = join(archive, name)
    writeFileSync(path, asCrlf(readFileSync(path, 'utf8')))
  }
  expectExit(
    run('adr-retire-check', ['adr-archive/README.md'], copy),
    0,
    'a CRLF checkout is not tampering',
  )

  // Negative control: the seal must still catch a change that is not a line
  // ending, or the fix above would have bought portability with blindness.
  const history = join(archive, 'ADR-001-history.md')
  writeFileSync(history, `${readFileSync(history, 'utf8')}\r\ntampered\r\n`)
  expectExit(
    run('adr-retire-check', ['adr-archive/README.md'], copy),
    1,
    'edited content must still break the seal',
  )
  rmSync(temp, { recursive: true, force: true })
})

test('a form finding is reported to the reader without failing the record', () => {
  // Advice nobody sees is the same as suppressing the finding, so the channel is
  // asserted at the CLI, not only in-process: exit 0, and the words on stdout.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-advice-'))
  const adr = join(temp, 'ADR-001-probe.md')
  const complete = [
    '# ADR-001: Probe', '',
    '**Status:** Accepted',
    '**Spec:** None — no spec stage',
    '**Served-path change:** None — this decision changes no served path.', '',
    '## Existing Primitives Audit', '', 'Nothing existing covers it.', '',
    '## Decision', '', 'Do the thing.', '',
    '## Alternatives Considered', '', '- Doing nothing — rejected, the bug persists.', '',
    '## Consequences', '', 'The thing is done.', '',
    '## Wiring & Contract Changes', '', 'None.', '',
    '## Out of Scope', '', '- The other thing (deferred: ADR-002)', '',
  ].join('\n')

  writeFileSync(adr, complete)
  expectExit(run('adr-lint', [adr], temp), 0, 'a complete record passes clean')

  // Drop the header. The record still says what it decided, so nothing fails — but nobody read its
  // Status, so it is not a PASS either: UNPROVEN, exit 3 (BACKLOG §350 C8, the owner's call).
  writeFileSync(adr, complete.replace('**Status:** Accepted\n', ''))
  const advised = run('adr-lint', [adr], temp)
  expectExit(advised, 3, 'a form finding must not fail the record')
  assert.match(advised.stdout, /^\s+unproven: .*Status/m, advised.stdout)
  assert.match(advised.stdout, /^\[UNPROVEN\]/m)

  // Empty the section instead. That is content, and it still fails.
  writeFileSync(adr, complete.replace('- Doing nothing — rejected, the bug persists.\n', ''))
  const failed = run('adr-lint', [adr], temp)
  expectExit(failed, 1, 'an empty required section is not a form problem')
  assert.match(failed.stdout, /Alternatives Considered/)
  rmSync(temp, { recursive: true, force: true })
})

test('an inline task claiming done is told nothing can prove it', () => {
  // The skill used to recommend this shape for small work: "≤3 tasks: inline
  // numbered list inside the ADR. No `tasks/` directory." That routed small work
  // into the one place the anti-fabrication guarantee does not apply — adr-verify
  // appends its Verification Log to a TASK FILE, and with no tasks directory
  // adr-lint runs ADR-level checks only. Reported from a live session on
  // 2026-08-26 whose author kept the task files anyway and wrote down why.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-inline-'))
  const adr = join(temp, 'ADR-001-inline.md')
  const base = [
    '# ADR-001: Inline', '',
    '**Status:** Accepted',
    '**Spec:** None — no spec stage',
    '**Served-path change:** None — this decision changes no served path.', '',
    '## Existing Primitives Audit', '', 'Nothing existing covers it.', '',
    '## Decision', '', 'Do the thing.', '',
    '## Alternatives Considered', '', '- Doing nothing — rejected, the bug persists.', '',
    '## Consequences', '', 'The thing is done.', '',
    '## Wiring & Contract Changes', '', 'None.', '',
    '## Out of Scope', '', '- The other thing (deferred: ADR-002)', '',
  ]

  writeFileSync(adr, [...base, '## Tasks', '', '1. T1 — rewrite the guard. **Status:** done', ''].join('\n'))
  const claimed = run('adr-lint', [adr], temp)
  // Advice, not a failure: the record is not lying about anything this gate can
  // see, and refusing an ADR for its layout is what teaches people to stop
  // running the gate. But saying nothing is how the hole stayed open.
  expectExit(claimed, 0, 'layout is not a lie')
  assert.match(claimed.stdout, /^\s+advice: .*inline task\(s\) marked done/m, claimed.stdout)
  assert.match(claimed.stdout, /nowhere to write/)

  // An ADR with no such claim is left alone — the advice must not fire on layout
  // alone, or it becomes noise on every ADR without a tasks directory.
  writeFileSync(adr, base.join('\n'))
  const quiet = run('adr-lint', [adr], temp)
  expectExit(quiet, 0, quiet.stdout)
  assert.doesNotMatch(quiet.stdout, /inline task/)
  rmSync(temp, { recursive: true, force: true })
})

test('a Proposed record with no tasks is told its Status was not checked, and when its paths all exist', () => {
  // docs/BACKLOG.md §174, reported 2026-09-08 from an 18-record corpus: four records
  // shipped with 52 tests and sat `Proposed` for six weeks, because `[PASS] (no
  // tasks dir — ADR-level checks only)` read as approval of the status and nothing
  // anywhere read that line against what was built.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-proposed-'))
  const adr = join(temp, 'ADR-001-proposed.md')
  const record = (status, implementation) => [
    '# ADR-001: Proposed', '',
    `**Status:** ${status}`,
    '**Spec:** None — no spec stage',
    '**Served-path change:** None — this decision changes no served path.', '',
    '## Existing Primitives Audit', '', 'Nothing existing covers it.', '',
    '## Decision', '', 'Do the thing.', '',
    '## Alternatives Considered', '', '- Doing nothing — rejected, the bug persists.', '',
    '## Consequences', '', 'The thing is done.', '',
    '## Wiring & Contract Changes', '', 'None.', '',
    '## Implementation', '', ...implementation, '',
    '## Out of Scope', '', '- The other thing (deferred: ADR-002)', '',
  ].join('\n')

  // Outside any repository: git cannot be asked, and the gate says so rather
  // than passing quietly (ADR-005).
  writeFileSync(adr, record('Proposed', ['- `src/gate.py` — the gate', '- `tests/test_gate.py` — its test']))
  const unasked = run('adr-lint', [adr], temp)
  expectExit(unasked, 0, unasked.stdout)
  assert.match(unasked.stdout, /no tasks dir — ADR-level checks only; its Status is not checked/)
  assert.match(unasked.stdout, /advice: .*git could not be asked .* did NOT run/)

  // In a repository where every named path exists: the observation, and the
  // admission that it concludes nothing.
  spawnSync('git', ['init', '-q'], { cwd: temp, timeout: 60_000 })
  mkdirSync(join(temp, 'src')); mkdirSync(join(temp, 'tests'))
  writeFileSync(join(temp, 'src', 'gate.py'), 'x = 1\n')
  writeFileSync(join(temp, 'tests', 'test_gate.py'), 'def test_x():\n    assert 1\n')
  const built = run('adr-lint', [adr], temp)
  expectExit(built, 0, built.stdout)
  assert.match(built.stdout, /advice: .*Every path its ## Implementation names \(2\) already exists/)
  assert.match(built.stdout, /this gate cannot tell which/)

  // ⚠ THE HEADING IS MATCHED BY PREFIX, and a GREEN mutant said this arm was
  // missing. docs/BACKLOG.md §177: a peer ran this check against the four
  // records it was written for and got ZERO hits, because `sections_of` keys on
  // the exact heading text and those records say "## Implementation Plan". An
  // advisory silent on its own target population is the silence it was built to
  // end.
  for (const heading of ['Implementation Plan', 'Implementation Notes']) {
    writeFileSync(adr, record('Proposed', ['- `src/gate.py` — the gate']).replace('## Implementation', `## ${heading}`))
    const renamed = run('adr-lint', [adr], temp)
    assert.match(renamed.stdout, /already exists/, `## ${heading} must be read as the same section`)
  }
  // The must-fail direction: a heading that merely CONTAINS the word is not it.
  writeFileSync(adr, record('Proposed', ['- `src/gate.py` — the gate']).replace('## Implementation', '## Notes on Implementation'))
  assert.doesNotMatch(run('adr-lint', [adr], temp).stdout, /already exists/)

  // The must-stay-silent arms: a path that does not exist, and an Accepted record.
  writeFileSync(adr, record('Proposed', ['- `src/gate.py` — the gate', '- `src/not_yet.py` — planned']))
  assert.doesNotMatch(run('adr-lint', [adr], temp).stdout, /already exists/)
  writeFileSync(adr, record('Accepted', ['- `src/gate.py` — the gate']))
  assert.doesNotMatch(run('adr-lint', [adr], temp).stdout, /Status is `Accepted`/)
  rmSync(temp, { recursive: true, force: true })
})

test('every gate names an encoding for child process output', () => {
  // The strict env above only catches sites the fixture run actually reaches;
  // this reaches the rest statically, so a text-mode call added on a path no
  // fixture exercises still fails here.
  const probe = [
    'import ast, pathlib, sys',
    'bad = []',
    '# The gates are the extensionless files; bin/*.cmd are Windows shims.',
    '# is_file() is not decoration: an untracked __pycache__/ left in bin by any',
    '# process that imported a gate has no suffix, and ast.parse died on it with',
    '# "Is a directory" — the probe crashed instead of reporting, which reads as a',
    '# finding while having checked nothing after it (CLAUDE.md §8).',
    'for path in sorted(pathlib.Path(sys.argv[1]).iterdir()):',
    '    if path.suffix or not path.is_file():',
    '        continue',
    '    tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))',
    '    for node in ast.walk(tree):',
    '        if not isinstance(node, ast.Call):',
    '            continue',
    '        keys = {keyword.arg for keyword in node.keywords}',
    '        if keys & {"text", "universal_newlines"} and "encoding" not in keys:',
    '            bad.append(f"{path.name}:{node.lineno}")',
    'print("\\n".join(bad))',
    'raise SystemExit(1 if bad else 0)',
  ].join('\n')
  expectExit(run('python3', ['-c', probe, bin]), 0, 'text-mode subprocess without encoding=')
})

test('adr-lint recognizes async Python test bodies', () => {
  const probe = [
    'import runpy, sys',
    'module = runpy.run_path(sys.argv[1])',
    'source = "async def test_async():\\n    assert True\\n\\nvalue = 1\\n"',
    'body = module["test_body"](source, "test_async", python=True)',
    'raise SystemExit(0 if body and "assert True" in body else 1)',
  ].join('\n')
  expectExit(run('python3', ['-c', probe, join(bin, 'adr-lint')]), 0, 'async Python test body')
})

test('spec-verify ignores an absolute binding in a sibling project', t => {
  // Put a real marker outside the root so removing the boundary gives a wrong
  // answer immediately, without walking indefinitely at the filesystem root.
  const box = mkdtempSync(join(os.tmpdir(), 'qh-stack-'))
  t.after(() => remove(box))
  for (const dir of ['owner', 'sibling']) {
    mkdirSync(join(box, dir))
    writeFileSync(join(box, dir, 'go.mod'), 'module example.test/' + dir + '\n')
  }
  const probe = [
    'import runpy, sys',
    'from pathlib import Path',
    'stack = runpy.run_path(sys.argv[1])["path_stack"]',
    'owner = Path.cwd() / "owner"',
    'print(stack(owner, owner / "ok_test.go") == ("go", owner))',
    'print(stack(owner, Path.cwd() / "sibling" / "outside_test.go") is None)',
  ].join('\n')
  const result = run('python3', ['-c', probe, join(bin, 'spec-verify')], box)
  expectExit(result, 0, 'local and sibling bindings')
  assert.deepEqual(result.stdout.trim().split(/\r?\n/), ['True', 'True'])
})

test('adr-verify resolves Git Bash on Windows, never either bash.exe decoy', () => {
  // Windows has up to three bash.exe on PATH, and a bare subprocess.run(["bash"])
  // picks C:\Windows\System32\bash.exe — a launcher into the default WSL distro.
  // Reported 2026-08-25: an Acceptance fence calling `docker` ran inside that
  // distro and failed for a reason unrelated to the code under test. The Node
  // hook layer already avoided this stub; the Python gate did not.
  const probe = [
    'import runpy, sys',
    'resolve = runpy.run_path(sys.argv[1])["resolve_bash"]',
    'GIT = "C:\\\\Users\\\\d\\\\AppData\\\\Local\\\\Programs\\\\Git\\\\bin\\\\bash.exe"',
    'STUB = "C:\\\\Windows\\\\System32\\\\bash.exe"',
    'present = {GIT, STUB}',
    'exists = lambda p: p in present',
    'path_env = {"PATH": "C:\\\\Windows\\\\System32;C:\\\\Users\\\\d\\\\AppData\\\\Local\\\\Programs\\\\Git\\\\bin"}',
    'bad = []',
    // System32 comes first on PATH and must still lose.
    'got = resolve("win32", path_env, exists)',
    'bad += [] if got == GIT else [f"PATH scan picked {got}"]',
    // An explicit configuration wins outright, without any search.
    'got = resolve("win32", {"CLAUDE_CODE_GIT_BASH_PATH": "D:\\\\g\\\\bash.exe", "PATH": "C:\\\\Windows\\\\System32"}, exists)',
    'bad += [] if got == "D:\\\\g\\\\bash.exe" else [f"configured path ignored: {got}"]',
    // Nothing on PATH but a Git install present: fall back to it, not the stub.
    'got = resolve("win32", {"PATH": "C:\\\\Windows\\\\System32", "LOCALAPPDATA": "C:\\\\Users\\\\d\\\\AppData\\\\Local"}, exists)',
    'bad += [] if got == GIT else [f"install-root fallback picked {got}"]',
    // Only the stub exists: report absence instead of running WSL.
    'got = resolve("win32", {"PATH": "C:\\\\Windows\\\\System32"}, lambda p: p == STUB)',
    'bad += [] if got is None else [f"fell back to {got}"]',
    // The SECOND decoy, and the one that actually shipped. WindowsApps holds a
    // 0-byte Store app-execution alias that os.path.isfile() accepts, so the PATH
    // scan returned it and the install-root fallback below was never reached.
    // Measured 2026-08-30 on Windows 11: the registry PATH carried no bash-bearing
    // directory except WindowsApps, so this was the answer a real user got. The
    // docstring named this stub from the first commit; only System32 was filtered.
    'ALIAS = "C:\\\\Users\\\\d\\\\AppData\\\\Local\\\\Microsoft\\\\WindowsApps\\\\bash.exe"',
    'both = {"PATH": "C:\\\\Windows\\\\System32;C:\\\\Users\\\\d\\\\AppData\\\\Local\\\\Microsoft\\\\WindowsApps", "LOCALAPPDATA": "C:\\\\Users\\\\d\\\\AppData\\\\Local"}',
    // Both decoys on PATH, real Git Bash reachable only through the fallback.
    'got = resolve("win32", both, lambda p: p in {GIT, STUB, ALIAS})',
    'bad += [] if got == GIT else [f"PATH scan picked the Store alias: {got}"]',
    // And with no Git installed, absence — never the alias.
    'got = resolve("win32", both, lambda p: p in {STUB, ALIAS})',
    'bad += [] if got is None else [f"fell back to a decoy: {got}"]',
    // The fixture has to be able to FAIL: prove the alias is otherwise findable,
    // so the two assertions above are about the filter and not about a typo.
    'got = resolve("win32", {"PATH": "C:\\\\Users\\\\d\\\\AppData\\\\Local\\\\Microsoft\\\\WindowsAppsX"}, lambda p: p.endswith("WindowsAppsX" + chr(92) + "bash.exe"))',
    'bad += [] if got is not None else ["a directory merely NAMED like the alias dir was skipped too"]',
    // POSIX is untouched.
    'got = resolve("darwin", {}, exists)',
    'bad += [] if got == "bash" else [f"posix returned {got}"]',
    'print("failures:", bad)',
    'raise SystemExit(1 if bad else 0)',
  ].join('\n')
  expectExit(run('python3', ['-c', probe, join(bin, 'adr-verify')]), 0, 'Windows bash resolution')
})

test('a rooted path is rooted on every platform, not re-rooted onto the cwd drive', () => {
  // Path("/etc/passwd").is_absolute() is False on Windows: a rooted, driveless
  // path is drive-RELATIVE there, so pathlib is right and the three callers were
  // not. They joined it to cwd and re-rooted it onto whichever drive the run was
  // on. Measured 2026-08-30 from Y:\work on Windows 11: /etc/passwd became
  // Y:\etc\passwd, so the same input behaved differently by drive letter and the
  // "file not found" named a path nobody typed.
  //
  // os.path.isabs is NOT the fix: it agrees with pathlib on 3.14 and disagrees on
  // 3.10 (ntpath.isabs changed in 3.13), so the answer would depend on which
  // interpreter the shebang found — and the reporting box had both installed.
  // The predicate tests the property directly, which is why it is assertable here.
  const probe = gate => [
    'import runpy, sys',
    `looks = runpy.run_path(sys.argv[1])["looks_absolute"]`,
    'B = chr(92)',
    'bad = []',
    // Rooted, either separator, with or without a drive.
    'for p in ["/etc/passwd", B + "Windows" + B + "System32", "C:" + B + "x", "C:/x", "Y:/work/x", "y:" + B + "p"]:',
    '    bad += [] if looks(p) else [f"treated as relative: {p!r}"]',
    // Relative, both spellings — or the predicate is just returning True.
    'for p in ["docs/adr/x.md", "docs" + B + "adr" + B + "x.md", ".." + B + "dir" + B + "file", "../dir/file", "x.md"]:',
    '    bad += [] if not looks(p) else [f"treated as rooted: {p!r}"]',
    // A Path, not just a str: the callers pass both.
    'from pathlib import PurePosixPath',
    'bad += [] if looks(PurePosixPath("/etc/passwd")) else ["a Path argument was not handled"]',
    'print("failures:", bad)',
    'raise SystemExit(1 if bad else 0)',
  ].join('\n')
  // Both gates carry the predicate; they are standalone scripts and share no
  // module, the same way resolve_bash is duplicated across Python and Node.
  for (const gate of ['adr-verify', 'adr-lint']) {
    expectExit(run('python3', ['-c', probe(gate), join(bin, gate)]), 0, `${gate} rooted-path predicate`)
  }
})

test('adr-verify names an environment failure without excusing it', () => {
  // A fence that cannot reach its tools exits non-zero exactly like a fence whose
  // code is wrong. Reported 2026-08-25: four tasks read as failing implementations
  // when Docker Desktop's WSL integration was off. The label must appear AND the
  // failure must survive — an excuse that turned red into green would ship bugs.
  const probe = [
    'import runpy, sys',
    'diagnose = runpy.run_path(sys.argv[1])["environment_failure"]',
    'bad = []',
    'wsl = "The command \'docker\' could not be found in this WSL 2 distro."',
    'bad += [] if diagnose(wsl, "docker compose up") else ["WSL stub unlabelled"]',
    'daemon = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock"',
    'bad += [] if diagnose(daemon, "docker ps") else ["dead daemon unlabelled"]',
    // The missing tool must be the fence's own first word.
    'bad += [] if diagnose("pytest: command not found", "pytest -q") else ["missing tool unlabelled"]',
    'bad += [] if diagnose("helper.sh: line 3: jq: command not found", "pytest -q") is None else ["labelled a failure deep inside the script"]',
    // A real test failure must never be excused.
    'bad += [] if diagnose("FAILED tests/test_queue.py::test_enqueue - assert 0 == 1", "pytest -q") is None else ["excused a real failure"]',
    'bad += [] if diagnose("AssertionError: expected 3, got 4", "pytest -q") is None else ["excused an assertion"]',
    'print("failures:", bad)',
    'raise SystemExit(1 if bad else 0)',
  ].join('\n')
  expectExit(run('python3', ['-c', probe, join(bin, 'adr-verify')]), 0, 'environment diagnosis')
})

test('code_only keeps Python code between docstrings that mention backticks', () => {
  // This failure mode was silent. Python has no backtick literal, so applying
  // the JavaScript template-literal rule to a .py file paired backticks across
  // docstring boundaries and deleted everything between them, `def` lines
  // included; the existence and can-fail checks then reported correct tests as
  // missing. Nothing went red, which is why the class needs its own probe.
  const probe = [
    'import runpy, sys',
    'module = runpy.run_path(sys.argv[1])',
    'code_only = module["code_only"]',
    'stripped = code_only(sys.stdin.read(), python=True)',
    'missing = [kept for kept in ("assert alpha() == 1", "def test_beta", "assert beta() == 2")',
    '           if kept not in stripped]',
    'javascript = "assert(`literal` === 1)"',
    'stripped_js = code_only(javascript)',
    'if "literal" in stripped_js or "assert(" not in stripped_js:',
    '    missing.append("JavaScript template literal survived: " + stripped_js)',
    'print("missing:", missing)',
    'raise SystemExit(1 if missing else 0)',
  ].join('\n')
  // One backtick in each docstring, and both docstrings span lines: the
  // single-line string rules cannot reach across a newline, so the backticks
  // survive to the template-literal rule, which pairs them and swallows the
  // assertion, the blank lines and the second `def`.
  const source = [
    'def test_alpha():',
    '    """Rejects a bare ` backtick.',
    '',
    '    Second paragraph.',
    '    """',
    '    assert alpha() == 1',
    '',
    '',
    'def test_beta():',
    '    """Also mentions ` here.',
    '',
    '    Second paragraph.',
    '    """',
    '    assert beta() == 2',
    '',
  ].join('\n')
  expectExit(
    run('python3', ['-c', probe, join(bin, 'adr-lint')], fixture, source),
    0,
    'Python docstring backticks',
  )
})

test('the plugin-local facts hook accepts valid facts and blocks invalid facts', () => {
  const hook = join(root, 'scripts', 'run-shell-hook.mjs')
  const valid = JSON.stringify({ tool_input: { file_path: join(fixture, 'spec-selftest.md') } })
  expectExit(run(process.execPath, [hook, 'facts-gate-dispatch.sh'], fixture, valid), 0, 'valid hook input')

  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-hook-'))
  const invalid = join(temp, 'broken.md')
  writeFileSync(invalid, '# Broken spec\n\n## Facts\n\n## Grill Log\n')
  const payload = JSON.stringify({ tool_input: { file_path: invalid } })
  expectExit(run(process.execPath, [hook, 'facts-gate-dispatch.sh'], temp, payload), 0, 'invalid hook input')
})

// ADR-046 T1. A gate that could not run has not found anything (ADR-005), and
// the dispatcher printed "adr-lint is not satisfied … Fix the artifact, not the
// gate" for ANY nonzero exit — including the could-not-run code each gate
// reserves (ADR-045 T4): a record the gate never opened, blamed. Driven through
// the hook adapter on stdin, the outermost boundary (CLAUDE.md §4), against a
// plugin copied WITHOUT lib/ — the shape that produces the code — for the
// exit-2 gate (adr-lint) and the exit-4 gate (spec-verify), at both boundaries.
// Dirty beside it: the real plugin on a broken spec still says "not satisfied".
test('the dispatcher relays a gate that could not run as UNPROVEN, never as an unsatisfied artifact', () => {
  // realpath: the adapter's main guard compares import.meta.url with argv[1], and
  // on macOS os.tmpdir() is under /var → /private/var (CLAUDE.md §7).
  const temp = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-dispatch-nolib-')))
  try {
    for (const part of ['bin', 'scripts', 'hooks']) cpSync(join(root, part), join(temp, part), { recursive: true })
    const hook = join(temp, 'scripts', 'run-shell-hook.mjs')
    const cases = [
      { file: 'ADR-001-selftest.md', gate: 'adr-lint', code: 2, lib: 'record' },
      { file: 'spec-selftest.md', gate: 'spec-verify --draft', code: 4, lib: 'fence' },
    ]
    for (const { file, gate, code, lib } of cases) {
      for (const event of ['PostToolUse', undefined]) {
        const payload = JSON.stringify({ tool_input: { file_path: join(fixture, file) }, hook_event_name: event })
        const out = run(process.execPath, [hook, 'facts-gate-dispatch.sh'], fixture, payload)
        expectExit(out, 0, `${gate} could not run (${event ?? 'completion'})`)
        const said = event === 'PostToolUse' ? JSON.parse(out.stdout).hookSpecificOutput.additionalContext : out.stderr
        assert.match(said, new RegExp(`^UNPROVEN: ${gate.replace(/[-.]/g, '\\$&')} could not run \\(exit ${code}\\): \\[${gate.split(' ')[0]}\\] could not run: plugin/lib/${lib}\\.py is not beside`),
          `${gate} (${event ?? 'completion'}): could-not-run reaches the caller as could-not-run, with the gate's own sentence: ${out.stdout}${out.stderr}`)
        assert.doesNotMatch(`${out.stdout}${out.stderr}`, /not satisfied|Fix the artifact/,
          `${gate}: no verdict about an artifact the gate never opened: ${out.stdout}${out.stderr}`)
      }
    }
  } finally { rmSync(temp, { recursive: true, force: true }) }

  // DIRTY: the real plugin, a spec with a real finding — the finding text, not UNPROVEN.
  const broken = mkdtempSync(join(os.tmpdir(), 'qh-dispatch-finding-'))
  try {
    const spec = join(broken, 'broken.md')
    writeFileSync(spec, '# Broken spec\n\n## Facts\n\n## Grill Log\n')
    const payload = JSON.stringify({ tool_input: { file_path: spec }, hook_event_name: 'PostToolUse' })
    const out = run(process.execPath, [join(root, 'scripts', 'run-shell-hook.mjs'), 'facts-gate-dispatch.sh'], broken, payload)
    expectExit(out, 0, 'a finding is advice')
    const said = JSON.parse(out.stdout).hookSpecificOutput.additionalContext
    assert.match(said, /^spec-verify --draft is not satisfied yet for /, `a gate that RAN and found something says so: ${said}`)
    assert.doesNotMatch(said, /UNPROVEN: .* could not run/, 'and is not mistaken for one that could not run')
  } finally { rmSync(broken, { recursive: true, force: true }) }
})

test('ADR-046 names the ADR-012 §2 amendment for a completed could-not-run exit', () => {
  const text = readFileSync(join(repoRoot, 'docs', 'adr-archive', 'ADR-046-a-caller-relays-could-not-run.md'), 'utf8')
  assert.match(text, /Amends ADR-012 §2 for the could-not-run case/)
  assert.match(text, /every completed run returns its findings and the gate's exit code as ordinary content/)
  assert.match(text, /Findings of a run that did run stay on the content channel/)
  assert.doesNotMatch(text, /^\*\*Invalidates:\*\* none/m,
    'the amendment is named; Invalidates is no longer "none"')
})

test("adr-lint's Exit block names the exits it actually produces", () => {
  const contract = exitBlock('adr-lint')
  const one = exitClauses(contract, 1)
  const two = exitClauses(contract, 2)
  assert.ok(one.some(c => /unknown flag/.test(c) && /no record named/.test(c) && /missing file/.test(c)),
    `code 1's own clause names the measured usage exits:\n${one.join('\n---\n')}`)
  assert.ok(!one.some(c => /could not run/.test(c)),
    `code 1 is a finding or a usage miss, not could-not-run:\n${one.join('\n---\n')}`)
  assert.ok(two.some(c => /could not run/.test(c) && /plugin\/lib\/record\.py/.test(c)),
    `code 2's own clause is could-not-run and names the lib:\n${two.join('\n---\n')}`)
  assert.ok(!two.some(c => /unknown flag/.test(c) || /no record named/.test(c)),
    `unknown flag / no record named are not in the code-2 clause:\n${two.join('\n---\n')}`)
  // Measured 2026-09-12: these three are 1; only lib-missing (LIB_ABSENT) is 2.
  expectExit(run('adr-lint', ['--bogus']), 1, '--bogus')
  expectExit(run('adr-lint', []), 1, 'no record named')
  expectExit(run('adr-lint', [join(os.tmpdir(), 'no-such-ADR-001.md')]), 1, 'missing file')
})

test('postmortem-verify on a path it cannot read exits could-not-run, and the dispatcher relays it as UNPROVEN', () => {
  const missing = join(os.tmpdir(), 'qh-no-such-postmortem.md')
  const gone = run('postmortem-verify', [missing])
  expectExit(gone, 2, 'missing path is could-not-run')
  assert.match(gone.stderr, /^\[postmortem-verify\] could not run: /, gone.stderr)
  assert.doesNotMatch(`${gone.stdout}${gone.stderr}`, /Traceback/, 'no traceback')
  // DIRTY: a real postmortem is still 0; a non-postmortem is still 1.
  expectExit(run('postmortem-verify', ['postmortem-selftest.md']), 0, 'valid postmortem')
  expectExit(run('postmortem-verify', [join(root, 'templates', 'adr-template.md')]), 1, 'non-postmortem')

  const sh = readFileSync(join(root, 'scripts', 'facts-gate-dispatch.sh'), 'utf8')
  const table = sh.slice(sh.indexOf('unrun_exit()'), sh.indexOf('if [ -n "$(unrun_exit'))
  assert.match(table, /postmortem-verify/, `every dispatched gate is in the table:\n${table}`)

  const temp = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-pm-unrun-')))
  try {
    const file = join(temp, 'docs', 'postmortems', 'gone.md')
    mkdirSync(join(temp, 'docs', 'postmortems'), { recursive: true })
    writeFileSync(file, '---\ndate: 2026-09-12\ncategory: silent-failure\nseverity: low\n---\n')
    chmodSync(file, 0o000)
    let unread = false
    try { readFileSync(file) } catch { unread = true }
    if (!unread) {
      chmodSync(file, 0o644)
      return
    }
    const out = run(process.execPath, [join(root, 'scripts', 'run-shell-hook.mjs'), 'facts-gate-dispatch.sh'],
      temp, JSON.stringify({ tool_input: { file_path: file } }))
    expectExit(out, 0, 'dispatcher on an unreadable postmortem')
    assert.match(out.stderr, /UNPROVEN: postmortem-verify could not run \(exit 2\)/,
      `could-not-read is UNPROVEN, not an unsatisfied artifact: ${out.stdout}${out.stderr}`)
    assert.doesNotMatch(`${out.stdout}${out.stderr}`, /not satisfied|Fix the artifact/)
    chmodSync(file, 0o644)
  } finally { rmSync(temp, { recursive: true, force: true }) }
})
test('postmortem-verify on chmod 000 is could-not-run', (t) => {
  const temp = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-pm-chmod-')))
  const file = join(temp, 'postmortem.md')
  try {
    cpSync(join(fixture, 'postmortem-selftest.md'), file)
    chmodSync(file, 0o000)
    let unread = false
    try { readFileSync(file) } catch { unread = true }
    if (!unread) {
      chmodSync(file, 0o644)
      t.skip('chmod 000 still reads — Git for Windows has no POSIX permission bits')
      return
    }
    const out = run('postmortem-verify', [file])
    expectExit(out, 2, 'chmod 000 postmortem')
    assert.match(out.stderr, /^\[postmortem-verify\] could not run: /, out.stderr)
    assert.equal(out.stderr.trim().split('\n').length, 1, `one line: ${out.stderr}`)
    assert.doesNotMatch(`${out.stdout}${out.stderr}`, /Traceback/)
    chmodSync(file, 0o644)
    expectExit(run('postmortem-verify', [file]), 0, 'readable postmortem still passes')
  } finally {
    try { chmodSync(file, 0o644) } catch { /* restored or never locked */ }
    rmSync(temp, { recursive: true, force: true })
  }
})

test('an unreadable named path is could-not-run, not failures-found', (t) => {
  const temp = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-unreadable-')))

  const locked = []
  const taskBody = '# Task T1: probe\n\n**Depends-on:** none\n**Covers:** none\n'
    + '**Produces:** none\n**Consumes:** none\n\n## Acceptance\n\n```bash\ntrue\n```\n\n## Verification Log\n'
  try {
    const copy = (src, dest) => {
      mkdirSync(dirname(dest), { recursive: true })
      cpSync(src, dest)
      return dest
    }
    const members = [
      { gate: 'adr-lint', args: [copy(join(fixture, 'ADR-001-selftest.md'), join(temp, 'ADR-099-locked.md'))],
        file: join(temp, 'ADR-099-locked.md'), code: 2 },
      { gate: 'adr-lint', args: [copy(join(fixture, 'ADR-001-selftest.md'), join(temp, 'record.md'))],
        file: join(temp, 'record.md'), code: 2 },
      { gate: 'adr-verify', args: [copy(join(fixture, 'tasks', 'T1-fixture.md'), join(temp, 'T1-locked.md'))],
        file: join(temp, 'T1-locked.md'), code: 4 },
      { gate: 'adr-judge', args: [copy(join(fixture, 'ADR-001-selftest.md'), join(temp, 'ADR-judge.md'))],
        file: join(temp, 'ADR-judge.md'), code: 2 },
      { gate: 'adr-retire-check', args: [copy(join(fixture, 'adr-archive', 'README.md'), join(temp, 'archive-README.md'))],
        file: join(temp, 'archive-README.md'), code: 2 },
      { gate: 'spec-verify', args: ['--draft', copy(join(fixture, 'spec-selftest.md'), join(temp, 'spec-locked.md'))],
        file: join(temp, 'spec-locked.md'), code: 4 },
      { gate: 'arch-lint', args: [copy(join(fixture, 'architecture.md'), join(temp, 'architecture.md'))],
        file: join(temp, 'architecture.md'), code: 2 },
    ]
    const debtDir = join(temp, 'debt-corpus')
    mkdirSync(debtDir)
    const debtMd = copy(join(fixture, 'ADR-001-selftest.md'), join(debtDir, 'ADR-001.md'))
    members.push({ gate: 'adr-debt', args: [debtDir], file: debtMd, code: 2 })

    const nextLoad = join(temp, 'ADR-008-next')
    mkdirSync(join(nextLoad, 'tasks'), { recursive: true })
    writeFileSync(join(temp, 'ADR-008-next.md'), '# ADR-008: next\n\n**Status:** Accepted\n')
    const nextTask = join(nextLoad, 'tasks', 'T1-t.md')
    writeFileSync(nextTask, taskBody)
    members.push({ gate: 'adr-next', args: [join(temp, 'ADR-008-next.md')], file: nextTask, code: 1 })

    const nextOwn = join(temp, 'ADR-010-own')
    mkdirSync(join(nextOwn, 'tasks'), { recursive: true })
    const ownAdr = join(temp, 'ADR-010-own.md')
    writeFileSync(ownAdr, '# ADR-010: own\n\n**Status:** Accepted\n')
    writeFileSync(join(nextOwn, 'tasks', 'T1-t.md'), taskBody)
    members.push({ gate: 'adr-next', args: [join(nextOwn, 'tasks')], file: ownAdr, code: 1 })

    for (const m of members) {
      chmodSync(m.file, 0o000)
      locked.push(m.file)
    }
    let unread = false
    try { readFileSync(members[0].file) } catch { unread = true }
    if (!unread) {
      for (const f of locked) chmodSync(f, 0o644)
      t.skip('chmod 000 still reads — Git for Windows has no POSIX permission bits')
      return
    }
    for (const m of members) {
      const out = run(m.gate, m.args, temp)
      const said = `${out.stdout}${out.stderr}`
      const label = `${m.gate} ${m.file}`
      assert.equal(out.status, m.code, `${label}: expected could-not-run ${m.code}, got ${out.status}\n${said}`)
      assert.doesNotMatch(said, /Traceback/, `${label}: no traceback`)
      assert.match(said, /could not run:/, `${label}: one could-not-run line`)
      assert.doesNotMatch(said, /ADR not found|task file not found|failures found|could not be read as a declaration/,
        `${label}: not a missing-file or Rests-on miss`)
    }
    chmodSync(members[0].file, 0o644)
    const restored = run('adr-lint', [members[0].file], temp)
    const restoredOut = `${restored.stdout}${restored.stderr}`
    assert.notEqual(restored.status, 2, `readable sibling is not could-not-run\n${restoredOut}`)
    assert.doesNotMatch(restoredOut, /could not run:/, restoredOut)
  } finally {
    for (const f of locked) {
      try { chmodSync(f, 0o644) } catch { /* restore so rmSync can delete */ }
    }
    rmSync(temp, { recursive: true, force: true })
  }
})

test('missing file, directory, and not-recognised stay their current exits', () => {
  const missing = join(os.tmpdir(), 'qh-no-such-named.md')
  const goneLint = run('adr-lint', [missing])
  expectExit(goneLint, 1, 'adr-lint missing')
  assert.match(`${goneLint.stdout}${goneLint.stderr}`, /ADR not found/)
  const goneArch = run('arch-lint', [missing])
  expectExit(goneArch, 1, 'arch-lint missing')
  assert.match(`${goneArch.stdout}${goneArch.stderr}`, /file not found/)
  const goneVerify = run('adr-verify', [missing])
  expectExit(goneVerify, 2, 'adr-verify missing')
  assert.match(`${goneVerify.stdout}${goneVerify.stderr}`, /task file not found/)
  const goneJudge = run('adr-judge', [missing])
  expectExit(goneJudge, 2, 'adr-judge missing')
  assert.match(`${goneJudge.stdout}${goneJudge.stderr}`, /record not found/)
  const goneRetire = run('adr-retire-check', [missing])
  expectExit(goneRetire, 1, 'adr-retire-check missing')
  assert.match(`${goneRetire.stdout}${goneRetire.stderr}`, /archive README not found/)
  const goneDebt = run('adr-debt', [missing])
  expectExit(goneDebt, 1, 'adr-debt missing')
  assert.match(`${goneDebt.stdout}${goneDebt.stderr}`, /not a directory/)

  const dir = mkdtempSync(join(os.tmpdir(), 'qh-lint-dir-'))
  try {
    const asDir = run('adr-lint', [dir])
    expectExit(asDir, 1, 'adr-lint directory')
    assert.match(`${asDir.stdout}${asDir.stderr}`, /expected a record FILE/)
    assert.doesNotMatch(`${asDir.stdout}${asDir.stderr}`, /could not run:/)
    // BACKLOG §350 item 6: adr-retire-check given the archive DIRECTORY said "archive README not found:
    // <dir>", and two Windows runners read it as a finding about the corpus. It names what it wants.
    const retireDir = run('adr-retire-check', [dir])
    expectExit(retireDir, 1, 'adr-retire-check directory')
    assert.match(`${retireDir.stdout}${retireDir.stderr}`, /expected the archive's README FILE, and was given a directory/)
    assert.doesNotMatch(`${retireDir.stdout}${retireDir.stderr}`, /archive README not found/)
  } finally { rmSync(dir, { recursive: true, force: true }) }

  const backlog = join(os.tmpdir(), 'qh-backlog-not-a-record.md')
  writeFileSync(backlog, '# Backlog — what is not yet an ADR\n\nprose\n')
  try {
    const odd = run('adr-lint', [backlog])
    expectExit(odd, 2, 'adr-lint not-recognised')
    assert.match(`${odd.stdout}${odd.stderr}`, /not-recognised/)
    assert.doesNotMatch(`${odd.stdout}${odd.stderr}`, /could not run:/)
  } finally { rmSync(backlog, { force: true }) }
})

test('chmod-000 ADR-*.md is UNPROVEN through the dispatcher, not not satisfied', (t) => {
  const temp = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-dispatch-unreadable-')))
  const file = join(temp, 'ADR-001-locked.md')
  try {
    cpSync(join(fixture, 'ADR-001-selftest.md'), file)
    chmodSync(file, 0o000)
    let unread = false
    try { readFileSync(file) } catch { unread = true }
    if (!unread) {
      chmodSync(file, 0o644)
      t.skip('chmod 000 still reads — Git for Windows has no POSIX permission bits')
      return
    }
    const out = run(process.execPath, [join(root, 'scripts', 'run-shell-hook.mjs'), 'facts-gate-dispatch.sh'],
      temp, JSON.stringify({ tool_input: { file_path: file } }))
    expectExit(out, 0, 'dispatcher on an unreadable ADR')
    assert.match(out.stderr, /UNPROVEN: adr-lint could not run \(exit 2\)/,
      `mapped 2 is UNPROVEN, not an unsatisfied artifact: ${out.stdout}${out.stderr}`)
    assert.doesNotMatch(`${out.stdout}${out.stderr}`, /not satisfied|Fix the artifact/)
    chmodSync(file, 0o644)
  } finally {
    try { chmodSync(file, 0o644) } catch { /* restore */ }
    rmSync(temp, { recursive: true, force: true })
  }
})

test('chmod-000 named ADR with strictFrom is UNPROVEN exit 2, not a traceback', (t) => {
  const temp = realpathSync(mkdtempSync(join(os.tmpdir(), 'qh-strict-unreadable-')))
  const file = join(temp, 'ADR-001-locked.md')
  try {
    spawnSync('git', ['init', '-q', temp], { encoding: 'utf8', timeout: 15_000 })
    cpSync(join(fixture, 'ADR-001-selftest.md'), file)
    writeFileSync(join(temp, '.quality-harness.json'), '{"strictFrom":"ADR-0001"}\n')
    chmodSync(file, 0o000)
    let unread = false
    try { readFileSync(file) } catch { unread = true }
    if (!unread) {
      chmodSync(file, 0o644)
      t.skip('chmod 000 still reads — Git for Windows has no POSIX permission bits')
      return
    }
    const direct = run('adr-lint', [file], temp)
    expectExit(direct, 2, 'named ADR + strictFrom must could-not-run, not crash')
    assert.doesNotMatch(`${direct.stdout}${direct.stderr}`, /Traceback/)
    assert.match(`${direct.stdout}${direct.stderr}`, /could not run/)
    const out = run(process.execPath, [join(root, 'scripts', 'run-shell-hook.mjs'), 'facts-gate-dispatch.sh'],
      temp, JSON.stringify({ tool_input: { file_path: file } }))
    expectExit(out, 0, 'dispatcher on an unreadable ADR with strictFrom')
    assert.match(out.stderr, /UNPROVEN: adr-lint could not run \(exit 2\)/,
      `mapped 2 is UNPROVEN: ${out.stdout}${out.stderr}`)
    chmodSync(file, 0o644)
  } finally {
    try { chmodSync(file, 0o644) } catch { /* restore */ }
    rmSync(temp, { recursive: true, force: true })
  }
})


test('a file whose name and title disagree on the ADR number is refused', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-adr-identity-'))
  try {
    spawnSync('git', ['init', '-q', temp], { encoding: 'utf8', timeout: 15_000 })
    const file = join(temp, '003-T2.md')
    writeFileSync(file, [
      '# ADR-4: clash',
      '',
      '**Status:** Accepted',
      '',
      '## Decision',
      '',
      'One identity.',
      '',
      '## Alternatives Considered',
      '',
      '- Doing nothing — rejected, two numbers cannot stand.',
      '',
      '## Consequences',
      '',
      'Refused.',
      '',
    ].join('\n'))
    const out = run('adr-lint', [file], temp)
    expectExit(out, 1, 'filename/title mismatch must block')
    assert.match(`${out.stdout}${out.stderr}`,
      /filename names ADR-3 and the title names ADR-4/)
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
})
test('a date-shaped filename is not an ADR year', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-adr-date-shaped-'))
  try {
    spawnSync('git', ['init', '-q', temp], { encoding: 'utf8', timeout: 15_000 })
    const file = join(temp, '2026-08-17-decision.md')
    writeFileSync(file, [
      '# ADR-47: dated note',
      '',
      '**Status:** Accepted',
      '',
      '## Decision',
      '',
      'Not year 2026.',
      '',
      '## Alternatives Considered',
      '',
      '- Treating the date as ADR-2026 — rejected, DATE_SHAPED_RE.',
      '',
      '## Consequences',
      '',
      'The title number stands.',
      '',
    ].join('\n'))
    const out = run('adr-lint', [file], temp)
    assert.doesNotMatch(`${out.stdout}${out.stderr}`,
      /filename names ADR-2026 and the title names ADR-47/)
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
})
test('a one-digit filename and a different title number is refused', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-adr-one-digit-'))
  try {
    spawnSync('git', ['init', '-q', temp], { encoding: 'utf8', timeout: 15_000 })
    const file = join(temp, 'ADR-3-short.md')
    writeFileSync(file, [
      '# ADR-4: clash',
      '',
      '**Status:** Accepted',
      '',
      '## Decision',
      '',
      'One identity.',
      '',
      '## Alternatives Considered',
      '',
      '- Doing nothing — rejected, two numbers cannot stand.',
      '',
      '## Consequences',
      '',
      'Refused.',
      '',
    ].join('\n'))
    const out = run('adr-lint', [file], temp)
    expectExit(out, 1, 'one-digit filename/title mismatch must block')
    assert.match(`${out.stdout}${out.stderr}`,
      /filename names ADR-3 and the title names ADR-4/)
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
})
test('a legacy record is not routed as a task and told its own ADR is missing', () => {
  // docs/BACKLOG.md §185, reported 2026-09-08 from a 77-record corpus where this
  // produced 34 false failures in ONE commit — every record predating the
  // `## Existing Primitives Audit` section. `is_adr` requires that section, so
  // those fell through to the task branch, whose title match accepted
  // `# ADR-001: …` and DISCARDED the `Task ` it had just parsed. The owner search
  // then looked in the corpus directory's PARENT and never in the corpus itself,
  // so the answer was always "found 0" — reported as the task's ADR being
  // missing, while the record IS the ADR.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-legacy-adr-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(join(adrDir, 'ADR-001-x', 'tasks'), { recursive: true })
  const body = ['**Status:** Accepted', '', '## Decision', '', 'Do it.', '',
    '## Alternatives Considered', '', '- Nothing.', '',
    '## Consequences', '', 'Done.', ''].join('\n')
  // A record from before that section existed, named without the ADR- prefix.
  writeFileSync(join(adrDir, '001-legacy.md'), `# ADR-001: Event payload shape\n\n${body}`)
  writeFileSync(join(adrDir, 'ADR-001-x', 'tasks', 'T1-a.md'), '# Task ADR-001-T1: do it\n\n**Depends-on:** none\n')
  // ...and a task titled without the word Task, outside a tasks/ directory: the
  // `-T<n>` in its id is what still makes it a task.
  writeFileSync(join(adrDir, 'loose-task.md'), '# ADR-001-T1: a task named tersely\n\n**Depends-on:** none\n')
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })

  const owns = file => {
    const r = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), join(adrDir, file)], temp,
      undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
    return /ADR ownership/.test(`${r.stdout}${r.stderr}`)
  }
  assert.equal(owns('001-legacy.md'), false, 'a record must not be asked which ADR owns it')
  // The must-fail arms: a real task is still checked, or the fix would be
  // "never check ownership" and the gate dead rather than correct.
  assert.equal(owns(join('ADR-001-x', 'tasks', 'T1-a.md')), true, 'a task under tasks/ is still checked')
  assert.equal(owns('loose-task.md'), true, 'a task id carrying -T<n> is still checked')
  rmSync(temp, { recursive: true, force: true })
})

// BACKLOG §381 item 12 (from §365): the title route excluded a task only by `-T<n>`, so a non-record titled
// `# ADR-051 T7 …`, the task id spelled with a space, was handed to adr-lint and answered UNPROVEN.
test('a title naming a task with a space is not routed to adr-lint, and a record still is', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-spaced-task-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  writeFileSync(join(adrDir, 'notes.md'), '# ADR-051 T7 follow-up notes\n\nSome notes.\n')
  // Must-still-route twins: a record's title, with a colon or a space, whose next word only begins with T.
  writeFileSync(join(adrDir, 'colon.md'), '# ADR-051: Title of a record\n\n**Status:** Accepted\n')
  writeFileSync(join(adrDir, 'spaced.md'), '# ADR-051 Title of a record\n\n**Status:** Accepted\n')
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })
  const said = file => {
    const r = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), join(adrDir, file)], temp, undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
    return `${r.stdout}${r.stderr}`
  }
  try {
    assert.doesNotMatch(said('notes.md'), /adr-lint/, 'a task title is not a record')
    for (const file of ['colon.md', 'spaced.md']) assert.match(said(file), /adr-lint/, file)
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

// The recorded review of v3.8.35..e957da1e (advisory c): item 12 kept a space-form task title from the record arm, but the task
// arm still matched only `-T<n>`, so `# ADR-001 T1 …` outside a `tasks/` directory reached neither and was not checked.
test('a task titled with a space outside tasks/ is still checked as a task', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-spaced-loose-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  writeFileSync(join(adrDir, 'loose-spaced.md'), '# ADR-001 T1 a task named with a space\n\n**Depends-on:** none\n')
  // CLEAN twin: a record titled with a space is a record, never asked which ADR owns it.
  writeFileSync(join(adrDir, 'spaced.md'), '# ADR-001 Title of a record\n\n**Status:** Accepted\n')
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })
  const said = file => {
    const r = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), join(adrDir, file)], temp, undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
    return `${r.stdout}${r.stderr}`
  }
  try {
    assert.match(said('loose-spaced.md'), /ADR ownership/, 'a space-form task id is checked as a task')
    assert.doesNotMatch(said('spaced.md'), /ADR ownership/, 'a record is not a task')
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

test('a file nested below a tasks/ directory is not a task', () => {
  // An outside report (a Go CLI repository, 2026-10-14): `bench/tasks/<fixture>/base/guide.md` was routed as an ADR task,
  // because bash's `*` in `*/tasks/*.md` crosses `/`, and told its owning ADR was missing. A task file lives in `tasks/`
  // itself; work-next learned the same about Ansible's `roles/*/tasks/files/notes.md` (ADR-099).
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-nested-tasks-'))
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })
  const said = (relative, body) => {
    const file = join(temp, ...relative.split('/'))
    mkdirSync(dirname(file), { recursive: true })
    writeFileSync(file, body)
    const r = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), file], temp, undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
    return `${r.stdout}${r.stderr}`
  }
  assert.doesNotMatch(said('bench/tasks/fixture-md-repeated/base/guide.md', '# Guide\n\nSome text.\n'), /ADR ownership/,
    'a guide below a fixture under tasks/ is not a task')
  // DIRTY twin: a file in tasks/ itself is still a task, and its missing owner is still said.
  assert.match(said('docs/adr/ADR-001-x/tasks/T1-a.md', '# Notes\n\nSome text.\n'), /ADR ownership/,
    'a file in tasks/ is still checked for its owner')
  // The same file spelled with a dot component is the same file (Codex review of 9fcee428).
  const tasksDir = join(temp, 'docs', 'adr', 'ADR-002-y', 'tasks')
  mkdirSync(tasksDir, { recursive: true })
  writeFileSync(join(tasksDir, 'T1-b.md'), '# Notes\n\nSome text.\n')
  const dotted = `${tasksDir}${process.platform === 'win32' ? '\\.\\' : '/./'}T1-b.md`
  const viaDot = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), dotted], temp, undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
  assert.match(`${viaDot.stdout}${viaDot.stderr}`, /ADR ownership/, 'a dot component does not hide a file in tasks/')
  // A relative path under CDPATH still finds its owner: `cd` prints where CDPATH took it, and that line once became part
  // of the directory, so a task with an owner was told it had none (Codex review of 53c6d167).
  const record = join(temp, 'docs', 'adr', 'ADR-003-z')
  mkdirSync(join(record, 'tasks'), { recursive: true })
  writeFileSync(join(record, 'ADR-003-z.md'), ['# ADR-003-z: Example', '## Existing Primitives Audit', 'x', '## Decision', 'x',
    '## Alternatives Considered', '- x', '## Consequences', 'x', ''].join('\n\n'))
  writeFileSync(join(record, 'tasks', 'T1-c.md'), '# Task ADR-003-z-T1: an owned task\n')
  const viaCdpath = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), 'docs/adr/ADR-003-z/tasks/T1-c.md'], temp, undefined,
    { ...env, CLAUDE_PROJECT_DIR: temp, CDPATH: '.' })
  assert.doesNotMatch(`${viaCdpath.stdout}${viaCdpath.stderr}`, /ADR ownership/, 'CDPATH does not hide a task\'s owner')
  rmSync(temp, { recursive: true, force: true })
})

test('a record, task, architecture or postmortem shown inside a code block is an example, not the document', () => {
  // BACKLOG §297, seen while committing v2.110.1: TUTORIALS.md shows an example
  // task inside a ```` fence, and the commit dispatcher grepped the whole file for a
  // task title, routed the tutorial as a task and reported its owning ADR missing.
  // The section detectors had the same shape. Each arm has its dirty twin: the same
  // text outside a fence is still routed, or the fix would be "never route".
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-fenced-example-'))
  const docs = join(temp, 'docs')
  mkdirSync(docs, { recursive: true })
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })
  const said = (name, body) => {
    writeFileSync(join(docs, name), body)
    const r = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), join(docs, name)], temp,
      undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
    return `${r.stdout}${r.stderr}`
  }
  const fenced = (body, marker = '```') => `# Guide\n\n${marker}markdown\n${body}${marker}\n`
  const task = '# Task ADR-001-T1: parse seconds\n\n**Depends-on:** none\n'
  const record = ['# ADR-009: Example', '## Existing Primitives Audit', 'x', '## Decision', 'x',
    '## Alternatives Considered', '- x', '## Consequences', 'x', ''].join('\n\n')
  const architecture = '# Architecture: Example\n\n**Tier:** 1\n\n## Module Map\n\nx\n\n## Dependency Contracts\n\nx\n'
  const frontMatter = '---\ndate: 2026-09-26\n---\n\n# Postmortem\n\n'
  const postmortem = '## Symptom\n\nx\n\n## Root Cause\n\nx\n\n## Investigation\n\nx\n\n## Lesson\n\nx\n'

  // UNCLAIMED is the dispatcher's own `not-recognised:` line and no gate's name. A gate
  // that ran and passed prints nothing, and a misrouted adr-lint answers "could not
  // run: not-recognised", so neither signal alone shows the file went nowhere.
  const unclaimed = (name, body, why) => {
    const out = said(name, body)
    assert.match(out, /^not-recognised: /m, `${why}: ${out}`)
    assert.doesNotMatch(out, /adr-lint|arch-lint|postmortem-verify|ADR ownership/, `${why}: ${out}`)
  }
  unclaimed('tutorial.md', fenced(task, '````'), 'a task in a four-backtick fence')
  unclaimed('tilde.md', fenced(task, '~~~'), 'a task in a tilde fence')
  unclaimed('guide.md', fenced(record), 'a record in a fence')
  unclaimed('arch-guide.md', fenced(architecture), 'an architecture document in a fence')
  unclaimed('pm-guide.md', `${frontMatter}\`\`\`markdown\n${postmortem}\`\`\`\n`, 'postmortem sections in a fence')
  // A Windows chaos round on 2.111.0-rc: an HTML comment block and a `<pre>` block are
  // examples too; a real title after a closed comment is still the document's own.
  unclaimed('comment.md', `# A guide\n\n<!--\n${task}-->\n`, 'a task title in an HTML comment block')
  unclaimed('pre.md', `# A guide\n\n<PRE class="x">\n${task}</pre>\n`, 'a task title in a <pre> block')
  assert.match(said('after-comment.md', `<!--\na note\n-->\n\n${task}`), /ADR ownership/, 'a comment block ends at its closer')
  // Codex review of 2.111.0-rc2: `</pre >` is a valid closer, and did not end the block.
  assert.match(said('pre-spaced.md', `<pre>\nexample\n</pre >\n\n${task}`), /ADR ownership/, 'a spaced </pre > closes the block')

  assert.match(said('bare-task.md', `# Guide\n\n${task}`), /ADR ownership/, 'the same task outside a fence is still a task')
  assert.match(said('bare-record.md', record), /adr-lint/, 'the same record outside a fence is still a record')
  assert.match(said('bare-arch.md', architecture), /arch-lint/, 'the same architecture document is still one')
  assert.match(said('bare-pm.md', `${frontMatter}${postmortem}`), /postmortem-verify/, 'the same postmortem is still one')
  // A fence closed by a CRLF line ends there, so a real title after it is still read.
  assert.match(said('crlf.md', `# Guide\r\n\r\n\`\`\`text\r\nexample\r\n\`\`\`\r\n${task}`), /ADR ownership/,
    'a CRLF closer closes the fence')
  // The fence grammar is record.py's, rule by rule. A shorter fence, a fence of the
  // other character, or a fence line with an info string does not close the outer
  // one, so the title after it is still inside the example...
  const outer = '`'.repeat(4)
  for (const [name, inner] of [['shorter', '```bash\nx\n```'], ['other-char', '~~~~'], ['info', `${outer}bash`]]) {
    unclaimed(`nested-${name}.md`, `# Guide\n\n${outer}markdown\n${inner}\n${task}${outer}\n`,
      `${name}: the outer fence is still open`)
  }
  // ...and a backtick line whose info string holds a backtick is inline code, not a
  // fence, so the title after it is the document's own.
  assert.match(said('inline.md', '# Guide\n\n```not a `fence`\n' + task), /ADR ownership/,
    'a backtick in the info string means no fence opened')
  rmSync(temp, { recursive: true, force: true })
})

test('a corpus that does not prefix its records with ADR- is still seen, and still spoken to', () => {
  // docs/BACKLOG.md §190, reported 2026-09-09 from a 41-record corpus. Two
  // findings, and the first is a REGRESSION this project shipped in v2.96.0.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-unprefixed-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  const record = (id, xref) => ['# ADR-' + id + ': probe', '',
    '**Status:** Accepted', '**Cross-references:** ' + xref,
    '**Served-path change:** None — this decision changes no served path.', '',
    '## Decision', '', 'Do it.', '',
    '## Alternatives Considered', '', '- Nothing.', '',
    '## Consequences', '', 'Done.', ''].join('\n')
  writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-002`'))
  writeFileSync(join(adrDir, '002-second.md'), record('002', 'none'))
  // ⚠ THE §66 GUARD, carried into this enumeration rather than reinvented: a
  // date-named file's YEAR must not be read as a record number, or widening the
  // glob trades one corpus's false absence for another's false record.
  writeFileSync(join(adrDir, '2026-07-12-router.md'), '# 2026-07-12 router notes\n\nprose\n')
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })

  // 1. The commit boundary must not be SILENT on a record that fails adr-lint.
  //    §185 stopped these being misrouted to the task branch and nothing claimed
  //    them instead, which traded a false failure for none — the worse direction.
  const dispatched = run('bash', [join(root, 'scripts', 'facts-gate-dispatch.sh'), join(adrDir, '001-first.md')],
    temp, undefined, { ...env, CLAUDE_PROJECT_DIR: temp })
  assert.match(`${dispatched.stdout}${dispatched.stderr}`, /adr-lint/,
    'a record the linter would fail must not pass the boundary unremarked')

  // 2. A cross-reference to a neighbour in the same directory resolves. The
  //    enumeration globbed `ADR-*.md`, so such a corpus enumerated NOTHING and
  //    every citation read as an absence.
  const linted = run('adr-lint', [join(adrDir, '001-first.md')], temp)
  assert.doesNotMatch(linted.stdout, /not a record in this corpus/)

  // The must-fail arms. Without them the fix could be "resolve everything".
  writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-404`'))
  assert.match(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
    /cites `ADR-404`, which is not a record in this corpus/, 'a genuinely absent record is still named')
  // ...and the §66 guard has to be ASSERTED, not merely fixtured: a GREEN mutant
  // said so. The date-named file above only proves the guard when something
  // depends on it, so cite the YEAR as a record — without the guard the date file
  // enumerates as ADR-2026 and this citation silently resolves.
  writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-2026`'))
  assert.match(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
    /cites `ADR-2026`, which is not a record in this corpus/,
    "a date-named file's year must not become a record number")
  // ...and EVERY separator a date is written with, not only the hyphen. Found by
  // listing awkward filenames against the pattern rather than by reading it:
  // `2026_07_12-x.md` walked past the borrowed guard and enumerated as ADR-2026,
  // which is §66 returning in a spelling nobody had checked (BACKLOG §191).
  for (const dated of ['2026_07_12-router.md', '2026.07.12-router.md']) {
    writeFileSync(join(adrDir, dated), '# ' + dated + '\n\nprose\n')
    writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-2026`'))
    assert.match(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
      /cites `ADR-2026`, which is not a record in this corpus/, dated)
    rmSync(join(adrDir, dated))
  }
  // ...and EVERY WIDTH, not only two digits. The separator fix above still read
  // `2026-9-9-x.md` as ADR-2026 because the guard demanded `\d{2}` — found one
  // round later by a different-lineage review executing the pattern. The year
  // half is anchored to 19|20, so the arm below proves a record whose slug opens
  // with a number is still enumerated rather than swept up with the dates.
  for (const dated of ['2026-9-9-router.md', '2026-9-09-router.md', '2026-07-router.md']) {
    writeFileSync(join(adrDir, dated), '# ' + dated + '\n\nprose\n')
    writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-2026`'))
    assert.match(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
      /cites `ADR-2026`, which is not a record in this corpus/, dated)
    rmSync(join(adrDir, dated))
  }
  // A TASK IS NOT A RECORD. `001-T2.md` enumerated as record 1, so a citation to
  // a record that does not exist resolved against its own task file and the
  // absence was masked (reported by review, 2026-09-09).
  writeFileSync(join(adrDir, '003-T1.md'), '# Task ADR-003-T1: x\n\nprose\n')
  writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-003`'))
  assert.match(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
    /cites `ADR-003`, which is not a record in this corpus/,
    'a task file must not stand in for the record it belongs to')
  rmSync(join(adrDir, '003-T1.md'))
  // ...and the must-fail arm for that guard: a record whose slug merely OPENS
  // with a T-and-a-number is still a record.
  writeFileSync(join(adrDir, '003-t1-storage.md'), record('003', 'none'))
  writeFileSync(join(adrDir, '001-first.md'), record('001', '`ADR-003`'))
  assert.doesNotMatch(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
    /cites `ADR-003`, which is not a record in this corpus/,
    'a record with a T-prefixed slug is still a record')
  rmSync(join(adrDir, '003-t1-storage.md'))
  rmSync(temp, { recursive: true, force: true })
})

test('a cited tracker id or section number is not reported as a missing file', () => {
  // docs/BACKLOG.md §191, triaged by the reporting corpus across all 21 findings
  // this branch produced there: 13 false. `_looks_like_a_path` claimed anything
  // with a slash OR a dot-suffix, so tracker ids and attribute references were
  // reported as files that do not exist, and a real file cited with a `:line`
  // suffix was reported missing because the suffix was matched as part of its name.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-xref-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  const cite = xref => ['# ADR-001: probe', '', '**Status:** Accepted',
    '**Cross-references:** ' + xref,
    '**Served-path change:** None — this decision changes no served path.', '',
    '## Decision', '', 'Do it.', '', '## Alternatives Considered', '', '- Nothing.', '',
    '## Consequences', '', 'Done.', ''].join('\n')
  writeFileSync(join(adrDir, 'ADR-001-probe.md'), cite('none'))
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })
  spawnSync('git', ['add', '-A'], { cwd: temp, timeout: 60_000 })
  const flagged = xref => {
    writeFileSync(join(adrDir, 'ADR-001-probe.md'), cite(xref))
    spawnSync('git', ['add', '-A'], { cwd: temp, timeout: 60_000 })
    return /no tracked file matches/.test(run('adr-lint', [join(adrDir, 'ADR-001-probe.md')], temp).stdout)
  }
  // The false ones, by the class the reporter counted them in.
  assert.equal(flagged('`ops/NCR-04`'), false, 'a tracker id is not a file')
  assert.equal(flagged('`obs/OBS-1`'), false, 'a tracker id is not a file')
  assert.equal(flagged('`PageAnalyser.llm_calls`'), false, 'an attribute reference is not a file')
  assert.equal(flagged('`§6.1`'), false, 'a section number is not a file')
  // A REAL file cited with a line suffix resolves to the file.
  assert.equal(flagged('`docs/adr/ADR-001-probe.md:137`'), false, 'the :line suffix is not part of the name')
  // ⚠ THE MUST-FAIL ARMS. Without these the fix could be "claim nothing", which
  // satisfies every assertion above — and this branch found two real stale paths
  // in the reporting corpus, so its true positives are the point of keeping it.
  assert.equal(flagged('`.tmp/scratch-notes.md`'), true, 'an untracked file is still reported')
  assert.equal(flagged('`docs/adr/ADR-404-gone.md:12`'), true, 'a stale path with a line suffix is still reported')
  // The six-character extension cutoff fixed the REPORTED attribute and not its
  // class: `PageAnalyser.calls` is five. A separator is required now, which also
  // retires the four misleading bare-filename findings the same report declined
  // to push on (BACKLOG §191, second round).
  assert.equal(flagged('`PageAnalyser.calls`'), false, 'a short attribute reference is not a file')
  assert.equal(flagged('`crypto.py`'), false, 'a bare filename cannot be resolved without a suffix match')
  rmSync(temp, { recursive: true, force: true })
})

test('a UTF-8 BOM does not hide a record from the commit boundary', () => {
  // Reported by a different-lineage review, 2026-09-09. `^#` does not match a
  // line that opens with EF BB BF on GNU grep 3.11 or busybox 1.37, and DOES on
  // the BSD grep macOS ships — so a BOM-led legacy record routed nowhere on
  // Linux and Windows and the boundary exited silently, preserving §190's
  // fail-open with three bytes.
  //
  // ⚠ THE ROUTING ARM BELOW CANNOT FAIL ON macOS, before or after the fix,
  // because BSD grep skips the BOM itself. It is a real assertion on the Linux
  // and Windows CI jobs and a vacuous one here, so the helper is asserted
  // DIRECTLY as well — that arm fails on every platform (CLAUDE.md §7).
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-bom-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  const BOM = '﻿'
  writeFileSync(join(adrDir, '001-legacy.md'), BOM + '# ADR-001: Legacy\n\nprose\n')
  writeFileSync(join(adrDir, '001-T2.md'), BOM + '# Task ADR-001-T2: legacy task\n\nprose\n')
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })

  const dispatch = join(root, 'scripts', 'facts-gate-dispatch.sh')
  const routed = run('bash', [dispatch, join(adrDir, '001-legacy.md')], temp, undefined,
    { ...env, CLAUDE_PROJECT_DIR: temp })
  assert.match(`${routed.stdout}${routed.stderr}`, /adr-lint/,
    'a BOM-led record must still reach the record gate')

  // The helper itself, on any platform: the first byte it emits is `#`.
  const stripped = run('bash', ['-c',
    'source /dev/stdin <<< "$(sed -n \'/^bom_free() {/,/^}/p\' "$1")"; bom_free "$2" | head -c 1',
    'bash', dispatch, join(adrDir, '001-legacy.md')], temp)
  assert.equal(stripped.stdout, '#', 'bom_free must strip a leading byte-order mark')
  // ...and must not eat a byte from a file that carries no mark.
  writeFileSync(join(adrDir, '002-plain.md'), '# ADR-002: Plain\n\nprose\n')
  const plain = run('bash', ['-c',
    'source /dev/stdin <<< "$(sed -n \'/^bom_free() {/,/^}/p\' "$1")"; bom_free "$2" | head -c 3',
    'bash', dispatch, join(adrDir, '002-plain.md')], temp)
  assert.equal(plain.stdout, '# A', 'bom_free must leave an unmarked file alone')
  // ⚠ AND A FILE WHOSE TITLE HAS NO TRAILING NEWLINE MUST SURVIVE. The first
  // version of this helper read the line into a variable, and `read` returns
  // non-zero at EOF even when it filled it — so such a record produced NOTHING
  // and stopped routing. `grep` matched it before the helper existed and missed
  // it after: a fail-open introduced by the fix for a fail-open (BACKLOG §193).
  // This arm fails on every platform, unlike the routing assertion above.
  writeFileSync(join(adrDir, '003-unterminated.md'), '# ADR-003: Unterminated')
  writeFileSync(join(adrDir, '004-bom-unterminated.md'), BOM + '# ADR-004: Unterminated')
  for (const name of ['003-unterminated.md', '004-bom-unterminated.md']) {
    const kept = run('bash', ['-c',
      'source /dev/stdin <<< "$(sed -n \'/^bom_free() {/,/^}/p\' "$1")"; bom_free "$2" | head -c 5',
      'bash', dispatch, join(adrDir, name)], temp)
    assert.equal(kept.stdout, '# ADR', name)
    const dispatched = run('bash', [dispatch, join(adrDir, name)], temp, undefined,
      { ...env, CLAUDE_PROJECT_DIR: temp })
    assert.match(`${dispatched.stdout}${dispatched.stderr}`, /adr-lint/, name)
  }
  rmSync(temp, { recursive: true, force: true })
})

test('a tracked path git has to quote is still a record, not an empty corpus', () => {
  // Reported by review, 2026-09-09 (BACKLOG §193). `core.quotePath=false` turns
  // off the escaping of NON-ASCII bytes and nothing else: a name holding a tab,
  // a newline, a backslash or a quote still comes back C-quoted and wrapped in
  // double quotes. The parser rejected those entries, so a corpus containing one
  // enumerated as EMPTY — which is the could-not-look-read-as-nothing this whole
  // change is about. `git ls-files -z` emits every name verbatim.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-quoted-'))
  const adrDir = join(temp, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  const record = n => ['# ADR-' + n + ': probe', '', '**Status:** Accepted',
    '**Cross-references:** `ADR-002`',
    '**Served-path change:** None — this decision changes no served path.', '',
    '## Decision', '', 'Do it.', '', '## Alternatives Considered', '', '- Nothing.', '',
    '## Consequences', '', 'Done.', ''].join('\n')
  writeFileSync(join(adrDir, '001-first.md'), record('001'))
  // A tab is legal in a POSIX filename and illegal on Windows. Build it, and if
  // the filesystem refuses, say which platform refused rather than asserting
  // nothing quietly.
  let quoted = null
  try {
    quoted = join(adrDir, '002-tab\there.md')
    writeFileSync(quoted, record('002'))
  } catch (err) {
    console.log(`skip: this filesystem refuses a tab in a filename (${process.platform}): ${err.code}`)
    rmSync(temp, { recursive: true, force: true })
    return
  }
  spawnSync('git', ['init', '-q', '.'], { cwd: temp, timeout: 60_000 })
  spawnSync('git', ['add', '-A'], { cwd: temp, timeout: 60_000 })
  // git really does quote it — assert the premise, or this test proves nothing.
  const listed = spawnSync('git', ['-c', 'core.quotePath=false', 'ls-files'],
    { cwd: temp, timeout: 60_000, encoding: 'utf8' })
  assert.match(listed.stdout, /"docs\/adr\/002-tab/, 'git must quote this name for the test to mean anything')
  assert.doesNotMatch(run('adr-lint', [join(adrDir, '001-first.md')], temp).stdout,
    /cites `ADR-002`, which is not a record in this corpus/,
    'a record git has to quote is still a record')
  rmSync(temp, { recursive: true, force: true })
})

test('editing a template does not fail the facts gate', () => {
  // A template ships placeholders on purpose. Reported 2026-08-25: editing a
  // user-global adr-template.md failed the gate, and because the path stayed in
  // mutationPaths it then blocked every later commit in the session, in every
  // repository. Selection was the bug, not the templates.
  const hook = join(root, 'scripts', 'run-shell-hook.mjs')
  for (const name of [
    'adr-template.md', 'architecture-template.md', 'spec-template.md',
    'task-template.md', 'tasks-readme-template.md', 'adr-archive-readme-template.md',
  ]) {
    const target = join(root, 'templates', name)
    const payload = JSON.stringify({ tool_input: { file_path: target } })
    expectExit(run(process.execPath, [hook, 'facts-gate-dispatch.sh'], root, payload), 0, name)
  }

  // A template outside a templates/ directory: this is what makes the filename
  // rule load-bearing. Without it the six above still pass on their directory
  // alone, and the check reads green while covering half of what it claims.
  const loose = mkdtempSync(join(os.tmpdir(), 'quality-harness-template-'))
  const stray = join(loose, 'service-adr-template.md')
  writeFileSync(stray, [
    '# ADR-000: <decision>', '', '## Existing Primitives Audit', '- <what exists>', '',
    '## Decision', '<what is decided>', '', '## Alternatives Considered', '- <option>', '',
    '## Consequences', '- <result>', '',
  ].join('\n'))
  expectExit(
    run(process.execPath, [hook, 'facts-gate-dispatch.sh'], loose,
      JSON.stringify({ tool_input: { file_path: stray } })),
    0,
    'template outside a templates directory',
  )

  // The gates themselves stay strict when asked directly — a placeholder ADR is
  // still not a valid ADR, which is the distinction this fix preserves. Under
  // `templates/` it is no record at all (ADR-092 Decision 1), so adr-lint says
  // not-recognised; the same text outside it still fails.
  expectExit(run('adr-lint', [join(root, 'templates', 'adr-template.md')]), 2, 'direct adr-lint')
  const outside = join(loose, 'adr-template.md')
  writeFileSync(outside, readFileSync(join(root, 'templates', 'adr-template.md')))
  expectExit(run('adr-lint', [outside], loose), 1, 'direct adr-lint outside templates/')
})

test('a record beside its tasks owns them, whatever the corpus is named', () => {
  // Ownership was resolved by scanning the task's parent AND the directory above
  // it, then disambiguating on an `# ADR-<id>` title. A corpus using date-named
  // records has no such id, so the filter never engaged and every sibling record
  // counted: measured 2026-08-25, a real repository reported "found 22" for a
  // task whose owner sat right beside it. The directory above is now consulted
  // only when the record is genuinely not next to its tasks.
  const repo = mkdtempSync(join(os.tmpdir(), 'quality-harness-owner-'))
  const adrRoot = join(repo, 'docs', 'adr')
  mkdirSync(adrRoot, { recursive: true })
  cpSync(fixture, join(adrRoot, '2026-07-15-web-pool'), { recursive: true })

  const record = [
    '# Some Unrelated Decision', '', '## Existing Primitives Audit', '- x', '',
    '## Decision', 'd', '', '## Alternatives Considered', '- a', '', '## Consequences', '- c', '',
  ].join('\n')
  for (let index = 0; index < 22; index += 1) {
    writeFileSync(join(adrRoot, `2026-0${(index % 9) + 1}-${index}-thing.md`), record)
  }

  const task = join(adrRoot, '2026-07-15-web-pool', 'tasks', 'T1-fixture.md')
  const hook = join(root, 'scripts', 'run-shell-hook.mjs')
  const result = run(process.execPath, [hook, 'facts-gate-dispatch.sh'], repo,
    JSON.stringify({ tool_input: { file_path: task } }))
  assert.doesNotMatch(
    result.stderr,
    /expected exactly one owning ADR/,
    `ownership must not widen past the record beside the tasks\n${result.stderr}`,
  )
  expectExit(result, 0, 'date-named corpus beside a nested record')
})

// An outside report, 2026-10-20, from a date-named corpus: the record sat BESIDE its directory, `docs/adr/<slug>.md` for
// `docs/adr/<slug>/tasks/`, which is the pairing adr-lint itself makes. The directory above the tasks held no record, so
// ownership widened to docs/adr and counted every record there: "expected exactly one owning ADR, found 22".
test('a record beside its directory owns its tasks, and with it gone the ambiguity is still said', () => {
  const repo = mkdtempSync(join(os.tmpdir(), 'quality-harness-owner-'))
  const adrRoot = join(repo, 'docs', 'adr')
  const slug = join(adrRoot, '2026-07-15-web-pool')
  mkdirSync(adrRoot, { recursive: true })
  cpSync(fixture, slug, { recursive: true })
  writeFileSync(`${slug}.md`, readFileSync(join(slug, 'ADR-001-selftest.md')))
  rmSync(join(slug, 'ADR-001-selftest.md'))
  const record = [
    '# Some Unrelated Decision', '', '## Existing Primitives Audit', '- x', '',
    '## Decision', 'd', '', '## Alternatives Considered', '- a', '', '## Consequences', '- c', '',
  ].join('\n')
  for (let index = 0; index < 22; index += 1) {
    writeFileSync(join(adrRoot, `2026-0${(index % 9) + 1}-${index}-thing.md`), record)
  }
  const task = join(slug, 'tasks', 'T1-fixture.md')
  const hook = join(root, 'scripts', 'run-shell-hook.mjs')
  const gate = () => run(process.execPath, [hook, 'facts-gate-dispatch.sh'], repo, JSON.stringify({ tool_input: { file_path: task } }))
  const beside = gate()
  assert.doesNotMatch(beside.stderr, /expected exactly one owning ADR/, `the record beside the directory owns its tasks\n${beside.stderr}`)
  expectExit(beside, 0, 'date-named corpus beside a sibling record')
  // With the sibling gone nothing owns the task, and the 22 records around it are still said as ambiguous.
  rmSync(`${slug}.md`)
  const gone = gate()
  assert.match(gone.stderr, /expected exactly one owning ADR \(ADR-001-T1-fixture\), found 22/, gone.stderr)
  // The Codex review of cdcfcf84..290669db: a sibling whose id the task does not name is not its owner; the id filter
  // every other candidate meets applies to it too.
  writeFileSync(`${slug}.md`, readFileSync(join(fixture, 'ADR-001-selftest.md')))
  writeFileSync(task, readFileSync(task, 'utf8').replace(/^# Task ADR-001-T1-fixture/, '# Task ADR-999-T1'))
  const other = gate()
  assert.match(other.stderr, /expected exactly one owning ADR \(ADR-999-T1\), found 22/, other.stderr)
})

test('the facts hook parses payloads in Node without jq or Python', () => {
  const hook = join(root, 'scripts', 'run-shell-hook.mjs')
  const dispatcher = readFileSync(join(root, 'scripts', 'facts-gate-dispatch.sh'), 'utf8')
  assert.doesNotMatch(dispatcher, /\b(?:jq|python3?|python)\b/i)
  expectExit(run(process.execPath, [hook, 'facts-gate-dispatch.sh'], fixture, '{not json'), 0, 'unreadable hook input')
})

test('the facts hook fails closed for deleted archive catalogs and directories', () => {
  const hook = join(root, 'scripts', 'run-shell-hook.mjs')
  for (const deletion of ['catalog', 'directory']) {
    const repo = mkdtempSync(join(os.tmpdir(), `quality-harness-archive-${deletion}-`))
    const archive = join(repo, 'docs', 'adr-archive')
    const catalog = join(archive, 'README.md')
    mkdirSync(archive, { recursive: true })
    writeFileSync(catalog, '# ADR Archive\n\n**Lifecycle:** Frozen historical ADR records\n')
    expectExit(run('git', ['init', '-b', 'task/test'], repo), 0, `${deletion} git init`)
    expectExit(run('git', ['add', 'docs/adr-archive/README.md'], repo), 0, `${deletion} git add`)
    expectExit(run('git', [
      '-c', 'user.name=Quality Harness',
      '-c', 'user.email=quality-harness@example.invalid',
      'commit', '-m', 'archive fixture',
    ], repo), 0, `${deletion} git commit`)

    const target = deletion === 'catalog' ? catalog : archive
    rmSync(target, { force: true, recursive: deletion === 'directory' })
    const payload = JSON.stringify({ tool_input: { file_path: target } })
    // A deleted archive catalog is still SEEN and still named — the gate advises
    // now rather than refusing, and the difference that matters is whether the
    // finding reaches anyone, not whether it stops the call.
    const gated = run(process.execPath, [hook, 'facts-gate-dispatch.sh'], repo, payload)
    expectExit(gated, 0, `deleted archive ${deletion}`)
    assert.match(gated.stderr, /adr-retire-check/, `deleted archive ${deletion}\n${gated.stderr}`)
  }
})

test('focused false-green regressions remain closed', () => {
  const result = run('python3', [
    join(testDir, 'gate-regressions.py'),
    bin,
    join(root, 'skills', 'postmortem', 'SKILL.md'),
    repoRoot,
  ], fixture, undefined, harnessEnv)
  expectExit(result, 0, 'gate regressions')
})

test('adr-lint reports Go fences whose required success is unreachable', (t) => {
  // Reported from a consumer's ADR-008 T2. The fence required a PASS marker
  // from internal/web while running only internal/billing, then rejected Go's
  // healthy status for a selected embed-only package. Each fence rewrite
  // invalidated its evidence digest, so this belongs at authoring time.
  const repo = mkdtempSync(join(os.tmpdir(), 'quality-harness-go-fence-'))
  t.after(() => rmSync(repo, { recursive: true, force: true }))
  const unit = join(repo, 'docs', 'adr', 'ADR-015-green-path')
  cpSync(fixture, unit, { recursive: true })

  const billing = join(repo, 'internal', 'billing')
  const assets = join(billing, 'assets')
  const web = join(repo, 'internal', 'web')
  mkdirSync(assets, { recursive: true })
  mkdirSync(web, { recursive: true })
  writeFileSync(join(repo, 'go.mod'), 'module example.invalid/green-path\n\ngo 1.22\n')
  writeFileSync(join(billing, 'billing.go'), 'package billing\n')
  const billingTest = join(billing, 'billing_test.go')
  const selectedDefinition = [
    'package billing', '',
    'import "testing"', '',
    'func TestBilling(t *testing.T) {}', '',
  ].join('\n')
  writeFileSync(billingTest, selectedDefinition)
  writeFileSync(join(billing, 'strings_test.go'), [
    'package billing', '',
    'import "testing"', '',
    'const commentStart = "/*"', '',
    'func TestStringDelimiters(t *testing.T) {}', '',
    'const commentEnd = "*/"', '',
    '  /* generated */ func TestCommentPrefixed(t *testing.T) {}', '',
    '// func TestLexicalOnly(t *testing.T) {}',
    '/*',
    'func TestLexicalOnly(t *testing.T) {}',
    '*/',
    'const quotedOnly = "func TestLexicalOnly(t *testing.T) {}"',
    'const rawOnly = `',
    'func TestLexicalOnly(t *testing.T) {}',
    '`', '',
  ].join('\n'))
  writeFileSync(join(assets, 'assets.go'), 'package assets\n')
  writeFileSync(join(web, 'web.go'), 'package web\n')
  writeFileSync(join(web, 'web_test.go'), [
    'package web', '',
    'import "testing"', '',
    'func TestOnlyWeb(t *testing.T) {}', '',
  ].join('\n'))
  expectExit(run('git', ['init', '-q'], repo), 0, 'Go-fence fixture git init')
  expectExit(run('git', ['add', '--all'], repo), 0, 'Go-fence fixture git add')

  const adr = join(unit, 'ADR-001-selftest.md')
  const tasks = join(unit, 'tasks')
  const task = join(tasks, 'T1-fixture.md')
  const taskSource = readFileSync(task, 'utf8')
  const acceptanceBlock = /(## Acceptance\n\n```bash\n)[\s\S]*?(\n```\n\n## Tests)/
  const lint = (commands, label) => {
    const rewritten = taskSource.replace(
      acceptanceBlock,
      (_whole, open, close) => `${open}${commands}${close}`,
    )
    assert.notEqual(rewritten, taskSource, `${label}: fixture Acceptance was not replaced`)
    writeFileSync(task, rewritten)
    const result = run('adr-lint', [adr, tasks], repo)
    expectExit(result, 0, label)
    return result.stdout
  }

  const unreachable = /advice: .*requires `PASS: Test[A-Za-z0-9_]+`/m
  const noTestFiles = /advice: .*rejects Go's healthy `\[no test files\]` status/m
  const expectNoGoAdvice = (output, label) => {
    assert.doesNotMatch(output, unreachable, `${label}:\n${output}`)
    assert.doesNotMatch(output, noTestFiles, `${label}:\n${output}`)
  }

  const dirty = lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestOnlyWeb' go-test.out &&",
    "! grep -qF '[no test files]' go-test.out",
  ].join('\n'), 'unreachable required success')
  assert.match(dirty, /advice: .*requires `PASS: TestOnlyWeb`/m, dirty)
  assert.match(dirty, /`internal\/web\/web_test\.go`/, dirty)
  assert.match(dirty, /`\.\/internal\/billing\/\.\.\.`/, dirty)
  assert.match(dirty, noTestFiles, dirty)

  for (const [option, statusPattern] of [
    ['-q', 'no test files'],
    ['-qE', '\\[no test files\\]'],
  ]) {
    const regexDirty = lint([
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      `grep ${option} 'PASS: TestOnlyWeb' go-test.out &&`,
      `! grep ${option} '${statusPattern}' go-test.out`,
    ].join('\n'), `${option} grep forms`)
    assert.match(regexDirty, unreachable, regexDirty)
    assert.match(regexDirty, noTestFiles, regexDirty)
  }

  // Adding the package that owns the required test clears only that finding;
  // the deliberately bad healthy-status exclusion remains independently red.
  const correctedScope = lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... ./internal/web/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestOnlyWeb' go-test.out &&",
    "! grep -qF '[no test files]' go-test.out",
  ].join('\n'), 'corrected package scope')
  assert.doesNotMatch(correctedScope, unreachable, correctedScope)
  assert.match(correctedScope, noTestFiles, correctedScope)

  // A direct definition under an already-selected package is the other
  // positive control. Keep the out-of-scope copy too: one selected definition
  // is enough, while the healthy-status finding remains observable.
  writeFileSync(billingTest, `${selectedDefinition}func TestOnlyWeb(t *testing.T) {}\n`)
  const selected = lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestOnlyWeb' go-test.out &&",
    "! grep -qF '[no test files]' go-test.out",
  ].join('\n'), 'selected direct definition')
  assert.doesNotMatch(selected, unreachable, selected)
  assert.match(selected, noTestFiles, selected)
  writeFileSync(billingTest, selectedDefinition)

  // A Go-aware source scan must not turn comment delimiters inside strings
  // into a block comment that erases a real definition between them.
  expectNoGoAdvice(lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestStringDelimiters' go-test.out",
  ].join('\n'), 'Go strings containing comment delimiters'),
    'Go strings containing comment delimiters')

  expectNoGoAdvice(lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestCommentPrefixed' go-test.out",
  ].join('\n'), 'comment-prefixed Go test definition'),
    'comment-prefixed Go test definition')

  const lexicalOnly = lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestLexicalOnly' go-test.out",
  ].join('\n'), 'Go comments and strings are not definitions')
  assert.match(lexicalOnly,
    /requires `PASS: TestLexicalOnly`, but source inspection found no tracked direct/,
    lexicalOnly)

  const platformProbe = [
    'import json, runpy, sys',
    "module = runpy.run_path(sys.argv[1], run_name='adr_lint_case_probe')",
    "scope = module['_go_package_scope']('./Internal/Web/...')",
    "selects = module['_go_package_selects']",
    "print(json.dumps([selects(scope, 'internal/web/web_test.go', platform) for platform in ('darwin', 'win32', 'linux')]))",
  ].join('; ')
  const platformResult = run('python3', ['-c', platformProbe, join(bin, 'adr-lint')], repo)
  expectExit(platformResult, 0, 'simulated package path case semantics')
  assert.deepEqual(JSON.parse(platformResult.stdout), [true, true, false])

  // The selected embed-only package is unchanged. Removing only the invalid
  // exclusion is enough to make this a clean, statically reachable fence.
  expectNoGoAdvice(lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestBilling' go-test.out",
  ].join('\n'), 'healthy embed-only package'), 'healthy embed-only package')

  // `no tests to run` is Go's vacuity signal for a filter that selected
  // nothing. It remains a valid exclusion and is not `[no test files]`.
  expectNoGoAdvice(lint([
    'set -o pipefail',
    'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
    "grep -qF 'PASS: TestBilling' go-test.out &&",
    "! grep -qF 'no tests to run' go-test.out",
  ].join('\n'), 'no-tests-to-run guard'), 'no-tests-to-run guard')

  for (const sink of ['.', '..', '/', 'out/']) {
    expectNoGoAdvice(lint([
      'set -o pipefail',
      `go test -v ./internal/billing/... 2>&1 | tee ${sink} &&`,
      `grep -qF 'PASS: TestOnlyWeb' ${sink}`,
    ].join('\n'), `directory sink ${sink}`), `directory sink ${sink}`)
  }

  const noVerdictControls = new Map([
    ['changed cwd', [
      'set -o pipefail',
      'cd internal &&',
      'go test -v ./billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' go-test.out",
    ].join('\n')],
    ['unrelated sink', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' other.out",
    ].join('\n')],
    ['inert exclusion', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' go-test.out &&",
      "! grep -qF '[no test files]' go-test.out || true",
    ].join('\n')],
    ['second Go command', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee billing.out &&',
      'go test -v ./internal/web/... 2>&1 | tee web.out &&',
      "grep -qF 'PASS: TestOnlyWeb' web.out",
    ].join('\n')],
    ['dynamic package', [
      'set -o pipefail',
      'go test -v "$PACKAGES" 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' go-test.out",
    ].join('\n')],
    ['dynamic sink', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee "$OUT" &&',
      "grep -qF 'PASS: TestOnlyWeb' \"$OUT\"",
    ].join('\n')],
    ['dynamic pattern', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      'grep -qF "PASS: $TEST_NAME" go-test.out',
    ].join('\n')],
    ['non-verbose output', [
      'set -o pipefail',
      'go test ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' go-test.out",
    ].join('\n')],
    ['list-only output', [
      'set -o pipefail',
      'go test -v -list TestOnlyWeb ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' go-test.out",
    ].join('\n')],
    ['uppercase healthy status', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestBilling' go-test.out &&",
      "! grep -qF '[NO TEST FILES]' go-test.out",
    ].join('\n')],
    ['BRE unescaped bracket status', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestBilling' go-test.out &&",
      "! grep -q '[no test files]' go-test.out",
    ].join('\n')],
    ['ERE unescaped bracket status', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestBilling' go-test.out &&",
      "! grep -qE '[no test files]' go-test.out",
    ].join('\n')],
    ['prefixed healthy status', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestBilling' go-test.out &&",
      "! grep -qF 'prefix [no test files]' go-test.out",
    ].join('\n')],
    ['double-space PASS marker', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS:  TestOnlyWeb' go-test.out",
    ].join('\n')],
    ['standard-stream sink', [
      'set -o pipefail',
      'go test -v ./internal/billing/... 2>&1 | tee - &&',
      "grep -qF 'PASS: TestOnlyWeb' -",
    ].join('\n')],
    ['unknown joined flag', [
      'set -o pipefail',
      'go test -v -mystery=value ./internal/billing/... 2>&1 | tee go-test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' go-test.out",
    ].join('\n')],
    ['non-Go fence', [
      'set -o pipefail',
      'python3 -m unittest 2>&1 | tee test.out &&',
      "grep -qF 'PASS: TestOnlyWeb' test.out",
    ].join('\n')],
  ])
  for (const [label, commands] of noVerdictControls) {
    expectNoGoAdvice(lint(commands, label), label)
  }
})

// A corpus with history: the fixture copied into a repo of its own, with one
// content rule broken and one evidence claim unbacked.
// Removed when the file ends (BACKLOG §310): an aged corpus is a whole repository.
const agedRepos = []
test.after(() => { for (const dir of agedRepos) rmSync(dir, { recursive: true, force: true }) })
function agedCorpus(prefix, config) {
  const repo = mkdtempSync(join(os.tmpdir(), prefix))
  agedRepos.push(repo)
  spawnSync('git', ['init', '-q', repo], { encoding: 'utf8', timeout: 60_000 })
  const adrDir = join(repo, 'docs', 'adr')
  mkdirSync(adrDir, { recursive: true })
  cpSync(join(fixture, 'ADR-001-selftest.md'), join(adrDir, 'ADR-001-old.md'))
  cpSync(join(fixture, 'tasks'), join(adrDir, 'tasks'), { recursive: true })

  // Content: a section that is present and empty considered no alternatives.
  const adr = join(adrDir, 'ADR-001-old.md')
  writeFileSync(adr, readFileSync(adr, 'utf8')
    .replace(/(## Alternatives Considered\n)[\s\S]*?(?=\n## )/, '$1\n'))
  if (config !== null) writeFileSync(join(repo, '.quality-harness.json'), config)
  return { repo, adr, tasks: join(adrDir, 'tasks') }
}

test('an evidenced task whose Affected Files git ignores is reported, with the pattern', () => {
  // docs/BACKLOG.md §65. An acceptance fence runs against the WORKTREE, so a
  // file .gitignore matches carries tool-written exit-0 evidence and still ships
  // to nobody. Reported from a Go repository whose bare `cross-agent-chat`
  // pattern also matched `cmd/cross-agent-chat/`, leaving a clean clone that did
  // not build and a credential guard in no committed file.
  //
  // THROUGH adr-lint, not against `ignored_paths`. The first version of this
  // work asserted the helper directly and the campaign caught it: both
  // mutations — removing the report and removing the could-not-run guard — came
  // back GREEN, because nothing drove the path they broke. Third instance of
  // that error in one day, and the tell each time was a catalogue entry naming
  // a test file that never exercises the change.
  const { repo, adr, tasks } = agedCorpus('quality-harness-ignored-', null)
  writeFileSync(join(repo, '.gitignore'), 'thing\n')
  mkdirSync(join(repo, 'cmd', 'thing'), { recursive: true })
  writeFileSync(join(repo, 'cmd', 'thing', 'main.go'), 'package main\n')
  writeFileSync(join(repo, 'kept.go'), 'package main\n')

  const taskFile = join(tasks, readdirSync(tasks).find(n => /^T\d/.test(n)))
  const before = readFileSync(taskFile, 'utf8')
  // The check only asks of a task carrying PASSING evidence — a path that does
  // not exist yet is the normal state of a task being written, so the question
  // is only meaningful once a fence has run against the worktree.
  const withRows = files => before.replace(
    /(## Affected Files\n)[\s\S]*?(?=\n## )/,
    `$1\n| File | Change | Why |\n|---|---|---|\n`
    + files.map(f => `| \`${f}\` | edit | w |\n`).join(''))
    .replace(/(## Verification Log\n)[\s\S]*$/,
      `$1\n- 2026-08-29 · abc1234 · exit 0 · \`true\` · acceptance-sha256:${'0'.repeat(64)}\n`)

  writeFileSync(taskFile, withRows(['cmd/thing/main.go']))
  const ignored = run('adr-lint', [adr, tasks], repo)
  assert.match(ignored.stdout, /git IGNORES it \(pattern `thing`\)/,
    `the ignored path and the pattern that matched it:\n${ignored.stdout}`)

  // The must-fail direction (CLAUDE.md §4): a TRACKED path must produce nothing,
  // or "report every Affected File" satisfies the assertion above and the
  // finding means nothing.
  writeFileSync(taskFile, withRows(['kept.go']))
  const clean = run('adr-lint', [adr, tasks], repo)
  assert.doesNotMatch(clean.stdout, /git IGNORES it/,
    `a tracked path is not a finding:\n${clean.stdout}`)

  // A HUMAN-OBSERVED ROW IS EVIDENCE HERE TOO, because this check's reasoning is
  // about the WORKTREE and a human ran the fence against the same one —
  // arguably more so, since a hand-run fence leaves no tool-written record of
  // what it touched. Reported 2026-08-29: three checks in this gate shared the
  // "has passing evidence" concept and this one drew the line differently, so
  // relabelling a task to human-observed bought exemption from one and not the
  // others (docs/BACKLOG.md §69).
  writeFileSync(taskFile, withRows(['cmd/thing/main.go'])
    .replace(/- 2026-08-29 · abc1234 · exit 0 · [^\n]*/,
      '- 2026-08-29 · human-observed · PASS — a person confirmed it'))
  const humanObserved = run('adr-lint', [adr, tasks], repo)
  assert.match(humanObserved.stdout, /git IGNORES it \(pattern `thing`\)/,
    `a human-observed row is passing evidence for this check:\n${humanObserved.stdout}`)

  // AND WHEN IT COULD NOT ASK, IT SAYS SO. Outside a repository there is no
  // answer to be had, and reporting silence would be "I could not look" wearing
  // the words of "there is nothing" (ADR-005). This case is why the probe
  // returns None rather than {}: with both spelled {} the guard had no
  // observable effect, and the campaign proved it by removing the guard and
  // killing nothing.
  const bare = agedCorpus('quality-harness-noрepo-', null)
  rmSync(join(bare.repo, '.git'), { recursive: true, force: true })
  const bareTask = join(bare.tasks, readdirSync(bare.tasks).find(n => /^T\d/.test(n)))
  writeFileSync(bareTask, withRows(['cmd/thing/main.go']))
  const unasked = run('adr-lint', [bare.adr, bare.tasks], bare.repo)
  assert.match(unasked.stdout, /could not ask git/,
    `a check that did not run must say so:\n${unasked.stdout}`)
})

// adr-lint reads Affected Files as decision-corpus does (the Codex review of the 3.8.40 plan): a row needs no leading
// pipe, and inside a table a line with no pipe is a one-cell row. Requiring the pipe dropped a second `add` of one file
// from the blocking collision check, with no advice, and an ignored path from the ignored-path check.
test('a pipe-less Affected Files row is a row: a second add still collides, and an ignored path is still named', () => {
  const { repo, adr, tasks } = agedCorpus('quality-harness-pipeless-', null)
  const t1 = join(tasks, 'T1-fixture.md')
  const template = readFileSync(t1, 'utf8')
  const withTable = (text, table) => text.replace(/(## Affected Files\n)[\s\S]*?(?=\n## )/, `$1\n${table}`)
  writeFileSync(join(tasks, 'README.md'), readFileSync(join(tasks, 'README.md'), 'utf8') + '| 2 | [T2-twin](T2-twin.md) | S | none | pending |\n')
  const lintWith = (one, two) => {
    writeFileSync(t1, withTable(template, one))
    writeFileSync(join(tasks, 'T2-twin.md'), withTable(template.replace(/\bT1\b/g, 'T2'), two))
    return run('adr-lint', [adr, tasks], repo).stdout
  }
  const piped = '| File | Change | Why |\n|---|---|---|\n'
  const adds = piped + '| `src/a.js` | add | x |\n'
  const collides = /`src\/a\.js` is added by T1, T2/
  assert.match(lintWith(adds, adds), collides, 'the control: two piped add rows collide')
  assert.match(lintWith(adds, piped + '| `src/b.js` | edit | y |\n`src/a.js` | add | y |\n'), collides, 'a row without its leading pipe')
  assert.match(lintWith(adds, 'File | Change | Why\n--- | --- | ---\n`src/a.js` | add | y\n'), collides, 'a table with no edge pipes')
  assert.doesNotMatch(lintWith(adds, 'File | Change | Why\n--- | --- | ---\n`src/a.js` | edit | y\n'), collides, 'an edit row does not collide')
  // The Change column is the header's, not always the second (the Codex review of v3.8.39..1d991b64), and an HTML block
  // ends a table, so a second table reads its own header.
  assert.match(lintWith(adds, 'File | Why | Change\n--- | --- | ---\n`src/a.js` | y | add\n'), collides, 'Change in the third column')
  assert.match(lintWith(adds, piped + '| `src/b.js` | edit | y |\n<!-- between -->\nFile | Why | Change\n--- | --- | ---\n`src/a.js` | y | add\n'), collides, 'an HTML block ends a table')
  assert.match(lintWith(adds, piped + '| `src/b.js` | edit | y |\n<https://example.com>\nFile | Why | Change\n--- | --- | ---\n`src/a.js` | add | read\n'), collides, 'an autolink is a row of the table')
  assert.match(lintWith(adds, piped + '| `src/b.js` | edit | y |\n<div>\nFile | Why | Change\n--- | --- | ---\n`src/a.js` | y | add\n'), collides, 'a block-level tag ends a table')
  // Case folds as JavaScript's `/i` does: `ſ` is not `s`, so `<ſcript>` is inline and the table goes on (re.A).
  assert.match(lintWith(adds, piped + '| `src/b.js` | edit | y |\n<ſcript>\nFile | Why | Change\n--- | --- | ---\n`src/a.js` | add | y\n'), collides, 'a long s does not fold to s')
  assert.match(lintWith(adds, piped + '| `src/b.js` | edit | y |\n<div x>\nFile | Why | Change\n--- | --- | ---\n`src/a.js` | add | y\n'), collides, 'a no-break space after the tag name is not a block start')
  // A pipe-less table has data rows, and an empty one still has none.
  const noRows = /T2-twin\.md: Affected Files table has no data rows/
  assert.doesNotMatch(lintWith(adds, 'File | Change | Why\n--- | --- | ---\n`src/b.js` | edit | y\n'), noRows)
  assert.match(lintWith(adds, piped), noRows)

  // The ignored-path check asks only of a task with passing evidence.
  writeFileSync(join(repo, '.gitignore'), 'thing\n')
  mkdirSync(join(repo, 'cmd', 'thing'), { recursive: true })
  writeFileSync(join(repo, 'cmd', 'thing', 'main.go'), 'package main\n')
  writeFileSync(join(repo, 'kept.go'), 'package main\n')
  const evidenced = table => withTable(template, table).replace(/(## Verification Log\n)[\s\S]*$/,
    `$1\n- 2026-08-29 · abc1234 · exit 0 · \`true\` · acceptance-sha256:${'0'.repeat(64)}\n`)
  const ignoredWith = table => { writeFileSync(t1, evidenced(table)); return run('adr-lint', [adr, tasks], repo).stdout }
  const named = /T1-fixture\.md: Affected Files names `cmd\/thing\/main\.go`, and git IGNORES it/
  assert.match(ignoredWith('File | Change | Why\n--- | --- | ---\n`cmd/thing/main.go` | edit | w\n'), named, 'a pipe-less table')
  assert.match(ignoredWith(piped + '| `kept.go` | edit | w |\n`cmd/thing/main.go`\n'), named, 'a one-cell row inside the table')
  assert.doesNotMatch(ignoredWith(piped + '| `kept.go` | edit | w |\n\n`cmd/thing/main.go`\n'), named, 'after a blank line it is prose')
  assert.doesNotMatch(ignoredWith(piped + '| `kept.go` | edit | w |\n- `cmd/thing/main.go`\n'), named, 'a list item under the table is not a row of it')
  assert.doesNotMatch(ignoredWith('| File | Change |\n|---|---|---|\n| `kept.go` | edit |\n`cmd/thing/main.go`\n'), named, 'a delimiter of another count opens no table')
  assert.match(ignoredWith('| File | Change | Why |\n--- | --- | ---\n| `kept.go` | edit | w |\n`cmd/thing/main.go`\n'), named, 'a trailing pipe adds no cell')
  assert.match(ignoredWith(piped + '| `kept.go` | edit | w |\n<span>note</span>\n`cmd/thing/main.go`\n'), named, 'inline HTML is a row of the table')
})

// A README row needs no leading pipe either (BACKLOG §381, the leading-pipe class). `done_task_ids` and the status
// vocabulary check read only `|` lines, so `1 | [T1-fixture](T1-fixture.md) | S | none | done` was a done claim nobody
// checked against its Verification Log, and an unknown status word nobody named.
test('a README row without its leading pipe is still a done claim the evidence check reads', () => {
  const { repo, adr, tasks } = agedCorpus('quality-harness-pipeless-readme-', null)
  const readme = join(tasks, 'README.md')
  const original = readFileSync(readme, 'utf8')
  const t1 = join(tasks, 'T1-fixture.md')
  writeFileSync(t1, readFileSync(t1, 'utf8').replace(/(## Verification Log\n)[\s\S]*?(?=\n## |$)/, '$1\n'))
  const withRow = row => { writeFileSync(readme, original.replace(/^\| 1 \| \[T1-fixture\].*$/m, row)); return run('adr-lint', [adr, tasks], repo) }
  const unbacked = /T1 is marked done but its Verification Log has no exit-0 entry|marked done but its Verification Log has no exit-0 entry/
  const piped = withRow('| 1 | [T1-fixture](T1-fixture.md) | S | none | done |')
  expectExit(piped, 1, 'the control: a piped done row with no evidence blocks')
  assert.match(piped.stdout, unbacked)
  const bare = withRow('1 | [T1-fixture](T1-fixture.md) | S | none | done')
  expectExit(bare, 1, 'a done row without its leading pipe blocks the same way')
  assert.match(bare.stdout, unbacked)
  assert.doesNotMatch(withRow('1 | [T1-fixture](T1-fixture.md) | S | none | pending').stdout, unbacked, 'a pending row claims nothing')
  assert.match(withRow('1 | [T1-fixture](T1-fixture.md) | S | none | wip').stdout, /README\.md: T1 has status `wip`, which this reader does not act on/,
    'an unknown status without its leading pipe is still named')
})

// The Codex review of b37e3815: reading README tables as GFM does lost two things the status check had. A delimiter
// whose cell count is not its header's is no GFM table, and the status word under it went unnamed; and a header row
// was read as a body row, so a header naming a task id said that task "has status `status`".
test('a README status table keeps its advice under a miscounted delimiter, and its header is no status row', () => {
  const { repo, adr, tasks } = agedCorpus('quality-harness-readme-status-table-', null)
  const readme = join(tasks, 'README.md')
  const original = readFileSync(readme, 'utf8')
  const withTable = table => { writeFileSync(readme, `${original}\n${table}\n`); return run('adr-lint', [adr, tasks], repo) }
  assert.match(withTable('| Task | Status |\n|---|---|\n| T1 | wip |').stdout, /README\.md: T1 has status `wip`, which this reader does not act on/,
    'the control: a status word in a well-formed table is named')
  assert.match(withTable('| Task | Status |\n|---|---|---|\n| T1 | wip |').stdout, /README\.md: T1 has status `wip`, which this reader does not act on/,
    'a delimiter with one cell too many still opens the status table')
  const header = withTable('| Item | Status | T1 |\n|---|---|---|\n| x | wip | T1 |').stdout
  assert.doesNotMatch(header, /T1 has status `status`/, 'a header naming a task id is not that task\'s status row')
  assert.match(header, /README\.md: T1 has status `wip`, which this reader does not act on/, 'the body row under it is read with its own Status column')
})

// A task path that would break a default Windows clone is advised at authoring
// time (BACKLOG §231): MAX_PATH is 260, Git for Windows does not set
// core.longpaths, and retiring a record adds eight characters (`docs/adr` →
// `docs/adr-archive`), which is how the ceiling here rose from 149 to 157 with
// no task written. Measured as the ARCHIVED length, so a name that fits today
// and breaks on retirement is caught while it can still be renamed.
test('a task whose archived path would exceed the Windows ceiling is advised, one under it is not', () => {
  const { repo, adr, tasks } = agedCorpus('quality-harness-long-task-', null)
  const template = readFileSync(join(tasks, 'T1-fixture.md'), 'utf8')
  // `docs/adr/tasks/` is 15 characters and the archive shift 8, so a 118-character
  // name lands at 141 and a 116-character one at 139.
  const named = length => `T2-${'a'.repeat(length - 6)}.md`
  const over = named(118)
  writeFileSync(join(tasks, over), template)
  const advised = run('adr-lint', [adr, tasks], repo)
  // Not `expectExit(…, 0)`: agedCorpus empties Alternatives Considered on purpose, so the run
  // fails for that; the `advice:` prefix is what says this finding blocks nothing.
  assert.match(advised.stdout, new RegExp(`advice: ${over}: its repository path is 141 characters \\(133 now, \\+8`),
    `the archived length, and how it was computed:\n${advised.stdout}`)
  // The controls: one character shorter lands exactly ON the ceiling and the gate
  // says nothing; two shorter likewise.
  rmSync(join(tasks, over))
  for (const under of [117, 116]) {
    writeFileSync(join(tasks, named(under)), template)
    const quiet = run('adr-lint', [adr, tasks], repo)
    assert.doesNotMatch(quiet.stdout, /repository path is \d+ characters/, `a name at or under the ceiling is not advised (${under}):\n${quiet.stdout}`)
    rmSync(join(tasks, named(under)))
  }
  // A record already in an archive gets no +8, and the advice says so by omission.
  const archiveDir = join(repo, 'docs', 'adr-archive')
  cpSync(join(repo, 'docs', 'adr'), archiveDir, { recursive: true })
  // `docs/adr-archive/tasks/` is 23 characters, so a 118-character name is 141 as it stands.
  writeFileSync(join(archiveDir, 'tasks', over), template)
  const frozen = run('adr-lint', [join(archiveDir, 'ADR-001-old.md'), join(archiveDir, 'tasks')], repo)
  assert.match(frozen.stdout, new RegExp(`advice: ${over}: its repository path is 141 characters, past 140`),
    `an archived path is measured as it stands:\n${frozen.stdout}`)
  // And a corpus under a directory that merely STARTS with `archive` is active, so
  // its tasks still move on retirement and the +8 applies (Codex review of 6bc0330).
  const service = join(repo, 'archive-service', 'docs', 'adr')
  cpSync(join(repo, 'docs', 'adr'), service, { recursive: true })
  // `archive-service/docs/adr/tasks/` is 31 characters, so a 102-character name is 133 + 8.
  writeFileSync(join(service, 'tasks', named(102)), template)
  const active = run('adr-lint', [join(service, 'ADR-001-old.md'), join(service, 'tasks')], repo)
  assert.match(active.stdout, new RegExp(`advice: ${named(102)}: its repository path is 141 characters \\(133 now, \\+8`),
    `an archive-prefixed active corpus still gets the retirement allowance:\n${active.stdout}`)
  rmSync(repo, { recursive: true, force: true })
})

// BACKLOG §350 C8: a Status nobody could read is [UNPROVEN], exit 3 — except on a record older than
// strictFrom, which reported it as advice before and must not fail CI over history.
test('a record older than strictFrom with no Status is advised, not UNPROVEN', () => {
  const aged = agedCorpus('qh-strict-status-', '{"strictFrom":"ADR-0012"}\n')
  writeFileSync(aged.adr, readFileSync(aged.adr, 'utf8').replace(/^\*\*Status:\*\*.*\n/m, ''))
  // The fixture's README marks no task done, so nothing rests on the Status nobody could read.
  const old = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  assert.equal(old.status, 0, old.stdout + old.stderr)
  assert.match(old.stdout, /advice: unproven: ADR-001-old\.md: no \*\*Status:\*\* line .*\[advisory: ADR-0001 predates strictFrom ADR-0012/, old.stdout)
  // The control: the same record at the cutoff is UNPROVEN.
  writeFileSync(join(aged.repo, '.quality-harness.json'), '{"strictFrom":"ADR-0001"}\n')
  const current = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  assert.equal(current.status, 1, current.stdout + current.stderr)
  assert.match(current.stdout, /^\s+unproven: ADR-001-old\.md: no \*\*Status:\*\* line/m, current.stdout)
})

// A stand-in review of f8d1eaf: with the Status line deleted, a done task under an old record stood,
// where `**Status:** Proposed` blocks it. The evidence chain is never demoted.
test('a done task under a record whose Status nobody could read is UNPROVEN, even before strictFrom', () => {
  const aged = agedCorpus('qh-strict-done-', '{"strictFrom":"ADR-0012"}\n')
  writeFileSync(aged.adr, readFileSync(aged.adr, 'utf8')
    .replace(/(## Alternatives Considered\n)\n/, '$1\n- Nothing — rejected.\n').replace(/^\*\*Status:\*\*.*\n/m, ''))
  writeFileSync(join(aged.tasks, 'README.md'), readFileSync(join(aged.tasks, 'README.md'), 'utf8').replace('| none | pending |', '| none | done |'))
  const result = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  assert.notEqual(result.status, 0, result.stdout + result.stderr)
  assert.match(result.stdout, /^\s+unproven: ADR-001-old\.md: T1 is marked done, and no Status could be read/m, result.stdout)
})

// A stand-in review of f8d1eaf, a fail-open: a done task saved as UTF-16 under strictFrom PASSed,
// its NUL finding demoted to advice and nothing else reading the task.
test('a done task nobody can read blocks, even before strictFrom', () => {
  const aged = agedCorpus('qh-strict-nul-', '{"strictFrom":"ADR-0012"}\n')
  const task = join(aged.tasks, 'T1-fixture.md')
  writeFileSync(task, Buffer.from(`﻿${readFileSync(task, 'utf8')}`, 'utf16le'))
  const result = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  assert.equal(result.status, 1, result.stdout + result.stderr)
  assert.match(result.stdout, /^\s+T1-fixture\.md: holds NUL bytes/m, result.stdout)
  assert.doesNotMatch(result.stdout, /advice: T1-fixture\.md: holds NUL bytes/, result.stdout)
})
test('strictFrom lets a corpus adopt these gates without failing on its own history', () => {
  // A project that adopts the gates late lights up on every record written
  // before the decision to adopt them, and a gate that fails on day one over
  // history nobody is changing is a gate people turn off. The idea is adr-kit's
  // (rvdbreemen/adr-kit, MIT); the exclusion below is ours.
  const without = agedCorpus('qh-strict-none-', null)
  const before = run('adr-lint', [without.adr, without.tasks], without.repo)
  expectExit(before, 1, 'with no config a content finding still blocks')
  assert.match(before.stdout, /Alternatives Considered has no entries/)
  assert.doesNotMatch(before.stdout, /strictFrom/,
    'a corpus that declares nothing must behave exactly as it did before this existed')

  const aged = agedCorpus('qh-strict-', '{"strictFrom":"ADR-0012"}\n')
  const demoted = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  expectExit(demoted, 0, 'a record below the cutoff reports its content findings as advice')
  assert.match(demoted.stdout, /\[strictFrom\] ADR-0001 predates strictFrom ADR-0012/)
  assert.match(demoted.stdout, /advice: .*Alternatives Considered has no entries \[advisory:/)
  // A demoted PASS and a clean PASS are different things, and the verdict says so.
  assert.match(demoted.stdout, /^\[strictFrom\]/m)

  // At or above the cutoff nothing is demoted.
  writeFileSync(join(aged.repo, '.quality-harness.json'), '{"strictFrom":"ADR-0001"}\n')
  const atCutoff = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  expectExit(atCutoff, 1, 'the cutoff record itself is checked in full')
  assert.doesNotMatch(atCutoff.stdout, /advisory: ADR-0001 predates/)
})

test('strictFrom never reaches the evidence chain', () => {
  // The whole point of this corpus is that `done` means a tool wrote an exit-0
  // entry. Demoting that on an old record would let a pre-cutoff task claim done
  // forever with nothing behind it — which is exactly the proxy SpecBench shows
  // agents learn to satisfy. Content is allowed to be imperfect in history;
  // evidence is not.
  const aged = agedCorpus('qh-strict-evidence-', '{"strictFrom":"ADR-0012"}\n')
  const readme = join(aged.tasks, 'README.md')
  writeFileSync(readme, readFileSync(readme, 'utf8')
    .replace(/\|\s*(pending|ready|todo|blocked)\s*\|/i, '| done |'))
  for (const name of readdirSync(aged.tasks).filter(entry => /^T\d+/.test(entry))) {
    const task = join(aged.tasks, name)
    writeFileSync(task, readFileSync(task, 'utf8')
      .replace(/(## Verification Log\n)[\s\S]*?(?=\n## |$)/, '$1\n'))
  }

  const result = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  expectExit(result, 1, 'an unbacked done claim blocks whatever strictFrom says')
  assert.match(result.stdout, /marked done but its Verification Log has no exit-0 entry/)
  assert.doesNotMatch(result.stdout, /advice: .*marked done but its Verification Log/,
    'the evidence chain must never be demoted to advice')
  // The content finding beside it IS still demoted, which is what proves the
  // exclusion is selective rather than the feature being off.
  assert.match(result.stdout, /advice: .*Alternatives Considered has no entries/)
})

// A Windows chaos round of 916b515 (tender-reef E4): a task file whose own Status says done,
// beside a README saying pending, passed with no evidence. The README was the only claim
// read, though the task files win over it (CLAUDE.md §10).
test("a task file's own done claim needs evidence, whatever the README says", () => {
  const aged = agedCorpus('qh-own-done-', '{"strictFrom":"ADR-0012"}\n')
  const taskFile = join(aged.tasks, readdirSync(aged.tasks).find(name => /^T\d/.test(name)))
  const unlogged = readFileSync(taskFile, 'utf8').replace(/(## Verification Log\n)[\s\S]*?(?=\n## |$)/, '$1\n')
  writeFileSync(taskFile, unlogged)
  expectExit(run('adr-lint', [aged.adr, aged.tasks], aged.repo), 0, 'no claim, nothing to back')
  for (const status of ['**Status:** done', '**Status:**\u{2003}done']) {
    writeFileSync(taskFile, unlogged.replace('**Depends-on:** none', `${status}\n**Depends-on:** none`))
    const claimed = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
    expectExit(claimed, 1, JSON.stringify(status))
    assert.match(claimed.stdout, /T1-fixture\.md: T1 marked done but its Verification Log has no exit-0 entry/)
  }
})

// BACKLOG §381 item 6, at the Status check: a task whose own file says done, under a record still Proposed, was not
// refused, because only the README's done rows were read.
test("a task file's own done claim needs an Accepted record, whatever the README says", () => {
  const aged = agedCorpus('qh-own-done-proposed-', '{"strictFrom":"ADR-0012"}\n')
  const taskFile = join(aged.tasks, 'T1-fixture.md')
  writeFileSync(aged.adr, readFileSync(aged.adr, 'utf8').replace('**Status:** Accepted', '**Status:** Proposed'))
  const said = () => { const r = run('adr-lint', [aged.adr, aged.tasks], aged.repo); return `${r.stdout}${r.stderr}` }
  assert.doesNotMatch(said(), /Status is 'Proposed' but T1 is marked done/, 'no claim, nothing refused')
  writeFileSync(taskFile, readFileSync(taskFile, 'utf8').replace('**Depends-on:** none', '**Status:** done\n**Depends-on:** none'))
  assert.match(said(), /Status is 'Proposed' but T1 is marked done/)
})

// ADR-119 T1 (BACKLOG §381 item 6, at the test checks): `check_tests_exist` and `check_tests_can_fail` told
// `unproven_test` a task was done only from the README, so a task whose own file says done had its UNPROVEN test evidence
// demoted to advice. Both rows below reach the loops through an exit-0 log row, as any evidenced task does.
test('an unproven test of a task done only in its own file is an error at both done loops', () => {
  const corpus = (readmeStatus, ownDone) => {
    const dir = mkdtempSync(join(os.tmpdir(), 'qh-own-done-unproven-'))
    agedRepos.push(dir)
    const tasks = join(dir, 'docs', 'adr', 'ADR-001-probe', 'tasks')
    mkdirSync(tasks, { recursive: true })
    mkdirSync(join(dir, 'tests'))
    // Not UTF-8 (a lone 0xff), so check_tests_exist cannot read it at all.
    writeFileSync(join(dir, 'tests', 'bytes.test.mjs'), Buffer.from([0x74, 0x65, 0x73, 0x74, 0xff, 0x0a]))
    // A spaced title found on its call alone, whose expression body the lexer cannot bound: check_tests_can_fail's case.
    writeFileSync(join(dir, 'tests', 'arrow.test.mjs'), "import test from 'node:test'\ntest('probe unbounded arrow', () => /assert/)\n")
    writeFileSync(join(dir, 'docs', 'adr', 'ADR-001-probe.md'), ['# ADR-001: Probe', '', '**Status:** Accepted',
      '**Spec:** None — no spec stage', '**Served-path change:** None — this decision changes no served path.', '',
      '## Existing Primitives Audit', '', 'None.', '', '## Decision', '', 'Probe.', '', '## Alternatives Considered', '',
      '- Nothing — rejected.', '', '## Consequences', '', 'None.', '', '## Wiring & Contract Changes', '', 'None.', '',
      '## Out of Scope', '', '- Other (deferred: ADR-002)', ''].join('\n'))
    writeFileSync(join(tasks, 'README.md'), '# Tasks\n\n| ID | Goal | Status | Depends-on | Notes |\n|----|------|--------|------------|-------|\n'
      + `| T1 | probe | ${readmeStatus} | | |\n`)
    writeFileSync(join(tasks, 'T1-probe.md'), `# Task ADR-001-T1: probe\n\n${ownDone ? '**Status:** done\n\n' : ''}## Tests\n\n`
      + '| Test name | File | Verifies | Covers |\n|-----------|------|----------|--------|\n'
      + '| `probe undecodable title` | `tests/bytes.test.mjs` | probe | — |\n'
      + '| `probe unbounded arrow` | `tests/arrow.test.mjs` | probe | — |\n'
      + '\n## Verification Log\n\n- 2026-10-01 · 0000000 · exit 0 · `true`\n')
    spawnSync('git', ['init', '-q', dir], { encoding: 'utf8', timeout: 60_000 })
    spawnSync('git', ['add', '-A'], { cwd: dir, encoding: 'utf8', timeout: 60_000 })
    const r = run('adr-lint', [join(dir, 'docs', 'adr', 'ADR-001-probe.md')], dir)
    return `${r.stdout}\n${r.stderr}`.split('\n')
  }
  const about = (lines, needle) => lines.filter(line => line.includes(needle) && /UNPROVEN/.test(line))
  const advised = line => /^\s*advice:/.test(line)
  const sites = [['check_tests_exist', 'probe undecodable title'], ['check_tests_can_fail', 'probe unbounded arrow']]
  // DIRTY: the task file says done and the README says pending; each site's line is an error on its own.
  const own = corpus('pending', true)
  for (const [site, name] of sites) {
    const lines = about(own, name)
    assert.ok(lines.length && lines.every(line => !advised(line)), `${site}: done in its own file is refused:\n${own.join('\n')}`)
  }
  // CLEAN twin: a blocked task with exit-0 evidence and no done claim anywhere is still told as advice.
  const blocked = corpus('blocked', false)
  for (const [site, name] of sites) {
    const lines = about(blocked, name)
    assert.ok(lines.length && lines.every(advised), `${site}: a task not done is advised:\n${blocked.join('\n')}`)
  }
})

// BACKLOG §381 item 10: two task files with one id, and adr-lint kept only the second, so the first was judged by
// nothing and nothing named it. adr-next stops on the same corpus; adr-lint says it in adr-next's words.
test('two task files declaring one id are named, and neither silently replaces the other', () => {
  const aged = agedCorpus('qh-dup-task-', '{"strictFrom":"ADR-0012"}\n')
  const one = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  assert.doesNotMatch(`${one.stdout}${one.stderr}`, /both declare it/, 'one file, one id: nothing to say')
  cpSync(join(aged.tasks, 'T1-fixture.md'), join(aged.tasks, 'T1-copy.md'))
  const two = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  expectExit(two, 1, 'a duplicate id is not demoted by strictFrom')
  assert.match(`${two.stdout}${two.stderr}`, /could not tell which file is T1: T1-copy\.md and T1-fixture\.md both declare it; give one of them its own id/)
})

// A Windows chaos round of 916b515 (scalable-badger C-5): a task file another record
// owns, locked, made adr-lint crash with a traceback while linting a record that never
// named it, and the probe read the exit as a verdict with no reason. A directory named
// like a task is unreadable on every platform, so it stands in for the lock here.
// A directory named like another record's task was refused by `refuse_irregular` and made THIS
// record's lint could-not-run — §350 C3's sibling, found when that class's catalogue mutant went
// GREEN. It is the cycle check's gap now, as an unreadable file is.
test('a task-named directory under another record is advice on the cycle check, never could-not-run', () => {
  const aged = agedCorpus('qh-unreadable-task-', '{"strictFrom":"ADR-0012"}\n')
  const adrDir = join(aged.repo, 'docs', 'adr')
  cpSync(join(fixture, 'ADR-001-selftest.md'), join(adrDir, 'ADR-002-other.md'))
  mkdirSync(join(adrDir, 'ADR-002-other', 'tasks', 'T1-dir.md'), { recursive: true })
  const result = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  const said = `${result.stdout}${result.stderr}`
  expectExit(result, 0, 'a file the linted record does not own does not stop its lint')
  assert.doesNotMatch(said, /Traceback|could not run/, said)
  assert.match(said, /`docs\/adr\/ADR-002-other\/tasks\/T1-dir\.md`: not a regular file\): a cycle through them is UNPROVEN/, said)
})

// The handler that turns any other OSError into could-not-run, reached by a task file the linted
// record itself owns: its own tasks are read in full, so one it cannot read stops it, named relative.
test('a task file this record owns and cannot read is could-not-run, never a traceback', t => {
  if (process.platform === 'win32' || process.getuid?.() === 0) { t.skip('a mode of 000 does not refuse a read here'); return }
  const aged = agedCorpus('qh-unreadable-own-', '{"strictFrom":"ADR-0012"}\n')
  const task = join(aged.tasks, 'T1-fixture.md')
  chmodSync(task, 0o000)
  try {
    const result = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
    const said = `${result.stdout}${result.stderr}`
    expectExit(result, 2, 'a file that could not be read is could-not-run')
    assert.doesNotMatch(said, /Traceback/, said)
    assert.match(said, /could not run: docs\/adr\/tasks\/T1-fixture\.md — Permission denied/, said)
  } finally { chmodSync(task, 0o644) }
})

// The directory case above is now answered by `refuse_irregular` before anything is read, so
// it no longer reaches the handler that turns every other OSError into could-not-run: a
// catalogue mutant of that handler stayed GREEN (CI run 36486684619). A regular file the
// process may not read still does.
// BACKLOG §350 C3: one task file another record owns, held unreadable, made every record's lint
// could-not-run (57-76 of 64-83 records on Windows). It is the cycle check's gap now, said as advice.
test('a permission-denied task file another record owns is advice on the cycle check, never could-not-run or a traceback', t => {
  if (process.platform === 'win32' || process.getuid?.() === 0) { t.skip('a mode of 000 does not refuse a read here'); return }
  const aged = agedCorpus('qh-unreadable-mode-', '{"strictFrom":"ADR-0012"}\n')
  const adrDir = join(aged.repo, 'docs', 'adr')
  cpSync(join(fixture, 'ADR-001-selftest.md'), join(adrDir, 'ADR-002-other.md'))
  const task = join(adrDir, 'ADR-002-other', 'tasks', 'T1-locked.md')
  mkdirSync(dirname(task), { recursive: true })
  writeFileSync(task, '# Task ADR-002-T1: locked\n')
  chmodSync(task, 0o000)
  try {
    // Through a link to the checkout, so the listed spelling and the resolved root differ on every
    // platform, not only where `/var` is `/private/var` (the GREEN catalogue mutant on Linux CI).
    const via = `${aged.repo}-via`
    symlinkSync(aged.repo, via, 'dir')
    agedRepos.push(via)
    const result = run('adr-lint', [join(via, 'docs', 'adr', 'ADR-001-old.md'), join(via, 'docs', 'adr', 'tasks')], via)
    const said = `${result.stdout}${result.stderr}`
    expectExit(result, 0, 'a file the linted record does not own does not stop its lint')
    assert.doesNotMatch(said, /Traceback|could not run/, said)
    assert.match(said, /cycles were checked without 1 task file\(s\) that could not be read \(`docs\/adr\/ADR-002-other\/tasks\/T1-locked\.md`: Permission denied\): a cycle through them is UNPROVEN, not absent/, said)
  } finally { chmodSync(task, 0o644) }
})

test('an unreadable or unusable strictFrom changes nothing, and says so', () => {
  const aged = agedCorpus('qh-strict-broken-', '{ this is not json\n')
  const broken = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  expectExit(broken, 1, 'a config this tool cannot read must not loosen anything')
  assert.match(broken.stdout, /could not be read/)
  assert.match(broken.stdout, /every record is checked in full/)

  writeFileSync(join(aged.repo, '.quality-harness.json'), '{"strictFrom":"soon"}\n')
  const nonsense = run('adr-lint', [aged.adr, aged.tasks], aged.repo)
  expectExit(nonsense, 1, 'a cutoff naming no ADR number is not a cutoff')
  assert.match(nonsense.stdout, /names no ADR number/)
})

test('adr-lint cross-checks every ordered step against an explicit proof', (t) => {
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-proof-map-'))
  t.after(() => rmSync(temp, { recursive: true, force: true }))
  const copy = join(temp, 'ok')
  cpSync(fixture, copy, { recursive: true })

  const adr = join(copy, 'ADR-001-selftest.md')
  const tasks = join(copy, 'tasks')
  const task = join(tasks, 'T1-fixture.md')
  const legacyTask = readFileSync(task, 'utf8')
  const validTask = legacyTask
    .replace('**Consumes:** none\n', '**Consumes:** none\n**Proof map:** v1\n')
    .replace(
      /## Ordered Steps\n[\s\S]*?\n## Acceptance/,
      [
        '## Ordered Steps', '',
        '1. [S4] Write the failing test before changing the gate.',
        '2. [S2] Wire the strict validator through the CLI. [proof: acceptance]',
        '3. [S9] Keep the validator falsifiable. [proof: mutation]',
        '4. [S7] Inspect the final authoring guidance.',
        '   [proof: human: compare both shipped sources]',
        '', '## Acceptance',
      ].join('\n'),
    )
    .replace(
      /## Tests\n[\s\S]*?\n## Invariants/,
      [
        '## Tests', '',
        '| Test name | File | Verifies | Covers | Steps |',
        '|-----------|------|----------|--------|-------|',
        '| `adr-lint-positive` | `selftest.sh` | maps the failing test | — | S4 |',
        '| supplementary | notes | preserves an escaped \\| pipe | — | — |',
        '', '## Invariants',
      ].join('\n'),
    )

  const lint = (source, label) => {
    writeFileSync(task, source)
    const result = run('adr-lint', [adr, tasks], copy)
    assert.equal(result.signal, null, `${label}: gate was terminated\n${result.stderr}`)
    return result
  }
  const expectRejected = (source, pattern, label) => {
    const result = lint(source, label)
    expectExit(result, 1, label)
    assert.match(result.stdout, pattern, `${label}:\n${result.stdout}`)
  }

  const clean = lint(validTask, 'valid v1 proof map')
  expectExit(clean, 0, 'valid v1 proof map')
  assert.doesNotMatch(clean.stdout, /proof-map cross-check did not run/i, clean.stdout)

  // Identity is stable when order changes: moving a step must not retarget the
  // Tests row, so the IDs deliberately do not match their list ordinals.
  const moved = validTask.replace(
    '1. [S4] Write the failing test before changing the gate.\n' +
      '2. [S2] Wire the strict validator through the CLI. [proof: acceptance]',
    '1. [S2] Wire the failing test through the CLI. [proof: acceptance]\n' +
      '2. [S4] Write the gate regression before changing the gate.',
  )
  expectExit(lint(moved, 'stable IDs survive reordered steps'), 0,
    'stable IDs survive reordered steps')

  const indented = validTask.replace(/^([1-4]\. \[S)/gm, ' $1')
  expectExit(lint(indented, 'CommonMark-indented top-level steps'), 0,
    'CommonMark-indented top-level steps')

  const evenBackslashes = validTask.replace(
    'maps the failing test | — | S4 |', 'ends in \\\\| — | S4 |')
  expectExit(lint(evenBackslashes, 'even backslashes leave the pipe structural'), 0,
    'even backslashes leave the pipe structural')

  expectRejected(validTask.replace('[S2]', 'without-an-id'),
    /step 2.*\[S<n>\]/i, 'missing step identity')
  expectRejected(validTask.replace('[S2]', '[S4]'),
    /duplicate.*S4/i, 'duplicate step identity')
  expectRejected(validTask.replace('| Covers | Steps |', '| Covers |'),
    /Tests table.*Steps.*fifth/i, 'missing Steps column')
  expectRejected(validTask.replace('| Covers | Steps |', '| Steps | Covers |'),
    /Tests table.*Steps.*fifth/i, 'misplaced Steps column')
  expectRejected(validTask.replace('| Covers | Steps |', '| Covers | Steps | Extra |'),
    /Tests table.*exactly five.*Steps fifth/i, 'extra Tests column')
  expectRejected(validTask.replace(
    '|-----------|------|----------|--------|-------|',
    '|-----------|------|----------|--------|'),
  /Tests.*separator.*five/i, 'short Tests separator')
  expectRejected(validTask.replace(
    '|-----------|------|----------|--------|-------|\n', ''),
  /Tests.*separator/i, 'missing Tests separator')

  const fencedTable = validTask
    .replace('## Tests\n\n| Test name', '## Tests\n\n```markdown\n| Test name')
    .replace('| supplementary | notes | preserves an escaped \\| pipe | — | — |',
      '| supplementary | notes | preserves an escaped \\| pipe | — | — |\n```')
  expectRejected(fencedTable, /Tests table.*Steps.*fifth/i,
    'a table shown inside a fence is not the Tests table')
  expectRejected(fencedTable.replaceAll('```', '~~~'),
    /Tests table.*Steps.*fifth/i,
    'a table shown inside a tilde fence is not the Tests table')

  const indentedCodeTable = validTask
    .replace('| Test name | File | Verifies | Covers | Steps |',
      '    | Test name | File | Verifies | Covers | Steps |')
    .replace('|-----------|------|----------|--------|-------|',
      '    |-----------|------|----------|--------|-------|')
    .replace('| `adr-lint-positive` | `selftest.sh` | maps the failing test | — | S4 |',
      '    | `adr-lint-positive` | `selftest.sh` | maps the failing test | — | S4 |')
    .replace('| supplementary | notes | preserves an escaped \\| pipe | — | — |',
      '    | supplementary | notes | preserves an escaped \\| pipe | — | — |')
  expectRejected(indentedCodeTable, /Tests table.*Steps.*fifth/i,
    'a four-space indented code block is not the Tests table')

  const commentedTable = validTask
    .replace('## Tests\n\n', '## Tests\n\n<!--\n')
    .replace('| supplementary | notes | preserves an escaped \\| pipe | — | — |',
      '| supplementary | notes | preserves an escaped \\| pipe | — | — |\n-->')
  expectRejected(commentedTable, /Tests table.*Steps.*fifth/i,
    'a table inside an HTML comment is not the Tests table')

  for (const cell of ['S4-S9', 'all', 'S4, S4', 'S04']) {
    expectRejected(validTask.replace('| — | S4 |', `| — | ${cell} |`),
      /invalid Steps cell/i, `invalid Steps cell ${cell}`)
  }
  expectRejected(validTask.replace('| — | S4 |', '| — | S99 |'),
    /S99.*no Ordered Step/i, 'dangling step reference')
  expectRejected(validTask.replace('| — | S4 |', '| — | — |'),
    /S4.*not referenced/i, 'uncovered ordered step')
  expectRejected(validTask.replace(
    '[proof: human: compare both shipped sources]', '[proof: human: ]'),
  /S7.*no valid proof marker/i, 'empty human reason')
  expectRejected(validTask.replace(
    '[proof: human: compare both shipped sources]', '[proof: human:reason]'),
  /S7.*no valid proof marker/i, 'human marker without the exact space')

  expectRejected(validTask.replace('`adr-lint-positive` | `selftest.sh`',
    'adr-lint-positive | selftest.sh'),
  /Tests row .*does not retain it|S4.*not referenced/i,
  'a row ignored by the Tests reader cannot cover a step')

  const laterTable = validTask
    .replace('| — | S4 |', '| — | — |')
    .replace('\n\n## Invariants', [
      '', 'A later explanatory table is not the Tests table.', '',
      '| Test name | File | Verifies | Covers | Steps |',
      '|-----------|------|----------|--------|-------|',
      '| `late` | `late.py` | too late | — | S4 |',
      '', '## Invariants',
    ].join('\n'))
  expectRejected(laterTable, /S4.*not referenced/i,
    'a later explanatory table cannot cover a step')

  const fencedOnly = validTask
    .replace('| — | S4 |', '| — | — |')
    .replace(
      '1. [S4] Write the failing test before changing the gate.',
      '1. [S4] Write the failing test before changing the gate.\n' +
        '   ```text\n   [proof: acceptance]\n   ```',
    )
  expectRejected(fencedOnly, /S4.*no valid proof marker/i,
    'a proof-marker example inside a fence is not evidence')
  expectRejected(fencedOnly.replaceAll('```', '~~~'),
    /S4.*no valid proof marker/i,
    'a proof-marker example inside a tilde fence is not evidence')

  const indentedFenced = validTask
    .replace('| — | S4 |', '| — | — |')
    .replace(
      '1. [S4] Write the failing test before changing the gate.',
      ' 1. [S4] Write the failing test before changing the gate.\n' +
        '    ```text\n    [proof: acceptance]\n    ```',
    )
  expectRejected(indentedFenced, /S4.*no valid proof marker/i,
    'a fence is indented relative to its CommonMark list item')

  const misleadingClose = validTask
    .replace('| — | S4 |', '| — | — |')
    .replace(
      '1. [S4] Write the failing test before changing the gate.',
      '1. [S4] Write the failing test before changing the gate.\n' +
        '   ````text\n   ````still code\n   [proof: acceptance]\n' +
        '   ````also code\n   ````',
    )
  expectRejected(misleadingClose, /S4.*no valid proof marker/i,
    'a fence marker with trailing text does not close an active fence')

  const indentedCodeMarker = validTask
    .replace('| — | S4 |', '| — | — |')
    .replace(
      '1. [S4] Write the failing test before changing the gate.',
      '1. [S4] Write the failing test before changing the gate.\n' +
        '       [proof: acceptance]',
    )
  expectRejected(indentedCodeMarker, /S4.*no valid proof marker/i,
    'a marker inside an indented code block is not proof')

  const commentedMarker = validTask
    .replace('| — | S4 |', '| — | — |')
    .replace(
      '1. [S4] Write the failing test before changing the gate.',
      '1. [S4] Write the failing test before changing the gate.\n' +
        '   <!-- [proof: acceptance] -->',
    )
  expectRejected(commentedMarker, /S4.*no valid proof marker/i,
    'a marker inside an HTML comment is not proof')

  expectRejected(validTask.replace('**Proof map:** v1', '**Proof map:**'),
    /Proof map.*empty.*v1/i, 'empty proof-map version')
  expectRejected(validTask.replace('**Proof map:** v1', '**Proof map:** v2'),
    /Proof map.*v2.*v1/i, 'unknown proof-map version')

  const commentedHeader = validTask.replace(
    '**Proof map:** v1', '<!--\n**Proof map:** v1\n-->',
  )
  const commentedLegacy = lint(commentedHeader, 'a commented header is absent')
  expectExit(commentedLegacy, 0, 'a commented header is absent')
  assert.equal(
    commentedLegacy.stdout.match(/advice: .*proof-map cross-check did not run/gi)?.length ?? 0,
    1,
    commentedLegacy.stdout,
  )

  const legacy = lint(legacyTask, 'legacy task remains non-blocking')
  expectExit(legacy, 0, 'legacy task remains non-blocking')
  const legacyAdvice = legacy.stdout.match(/advice: .*proof-map cross-check did not run/gi) ?? []
  assert.equal(legacyAdvice.length, 1, legacy.stdout)

  const legacyExample = legacyTask.replace(
    '## Stop Condition\n\n',
    '## Stop Condition\n\n```text\n**Proof map:** v1\n```\n\n',
  )
  const shown = lint(legacyExample, 'a later proof-map example is still legacy')
  expectExit(shown, 0, 'a later proof-map example is still legacy')
  assert.equal(
    shown.stdout.match(/advice: .*proof-map cross-check did not run/gi)?.length ?? 0,
    1,
    shown.stdout,
  )

  // ADR-018 versions only its own proof-map parser and decided nothing about the
  // section reader. Until ADR-045 T8 that reader knew only the backtick fence, so
  // a `## Acceptance` shown inside a ~~~ example was a second heading — this
  // assertion froze that as "parity" with an observed behaviour, not a decision
  // (ADR-018 says nothing about tildes). The grammar now has CommonMark's two
  // markers, and the shown heading is text: one Acceptance, its fence runnable.
  const legacyTildeHeading = legacyTask.replace(
    '\n## Tests',
    '\n~~~markdown\n## Acceptance\nshown example only\n~~~\n\n## Tests',
  )
  const legacyParity = lint(legacyTildeHeading, 'legacy tilde-fenced heading is text')
  expectExit(legacyParity, 0, 'a tilde-fenced ## Acceptance is an example, not a second section')
  assert.doesNotMatch(legacyParity.stdout, /Acceptance has no runnable fence/, legacyParity.stdout)
  assert.doesNotMatch(legacyParity.stdout, /## Acceptance appears more than once/, legacyParity.stdout)
})

// A parallelised Acceptance fence that collects its children with a bare `wait`
// cannot fail: bash returns 0 from an argument-less `wait` whatever the children
// exited with, and neither `set -e` nor `set -o pipefail` changes that.
// Reported 2026-09-02 from an adopting corpus that had just cut a 45s suite to
// 4.5s by parallelising — the right optimisation, one `wait` from a dead gate.
// Driven through `adr-lint` on a real task file rather than against the helper,
// because the report arrived as a fence in a task and that is the boundary it
// has to be caught at (CLAUDE.md §4).
test('a parallelised acceptance fence that never collects its children is reported', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-parallel-'))
  cpSync(fixture, temp, { recursive: true })
  const task = join(temp, 'tasks', 'T1-fixture.md')
  const original = readFileSync(task, 'utf8')
  const setFence = body => writeFileSync(task, original.replace(
    /```bash\n[\s\S]*?\n```/,
    `\`\`\`bash\n${body}\n\`\`\``,
  ))
  const lintCorpus = () => run('adr-lint', ['ADR-001-selftest.md', 'tasks'], temp)
  const NOTICE = /backgrounds work with `&`.*cannot fail/is

  // The trap, in the shape an author reaches for first.
  setFence('set -eo pipefail\nadr-lint ADR-001-selftest.md tasks & python3 -c "pass" & wait')
  const trapped = lintCorpus()
  assert.match(trapped.stdout, NOTICE, trapped.stdout)
  // Advisory, never blocking — CLAUDE.md §3. A gate that refuses the commit here
  // would stop the person doing the correct optimisation.
  expectExit(trapped, 0, 'the finding advises and does not block')

  // The same parallelism, collected per pid. It must go quiet, or the check is
  // one that matches every parallel fence and teaches people to ignore it.
  setFence([
    'set -o pipefail',
    'adr-lint ADR-001-selftest.md tasks & p1=$!',
    'python3 -c "pass" & p2=$!',
    'rc=0; for p in $p1 $p2; do wait $p || rc=1; done',
    'exit $rc',
  ].join('\n'))
  assert.doesNotMatch(lintCorpus().stdout, NOTICE, 'a collected fence must not be reported')

  // And the serial fence the rest of this corpus uses stays silent too.
  setFence(original.match(/```bash\n([\s\S]*?)\n```/)[1])
  assert.doesNotMatch(lintCorpus().stdout, NOTICE, 'a serial fence must not be reported')
  rmSync(temp, { recursive: true, force: true })
})

// ADR-028 T2. A step whose declared proof is a NAMED TEST, and which no exit-0 run
// names, is reported. The whole value is that a skipped step stops being invisible;
// the whole risk is that absence gets read as a finding, so both are asserted.
function stepCoverageCorpus(entrySteps) {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-step-cov-'))
  const copy = join(temp, 'ok')
  cpSync(fixture, copy, { recursive: true })
  const taskPath = join(copy, 'tasks', 'T1-fixture.md')
  let task = readFileSync(taskPath, 'utf8')
  // The shipped fixture is deliberately LEGACY — no `**Proof map:**` header, a
  // four-column Tests table — because other tests exercise that allowance through
  // it. `check_step_proof_map` skips a legacy task entirely, so a step-coverage
  // fixture has to opt in to the modern shape or the check under test never runs.
  task = task.replace('**Consumes:** none', '**Consumes:** none\n**Proof map:** v1')
  task = task.replace('1. Write the failing test', '1. [S1] Write the failing test')
  // S2 gets an INLINE proof marker rather than a Tests row: this record's check
  // only considers steps whose declared proof is a NAMED TEST, so S2 must be
  // proved some other way or it would be a second finding drowning the first.
  task = task.replace('2. Fill every required section',
    '2. [S2] Fill every required section [proof: acceptance]')
  task = task.replace(
    '| Test name | File | Verifies | Covers |\n|-----------|------|----------|--------|\n'
    + '| adr-lint-positive | selftest.sh | conforming ADR + task pass the gate | — |',
    '| Test name | File | Verifies | Covers | Steps |\n'
    + '|-----------|------|----------|--------|-------|\n'
    + '| `adr-lint-positive` | `selftest.sh` | conforming ADR + task pass the gate | — | S1 |')
  task = task.replace('## Verification Log', '## Mutation Log\n\n## Verification Log')
  writeFileSync(taskPath, task)

  // REAL runs, not hand-written rows. The gate requires a killed mutant bound to
  // the CURRENT acceptance digest, and a fabricated digest cannot satisfy that —
  // which is the anti-fabrication rule working exactly as intended, on a test
  // trying to fabricate. adr-verify computes both.
  const verifyArgs = ['tasks/T1-fixture.md', '--cwd', '.']
  run('adr-verify', [...verifyArgs, '--mutant', 'ADR-001-selftest.md',
    '--from', '## Alternatives Considered', '--to', '## Alternatives Considred',
    '--why', 'adr-lint must notice its required alternatives section going missing'], copy)
  run('adr-verify', entrySteps === null ? verifyArgs
    : [...verifyArgs, '--steps', entrySteps], copy)
  return { temp, copy }
}

test('a step whose proof is a named test has a run that names it', () => {
  // S1 is proved by a Tests row, and the only run names S2. Nothing has shown S1
  // happened, which is precisely the gap a delegated executor falls through.
  const { temp, copy } = stepCoverageCorpus('S2')
  try {
    const out = run('adr-lint', ['ADR-001-selftest.md', 'tasks'], copy)
    assert.match(`${out.stdout}${out.stderr}`, /S1[\s\S]*no run names it|no run names[\s\S]*S1/,
      'the unnamed step must be reported')
    // ADVISORY. Making this blocking would select for declaring fewer steps, and
    // the gate would then report the resulting silence as coverage (ADR-005).
    assert.equal(out.status, 0,
      `the advisory must not change the lint verdict\n${out.stdout}${out.stderr}`)
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

test('a task with no steps field anywhere is silent, not uncovered', () => {
  // Every task written before ADR-028 is this case. If absence read as a finding,
  // the gate would light up the whole corpus on the day it shipped — and a check
  // everyone learns to skim is worth the same as no check.
  const { temp, copy } = stepCoverageCorpus(null)
  try {
    const out = run('adr-lint', ['ADR-001-selftest.md', 'tasks'], copy)
    assert.doesNotMatch(`${out.stdout}${out.stderr}`, /no run names it/,
      'absence of the field is "could not look", never "not covered"')
    assert.equal(out.status, 0, `${out.stdout}${out.stderr}`)
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

test('a step the run does name is not reported', () => {
  // The other direction, or the check would pass by reporting everything.
  const { temp, copy } = stepCoverageCorpus('S1')
  try {
    const out = run('adr-lint', ['ADR-001-selftest.md', 'tasks'], copy)
    assert.doesNotMatch(`${out.stdout}${out.stderr}`, /no run names it/,
      'a step a run named must not be reported')
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

// ADR-031. Every gate answers `--version`, and the answer is the version of the
// TREE THAT GATE WAS LOADED FROM. That last part is the decision, not a detail:
// a central answer (`qh-root`, `qh-doctor`, a `qh-version` gate) reports whichever
// copy of itself resolved, and on a machine carrying both PATH mechanisms that is
// a different install from the gate whose output is being questioned.
//
// So the assertion cannot be "it printed 2.60.0" — that passes for a gate reading
// the repository it happens to sit in, a baked constant, or a resolver call. Each
// gate is copied into a throwaway tree whose manifest says something no other tree
// on this machine says, and must report THAT.
test('every shipped gate answers --version with the version of the tree it was run from', () => {
  const gates = [...GATE_NAMES].sort()
  // Enumerated, never listed: a twelfth gate added later fails here until it
  // answers too, which a hand-kept list would not do.
  assert.ok(gates.length >= 11, `expected the shipped gates, saw ${gates.length}`)

  const temp = mkdtempSync(join(os.tmpdir(), 'qh-version-'))
  try {
    mkdirSync(join(temp, 'bin'), { recursive: true })
    // An installed tree carries lib/ beside bin/ — the plugin ships as a directory
    // and the forwarders exec $root/bin/<gate>. A fixture without it models a gate
    // copied on its own, which is the next test's subject, not this one's.
    cpSync(join(root, 'lib'), join(temp, 'lib'), { recursive: true })
    mkdirSync(join(temp, '.claude-plugin'), { recursive: true })
    writeFileSync(join(temp, '.claude-plugin', 'plugin.json'),
      JSON.stringify({ name: 'quality-harness', version: '0.0.0-fixture' }))

    for (const gate of gates) {
      cpSync(join(bin, gate), join(temp, 'bin', gate))
      // cwd is the REPOSITORY, deliberately, and the gate lives in `temp/bin`.
      // Running from `temp` made "the manifest beside the gate" and "the manifest
      // under the caller's directory" the SAME path, so a mutant resolving from
      // cwd SURVIVED — measured 2026-09-04, and the survivor was a finding about
      // this test rather than about the gate. From here the two answers differ:
      // cwd resolution finds the repository's own manifest, which the assertion
      // below refuses to see.
      const out = spawnSync('python3', [join(temp, 'bin', gate), '--version'],
        { cwd: repoRoot, env, encoding: 'utf8', timeout: 60_000 })
      assert.equal(out.status, 0, `${gate} --version must exit 0: ${out.stdout}${out.stderr}`)
      assert.match(out.stdout, /^0\.0\.0-fixture$|0\.0\.0-fixture/,
        `${gate} must report the manifest beside IT, not the repository it came from ` +
        `or a resolver's answer: ${out.stdout}${out.stderr}`)
      assert.match(out.stdout, new RegExp(`^${gate} `),
        `${gate} must name itself, so two disagreeing installs are told apart: ${out.stdout}`)
      // The repository's own version must NOT appear. Without this the test would
      // pass for a gate that printed both, or that fell back to the real tree.
      const real = JSON.parse(readFileSync(join(root, '.claude-plugin', 'plugin.json'), 'utf8')).version
      assert.doesNotMatch(out.stdout, new RegExp(real.replace(/\./g, '\\.')),
        `${gate} leaked the repository's version ${real} into a run from another tree: ${out.stdout}`)
    }
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

// A gate copied somewhere without plugin/lib beside its bin/ is the stale-copy
// shape the forwarders exist to replace. It must say so in one sentence and exit
// with ITS OWN could-not-run code — could not run, ADR-005 — never die in a
// traceback, and never wear the code of a finding. And the same gate WITH lib/
// beside it must run, or this would pass for a gate that always refused.
//
// ADR-045 T4. The code is per gate, because each gate's Exit block is the
// authority for that gate: adr-verify and spec-verify exit 4, the could-not-look
// code they already had (2 there is "no Acceptance section" / "bound test
// missing" — findings about the record, and a caller reading 2 would go and edit
// a file the gate never opened); qh-mcp exits 4 (2 is usage); adr-lint and the
// record-only gates exit 2, which their Exit blocks reserve for "nothing was
// checked". Until T4 every gate exited 2 and three of the eight headers called
// that something else.
//
// Every lib each gate loads is exercised, one absence at a time: a gate that loads
// fence.py AND record.py is run with neither (fence.py named — it is checked
// first) and then with fence.py alone (record.py named). Until T4 the second arm
// did not exist, so the record branch of adr-verify and spec-verify was reachable
// by no test, and `mutations.json` could guard only adr-next's and adr-lint's.
const LIB_ABSENT = {
  'adr-verify': { libs: ['fence', 'record'], code: 4 },
  'spec-verify': { libs: ['fence', 'record'], code: 4 },
  'qh-mcp': { libs: ['fence'], code: 4 },
  'adr-lint': { libs: ['record'], code: 2 },
  'adr-next': { libs: ['record'], code: 2 },
  'arch-lint': { libs: ['record'], code: 2 },
  'adr-debt': { libs: ['record'], code: 2 },
  'adr-retire-check': { libs: ['record'], code: 2 },
}

/** The `Exit:` block of a gate's module docstring — the contract a caller reads. */
function exitBlock(gate) {
  const doc = readFileSync(join(bin, gate), 'utf8').split('"""')[1] ?? ''
  const at = doc.search(/^\s*Exit( codes)?:/m)
  assert.notEqual(at, -1, `${gate} declares its exit codes in its docstring`)
  return doc.slice(at).split(/\n\s*\n/)[0]
}

/**
 * The clauses of an Exit block that DEFINE `code`: each runs from a numeral that
 * opens a clause (at the start, after `·`, after a line break, or after a full
 * stop) to the next such numeral. A code's meaning has to be read from its own
 * clause — a regex from "the numeral" to "could not run" anywhere later crossed
 * clauses and lines, so a header saying `2 bound test missing · 4 could not run`
 * satisfied it for 2 (ADR-045 T7 review, L1).
 */
function exitClauses(block, code) {
  const opens = [...block.matchAll(/(?:^|·|\n|\. )\s*(\d+)(?![\w-])/g)]
  return opens.flatMap((open, i) => open[1] === String(code)
    ? [block.slice(open.index, opens[i + 1]?.index ?? block.length)] : [])
}

test('a gate copied without plugin/lib says so and exits with its could-not-run code; with lib/ beside it, it runs', () => {
  // DIRTY for the clause reader: the header that fooled the old regex does not
  // pass, and the same header read for 4 does.
  const fooled = 'Exit codes: 0 pass · 2 bound test missing · 4 could not run: plugin/lib/fence.py'
  assert.ok(!exitClauses(fooled, 2).some(c => /could not run/.test(c)), 'a 2 whose own clause is a finding is not could-not-run')
  assert.ok(exitClauses(fooled, 4).some(c => /could not run/.test(c)), 'the 4 clause is')
  for (const [gate, { libs, code }] of Object.entries(LIB_ABSENT)) {
    // The contract names the code AND the meaning IN ONE CLAUSE: a numeral alone
    // is what let three headers call this "usage" or "bound test missing" for a day.
    const contract = exitBlock(gate)
    const clauses = exitClauses(contract, code)
    assert.ok(clauses.length, `${gate}'s Exit block has a clause for ${code}:\n${contract}`)
    assert.ok(clauses.some(clause => /could not run/.test(clause) && /plugin\/lib\/(?:fence|record)\.py/.test(clause)),
      `${gate}'s Exit block must say, in the clause for ${code} itself, that it is could-not-run and name the lib:\n${clauses.join('\n---\n')}`)

    const temp = mkdtempSync(join(os.tmpdir(), 'qh-nolib-'))
    try {
      mkdirSync(join(temp, 'bin'), { recursive: true })
      mkdirSync(join(temp, 'lib'), { recursive: true })
      mkdirSync(join(temp, '.claude-plugin'), { recursive: true })
      writeFileSync(join(temp, '.claude-plugin', 'plugin.json'), JSON.stringify({ name: 'quality-harness', version: '0.0.0-fixture' }))
      cpSync(join(bin, gate), join(temp, 'bin', gate))
      // One lib absent at a time, in load order: the first run has none of them,
      // each later run has every lib before the one under test.
      for (const [i, lib] of libs.entries()) {
        for (const earlier of libs.slice(0, i)) cpSync(join(root, 'lib', `${earlier}.py`), join(temp, 'lib', `${earlier}.py`))
        const without = spawnSync('python3', [join(temp, 'bin', gate), '--version'], { cwd: repoRoot, env, encoding: 'utf8', timeout: 60_000 })
        assert.equal(without.status, code,
          `${gate} without lib/${lib}.py: could-not-run is exit ${code}, got ${without.status}\n${without.stdout}${without.stderr}`)
        assert.match(without.stderr, new RegExp(`^\\[${gate}\\] could not run: plugin/lib/${lib}\\.py is not beside this gate's bin/ \\(looked in `),
          `${gate}: the reason is a sentence naming ${lib}.py, not a traceback — ${without.stderr}`)
        assert.equal(without.stderr.trim().split('\n').length, 1,
          `${gate}: ONE sentence on stderr, so a caller reading the first line has the whole reason: ${without.stderr}`)
        assert.equal(without.stdout, '', `${gate}: nothing on stdout — no version was found, so none is stated: ${without.stdout}`)
        assert.doesNotMatch(without.stderr, /Traceback/, `${gate}: no traceback`)
      }
      cpSync(join(root, 'lib'), join(temp, 'lib'), { recursive: true })
      const withLib = spawnSync('python3', [join(temp, 'bin', gate), '--version'], { cwd: repoRoot, env, encoding: 'utf8', timeout: 60_000 })
      assert.equal(withLib.status, 0, `${gate} with lib/ beside it must run: ${withLib.stdout}${withLib.stderr}`)
    } finally { rmSync(temp, { recursive: true, force: true }) }
  }
})

// The loader resolves lib/ from realpath(__file__) — the PHYSICAL gate — and not
// from the path it was invoked by, cwd, or PATH. A symlink into a directory with
// no lib/ at all is the case that tells realpath from abspath: the link's own
// directory has nothing, the target's has everything, and only realpath finds it.
// This is the behavioural half of the structural assertion in the one-module test;
// a source regex for `realpath(__file__)` is satisfied by the fence loader alone.
test('a gate reached through a symlink loads the lib beside its real file, not beside the link', { skip: process.platform === 'win32' && 'symlinks need a privilege the Windows runner does not grant' }, () => {
  for (const gate of ['adr-verify', 'adr-lint', 'adr-next']) {
    const temp = mkdtempSync(join(os.tmpdir(), 'qh-lib-symlink-'))
    try {
      mkdirSync(join(temp, 'bin'), { recursive: true })
      symlinkSync(join(bin, gate), join(temp, 'bin', gate))
      const linked = spawnSync('python3', [join(temp, 'bin', gate), '--version'], { cwd: temp, env, encoding: 'utf8', timeout: 60_000 })
      assert.equal(linked.status, 0,
        `${gate} through a symlink resolves lib/ beside its real file: ${linked.stdout}${linked.stderr}`)
      // A DECOY lib/ beside the link, holding every module the gate loads, each
      // of which exits 97 the moment it is imported. "No lib beside the link"
      // proves the loader can fall through to the real file; only a lib that IS
      // there and is NOT chosen proves it never looks beside the link at all — a
      // future "link-local first, real target as fallback" loader passes the arm
      // above and fails this one (second Codex review of ADR-045).
      mkdirSync(join(temp, 'lib'), { recursive: true })
      for (const lib of ['fence', 'record']) {
        writeFileSync(join(temp, 'lib', `${lib}.py`), 'import sys\nsys.stderr.write("DECOY LIB LOADED\\n")\nsys.exit(97)\n')
      }
      const decoyed = spawnSync('python3', [join(temp, 'bin', gate), '--version'], { cwd: temp, env, encoding: 'utf8', timeout: 60_000 })
      assert.equal(decoyed.status, 0,
        `${gate} through a symlink with a decoy lib/ beside the LINK still loads the lib beside its REAL file: ${decoyed.stdout}${decoyed.stderr}`)
      assert.doesNotMatch(decoyed.stderr, /DECOY LIB LOADED/, `${gate} looked beside the link`)
      // And the decoy is a decoy: a COPY beside it loads it and exits 97.
      rmSync(join(temp, 'bin', gate))
      cpSync(join(bin, gate), join(temp, 'bin', gate))
      const poisoned = spawnSync('python3', [join(temp, 'bin', gate), '--version'], { cwd: temp, env, encoding: 'utf8', timeout: 60_000 })
      assert.equal(poisoned.status, 97, `a copy beside the decoy loads the decoy, so the arm above measured the loader: ${poisoned.stdout}${poisoned.stderr}`)
      assert.match(poisoned.stderr, /DECOY LIB LOADED/)
      rmSync(join(temp, 'lib'), { recursive: true, force: true })
      rmSync(join(temp, 'bin', gate))
      symlinkSync(join(bin, gate), join(temp, 'bin', gate))
      // DIRTY, same directory: a COPY there has no real file elsewhere to resolve
      // to, so the same invocation path refuses — the arm above is realpath at work.
      rmSync(join(temp, 'bin', gate))
      cpSync(join(bin, gate), join(temp, 'bin', gate))
      const copied = spawnSync('python3', [join(temp, 'bin', gate), '--version'], { cwd: temp, env, encoding: 'utf8', timeout: 60_000 })
      assert.equal(copied.status, LIB_ABSENT[gate].code, `${gate} copied beside no lib/ refuses: ${copied.stdout}${copied.stderr}`)
      assert.match(copied.stderr, /could not run: plugin\/lib\/(?:fence|record)\.py is not beside this gate's bin\//)
    } finally { rmSync(temp, { recursive: true, force: true }) }
  }
})

// ADR-005, applied to this flag: "could not read" is not a version. A gate that
// guessed, or fell back to a resolver, would answer about a different tree and
// look exactly like success.
test('a gate whose manifest cannot be read says so instead of guessing', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-version-blind-'))
  try {
    mkdirSync(join(temp, 'bin'), { recursive: true })
    // No .claude-plugin at all. lib/ IS beside bin/ — the subject here is the
    // manifest, and since ADR-045 a gate without lib/record.py exits 2 before
    // it can say anything about a version (the test above owns that case).
    cpSync(join(root, 'lib'), join(temp, 'lib'), { recursive: true })
    cpSync(join(bin, 'adr-lint'), join(temp, 'bin', 'adr-lint'))
    const out = spawnSync('python3', [join(temp, 'bin', 'adr-lint'), '--version'],
      { cwd: repoRoot, env, encoding: 'utf8', timeout: 60_000 })
    assert.equal(out.status, 0, `it advises, it does not block: ${out.stdout}${out.stderr}`)
    assert.match(out.stdout, /version unreadable/,
      `it must say it could not look: ${out.stdout}`)
    assert.match(out.stdout, /plugin\.json/,
      `and name the path it tried: ${out.stdout}`)
    // Shown capable of the other answer: no version-shaped string is invented,
    // and in particular not the one from the repository this gate was copied out of.
    const real = JSON.parse(readFileSync(join(root, '.claude-plugin', 'plugin.json'), 'utf8')).version
    assert.doesNotMatch(out.stdout, new RegExp(real.replace(/\./g, '\\.')),
      `a blind gate must not fall back to another tree's version: ${out.stdout}`)
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

// ADR-045. The record grammar — sections_of, normalize_acceptance,
// acceptance_digest — was eleven `def`s across seven gates, and one had drifted
// (adr-next's `sections` had no fence toggle). One module now, loaded the way
// fence.py is. This test enumerates the class rather than remembering it: any
// gate that grows a private copy fails here, whatever it is called.
const RECORD_GATES = ['adr-lint', 'adr-verify', 'adr-next', 'spec-verify', 'arch-lint', 'adr-debt', 'adr-retire-check']
const GRAMMAR_NAMES = ['sections_of', 'sections', 'normalize_acceptance', 'acceptance_digest']

test('the record grammar is one module: every gate loads plugin/lib/record.py and none keeps a copy', () => {
  // Top-level function names per gate, by AST — a regex over `def ` would also
  // match a docstring that mentions one of these names, which several do.
  const probe = [
    'import ast, json, pathlib, sys',
    'out = {}',
    'for path in sorted(pathlib.Path(sys.argv[1]).iterdir()):',
    '    if path.suffix or not path.is_file():',
    '        continue',
    '    tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))',
    '    out[path.name] = sorted(n.name for n in tree.body if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef)))',
    'print(json.dumps(out))',
  ].join('\n')
  const scan = run('python3', ['-c', probe, bin])
  expectExit(scan, 0, 'top-level def scan')
  const defs = JSON.parse(scan.stdout)
  const copies = Object.entries(defs)
    .flatMap(([gate, names]) => names.filter(n => GRAMMAR_NAMES.includes(n)).map(n => `${gate}::${n}`))
  assert.deepEqual(copies, [], `a gate keeps a private copy of the grammar: ${copies.join(', ')}`)

  // DIRTY: the scan must be able to find one. Same probe, on a directory holding
  // a gate-shaped file that defines a copy — otherwise the deepEqual above would
  // pass for a probe that returns {} for everything.
  const temp = mkdtempSync(join(os.tmpdir(), 'qh-grammar-copy-'))
  try {
    writeFileSync(join(temp, 'fake-gate'), 'import re\n\ndef normalize_acceptance(raw):\n    return raw\n\n\ndef other():\n    pass\n')
    const dirty = run('python3', ['-c', probe, temp])
    expectExit(dirty, 0, 'dirty scan')
    assert.deepEqual(JSON.parse(dirty.stdout)['fake-gate'], ['normalize_acceptance', 'other'],
      'the scan reads top-level defs, so a copy cannot hide from it')
  } finally { rmSync(temp, { recursive: true, force: true }) }

  // Every record-reading gate loads record.py FROM ITS OWN PATH (a forwarder execs
  // $root/bin/<gate>, so cwd and PATH would both name the wrong install), and
  // imports the names from the module rather than redefining them.
  for (const gate of RECORD_GATES) {
    const source = readFileSync(join(bin, gate), 'utf8')
    assert.match(source, /os\.path\.realpath\(__file__\)/, `${gate} resolves lib/ from its own file`)
    assert.match(source, /_record_file = os\.path\.join\(_lib, "record\.py"\)/, `${gate} names lib/record.py`)
    assert.match(source, /^from record import sections_of/m, `${gate} imports the grammar from the module`)
    assert.match(source, /could not run: plugin\/lib\/record\.py is not beside this gate's bin\//,
      `${gate} says could-not-run in a sentence when lib/ is absent`)
  }
  // And qh-mcp reads no records, so it must NOT have grown the preamble by copy-paste.
  assert.doesNotMatch(readFileSync(join(bin, 'qh-mcp'), 'utf8'), /record\.py/, 'qh-mcp does not read records')

  // ADR-045 T3 and T6: the fence OPENER and the section READER are one grammar
  // too. No gate may carry its own regex for either — the three opener spellings
  // and the fence-blind `(?=^## |\Z)` readers were the drift T1 left behind.
  // Enumerated by the shape of a regex literal, not by a word a docstring uses.
  for (const gate of RECORD_GATES) {
    const source = readFileSync(join(bin, gate), 'utf8')
    assert.doesNotMatch(source, /```\(\?:bash|```bash\\s\*\\n|```bash\\n\(/,
      `${gate} carries its own Acceptance fence opener; record.acceptance_fence is the one grammar`)
    assert.doesNotMatch(source, /\(\?=\^## \|\\Z\)/,
      `${gate} carries a fence-blind section reader; record.sections_of / section_span is the one grammar`)
  }
  // DIRTY for the two scans above: the shapes they refuse are matched when present.
  assert.match('re.compile(r"```(?:bash|sh|shell)\\s*\\n(.*?)```", re.S)', /```\(\?:bash|```bash\\s\*\\n|```bash\\n\(/)
  assert.match('re.search(r"```bash\\n(.*?)```", body, re.S)', /```\(\?:bash|```bash\\s\*\\n|```bash\\n\(/)
  assert.match('re.search(r"^## Acceptance\\s*$(.*?)(?=^## |\\Z)", text, re.M | re.S)', /\(\?=\^## \|\\Z\)/)

  // The module ships LF wherever it is checked out — asked of git, not read from
  // bytes, because what matters is the answer git gives for the path (CLAUDE.md §7).
  // Asked in a repository THIS TEST CREATED (CLAUDE.md §9), holding the real
  // .gitattributes and the real file at its real path: the answer is about the
  // rules, and the rules are what ships. Shown able to answer otherwise on a path
  // no rule covers, or `eol: lf` could be the only thing this git ever says.
  const attrs = mkdtempSync(join(os.tmpdir(), 'qh-attrs-'))
  try {
    const init = spawnSync('git', ['init', '-q', attrs], { encoding: 'utf8', timeout: 60_000 })
    assert.equal(init.status, 0, `the fixture needs its own repository: ${init.stderr}`)
    cpSync(join(repoRoot, '.gitattributes'), join(attrs, '.gitattributes'))
    mkdirSync(join(attrs, 'plugin', 'lib'), { recursive: true })
    cpSync(join(root, 'lib', 'record.py'), join(attrs, 'plugin', 'lib', 'record.py'))
    writeFileSync(join(attrs, 'plugin', 'lib', 'record.bin'), 'not covered by any rule\n')
    const attr = spawnSync('git', ['-C', attrs, 'check-attr', 'text', 'eol', '--', 'plugin/lib/record.py', 'plugin/lib/record.bin'],
      { encoding: 'utf8', timeout: 60_000 })
    assert.equal(attr.status, 0, attr.stderr)
    assert.match(attr.stdout, /^plugin\/lib\/record\.py: eol: lf$/m, `plugin/lib/record.py must be eol=lf like fence.py: ${attr.stdout}`)
    assert.match(attr.stdout, /^plugin\/lib\/record\.bin: eol: unspecified$/m, `an uncovered path is answered differently: ${attr.stdout}`)
  } finally { rmSync(attrs, { recursive: true, force: true }) }
})

// The shared functions themselves, loaded on their own so the assertions are
// about the module and not about whichever gate happened to import it first.
// Clean AND dirty for each: a heading that IS a section beside one that is not,
// blank lines that are trimmed beside ones that stay, a digest that changes.
test('record.py: a fenced ## is not a heading, blank edges are trimmed, and the digest is sha256 of exactly that', () => {
  const probe = [
    'import hashlib, importlib.util, json, sys',
    'spec = importlib.util.spec_from_file_location("record_probe", sys.argv[1])',
    'record = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(record)',
    'doc = "# T\\n\\n## A\\n\\n```bash\\necho one\\n## B\\necho two\\n```\\n\\n## C\\n\\ntext\\n"',
    'sections = record.sections_of(doc)',
    'raw = "\\n\\n  printf a\\n\\nprintf b\\n\\n\\n"',
    'norm = record.normalize_acceptance(raw)',
    'print(json.dumps({',
    '    "keys": list(sections),',
    '    "a_body": sections["A"],',
    '    "norm": norm,',
    '    "crlf": record.normalize_acceptance("printf a\\r\\nprintf b\\r\\n"),',
    '    "digest": record.acceptance_digest(norm),',
    '    "digest_other": record.acceptance_digest(norm + "x"),',
    '    "sha": hashlib.sha256(norm.encode("utf-8")).hexdigest(),',
    '}))',
  ].join('\n')
  const out = run('python3', ['-c', probe, join(root, 'lib', 'record.py')])
  expectExit(out, 0, 'record.py probe')
  const got = JSON.parse(out.stdout)
  // `## B` is inside the fence and is text; `## C` is outside and is a heading.
  assert.deepEqual(got.keys, ['A', 'C'], `a fenced ## is not a heading, an unfenced one is: ${JSON.stringify(got.keys)}`)
  assert.deepEqual(got.a_body, ['', '```bash', 'echo one', '## B', 'echo two', '```', ''],
    'the fenced heading line stays in the section that holds the fence')
  // Only the blank lines at the edges go; the indentation and the internal blank stay.
  assert.equal(got.norm, '  printf a\n\nprintf b', 'blank edges trimmed, indentation and internal blank kept')
  assert.equal(got.crlf, 'printf a\nprintf b', 'CRLF is normalized before hashing')
  assert.equal(got.digest, got.sha, 'the digest is sha256 of exactly the normalized utf-8 bytes')
  assert.notEqual(got.digest, got.digest_other, 'and one more byte is a different digest')
})

// ADR-045 T3, T5, T6 — the rest of the shared grammar, on its own: which opener
// makes a fence runnable, which headings repeat, and where a section IS in the
// text for a writer that must splice into it. Each clean beside its dirty.
test('record.py: the opener is bash, sh or shell; a repeated heading is named; a span is where the reader reads', () => {
  const probe = [
    'import importlib.util, json, sys',
    'spec = importlib.util.spec_from_file_location("record_probe", sys.argv[1])',
    'record = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(record)',
    'body = record.acceptance_fence',
    'first = record.first_fence_line',
    // A repeated heading, a fenced `## ` that is text, CRLF line breaks, and a
    // heading with trailing spaces — one document, every rule.
    'doc = "# T\\r\\n\\r\\n## A  \\r\\nfirst\\r\\n\\r\\n```\\r\\n## Fenced\\r\\n```\\r\\n## B\\r\\nb\\r\\n## A\\r\\nsecond\\r\\n"',
    'spans = {h: record.section_span(doc, h) for h in ("A", "B", "Missing")}',
    'print(json.dumps({',
    '    "openers": {k: body(f"```{k}\\n  x\\n```") for k in ("bash", "sh", "shell", "bash  ", "python", "", "bashful")},',
    '    "crlf_opener": body("```sh\\r\\n  x\\r\\n```"),',
    // ADR-045 T10: one fence grammar. The runnable opener is a LINE — backticks, a
    // shell label, nothing else — and its body runs to the closer that matches it.
    '    "edges": {',
    '        "attribute": body("```bash title=x\\n  x\\n```"),',
    '        "upper": body("```BASH\\n  x\\n```"),',
    '        "tilde": body("~~~bash\\n  x\\n~~~"),',
    '        "prose_before": body("see ```bash\\n  x\\n```"),',
    '        "indented": body("  ```bash\\n  x\\n  ```"),',
    '        "outer4_inner_bash": body("````\\n```bash\\n  x\\n```\\n````"),',
    '        "four_bash": body("````bash\\n  x\\n```\\n  y\\n````"),',
    '        "unterminated": body("```bash\\n  x\\n"),',
    '        "fence_in_command": body("```bash\\necho \'```\'\\nexit 1\\n```"),',
    '        "after_example": body("```text\\n```bash\\n  shown\\n```\\n```bash\\n  real\\n```"),',
    '        "tilde_then_bash": body("~~~\\n## not a heading\\n~~~\\n```sh\\n  real\\n```"),',
    '        "lines_in": body(["```shell", "  x", "```"]),',
    '        "inline_code_line": list(record.sections_of("```a`b`\\n## H\\n```\\n")),',
    '        "tilde_not_closed_by_backticks": body("~~~\\n```\\n```bash\\n  x\\n```"),',
    '    },',
    '    "first": {k: first(v) for k, v in {"attribute": "prose\\n  ```bash title=x  \\n", "tilde": "~~~bash\\n", "none": "prose only\\n"}.items()},',
    '    "repeated": record.repeated_headings(doc),',
    '    "clean": record.repeated_headings("## A\\n\\n```\\n## A\\n```\\n## B\\n"),',
    '    "sections": record.sections_of(doc),',
    '    "spans": spans,',
    '    "slices": {h: doc[s[1]:s[2]] for h, s in spans.items() if s},',
    '    "heads": {h: doc[s[0]:s[1]] for h, s in spans.items() if s},',
    '}))',
  ].join('\n')
  const out = run('python3', ['-c', probe, join(root, 'lib', 'record.py')])
  expectExit(out, 0, 'record.py probe')
  const got = JSON.parse(out.stdout)
  // The three openers, with or without trailing whitespace, and nothing else:
  // `bashful` is not `bash`, a bare ``` is not runnable, and `python` never was.
  assert.deepEqual(got.openers,
    { bash: '  x', sh: '  x', shell: '  x', 'bash  ': '  x', python: null, '': null, bashful: null },
    `the one opener grammar: ${JSON.stringify(got.openers)}`)
  assert.equal(got.crlf_opener, '  x', 'a CRLF opener line is a fence too (CLAUDE.md §7)')
  // The edges, each against the one grammar: an attribute, a capital or a tilde
  // is not runnable; an opener is a line, not a substring; indentation is
  // allowed as the walk has always allowed it; an inner ```bash inside a ````
  // fence is text; a ````bash fence closes only on four; an open fence has no
  // body; a ``` INSIDE the command is command, not the closer (the old regex
  // ended the body there: `echo '```'` ran as `echo '`); an example fence before
  // the real one is walked over; and a list of lines is read like text.
  assert.deepEqual(got.edges, {
    attribute: null, upper: null, tilde: null, prose_before: null,
    indented: '  x', outer4_inner_bash: null, four_bash: '  x\n```\n  y', unterminated: null,
    fence_in_command: "echo '```'\nexit 1", after_example: '  real', tilde_then_bash: '  real',
    lines_in: '  x', inline_code_line: ['H'], tilde_not_closed_by_backticks: null,
  }, `the fence edges: ${JSON.stringify(got.edges)}`)
  assert.deepEqual(got.first, { attribute: '```bash title=x', tilde: '~~~bash', none: null },
    `the first fence line, whole and trimmed, for the gate that has to name it: ${JSON.stringify(got.first)}`)
  // A heading twice is named; the same heading once outside a fence and once inside is not.
  assert.deepEqual(got.repeated, ['A'], `only the real repeat: ${JSON.stringify(got.repeated)}`)
  assert.deepEqual(got.clean, [], 'a fenced `## A` is text, not a second A')
  // The reader keeps the LAST A, and the span points at that same body — the two
  // views cannot disagree because they are one walk.
  assert.deepEqual(got.sections, { A: ['second'], B: ['b'] }, JSON.stringify(got.sections))
  assert.deepEqual(got.spans.Missing, null, 'no heading, no span')
  assert.equal(got.heads.A, '## A\r\n', 'the span starts at the LAST heading line, line break included')
  assert.equal(got.slices.A, 'second\r\n', 'and its body is the body the reader returns')
  assert.equal(got.heads.B, '## B\r\n')
  assert.equal(got.slices.B, 'b\r\n', 'a body ends where the next unfenced heading starts')
})

// ADR-045 T8. Two more views of the one walk: a fence still open at the end of
// the text is NAMED (line and opener) rather than closed for the author, and a
// line a writer quotes is spelled so it can never open or close a fence. A tilde
// fence hides a `## ` line exactly as a backtick fence does — the grammar has two
// markers, and a reader that knew only one read a tilde-fenced heading as real.
test('record.py: an unclosed fence is named by line, a tilde fence is a fence, and fence_safe spells a fence line so it cannot toggle', () => {
  const probe = [
    'import importlib.util, json, sys',
    'spec = importlib.util.spec_from_file_location("record_probe", sys.argv[1])',
    'record = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(record)',
    'closed = "## A\\n```\\n## B\\n```\\n## C\\n"',
    'open_ = "## A\\ntext\\n  ```bash\\n## B\\n## C\\n"',
    'tilde = "## A\\n~~~\\n## B\\n~~~\\n## C\\n"',
    'quoted = ["  ```", "~~~x", "\\t```bash", "plain", "a ``` inside", ""]',
    'print(json.dumps({',
    '    "closed": record.unterminated_fence(closed),',
    '    "open": record.unterminated_fence(open_),',
    '    "open_keys": list(record.sections_of(open_)),',
    '    "tilde_keys": list(record.sections_of(tilde)),',
    '    "safe": [record.fence_safe(q) for q in quoted],',
    '    "safe_closes": record.unterminated_fence("## A\\n```\\n" + "\\n".join(record.fence_safe(q) for q in quoted) + "\\n```\\n"),',
    '}))',
  ].join('\n')
  const out = run('python3', ['-c', probe, join(root, 'lib', 'record.py')])
  expectExit(out, 0, 'record.py probe')
  const got = JSON.parse(out.stdout)
  assert.equal(got.closed, null, 'every fence closed: nothing to name')
  assert.deepEqual(got.open, [3, '  ```bash'], `the open fence is named by its 1-based line and its own text: ${JSON.stringify(got.open)}`)
  assert.deepEqual(got.open_keys, ['A'], 'every heading after the open fence is text')
  assert.deepEqual(got.tilde_keys, ['A', 'C'], `a tilde-fenced ## is text, like a backtick-fenced one: ${JSON.stringify(got.tilde_keys)}`)
  // Indentation kept, the marker escaped, and a line that is not a fence line untouched.
  assert.deepEqual(got.safe, ['  \\```', '\\~~~x', '\t\\```bash', 'plain', 'a ``` inside', ''],
    `fence_safe: ${JSON.stringify(got.safe)}`)
  assert.equal(got.safe_closes, null, 'a fence holding only fence_safe lines closes where the writer closed it')
})

// BACKLOG §295 item 23.1: `_js_like_in_code` rescanned the whole prefix on every
// call, once per `func Test` match per extracted name, and one adr-next run on a Go
// corpus spent 147 s there. It now reads one table per text. The table must answer
// exactly as the prefix scan did, including the position between `*` and `/`,
// which the scan's two-character step carried past with the state already reset.
test('record.py: _js_like_in_code answers from one scan per text, as the prefix scan did', () => {
  const probe = [
    'import importlib.util, json, sys',
    'spec = importlib.util.spec_from_file_location("record_probe", sys.argv[1])',
    'record = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(record)',
    'text = "a /* b */ c // d\\ne \\"f\\" g"',
    'answers = [record._js_like_in_code(text, i) for i in range(-1, len(text) + 1)]',
    'for _ in range(500): record._js_like_in_code(text, 3)',
    'print(json.dumps({"answers": answers, "misses": record._js_like_code_positions.cache_info().misses}))',
  ].join('\n')
  const out = run('python3', ['-c', probe, join(root, 'lib', 'record.py')])
  expectExit(out, 0, 'record.py probe')
  const got = JSON.parse(out.stdout)
  const text = 'a /* b */ c // d\ne "f" g'
  const expected = [false]
  for (let i = 0; i < text.length; i++) {
    // The prefix scan, written out: code until `/*`, comment through `*/`'s `*`,
    // code from its `/`, comment after `//` to the newline, string inside quotes.
    const inBlock = i >= 3 && i <= 7
    const inLine = i >= 13 && i <= 16
    const inString = i >= 20 && i <= 21
    expected.push(!(inBlock || inLine || inString))
  }
  expected.push(false)
  assert.deepEqual(got.answers, expected, JSON.stringify(got.answers))
  assert.equal(got.misses, 1, 'every position of one text is answered from one scan')
})

// ADR-045 T11. Only CR, LF and CRLF break a line. `str.splitlines()` also breaks
// on VT, FF, FS, GS, RS, NEL, LS and PS, so one heading holding one of them read
// as two lines — the second of which could be a heading, manufacturing a
// repeated-heading block (T5) out of one line — and a command holding one was
// hashed with that byte turned into `\n`. The grammar now has one splitter, and
// every reader is a view of it. Shown on each of the eight, beside the three that
// DO break a line, with the digest taken over the bytes as written.
test('record.py: only CR, LF and CRLF break a line — a heading holding a form feed is one heading and a NEL reaches the digest', () => {
  const probe = [
    'import hashlib, importlib.util, json, sys',
    'spec = importlib.util.spec_from_file_location("record_probe", sys.argv[1])',
    'record = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(record)',
    'others = ["\\x0b", "\\x0c", "\\x1c", "\\x1d", "\\x1e", "\\x85", "\\u2028", "\\u2029"]',
    'breaks = ["\\n", "\\r\\n", "\\r"]',
    'body = record.acceptance_fence("```bash\\nprintf a\\x85b\\n```")',
    'norm = record.normalize_acceptance(body)',
    'print(json.dumps({',
    '    "one_heading": [list(record.sections_of("## A" + sep + "B\\nbody\\n")) for sep in others],',
    '    "no_repeat": [record.repeated_headings("## Acceptance\\n" + sep + "## Acceptance\\n") for sep in others],',
    '    "breaks_do": [list(record.sections_of("## A" + sep + "## B" + sep)) for sep in breaks],',
    '    "breaks_repeat": [record.repeated_headings("## A" + sep + "## A" + sep) for sep in breaks],',
    '    "lines": [[l for l, _s, _e in record.split_lines("x" + sep + "y")] for sep in others + breaks],',
    '    "norm": norm,',
    '    "digest": record.acceptance_digest(norm),',
    '    "sha": hashlib.sha256("printf a\\x85b".encode("utf-8")).hexdigest(),',
    '}))',
  ].join('\n')
  const out = run('python3', ['-c', probe, join(root, 'lib', 'record.py')])
  expectExit(out, 0, 'record.py probe')
  const got = JSON.parse(out.stdout)
  const others = ['\x0b', '\x0c', '\x1c', '\x1d', '\x1e', '\x85', '\u2028', '\u2029']
  assert.deepEqual(got.one_heading, others.map(sep => [`A${sep}B`]),
    `a heading holding any of the eight is ONE heading, with the byte in its name: ${JSON.stringify(got.one_heading)}`)
  assert.deepEqual(got.no_repeat, others.map(() => []),
    `a second "## Acceptance" that is really the tail of a line is not a repeat: ${JSON.stringify(got.no_repeat)}`)
  // DIRTY for the splitter: the three real breaks DO split, and DO manufacture the repeat.
  assert.deepEqual(got.breaks_do, [['A', 'B'], ['A', 'B'], ['A', 'B']], JSON.stringify(got.breaks_do))
  assert.deepEqual(got.breaks_repeat, [['A'], ['A'], ['A']], JSON.stringify(got.breaks_repeat))
  assert.deepEqual(got.lines, [...others.map(sep => [`x${sep}y`]), ['x', 'y'], ['x', 'y'], ['x', 'y']],
    `split_lines breaks on exactly three separators: ${JSON.stringify(got.lines)}`)
  assert.equal(got.norm, 'printf a\x85b', 'the NEL is a byte of the command, preserved')
  assert.equal(got.digest, got.sha, 'and the digest is taken over exactly those bytes')
})

// ADR-045 T12. `_fence_closes` used `.strip()`, so NEL / NBSP / the other
// Unicode whitespace counted as "nothing after the marker" and closed a fence
// T11 says is still one line. Closer rest is `[ \t]*` only, matching
// `_RUNNABLE_INFO`. Dirty: ```\\x85 and ```\\xa0 do not close. Clean: ``` and
// ```\\t do. Corpus digest-diff against the `.strip()` closer over tracked
// docs/adr/**/*.md must be 0 — a tracked record with a Unicode closer suffix
// would be a different reading, and this change must not invent one.
test('record.py: a closer rest is only ASCII space and tab — NEL does not close a fence', () => {
  const probe = [
    'import importlib.util, json, subprocess, sys',
    'spec = importlib.util.spec_from_file_location("record_probe", sys.argv[1])',
    'record = importlib.util.module_from_spec(spec)',
    'spec.loader.exec_module(record)',
    'dirty = "## Acceptance\\n```bash\\necho SHOULD_NOT_BE_RUN\\n```\\x85\\n## hidden\\n"',
    'nbsp = "## Acceptance\\n```bash\\necho SHOULD_NOT_BE_RUN\\n```\\xa0\\n## hidden\\n"',
    'clean = "## Acceptance\\n```bash\\necho RUN\\n```\\n## hidden\\n"',
    'tab = "## Acceptance\\n```bash\\necho RUN\\n```\\t\\n## hidden\\n"',
    'listed = subprocess.check_output(["git", "-C", sys.argv[2], "ls-files", "-z", "docs/adr"], text=True, encoding="utf-8")',
    'paths = [p for p in listed.split("\\0") if p.endswith(".md")]',
    'def snapshot():',
    '    out = []',
    '    for rel in paths:',
    '        text = open(sys.argv[2] + "/" + rel, encoding="utf-8").read()',
    '        sect = record.sections_of(text)',
    '        acc = sect.get("Acceptance")',
    '        body = record.acceptance_fence("\\n".join(acc)) if acc is not None else None',
    '        digest = record.acceptance_digest(record.normalize_acceptance(body)) if body is not None else None',
    '        out.append((rel, list(sect), digest))',
    '    return out',
    'now = snapshot()',
    'real = record._fence_closes',
    'def strip_closes(line, opened):',
    '    m = record._FENCE.match(line)',
    '    return (m is not None and m.group("marker")[0] == opened[0]',
    '            and len(m.group("marker")) >= opened[1] and not m.group("rest").strip())',
    'record._fence_closes = strip_closes',
    'old = snapshot()',
    'record._fence_closes = real',
    'dirty_sect = record.sections_of(dirty)',
    'print(json.dumps({',
    '    "dirty_body": record.acceptance_fence("\\n".join(dirty_sect["Acceptance"])) if "Acceptance" in dirty_sect else None,',
    '    "dirty_keys": list(dirty_sect),',
    '    "dirty_open": record.unterminated_fence(dirty) is not None,',
    '    "nbsp_open": record.unterminated_fence(nbsp) is not None,',
    '    "clean_body": record.acceptance_fence("\\n".join(record.sections_of(clean)["Acceptance"])),',
    '    "clean_keys": list(record.sections_of(clean)),',
    '    "tab_body": record.acceptance_fence("\\n".join(record.sections_of(tab)["Acceptance"])),',
    '    "tab_keys": list(record.sections_of(tab)),',
    '    "first": record.first_fence_line("```\\x85"),',
    '    "digest_changed": [a[0] for a, b in zip(now, old) if a != b],',
    '    "files": len(paths),',
    '}))',
  ].join('\n')
  const out = run('python3', ['-c', probe, join(root, 'lib', 'record.py'), repoRoot])
  expectExit(out, 0, 'record.py closer probe')
  const got = JSON.parse(out.stdout)
  assert.equal(got.dirty_body, null, `NEL after the marker is not a closer: ${JSON.stringify(got)}`)
  assert.deepEqual(got.dirty_keys, ['Acceptance'], `the heading after an unclosed fence is text: ${JSON.stringify(got.dirty_keys)}`)
  assert.equal(got.dirty_open, true, 'and the open fence is named')
  assert.equal(got.nbsp_open, true, 'NBSP after the marker is not a closer')
  assert.equal(got.clean_body, 'echo RUN', 'a bare closer still closes')
  assert.deepEqual(got.clean_keys, ['Acceptance', 'hidden'], `clean keys: ${JSON.stringify(got.clean_keys)}`)
  assert.equal(got.tab_body, 'echo RUN', 'a tab after the marker still closes')
  assert.deepEqual(got.tab_keys, ['Acceptance', 'hidden'], JSON.stringify(got.tab_keys))
  assert.equal(got.first, '```\x85', 'first_fence_line keeps a NEL; it does not strip Unicode whitespace')
  assert.deepEqual(got.digest_changed, [],
    `corpus digest-diff vs the .strip() closer must be 0 (files=${got.files}): ${JSON.stringify(got.digest_changed)}`)
})

// ADR-045 F-3. adr-lint's listing includes untracked, non-ignored files (a
// record and the files it governs land in one commit — ADR-011, ADR-017);
// arch-lint's deliberately lists the index only. They carried ONE name and
// opposite membership. The name now states the rule, and this is the difference,
// measured on a repository the test creates (CLAUDE.md §9): both include the
// committed file, only adr-lint's includes the untracked one, neither includes
// the ignored one.
test("adr-lint's tracked_or_unignored_paths includes an untracked file; arch-lint's tracked_paths excludes it", () => {
  const sandbox = mkdtempSync(join(os.tmpdir(), 'qh-listing-'))
  const git = (...args) => {
    const r = spawnSync('git', ['-C', sandbox, ...args], { encoding: 'utf8', timeout: 60_000 })
    assert.equal(r.status, 0, `git ${args.join(' ')}: ${r.stderr}`)
    return r
  }
  try {
    git('init', '-q')
    writeFileSync(join(sandbox, '.gitignore'), 'ignored.txt\n')
    writeFileSync(join(sandbox, 'kept.txt'), 'committed\n')
    git('add', '.gitignore', 'kept.txt')
    git('-c', 'user.name=probe', '-c', 'user.email=probe@example.invalid', 'commit', '-q', '-m', 'seed')
    writeFileSync(join(sandbox, 'new.txt'), 'being added\n')
    writeFileSync(join(sandbox, 'ignored.txt'), 'only here\n')

    const probe = [
      'import json, pathlib, runpy, sys',
      'lint = runpy.run_path(sys.argv[1])',
      'arch = runpy.run_path(sys.argv[2])',
      'root = pathlib.Path(sys.argv[3])',
      'ours = lint["tracked_or_unignored_paths"](root)',
      'theirs = arch["tracked_paths"](root)',
      'print(json.dumps({',
      '    "lint": sorted(ours),',
      '    "arch": sorted(p.name for p in theirs),',
      '    "lint_has_old_name": "tracked_paths" in lint,',
      '    "arch_has_new_name": "tracked_or_unignored_paths" in arch,',
      '}))',
    ].join('\n')
    const out = run('python3', ['-c', probe, join(bin, 'adr-lint'), join(bin, 'arch-lint'), sandbox])
    expectExit(out, 0, 'listing probe')
    const got = JSON.parse(out.stdout)
    assert.deepEqual(got.lint, ['.gitignore', 'kept.txt', 'new.txt'],
      `adr-lint's listing is tracked OR unignored, so the file being added is a member: ${JSON.stringify(got.lint)}`)
    assert.deepEqual(got.arch, ['.gitignore', 'kept.txt'],
      `arch-lint's listing is the index, so the file being added is not: ${JSON.stringify(got.arch)}`)
    // The name is the rule: the old shared name is gone from adr-lint, and
    // arch-lint did not acquire the other one.
    assert.equal(got.lint_has_old_name, false, 'adr-lint no longer answers to the name that stated the wrong rule')
    assert.equal(got.arch_has_new_name, false, "arch-lint's listing keeps its own name")
  } finally { rmSync(sandbox, { recursive: true, force: true }) }
})

// A chaos round of 2.110.0-rc and the Codex review of its re-cut: without `-z` git
// C-quotes a name holding a control character or `"`, and text-mode decoding turns a
// CR inside a name into LF, so the path named no file and arch-lint dropped it. The
// plain name is the twin. POSIX only: Windows cannot create these names.
test("arch-lint's tracked_paths keeps a name git would quote, and a CR inside one", (t) => {
  if (process.platform === 'win32') {
    t.skip('Windows cannot create a file name holding a CR, a tab or a double quote')
    return
  }
  const sandbox = mkdtempSync(join(os.tmpdir(), 'qh-quoted-listing-'))
  const git = (...args) => {
    const r = spawnSync('git', ['-C', sandbox, ...args], { encoding: 'utf8', timeout: 60_000 })
    assert.equal(r.status, 0, `git ${args.join(' ')}: ${r.stderr}`)
  }
  try {
    const names = ['plain.txt', 'with\rcr.txt', 'tab\there.txt', 'quote"d.txt']
    git('init', '-q')
    for (const name of names) writeFileSync(join(sandbox, name), 'x\n')
    git('add', '.')
    git('-c', 'user.name=probe', '-c', 'user.email=probe@example.invalid', 'commit', '-q', '-m', 'seed')
    const probe = [
      'import json, pathlib, runpy, sys',
      'arch = runpy.run_path(sys.argv[1])',
      'root = pathlib.Path(sys.argv[2]).resolve()',
      'print(json.dumps(sorted(p.name for p in arch["tracked_paths"](root) if p.exists())))',
    ].join('\n')
    const out = run('python3', ['-c', probe, join(bin, 'arch-lint'), sandbox])
    expectExit(out, 0, 'quoted-name listing probe')
    assert.deepEqual(JSON.parse(out.stdout), [...names].sort(), out.stdout)
  } finally { rmSync(sandbox, { recursive: true, force: true }) }
})

test('a path::name pointer at a production function does not resolve as a test', () => {
  // The mechanism is `looks_like_a_test`. `test_body` matches any FUNCTION with
  // the wanted name — right where a test IS a function (Python, Go), and silent
  // about whether the FILE is a test. Without the path check,
  // `bin/adr-lint::enforcement_pointers` resolves: a production function inside a
  // gate, making a record read as backed by a check that is really the thing
  // being checked.
  //
  // This lives here and not only in tests/gate-regressions.py, which asserts the
  // same mechanism in-process, because the mutation campaign spawns
  // `node --test` (scripts/mutate.mjs:524) and cannot run a Python file. The
  // catalogue declared this mechanism against tests/gates.test.mjs, which never
  // mentioned it, so the entry went GREEN in CI on 2026-09-04 with the Python
  // assertion passing the whole time. An assertion the campaign cannot reach
  // cannot kill a mutant.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-pointer-'))
  try {
    // adr-lint resolves a pointer against `git_root(adr.parent)`, so a temp tree
    // that is not a repository gives root=None and EVERY pointer advises — the
    // negative half of this test would then pass without the guard doing
    // anything. `temp` is a directory this test created; it is never the
    // repository under test (CLAUDE.md §9).
    expectExit(run('git', ['init', '-q'], temp), 0, 'pointer fixture git init')
    mkdirSync(join(temp, 'bin'), { recursive: true })
    mkdirSync(join(temp, 'tests'), { recursive: true })
    // A production function in a gate. Same name shape as the real one, so the
    // only thing standing between it and a "test" verdict is the path check.
    writeFileSync(join(temp, 'bin', 'adr-lint'),
      '#!/usr/bin/env python3\ndef enforcement_pointers(text):\n    return []\n')
    // And a genuine Python test, so the check is shown capable of BOTH answers
    // in the same test — a resolver that never resolves would pass the negative
    // half at 100% coverage (CLAUDE.md §4).
    writeFileSync(join(temp, 'tests', 'probe_test.py'),
      'def test_probe():\n    assert True\n')

    const record = pointer => [
      '# ADR-001: Probe', '',
      '**Status:** Accepted',
      '**Spec:** None — no spec stage',
      `**Enforced-by:** \`${pointer}\``,
      '**Served-path change:** None — this decision changes no served path.', '',
      '## Existing Primitives Audit', '', 'Nothing existing covers it.', '',
      '## Decision', '', 'Do the thing.', '',
      '## Alternatives Considered', '', '- Doing nothing — rejected, the bug persists.', '',
      '## Consequences', '', 'The thing is done.', '',
      '## Wiring & Contract Changes', '', 'None.', '',
      '## Out of Scope', '', '- The other thing (deferred: ADR-002)', '',
    ].join('\n')

    const adr = join(temp, 'ADR-001-probe.md')

    writeFileSync(adr, record('bin/adr-lint::enforcement_pointers'))
    const production = run('adr-lint', [adr], temp)
    expectExit(production, 0, 'an unresolved pointer advises, it never blocks')
    assert.match(production.stdout, /advice: .*enforcement_pointers.*pointer to nothing/s,
      `a production function in bin/ must not resolve as a test: ${production.stdout}`)

    writeFileSync(adr, record('tests/probe_test.py::test_probe'))
    const real = run('adr-lint', [adr], temp)
    expectExit(real, 0, 'a resolving pointer passes')
    assert.doesNotMatch(real.stdout, /advice: .*test_probe/,
      `a real test file must still resolve, or the guard rejects everything: ${real.stdout}`)
  } finally { rmSync(temp, { recursive: true, force: true }) }
})

// BACKLOG §139 — neither ordering of comment/literal regexes is correct, and both
// have shipped here. Issue #7 moved `code_only` from comments-first (a `"//"`
// LITERAL ate its line) to literals-first (a backtick inside a `//` COMMENT ate
// the code after it). The second was measured against a foreign Go corpus, where
// three real `func Test…` declarations vanished and adr-lint told that repository
// it had named tests it never wrote. Both gates now SCAN, and this holds them to
// the same answers — the drift after #7 is the reason there are two assertions.
const STRIP_CASES = [
  ['a backtick inside a line comment does not open a raw string',
    '// the `why` field is not a call argument\nfunc TestX(t *testing.T) {\n\tt.Fatal("x")\n}\n', 'func TestX'],
  ['an ODD backtick across comments does not swallow the file',
    '// opens a `quote\n// and never closes it\nfunc TestY(t *testing.T) {\n\tt.Fatal("y")\n}\n', 'func TestY'],
  ['a "//" literal does not open a comment (issue #7)',
    'func TestZ(t *testing.T) {\n\ts := "//"\n\tif s == "" { t.Fatal("z") }\n}\n', 'func TestZ'],
  ['a quote inside a line comment does not open a string',
    "// don't let this eat the file\nfunc TestQ(t *testing.T) {\n\tt.Fatal(\"q\")\n}\n", 'func TestQ'],
  // The shape that made this mutant GREEN in arch-lint on the first pass: the
  // fixtures had a comment marker inside a RAW string and none inside a quoted
  // one, so nothing held the `"`-state to it. adr-lint was covered only by its
  // own Go lexer fixture below, which arch-lint has no equivalent of.
  ['a block-comment opener inside a quoted string is not a comment',
    'const commentStart = "/*"\nfunc TestC2(t *testing.T) {\n\tt.Fatal("c")\n}\nconst commentEnd = "*/"\n', 'func TestC2'],
  ['a comment marker inside a raw string is not a comment',
    'var s = `// not a comment\nstill a string`\nfunc TestR(t *testing.T) {\n\tt.Fatal("r")\n}\n', 'func TestR'],
]

const stripProbe = `import sys, importlib.machinery, importlib.util, json
sys.dont_write_bytecode = True
def load(name, path):
    loader = importlib.machinery.SourceFileLoader(name, path)
    spec = importlib.util.spec_from_loader(loader.name, loader)
    module = importlib.util.module_from_spec(spec)
    loader.exec_module(module)
    return module
adr = load('adr_probe', sys.argv[1])
arch = load('arch_probe', sys.argv[2])
cases = json.loads(sys.argv[3])
print(json.dumps([[adr.code_only(c), arch.code_only(c)] for c in cases]))`

test('neither gate loses code to a quote character inside a comment, and the two agree (BACKLOG §139)', () => {
  const sources = STRIP_CASES.map(([, source]) => source)
  const result = spawnSync('python3', ['-c', stripProbe, join(bin, 'adr-lint'), join(bin, 'arch-lint'),
    JSON.stringify(sources)], { encoding: 'utf8', timeout: 60_000 })
  assert.equal(result.status, 0, `${result.stdout}${result.stderr}`)
  const stripped = JSON.parse(result.stdout)
  assert.equal(stripped.length, STRIP_CASES.length, 'every case must be answered')
  STRIP_CASES.forEach(([label, , declaration], index) => {
    const [fromAdr, fromArch] = stripped[index]
    assert.ok(fromAdr.includes(declaration), `adr-lint: ${label}\n${fromAdr}`)
    assert.ok(fromArch.includes(declaration), `arch-lint: ${label}\n${fromArch}`)
    assert.equal(fromAdr, fromArch, `the two gates disagree on: ${label}`)
  })

  // Shown DIRTY: the thing they strip is still stripped, or these assertions
  // would pass on a `code_only` that returns its input unchanged.
  const [both] = JSON.parse(spawnSync('python3', ['-c', stripProbe, join(bin, 'adr-lint'), join(bin, 'arch-lint'),
    JSON.stringify(['func TestS(t *testing.T) {\n\t// assert.Fail here is prose\n\ts := "assert.Fail in a string"\n}\n'])],
  { encoding: 'utf8', timeout: 60_000 }).stdout)
  assert.ok(both[0].includes('func TestS'), 'the declaration survives')
  assert.doesNotMatch(both[0], /prose/, 'the comment body is gone')
  assert.doesNotMatch(both[0], /assert\.Fail in a string/, 'the string body is gone')
})

test('a document that never claimed to be a record is not judged as a malformed one (BACKLOG §141)', () => {
  // Five foreign corpora, five out of five: every one keeps non-record documents
  // in `docs/adr/` — a BACKLOG, a README, a WAVE, a pre-registration — so
  // `adr-lint docs/adr/*.md` reported "Alternatives Considered has no entries"
  // about a backlog. The discriminator is `**Status:**`, which every record
  // carries and none of those documents does.
  const dir = mkdtempSync(join(os.tmpdir(), 'quality-not-a-record-'))
  try {
    const write = (name, body) => { const p = join(dir, name); writeFileSync(p, body); return p }
    const backlog = write('BACKLOG.md', '# Backlog — what is not yet an ADR\n\n## 1. something\n\nprose\n')
    const readme = write('README.md', '# Architecture Decision Records\n\nIndex of records.\n')
    const wave = write('WAVE.md', '# Wave 2 — order of work\n\nprose\n')

    for (const [label, file] of [['a backlog', backlog], ['a README', readme], ['a wave plan', wave]]) {
      const result = run('adr-lint', [file], dir)
      expectExit(result, 2, `${label} is not a record and must not be judged as one`)
      assert.match(result.stdout, /not-recognised/, label)
      assert.doesNotMatch(result.stdout, /Alternatives Considered/, `${label}: no content finding may be made`)
    }

    // ⚠ THE ARM THAT MUST NOT MOVE. A file NAMED `ADR-…` keeps its findings
    // whatever it contains — a record missing its Status line is a real finding,
    // and this must never become the way to silence one.
    const named = write('ADR-901-no-status.md', '# ADR-901: a draft\n\n## Context\n\nprose\n')
    const namedResult = run('adr-lint', [named], dir)
    expectExit(namedResult, 1, 'a file named ADR- is judged even with no Status line')
    assert.doesNotMatch(namedResult.stdout, /not-recognised|NOT A DECISION RECORD/)

    // And a document carrying a Status line is a record whatever it is called.
    const odd = write('decision-2026-09-05.md',
      '# A decision\n\n**Status:** Accepted\n\n## Context\n\nprose\n')
    const oddResult = run('adr-lint', [odd], dir)
    assert.notEqual(oddResult.status, 2, `a Status line makes it a record: ${oddResult.stdout}`)
    assert.doesNotMatch(oddResult.stdout, /not-recognised|NOT A DECISION RECORD/)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

// BACKLOG §143. A verdict that names only the record it judged cannot be told
// apart from one reached by a different build. That ambiguity was reported
// three times as a corpus defect — each phrased "the linter is wrong about my
// tree" — and was version skew every time, because the only thing that could
// have settled it lived behind `--version`, which nobody runs while a gate is
// accusing their code.
//
// ⚠ THE PATH IS ASSERTED STRUCTURALLY, NEVER AS A LITERAL. CLAUDE.md §6 forbids
// an absolute home path reaching this repository, and a fixture that hardcoded
// one would put the author's home directory in every clone. The expectation is
// derived from `root`, which the suite already computes from its own location,
// and compared with separators normalised (§7) so the Windows job reads it the
// same way.
test('every gate that returns a verdict names the binary that reached it (BACKLOG §143)', () => {
  // CLAUDE.md §9: a test only spawns a gate in a directory it created itself,
  // and the temp-directory variable is named so it can never be confused with
  // `root` or `repoRoot`.
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-identity-'))
  try {
    const record = join(temp, 'ADR-001-probe.md')
    writeFileSync(record, [
      '# ADR-001: Probe', '', '**Status:** Accepted', '**Date:** 2026-09-06',
      '**Governs:** `nothing/**`', '', '## Context', '', 'A probe.', '',
      '## Decision', '', 'Probe.', '', '## Consequences', '', 'None.', ''].join('\n'))

    // ⚠ THE EARLY-REFUSAL BRANCH IS HERE ON PURPOSE. Codex review 2026-09-06
    // found `adr-retire-check --adopt` with absent roots still printing an
    // anonymous `[FAIL]`, because the first sweep's regex looked for `print(f"[`
    // and that line is a plain `print("[`. A class enumerated by a pattern is
    // only as complete as the pattern (§5), so the branch a pattern missed is
    // the one worth driving.
    const cases = [
      ['adr-lint', [record]],
      ['adr-judge', [record]],
      ['adr-debt', [temp]],
      ['adr-retire-check', ['--adopt', join(temp, 'absent-active'), join(temp, 'absent-archive')]],
    ]

    const normalise = text => text.replace(/\\/g, '/')
    // The home directory is shown as `~` (BACKLOG §350 C4/F3): a root under it is expected in that
    // spelling, and the home path itself must not appear.
    const home = normalise(os.homedir())
    const expectedRoot = normalise(root).startsWith(`${home}/`) ? `~${normalise(root).slice(home.length)}` : normalise(root)

    for (const [gate, args] of cases) {
      const result = run(gate, args, temp)
      const line = (result.stdout || '').split('\n').find(l => l.startsWith('['))
      assert.ok(line, `${gate} printed no verdict line:\n${result.stdout}${result.stderr}`)

      // The three parts, each checked on its own so a failure says WHICH is
      // missing rather than "the line changed".
      assert.match(line, new RegExp(`\\b${gate}\\b`), `${gate}: verdict does not name the gate:\n${line}`)
      assert.match(line, /\b\d+\.\d+\.\d+\b/, `${gate}: verdict carries no version:\n${line}`)
      assert.ok(normalise(line).includes(expectedRoot),
        `${gate}: verdict does not name the plugin root it ran from:\n${line}`)
      if (expectedRoot.startsWith('~')) assert.ok(!normalise(line).includes(home), `${gate}: verdict prints the home directory:\n${line}`)
    }
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
})

// BACKLOG §409: on Windows the temp directory is under the profile, so a record a test (or a user) names there was echoed
// with the username in the verdict line. An argument under the home directory is shown as `~/…`; one outside it as given.
test('a verdict line shows an argument under the home directory as ~, and one outside it as given', () => {
  const home = mkdtempSync(join(os.tmpdir(), 'qh-home-'))
  const outside = mkdtempSync(join(os.tmpdir(), 'qh-outside-'))
  try {
    const body = ['# ADR-001: Probe', '', '**Status:** Accepted', '**Date:** 2026-09-06', '**Governs:** `nothing/**`', '',
      '## Context', '', 'A probe.', '', '## Decision', '', 'Probe.', '', '## Consequences', '', 'None.', ''].join('\n')
    for (const dir of [home, outside]) writeFileSync(join(dir, 'ADR-001-probe.md'), body)
    mkdirSync(join(home, 'archive'))
    const spawnEnv = { ...env, HOME: home, USERPROFILE: home }
    const normalise = text => text.replace(/\\/g, '/')
    const verdict = (gate, args) => {
      const result = run(gate, args, home, undefined, spawnEnv)
      const line = (result.stdout || '').split('\n').find(l => l.startsWith('['))
      assert.ok(line, `${gate} printed no verdict line:\n${result.stdout}${result.stderr}`)
      return normalise(line)
    }
    for (const gate of ['adr-lint', 'adr-judge']) {
      const shown = verdict(gate, [join(home, 'ADR-001-probe.md')])
      assert.match(shown, /\] ~\/ADR-001-probe\.md\b/, `${gate}: ${shown}`)
      assert.ok(!shown.includes(normalise(home)), `${gate} printed the home directory: ${shown}`)
      // DIRTY twin: a record outside the home directory is shown as given.
      assert.ok(verdict(gate, [join(outside, 'ADR-001-probe.md')]).includes(normalise(join(outside, 'ADR-001-probe.md'))), gate)
    }
    // The gates whose verdict needs a document of their own kind print it over any markdown, a FAIL included.
    writeFileSync(join(home, 'doc.md'), '# x\n')
    for (const gate of ['arch-lint', 'spec-verify', 'postmortem-verify']) {
      const shown = verdict(gate, [join(home, 'doc.md')])
      assert.match(shown, /\] ~\/doc\.md /, `${gate}: ${shown}`)
    }
    const directory = verdict('adr-retire-check', [join(home, 'archive')])
    assert.match(directory, /given a directory: ~\/archive — pass ~\/archive\/README\.md/, directory)
  } finally {
    remove(home)
    remove(outside)
  }
})

// BACKLOG §409's sibling: a gate that could not run named the path it was given, as given, so one under the profile
// carried the username into what the user pastes. Under a fake home, every such line says `~/…`, and none says the home.
test('a could-not-run line shows a path under the home directory as ~', { skip: process.platform === 'win32' && 'chmod 000 does not make a file unreadable on Windows' }, () => {
  const home = mkdtempSync(join(os.tmpdir(), 'qh-home-unread-'))
  const locked = join(home, 'f.md')
  try {
    writeFileSync(locked, '# x\n')
    writeFileSync(join(home, 'g.md'), '# x\n')
    chmodSync(locked, 0o000)
    const spawnEnv = { ...env, HOME: home, USERPROFILE: home }
    const said = (gate, args) => {
      const result = run(gate, args, home, undefined, spawnEnv)
      return `${result.stdout}${result.stderr}`.replace(/\\/g, '/')
    }
    const homeText = home.replace(/\\/g, '/')
    for (const gate of ['adr-lint', 'adr-judge', 'adr-verify', 'arch-lint', 'postmortem-verify', 'spec-verify', 'adr-retire-check']) {
      const text = said(gate, [locked])
      assert.match(text, /could not run: ~\/f\.md — /, `${gate}: ${text}`)
      assert.ok(!text.includes(homeText), `${gate} printed the home directory: ${text}`)
    }
    assert.match(said('adr-next', [join(home, 'nope')]), /no such file or directory: ~\/nope/)
    assert.match(said('adr-next', [join(home, 'g.md')]), /adr-next: ~\/g\.md owns no tasks directory/)
    assert.match(said('adr-debt', [join(home, 'g.md')]), /not a directory: ~\/g\.md/)
    // The rest of the class, each through the branch that names it. Every mode is put back before the directory goes.
    const unreadable = []
    const lock = target => { chmodSync(target, 0o000); unreadable.push(target) }
    const record = '# ADR-001: X\n\n**Status:** Accepted\n**Date:** 2026-09-06\n**Governs:** `nothing/**`\n\n## Context\n\nx\n\n## Decision\n\nx\n\n## Consequences\n\nx\n'
    const outside = mkdtempSync(join(os.tmpdir(), 'qh-outside-cwd-'))
    try {
      const shown = (gate, args, cwd = home) => {
        const result = run(gate, args, cwd, undefined, spawnEnv)
        return `${result.stdout}${result.stderr}`.replace(/\\/g, '/')
      }
      // adr-debt: a directory its walk could not list, and a record it could not read.
      mkdirSync(join(home, 'debt', 'locked'), { recursive: true })
      lock(join(home, 'debt', 'locked'))
      assert.match(shown('adr-debt', [join(home, 'debt')]), /could not run: ~\/debt\/locked — this directory could not be listed, so the scan under ~\/debt is incomplete/)
      mkdirSync(join(home, 'debt2'))
      writeFileSync(join(home, 'debt2', 'ADR-001-x.md'), record)
      lock(join(home, 'debt2', 'ADR-001-x.md'))
      assert.match(shown('adr-debt', [join(home, 'debt2')]), /could not run: ~\/debt2\/ADR-001-x\.md — /)
      // adr-lint: a named path that is not a regular file, a directory in a record's place, and the catch-all.
      spawnSync('mkfifo', [join(home, 'fifo.md')], { timeout: 30_000 })
      assert.match(shown('adr-lint', [join(home, 'fifo.md')]), /could not run: ~\/fifo\.md — /)
      mkdirSync(join(home, 'ADR-002-y'))
      writeFileSync(join(home, 'ADR-002-y.md'), record)
      mkdirSync(join(home, 'recs'))
      writeFileSync(join(home, 'recs', 'ADR-003-z.md'), record)
      assert.match(shown('adr-lint', [join(home, 'ADR-002-y')]), /got a directory: ~\/ADR-002-y\n  the record for this directory is ~\/ADR-002-y\.md/)
      assert.match(shown('adr-lint', [join(home, 'recs')]), /\n {4}~\/recs\/ADR-003-z\.md/)
      const corpus = join(home, 'a', 'docs', 'adr')
      mkdirSync(join(corpus, 'ADR-001-x', 'tasks'), { recursive: true })
      writeFileSync(join(corpus, 'ADR-001-x.md'), record)
      writeFileSync(join(corpus, 'ADR-001-x', 'tasks', 'T1-a.md'), '# Task T1\n')
      lock(join(corpus, 'ADR-001-x', 'tasks', 'T1-a.md'))
      assert.match(shown('adr-lint', [join(corpus, 'ADR-001-x.md'), join(corpus, 'ADR-001-x', 'tasks')], outside),
        /could not run: ~\/a\/docs\/adr\/ADR-001-x\/tasks\/T1-a\.md — /)
      // adr-verify over two tasks names the one it could not read.
      assert.match(shown('adr-verify', [join(corpus, 'ADR-001-x', 'tasks', 'T1-a.md'), join(home, 'g.md')]),
        /could not run: ~\/a\/docs\/adr\/ADR-001-x\/tasks\/T1-a\.md — /)
      // adr-next: the record it could not read, and a tasks directory it could not list.
      const next = join(home, 'n', 'docs', 'adr')
      mkdirSync(join(next, 'ADR-001-x', 'tasks'), { recursive: true })
      writeFileSync(join(next, 'ADR-001-x.md'), record)
      writeFileSync(join(next, 'ADR-001-x', 'tasks', 'T1-a.md'), '# Task T1\n')
      lock(join(next, 'ADR-001-x.md'))
      assert.match(shown('adr-next', [join(next, 'ADR-001-x.md')]), /could not run: ~\/n\/docs\/adr\/ADR-001-x\.md — /)
      assert.match(shown('adr-next', [join(next, 'ADR-001-x', 'tasks')]), /could not run: ~\/n\/docs\/adr\/ADR-001-x\.md — /)
      chmodSync(join(next, 'ADR-001-x.md'), 0o644)
      // A task file it could not read, under a record it could.
      lock(join(next, 'ADR-001-x', 'tasks', 'T1-a.md'))
      assert.match(shown('adr-next', [join(next, 'ADR-001-x.md')]), /could not run: ~\/n\/docs\/adr\/ADR-001-x\/tasks\/T1-a\.md — /)
      chmodSync(join(next, 'ADR-001-x', 'tasks', 'T1-a.md'), 0o644)
      lock(join(next, 'ADR-001-x', 'tasks'))
      assert.match(shown('adr-next', [join(next, 'ADR-001-x.md')]), /could not run: ~\/n\/docs\/adr\/ADR-001-x\/tasks — /)
      // adr-retire-check, from a working directory that does not hold the path, and through macOS's /private/var.
      mkdirSync(join(home, 'act', 'locked'), { recursive: true })
      mkdirSync(join(home, 'arc'))
      lock(join(home, 'act', 'locked'))
      assert.match(shown('adr-retire-check', ['--adopt', join(home, 'act'), join(home, 'arc')], outside),
        /could not run: ~\/act\/locked — this directory could not be listed, so the walk under ~\/act is incomplete/)
      // arch-lint: a document outside every repository is indexed from its parent, and a directory there it could not list
      // is could-not-run beside a symbol it did not find.
      mkdirSync(join(home, 'arch', 'locked'), { recursive: true })
      writeFileSync(join(home, 'arch', 'architecture.md'), readFileSync(join(fixture, 'architecture.md'), 'utf8').replace(
        '## Dependency Contracts\n\nNone — fixture has no import graph.\n',
        '## Dependency Contracts\n\n| Rule | Check |\n|------|-------|\n| the domain layer imports no adapter | `assert_nowhere_at_all` |\n'))
      lock(join(home, 'arch', 'locked'))
      assert.match(shown('arch-lint', [join(home, 'arch', 'architecture.md')]), /could not run: ~\/arch\/locked — this directory could not be listed/)
    } finally {
      // Newest first: a path locked inside a directory locked after it cannot be reached until that directory is open.
      for (const target of unreadable.reverse()) chmodSync(target, 0o755)
      remove(outside)
    }
    // qh-check without node names its own script, under the home directory here.
    // Spawned by the interpreter's own path: with an empty PATH neither `node` nor a bare `python3` is found.
    const python = spawnSync('python3', ['-c', 'import sys; print(sys.executable)'], { encoding: 'utf8', timeout: 30_000, windowsHide: true }).stdout.trim()
    const qh = spawnSync(python, [join(bin, 'qh-check')], { cwd: home, encoding: 'utf8', timeout: 60_000, windowsHide: true,
      env: { ...spawnEnv, HOME: repoRoot, USERPROFILE: repoRoot, PATH: '' } })
    assert.match(`${qh.stderr}`, /could not run: needs `node` on PATH and ~\/plugin\/scripts\/qh-check\.mjs/, qh.stderr)
  } finally {
    chmodSync(locked, 0o600)
    remove(home)
  }
})

// ⚠ THE SWEEP THAT COVERS WHAT NO FIXTURE REACHES. The test above drives four
// gates; `arch-lint`, `spec-verify` and `postmortem-verify` each need a
// conforming document of their own kind, and every gate has refusal branches
// reached only by inputs nobody would build a fixture for. Codex review
// 2026-09-06 named exactly that gap: "five gates and special verdict branches
// are untested".
//
// So this reads the SOURCE, and it is the one place in this file that does.
// ADR-003 says a gate asserts behaviour and not shape, and that rule is about
// what a GATE may assert; here the property under test is itself syntactic —
// every line that prints a bracketed verdict must carry the identity — and no
// behavioural test can reach a branch whose fixture cannot be built. The two
// tests are complementary: this one cannot tell whether the identity is
// CORRECT, and the one above cannot tell whether it is EVERYWHERE.
test('no bracketed verdict is printed without the identity, in any branch (BACKLOG §143)', () => {
  const verdictGates = ['adr-lint', 'arch-lint', 'spec-verify', 'adr-judge',
    'postmortem-verify', 'adr-debt', 'adr-retire-check']
  const anonymous = []
  for (const gate of verdictGates) {
    const lines = readFileSync(join(bin, gate), 'utf8').split(/\r?\n/)
    lines.forEach((line, i) => {
      if (!/print\(f?"\[(?:PASS|FAIL|JUDGE|DEBT|\{status\}|\{label\})/.test(line)) return
      // A multi-line print carries the identity on its LAST fragment, so the
      // window is the whole statement. It ends where the parentheses balance —
      // ⚠ NOT at the first `")`, which the first draft of this test used and
      // which truncated `…checks only)") + f" · {gate_identity()}"` inside the
      // literal `only)"`, reporting a line that carries the identity as one that
      // does not. A sweep that cries wolf is worse than none: the next reader
      // learns to skip it.
      let depth = 0
      let statement = ''
      for (let j = i; j < lines.length && j < i + 8; j += 1) {
        statement += `${lines[j]}\n`
        for (const ch of lines[j]) {
          if (ch === '(') depth += 1
          else if (ch === ')') depth -= 1
        }
        if (depth <= 0) break
      }
      if (!/gate_identity\(\)/.test(statement)) anonymous.push(`${gate}:${i + 1}: ${line.trim()}`)
    })
  }
  assert.deepEqual(anonymous, [],
    `these verdict lines name no binary — a reader cannot tell which build judged them:\n${anonymous.join('\n')}`)
})
// gate_identity() hardcoded to a constant string.
test('a gate whose manifest is unreadable says so, and states no version (BACKLOG §143)', () => {
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-identity-unreadable-'))
  try {
    // A copy of the gate with NO plugin manifest above it: same code, no version
    // to find. Copied rather than executed in place, because the real tree has a
    // readable manifest and this case cannot otherwise be reached.
    const fakeBin = join(temp, 'bin')
    mkdirSync(fakeBin, { recursive: true })
    // lib/ beside bin/, as every install has it: since ADR-045 a gate without
    // lib/record.py exits 2 before it reaches the manifest, and that arm has its
    // own test. This one is about the manifest.
    cpSync(join(root, 'lib'), join(temp, 'lib'), { recursive: true })
    const copied = join(fakeBin, 'adr-lint')
    writeFileSync(copied, readFileSync(join(bin, 'adr-lint'), 'utf8'))

    const result = spawnSync('python3', [copied, '--version'], { cwd: temp, encoding: 'utf8', timeout: 60_000 })
    const out = `${result.stdout}${result.stderr}`
    assert.match(out, /version unreadable/, `expected the unreadable arm, got:\n${out}`)
    assert.doesNotMatch(out, /\b\d+\.\d+\.\d+\b/, `a version was stated for an unreadable manifest:\n${out}`)
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
})

// ⚠ `--help` IS THE FIRST THING ANYONE TYPES, and TEN OF ELEVEN GATES ANSWERED
// `unknown option: --help` AT EXIT 2. Reported 2026-09-07 by two outside corpora
// independently, one of which said its options were "discoverable only by
// grepping the source" (BACKLOG §160).
//
// This runs over the DIRECTORY rather than a list, so the answer cannot go stale:
// `reject_unknown_flags` is copied into six gates and the four others parse their
// own argv, and a new gate that forgets this fails here rather than shipping mute.
test('every gate answers --help, because a gate that will not explain itself is run wrong', () => {
  const failures = []
  for (const name of [...GATE_NAMES].sort()) {
    for (const flag of ['--help', '-h']) {
      const result = run(name, [flag], repoRoot)
      const said = `${result.stdout ?? ''}${result.stderr ?? ''}`
      if (result.status !== 0) failures.push(`${name} ${flag}: exit ${result.status} — ${said.split('\n')[0]}`)
      else if (said.trim().length < 100) failures.push(`${name} ${flag}: exit 0 but said ${said.trim().length} chars`)
      // Exit 0 and a usage block: an ERROR that happens to print usage is what
      // adr-judge and qh-root already did, and it is not the same thing.
      else if (/unknown option/i.test(said)) failures.push(`${name} ${flag}: printed usage but called it unknown`)
    }
  }
  assert.deepEqual(failures, [], `a gate must explain itself:\n${failures.join('\n')}`)
})

// BACKLOG §164. Three review rounds and two outside reports converged on one class:
// a gate has THREE outcomes — clean, a finding, and could-not-look — and the channel
// to its caller has two. The code is the only part of that channel a script can read,
// and nothing in this repository checked that a gate's own docstring said which codes
// it produces. `adr-next` exits 3 when everything is done, and an outside `for` loop
// over records read it as failure.
//
// ⚠ THIS CHECKS ONE DIRECTION ONLY, AND SAYS SO. A literal `sys.exit(2)` is findable;
// `sys.exit(worst)` is not, so a declared code with no literal cannot be judged
// unreachable and is NOT reported. Source ⊆ declared is what the AST can prove — a
// mirror of a parser that claims more than it can see only adds silence.
test('every exit code a gate can literally produce is declared in its own docstring', () => {
  const probe = `
import ast, json, pathlib, re, sys

def literal_codes(tree):
    codes = set()
    for n in ast.walk(tree):
        if isinstance(n, ast.Call):
            f = n.func
            named_exit = (isinstance(f, ast.Name) and f.id == 'exit') or \\
                         (isinstance(f, ast.Attribute) and f.attr == 'exit')
            if named_exit and n.args and isinstance(n.args[0], ast.Constant):
                v = n.args[0].value
                if isinstance(v, bool): codes.add(int(v))
                elif isinstance(v, int): codes.add(v)
        if isinstance(n, ast.Return) and isinstance(n.value, ast.Constant):
            v = n.value.value
            if isinstance(v, bool): codes.add(int(v))
            elif isinstance(v, int): codes.add(v)
    return codes

def declared_codes(doc):
    # The block opens with 'Exit:' or 'Exit codes:' and runs to the first blank
    # line, so a continuation line carrying another code counts.
    lines = doc.splitlines()
    for i, line in enumerate(lines):
        if re.match(r'\\s*Exit( codes)?:', line):
            block = []
            for rest in lines[i:]:
                if not rest.strip(): break
                block.append(rest)
            return set(int(m) for m in re.findall(r'(?<![\\w-])(\\d)(?![\\w-])', ' '.join(block)))
    return None

out = {}
for p in sorted(pathlib.Path(sys.argv[1]).iterdir()):
    if p.suffix == '.cmd' or p.is_dir() or '.' in p.name: continue
    tree = ast.parse(p.read_text(encoding='utf-8'))
    doc = ast.get_docstring(tree) or ''
    d = declared_codes(doc)
    out[p.name] = {'source': sorted(literal_codes(tree)), 'declared': None if d is None else sorted(d)}
print(json.dumps(out))
`
  const probed = spawnSync('python3', ['-c', probe, bin], { encoding: 'utf8', timeout: 120_000 })
  assert.equal(probed.status, 0, `the probe did not run, which is not a clean sweep: ${probed.stderr}`)
  const gates = JSON.parse(probed.stdout)
  assert.ok(Object.keys(gates).length >= 10,
    `there must be gates to judge, read ${Object.keys(gates).length}`)

  const undeclared = []
  for (const [name, { source, declared }] of Object.entries(gates)) {
    if (declared === null) {
      undeclared.push(`${name}: no \`Exit:\` block in its docstring, so its codes are ` +
        `${source.join(', ')} and nothing says so`)
      continue
    }
    const missing = source.filter(code => !declared.includes(code))
    if (missing.length) {
      undeclared.push(`${name}: exits ${missing.join(', ')} but its \`Exit:\` block ` +
        `names only ${declared.sort().join(', ')}`)
    }
  }
  assert.deepEqual(undeclared, [],
    'a caller reads the exit code, and these gates produce one they never documented:\n' +
    undeclared.join('\n'))
})

// BACKLOG §169. Reported from an outside corpus: the fence timeout was
// environment-only, so a task whose Acceptance is a full container suite needed
// `QUALITY_HARNESS_FENCE_TIMEOUT` exported by whatever launched the gate, and
// forgetting cost UNPROVEN after thirty minutes — the right failure, at the price of
// a thirty-minute discovery every time.
//
// ⚠ IN A `.mjs` TEST BECAUSE THE MUTATION CAMPAIGN SPAWNS `node --test` AND NOTHING
// ELSE. Written first in tests/gate-regressions.py, where it passed and where its
// three catalogue entries were UNPROVEN — the campaign's own check said so
// (`every catalogue entry names tests the campaign can actually spawn`). A test the
// campaign cannot run cannot back a mutant, so the mutant proves nothing.
test('fenceTimeout is read from the project config, and one it cannot use is said', () => {
  const dir = mkdtempSync(join(os.tmpdir(), 'qh-fence-timeout-'))
  try {
    // ⚠ ITS OWN GIT REPOSITORY. `config_fence_timeout` resolves the project root with
    // `git rev-parse`, so a temp directory that is not one would walk up into THIS
    // checkout and read its config (CLAUDE.md §9).
    const git = spawnSync('git', ['init', '-q', dir], { encoding: 'utf8', timeout: 60_000 })
    assert.equal(git.status, 0, `the fixture needs its own repository: ${git.stderr}`)

    const probe = `
import json, os, pathlib, sys
gate = pathlib.Path(sys.argv[1])
head = gate.read_text(encoding='utf-8').split('def main()')[0]
g = {'__name__': 'probe', '__file__': str(gate)}
exec(compile(head, str(gate), 'exec'), g)
root, config = pathlib.Path(sys.argv[2]), pathlib.Path(sys.argv[2]) / '.quality-harness.json'
out = {'default': g['FENCE_TIMEOUT_DEFAULT'], 'arms': [], 'saidTwice': None}
for text, env in json.loads(sys.argv[3]):
    config.unlink(missing_ok=True)
    if text is not None: config.write_text(text, encoding='utf-8')
    g['_fence_config_said'].clear()
    out['arms'].append([g['fence_timeout'](env=env, start=root), len(g['_fence_config_said'])])
config.write_text('not json', encoding='utf-8')
g['_fence_config_said'].clear()
g['fence_timeout'](env={}, start=root)
first = len(g['_fence_config_said'])
g['fence_timeout'](env={}, start=root)
out['saidTwice'] = [first, len(g['_fence_config_said'])]
print(json.dumps(out))
`
    const arms = [
      ['{"fenceTimeout": 3600}', {}],
      ['{"fenceTimeout": "900"}', {}],
      [null, {}],
      ['{}', {}],
      ['{"strictFrom": 12}', {}],
      ['{"fenceTimeout": 3600}', { QUALITY_HARNESS_FENCE_TIMEOUT: '7' }],
      ['{"fenceTimeout": 3600}', { QUALITY_HARNESS_FENCE_TIMEOUT: 'soon' }],
      ['{"fenceTimeout": "soon"}', {}],
      ['{"fenceTimeout": 0}', {}],
      ['{"fenceTimeout": -5}', {}],
      ['not json', {}],
    ]
    const ran = spawnSync('python3',
      ['-c', probe, join(bin, 'adr-verify'), dir, JSON.stringify(arms)],
      { encoding: 'utf8', timeout: 120_000 })
    assert.equal(ran.status, 0, `the probe did not run, which is not a clean sweep: ${ran.stderr}`)
    const { default: fallback, arms: got, saidTwice } = JSON.parse(ran.stdout)

    // The reported gap, closed — and every way of NOT declaring one, or the two
    // assertions above are a check that cannot come back clean.
    assert.deepEqual(got.slice(0, 5),
      [[3600, 0], [900, 0], [fallback, 0], [fallback, 0], [fallback, 0]],
      `declared / string / no config / no key / another key: ${JSON.stringify(got)}`)
    // ⚠ PRECEDENCE: the environment is a per-run override and the suite's own seam,
    // so it beats the project's standing answer — a config that could beat it would
    // make the suite's timing depend on the checkout it happens to run in. An
    // UNUSABLE variable falls through TO THE CONFIG, not past it to the default.
    assert.deepEqual(got.slice(5, 7), [[7, 0], [3600, 0]], JSON.stringify(got))
    // ⚠ AND A CONFIG IT CANNOT USE IS SAID. A malformed value that quietly restored
    // the default would be the hang this bound exists to prevent, wearing a clean run.
    for (const [seconds, said] of got.slice(7)) {
      assert.equal(seconds, fallback)
      assert.equal(said, 1, 'an unusable config must be reported, not silently defaulted')
    }
    // Said ONCE per process: fence_timeout() is called from inside the very message
    // strings that report a timeout, so an unguarded note would repeat at each mention.
    assert.deepEqual(saidTwice, [1, 1], `the note must not repeat: ${JSON.stringify(saidTwice)}`)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})
