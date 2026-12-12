// Package syntax parses edited files and proposed mutations without executing
// their contents, project config, or an interpreter from the user's PATH.
package syntax

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/python"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
)

// Check returns false when no parser ran to completion. Only (true, non-nil)
// is a syntax finding. A parser limit or a broken reader is never a verdict.
func Check(name string, data []byte) (bool, error) {
	return CheckAs(name, data, strings.ToLower(filepath.Ext(name)))
}

// CheckAs allows a caller to choose a grammar independently of the name in
// diagnostics. Edited JSON permits comments, while a mutation can require JSON.
func CheckAs(name string, data []byte, ext string) (checked bool, err error) {
	defer parserFailure(&checked, &err)
	if ext == ".py" {
		return InspectPython(name, data, nil)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	switch ext {
	case ".json", ".jsonc":
		return true, checkJSON(name, data, ext == ".jsonc")
	case ".mjs", ".cjs", ".js":
		if ext == ".cjs" && bytes.HasPrefix(data, []byte("#!")) {
			if i := bytes.IndexByte(data, '\n'); i >= 0 {
				data = data[i:]
			} else {
				return true, nil
			}
		}
		err := javascript(name, data, ext)
		if err != nil && ext == ".js" && Workflow(name, data) == nil {
			return true, nil
		}
		return true, err
	case ".yaml", ".yml":
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		var doc any
		if err := decoder.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				return true, nil
			}
			return true, fmt.Errorf("%s: %w", name, err)
		}
		if err := decoder.Decode(&doc); !errors.Is(err, io.EOF) {
			return true, fmt.Errorf("%s: expected one YAML document", name)
		}
		return true, nil
	case ".workflow":
		return true, Workflow(name, data)
	case ".ts":
		return checkTree(name, data, typescript.Language(), nil)
	case ".tsx":
		return checkTree(name, data, tsx.Language(), nil)
	}
	return false, nil
}

func javascript(name string, data []byte, mode string) error {
	// CommonJS is the body of a synchronous function. Inline mode enables
	// top-level await, which belongs only to workflows and modules here.
	if mode == ".cjs" {
		data = append(append([]byte("function moduleBody(exports, require, module, __filename, __dirname) {\n"), data...), '\n', '}')
	}
	input := parse.NewInputBytes(data)
	defer input.Restore()
	tree, err := js.Parse(input, js.Options{Inline: mode == ".workflow"})
	var problem *parse.Error
	if errors.As(err, &problem) {
		line := problem.Line
		if mode == ".cjs" {
			line = max(1, line-1)
		}
		return fmt.Errorf("%s:%d:%d: SyntaxError: %s", name, line, problem.Column, problem.Message)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if mode == ".cjs" && len(tree.List) != 1 {
		return fmt.Errorf("%s: SyntaxError: unexpected closing brace in CommonJS body", name)
	}
	return nil
}

// Workflow is a single metadata export followed by an async function body.
// Remove exactly that export so a second one remains a parse error.
var header = regexp.MustCompile(`^[\s\p{Zs}\x{FEFF}]*(?:(?://[^\n]*|/\*(?s:.*?)\*/)[\s\p{Zs}\x{FEFF}]*)*(export )const meta\s*=`)

func Workflow(name string, source []byte) error {
	m := header.FindSubmatchIndex(source)
	if m == nil {
		return fmt.Errorf("%s: no `export const meta` header, so this is not a Workflow script", name)
	}
	return javascript(name, source[m[3]:], ".workflow")
}

var cookie = regexp.MustCompile(`^[ \t\f]*#.*?coding[:=][ \t]*([-_.a-zA-Z0-9]+)`)

var unsupportedCodec = errors.New("unsupported Python source encoding")

func pythonSource(data []byte) ([]byte, error) {
	data, bom := bytes.CutPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("source code string cannot contain null bytes")
	}
	lines := bytes.SplitN(data, []byte{'\n'}, 3)
	for _, line := range lines[:min(2, len(lines))] {
		if match := cookie.FindSubmatch(line); match != nil {
			name := strings.ToLower(strings.ReplaceAll(string(match[1]), "_", "-"))
			if name == "utf-8" || strings.HasPrefix(name, "utf-8-") {
				break
			}
			if bom {
				return nil, fmt.Errorf("encoding problem: %s with BOM", name)
			}
			if name == "utf8" {
				break
			}
			// Web encodings alias both ASCII and Latin-1 to Windows-1252.
			// A Python source cookie requests their actual byte ranges.
			switch name {
			case "ascii", "us-ascii", "us", "646":
				for _, c := range data {
					if c > 127 {
						return nil, errors.New("non-ASCII byte in ASCII source")
					}
				}
				return data, nil
			case "latin-1", "latin1", "iso-8859-1", "iso8859-1", "l1":
				return charmap.ISO8859_1.NewDecoder().Bytes(data)
			}
			enc, err := htmlindex.Get(name)
			if err != nil {
				return nil, fmt.Errorf("%w: %s", unsupportedCodec, name)
			}
			decoded, err := enc.NewDecoder().Bytes(data)
			if err != nil || bytes.Contains(decoded, []byte("\ufffd")) {
				return nil, fmt.Errorf("%w: could not decode %s without loss", unsupportedCodec, name)
			}
			return decoded, nil
		}
		if len(bytes.TrimSpace(line)) > 0 && !bytes.HasPrefix(bytes.TrimSpace(line), []byte("#")) {
			break
		}
	}
	if !utf8.Valid(data) {
		return nil, errors.New("invalid UTF-8 in Python source")
	}
	return data, nil
}

func parserFailure(checked *bool, err *error) {
	if fault := recover(); fault != nil {
		*checked = false
		*err = fmt.Errorf("could not complete syntax check: %v", fault)
	}
}

// InspectPython calls visit only with a complete syntax tree. Nodes are owned by
// the parser and are valid only until the callback returns.
func InspectPython(name string, data []byte, visit func(*ts.Node, *ts.Language, []byte)) (checked bool, err error) {
	defer parserFailure(&checked, &err)
	decoded, err := pythonSource(data)
	if errors.Is(err, unsupportedCodec) {
		return false, err
	}
	if err != nil {
		return true, fmt.Errorf("%s:1:1: SyntaxError: %w", name, err)
	}
	return checkTree(name, decoded, python.Language(), visit)
}

func checkTree(name string, data []byte, language *ts.Language, visit func(*ts.Node, *ts.Language, []byte)) (bool, error) {
	parser := ts.NewParser(language)
	parser.SetTimeoutMicros(5_000_000)
	parser.SetMemoryBudgetBytes(128 << 20)
	tree, err := parser.Parse(data)
	if err != nil {
		return false, err
	}
	defer tree.Release()
	state := tree.ParseRuntime()
	if state.RetryStopReason != ts.ParseStopNone || state.StopReason != ts.ParseStopAccepted && state.StopReason != ts.ParseStopTokenSourceEOF && state.StopReason != ts.ParseStopNoStacksAlive {
		return false, fmt.Errorf("parser stopped early (%s, retry %s)", state.StopReason, state.RetryStopReason)
	}
	n := tree.RootNode()
	if n == nil {
		return false, errors.New("parser returned no syntax tree")
	}
	if !n.HasError() {
		if int(n.EndByte()) < len(bytes.TrimRight(data, " \r\n\t")) {
			return false, errors.New("parser did not reach end of file")
		}
		// Tree-sitter deliberately accepts empty suites while a function
		// is being edited. Python requires a statement, even for an empty body.
		if language.Name == "python" {
			if block := emptySuite(n, language); block != nil {
				p := block.StartPoint()
				return true, fmt.Errorf("%s:%d:%d: SyntaxError: expected an indented block", name, p.Row+1, p.Column+1)
			}
		}
		if visit != nil {
			visit(n, language, data)
		}
		return true, nil
	}
	// Report the smallest error span instead of blaming the entire module.
	for !n.IsMissing() && !n.IsError() {
		var next *ts.Node
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); c.HasError() || c.IsMissing() || c.IsError() {
				next = c
				break
			}
		}
		if next == nil {
			break
		}
		n = next
	}
	pos := n.StartPoint()
	line := bytes.Split(data, []byte{'\n'})
	msg := fmt.Sprintf("%s:%d:%d: SyntaxError: invalid syntax", name, pos.Row+1, pos.Column+1)
	if int(pos.Row) < len(line) {
		msg += "\n" + strings.TrimRight(string(line[pos.Row]), " \t\r")
	}
	return true, errors.New(msg)
}

func emptySuite(root *ts.Node, language *ts.Language) *ts.Node {
	stack := []*ts.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		body := false
		for i := n.ChildCount() - 1; i >= 0; i-- {
			child := n.Child(i)
			if child != nil && child.IsNamed() && !child.IsExtra() {
				body = true
				stack = append(stack, child)
			}
		}
		if !body && n.Type(language) == "block" {
			return n
		}
	}
	return nil
}
