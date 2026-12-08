// Every tracked path checks out on Windows: a name Windows cannot hold stops
// `git clone` with exit 128 during checkout, before a single test runs, so nothing else reports it.
//
// Windows refuses, in any component of a path: a name ending in a dot or a space (the 3.8.13 Windows
// job: Git for Windows could not even stage `T1-a.md.`; tests/trailing-dot-task.test.mjs), a reserved
// device name with or without an extension (CON, PRN, AUX, NUL, COM1-9, LPT1-9, any case), and the
// characters < > : " | ? *. A path that is too long is tests/path-length.test.mjs's.
// A fixture that needs such a name tracks it under a safe one and makes the real name in a temporary
// directory where the filesystem keeps it: docs/port/golden/compare.sh turns `<name>trailing-dot` into `<name>`.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { dirname, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const RESERVED = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])$/i

/** Each path Windows cannot check out, as `{ file, reason }`, in the order given. */
function unclonable(paths) {
  const found = []
  for (const file of paths) {
    for (const part of file.split('/')) {
      const reason = /[. ]$/.test(part) ? 'ends in a dot or a space'
        : RESERVED.test(part.split('.')[0].trimEnd()) ? 'is a reserved device name'
          : /[<>:"|?*]/.test(part) ? 'holds one of < > : " | ? *'
            : ''
      if (reason) { found.push({ file, reason }); break }
    }
  }
  return found
}

// Tracked, plus what is about to be added (CLAUDE.md §8): never what happens to be on this disk.
function listed() {
  const run = spawnSync('git', ['-c', 'core.quotePath=false', 'ls-files', '--cached', '--others', '--exclude-standard', '-z'],
    { cwd: repoRoot, encoding: 'utf8', timeout: 60_000, windowsHide: true })
  assert.equal(run.status, 0, run.stderr)
  return [...new Set(run.stdout.split('\0').filter(Boolean))]
}

test('every tracked path has a name Windows can check out', () => {
  const paths = listed()
  assert.ok(paths.length > 100, `git listed ${paths.length} paths, which is not this repository`)
  assert.deepEqual(unclonable(paths), [],
    'rename these; a fixture that needs the name makes it in a temporary directory where the filesystem keeps it:')
})

test('each name Windows refuses is named, and its safe neighbour is not', () => {
  const dirty = ['d/ADR-001-a.md.', 'd/x.md ', 'trail./x.md', 'd/CON', 'd/nul.txt', 'd/Com1.tar.gz', 'd/lpt9',
    'd/a:b.md', 'd/a<b', 'd/a>b', 'd/a"b', 'd/a|b', 'd/a?b', 'd/a*b']
  const clean = ['d/ADR-001-a.md', 'd/ADR-001-a.md.trailing-dot', 'd/.gitignore', 'd/console.md', 'd/nullable.js',
    'd/com10.md', 'd/lpt10', 'd/con-x.md', 'd/a b.md']
  assert.deepEqual(unclonable([...dirty, ...clean]).map(entry => entry.file), dirty)
  assert.deepEqual(unclonable(clean), [])
  assert.deepEqual(unclonable(['d/ADR-001-a.md.', 'd/aux.md', 'd/a:b']).map(entry => entry.reason),
    ['ends in a dot or a space', 'is a reserved device name', 'holds one of < > : " | ? *'])
})
