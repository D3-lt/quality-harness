package counter_test

import (
	"strings"
	"testing"

	"example.org/fixture/counter"
)

// Raw strings everywhere: braces, quotes, slashes and a backslash inside them must not read as code.

const menu = `{
  "items": [{"name": "bun", "price": "1.20"}],
  "note": "a // not a comment",
  "close": "}"
}`

func serve(path, in string) map[string]any {
	return map[string]any{"path": path, "in": in, "sep": `\`}
}

func errorsOf() map[string]any {
	return map[string]any{"404": `{"error": "no such item"}`, "409": `{"error": "sold out"}`}
}

func TestCounterAPathPartIsTypedByTheMenu(t *testing.T) {
	got := counter.Parse(menu, `/items/{name}`)
	if !strings.Contains(got, `"bun"`) {
		t.Fatalf(`got %s`, got)
	}
}

func TestCounterErrorBodyIsWhatTheMenuSays(t *testing.T) {}

func TestCounterTheMenuListsTheDeclaredErrors(t *testing.T) {}

func TestCounterErrorsAreCheckedAtLoad(t *testing.T) {
	for code, body := range errorsOf() {
		if err := counter.Check(code, body.(string)); err != nil {
			t.Errorf(`%s: %v`, code, err)
		}
	}
	_ = serve(`/x`, `{"a": "}"}`)
	_ = `func TestNotReal(t *testing.T) {`
}

func TestCounterAnObjectQueryIsDescribedByContent(t *testing.T) {}

func TestCounterServersComeFromTheMenu(t *testing.T) {}
