package snapshot

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/output"
	"github.com/stubbedev/opcov/internal/report"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	manifestName   = "manifest.json"
	blobsName      = "blobs"
	suffix         = ".snapshot"
	directoryMode  = 0o755
	openVerb       = "open"
	readVerb       = "read"
	createVerb     = "create"
	listVerb       = "list"
	removeVerb     = "remove"
	pathSeparator  = string(filepath.Separator)
	errNotUTF8     = "%s is not a UTF-8 path"
	errManifest    = "%s: %v"
	errWrite       = "cannot write %s: %v"
	structManifest = "Manifest"
	fieldReport    = "report"
	fieldFiles     = "files"
	expectFiles    = "a map"
)

const reportField = 0

var manifestSpec = strictjson.Struct{Name: structManifest, Fields: strictjson.Fields(fieldReport, fieldFiles), DenyUnknown: true}

type Snapshot struct {
	directory string
	report    report.Sha256
	files     map[string]report.Sha256
}

func ReportDigest(path string) (report.Sha256, *failure.Failure) {
	file, err := os.Open(path) //nolint:gosec
	if err != nil {
		return report.Sha256{}, failure.IO(openVerb, path, err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return report.Sha256{}, failure.IO(readVerb, path, err)
	}
	return report.Sha256(hash.Sum(nil)), nil
}

func relative(root, path string) (string, *failure.Failure) {
	if !utf8.ValidString(path) {
		return "", failure.NewFailed(fmt.Sprintf(errNotUTF8, path))
	}
	return strings.TrimPrefix(path, strings.TrimSuffix(root, pathSeparator)+pathSeparator), nil
}

func read(path string) ([]byte, bool, *failure.Failure) {
	content, err := os.ReadFile(path) //nolint:gosec
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, false, failure.IO(readVerb, path, err)
	}
	return content, true, nil
}

func decodeSha256(d *strictjson.Decoder) (report.Sha256, error) {
	text, err := d.String()
	if err != nil {
		return report.Sha256{}, err
	}
	sum, err := report.ParseSha256(text)
	if err != nil {
		return sum, d.Custom(err)
	}
	return sum, nil
}

func (s *Snapshot) decode(d *strictjson.Decoder) error {
	return d.Struct(manifestSpec, func(field int) error {
		if field == reportField {
			var err error
			s.report, err = decodeSha256(d)
			return err
		}
		return d.Object(expectFiles, func(path string) error {
			sum, err := decodeSha256(d)
			s.files[path] = sum
			return err
		})
	})
}

func (s *Snapshot) encode() ([]byte, error) {
	var e strictjson.Encoder
	e.BeginObject()
	e.Key(fieldReport)
	e.String(s.report.String())
	e.Key(fieldFiles)
	e.BeginObject()
	for _, path := range slices.Sorted(maps.Keys(s.files)) {
		e.Key(path)
		e.String(s.files[path].String())
	}
	e.EndObject()
	e.EndObject()
	return e.Bytes()
}

func (s *Snapshot) manifest() string { return filepath.Join(s.directory, manifestName) }

func (s *Snapshot) blobs() string { return filepath.Join(s.directory, blobsName) }

func (s *Snapshot) blob(sum report.Sha256) string { return filepath.Join(s.blobs(), sum.String()) }

func of(reportPath string) *Snapshot {
	return &Snapshot{directory: reportPath + suffix, files: map[string]report.Sha256{}}
}

func Load(reportPath string) (*Snapshot, bool, *failure.Failure) {
	s := of(reportPath)
	content, exists, failed := read(s.manifest())
	if failed != nil || !exists {
		return nil, false, failed
	}
	if err := strictjson.Decode(content, s.decode); err != nil {
		return nil, false, failure.NewFailed(fmt.Sprintf(errManifest, s.manifest(), err))
	}
	return s, true, nil
}

func write(path string, content []byte) *failure.Failure {
	return output.Failure(output.WriteAtomically(path, func(out *bufio.Writer) error {
		_, err := out.Write(content)
		return err
	}))
}

func IsFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (s *Snapshot) keep(content []byte) (report.Sha256, *failure.Failure) {
	sum := report.Digest(content)
	if blob := s.blob(sum); !IsFile(blob) {
		return sum, write(blob, content)
	}
	return sum, nil
}

func Take(reportPath, root string, files []string) *failure.Failure {
	s := of(reportPath)
	if err := os.MkdirAll(s.blobs(), directoryMode); err != nil {
		return failure.IO(createVerb, s.blobs(), err)
	}
	var failed *failure.Failure
	if s.report, failed = ReportDigest(reportPath); failed != nil {
		return failed
	}
	for _, path := range files {
		name, failed := relative(root, path)
		if failed != nil {
			return failed
		}
		content, err := os.ReadFile(path) //nolint:gosec
		if err != nil {
			return failure.IO(readVerb, path, err)
		}
		if s.files[name], failed = s.keep(content); failed != nil {
			return failed
		}
	}
	encoded, err := s.encode()
	if err != nil {
		return failure.NewFailed(fmt.Sprintf(errWrite, s.manifest(), err))
	}
	if failed := write(s.manifest(), encoded); failed != nil {
		return failed
	}
	return s.prune()
}

func (s *Snapshot) prune() *failure.Failure {
	kept := make(map[string]bool, len(s.files))
	for _, sum := range s.files {
		kept[sum.String()] = true
	}
	entries, err := os.ReadDir(s.blobs())
	if err != nil {
		return failure.IO(listVerb, s.blobs(), err)
	}
	for _, entry := range entries {
		if kept[entry.Name()] {
			continue
		}
		path := filepath.Join(s.blobs(), entry.Name())
		if err := os.Remove(path); err != nil {
			return failure.IO(removeVerb, path, err)
		}
	}
	return nil
}

func (s *Snapshot) Report() report.Sha256 { return s.report }

func (s *Snapshot) compare(path, disk string) (changes.FilePatch, bool, *failure.Failure) {
	var patch changes.FilePatch
	var now, before []byte
	if disk != "" {
		content, exists, failed := read(disk)
		if failed != nil {
			return patch, false, failed
		}
		if exists {
			now, patch.New = content, path
		}
	}
	recorded, known := s.files[path]
	if known {
		if patch.New != "" && report.Digest(now) == recorded {
			return patch, false, nil
		}
		content, exists, failed := read(s.blob(recorded))
		if failed != nil {
			return patch, false, failed
		}
		before, patch.Old, patch.Binary = content, path, !exists
	}
	if !patch.Binary {
		patch.Hunks = hunks(before, now)
	}
	return patch, patch.Old != "" || patch.New != "", nil
}

func (s *Snapshot) Patch(root string, files []string) (changes.Patch, *failure.Failure) {
	disks := make(map[string]string, len(files))
	for path := range s.files {
		disks[path] = ""
	}
	for _, file := range files {
		name, failed := relative(root, file)
		if failed != nil {
			return nil, failed
		}
		disks[name] = file
	}
	var patch changes.Patch
	for _, path := range slices.Sorted(maps.Keys(disks)) {
		file, changed, failed := s.compare(path, disks[path])
		if failed != nil {
			return nil, failed
		}
		if changed {
			patch = append(patch, file)
		}
	}
	return patch, nil
}
