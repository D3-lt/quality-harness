#!/usr/bin/env python3
"""Fixture generator for the test-body readers of go/testlookup: runs plugin/lib/record.py and plugin/bin/adr-lint over
the files in testdata/body (hostile ones written here per language, real JavaScript tests copied from tests/) and saves
their answers to testdata/body_fixtures.json.

    python3 -I go/testlookup/testdata/gen_body.py        (rewrites body/ and body_fixtures.json)
"""
import hashlib
import importlib.machinery
import importlib.util
import json
import shutil
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
PLUGIN = REPO / "plugin"
sys.path.insert(0, str(PLUGIN / "lib"))
import record  # noqa: E402

_loader = importlib.machinery.SourceFileLoader("adrlint", str(PLUGIN / "bin" / "adr-lint"))
_spec = importlib.util.spec_from_loader("adrlint", _loader)
lint = importlib.util.module_from_spec(_spec)
_loader.exec_module(lint)

BODY = HERE / "body"

HOSTILE = {
    "a.mjs": """import test from 'node:test';
// test('commented out', () => { assert(0) });
test('plain', () => { assert.equal(1, 1); });
test("regex quote", () => { const r = /"/; assert.match('"', r); });
test('template ${x}', () => {});
test(`tpl`, () => { const s = `a ${ `nested // not a comment` } b`; assert.ok(s); });
test('arrow expr', () => assert.ok(1));
test('options', { skip: false }, () => { expect(2).toBe(2); });
test('crlf\\r\\nname', () => {});
describe('suite', () => { it('inner', () => { helperCheck(); }); });
function helperCheck() { assert.ok(true); }
test('calls only', () => { run(); });
test('division', () => { const a = 8 / 2 / 2; assert.equal(a, 2); });
test('string with // slashes', () => { assert.equal('//', '//'); });
test('unicode é', () => { assert.equal('é', 'é'); });
test('later', () => {
  // comment
  assert.ok(1)   ;
});
""",
    "b.ts": """import { it, expect } from 'vitest';
it('generic <T>', () => { const f = <T,>(x: T) => x; expect(f(1)).toBe(1); });
it('nonnull', () => { const n = a!; expect(n / 2).toBe(1); });
it('type args', () => { const t = f<number> / 3; expect(t).toBe(0); });
""",
    "c.tsx": """import { test } from 'node:test';
test('jsx', () => { const e = <div className="a">{x}<b/></div>; assert.ok(e); });
test('shift', () => { const a = 1<<bits; assert.ok(a); });
""",
    "d.mjs": """test('unterminated', () => { const s = `open
""",
    "e.js": """test('regex after paren', () => { if (a) /it's/.test(v); assert.ok(1); });
test('one', () => { x++ / 2; assert.ok(1) });
test("hash", () => { assert.equal(`#!/bin/sh`, 1) });
""",
    "p_test.go": """package p

import "testing"

func TestA(t *testing.T) {
	s := `raw // not a comment { `
	if s == "" {
		t.Fatal("x") // trailing
	}
}

// func TestCommented(t *testing.T) {}

func (r *R) TestMethod(t *testing.T) { t.Error("m") }

func FuzzF(f *testing.F) {}

func TestRuns(t *testing.T) {
	t.Run("sub one", func(t *testing.T) { t.Fail() })
	t.Run("helper", helper)
	t.Run(`raw name`, func(t *testing.T) {
		if false {
			t.Error("}")
		}
	})
}
""",
    "t_test.py": '''import pytest


def test_a():
    """doc with `backticks` and assert"""
    assert 1 == 1  # trailing


async def test_b(
    x=")",
):
    with pytest.raises(ValueError):
        raise ValueError()


class T:
    def test_m(self):
        self.assertEqual(1, 1)

    def helper(self):
        pass


def test_empty():
    pass
''',
    "s_test.sh": """#!/bin/bash
# test_comment() { :; }
test_one() {
  cat <<EOF
}
# not a comment in heredoc
EOF
  [ "$((1 << 2))" = 4 ] || exit 1
}
function test_two {
  echo "a # b" # comment
  echo '}'
}
test_three() { echo hi; }
""",
    "T.php": """<?php
class FooTest extends TestCase
{
    public function testOne()
    {
        $this->assertTrue(true); // c
        $s = <<<EOT
}
EOT;
    }

    #[Test]
    public function other(): void
    {
        $this->assertSame('a', "b $c");
    }

    /**
     * @test
     */
    public function docblock()
    {
        # hash comment
        $this->assertTrue(1);
    }
}
test('pest name', function () { expect(1)->toBe(1); });
it('pest fn', fn () => expect(2)->toBe(2));
""",
    "lib.rs": """#[cfg(test)]
mod tests {
    #[test]
    fn plain() { assert_eq!(1, 1); }

    #[tokio::test]
    async fn lifetimes<'a>(x: &'a str) { let c = '}'; let s = r#"raw " }"#; assert!(!s.is_empty()); }

    /* nested /* comment */ still */
    #[test]
    #[should_panic]
    pub fn ghost() { panic!("x") }
}
""",
    "S.swift": """import XCTest
import Testing

final class FooTests: XCTestCase {
    func testOne() {
        XCTAssertEqual("a}", "a}")
        let s = "interp \\(1 + 2) end"
        _ = s
    }
}

@Test func swiftTesting() {
    #expect(1 == 1)
}

@Test("named", .tags(.x)) func second() { #expect("\\"") }
""",
}

REAL_JS = [
    "adopt-wording.test.mjs", "adr-108.test.mjs", "adr-debt-archive.test.mjs", "adr-lint-caches.test.mjs",
    "adr-lint-mutant-lane.test.mjs", "adr-next-duplicates.test.mjs", "adr-state-label.test.mjs",
    "adr-verify-background.test.mjs",
]


def write_inputs():
    if BODY.exists():
        shutil.rmtree(BODY)
    BODY.mkdir(parents=True)
    for name, text in HOSTILE.items():
        (BODY / name).write_bytes(text.encode("utf-8"))
    (BODY / "crlf.mjs").write_bytes(b"test('a', () => {\r\n  assert.ok(1);\r\n});\r\ntest('b', () => { /* x */ assert.ok(2) });\r\n")
    for name in REAL_JS:
        src = REPO / "tests" / name
        if src.exists() and src.stat().st_size < 60000:
            shutil.copy(src, BODY / name)
    for sub in ("go", "py"):
        for path in sorted((HERE / sub).glob("*")):
            if path.stat().st_size < 60000:
                shutil.copy(path, BODY / f"{sub}_{path.name}")


def sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def flags(suffix):
    return dict(python=suffix == ".py", go=suffix == ".go", php=suffix == ".php", rust=suffix == ".rs",
                shell=suffix in (".sh", ".bash"), swift=suffix == ".swift")


def cases():
    out = {}
    for path in sorted(BODY.glob("*")):
        try:
            source = path.read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            continue
        source = source.replace("\r\n", "\n").replace("\r", "\n")
        suffix = path.suffix.lower()
        f = flags(suffix)
        js = suffix in record._H2_JS_SUFFIXES
        entry = {"digests": {}, "names": {}}
        for hasher in ((1, 2, 3) if js else (1,)):
            ts = suffix in record._H2_TS_SUFFIXES
            jsx = hasher >= 3 and suffix in record.JSX_SUFFIXES
            digests = record._file_lock_digests(source, f["python"], f["go"], f["php"], f["rust"], f["shell"], f["swift"],
                                                hasher if js else 1, ts, jsx)
            entry["digests"][str(hasher)] = [list(d) for d in digests]
        entry["names"] = [] if js else record.extract_test_names(source, **f)
        # adr-lint's readers, for every name the lock reads
        names = [n for n, _ in entry["digests"]["1"]] + [n for n, _ in entry["digests"].get("2", [])]
        seen, rows = set(), []
        for n in names:
            if n in seen:
                continue
            seen.add(n)
            row = {"name": n}
            if js:
                row["title"] = lint.js_title_exists(source, n, suffix)
                row["can_fail"] = list(lint.js_body_can_fail(source, n, suffix))
                st, body = lint.js_test_body(source, n, suffix)
                row["body"] = [st, None if body is None else sha(body)]
            else:
                body = lint.test_body(source, n, python=suffix == ".py", php=suffix == ".php",
                                      swift=suffix == ".swift", rust=suffix == ".rs")
                row["body"] = None if body is None else sha(body)
                code = lint.code_only(source, python=suffix == ".py", swift=suffix == ".swift", rust=suffix == ".rs")
                row["code_sha"] = sha(code)
            rows.append(row)
        entry["rows"] = rows
        if js:
            masked, kinds, complete = record.js_reading(source, suffix)
            entry["reading"] = [sha(masked), complete]
        out[path.name] = entry
    return out


def main():
    write_inputs()
    (HERE / "body_fixtures.json").write_text(json.dumps(cases(), indent=0, sort_keys=True), encoding="utf-8")
    print("wrote", len(list(BODY.glob("*"))), "inputs")


if __name__ == "__main__":
    main()
