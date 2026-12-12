package hooks

import (
	"bytes"
	"io"
	"time"
)

// Keep this observation independent of work-next's answer, but share its
// ADR-145 frame validation. A batch has one measured duration. Only unanswered
// directories incur another process and their own measured time.
func (p *corpusProbe) taskAnswers(dirs []string, run func(time.Duration, io.Reader, ...string) (ProcessResult, string, int64)) []any {
	batched := workBatchedAnswers(p.root, dirs, func(_ string, args []string, input []byte, budget time.Duration, _ int) (int, string, string) {
		result, why, ms := run(min(p.timeout, budget), bytes.NewReader(input), append([]string{"adr-next"}, args...)...)
		p.timed("adr-next", "(batch)", ms)
		if why != "" {
			return -1, "", ""
		}
		return result.Code, result.Stdout, result.Stderr
	})
	entries := make([]any, 0, len(dirs))
	for _, dir := range dirs {
		if p.ctx.Err() != nil {
			break
		}
		target := p.normal(dir)
		raw := probeParse(batched[dir])
		if probeArray(raw["ready"]) == nil {
			result, why, ms := run(p.timeout, nil, "adr-next", dir, "--json")
			raw = p.readerResult("adr-next", target, result, why, ms)
		}
		entries = append(entries, p.taskAnswer(target, raw))
	}
	return entries
}

// An observed empty set is distinct from a reader that never returned a set.
func probeObservedWork(work probeMap) bool {
	return work["look"] != "UNPROVEN" && probeArray(work["ready"]) != nil
}
