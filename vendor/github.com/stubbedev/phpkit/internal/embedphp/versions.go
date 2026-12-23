package embedphp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"

	"github.com/stubbedev/phpkit/hostfs"
)

const errVersion = "the archive holds %d versions, not version %d"

type taggedLine struct {
	text     string
	versions uint64
}

// Merge writes the texts, oldest first, as one text for ReadVersion: the size
// of each version, then runs of lines, each after the set of versions it
// belongs to and its size.
func Merge(texts [][]byte) []byte {
	var lines []taggedLine
	for v, text := range slices.Backward(texts) {
		lines = mergeLines(lines, text, 1<<v)
	}
	out := binary.AppendUvarint(nil, uint64(len(texts)))
	for _, text := range texts {
		out = binary.AppendUvarint(out, uint64(len(text)))
	}
	for len(lines) > 0 {
		n, size := 0, 0
		for n < len(lines) && lines[n].versions == lines[0].versions {
			size += len(lines[n].text)
			n++
		}
		out = binary.AppendUvarint(out, lines[0].versions)
		out = binary.AppendUvarint(out, uint64(size))
		for _, l := range lines[:n] {
			out = append(out, l.text...)
		}
		lines = lines[n:]
	}
	return out
}

func mergeLines(merged []taggedLine, text []byte, version uint64) []taggedLine {
	added := map[string]int{}
	for line := range bytes.Lines(text) {
		added[string(line)]++
	}
	seen, last := map[string]int{}, map[string]int{}
	for i, l := range merged {
		seen[l.text]++
		last[l.text] = i
	}
	var out []taggedLine
	next := 0
	for l := range bytes.Lines(text) {
		line := string(l)
		at := next
		if next == len(merged) || merged[next].text != line {
			at = last[line]
			if seen[line] != 1 || added[line] != 1 || at < next {
				out = append(out, taggedLine{text: line, versions: version})
				continue
			}
		}
		out = append(out, merged[next:at]...)
		out = append(out, taggedLine{text: line, versions: merged[at].versions | version})
		next = at + 1
	}
	return append(out, merged[next:]...)
}

// ReadVersion is Read of one version of a merged archive, followed by the
// named archives.
func ReadVersion(fsys fs.FS, merged string, version int, names ...string) (string, error) {
	return read(fsys, append([]string{merged}, names...), func(r *reader, files archives) error {
		after, err := files[1:].textSize()
		if err != nil {
			return err
		}
		if err := r.start(files[0]); err != nil {
			return err
		}
		if err := r.version(version, after); err != nil {
			return hostfs.ReadError(merged, err)
		}
		return r.append(files[1:])
	})
}

func (r *reader) version(version, after int) error {
	size, err := r.versionSize(version)
	if err != nil {
		return err
	}
	r.out.Grow(size + after)
	for {
		if _, err := r.text.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		versions, err := binary.ReadUvarint(r.text)
		if err != nil {
			return err
		}
		size, err := binary.ReadUvarint(r.text)
		if err != nil {
			return err
		}
		if versions>>version&1 != 0 {
			err = r.copyRun(int(size))
		} else {
			_, err = r.text.Discard(int(size))
		}
		if err != nil {
			return err
		}
	}
}

func (r *reader) versionSize(version int) (int, error) {
	count, err := binary.ReadUvarint(r.text)
	if err != nil {
		return 0, err
	}
	if version < 0 || version >= int(count) {
		return 0, fmt.Errorf(errVersion, count, version)
	}
	wanted := 0
	for v := range int(count) {
		size, err := binary.ReadUvarint(r.text)
		if err != nil {
			return 0, err
		}
		if v == version {
			wanted = int(size)
		}
	}
	return wanted, nil
}

func (r *reader) copyRun(size int) error {
	for size > 0 {
		part, err := r.text.Peek(min(size, r.text.Size()))
		if err != nil {
			return err
		}
		r.out.Write(part)
		if _, err := r.text.Discard(len(part)); err != nil {
			return err
		}
		size -= len(part)
	}
	return nil
}
