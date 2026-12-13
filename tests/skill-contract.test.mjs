// Wave 4a of docs/TEST-PLAN.md — the contract between what the skills TELL a
// model to run and what the gates actually accept.
//
// Every defect this session found had the same shape: a document says X and the
// code does Y, and nothing compares them. The skills are 15,698 words of
// instructions naming gate commands, flags, slash commands and template paths.
// Nothing checked that any of them still resolve.
//
// This is a ratchet, not a bug hunt — everything resolves today. It fails when a
// flag is renamed, a gate is dropped, or a skill starts instructing an
// invocation the gate refuses.
//
// NOT covered here: whether a skill's instructions produce good behaviour. That
// needs `claude plugin eval`, which is in early access and unavailable, and
// authoring graders that cannot be run is the failure this project keeps fixing.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { cpSync, existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import { delimiter, dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

const testDir = dirname(fileURLToPath(import.meta.url))
const repoRoot = resolve(testDir, '..')
const root = join(repoRoot, 'plugin')
const bin = join(root, 'bin')
// Extensionless only: a bin/*.cmd is a Windows shim for a gate, not a gate.
const gates = readdirSync(bin).filter(name => !name.includes('.'))
const skills = readdirSync(join(root, 'skills'))
const env = { ...process.env, PATH: `${bin}${delimiter}${process.env.PATH ?? ''}` }

test('the observer probe records changed state and prioritizes unstable controls', () => {
  const script = `
import runpy, sys
compare = runpy.run_path(sys.argv[1])["compare_observer"]
fresh = lambda: [1, 2]
assert compare(fresh, lambda x: x.pop(0), tuple) == ("changed", (1, 2), (2,), (1, 2))
assert compare(fresh, lambda x: x[0], tuple) == ("preserved", (1, 2), (1, 2), (1, 2))
subjects = iter(([1], [2], [3]))
assert compare(lambda: next(subjects), tuple, tuple) == ("unstable", (1,), (2,), (3,))
try:
    compare(fresh, lambda x: x[3], tuple)
except IndexError:
    pass
else:
    raise AssertionError("an observer error must propagate")
`
  const run = spawnSync('python3', ['-IB', '-c', script, join(repoRoot, 'docs', 'research', '2026-12-05-observer', 'observer_check.py')], {
    encoding: 'utf8', timeout: 30000,
  })
  assert.equal(run.status, 0, run.stderr || run.error?.message)
})

test('the installed Go observer probe preserves the control order and detects a changed subject', t => {
  const skill = readFileSync(join(root, 'skills', 'mutation-audit', 'SKILL.md'), 'utf8')
  const probe = skill.match(/```go\n(func compareObserver[\s\S]*?\n\})\n```/)
  assert.ok(probe)
  const tmp = mkdtempSync(join(os.tmpdir(), 'qh observer '))
  t.after(() => rmSync(tmp, { recursive: true, force: true }))
  const file = join(tmp, 'observer.go')
  writeFileSync(file, `package main
${probe[1]}
func main() {
    fresh := func() *int { return new(int) }
    write := func(v *int) { *v = 1 }
    read := func(v *int) int { return *v }
    if verdict, a, b, c := compareObserver(fresh, write, read); verdict != "changed" || a != 0 || b != 1 || c != 0 { panic(verdict) }
    if verdict, _, _, _ := compareObserver(fresh, func(*int) {}, read); verdict != "preserved" { panic(verdict) }
    n := 0
    changing := func() *int { n++; v := n; return &v }
    if verdict, _, _, _ := compareObserver(changing, func(*int) {}, read); verdict != "unstable" { panic(verdict) }
}
`)
  const run = spawnSync('go', ['run', file], { cwd: tmp, encoding: 'utf8', timeout: 120_000, windowsHide: true })
  assert.equal(run.status, 0, run.stderr || run.error?.message)
})

/**
 * Lines as a reader means them, not as the file wraps them.
 *
 * A code span may wrap: `adr-verify --mutant <file> --from --to\n--why` is one
 * instruction across two lines. Joining only lines that end mid-span keeps a
 * fenced block's commands on their own lines, where each really is separate —
 * and stops a window from running past a line end into unrelated text. Joining
 * the whole file instead attributed `git diff --summary`, three lines away, to
 * adr-debt.
 */
export function logicalLines(text) {
  const out = []
  let fence = false
  let pending = null
  const odd = line => ((line.match(/`/g) ?? []).length % 2) === 1
  for (const raw of text.split('\n')) {
    if (/^\s*```/.test(raw)) { fence = !fence; out.push(raw); continue }
    if (pending !== null) {
      const joined = `${pending} ${raw.trim()}`
      if (!fence && odd(joined)) { pending = joined; continue }
      pending = null
      out.push(joined)
      continue
    }
    if (!fence && odd(raw)) { pending = raw.trim(); continue }
    out.push(raw)
  }
  if (pending !== null) out.push(pending)
  return out
}

// Flags a skill names alongside exactly one gate, attributed to that gate. The
// window stops at the end of the code span or sentence, so a later unrelated
// command on the same line is not swept in.
function flagsNamedBySkills() {
  const found = new Map()
  for (const skill of skills) {
    const text = readFileSync(join(root, 'skills', skill, 'SKILL.md'), 'utf8')
    for (const line of logicalLines(text)) {
      for (const gate of gates) {
        for (const m of line.matchAll(new RegExp(`\\b${gate}\\b`, 'g'))) {
          const tail = line.slice(m.index + gate.length).split(/`|\. |, |;/)[0]
          for (const flag of tail.match(/--[a-z][a-z-]*/g) ?? []) {
            const key = `${gate} ${flag}`
            if (!found.has(key)) found.set(key, new Set())
            found.get(key).add(skill)
          }
        }
      }
    }
  }
  return found
}

test('every gate flag a skill instructs is a flag that gate declares', () => {
  // What this proves and what it does not. It catches a skill naming a flag the
  // gate has no notion of — an invented or stale instruction. It does NOT prove
  // the gate still PARSES the flag: `--why` survived being renamed at its parse
  // site because the string still appeared in an error message. The gate-side
  // direction is covered by the invocation table below, which runs the thing and
  // pins what comes back.
  const named = flagsNamedBySkills()
  assert.ok(named.size >= 8, `attribution found only ${named.size} flags — the parser broke`)

  for (const [key, users] of named) {
    const [gate, flag] = key.split(' ')
    const source = readFileSync(join(bin, gate), 'utf8')
    assert.ok(source.includes(flag),
      `${[...users].join(', ')} instruct \`${gate} ${flag}\`, but ${gate} declares no such flag`)
  }
})

test('a wrapped instruction is read as one instruction, and a neighbouring one is not', () => {
  // Both halves matter. Without joining, `adr-verify … --from --to` reads as an
  // invocation missing --why and the suite reports a defect that is not there —
  // a false alarm on a shared gate is how the gate gets switched off. Without
  // the line bound, a window runs into the next command and attributes its flags
  // to the wrong tool.
  const wrapped = logicalLines('run `adr-verify <t.md> --mutant <f> --from <a> --to <b>\n--why <c>` now.')
  assert.equal(wrapped.length, 1)
  assert.match(wrapped[0], /--from <a> --to <b> --why <c>/)

  const separate = logicalLines('```bash\nadr-debt docs/adr\ngit diff --summary\n```')
  assert.ok(separate.some(line => line.trim() === 'adr-debt docs/adr'))
  assert.ok(separate.some(line => line.trim() === 'git diff --summary'))
})

const temps = []
function corpus() {
  const temp = mkdtempSync(join(os.tmpdir(), 'quality-harness-contract-'))
  temps.push(temp)
  const copy = join(temp, 'ok')
  cpSync(join(testDir, 'fixtures', 'ok'), copy, { recursive: true })
  return copy
}
test.after(() => {
  for (const temp of temps) rmSync(temp, { recursive: true, force: true })
})

function runGate(args, cwd) {
  const [command, ...rest] = args
  const [file, argv] = process.platform === 'win32'
    ? ['python3', [join(bin, command), ...rest]]
    : [command, rest]
  return spawnSync(file, argv, { cwd, env, encoding: 'utf8', timeout: 60_000 })
}

// Each entry pins the exit code the invocation actually reaches, not a pattern
// in its output. Matching on error text does not work here: these gates parse
// argv by hand, so an unrecognized flag does not announce itself — its VALUE
// falls through to the positionals and the gate reports something ordinary. With
// `--why` unparsed, adr-verify says `task file not found: probe`, which no
// usage-error regex catches but which a pinned exit code does.

// Every multi-flag invocation the skills document, instantiated against the
// fixture corpus. The test below refuses to let a new one be added to a SKILL.md
// without a runnable entry here — a documented invocation nobody has ever run is
// the same claim-without-evidence the gates themselves reject.
const INVOCATIONS = [
  // 1: the mutant survives — nothing reads unused.py, so the fence cannot notice
  // it. A survived mutant is a finding, and a finding is a real verdict.
  { shape: 'adr-verify --mutant --from --to --why', exit: 1,
    build: dir => ({ cwd: dir, args: ['adr-verify', 'tasks/T1-fixture.md', '--cwd', '.',
      '--mutant', 'unused.py', '--from', 'X = 1', '--to', 'X = 2', '--why', 'probe'] }) },
  // A declared generated output joins the same restore transaction. The
  // behavioural evidence-chain test proves the bytes roll back; this contract
  // fixture proves the shipped multi-flag command remains runnable.
  { shape: 'adr-verify --mutant --also-restore', exit: 1,
    build: dir => ({ cwd: dir, args: ['adr-verify', 'tasks/T1-fixture.md', '--cwd', '.',
      '--mutant', 'unused.py', '--also-restore', 'generated.py',
      '--from', 'X = 1', '--to', 'X = 2', '--why', 'probe'] }) },
  // The human mutation lane. It runs NOTHING, so unlike --mutant above it exits 0
  // on a well-formed report: the exit code says the row was written, not that a
  // fence passed. `X = 1` occurs exactly once in the fixture, which is what the
  // uniqueness refusal requires.
  { shape: 'adr-verify --human-mutant --from --to', exit: 0,
    build: dir => ({ cwd: dir, args: ['adr-verify', 'tasks/T1-fixture.md', '--cwd', '.',
      '--human-mutant', 'unused.py', '--from', 'X = 1', '--to', 'X = 2',
      '--test', 'test_probe', '--test-exit', '1',
      '--why', 'the fence has an integration clause this checkout cannot reach'] }) },
  { shape: 'adr-verify --human', exit: 0,
    build: dir => ({ cwd: dir, args: ['adr-verify', 'tasks/T1-fixture.md', '--human', 'Zy observed it'] }) },
  { shape: 'adr-retire-check --adopt', exit: 0,
    build: dir => ({ cwd: dir, args: ['adr-retire-check', '--adopt', 'adr', 'adr-archive'] }) },
  { shape: 'spec-verify --spec --repo', exit: 0,
    build: dir => ({ cwd: dir, args: ['spec-verify', '--spec', '--repo', dir, 'spec-selftest.md'] }) },
  // --all changes the OUTPUT, not the exit code: without it adr-next prints the
  // single next task and still exits 0, so a pinned code alone cannot tell
  // whether the flag was parsed. Where a flag's whole effect is what it prints,
  // that is what has to be asserted.
  { shape: 'adr-next --all', exit: 0, output: /^(?:READY|done|blocked)\s+T\d+/m,
    build: dir => ({ cwd: dir, args: ['adr-next', 'tasks', '--all'] }) },
]

test('every multi-flag invocation the skills document actually runs', () => {
  for (const { shape, build, exit: expected, output } of INVOCATIONS) {
    const dir = corpus()
    // The mutant row needs a file nothing reads, so the fence's verdict is about
    // the mutant rather than about the corpus.
    writeFileSync(join(dir, 'unused.py'), 'X = 1\n')
    writeFileSync(join(dir, 'tasks', 'T1-fixture.md'),
      `${readFileSync(join(dir, 'tasks', 'T1-fixture.md'), 'utf8').trimEnd()}\n\n## Mutation Log\n`)

    const { cwd, args } = build(dir)
    const result = runGate(args, cwd)
    assert.equal(result.status, expected,
      `${shape} is documented but the gate did not reach its verdict\n$ ${args.join(' ')}\n${result.stdout}${result.stderr}`)
    if (output) {
      assert.match(result.stdout, output,
        `${shape} ran, but produced nothing only that flag produces\n${result.stdout}`)
    }
  }
})

test('a documented invocation with two or more flags has a runnable instantiation', () => {
  // The guard on the table above. Without it a skill could start instructing a
  // new flag combination and nothing would ever run it — which is exactly the
  // state every gate in this repo was in before docs/TEST-PLAN.md.
  const covered = new Set(INVOCATIONS.map(entry => entry.shape))
  for (const skill of skills) {
    const text = readFileSync(join(root, 'skills', skill, 'SKILL.md'), 'utf8')
    for (const line of logicalLines(text)) {
      for (const gate of gates) {
        for (const m of line.matchAll(new RegExp(`\\b${gate}\\b`, 'g'))) {
          const tail = line.slice(m.index + gate.length).split(/`|\. |, |;/)[0]
          const flags = tail.match(/--[a-z][a-z-]*/g) ?? []
          if (flags.length < 2) continue
          const shape = `${gate} ${flags.join(' ')}`
          assert.ok(covered.has(shape),
            `${skill} documents \`${shape}\` and INVOCATIONS has no entry that runs it`)
        }
      }
    }
  }
})

test('no skill recommends a shape the evidence chain cannot cover', () => {
  // adr-write used to say "≤3 tasks: inline numbered list inside the ADR. No
  // `tasks/` directory." adr-verify writes its Verification Log and Mutation Log
  // into a TASK FILE, so inline tasks have nowhere for tool-written evidence to
  // land, and adr-lint runs ADR-level checks only without a tasks directory.
  // The plugin's own guidance routed small work around its own guarantee.
  const adrWrite = readFileSync(join(root, 'skills', 'adr-write', 'SKILL.md'), 'utf8')
  assert.doesNotMatch(adrWrite, /No `tasks\/` directory/,
    'adr-write must not recommend an ADR shape adr-verify cannot write evidence into')
  // Decision of the lanes change: a small change is ONE task file under `tasks/` (no index README); the evidence shape is unchanged.
  assert.match(adrWrite, /Small change \(one task\)\*\*: one task file under `tasks\/`/)
})

test('every command and template a skill points at resolves', () => {
  for (const skill of skills) {
    const text = readFileSync(join(root, 'skills', skill, 'SKILL.md'), 'utf8')

    // Slash commands resolve to a skill OR a workflow — the lifecycle stages are
    // skills, and consensus/quality-cycle/review-ring are workflows. The
    // asymmetry is real; a check that assumed one root would fail on the other.
    for (const m of text.matchAll(/\/quality-harness:([a-z-]+)/g)) {
      const name = m[1]
      const isSkill = existsSync(join(root, 'skills', name, 'SKILL.md'))
      const isWorkflow = existsSync(join(root, 'workflows', `${name}.js`))
      assert.ok(isSkill || isWorkflow,
        `${skill} points at /quality-harness:${name}, which is neither a skill nor a workflow`)
    }

    // Only templates/ is asserted. A skill also names paths like
    // docs/architecture.md and docs/postmortems/<filename> — those belong to the
    // PROJECT the plugin is used on, not to this repository, and asserting them
    // here would fail for a correct instruction.
    for (const m of text.matchAll(/templates\/[a-z-]+\.md/g)) {
      assert.ok(existsSync(join(root, m[0])), `${skill} points at ${m[0]}, which does not exist`)
    }

    for (const gate of text.match(/\b(?:adr|spec|arch|postmortem)-[a-z-]+\b/g) ?? []) {
      if (!gate.match(/^(adr-lint|adr-verify|adr-next|adr-debt|adr-retire-check|spec-verify|arch-lint|postmortem-verify)$/)) continue
      assert.ok(gates.includes(gate), `${skill} names the gate ${gate}, which is not bundled`)
    }
  }
})

test('no skill tells the agent to stop on a gate verdict', () => {
  // The harness advises; so must its instructions. On 2026-08-26 the hooks were
  // made advisory-only and the skills were not, so adr-execute still opened with
  // "Verify before starting; stop and ask if any fail" and "Do not proceed on a
  // failing lint" — a block one layer up from the one that had just been removed.
  // Confirmed: "we opted FULL in with guided instructions for an AI agent."
  //
  // A gate's finding is information. The agent fixes what is real, and says
  // plainly what stands and why. What it must never do is halt with the verdict
  // as the reason.
  const halts = [
    /stop and ask if any fail/i,
    /do not proceed on a failing/i,
    /exit 0 required/i,
    /^#+\s*Hard Gates/im,
    /\bRefuse a candidate\b/,
  ]
  for (const skill of skills) {
    const file = join(root, 'skills', skill, 'SKILL.md')
    if (!existsSync(file)) continue
    const text = readFileSync(file, 'utf8')
    for (const halt of halts) {
      assert.doesNotMatch(text, halt, `${skill}: ${halt}`)
    }
  }

  // And the guidance that replaced them still names the gate — dropping the
  // instruction to RUN it would be the opposite failure: silence instead of a
  // block, which is the one the owner called worse than having no plugin.
  const execute = readFileSync(join(root, 'skills', 'adr-execute', 'SKILL.md'), 'utf8')
  // The lanes change: adr-lint is run once, in the READY lane, so the sentence is lower-case after "READY lane, once, ...:".
  assert.match(execute, /run `adr-lint <adr\.md>` and paste the run/)
  assert.match(execute, /name which finding and why it does not apply/)
  const arch = readFileSync(join(root, 'skills', 'arch-write', 'SKILL.md'), 'utf8')
  // The lanes change: arch-lint runs once ("Run `arch-lint ...` once and paste the run").
  assert.match(arch, /Run `arch-lint <architecture\.md>` (?:once )?and paste the run/)
  const post = readFileSync(join(root, 'skills', 'postmortem', 'SKILL.md'), 'utf8')
  assert.match(post, /Run `postmortem-verify [^`]+` and paste the run/)
  const spec = readFileSync(join(root, 'skills', 'spec-write', 'SKILL.md'), 'utf8')
  assert.match(spec, /paste both/)
})

test('the record skills audit the class, not the instance', () => {
  // Asked for on 2026-08-27, and earned the same day: the same defect was fixed
  // four times as if it were new — four mutation entries went STALE one at a
  // time from one refactor, a forbidden path literal was fixed in three files
  // across three commits, and an early exit that skipped recovery was fixed as a
  // single instance while the class of early exits went unaudited and bit again.
  //
  // The rule is only worth writing down if it survives an edit that deletes it,
  // and prose nothing asserts is exactly what mutation 135 proved does not.
  for (const skill of ['adr-write', 'spec-write', 'adr-execute', 'adr-retire']) {
    const text = readFileSync(join(root, 'skills', skill, 'SKILL.md'), 'utf8')
    assert.match(text, /^## Audit the class, not the instance$/m,
      `${skill}: the rule must be a section an agent can find, not a buried sentence`)

    const section = text.split(/^## Audit the class, not the instance$/m)[1].split(/^## /m)[0]
    // A slogan is not a procedure. Each one has to say to ENUMERATE, and to do it
    // with something repeatable — recall is what produced the four separate
    // fixes. `grep`, a glob, a named script: something the next reader can re-run.
    assert.match(section, /\benumerate\b/i, `${skill}: the rule must say to enumerate the class`)
    assert.match(section, /\b(command|grep|glob|query|adr-state|adr-context)\b/i,
      `${skill}: enumeration must name a repeatable means, not memory`)
    // And the half everyone drops: what you leave out is part of the decision.
    assert.match(section, /(deliberately leave out|leave for later|keep active|second Fact|new tasks)/i,
      `${skill}: the rule must say what to do with members left out`)
  }
})

test('a skill that names the plugin root says how to resolve it without one', () => {
  // `${CLAUDE_PLUGIN_ROOT}` is substituted in a skill body only when the skill is
  // loaded AS PART OF A PLUGIN. Claude Code also serves these skills under their
  // bare names from the user's personal skills directory, and a personal skill is
  // not a plugin — the placeholder stays literal there.
  //
  // It went unnoticed because the bare-name copies predated the plugin and wrote
  // home paths instead. Linking those copies to the plugin's own skills on
  // 2026-08-27 pointed sixteen instructions across eight skills at a placeholder
  // nothing would substitute: six templates and five scripts, each resolving to
  // nothing at the moment the skill told someone to read it.
  for (const skill of skills) {
    const text = readFileSync(join(root, 'skills', skill, 'SKILL.md'), 'utf8')
    if (!text.includes('${CLAUDE_PLUGIN_ROOT}')) continue
    assert.match(text, /Resolving `\$\{CLAUDE_PLUGIN_ROOT\}`/,
      `${skill}: names the plugin root but never says what to do when it is not substituted`)
    assert.match(text, /`qh-root`/,
      `${skill}: the way out has to be a command, not an instruction to go and look`)
    // Before anything that uses it, or the reader hits the broken path first.
    const note = text.indexOf('Resolving `${CLAUDE_PLUGIN_ROOT}`')
    const firstUse = text.indexOf('${CLAUDE_PLUGIN_ROOT}/')
    assert.ok(firstUse === -1 || note < firstUse,
      `${skill}: the resolution note must come before the first path that needs it`)
  }
})

test('mutation-audit tells the reader to break the control, not the code it guards', () => {
  // Reported 2026-08-27 from a real audit: the three most serious findings were
  // all controls that existed and refused nobody — an admin panel whose docblock
  // claimed it was restricted, a suite green against SQLite while four documents
  // said PostgreSQL, a container reporting healthy while every page returned 500.
  // The catalogue in this skill had eight classes and none of them was that one,
  // because every class it listed was a shape in code or in a document.
  //
  // Asserted rather than merely written, for the reason the section itself gives:
  // prose nothing asserts survives its own deletion. Both catalogue entries for
  // this section reported GREEN the first time they ran.
  const text = readFileSync(join(root, 'skills', 'mutation-audit', 'SKILL.md'), 'utf8')

  assert.match(text, /^## The control is the thing to break, not the code it guards$/m,
    'the rule must be a section an agent can find, not a buried sentence')
  const section = text.split(/^## The control is the thing to break, not the code it guards$/m)[1]
    .split(/^## /m)[0]

  // The instinct is to mutate the guarded thing; the section exists to invert it.
  assert.match(section, /\bcontrol\b[\s\S]*\btarget\b|\bbreak it\b/i,
    'the section must say the control is what gets broken')
  // Named instances, not an abstraction — an authorization check, a healthcheck
  // and an engine binding are what make the class recognisable in the wild.
  for (const instance of [/authoriz/i, /healthcheck/i, /SQLite|engine/i]) {
    assert.match(section, instance, `the section must name a concrete control: ${instance}`)
  }
  // And the half a reader would otherwise miss: a success signal is a control.
  assert.match(section, /exit code|success signal/i,
    'a swallowed exit code is the same class and has to be named as one')

  // The catalogue list has to carry it too, or a reader scanning classes misses it.
  const classes = text.split(/^## What is worth a catalogue entry$/m)[1].split(/^## /m)[0]
  assert.match(classes, /refuses nobody/i, 'the class list must include the control that gates nothing')
  assert.match(classes, /success signal not gated/i, 'and the ungated success signal')
})

test('mutation-audit says which gates earn their place, and names the counterexample', () => {
  // ADR-003 T1. The skill measured what a suite detects and said nothing about
  // the question upstream of it — what deserves a gate — which is where the
  // cyclomatic-complexity proposal that prompted ADR-003 would have landed.
  const text = readFileSync(join(root, 'skills', 'mutation-audit', 'SKILL.md'), 'utf8')
  assert.match(text, /^## Choosing what to gate at all$/m,
    'the rule must be a section an agent can find')
  const section = text.split(/^## Choosing what to gate at all$/m)[1].split(/^## /m)[0]
  // Normalised, because the rule is a blockquote and wraps: matching the raw
  // text would fail the moment someone reflowed the paragraph, which is a test
  // asserting a line width rather than a rule.
  const flat = section.replace(/\n\s*>?\s*/g, ' ')

  // The rule itself, in the owner's words — the record quotes it verbatim.
  assert.match(flat, /a deleted line breaks/,
    'the section must carry the rule, not a paraphrase of it')
  // Qualifying shapes, so a reader can recognise one rather than re-derive it.
  assert.match(flat, /killed mutant|doclint|cannot drift/i,
    'the section must name gates that qualify')
  // And the counterexample, WITH its measurement — an unmeasured warning is the
  // prose this repository keeps proving is inert.
  assert.match(flat, /complexity/i, 'the counterexample people reach for must be named')
  assert.match(flat, /\b(four runs of five|4\/5|inert)\b/i,
    'the counterexample must carry the measurement that settled it')
  assert.match(flat, /conversation trigger/i,
    'and where the same number does earn its place')
})

// ADR-013 T3. The template and the execute skill must AGREE about when the human
// mutation lane applies — and neither may offer it as a general alternative to
// `--mutant`, because the whole point of --mutant is that a tool made the edit,
// ran the fence and read the exit code.
test('the template and the execute skill agree about the human mutation lane', () => {
  const template = readFileSync(join(root, 'templates', 'task-template.md'), 'utf8')
  const skill = readFileSync(join(root, 'skills', 'adr-execute', 'SKILL.md'), 'utf8')

  for (const [name, text] of [['task-template.md', template], ['adr-execute/SKILL.md', skill]]) {
    assert.ok(text.includes('--human-mutant'),
      `${name} must name the flag, or an author in the blocked case never finds it`)
    // The CONDITION, in the words the gate uses. "cannot run" would read as
    // "fails to start", which excludes the case the record was written from: a
    // fence that starts fine and has one clause that cannot complete.
    assert.ok(/cannot run to completion/i.test(text),
      `${name} must state the condition as "cannot run to completion"`)
    // BACKLOG §80. The line above asserts the phrase appears ANYWHERE, and a
    // SURVIVED mutation during ADR-013 T3 showed what that misses: the phrase
    // occurs twice in the template, so rewriting the HEADING to "WHEN THE FENCE
    // IS INCONVENIENT" left the definition below still satisfying it. The
    // document was then internally CONTRADICTORY — the heading invited the
    // inconvenient case, the prose two lines down excluded it — and green.
    //
    // The two occurrences are not duplicates: one INVITES the lane and one
    // CONSTRAINS it, and a reader who sees only the first gets the wrong rule.
    // So assert each role, which is what makes a contradiction impossible rather
    // than merely unlikely. Not "the string appears N times" — that is the same
    // ceiling with a counter on it — and not grading meaning, which §80 rightly
    // says needs graders that can run.
    assert.ok(/(WHEN THE FENCE|If the Acceptance fence) CANNOT RUN TO COMPLETION/i.test(text),
      `${name} must INVITE the lane in a heading an author reads, naming the condition`)
    // Matched on the ROLE, not the wording: the constraint is "merely slow or
    // inconvenient does NOT qualify", and the two documents say that in different
    // words ("It does not mean slow, or awkward, or needing docker" in the
    // template; "not a fence that is merely slow or needs docker" in the skill).
    // Pinning either phrasing would be the ratchet-against-renames §80 warns is
    // mistaken for a check on meaning.
    assert.ok(/(?:not|does not mean)[^.]{0,80}\b(?:slow|awkward|inconvenient)\b/i.test(text),
      `${name} must CONSTRAIN the lane where it is defined — the half that stops `
      + '"merely inconvenient" being read into it')
    // The ceiling. The lane records a kill; it does not unlock `done`. Stated in
    // both places because an author who reads only one must not infer otherwise.
    assert.ok(/does not (?:make|satisfy|unlock)|raises the floor/i.test(text),
      `${name} must say the lane does not unlock \`done\``)
    // And it must not be offered as a general escape from --mutant.
    assert.ok(!/instead of `?--mutant`?|alternative to `?--mutant`?/i.test(text),
      `${name} must not offer the human lane as a general alternative to --mutant`)
  }

  // The claim both documents make about the gate has to be TRUE. A template that
  // promises more than the checks deliver is the "list kept beside the truth"
  // this corpus exists to refuse — so assert it against adr-lint's source, not
  // against the prose.
  const lint = readFileSync(join(bin, 'adr-lint'), 'utf8')
  assert.ok(/MLOG_DIGEST_RE/.test(lint),
    'the done gate must still be the digest-bound one the documents describe')
})

// ADR-014 T3. The status legend an author reads must BE the vocabulary the gate
// acts on. It was not: the shipped legend advertised `running` and `failed`,
// which KNOWN_TASK_STATUS has never contained, so a task written by following the
// template was reported as carrying a status the checks skipped. A template that
// promises a rule the gates do not implement is the "list kept beside the truth"
// this corpus exists to refuse — and this is that list, in the template itself.
test('the task README legend lists exactly the statuses the gate acts on', () => {
  const legend = readFileSync(join(root, 'templates', 'tasks-readme-template.md'), 'utf8')
  const lint = readFileSync(join(bin, 'adr-lint'), 'utf8')

  const declared = /KNOWN_TASK_STATUS = \{([^}]*)\}/.exec(lint)
  assert.ok(declared, 'adr-lint must declare KNOWN_TASK_STATUS')
  const vocabulary = [...declared[1].matchAll(/"([a-z]+)"/g)].map(m => m[1]).sort()

  const line = legend.split('\n').find(l => l.startsWith('Status:'))
  assert.ok(line, 'the legend must have a Status: line')
  const advertised = [...line.matchAll(/`([a-z]+)`/g)].map(m => m[1]).sort()

  assert.deepEqual(advertised, vocabulary,
    `the legend and the gate must name the same statuses — legend ${advertised.join()}, `
    + `gate ${vocabulary.join()}`)
})

test('the authoring skills teach a batched form, and it stays runnable', () => {
  // BACKLOG §108, reported by a user running the lifecycle on their own project:
  // the ADR stage takes a very long time. Measured, the six pre-draft commands
  // cost 1.87s serial and 1.34s chained — the compute is NOT the cost. What
  // costs is that the skill listed them as separate STEPS, and each step is a
  // model turn. The reporter's own agent discovered the batched form mid-task,
  // after being corrected, which is the tell that it was missing from the
  // instructions rather than from the reader.
  //
  // ASSERTED AS A ROLE, not as wording (BACKLOG §80): the skill must carry a
  // runnable example that puts more than one of these commands in a single
  // invocation. Rewording the paragraph must stay free; deleting the example
  // must not.
  const fenced = text => [...text.matchAll(/```bash\n([\s\S]*?)```/g)].map(m => m[1])
  for (const [name, commands] of [
    ['adr-write', ['adr-state.mjs', 'adr-context.mjs', 'adr-debt', 'adr-template.md']],
    ['adr-execute', ['adr-verify']],
  ]) {
    const skill = readFileSync(join(root, 'skills', name, 'SKILL.md'), 'utf8')
    const batched = fenced(skill).filter(block =>
      /\\\\\n|&&|;\s*\n|\$\{?[A-Z]/.test(block)
      && commands.filter(c => block.includes(c)).length >= 1)
    assert.ok(batched.length > 0,
      `${name}/SKILL.md must show a runnable chained form — an agent that has to `
      + 'discover batching mid-task is being taught by the task, not by the skill')
  }

  // ...and the one thing that must NOT be taught as chainable. Seeing a test fail
  // is an observation, and a chain that runs red-then-green hides the only step
  // the Red phase exists for.
  const execute = readFileSync(join(root, 'skills', 'adr-execute', 'SKILL.md'), 'utf8')
  assert.match(execute, /Red step is NOT part of that chain|not chain[^.]{0,40}\bRed\b/i,
    'adr-execute must exclude the Red step from any chaining advice')
  assert.match(execute, /chain a commit|commit[^.]{0,60}exit status|sails/i,
    'adr-execute must warn that chaining a commit onto a check hides a red gate')
})

test('installed skills share the retry policy and reference material without relying on maintainer docs', () => {
  const skill = name => readFileSync(join(root, 'skills', name, 'SKILL.md'), 'utf8')
  const policy = skill('quality-policy')
  assert.match(policy, /^## Retry limits$/m)
  for (const name of ['work', 'adr-execute', 'execution', 'review']) {
    const text = skill(name)
    assert.match(text, /quality-policy\/SKILL\.md#retry-limits/, name)
    assert.doesNotMatch(text, /(?:[34]|two|three|four) (?:loops?|rounds?|times per task|evidence-backed attempts)\b/i, name)
  }
  for (const name of skills) {
    const text = skill(name)
    assert.doesNotMatch(text, /BACKLOG(?:\.md)?\s+§|python3\s+\S*adr-verify\b|\bfrom a personal skills directory/i, name)
    for (const [, target] of text.matchAll(/\]\(((?:\.\.\/|\.\/)?[^\s():#]+\.md)(?:#[^)]+)?\)/g)) {
      if (!target.includes('references/') && !target.endsWith('/SKILL.md')) continue
      assert.ok(existsSync(join(root, 'skills', name, target)), name + ' points to a missing reference ' + target)
    }
  }
  for (const name of ['adr-write', 'adr-execute', 'adr-retire', 'spec-write']) {
    assert.match(skill(name), /quality-policy\/SKILL\.md#class-audit/, name)
  }
  for (const name of ['codex-advise', 'codex-review']) {
    assert.match(skill(name), /quality-policy\/SKILL\.md#codex-effort/, name)
  }
  assert.match(skill('adr-execute'), /references\/project-settings\.md/)
  assert.doesNotMatch(skill('adr-execute'), /"strictFrom":|"fenceTimeout":/)
})
