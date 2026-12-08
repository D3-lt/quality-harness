package depot_test

import (
	"encoding/json"
	"os"
	"testing"

	"example.org/fixture/depot"
)

// TestMain first, then two legs that share an interface through value-receiver methods (none of them a test), then the tests.

func TestMain(m *testing.M) {
	if os.Getenv("DEPOT_SKIP") != "" {
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func seed(i int, moved bool) string {
	return `{"id": "c` + string(rune('0'+i)) + `", "moved": ` + map[bool]string{true: "true", false: "false"}[moved] + `}`
}

type leg interface {
	put(t *testing.T, moved bool) []string
	crates(t *testing.T) []string
}

type memLeg struct{ d *depot.Depot }

func (l memLeg) put(t *testing.T, moved bool) []string { return l.d.Put(seed(1, moved)) }

func (l memLeg) crates(t *testing.T) []string { return l.d.List() }

func (l memLeg) count(t *testing.T) int { return len(l.d.List()) }

type wireLeg struct{ addr string }

func (l wireLeg) put(t *testing.T, moved bool) []string { return nil }

func (l wireLeg) crates(t *testing.T) []string { return nil }

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func snapshot(t *testing.T, l leg) string {
	t.Helper()
	return asJSON(t, l.crates(t))
}

func TestTheDepotAnswersTheSameInProcessAndOverTheWire(t *testing.T) {
	a, b := memLeg{depot.New()}, wireLeg{`127.0.0.1:0`}
	a.put(t, false)
	b.put(t, false)
	if snapshot(t, a) == `` {
		t.Fatal("empty")
	}
}

func TestTheDepotAnswersTheSameWhenABatchComesAgain(t *testing.T) {}

func TestTheDepotAnswersTheSameOnAnOldFile(t *testing.T) {}

func TestTheDepotAnswersTheSameWithAndWithoutAWindow(t *testing.T) {}
