module github.com/D3-lt/quality-harness/core

go 1.27

require (
	adrlint v0.0.0
	github.com/odvcencio/gotreesitter v0.59.0
	github.com/tdewolff/parse/v2 v2.25.0
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/sys v0.42.0
	golang.org/x/text v0.14.0
)

replace adrlint => ../go
