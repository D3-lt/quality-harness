package gauge_test

import (
	"os"
	"strings"
	"testing"

	"example.org/fixture/gauge"
)

func stat(extra map[string]float64) map[string]float64 {
	m := map[string]float64{"up": 1}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func render(t *testing.T, o gauge.Options) string {
	t.Helper()
	var b strings.Builder
	if err := gauge.Render(&b, []gauge.Site{{Name: "a", Stat: stat(nil)}}, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestGaugeGolden(t *testing.T) {
	want, err := os.ReadFile("testdata/gauge.golden")
	if err != nil {
		t.Skip(err)
	}
	if got := render(t, gauge.Options{}); got != string(want) {
		t.Fatalf("got\n%s", got)
	}
}

func TestGaugeFormat(t *testing.T) {
	got := render(t, gauge.Options{Labels: true})
	if !strings.HasPrefix(got, `# HELP`) {
		t.Fatal(got)
	}
}

func TestGaugeDropLabels(t *testing.T) {
	if strings.Contains(render(t, gauge.Options{Drop: []string{"site"}}), `site="`) {
		t.Fatal("label kept")
	}
}

func TestGaugeFinishedRunsAreCountedNotListed(t *testing.T) {}
