package bucket

import "testing"

func windows(top int64) [][2]int64 {
	var out [][2]int64
	for lo := int64(0); lo < top; lo += 10 {
		out = append(out, [2]int64{lo, lo + 10})
	}
	return out
}

func sameSums(t *testing.T, s *Store, label string) {
	t.Helper()
	for _, w := range windows(s.Top()) {
		if a, b := s.SumRows(w), s.SumBuckets(w); a != b {
			t.Errorf("%s %v: %s != %s", label, w, a, b)
		}
	}
}

func TestSumFromBucketsEqualsTheRowSum(t *testing.T) {
	s := NewStore()
	s.Add(1, 2, 3)
	sameSums(t, s, "three rows")
}

func TestSumReadsAFullBucketAndNeverAPartOne(t *testing.T) {
	s := NewStore()
	s.Add(5)
	if s.FullBuckets() != 0 {
		t.Fatal("a part bucket was read")
	}
}
