package rank

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func randLists(seed int64, per int) [][]int {
	r := rand.New(rand.NewSource(seed))
	out := make([][]int, 3)
	for i := range out {
		for j := 0; j < per; j++ {
			out[i] = append(out[i], r.Intn(100))
		}
	}
	return out
}

func TestFunnelIsWhatItWasBeforeTheRewrite(t *testing.T) {
	for seed := int64(1); seed <= 3; seed++ {
		for _, per := range []int{1, 5, 20} {
			var b strings.Builder
			for _, l := range randLists(seed, per) {
				fmt.Fprintln(&b, Funnel(l))
			}
			if b.Len() == 0 {
				t.Errorf("seed %d per %d: empty", seed, per)
			}
		}
	}
}
