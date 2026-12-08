package rowtool_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"testing"

	"example.org/fixture/rowtool"
)

func gzipOf(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestCodecUnpacksTheBytesBeforeTheyAreStored(t *testing.T) {
	if got := rowtool.Unpack(gzipOf(t, "hi")); got != "hi" {
		t.Fatal(got)
	}
}

func TestCodecARowThatCannotBeUnpackedIsItsOwnError(t *testing.T) {
	if got := rowtool.Unpack("!!"); got != "" {
		t.Fatal(got)
	}
}

func TestCodecABadConfigIsRefusedAtCheck(t *testing.T) {
	if rowtool.Check(`{"codec": "zip"}`) == nil {
		t.Fatal("accepted")
	}
}
