// Package mcp serves the read-only, path-addressed gate tools (ADR-012).
// The session resources served by "qh mcp" have a different contract (ADR-114).
package mcp

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
)

// The manifest carries descriptions and argument schemas, never executable names.
//
//go:embed tools.json
var registry []byte

const instructions = "These tools run the quality-harness gates over an ADR corpus you name by path. They only read. A gate that finds problems returns them as content with its exit code: findings are ADVICE, never a refusal, so report them and let the work proceed. The error channel means the gate COULD NOT RUN — a missing path, a gate that is not installed, a gate that exited its own could-not-run code — which is not the same answer as finding nothing. The two gates that record evidence, because they execute text the corpus supplies, are deliberately absent and cannot be enabled."

type object = map[string]any

type property struct {
	Type        string    `json:"type"`
	Description string    `json:"description,omitempty"`
	Items       *property `json:"items,omitempty"`
	MinItems    int       `json:"minItems,omitempty"`
}

type schema struct {
	Type       string              `json:"type"`
	Properties map[string]property `json:"properties"`
	Required   []string            `json:"required,omitempty"`
	Additional bool                `json:"additionalProperties"`
}

type tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Schema      schema `json:"inputSchema"`
	Annotations object `json:"annotations"`
}

func (s schema) validate(args object) string {
	var extra, missing []string
	for key := range args {
		if _, ok := s.Properties[key]; !ok {
			extra = append(extra, "'"+key+"'")
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return "this tool declares no argument named " + strings.Join(extra, ", ")
	}
	for _, key := range s.Required {
		if _, ok := args[key]; !ok {
			missing = append(missing, "'"+key+"'")
		}
	}
	if len(missing) > 0 {
		return "this tool requires " + strings.Join(missing, ", ")
	}
	for key, value := range args {
		p := s.Properties[key]
		ok := false
		switch p.Type {
		case "string":
			_, ok = value.(string)
		case "boolean":
			_, ok = value.(bool)
		case "array":
			items, isArray := value.([]any)
			ok = isArray
			if ok && len(items) < p.MinItems {
				return fmt.Sprintf("'%s' needs at least %d item(s)", key, p.MinItems)
			}
			for _, v := range items {
				if _, valid := v.(string); !valid {
					return "'" + key + "' must contain only strings"
				}
			}
		}
		if !ok {
			return fmt.Sprintf("'%s' must be a %s", key, p.Type)
		}
	}
	return ""
}

type server struct {
	version string
	tools   []tool
	run     func(invocation) (string, error)
}

// Serve consumes one JSON-RPC message per line. A broken request does not
// contaminate the next response, and notifications never execute a gate.
func Serve(in io.Reader, out io.Writer, version string) int {
	s := server{version: version, run: execute}
	if err := json.Unmarshal(registry, &s.tools); err != nil {
		return 2
	}
	for i, t := range s.tools {
		s.tools[i].Annotations = object{"readOnlyHint": true, "title": t.Name}
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	write := json.NewEncoder(out)
	write.SetEscapeHTML(false)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if reply := s.answer(line); reply != nil {
			if err := write.Encode(reply); err != nil {
				return 1
			}
		}
	}
	if scanner.Err() != nil {
		return 1
	}
	return 0
}

func (s server) answer(line []byte) object {
	var value any
	// An opaque numeric id must survive even when it cannot fit in a float64.
	d := json.NewDecoder(bytes.NewReader(line))
	d.UseNumber()
	var id any
	fail := func(code int, message string) object {
		return object{"jsonrpc": "2.0", "id": id, "error": object{"code": code, "message": message}}
	}
	ok := func(result object) object { return object{"jsonrpc": "2.0", "id": id, "result": result} }
	if d.Decode(&value) != nil || d.Decode(new(any)) != io.EOF {
		return fail(-32700, "could not parse this line as JSON")
	}
	msg, isObject := value.(object)
	if !isObject {
		return fail(-32600, "a request must be a JSON object")
	}
	var present bool
	if id, present = msg["id"]; !present {
		return nil
	}
	method, named := msg["method"].(string)
	if !named {
		return fail(-32600, "a request must name a method")
	}
	params, _ := msg["params"].(object)
	if params == nil && msg["params"] != nil {
		return fail(-32602, "params must be a JSON object")
	}
	switch method {
	case "initialize":
		protocol, _ := params["protocolVersion"].(string)
		if protocol == "" {
			protocol = "2025-06-18"
		}
		return ok(object{"protocolVersion": protocol, "capabilities": object{"tools": object{"listChanged": false}},
			"serverInfo": object{"name": "quality-harness", "version": s.version}, "instructions": instructions})
	case "ping":
		return ok(object{})
	case "tools/list":
		return ok(object{"tools": s.tools})
	case "tools/call":
		name, _ := params["name"].(string)
		i := slices.IndexFunc(s.tools, func(t tool) bool { return t.Name == name })
		if i < 0 {
			return fail(-32602, fmt.Sprintf("no tool named '%s' is registered", name))
		}
		args, _ := params["arguments"].(object)
		if args == nil && params["arguments"] != nil {
			return fail(-32602, "arguments must be a JSON object")
		}
		if problem := s.tools[i].Schema.validate(args); problem != "" {
			return fail(-32602, problem)
		}
		cmd, err := prepare(name, args)
		if err != nil {
			return fail(-32603, "could not run: "+err.Error())
		}
		body, err := s.run(cmd)
		if err != nil {
			return fail(-32603, "could not run: "+err.Error())
		}
		return ok(object{"content": []object{{"type": "text", "text": body}}, "isError": false})
	default:
		return fail(-32601, fmt.Sprintf("this server does not implement '%s'", method))
	}
}
