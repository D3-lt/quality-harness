package report

import "adrlint/textx"

// visible is textx.Visible (record.visible): invisible characters not named in keep as `\u{hex}`.
func visible(text, keep string) string {
	return textx.Visible(textx.VisibleIn{Text: text, Keep: keep}).Text
}

// oneLine is adr-lint's one_line: a value printed as one line.
func oneLine(text string) string { return visible(text, "") }
