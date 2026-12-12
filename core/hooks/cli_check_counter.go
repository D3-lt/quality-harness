package hooks

import (
	"regexp"
	"strconv"
	"strings"
)

// Count only top-level tests and suppress a comparison if a failed test was
// reported, even when the shell itself exited successfully.
type checkCounter struct {
	carry                    string
	passed, skipped, ran     int
	counted, failed, pending bool
}

var (
	checkANSI        = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	tapCount         = regexp.MustCompile(`^(?:ℹ|#) (pass|skipped|fail|cancelled) (\d+)$`)
	pytestCount      = regexp.MustCompile(`^=*[ \t]*((?:\d+ [a-z]+(?:, )?)+) in \d+(?:\.\d+)?s\b`)
	pytestWord       = regexp.MustCompile(`(\d+) ([a-z]+)`)
	unittestRan      = regexp.MustCompile(`^Ran (\d+) tests? in `)
	unittestOK       = regexp.MustCompile(`^OK(?: \((.*)\))?$`)
	unittestSkipped  = regexp.MustCompile(`skipped=(\d+)`)
	unittestExpected = regexp.MustCompile(`expected failures=(\d+)`)
	goVerboseTest    = regexp.MustCompile(`^--- (PASS|SKIP|FAIL): `)
	goJSONTest       = regexp.MustCompile(`"Action":"(pass|skip|fail)".*"Test":"([^"]*)"`)
)

func (c *checkCounter) feed(chunk string) {
	s := c.carry + chunk
	for {
		line, tail, ok := strings.Cut(s, "\n")
		if !ok {
			break
		}
		c.line(line)
		s = tail
	}
	if len(s) > 64<<10 {
		s = ""
	}
	c.carry = s
}

func (c *checkCounter) add(word string, n int) {
	switch word {
	case "pass", "passed":
		c.counted = true
		c.passed += n
	case "skip", "skipped":
		c.skipped += n
	case "fail", "failed", "error", "errors", "cancelled":
		if n > 0 {
			c.failed = true
		}
	}
}

func (c *checkCounter) number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || float64(n) > 9007199254740991 {
		c.failed = true
		return 0
	}
	return n
}

func (c *checkCounter) line(raw string) {
	line := strings.TrimSuffix(checkANSI.ReplaceAllString(raw, ""), "\r")
	if match := tapCount.FindStringSubmatch(line); match != nil {
		c.add(match[1], c.number(match[2]))
	} else if match := pytestCount.FindStringSubmatch(line); match != nil {
		for _, token := range pytestWord.FindAllStringSubmatch(match[1], -1) {
			c.add(token[2], c.number(token[1]))
		}
	} else if match := unittestRan.FindStringSubmatch(line); match != nil {
		c.ran, c.pending = c.number(match[1]), true
	} else if c.pending && strings.HasPrefix(line, "FAILED (") {
		c.failed, c.pending = true, false
	} else if c.pending && unittestOK.MatchString(line) {
		count := func(re *regexp.Regexp) int {
			if m := re.FindStringSubmatch(line); m != nil {
				return c.number(m[1])
			}
			return 0
		}
		skipped := count(unittestSkipped)
		c.add("passed", c.ran-skipped-count(unittestExpected))
		c.add("skipped", skipped)
		c.pending = false
	} else if match := goVerboseTest.FindStringSubmatch(line); match != nil {
		c.add(strings.ToLower(match[1]), 1)
	} else if match := goJSONTest.FindStringSubmatch(line); match != nil && !strings.Contains(match[2], "/") {
		c.add(match[1], 1)
	}
}

func (c *checkCounter) result() *Obj {
	c.line(c.carry)
	c.carry = ""
	if !c.counted || c.failed || c.passed < 0 || c.skipped < 0 {
		return nil
	}
	return O("passed", float64(c.passed), "skipped", float64(c.skipped))
}
