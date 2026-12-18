package checksio

import (
	"iter"
	"slices"
	"strings"

	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/textx"
)

// LatestAcceptanceIn binds the log to one normalized Acceptance command.
type LatestAcceptanceIn struct {
	Log             []string
	Digest, Command string
	Env             corpus.Env
	ObjectFormat    func() string
}

type LatestAcceptanceOut struct {
	Exit          string // empty if no eligible run matches this Acceptance
	HadPass       bool   // includes the latest run
	HadDigestPass bool   // legacy evidence cannot displace an existing test lock
	RedStep       string // current failing run's steps, with a lock for this digest
}

// VerificationRows yields top-level log bullets, including human and legacy
// entries. Keep the original text for comparison against the committed log.
func VerificationRows(log []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		var fence grammar.FenceOpenedOut
		var comment bool
		for _, line := range log {
			if !comment && !fence.Opened && plainBullet(line) {
				if !yield(line) {
					return
				}
				continue
			}
			// Don't let an indented example open a comment or close a fence.
			if !comment && grammar.IndentedCode(grammar.IndentedCodeIn{Line: line}).Indented {
				continue
			}
			if fence.Opened {
				if grammar.FenceCloses(grammar.FenceClosesIn{Line: line, Marker: fence.Marker, Length: fence.Length}).Closes {
					fence.Opened = false
				}
				continue
			}
			if !comment {
				fence = grammar.FenceOpened(grammar.FenceOpenedIn{Line: line})
				if fence.Opened {
					continue
				}
			}
			visible := grammar.WithoutMarkdownComments(grammar.HTMLCommentIn{Line: line, Active: comment})
			comment = visible.Active
			if visible.Visible == line && strings.HasPrefix(line, "- ") && !yield(line) {
				return
			}
		}
	}
}

func plainBullet(line string) bool {
	return strings.HasPrefix(line, "- ") && !strings.Contains(line, "<!--")
}

// The task readers usually pass the bullets they already collected. Only
// a raw log with possible examples needs a forward Markdown scan first.
func logBullets(log []string) []string {
	for _, line := range log {
		if !plainBullet(line) {
			return slices.Collect(VerificationRows(log))
		}
	}
	return log
}

// The last appended run wins, regardless of clock skew. Once we find a
// digest-bound pass, older rows cannot change the verdict or its history.
func LatestAcceptance(in LatestAcceptanceIn) LatestAcceptanceOut {
	var out LatestAcceptanceOut
	legacy := ""
	if !strings.Contains(in.Command, "\n") {
		legacy = strings.ReplaceAll(pyStrip(in.Command), "`", "'")
	}
	var format, step string
	for _, raw := range slices.Backward(logBullets(in.Log)) {
		line := strings.TrimRight(raw, " \t")

		m := rows.MatchRow(rows.MatchIn{Kind: rows.VlogDigest, Line: line})
		bound := m.Matched
		if bound {
			if m.Groups["digest"] != in.Digest || m.Groups["test_lock_kind"] != "" {
				continue
			}
		} else {
			if legacy == "" {
				continue
			}
			m = rows.MatchRow(rows.MatchIn{Kind: rows.VlogLegacy, Line: line})
			cmd := m.Groups["command"]
			if !m.Matched || pyStrip(cmd) != legacy || strings.HasSuffix(strings.TrimRightFunc(cmd, textx.IsSpace), " …") {
				continue
			}
		}
		if rows.RowDateProblem(rows.DateProblemIn{Line: line, Env: in.Env}).Problem != "" {
			continue
		}
		// Short hashes fit both formats. Ask Git at most once per log.
		if !shaFits(line, "sha1") {
			if in.ObjectFormat != nil {
				format = in.ObjectFormat()
				in.ObjectFormat = nil
			}
			if format == "sha1" {
				continue
			}
		}
		exit := m.Groups["exit"]
		if out.Exit == "" {
			out.Exit = exit
			step = m.Groups["steps"]
		}
		if exit == "0" {
			out.HadPass = true
			out.RedStep = ""
			if bound {
				out.HadDigestPass = true
				return out
			}
		} else if !out.HadPass && m.Groups["test_lock"] != "" {
			// Only the latest failure names the step. An earlier failure with
			// this same digest can supply its first-red lock.
			out.RedStep = step
		}
	}
	return out
}
