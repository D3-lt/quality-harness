package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// Both installers select the profile from the same manifest. A release must
// depend only on the archived revision, never the build host's environment.
func (t tree) profile(flag string) (tree, string, error) {
	const manifest = ".claude-plugin/plugin.json"
	var meta struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Author      struct {
			Name string `json:"name"`
		} `json:"author"`
		License string `json:"license"`
	}
	if err := json.Unmarshal(t[manifest].data, &meta); err != nil || meta.Name != "quality-harness" {
		return nil, "", fmt.Errorf("invalid plugin manifest")
	}
	parts := regexp.MustCompile(`^([0-9]+)\.[0-9]+\.[0-9]+$`).FindStringSubmatch(meta.Version)
	if parts == nil {
		return nil, "", fmt.Errorf("invalid plugin version")
	}
	major, err := strconv.Atoi(parts[1])
	if err != nil {
		return nil, "", fmt.Errorf("invalid plugin version: %w", err)
	}
	if flag == "--full" || (flag == "" && major < 5) {
		return t, meta.Version, nil
	}

	// Require an explicit choice before any new plugin content joins core.
	core := tree{}
	keep := []string{"scripts/qh-hook.sh", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.txt"}
	for _, gate := range []string{"qh", "qh-check", "adr-verify", "adr-lint", "adr-next"} {
		keep = append(keep, "bin/"+gate, "bin/"+gate+".cmd")
	}
	for _, name := range keep {
		if len(t[name].data) == 0 {
			return nil, "", fmt.Errorf("missing required plugin file: %s", name)
		}
		core[name] = t[name]
	}
	meta.Description = "Evidence commands and reviewer and ledger guards for Claude Code."
	// qh-hook.sh reads the version from its own line.
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, "", err
	}
	core[manifest] = entry{append(data, '\n'), 0644}

	const registry = "hooks/hooks.json"
	data, err = coreHooks(t[registry].data)
	if err != nil {
		return nil, "", err
	}
	core[registry] = entry{append(data, '\n'), 0644}
	return core, meta.Version, nil
}

// Select the actual guard registration. A narrower matcher or a changed
// command needs review before we can promise the same two refusals.
func coreHooks(data []byte) ([]byte, error) {
	const critical = "Bash|PowerShell|Edit|Write|MultiEdit|NotebookEdit|mcp__mrw__mrw_write"
	var registry struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &registry); err != nil {
		return nil, err
	}
	type group struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Timeout int      `json:"timeout"`
		} `json:"hooks"`
	}
	var groups []group
	dec := json.NewDecoder(bytes.NewReader(registry.Hooks["PreToolUse"]))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&groups); err != nil {
		return nil, fmt.Errorf("invalid PreToolUse hooks: %w", err)
	}
	var guards []group
	for _, g := range groups {
		if g.Matcher == "Skill" {
			continue
		}
		if g.Matcher != critical || len(g.Hooks) != 1 || len(guards) != 0 {
			return nil, fmt.Errorf("unexpected PreToolUse matcher or hook count")
		}
		cmd := &g.Hooks[0]
		if cmd.Type != "command" || cmd.Command != "sh" || cmd.Timeout <= 0 || !slices.Equal(cmd.Args, []string{"${CLAUDE_PLUGIN_ROOT}/scripts/qh-hook.sh", "hook", "PreToolUse"}) {
			return nil, fmt.Errorf("unexpected PreToolUse guard command")
		}
		cmd.Args = append(cmd.Args, "--guards")
		guards = append(guards, g)
	}
	if len(guards) == 0 {
		return nil, fmt.Errorf("missing PreToolUse guard")
	}
	return json.MarshalIndent(map[string]map[string][]group{"hooks": {"PreToolUse": guards}}, "", "  ")
}
