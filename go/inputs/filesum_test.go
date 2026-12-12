package inputs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileSumSeesChangesAcrossBufferBoundaries(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tool")
	for _, data := range []string{"", strings.Repeat("x\xff", 1000000), strings.Repeat("x\xff", 999999) + "x\xfe"} {
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got := FileSum(p); got != Sum256(data) {
			t.Fatalf("size %d: %s", len(data), got)
		}
	}
}
func BenchmarkFileSum(b *testing.B) {
	p := filepath.Join(b.TempDir(), "tool")
	data := strings.Repeat("native\xff\x00", 1<<21)
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		b.Fatal(err)
	}
	want := Sum256(data)
	b.ReportAllocs()
	for b.Loop() {
		if got := FileSum(p); got != want {
			b.Fatal(got)
		}
	}
}
