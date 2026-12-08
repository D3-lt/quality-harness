package pantry_test

import (
	"encoding/json"
	"testing"

	"example.org/fixture/pantry"
)

func shelf(max int) *pantry.Shelf {
	return pantry.NewShelf(pantry.Options{InlineMax: max, Label: `shelf "one"`})
}

func bigJar(n int) json.RawMessage {
	b := make([]byte, n)
	return json.RawMessage(`"` + string(b) + `"`)
}

func TestShelfStoresABigJarAndAnswersItsLabel(t *testing.T) {
	ref := shelf(10).Put(bigJar(100))
	if ref == "" {
		t.Fatal(`no label`)
	}
}

func TestShelfReadsThroughEitherDoor(t *testing.T) {
	for _, door := range []string{"front", "back"} {
		t.Run(door, func(t *testing.T) {
			s := shelf(10)
			if _, err := s.Open(door, s.Put(bigJar(50))); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestShelfKeepsASmallJarInline(t *testing.T) {
	if ref := shelf(1000).Put(bigJar(3)); ref != `` {
		t.Fatalf("ref %q", ref)
	}
}

func TestShelfMissingJarIsAnErrorThatNamesIt(t *testing.T) {
	_, err := shelf(1).Open("front", "jar-9")
	if err == nil || err.Error() != `jar-9: not on the shelf` {
		t.Fatal(err)
	}
}
