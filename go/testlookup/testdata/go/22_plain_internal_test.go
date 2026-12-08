package pager

import "testing"

func TestCompositeKeyPagesCompareTheWholeKey(t *testing.T) {
	if got := Next([]string{"a", "b"}); got != "(a, b) > (?, ?)" {
		t.Fatal(got)
	}
}

func TestCompositeKeyCursorIsExact(t *testing.T) {
	if got := Cursor([]any{1, "x"}); got != `[1,"x"]` {
		t.Fatal(got)
	}
}

func TestCompositeKeyTextKeysArePageable(t *testing.T) {
	if !Pageable("text") {
		t.Fatal("text refused")
	}
}

func TestCompositeKeyEnumAndBoolKeysAreAdmitted(t *testing.T) {
	for _, k := range []string{"enum", "bool"} {
		if !Pageable(k) {
			t.Fatal(k)
		}
	}
}
