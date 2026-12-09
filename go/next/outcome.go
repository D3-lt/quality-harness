package next

import (
	"strings"

	"adrlint/textx"
)

// The sign-off reader of adr-next (204-502, 821-837) over the patterns of signoff.go: what a human-observed note says,
// "stop", "pass" or "" (None, which still counts as done), and the words that made it a stop.

func blank(Match) string { return " " }

func search(p *Pattern, text string) Match { return p.Search(SearchIn{Text: text}) }

// negatedVerdict is negated_verdict: a negated affirmative that is the note's verdict, not a follow-up label.
func negatedVerdict(text string) bool {
	hits := NegatedAffirmative.FindAll(SearchIn{Text: text}).Matches
	if len(hits) == 0 {
		return false
	}
	for _, h := range hits {
		if !NegationLabel.MatchAt(SearchIn{Text: text, Pos: h.End}).Found {
			return true
		}
	}
	return !search(Affirmative, text[:hits[0].Start]).Found
}

// neutralise is neutralise: NEUTRALISED's forms, the hook names and a Stop Condition cited by name blanked.
func neutralise(text string) string {
	type verdict struct {
		m    Match
		said bool // a STOP_CONDITION_VERDICT match (an UNMET one otherwise)
	}
	cited := func(m Match) string {
		var verdicts []verdict
		for _, v := range StopConditionVerdict.FindAll(SearchIn{Text: text}).Matches {
			verdicts = append(verdicts, verdict{v, true})
		}
		for _, v := range StopConditionUnmet.FindAll(SearchIn{Text: text}).Matches {
			verdicts = append(verdicts, verdict{v, false})
		}
		denied := false
		for _, v := range verdicts {
			denial := search(StopConditionDenied, text[:v.m.Start])
			said := !denial.Found || search(StopConditionNegated, text[:denial.Start]).Found
			if said == v.said {
				return m.Group(0)
			}
			denied = true
		}
		if denied || search(StopConditionMeasure, text[:m.Start]).Found {
			return " "
		}
		return m.Group(0)
	}
	s := StopCondition.Sub(SubIn{Text: text, Repl: cited}).Text
	s = HookNamed.Sub(SubIn{Text: s, Repl: blank}).Text
	return Neutralised.Sub(SubIn{Text: s, Repl: blank}).Text
}

// runReportRemoved is run_report_removed: the clause of an affirmed red run that a green run follows, fail words blanked.
func runReportRemoved(text string) string {
	reds := RedRun.FindAll(SearchIn{Text: text}).Matches
	if len(reds) == 0 || !search(Affirmative, text[:reds[len(reds)-1].Start]).Found {
		return text
	}
	red := reds[len(reds)-1]
	brk := ClauseBreak.Search(SearchIn{Text: text, Pos: red.End})
	if !brk.Found {
		return text
	}
	green := GreenRun.Search(SearchIn{Text: text, Pos: brk.Start})
	if !green.Found {
		return text
	}
	end := len(text)
	if e := ClauseBreak.Search(SearchIn{Text: text, Pos: green.End}); e.Found {
		end = e.Start
	}
	clause := SearchIn{Text: text, Pos: green.End, End: end, Bounded: true}
	if !Affirmative.Search(clause).Found || Negative.Search(clause).Found {
		return text
	}
	return text[:red.Start] + FailWord.Sub(SubIn{Text: text[red.Start:brk.Start], Repl: blank}).Text + text[brk.Start:]
}

// absentRemoved is ABSENT_FAILURE.sub(r"\1 ", text).
func absentRemoved(text string) string {
	return AbsentFailure.Sub(SubIn{Text: text, Repl: func(m Match) string { return m.Group(1) + " " }}).Text
}

// notTheVerdict is not_the_verdict.
func notTheVerdict(text string) string { return neutralise(absentRemoved(runReportRemoved(text))) }

// programOutputRemoved is program_output_removed: every quote a program marker introduces (within 32 characters before
// it) blanked.
func programOutputRemoved(note string) string {
	var b strings.Builder
	last := 0
	for _, m := range Quoted.FindAll(SearchIn{Text: note}).Matches {
		cp := textx.CPOffset(note, m.Start)
		window := textx.Slice(note, max(0, cp-32), cp)
		if search(ProgramMarker, window).Found {
			b.WriteString(note[last:m.Start] + " ")
			last = m.End
		}
	}
	return b.String() + note[last:]
}

// closesWithApproval is closes_with_approval: the note's final clause is a closing approval and nothing else.
func closesWithApproval(text string) bool {
	body := ClosingTrail.Sub(SubIn{Text: text, Repl: func(Match) string { return "" }}).Text
	breaks := ClosingBreak.FindAll(SearchIn{Text: body}).Matches
	start := 0
	if len(breaks) > 0 {
		last := breaks[len(breaks)-1]
		start = last.End
		switch pyStrip(last.Group(0)) {
		case ":", ",", "—", "–", "-":
			from := 0
			for _, b := range breaks {
				if s := pyStrip(b.Group(0)); s == ";" || s == "." {
					from = b.End
				}
			}
			if !VerdictLabel.FullMatch(SearchIn{Text: body[from:last.Start]}).Found {
				return false
			}
		}
	}
	return ClosingApproval.FullMatch(SearchIn{Text: pyStrip(body[start:])}).Found
}

// humanOutcome is human_outcome: "stop", "pass", or "" when the note states neither.
func humanOutcome(note string) string {
	outside := programOutputRemoved(note)
	if negatedVerdict(outside) || search(QuestionedVerdict, outside).Found || search(TakenBack, outside).Found {
		return "stop"
	}
	if strings.Contains(outside, "❌") {
		return "stop"
	}
	own := outside
	outside = notTheVerdict(outside)
	if search(Negative, outside).Found {
		if closesWithApproval(own) {
			return "pass"
		}
		return "stop"
	}
	if search(Negative, neutralise(absentRemoved(note))).Found {
		if search(Affirmative, outside).Found {
			return "pass"
		}
		return "stop"
	}
	if search(Affirmative, note).Found {
		return "pass"
	}
	return ""
}

// stopWords is stop_words: the words that made a note a stop, in human_outcome's order; false for None.
func stopWords(note string) (string, bool) {
	outside := programOutputRemoved(note)
	if negatedVerdict(outside) {
		return search(NegatedAffirmative, outside).Group(0), true
	}
	for _, rx := range []*Pattern{QuestionedVerdict, TakenBack} {
		if m := search(rx, outside); m.Found {
			return m.Group(0), true
		}
	}
	if strings.Contains(outside, "❌") {
		return "❌", true
	}
	for _, text := range []string{notTheVerdict(outside), neutralise(note)} {
		if m := search(Negative, text); m.Found {
			return m.Group(0), true
		}
	}
	return "", false
}
