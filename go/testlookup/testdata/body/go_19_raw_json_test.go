package mapper_test

import (
	"testing"

	"example.org/fixture/mapper"
)

// Many raw JSON literals, one per argument, some holding backslashes, braces and quotes.

func update(id, row, unchanged, previous string) mapper.Item {
	return mapper.Item{ID: id, Row: row, Unchanged: unchanged, Previous: previous}
}

func TestFillTakesUnchangedColumnsFromThePreviousRow(t *testing.T) {
	got := mapper.Fill(update(`1`, `{"a": 1, "b": null}`, `["b"]`, `{"a": 0, "b": 2}`))
	if got.Row != `{"a":1,"b":2}` {
		t.Fatalf(`got %s`, got.Row)
	}
}

func TestFillLeavesARowWithNothingUnchanged(t *testing.T) {
	got := mapper.Fill(update(`2`, `{"a": 1}`, `[]`, `{"a": 0}`))
	if got.Row != `{"a": 1}` {
		t.Fatalf(`got %s`, got.Row)
	}
}

func TestFillWithoutAPreviousRowIsThatItemsError(t *testing.T) {
	got := mapper.Fill(update(`3`, `{"a": 1}`, `["a"]`, ``))
	if got.Error == `` {
		t.Fatal(`no error`)
	}
}

func TestFillBeforeIsThePreviousRowOrNull(t *testing.T) {
	if got := mapper.Before(update(`4`, `{}`, `[]`, ``)); got != `null` {
		t.Fatalf(`got %s`, got)
	}
}

func TestFillSameKeyRowsInOneBatchSeeEachOther(t *testing.T) {
	a := update(`5`, `{"k": "x", "v": "\\"}`, `[]`, ``)
	b := update(`5`, `{"k": "x", "v": null}`, `["v"]`, ``)
	got := mapper.FillBatch([]mapper.Item{a, b})
	if got[1].Row != `{"k":"x","v":"\\"}` {
		t.Fatalf(`got %s`, got[1].Row)
	}
}

func TestFillConfigNeedsKeyPaths(t *testing.T) {
	for _, cfg := range []string{`{}`, `{"keys": []}`, `{"keys": [""]}`} {
		if mapper.CheckConfig(cfg) == nil {
			t.Errorf(`%s accepted`, cfg)
		}
	}
}
