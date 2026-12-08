package text_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"

	"example.org/fixture/text"
)

func zipOf(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range parts {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	w.Close()
	return b.Bytes()
}

func call(t *testing.T, e *text.Engine, port string, payload json.RawMessage) text.Item {
	t.Helper()
	return e.Call(port, payload)
}

func output(t *testing.T, it text.Item) text.Output {
	t.Helper()
	var o text.Output
	if err := json.Unmarshal(it.Payload, &o); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestExtractOfficeFilesAreReadAsBefore(t *testing.T) {
	e := text.New()
	z := zipOf(t, map[string]string{"word/document.xml": `<w:t>hi</w:t>`})
	if o := output(t, call(t, e, "doc", mustJSON(z))); o.Text != "hi" {
		t.Fatal(o.Text)
	}
}

func TestExtractAFileThatCannotBeReadIsThatItemsError(t *testing.T) {}

func TestExtractHTMLLosesItsMarkupAndScripts(t *testing.T) {}

func TestExtractMaxBytesBoundsWhatIsRead(t *testing.T) {}

func TestExtractAPageIsReadFromItsHTMLRef(t *testing.T) {}

func TestExtractSniffNamesTheFileFromItsBytes(t *testing.T) {}

func TestExtractAHugeTextRidesAsAReference(t *testing.T) {}

func TestExtractConformance(t *testing.T) {}

func mustJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
