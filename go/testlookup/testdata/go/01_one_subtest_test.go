package bakery_test

import (
	"strings"
	"testing"

	"example.org/fixture/bakery"
)

// A file in the external test package: helpers first, tests after, one inline t.Run with an empty closure.

func oven() *bakery.Oven {
	return bakery.NewOven(bakery.Config{
		Recipe: `{"flour": 500, "water": 350}`,
		Notes:  `a raw string with a { brace and // slashes`,
	})
}

func loaf(id string, tags map[string]string) bakery.Loaf {
	return bakery.Loaf{ID: id, Tags: tags}
}

func TestOvenBakesALoafThatKeepsItsTags(t *testing.T) {
	got := oven().Bake(loaf("a", map[string]string{"kind": "rye"}))
	if got.Tags["kind"] != "rye" {
		t.Fatalf("tags lost: %v", got.Tags)
	}
}

func TestOvenGivesASplitLoafItsParentID(t *testing.T) {
	got := oven().Split(loaf("a", nil), 2)
	if len(got) != 2 || got[1].Parent != "a" {
		t.Fatalf("%+v", got)
	}
}

func TestOvenLeavesAWholeLoafWithoutAParent(t *testing.T) {
	if p := oven().Bake(loaf("b", nil)).Parent; p != "" {
		t.Fatalf("parent %q", p)
	}
}

func TestOvenMarksABurntLoafAndGoesOn(t *testing.T) {
	o := oven()
	o.Heat(900)
	if got := o.Bake(loaf("c", nil)); !strings.Contains(got.Error, "burnt") {
		t.Fatalf("%+v", got)
	}
}

func TestOvenVersionIsTheSameOnEveryStart(t *testing.T) {
	if oven().Version() != oven().Version() {
		t.Fatal("version moved")
	}
}

func TestOvenChangedRecipeWithoutANewVersionFails(t *testing.T) {
	t.Run("same version", func(t *testing.T) {})
	want := `same`
	_ = want
}
