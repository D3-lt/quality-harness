import { after } from 'node:test'

function assign(key, value) {
  if (value === undefined) delete process.env[key]
  else process.env[key] = value
}

// File-level defaults live until the suite finishes. Keep an absent variable
// distinct from the empty string, as command lookup depends on the difference.
export function setSuiteEnv(key, value) {
  const saved = process.env[key]
  after(() => assign(key, saved))
  assign(key, value)
}

// For synchronous readers only. Children with their own env need no global change.
export function withEnv(key, value, read) {
  const saved = process.env[key]
  try {
    assign(key, value)
    return read()
  } finally { assign(key, saved) }
}
