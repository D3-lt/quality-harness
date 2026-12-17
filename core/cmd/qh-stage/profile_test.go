package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCoreProfile(t *testing.T) {
	full := tree{"skills/test/SKILL.md": {}, "agents/test.md": {}, "workflows/test.js": {}}
	for _, name := range []string{"LICENSE", "NOTICE", "plugin/.claude-plugin/plugin.json", "plugin/hooks/hooks.json", "plugin/scripts/qh-hook.sh"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if err := full.add(name, 0644, func() ([]byte, error) { return data, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := full.launchers(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, flag string
		core          bool
	}{
		{"4.99.0", "", false}, {"5.0.0", "", true}, {"10.2.3", "", true},
		{"4.0.0", "--core", true}, {"5.0.0", "--full", false},
	} {
		source := maps.Clone(full)
		source[".claude-plugin/plugin.json"] = entry{[]byte(`{"name":"quality-harness","version":"` + tc.version + `"}`), 0644}
		selected, version, err := source.profile(tc.flag)
		_, hasSkills := selected["skills/test/SKILL.md"]
		if err != nil || version != tc.version || hasSkills == tc.core || bytes.Contains(selected["hooks/hooks.json"].data, []byte("--guards")) != tc.core {
			t.Fatalf("version %s, flag %q: version %q, hasSkills %t, err %v", tc.version, tc.flag, version, hasSkills, err)
		}
	}
	broken := maps.Clone(full)
	broken[".claude-plugin/plugin.json"] = entry{[]byte(`{"name":"quality-harness","version":"5.x"}`), 0644}
	if _, _, err := broken.profile(""); err == nil {
		t.Fatal("selected a default from an invalid version")
	}
	core, _, err := full.profile("--core")
	if err != nil {
		t.Fatal(err)
	}
	keep := []string{"scripts/qh-hook.sh", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.txt"}
	for _, gate := range []string{"qh", "qh-check", "adr-verify", "adr-lint", "adr-next"} {
		keep = append(keep, "bin/"+gate, "bin/"+gate+".cmd")
	}
	if len(core) != len(keep)+2 {
		t.Fatalf("unexpected core contents: %d files", len(core))
	}
	for _, name := range keep {
		if len(core[name].data) == 0 || !reflect.DeepEqual(core[name], full[name]) {
			t.Errorf("%s missing or changed", name)
		}
	}
	const manifest = ".claude-plugin/plugin.json"
	var meta map[string]any
	if err := json.Unmarshal(core[manifest].data, &meta); err != nil || meta["name"] != "quality-harness" || meta["version"] == nil || meta["license"] != "Apache-2.0" || meta["experimental"] != nil {
		t.Fatalf("core manifest %s: %v", core[manifest].data, err)
	}
	const registry = "hooks/hooks.json"
	var got, want any
	if err := json.Unmarshal(core[registry].data, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash|PowerShell|Edit|Write|MultiEdit|NotebookEdit|mcp__mrw__mrw_write","hooks":[{"type":"command","command":"sh","args":["${CLAUDE_PLUGIN_ROOT}/scripts/qh-hook.sh","hook","PreToolUse","--guards"],"timeout":60}]}]}}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected core registration: %s", core[registry].data)
	}
	if bytes.Contains(full[registry].data, []byte("--guards")) || !bytes.Contains(full[registry].data, []byte("SessionStart")) {
		t.Fatal("changed the full profile")
	}

	for _, name := range []string{manifest, registry, "LICENSE", "NOTICE", "scripts/qh-hook.sh", "bin/qh.cmd", "bin/adr-lint"} {
		broken := maps.Clone(full)
		delete(broken, name)
		if _, _, err := broken.profile("--core"); err == nil {
			t.Errorf("accepted missing %s", name)
		}
	}
	for _, change := range [][2]string{{"Bash|PowerShell", "Bash"}, {"Bash|PowerShell", "Skill"}, {"qh-hook.sh", "different.sh"}, {`"command": "sh"`, `"command": "true"`}, {`"timeout": 60`, `"timeout": 0`}} {
		broken := maps.Clone(full)
		broken[registry] = entry{bytes.ReplaceAll(full[registry].data, []byte(change[0]), []byte(change[1])), 0644}
		if _, _, err := broken.profile("--core"); err == nil {
			t.Errorf("accepted replacement %q with %q", change[0], change[1])
		}
	}
}
