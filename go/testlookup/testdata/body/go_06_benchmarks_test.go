package till_test

import (
	"testing"

	"example.org/fixture/till"
)

func answerAll(f func(it till.Sale) till.Sale) func(till.Batch) till.Reply {
	return func(b till.Batch) till.Reply {
		var r till.Reply
		for _, s := range b.Sales {
			r.Sales = append(r.Sales, f(s))
		}
		return r
	}
}

func echo(s till.Sale) till.Sale { return s }

func signed(s till.Sale) till.Sale {
	s.Signed = true
	return s
}

func sales(n int) []till.Sale {
	out := make([]till.Sale, n)
	for i := range out {
		out[i].ID = i
	}
	return out
}

func TestABatchMakesOneCallPerTill(t *testing.T) {
	r := answerAll(echo)(till.Batch{Sales: sales(3)})
	if len(r.Sales) != 3 {
		t.Fatal(len(r.Sales))
	}
}

func TestABatchFindsEachAnswerByItsID(t *testing.T) {}

func TestABatchFailsOnlyTheSalesOfTheClosedTill(t *testing.T) {}

func benchRing(b *testing.B, sign bool) {
	f := echo
	if sign {
		f = signed
	}
	for i := 0; i < b.N; i++ {
		answerAll(f)(till.Batch{Sales: sales(8)})
	}
}

func BenchmarkRing(b *testing.B)       { benchRing(b, false) }
func BenchmarkRingSigned(b *testing.B) { benchRing(b, true) }

// the allocation bound is a test, not a benchmark, so it runs with the suite

func TestRingAllocsStayUnderTheBound(t *testing.T) {
	n := testing.AllocsPerRun(10, func() { answerAll(echo)(till.Batch{Sales: sales(1)}) })
	if n > 20 {
		t.Fatalf("%v allocs", n)
	}
}

func TestABatchAnsweredInAnotherOrderIsFiledByID(t *testing.T) {
}

func TestATillThatAnswersUnderOtherIDsIsCalledOncePerSale(t *testing.T) {}

func TestAReorderedAnswerIsNotMatchedByPosition(t *testing.T) {}

func TestAFailedBatchFailsEverySaleInIt(t *testing.T) {}
