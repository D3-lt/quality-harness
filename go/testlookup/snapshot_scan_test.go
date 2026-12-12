package testlookup

import (
	"fmt"
	"strings"
	"testing"
)

func TestSnapshotDigestsMatchIndependentQueries(t *testing.T) {
	const file = `// test('comment', () => { fail() })
const literal = "it('inside string', () => { fake() })"
test('first', {timeout: 1000}, () => { assert(/}/.test('}')) })
test('first', () => { duplicate() })
it('second', () => check('✓'))
test('no body', dynamic)
`
	for _, v := range []int{1, 2, 3} {
		m := NewMemo()
		names := m.ExtractTestNames(ExtractIn{Text: file, Hasher: v}).Names
		got := m.computeFileLockDigests(file, ".mjs", v)
		if len(got) != len(names) || len(got) < 3 {
			t.Fatalf("v%d: %v vs %v", v, got, names)
		}
		for i, name := range names {
			body := m.ExtractTestBody(BodyIn{Text: file, Name: name, Hasher: v})
			want := digestEntry{name: name, ok: body.OK}
			if body.OK {
				want.digest = m.BodyDigest(DigestIn{Body: body.Body, Hasher: v})
			}
			if got[i] != want {
				t.Errorf("v%d %s: %+v, want %+v", v, name, got[i], want)
			}
		}
	}
}

func BenchmarkFileSnapshot(b *testing.B) {
	for suffix, format := range map[string]string{
		".mjs": "test('case %d', () => { assert.equal(actual, %d) })\n",
		".go":  "func TestCase%d(t *testing.T){ t.Log(%d) }\n",
		".py":  "def test_case%d():\n    assert value == %d\n",
	} {
		b.Run(suffix, func(b *testing.B) {
			var text strings.Builder
			for i := range 250 {
				fmt.Fprintf(&text, format, i, i)
			}
			b.ReportAllocs()
			for b.Loop() {
				got := NewMemo().computeFileLockDigests(text.String(), suffix, 1)
				if len(got) != 250 {
					b.Fatal(len(got))
				}
			}
		})
	}
}
