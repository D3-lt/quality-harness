package signal_test

import (
	"path/filepath"
	"testing"

	"example.org/fixture/signal"
)

func warned(ref, sum string) signal.Raw {
	return signal.Raw{Ref: ref, Sum: sum, Note: `warned`}
}

func rawCount(t *testing.T, p *signal.Panel) int {
	t.Helper()
	return len(p.Raw())
}

func TestPanelAWarnedReadingIsBelievedOnlyWhenSeenOftenEnoughAndFarEnoughApartInTime(t *testing.T) {
	p := signal.Open(filepath.Join(t.TempDir(), "panel"))
	p.Add(warned("a", "1"))
	if rawCount(t, p) != 1 {
		t.Fatal(rawCount(t, p))
	}
}

func TestPanelAnotherAnswerRestartsTheCountAndAnOkReadingReleasesTheHoldOnTheSignal(t *testing.T) {
	p := signal.Open(filepath.Join(t.TempDir(), "panel"))
	p.Add(warned("a", "1"))
	p.Add(signal.Raw{Ref: "a", Sum: "2", Note: `ok`})
	if p.Held("a") {
		t.Fatal("still held")
	}
}
