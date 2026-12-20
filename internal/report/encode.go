package report

import (
	"io"

	"github.com/stubbedev/opcov/internal/strictjson"
)

const documentEnd = '\n'

type ReportWriter struct {
	out      io.Writer
	encoder  strictjson.Encoder
	paths    PathBase
	tests    int
	previous *SourcePath
}

func BeginReport(out io.Writer, header Header) (*ReportWriter, error) {
	w := &ReportWriter{out: out, paths: header.Paths, tests: header.Tests.Len()}
	w.encoder.BeginObject()
	encodeHeader(&w.encoder, header)
	w.encoder.Key(memberFiles)
	w.encoder.BeginObject()
	if err := w.flush(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *ReportWriter) flush() error {
	encoded, err := w.encoder.Take()
	if err != nil {
		return err
	}
	_, err = w.out.Write(encoded)
	return err
}

func (w *ReportWriter) Entry(path SourcePath, file FileCoverage) error {
	if w.previous != nil && CompareSourcePaths(*w.previous, path) >= 0 {
		return &NotAscendingError{Collection: CollectionFiles, Previous: w.previous.debug(), Next: path.debug()}
	}
	if err := checkEntry(w.paths, w.tests, path, file); err != nil {
		return err
	}
	w.encoder.Key(path.text)
	encodeFile(&w.encoder, file)
	if err := w.flush(); err != nil {
		return err
	}
	w.previous = &path
	return nil
}

func (w *ReportWriter) Finish() error {
	w.encoder.EndObject()
	w.encoder.EndObject()
	encoded, err := w.encoder.Take()
	if err != nil {
		return err
	}
	_, err = w.out.Write(append(encoded, documentEnd))
	return err
}

func (r Report) Write(out io.Writer) error {
	w, err := BeginReport(out, r.header)
	if err != nil {
		return err
	}
	for path, file := range r.Files() {
		if err := w.Entry(path, file); err != nil {
			return err
		}
	}
	return w.Finish()
}
