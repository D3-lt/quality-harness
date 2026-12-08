package host_test

import (
	"testing"

	"example.org/fixture/host"
)

func echoDoor(name string) host.Door {
	return host.Door{Name: name, Pass: func(in host.Guest) host.Guest { return in }}
}

// A door named "*" opens for any name the config gives.
func TestDoorWildcardOpensForAnyNameInTheConfig(t *testing.T) {
	h := host.New(echoDoor("*"))
	if r := h.Knock("side", host.Guest{ID: "1"}); r.Error != "" {
		t.Fatal(r.Error)
	}
}

func TestDoorWildcardDescribesTheDoorThatWasAsked(t *testing.T) {
	h := host.New(echoDoor("*"))
	if d := h.Describe("back"); d.Name != "back" {
		t.Fatalf("%+v", d)
	}
}

func TestDoorWildcardIsNotThereUnlessDeclared(t *testing.T) {
	h := host.New(echoDoor("front"))
	if r := h.Knock("side", host.Guest{ID: "1"}); r.Error == "" {
		t.Fatal("opened")
	}
}
