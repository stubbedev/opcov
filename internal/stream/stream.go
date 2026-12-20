package stream

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"sync"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/filter"
	"github.com/stubbedev/opcov/internal/report"
)

const (
	readBuffer        = 1 << 20
	inFlightPerWorker = 64
	actionOpen        = "open"
	errUnreadable     = "cannot read report %s: %v"
	errChanged        = "cannot read report %s: it changed while it was read"
)

func unreadable(path string, err error) *failure.Failure {
	return failure.NewFailed(fmt.Sprintf(errUnreadable, path, err))
}

func open(path string) (*os.File, *report.ReportReader, *failure.Failure) {
	file, err := os.Open(path) //nolint:gosec
	if err != nil {
		return nil, nil, failure.IO(actionOpen, path, err)
	}
	reader, err := report.OpenReport(bufio.NewReaderSize(file, readBuffer))
	if err != nil {
		_ = file.Close()
		return nil, nil, unreadable(path, err)
	}
	return file, reader, nil
}

func Header(path string) (report.Header, *failure.Failure) {
	file, reader, failed := open(path)
	if failed != nil {
		return report.Header{}, failed
	}
	defer file.Close()
	return reader.Header(), nil
}

func SourceFiles(path report.SourcePath) bool {
	_, isEval := filter.EvalHost(path.String())
	return !isEval
}

type Process[T any] func(sequence int, path report.SourcePath, file report.FileCoverage) (T, error)

type job struct {
	sequence int
	entry    report.RawEntry
}

type result[T any] struct {
	sequence int
	value    T
	err      error
}

type end struct {
	produced int
	err      error
}

type pipeline struct {
	source string
	stop   chan struct{}
	slots  chan struct{}
	jobs   chan job
	ended  chan end
}

func (p *pipeline) produce(reader *report.ReportReader, wants func(report.SourcePath) bool) {
	defer close(p.jobs)
	produced := 0
	for {
		entry, more, err := reader.Next()
		if err != nil {
			p.ended <- end{produced: produced, err: unreadable(p.source, err)}
			return
		}
		if !more {
			p.ended <- end{produced: produced}
			return
		}
		if !wants(entry.Path()) {
			continue
		}
		select {
		case p.slots <- struct{}{}:
		case <-p.stop:
			return
		}
		p.jobs <- job{sequence: produced, entry: entry}
		produced++
	}
}

func work[T any](p *pipeline, header report.Header, process Process[T], results chan<- result[T]) {
	for {
		var next job
		select {
		case <-p.stop:
			return
		case taken, open := <-p.jobs:
			if !open {
				return
			}
			next = taken
		}
		done := result[T]{sequence: next.sequence}
		path, file, err := next.entry.Decode(header)
		if err != nil {
			done.err = unreadable(p.source, err)
		} else {
			done.value, done.err = process(next.sequence, path, file)
		}
		select {
		case results <- done:
		case <-p.stop:
			return
		}
	}
}

func consume[T any](p *pipeline, results <-chan result[T], emit func(T) error) error {
	pending := make(map[int]result[T])
	next := 0
	var finished *end
	for {
		for done, ready := pending[next]; ready; done, ready = pending[next] {
			delete(pending, next)
			if done.err != nil {
				return done.err
			}
			if err := emit(done.value); err != nil {
				return err
			}
			next++
			<-p.slots
		}
		if finished != nil && finished.produced == next {
			return finished.err
		}
		select {
		case done := <-results:
			pending[done.sequence] = done
		case last := <-p.ended:
			finished = &last
		}
	}
}

func Entries[T any](source string, header report.Header, wants func(report.SourcePath) bool, process Process[T], emit func(T) error) error {
	file, reader, failed := open(source)
	if failed != nil {
		return failed
	}
	defer file.Close()
	if !reader.Header().Equal(header) {
		return failure.NewFailed(fmt.Sprintf(errChanged, source))
	}
	workers := runtime.GOMAXPROCS(0)
	capacity := workers * inFlightPerWorker
	p := &pipeline{
		source: source,
		stop:   make(chan struct{}),
		slots:  make(chan struct{}, capacity),
		jobs:   make(chan job, capacity),
		ended:  make(chan end, 1),
	}
	results := make(chan result[T], capacity)
	var group sync.WaitGroup
	defer group.Wait()
	defer close(p.stop)
	group.Go(func() { p.produce(reader, wants) })
	for range workers {
		group.Go(func() { work(p, header, process, results) })
	}
	return consume(p, results, emit)
}
