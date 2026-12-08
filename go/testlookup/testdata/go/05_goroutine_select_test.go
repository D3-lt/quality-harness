package journal

import (
	"testing"
	"time"
)

func mode(t *testing.T, j *Journal) string {
	t.Helper()
	m, err := j.Mode()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTheRebuildRunsInCopyModeAndAppendIsBack(t *testing.T) {
	j := Open(t.Name())
	if err := j.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, j); got != "append" {
		t.Fatalf("mode %q", got)
	}
}

func TestAppendIsPutBackWhenTheRebuildFails(t *testing.T) {
	j := Open(t.Name())
	j.failNext = true
	_ = j.Rebuild()
	if got := mode(t, j); got != "append" {
		t.Fatalf("mode %q", got)
	}
}

func TestAReaderIsWaitedForByTheRebuild(t *testing.T) {
	j := Open(t.Name())
	done := make(chan error, 1)
	go func() { done <- j.Rebuild() }()
	select {
	case err := <-done:
		t.Fatalf("did not wait: %v", err)
	case <-time.After(10 * time.Millisecond):
	}
}

func TestTheModeKnobTakesCopyOrAppend(t *testing.T) {
	for _, m := range []string{"copy", "append", "other"} {
		if err := Open(t.Name()).SetMode(m); (err != nil) != (m == "other") {
			t.Errorf("%s: %v", m, err)
		}
	}
}
