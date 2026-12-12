package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStdioRecoversBetweenRequests(t *testing.T) {
	input := strings.Join([]string{
		"  ",
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`[bad`,
		`{"id":2,"method":"ping"} trailing`,
		`{"jsonrpc":"2.0","method":"initialize","params":{"protocolVersion":"client"},"id":9007199254740993}`,
		`{"id":"call","method":"tools/call","params":{"name":"qh_adr_verify"}}`,
		`{"id":"last","method":"ping"}`,
	}, "\n")
	var out bytes.Buffer
	if code := Serve(strings.NewReader(input), &out, "test"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("unexpected replies: %s", out.String())
	}
	for i, s := range []string{`"code":-32700`, `"code":-32700`, `"id":9007199254740993`, `"code":-32602`, `"id":"last"`} {
		if !json.Valid([]byte(lines[i])) || !strings.Contains(lines[i], s) {
			t.Errorf("want %s in %s", s, lines[i])
		}
	}
	if !strings.Contains(lines[2], `"protocolVersion":"client"`) || !strings.Contains(lines[2], `"version":"test"`) {
		t.Fatal(lines[2])
	}
}

func TestOnlyValidatedReadCommandsAreStarted(t *testing.T) {
	s := server{run: func(c invocation) (string, error) { t.Fatalf("unexpected gate call: %+v", c); return "", nil }}
	if err := json.Unmarshal(registry, &s.tools); err != nil {
		t.Fatal(err)
	}
	if reply := s.answer([]byte(`{"method":"tools/call","params":{"name":"qh_adr_judge","arguments":{"rubric":true}}}`)); reply != nil {
		t.Fatalf("notification: %v", reply)
	}
	for _, tc := range []struct {
		name string
		args object
		code int
	}{
		{"qh_adr_verify", object{}, -32602},
		{"qh_spec_verify", object{}, -32602},
		{"qh_check", object{}, -32602},
		{"qh_adr_next", object{"all": true}, -32602},
		{"qh_adr_next", object{"path": ".", "json": "false"}, -32602},
		{"qh_adr_lint", object{"adr": ".", "fix": true}, -32602},
		{"qh_adr_debt", object{"dirs": []any{".", 0}}, -32602},
		{"qh_adr_context", object{"paths": []any{}}, -32603},
		{"qh_adr_show", object{"repo": ".", "node": "--help"}, -32603},
		{"qh_adr_retire_check", object{"active_root": "."}, -32603},
		{"qh_adr_judge", object{"rubric": false}, -32603},
	} {
		body, err := json.Marshal(object{"jsonrpc": "2.0", "id": "read", "method": "tools/call", "params": object{"name": tc.name, "arguments": tc.args}})
		if err != nil {
			t.Fatal(err)
		}
		reply := s.answer(body)
		failure, _ := reply["error"].(object)
		if failure["code"] != tc.code || reply["id"] != "read" {
			t.Errorf("%s returned %v", body, reply)
		}
	}
}

func TestFlagLikePathCannotEnableAWrite(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	name := "--fix"
	if err := os.WriteFile(name, []byte("# empty"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd, err := prepare("qh_adr_lint", object{"adr": name})
	if err != nil || cmd.gate != "adr-lint" || len(cmd.args) != 1 || !filepath.IsAbs(cmd.args[0]) || filepath.Base(cmd.args[0]) != name {
		t.Fatalf("command=%+v err=%v", cmd, err)
	}
	for _, code := range []int{0, 1, 3} {
		result, err := report(cmd, code, "a finding\r\n", "advice")
		if err != nil || !strings.Contains(result, fmt.Sprintf("adr-lint exit %d\nread: ", code)) || !strings.HasSuffix(result, "a finding\n\n\nadvice") {
			t.Errorf("exit %d text=%q err=%v", code, result, err)
		}
	}
	if _, err := report(cmd, 2, "", "cannot read\nextra"); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("missing failure: %v", err)
	}
}
