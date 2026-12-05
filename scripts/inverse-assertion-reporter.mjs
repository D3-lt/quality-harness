// A second Node reporter for inverse-hunks. Only a test's own assertion can supply a witness.
// File-load failures, hooks, suite summaries and expected failures can share the same exit status.
const directed = value => value === true || typeof value === 'string'

export default async function* assertionReporter(events) {
  let witness = null
  for await (const { type, data } of events) {
    if (witness !== null || type !== 'test:fail' || directed(data.todo) || directed(data.skip)) continue
    const { error, type: kind } = data.details
    if (kind === 'test' && error?.failureType === 'testCodeFailure'
        && error.cause?.name === 'AssertionError' && error.cause.code === 'ERR_ASSERTION') {
      witness = data.name
    }
  }
  yield JSON.stringify(witness)
}
