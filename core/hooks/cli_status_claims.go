package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type claimCounts struct {
	rows, failed, held, excluded int
	unreadable, unrecognised     []any
	by                           *Obj
}

func (c *claimCounts) exclude(reason string) {
	n, _ := c.by.Get(reason).(int)
	c.by.Set(reason, n+1)
	c.excluded++
}

// ADR-036 retired assertion detection. Historical asserted rows still count,
// and an unfamiliar vocabulary must never increase the held count.
func tallyClaims(text string) claimCounts {
	c := claimCounts{by: O()}
	for line := range strings.SplitSeq(text, "\n") {
		if jsTrim(line) == "" {
			continue
		}
		c.rows++
		row, err := parseJSON(line)
		if err != nil {
			c.exclude("unreadable")
			c.unreadable = append(c.unreadable, c.rows)
			continue
		}
		kind, ok := get(row, "claim").(string)
		if !ok {
			kind = "unavailable"
		}
		evidence, ok := get(row, "evidence").(string)
		if !ok {
			evidence = "could-not-look"
		}
		switch {
		case !slices.Contains([]string{"asserted", "none", "hedged", "limited", "unavailable"}, kind) || !slices.Contains([]string{"verified", "unverified", "no-check", "could-not-look"}, evidence):
			c.exclude("unrecognised")
			c.unrecognised = append(c.unrecognised, c.rows)
		case evidence == "no-check" || evidence == "could-not-look":
			c.exclude(evidence)
		case kind == "unavailable":
			c.exclude(kind)
		case kind == "asserted" && evidence == "unverified":
			c.failed++
		default:
			c.held++
		}
	}
	return c
}

func (c claimCounts) json(file string) string {
	denominator := c.failed + c.held
	var rate any
	if denominator != 0 {
		rate = float64(c.failed) / float64(denominator)
	}
	return stringify(O("rows", c.rows, "false", c.failed, "held", c.held, "excluded", c.excluded,
		"unreadable", len(c.unreadable), "unrecognised", len(c.unrecognised), "by", c.by,
		"unreadableLines", c.unreadable, "unrecognisedLines", c.unrecognised, "denominator", denominator,
		"rate", rate, "ledger", file, "assertionArm", "withdrawn"))
}

func claimLines(lines []any) string {
	names := make([]string, len(lines))
	for i, n := range lines {
		names[i] = strconv.Itoa(n.(int))
	}
	return strings.Join(names, ", line ")
}

func (c claimCounts) render(file string) string {
	if c.rows == 0 {
		return "claims-rate: no observations in " + file + ". Nothing has been recorded yet, which is not a rate of zero."
	}
	denominator := c.failed + c.held
	var head string
	if denominator == 0 {
		head = fmt.Sprintf("claims-rate: no observations this can judge in %s — every one of the %d recorded row(s) is excluded below. That is not a rate of zero.", file, c.rows)
	} else {
		percent := float64(c.failed) / float64(denominator) * 100
		head = fmt.Sprintf("claims-rate: %d / %d completion claims were false successes (%.1f%%), over %d recorded event(s) in %s.", c.failed, denominator, percent, c.rows, file)
	}
	lines := []string{head,
		"⚠ claim detection is RETIRED (ADR-036, from BACKLOG \u00a7124): no new row can enter " +
			"the false half, so a 0 there means the arm is off, NOT that no false success occurred. " +
			"Any false count above comes from asserted rows already in this ledger; this version cannot add one.",
		"  The measure that replaces it is the evidence partition below: a completion " +
			"event recorded `unverified` or `no-check` is work that claimed to be done with nothing " +
			"behind it. That is the claim checked against what ran, not read off the prose.",
	}
	if c.excluded != 0 {
		lines = append(lines, fmt.Sprintf("%d row(s) excluded — in neither half of the rate:", c.excluded))
		reasons := c.by.Keys()
		slices.Sort(reasons)
		for _, reason := range reasons {
			lines = append(lines, fmt.Sprintf("  %s: %d", reason, c.by.Get(reason)))
		}
	}
	if len(c.unreadable) > 0 {
		lines = append(lines, "unreadable row(s) at line "+claimLines(c.unreadable)+" — counted as excluded, not dropped.")
	}
	if len(c.unrecognised) > 0 {
		lines = append(lines, "row(s) whose claim or evidence this does not recognise, at line "+claimLines(c.unrecognised)+" — excluded, and worth reading: something is writing a vocabulary this version cannot judge.")
	}
	lines = append(lines, "A false success is a completion claim over edits the project check had not run on. This reads; it judges nothing and blocks nothing.")
	return strings.Join(lines, "\n")
}

// RunClaimsRateCLI reports the historical false-success rate with its
// denominator and exclusions, distinguishing an absent ledger from a failed read.
func RunClaimsRateCLI(args []string) int {
	if reportUsage(args, "Usage: claims-rate [--ledger <path>] [--json]\nRead completion evidence from $CLAUDE_PLUGIN_DATA/claims.jsonl by default.\nCount historical assertions over unverified edits and report excluded rows separately. Always exits 0.") {
		return 0
	}
	asJSON := slices.Contains(args, "--json")
	file := ""
	if i := slices.Index(args, "--ledger"); i >= 0 {
		file = argAt(args, i+1)
	} else if home := os.Getenv("CLAUDE_PLUGIN_DATA"); home != "" {
		file = filepath.Join(home, "claims.jsonl")
	}
	if file == "" {
		if asJSON {
			fmt.Println(stringify(O("rows", 0, "false", 0, "held", 0, "excluded", 0, "unreadable", 0, "denominator", 0, "rate", nil, "ledger", nil)))
		} else {
			fmt.Println("claims-rate: CLAUDE_PLUGIN_DATA is not set, so there is no ledger to read. No observations — which is not a rate of zero.")
		}
		return 0
	}
	data, err := os.ReadFile(file)
	if err != nil {
		missing := errors.Is(err, os.ErrNotExist)
		switch {
		case asJSON:
			fmt.Println(stringify(O("rows", 0, "false", 0, "held", 0, "excluded", 0, "unreadable", 0, "unrecognised", 0, "denominator", 0, "rate", nil, "ledger", file, "looked", missing)))
		case missing:
			fmt.Printf("claims-rate: no ledger at %s. Nothing has been recorded on this machine yet, which is not a rate of zero.\n", file)
		default:
			fmt.Printf("claims-rate: COULD NOT READ %s (%s). That is not an empty ledger and not a rate of zero — it is a read that failed.\n", file, errCode(err, err.Error()))
		}
		return 0
	}
	c := tallyClaims(string(data))
	if asJSON {
		fmt.Println(c.json(file))
	} else {
		fmt.Println(c.render(file))
	}
	return 0
}
