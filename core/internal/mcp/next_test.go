package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNextCompactTools(t *testing.T) {
	root := filepath.Clean(t.TempDir())
	record := filepath.Join(root, "ADR-112.md")
	if err := os.WriteFile(record, []byte("# ADR-112"), 0600); err != nil {
		t.Fatal(err)
	}
	const ref = "ADR-112/T1"
	const data = `{"done":2,"blocked":1,"stopped":0,"inspect_evidence":[],"needs_person":[],"review_command":[]}`
	var calls []invocation
	s := server{run: func(c invocation) (string, error) {
		calls = append(calls, c)
		return report(c, 3, data, "")
	}}
	if err := json.Unmarshal(registry, &s.tools); err != nil {
		t.Fatal(err)
	}
	call := func(args object) object {
		t.Helper()
		calls = nil
		body, err := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": object{"name": "qh_adr_next", "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		return s.answer(body)
	}
	for _, tc := range []struct {
		args object
		want []string
	}{
		{object{"path": root + string(os.PathSeparator) + ".", "brief": true}, []string{root, "--brief"}},
		{object{"path": root, "task": ref}, []string{root, "--task", ref}},
		{object{"path": root, "brief": false, "task": ref, "json": true}, []string{root, "--task", ref, "--json"}},
		{object{"path": root, "all": false, "brief": true, "json": true}, []string{root, "--brief", "--json"}},
		{object{"path": record, "all": true, "json": true}, []string{record, "--all", "--json"}},
	} {
		reply := call(tc.args)
		if len(calls) != 1 || calls[0].gate != "adr-next" || !slices.Equal(calls[0].args, tc.want) ||
			!slices.Equal(calls[0].paths, tc.want[:1]) {
			t.Errorf("%v routed to %+v, want adr-next %q: %v", tc.args, calls, tc.want, reply)
			continue
		}
		result := reply["result"].(object)
		text := result["content"].([]object)[0]["text"].(string)
		if result["isError"] != false || !strings.HasPrefix(text, "adr-next exit 3\n") || !strings.HasSuffix(text, "\n\n"+data) {
			t.Errorf("no ready tasks must be ordinary content: %v", reply)
		}
	}
	reject := func(args object, want int) {
		t.Helper()
		reply := call(args)
		problem, _ := reply["error"].(object)
		if len(calls) != 0 || problem["code"] != want {
			t.Errorf("%v: want %d without a gate call, got %v and %+v", args, want, reply, calls)
		}
	}
	reject(object{"brief": true}, -32602)
	reject(object{"path": root, "brief": "true"}, -32602)
	reject(object{"path": root, "task": true}, -32602)
	reject(object{"path": record, "brief": true}, -32603)
	reject(object{"path": record, "task": ref}, -32603)
	reject(object{"path": filepath.Join(root, "absent"), "brief": true}, -32603)
	reject(object{"path": root, "brief": true, "task": ref}, -32603)
	reject(object{"path": root, "brief": true, "all": true}, -32603)
	reject(object{"path": root, "task": ref, "all": true}, -32603)
	for _, bad := range []string{"", "--help", "--batch", "T1", "ADR-112", "../" + ref, ref + "/extra", ref + " --all", record, `ADR-112\T1`} {
		reject(object{"path": root, "task": bad}, -32603)
	}
	// Compact exit 1 means no reliable answer. Existing calls keep their
	// direct gate output, including exit 1, as ordinary content.
	s.run = func(c invocation) (string, error) { return report(c, 1, "", "unreadable") }
	for _, args := range []object{{"path": root, "brief": true}, {"path": root, "task": ref}} {
		reply := call(args)
		problem, _ := reply["error"].(object)
		message, _ := problem["message"].(string)
		if problem["code"] != -32603 || !strings.Contains(message, "adr-next exit 1") || !strings.Contains(message, "unreadable") {
			t.Errorf("%v lost the failure: %v", args, reply)
		}
	}
	if reply := call(object{"path": root}); reply["result"] == nil {
		t.Errorf("legacy error handling changed: %v", reply)
	}
}
