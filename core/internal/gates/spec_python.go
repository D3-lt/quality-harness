package gates

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"

	"github.com/D3-lt/quality-harness/core/internal/syntax"
)

// Python selectors can bind to a module-level function, or a method
// directly inside a Test* class or TestCase subclass. Nested functions,
// strings and examples in comments are never candidates.
func pythonDefinition(path string, source []byte, selector string) (testVerdict, string) {
	parts := strings.Split(selector, "::")
	for i, part := range parts {
		parts[i], _, _ = strings.Cut(part, "[")
	}
	target := strings.Join(parts, "::")
	found := false
	checked, err := syntax.InspectPython(path, source, func(root *ts.Node, lang *ts.Language, data []byte) {
		definition := func(node *ts.Node) *ts.Node {
			if node.Type(lang) == "decorated_definition" {
				return node.ChildByFieldName("definition", lang)
			}
			return node
		}
		name := func(node *ts.Node) string { return node.ChildByFieldName("name", lang).Text(data) }
		method := func(node *ts.Node, prefix string) bool {
			if node.Type(lang) != "function_definition" {
				return false
			}
			n := name(node)
			return strings.HasPrefix(n, "test") && prefix+n == target
		}
		for i := 0; i < root.ChildCount() && !found; i++ {
			node := definition(root.Child(i))
			if method(node, "") {
				found = true
				break
			}
			if node.Type(lang) != "class_definition" {
				continue
			}
			class := name(node)
			collectable := strings.HasPrefix(class, "Test")
			if bases := node.ChildByFieldName("superclasses", lang); bases != nil {
				for j := 0; j < bases.ChildCount() && !collectable; j++ {
					base := bases.Child(j)
					if base.Type(lang) == "attribute" {
						base = base.ChildByFieldName("attribute", lang)
					}
					collectable = base.Type(lang) == "identifier" && base.Text(data) == "TestCase"
				}
			}
			if !collectable {
				continue
			}
			body := node.ChildByFieldName("body", lang)
			for j := 0; body != nil && j < body.ChildCount() && !found; j++ {
				found = method(definition(body.Child(j)), class+"::")
			}
		}
	})
	if !checked {
		reason := "the parser could not inspect the whole file"
		if err != nil {
			reason = err.Error()
		}
		return unknown, "could not check '" + selector + "': " + reason + ", so a test there is UNPROVEN, not missing"
	}
	if err != nil {
		why, _, _ := strings.Cut(err.Error(), "\n")
		if _, msg, ok := strings.Cut(why, "SyntaxError: "); ok {
			why = msg
		}
		return absent, "Python source does not parse: " + why
	}
	if found {
		return observed, ""
	}
	return absent, "no Python test definition for '" + selector + "'"
}
