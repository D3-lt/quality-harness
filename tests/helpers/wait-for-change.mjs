import { watch } from 'node:fs'

// Subscribe before reading so a fast child cannot finish between the two.
// Watch the directory, since a writer may atomically replace the file.
export function waitForChange(directory, check, what, ms = 90_000) {
  return new Promise((resolve, reject) => {
    const watcher = watch(directory, { recursive: true }, inspect)
    const deadline = setTimeout(() => finish(new Error(`${what} did not happen within ${ms}ms`)), ms)
    watcher.on('error', finish)
    function finish(error, result) {
      clearTimeout(deadline)
      watcher.close()
      if (error) reject(error)
      else resolve(result)
    }
    function inspect() {
      try {
        const result = check()
        if (result) finish(null, result)
      } catch (error) { finish(error) }
    }
    inspect()
  })
}
