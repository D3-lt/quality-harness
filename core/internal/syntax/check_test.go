package syntax

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyntax(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		valid        bool
	}{
		{"example.json", "{\"message\":\"http://a//c\"}", true},
		{"example.json", "{\"k\":1,}", false},
		{"example.jsonc", "\ufeff{/* hi */ \"text\": \"/*//,}\\\"\" , // hi\u2028 }", true},
		{"example.jsonc", "{\"k\": [1,],}", true},
		{"example.jsonc", "{\u2028\"a\":1,\u2029}", true},
		{"example.jsonc", "// only", true},
		{"example.jsonc", "{/*unterminated", false},
		{"example.jsonc", "{\"x\":[1,,]}", false},
		{"bad.yaml", "key: [", false},
		{"good.yaml", "key: [true, false]", true},
		{"example.mjs", "export default await Promise.resolve(0)", true},
		{"example.mjs", "export const x = 1; return x", false},
		{"example.mjs", "export const x = 1; const bad = ;", false},
		{"example.cjs", "module.exports = 1; return", true},
		{"example.cjs", "#!/usr/bin/env node\nreturn 3", true},
		{"example.cjs", "const f = async () => await 1", true},
		{"example.cjs", "await Promise.resolve(1)", false},
		{"example.cjs", "var await = 1", true},
		{"example.cjs", "}\nfunction other() {", false},
		{"example.cjs", "export const x = 1", false},
		{"example.cjs", "const x = ;", false},
		{"example.js", "export const meta = {}; return await task()", true},
		{"example.py", "THRESHOLD = = 2\r\n", false},
		{"example.py", "def f(:\n    pass\n", false},
		{"example.py", "def f():\n", false},
		{"example.py", "def f():\nreturn 1\n", false},
		{"example.py", "match v:\n    case [a, b]: print(f'{a}')\n", true},
		{"example.py", "# coding: latin-1\ns = '\xe9'\n", true},
		{"example.py", "# coding: ascii\ns = '\xff'\n", false},
		{"example.py", "\ufeff# coding: latin-1\ns = 0\n", false},
		{"example.py", "\ufeff# coding: utf-8\ns = '🍎'\n", true},
		{"example.py", "\x00", false},
		{"example.ts", "const a: number = 1", true},
		{"example.tsx", "const x = <div>{1}</div>", true},
		{"example.tsx", "const x = <div>", false},
	} {
		checked, err := Check(tc.name, []byte(tc.source))
		if !checked || (err == nil) != tc.valid {
			t.Errorf("%s %q: checked=%v, err=%v, want valid=%v", tc.name, tc.source, checked, err, tc.valid)
		}
	}
}

func TestWorkflow(t *testing.T) {
	names, err := filepath.Glob("../../../plugin/workflows/*.js")
	if err != nil || len(names) == 0 {
		t.Fatal("missing workflow fixtures", err)
	}
	for _, name := range names {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := Workflow(name, body); err != nil {
			t.Error(err)
		}
	}
	for _, source := range []string{"export const meta$ = {}", "1; export const meta = {}", "return 1", "export const meta = {};export const second = {};", "export const meta = {}; return ("} {
		if err := Workflow("x.js", []byte(source)); err == nil {
			t.Errorf("accepted %q", source)
		}
	}
}

func TestJSONLocation(t *testing.T) {
	_, err := Check("x.jsonc", []byte("{\r\n/*\r\n*/\r\"bad\": }"))
	if err == nil || !strings.Contains(err.Error(), "line 4") {
		t.Fatalf("expected line 4, got %v", err)
	}
}
