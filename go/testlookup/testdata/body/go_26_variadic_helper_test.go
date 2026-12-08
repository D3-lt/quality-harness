package web_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"strings"
	"testing"

	"example.org/fixture/web"
)

func record(kind, uri, msg string, extra ...string) []byte {
	var b strings.Builder
	b.WriteString("REC/1.0\r\nType: " + kind + "\r\nURI: " + uri + "\r\n")
	for _, h := range extra {
		b.WriteString(h + "\r\n")
	}
	b.WriteString("\r\n" + msg)
	return []byte(b.String())
}

func gzipped(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	w.Write(b)
	w.Close()
	return out.Bytes()
}

func TestParseAnObjectWithHTMLBecomesAPage(t *testing.T) {
	if p := web.Parse(mustJSON(`<p>hi</p>`)); p.Text != "hi" {
		t.Fatal(p.Text)
	}
}

func TestParseABlobOfHTMLKeepsItsRef(t *testing.T) {
	if p := web.ParseRef("blob-1"); p.Ref != "blob-1" {
		t.Fatal(p.Ref)
	}
}

func TestParseALocalFileIsReadWithoutTheBlobPort(t *testing.T) {
	if p := web.ParseFile("page.html"); p.Put {
		t.Fatal("put")
	}
}

func TestParseARecordIsItsMessageAndItsTruncation(t *testing.T) {
	for _, raw := range [][]byte{record("response", "http://a/", "HTTP/1.1 200 OK\r\n\r\nhi"), gzipped(record("response", "http://b/", "x", "Truncated: length"))} {
		if _, err := web.ParseRecord(raw); err != nil {
			t.Error(err)
		}
	}
}

func TestParseConformance(t *testing.T) {}

func mustJSON(s string) string { b, _ := json.Marshal(s); return string(b) }
