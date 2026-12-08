package frame

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func vector(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".hex"))
	if err != nil {
		t.Skip(err)
	}
	out, _ := hex.DecodeString(string(bytes.TrimSpace(b)))
	return out
}

func readReq(t *testing.T, b []byte) (Request, error) {
	t.Helper()
	return ReadRequest(bytes.NewReader(b))
}

func TestFrameReadsTheRequestVectors(t *testing.T) {
	for _, name := range []string{"small", "empty", "max"} {
		if _, err := readReq(t, vector(t, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFrameWritesTheVectorsByteForByte(t *testing.T) {
	for _, name := range []string{"small", "max"} {
		r, _ := readReq(t, vector(t, name))
		var b bytes.Buffer
		r.WriteTo(&b)
		if !bytes.Equal(b.Bytes(), vector(t, name)) {
			t.Errorf("%s differs", name)
		}
	}
}

func TestFrameRefusesWhatTheSpecRefuses(t *testing.T) {
	if _, err := readReq(t, []byte{0xff}); err == nil {
		t.Fatal("accepted")
	}
}

func TestFrameIsDeclaredInDescribe(t *testing.T) {
	if Describe().Frame != "v2" {
		t.Fatal(Describe())
	}
}

func TestFrameHeaderIsNotHTMLEscaped(t *testing.T) {
	if bytes.Contains(Header(`<a&b>`), []byte(`<`)) {
		t.Fatal("escaped")
	}
}
