// A frozen archive whose catalog lists one retired record, ADR-040, valid but for the replacement it names: the files a
// base commit holds, keyed by repository-relative path. A test deletes some of them to see what the gates say.
import { createHash } from 'node:crypto'

export function archivedRecord() {
  const retired = '# ADR-040: old\n\n**Status:** Superseded\n\n## Context\n\nx\n\n## Decision\n\ny\n'
  const sha = createHash('sha256').update(retired).digest('hex')
  return {
    'docs/adr/README.md': '# Decisions\n',
    'docs/adr-archive/ADR-040-old.md': retired,
    'docs/adr-archive/README.md': [
      '# ADR Archive', '',
      '**Lifecycle:** Frozen historical ADR records',
      '**Active corpus:** ../adr',
      '**Retirement cutover:** 2026-09-01', '',
      '## Retired Records', '',
      '| ADR | Title | Decision effect | Retired | Reason | Obligations | SHA-256 |',
      '|-----|-------|-----------------|---------|--------|-------------|---------|',
      `| [ADR-040](ADR-040-old.md) | old | superseded by ADR-041 | 2026-09-01 | replaced | none | ${sha} |`, '',
    ].join('\n'),
  }
}
