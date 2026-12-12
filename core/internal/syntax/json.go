package syntax

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// Mask comments and trailing commas in place on a copy. JSON diagnostics then
// refer to the original file's lines and strings retain their literal contents.
func checkJSON(name string, data []byte, comments bool) error {
	if comments {
		data = bytes.Clone(data)
		quote, comma := false, -1
		var previous byte
		for i := 0; i < len(data); i++ {
			c := data[i]
			if quote {
				if c == '\\' {
					i++
				} else if c == '"' {
					quote = false
				}
				continue
			}
			if jsSeparator(data[i:]) {
				copy(data[i:], "  \n")
				i += 2
				continue
			}
			if c == '/' && i+1 < len(data) && (data[i+1] == '/' || data[i+1] == '*') {
				block := data[i+1] == '*'
				start := i
				i += 2
				for i < len(data) {
					if block {
						if data[i] == '*' && i+1 < len(data) && data[i+1] == '/' {
							i += 2
							break
						}
					} else if data[i] == '\n' || data[i] == '\r' {
						break
					} else if jsSeparator(data[i:]) {
						break
					}
					i++
				}
				if block && (i-start < 4 || data[i-2] != '*' || data[i-1] != '/') {
					return jsonProblem(name, data, start, "unterminated block comment")
				}
				for j := start; j < i; j++ {
					if data[j] != '\n' && data[j] != '\r' {
						data[j] = ' '
					}
				}
				i--
				continue
			}
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				continue
			}
			if comma >= 0 && (c == ']' || c == '}') {
				data[comma] = ' '
			}
			comma = -1
			if c == ',' && previous != '[' && previous != '{' && previous != ',' {
				comma = i
			}
			quote = c == '"'
			previous = c
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil
		}
	}
	var out json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		if e, ok := err.(*json.SyntaxError); ok {
			return jsonProblem(name, data, max(0, int(e.Offset)-1), e.Error())
		}
		return err
	}
	return nil
}

func jsSeparator(data []byte) bool {
	return len(data) >= 3 && data[0] == 0xe2 && data[1] == 0x80 && (data[2] == 0xa8 || data[2] == 0xa9)
}

func jsonProblem(name string, data []byte, offset int, reason string) error {
	before := bytes.ReplaceAll(data[:offset], []byte("\r\n"), []byte("\n"))
	before = bytes.ReplaceAll(before, []byte{'\r'}, []byte{'\n'})
	line := bytes.Count(before, []byte{'\n'}) + 1
	col := utf8.RuneCount(before[bytes.LastIndexByte(before, '\n')+1:]) + 1
	return fmt.Errorf("%s: %s at line %d column %d", name, reason, line, col)
}
