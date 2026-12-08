package catalogue

import "testing"

var shapes = map[string]string{
	"round":  `{"sides": 0}`,
	"square": `{"sides": 4}`,
}

func TestShapeKeywordsReachTheEntry(t *testing.T) {
	for name, raw := range shapes {
		e := entryOf(name, raw)
		if e.Name != name {
			t.Errorf("%s: got %q", name, e.Name)
		}
	}
}

func TestShapeColourIsReadByReference(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the colour table")
	}
	if entryOf("round", "{}").Colour == "" {
		t.Error("no colour")
	}
}

func count(n int) string {
	if n == 0 {
		return "0"
	}
	return count(n/10) + string(rune('0'+n%10))
}
