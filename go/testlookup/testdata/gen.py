#!/usr/bin/env python3
"""Fixture generator for go/testlookup: runs the Python originals (plugin/lib/record.py,
plugin/bin/adr-lint) over the files in testdata/go and testdata/py and over hand-written
hostile inputs, and saves their answers to testdata/fixtures.json. The Go tests compare.

    python3 -I go/testlookup/testdata/gen.py        (rewrites fixtures.json)
"""
import hashlib
import importlib.machinery
import importlib.util
import json
import re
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

GO_DIR = HERE / "go"
PY_DIR = HERE / "py"


def sha(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def write_hostile_python():
    """Files whose bytes a hand editor would mangle: form feed, U+2028, CRLF, lone CR."""
    (PY_DIR / "91_splitlines.py").write_bytes(
        ("def test_ff():\n    x = '  inside'\n    # \x0c form feed\n    return x\n\n"
         "def test_after():\n    return 2\n").encode("utf-8"))
    (PY_DIR / "92_crlf.py").write_bytes(
        b"def test_crlf():\r\n    return 1\r\n\r\ndef test_cr():\r    return 2\r"
        b"def test_tail():\r\n    return 3\r\n")


def go_cases():
    out = {}
    for path in sorted(GO_DIR.glob("*.go")):
        try:
            text = path.read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            continue
        out[path.name] = {
            "names": record.extract_test_names(text, go=True),
            "func": [list(x) for x in record._iter_go_func_tests(text)],
            "method": [list(x) for x in record._iter_go_method_tests(text)],
            "truns": [list(x) for x in record._iter_go_t_runs(text)],
            "code_sha": sha(lint.scan_code_only(text)),
            "code_hash_sha": sha(lint.scan_code_only(text, hash_comments=True)),
            "code_swift_sha": sha(lint.scan_code_only(text, hash_comments=True, swift=True)),
        }
    return out


def py_cases():
    out = {}
    for path in sorted(PY_DIR.glob("*.py")):
        try:
            text = path.read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            continue
        names, bodies = record._python_functions(text)
        out[path.name] = {
            "names": list(names),
            "bodies": {k: list(v) for k, v in bodies.items()},
            "extract": record.extract_test_names(text, python=True),
        }
    return out


SCAN_SNIPPETS = [
    "", "x", "// c\nfunc TestA() {}\n", "/* a\nb */ func TestB() {}", "s := \"//not\" // real\n",
    "`raw // x\n` func", "'\\'' x", "\"unterminated\nnext", "a /* open", "# hash\ncode",
    "#[derive] x # y", "#expect(x) #require(y) #expected #require_x #requires", "#expect", "#require",
    "x\\\"y \"\\\"z\" w", "é // ü\nä", "  // a\r\nb", "/* */*/ x", "//", "/", "`", "\"",
]

ACCEPT_SNIPPETS = [
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "set -o pipefail\ngo test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "\n\nset -o pipefail\n\ngo test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt\n",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestB' out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -qF 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -qE 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -qF 'PASS: TestA' out.txt && ! grep -qF '[no test files]' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt && ! grep -q 'no test files' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt && ! grep -qE '\\[no test files\\]' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -qF 'PASS: TestA' out.txt && ! grep -qF 'no test files' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt && ! grep -q 'something else' out.txt",
    "go test ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -run TestA ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -run=TestA ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -json ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -race -short -failfast ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -race=true ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -count=1 ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -args ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -exec=foo ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./pkg/... ./cmd/x . ./pkg/... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./.. 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./ 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./a/./b ./a//b ./a/b/ 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./.../x 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./é 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./a_b-c.d 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee /dev/null && grep -q 'PASS: TestA' /dev/null",
    "go test -v ./... 2>&1 | tee -a out.txt && grep -q 'PASS: TestA' -a",
    "go test -v ./... 2>&1 | tee CON && grep -q 'PASS: TestA' CON",
    "go test -v ./... 2>&1 | tee nul.txt && grep -q 'PASS: TestA' nul.txt",
    "go test -v ./... 2>&1 | tee com1 && grep -q 'PASS: TestA' com1",
    "go test -v ./... 2>&1 | tee com0 && grep -q 'PASS: TestA' com0",
    "go test -v ./... 2>&1 | tee dir/lpt9.log && grep -q 'PASS: TestA' dir/lpt9.log",
    "go test -v ./... 2>&1 | tee dir/ && grep -q 'PASS: TestA' dir/",
    "go test -v ./... 2>&1 | tee ../out.txt && grep -q 'PASS: TestA' ../out.txt",
    "go test -v ./... 2>&1 | tee ~/out.txt && grep -q 'PASS: TestA' ~/out.txt",
    "go test -v ./... 2>&1 | tee 'my out.txt' && grep -q 'PASS: TestA' 'my out.txt'",
    "go test -v ./... 2>&1 | tee \"out.txt\" && grep -q 'PASS: TestA' \"out.txt\"",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' other.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt || true",
    "go test -v ./... 2>&1 | tee out.txt; grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q \"PASS: TestA\" out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q \"PASS: $X\" out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q `echo` out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: Test' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: Test_x1' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: Testing' out.txt && grep -q 'PASS: Test9' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q ' PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestAé' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go　test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go testé -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test\t-v\t./...\t2>&1\t|\ttee\tout.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1|tee out.txt&&grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && ! grep -q 'no test files' out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt &&\ngrep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt\n&& grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt\ngrep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt\r\n",
    "go test -v ./... 2>&1 | tee out.txt \\\n && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt # c",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: Test*' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && (grep -q 'PASS: TestA' out.txt)",
    "go test -v ./... 2>&1 | tee out.txt & grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt &&",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q \"PASS: TestA\\\" out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q \"PA\\SS: TestA\" out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: '\"TestA\" out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q '' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q PASS:\\ TestA out.txt",
    "go test -v ./... 2>&1 | tee out.txt && ! ! grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && !grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -qi 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -e 'PASS: TestA' out.txt",
    "go test -v -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v=true ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -short=true ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v -bench . ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt out2.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee 'out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v > x ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && echo go test && grep -q 'PASS: TestA' out.txt",
    "set -o pipefail && go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "set -o pipefail\nset -o pipefail\ngo test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt\x0bgrep -q 'x' out.txt",
    "go test -v ./... 2>&1 | tee out.txt && grep -q 'PASS: TestA' out.txt ",
    "", "   ", "go test", "echo hi",
]

# Acceptance fences of this repo's own records and fixture corpora that mention go test.
_FENCE = re.compile(r"^```(?:bash|sh|shell)[^\n]*\n(.*?)^```", re.S | re.M)


def real_acceptances():
    found = []
    for base in (REPO / "docs" / "adr", REPO / "tests" / "fixtures"):
        for md in sorted(base.rglob("*.md")):
            try:
                text = md.read_text(encoding="utf-8")
            except UnicodeDecodeError:
                continue
            for m in _FENCE.finditer(text):
                if "go test" in m.group(1):
                    found.append(m.group(1))
    return found


def fence_json(fence):
    if fence is None:
        return None
    return {
        "scopes": [[d, list(p), r] for d, p, r in fence["scopes"]],
        "required": list(fence["required"]),
        "rejects": fence["rejects_no_test_files"],
    }


SCOPES = [(".", (), False), ("./...", (), True), ("./a", ("a",), False), ("./a/...", ("a",), True),
          ("./a/b", ("a", "b"), False), ("./A/B/...", ("A", "B"), True), ("./a/b/c", ("a", "b", "c"), False)]
PATHS = ["x_test.go", "a/x_test.go", "a/b/x_test.go", "a/b/c/x_test.go", "A/B/x_test.go", "./a/x_test.go",
         "a\\b\\x_test.go", "../x_test.go", "a/../x_test.go", "/abs/x_test.go", "a//b/x_test.go",
         "a/./b/x_test.go", "", "a/", "a/b", "./x_test.go", "é/x_test.go"]
PLATFORMS = ["linux", "darwin", "win32", "cygwin", "freebsd"]
PATTERNS = ["PASS: TestA", "PASS: Test_a1", "PASS: Test", "PASS: Test1", "PASS: TestA ", " PASS: TestA", "PASS: TestA\n",
            "PASS: TestA(sub)", "PASS: Testing", "PASS:TestA", "PASS: Testé", "FAIL: TestA", "PASS: testA", ""]


def main():
    write_hostile_python()
    accept = list(ACCEPT_SNIPPETS) + real_acceptances()
    accept_out = [{"acc": a, "fence": fence_json(lint._parse_go_acceptance(a))} for a in accept]
    scopes = {(d, tuple(p), r) for d, p, r in SCOPES}
    for case in accept_out:
        if case["fence"]:
            for d, p, r in case["fence"]["scopes"]:
                scopes.add((d, tuple(p), r))
    selects = []
    for scope in sorted(scopes):
        for path in PATHS:
            for platform in PLATFORMS:
                selects.append({"scope": [scope[0], list(scope[1]), scope[2]], "path": path, "platform": platform,
                                "want": lint._go_package_selects(scope, path, platform)})
    go = go_cases()
    names = sorted({n for c in go.values() for n in c["names"] if n.startswith(("Test", "Fuzz"))} | {"TestNope"})
    tracked = sorted(go) + ["missing_test.go", "../x_test.go", "/abs_test.go", "sub\\" + sorted(go)[0],
                            "notatest.go", "a/../" + sorted(go)[1], "./" + sorted(go)[2]]
    found = lint._go_direct_test_definitions(GO_DIR, tracked, names)
    fixtures = {
        "go": go,
        "py": py_cases(),
        "scan": [{"text": t, "hash": h, "swift": s, "want": lint.scan_code_only(t, h, s)}
                 for t in SCAN_SNIPPETS for h in (False, True) for s in (False, True)],
        "accept": accept_out,
        "selects": selects,
        "markers": [{"pattern": p, "want": lint._go_pass_marker(p)} for p in PATTERNS],
        "direct": {"tracked": tracked, "names": names, "want": found},
    }
    (HERE / "fixtures.json").write_text(json.dumps(fixtures, ensure_ascii=True, sort_keys=True, indent=0), encoding="utf-8")
    print("go", len(go), "py", len(fixtures["py"]), "accept", len(accept_out), "selects", len(selects),
          "scan", len(fixtures["scan"]), "markers", len(PATTERNS), "direct names", len(names))


if __name__ == "__main__":
    main()
