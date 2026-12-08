package p

import "testing"

func TestA(t *testing.T) {
	s := `raw // not a comment { `
	if s == "" {
		t.Fatal("x") // trailing
	}
}

// func TestCommented(t *testing.T) {}

func (r *R) TestMethod(t *testing.T) { t.Error("m") }

func FuzzF(f *testing.F) {}

func TestRuns(t *testing.T) {
	t.Run("sub one", func(t *testing.T) { t.Fail() })
	t.Run("helper", helper)
	t.Run(`raw name`, func(t *testing.T) {
		if false {
			t.Error("}")
		}
	})
}
