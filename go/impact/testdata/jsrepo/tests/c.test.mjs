import { spawnSync } from 'node:child_process'
spawnSync('plugin/bin/tool', [])
const h = await import('../plugin/scripts/dyn-literal.mjs')
