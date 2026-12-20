package convert

import (
	"bufio"
	"errors"
	"os"
	"slices"
)

const spoolPattern = ".opcov-spool-*"

type chunk struct {
	offset int64
	length int
}

type spool struct {
	file   *os.File
	out    *bufio.Writer
	chunks []chunk
	end    int64
}

func newSpool() (*spool, error) {
	file, err := os.CreateTemp(os.TempDir(), spoolPattern)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(file.Name()); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return &spool{file: file, out: bufio.NewWriter(file)}, nil
}

func (s *spool) push(content []byte) error {
	if _, err := s.out.Write(content); err != nil {
		return err
	}
	s.chunks = append(s.chunks, chunk{offset: s.end, length: len(content)})
	s.end += int64(len(content))
	return nil
}

func (s *spool) finish() error {
	return s.out.Flush()
}

func (s *spool) chunk(index int, buffer []byte) ([]byte, error) {
	piece := s.chunks[index]
	buffer = slices.Grow(buffer[:0], piece.length)[:piece.length]
	_, err := s.file.ReadAt(buffer, piece.offset)
	return buffer, err
}
