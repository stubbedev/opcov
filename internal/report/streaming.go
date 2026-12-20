package report

import (
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	prefetchDepth = 4
	errOpen       = "%s: cannot open: %s"
	errWrite      = "cannot write the merged report: %s"
)

type OpenError struct {
	Input InputID
	Err   error
}

type InputReadError struct {
	Input InputID
	Err   error
}

type WriteError struct {
	Err error
}

func (*OpenError) IsRefusal() bool {
	return false
}

func (e *InputReadError) IsRefusal() bool {
	_, unsupported := errors.AsType[*UnsupportedSchemaError](e.Err)
	return unsupported
}

func (*WriteError) IsRefusal() bool {
	return false
}

func (e *OpenError) render(name inputNamer) string {
	return fmt.Sprintf(errOpen, name(e.Input), e.Err)
}

func (e *InputReadError) render(name inputNamer) string {
	return fmt.Sprintf(errNamedInput, name(e.Input), e.Err)
}

func (e *WriteError) render(inputNamer) string {
	return fmt.Sprintf(errWrite, e.Err)
}

func (e *OpenError) Error() string      { return e.render(InputID.String) }
func (e *InputReadError) Error() string { return e.render(InputID.String) }
func (e *WriteError) Error() string     { return e.render(InputID.String) }

func (e *OpenError) Unwrap() error      { return e.Err }
func (e *InputReadError) Unwrap() error { return e.Err }
func (e *WriteError) Unwrap() error     { return e.Err }

type prefetched struct {
	path SourcePath
	file FileCoverage
	err  error
}

type prefetcher struct {
	done chan struct{}
	wg   sync.WaitGroup
}

func newPrefetcher() *prefetcher {
	return &prefetcher{done: make(chan struct{})}
}

func (p *prefetcher) stop() {
	close(p.done)
	p.wg.Wait()
}

func (p *prefetcher) start(input InputID, reader *ReportReader, paths PathBase, refs testRefs) (*streamSource, error) {
	entries := make(chan prefetched, prefetchDepth)
	p.wg.Go(func() {
		defer close(entries)
		for {
			raw, more, err := reader.Next()
			if !more && err == nil {
				return
			}
			message := prefetched{err: err}
			if err == nil {
				message.path, message.file, message.err = raw.decodeWith(paths, refs)
			}
			select {
			case entries <- message:
			case <-p.done:
				return
			}
			if message.err != nil {
				return
			}
		}
	})
	source := &streamSource{id: input, entries: entries}
	return source, source.advance()
}

type streamSource struct {
	id      InputID
	entries <-chan prefetched
	current *prefetched
}

func (s *streamSource) advance() error {
	message, open := <-s.entries
	if !open {
		s.current = nil
		return nil
	}
	if message.err != nil {
		s.current = nil
		return &InputReadError{Input: s.id, Err: message.err}
	}
	s.current = &message
	return nil
}

func (s *streamSource) input() InputID {
	return s.id
}

func (s *streamSource) head() (SourcePath, bool) {
	if s.current == nil {
		return SourcePath{}, false
	}
	return s.current.path, true
}

func (s *streamSource) take() (FileCoverage, bool, error) {
	if s.current == nil {
		return FileCoverage{}, false, nil
	}
	file := s.current.file
	return file, true, s.advance()
}

func (s *streamSource) takeAt(path SourcePath) (FileCoverage, bool, error) {
	if head, present := s.head(); !present || head != path {
		return FileCoverage{}, false, nil
	}
	return s.take()
}

func MergeStreams[S any](inputs []S, open func(S) (io.Reader, error), out io.Writer) error {
	readers := make([]*ReportReader, len(inputs))
	headers := make([]Header, len(inputs))
	for position, source := range inputs {
		input := InputID(position)
		reader, err := open(source)
		if err != nil {
			return &OpenError{Input: input, Err: err}
		}
		if readers[position], err = OpenReport(reader); err != nil {
			return &InputReadError{Input: input, Err: err}
		}
		headers[position] = readers[position].header
	}
	plan, err := planMerge(headers)
	if err != nil {
		return err
	}
	writer, err := BeginReport(out, plan.header)
	if err != nil {
		return &WriteError{Err: err}
	}
	if err := mergeReaders(readers, plan, writer); err != nil {
		return err
	}
	if err := writer.Finish(); err != nil {
		return &WriteError{Err: err}
	}
	return nil
}

func mergeReaders(readers []*ReportReader, plan mergePlan, writer *ReportWriter) error {
	prefetch := newPrefetcher()
	defer prefetch.stop()
	sources := make([]*streamSource, len(readers))
	for position, reader := range readers {
		source, err := prefetch.start(InputID(position), reader, plan.header.Paths, plan.remaps[position])
		if err != nil {
			return err
		}
		sources[position] = source
	}
	return mergeEntries(sources, func(path SourcePath, file FileCoverage) error {
		if err := writer.Entry(path, file); err != nil {
			return &WriteError{Err: err}
		}
		return nil
	})
}
