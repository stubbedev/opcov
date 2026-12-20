package report

import (
	"io"

	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	expectOpenReport  = "`{` opening the report"
	expectMemberComma = "`,` between members"
	expectMemberColon = "`:` after a member name"
	expectOpenFiles   = "`{` opening the files"
	expectCloseFiles  = "`}` closing the files"
	expectComma       = "`,`"
	expectCloseReport = "`}` closing the report"
	expectFileComma   = "`,` between files"
	expectFileColon   = "`:` after a file path"
)

type RawEntry struct {
	path SourcePath
	json []byte
}

func (e RawEntry) Path() SourcePath {
	return e.path
}

func (e RawEntry) Decode(header Header) (SourcePath, FileCoverage, error) {
	return e.decodeWith(header.Paths, localTests(header.Tests.Len()))
}

func (e RawEntry) decodeWith(paths PathBase, refs testRefs) (SourcePath, FileCoverage, error) {
	var file FileCoverage
	err := strictjson.Decode(e.json, func(d *strictjson.Decoder) (err error) {
		file, err = decodeFile(d)
		return err
	})
	if err != nil {
		return e.path, FileCoverage{}, &EntryError{Path: e.path, Err: err}
	}
	file, err = validateEntry(paths, refs, e.path, file)
	if err != nil {
		return e.path, FileCoverage{}, &EntryError{Path: e.path, Err: err}
	}
	return e.path, file, nil
}

type readerState uint8

const (
	stateFirst readerState = iota
	stateRest
	stateDone
)

type ReportReader struct {
	scanner  *scanner
	header   Header
	previous *SourcePath
	state    readerState
	scratch  []byte
}

func (r *ReportReader) key() (string, error) {
	var key string
	var err error
	if r.scratch, err = r.scanner.string(r.scratch); err != nil {
		return key, err
	}
	offset := r.scanner.offset()
	err = strictjson.Decode(r.scratch, func(d *strictjson.Decoder) (err error) {
		key, err = d.String()
		return err
	})
	if err != nil {
		return key, &MemberNameError{Offset: offset, Err: err}
	}
	return key, nil
}

func member[T any](r *ReportReader, name string, first bool, decode func(*strictjson.Decoder) (T, error)) (T, error) {
	var value T
	found, err := r.scanner.peek()
	if err != nil {
		return value, err
	}
	if found == foundByte(byteCloseObject) {
		return value, &MissingMemberError{Expected: name}
	}
	if !first {
		if err := r.scanner.expect(byteComma, expectMemberComma); err != nil {
			return value, err
		}
	}
	key, err := r.key()
	if err != nil {
		return value, err
	}
	if key != name {
		return value, &UnexpectedMemberError{Expected: name, Found: key}
	}
	if err := r.scanner.expect(byteColon, expectMemberColon); err != nil {
		return value, err
	}
	if r.scratch, err = r.scanner.value(r.scratch); err != nil {
		return value, err
	}
	err = strictjson.Decode(r.scratch, func(d *strictjson.Decoder) (err error) {
		value, err = decode(d)
		return err
	})
	if err != nil {
		return value, &MemberValueError{Member: name, Err: err}
	}
	return value, nil
}

func OpenReport(reader io.Reader) (*ReportReader, error) {
	r := &ReportReader{scanner: newScanner(reader)}
	if err := r.scanner.expect(byteOpenObject, expectOpenReport); err != nil {
		return nil, err
	}
	schema, err := member(r, memberSchema, true, decodeString)
	if err != nil {
		return nil, err
	}
	if err := checkSchema(schema); err != nil {
		return nil, err
	}
	if r.header.Generator, err = member(r, memberGenerator, false, decodeGenerator); err != nil {
		return nil, err
	}
	if r.header.Settings, err = member(r, memberSettings, false, decodeSettings); err != nil {
		return nil, err
	}
	if r.header.Paths, err = member(r, memberPaths, false, decodePaths); err != nil {
		return nil, err
	}
	if r.header.Tests, err = member(r, memberTests, false, decodeTests); err != nil {
		return nil, err
	}
	if err := r.openFiles(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *ReportReader) openFiles() error {
	found, err := r.scanner.peek()
	if err != nil {
		return err
	}
	if found == foundByte(byteCloseObject) {
		return &MissingMemberError{Expected: memberFiles}
	}
	if err := r.scanner.expect(byteComma, expectMemberComma); err != nil {
		return err
	}
	key, err := r.key()
	if err != nil {
		return err
	}
	if key != memberFiles {
		return &UnexpectedMemberError{Expected: memberFiles, Found: key}
	}
	if err := r.scanner.expect(byteColon, expectMemberColon); err != nil {
		return err
	}
	return r.scanner.expect(byteOpenObject, expectOpenFiles)
}

func (r *ReportReader) Header() Header {
	return r.header
}

func (r *ReportReader) finish() error {
	if err := r.scanner.expect(byteCloseObject, expectCloseFiles); err != nil {
		return err
	}
	found, err := r.scanner.peek()
	if err != nil {
		return err
	}
	switch found {
	case foundByte(byteCloseObject):
		if err := r.scanner.expect(byteCloseObject, expectCloseReport); err != nil {
			return err
		}
		return r.scanner.finish()
	case foundByte(byteComma):
		if err := r.scanner.expect(byteComma, expectComma); err != nil {
			return err
		}
		extra, err := r.key()
		if err != nil {
			return err
		}
		return &TrailingMemberError{Member: extra}
	}
	return r.scanner.unexpected(expectCloseReport, found)
}

func (r *ReportReader) Next() (RawEntry, bool, error) {
	entry, more, err := r.entry()
	if err != nil {
		r.state = stateDone
	}
	return entry, more, err
}

func (r *ReportReader) entry() (RawEntry, bool, error) {
	if r.state == stateDone {
		return RawEntry{}, false, nil
	}
	found, err := r.scanner.peek()
	if err != nil {
		return RawEntry{}, false, err
	}
	if found == foundByte(byteCloseObject) {
		r.state = stateDone
		return RawEntry{}, false, r.finish()
	}
	if r.state == stateRest {
		if err := r.scanner.expect(byteComma, expectFileComma); err != nil {
			return RawEntry{}, false, err
		}
	}
	raw, err := r.key()
	if err != nil {
		return RawEntry{}, false, err
	}
	path, err := NewSourcePath(raw)
	if err != nil {
		return RawEntry{}, false, &FilesError{Err: err}
	}
	if r.previous != nil && CompareSourcePaths(*r.previous, path) >= 0 {
		return RawEntry{}, false, &FilesError{Err: &NotAscendingError{Collection: CollectionFiles, Previous: r.previous.debug(), Next: path.debug()}}
	}
	if err := r.header.Paths.admits(path); err != nil {
		return RawEntry{}, false, &FilesError{Err: err}
	}
	if err := r.scanner.expect(byteColon, expectFileColon); err != nil {
		return RawEntry{}, false, err
	}
	json, err := r.scanner.value(nil)
	if err != nil {
		return RawEntry{}, false, err
	}
	r.previous = &path
	r.state = stateRest
	return RawEntry{path: path, json: json}, true, nil
}

func ReadReport(reader io.Reader) (Report, error) {
	entries, err := OpenReport(reader)
	if err != nil {
		return Report{}, err
	}
	files := make(map[SourcePath]FileCoverage)
	for {
		raw, more, err := entries.Next()
		if err != nil {
			return Report{}, err
		}
		if !more {
			return Report{header: entries.header, files: files}, nil
		}
		path, file, err := raw.Decode(entries.header)
		if err != nil {
			return Report{}, err
		}
		files[path] = file
	}
}
