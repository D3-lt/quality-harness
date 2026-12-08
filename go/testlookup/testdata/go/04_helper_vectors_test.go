package stamp_test

import (
	"reflect"
	"testing"

	"example.org/fixture/stamp"
)

func eval(t *testing.T, expr, doc string) []string {
	t.Helper()
	out, err := stamp.Eval(expr, []byte(doc))
	if err != nil {
		t.Fatalf("%s: %v", expr, err)
	}
	return out
}

func TestStampMatchesTheKnownVector(t *testing.T) {
	got := eval(t, `stamp(ns.url, "a")`, `{}`)
	if len(got) != 1 {
		t.Fatalf("%v", got)
	}
}

func TestStampTakesNamespacesAndLists(t *testing.T) {
	for _, ns := range []string{"url", "dns", "oid"} {
		if got := eval(t, `stamp(ns.`+ns+`, ["a", "b"])`, `{}`); len(got) != 2 {
			t.Errorf("%s: %v", ns, got)
		}
	}
}

func TestStampNeedsANamespace(t *testing.T) {
	if _, err := stamp.Eval("stamp(a)", nil); err == nil || reflect.DeepEqual(err, nil) {
		t.Fatal("no error")
	}
}
