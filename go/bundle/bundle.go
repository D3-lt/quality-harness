// Package bundle reads a frozen corpus: a gzip'd tar of the files a fixture's cases name by path. A fixture is a
// sample copied from the source and frozen (docs/port/our-rules.md section 3): the test reads its inputs here,
// never from the live checkout, so a later edit of the source cannot turn a green test red.
package bundle

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
)

// ReadIn is the stream to decode (testdata/<name>.tar.gz, opened by the test).
type ReadIn struct{ R io.Reader }

// ReadOut maps each repository-relative path to the exact bytes it had when gen.py froze it.
type ReadOut struct{ Files map[string]string }

// Read decodes the tar.gz written by gen.py (sorted, mtime 0, regular files only).
func Read(in ReadIn) (ReadOut, error) {
	zr, err := gzip.NewReader(in.R)
	if err != nil {
		return ReadOut{}, err
	}
	tr := tar.NewReader(zr)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return ReadOut{Files: files}, nil
		}
		if err != nil {
			return ReadOut{}, err
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return ReadOut{}, err
		}
		files[h.Name] = string(b)
	}
}
