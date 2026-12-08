// Package grammar is the record grammar of adr-lint: the one fence-aware walk over a Markdown
// record and every view of it. Pure: text in, values out. Port of plugin/lib/record.py (and
// header_val of plugin/bin/adr-lint), step 2 of docs/port/00-index.md section 6.
//
// Conventions kept from Python: offsets are code points (runes), never bytes; a line has no
// break; breaks are CRLF, CR and LF only (split_lines, ADR-045 T11); whitespace is Python's
// str.strip() / \s set (see textx TODO below).
//
// Contracts (Python source in plugin/lib/record.py unless named):
//
//	Scan                 L394 _scan: sections + the fence still open at the end
//	FenceOpened          L264 _fence_opened: does a line open a fence (marker char, length)
//	FenceCloses          L275 _fence_closes: same marker char, at least as long, blank rest
//	UnfencedLines        L288 unfenced_lines; UnfencedNumbered L301 unfenced_numbered
//	SectionsOf           L596 sections_of: ordered; FIRST key position, LAST value
//	HeaderVal            adr-lint L583 header_val: `^\*\*NAME:\*\*\s*(.+)$` re.M, stripped
//	HeaderLines          L609 header_lines: unfenced lines before the first unfenced `## `
//	SectionSpan          L620 section_span: offsets of the LAST `## heading`
//	RepeatedHeadings     L636 repeated_headings: order of the SECOND occurrence
//	UnterminatedFence    L432 unterminated_fence
//	FenceSafe            L489 fence_safe: backslash before a fence marker
//	FrontmatterBlock     L836 frontmatter_block; FrontmatterClose L843 _frontmatter_close
//	FrontmatterValue     L854 _frontmatter_value
//	AcceptanceFence      L554 acceptance_fence: body of the first runnable ```bash|sh|shell fence
//	FirstFenceLine       L583 first_fence_line
//	NormalizeAcceptance  L652 normalize_acceptance; AcceptanceDigest L671 acceptance_digest
package grammar
