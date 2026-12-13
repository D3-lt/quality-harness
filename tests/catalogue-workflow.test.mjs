import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { declaredJobs } from '../scripts/release-evidence.mjs'

const workflow = readFileSync(new URL('../.github/workflows/selftest.yml', import.meta.url), 'utf8')
const rules = JSON.parse(readFileSync(new URL('../.github/rulesets/main.json', import.meta.url), 'utf8'))
const required = rules.rules.find(rule => rule.type === 'required_status_checks').parameters.required_status_checks
const job = (text, id) => new RegExp('^  ' + id + ':\\n(?:    .*\\n|\\n)*', 'm').exec(text)?.[0] ?? ''
const producer = 'plugin-validate'
const selected = "steps.catalogue.outputs.verified != 'true'"

function check(text) {
  const origin = job(text, producer)
  assert.match(origin, /^    permissions:\n      contents: read\n      actions: read$/m)
  assert.match(origin, /    outputs:\n      catalogue: \$\{\{ steps\.promotion\.outputs\.catalogue \}\}/)
  assert.match(origin, /        id: promotion\n        if: github\.event_name == 'push'\n        env:\n          GH_TOKEN: \$\{\{ github\.token \}\}\n        run: node scripts\/catalogue-proof\.mjs --ci\n/)
  assert.match(origin, /if: steps\.promotion\.outputs\.catalogue != ''\n        run: node --test tests\/plugin-bundle\.test\.mjs tests\/catalogue-proof\.test\.mjs tests\/catalogue-workflow\.test\.mjs/)
  assert.ok(origin.indexOf('claude plugin validate --strict .') >= 0)
  const checked = [producer]
  for (const [id, commands] of Object.entries({
    selftest: ['bash scripts/selftest.sh'],
    coverage: ['bash scripts/coverage.sh --js'],
    'coverage-python': ['bash scripts/coverage.sh --python'],
    windows: ['bash scripts/selftest.sh'],
    core: ['go build ', './core/bin/qh adr-context', 'go test -C go ', 'node --test tests/hook-goldens'],
  })) {
    const body = job(text, id)
    checked.push(id)
    assert.match(body, /^    needs: plugin-validate$/m, id)
    assert.doesNotMatch(body, /^    if:/m, 'never skip a required job for a promotion')
    const name = /^    name: (.+)$/m.exec(body)?.[1]
    const steps = body.split(/^      - /m)
    const confirm = steps.find(step => step.includes('id: catalogue'))
    assert.ok(confirm?.includes("        if: needs.plugin-validate.outputs.catalogue != ''\n"), id)
    assert.ok(confirm.includes('QH_CATALOGUE_PROOF: ${{ needs.plugin-validate.outputs.catalogue }}'))
    assert.ok(confirm.includes("run: node scripts/catalogue-proof.mjs --confirm '" + name + "'\n"), id)
    for (const command of commands) {
      const match = steps.filter(step => step.includes('run: ' + command))
      assert.equal(match.length, 1, command)
      assert.ok(steps.indexOf(confirm) < steps.indexOf(match[0]), id)
      const condition = /^        if: (.+)$/m.exec(match[0])?.[1]
      assert.ok(condition === selected || condition?.startsWith(selected + ' && ('), command)
    }
  }
  const names = declaredJobs('jobs:\n' + checked.map(id => job(text, id)).join(''))
  assert.deepEqual(names.sort(), required.map(item => item.context).sort())
  assert.match(job(text, 'core-assets'), /^    needs: plugin-validate\n    if: needs\.plugin-validate\.outputs\.catalogue == ''$/m)
  assert.match(job(text, 'outside-run'), /^    needs: core-assets$/m)
}

test('the catalogue proof is produced once and every required job checks its own inputs', () => {
  check(workflow)
  for (const broken of [
    workflow.replace('--ci\n', '--replay\n'),
    workflow.replace("--confirm 'windows'", "--confirm 'coverage floor'"),
    workflow.replaceAll(selected, "steps.catalogue.outputs.verified == 'false'"),
    workflow.replace('    name: windows\n', '    name: windows\n    if: false\n'),
    workflow.replace('    name: coverage floor\n', '    name: something else\n'),
    workflow.replace('    if: needs.plugin-validate.outputs.catalogue == \'\'', '    if: false'),
  ]) assert.throws(() => check(broken), assert.AssertionError)
})
