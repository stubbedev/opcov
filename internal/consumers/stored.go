package consumers

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash/crc32"
	"maps"
	"slices"
	"sync"
	"unsafe"

	"github.com/stubbedev/opcov/internal/frozen"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/parallel"
)

const (
	errLeftOver = "%w: %d of %d stored results are there"
	errTexts    = "%w: the checksum of the sources does not match"
	errFreeze   = "cannot store what %s uses: %w"
)

var ErrCorruptResults = frozen.ErrCorrupt

type contents struct {
	trace    index.Trace
	texts    []uint32
	checksum uint32
	paths    []string
}

// The texts and facts of decoded results are views of the data they were
// decoded from.
type Results struct {
	trace index.Trace
	texts []string
	facts map[string][]byte
}

func codecOf[T any](implementations ...any) func() *frozen.Codec[T] {
	return sync.OnceValue(func() *frozen.Codec[T] {
		c, err := frozen.NewCodec[T](implementations...)
		if err != nil {
			panic(err)
		}
		return c
	})
}

var (
	contentsCodec = codecOf[contents]()
	factsCodec    = codecOf[facts](
		FunctionUse{}, ConstantUse{}, MethodUse{}, StaticUse{}, NewUse{}, ClassConstantUse{}, PropertyUse{}, PassedUse{}, AnyUse{}, RelationUse{},
		RuledUse{}, SerializedUse{}, RequestUse{}, ExpectedUse{}, AttributeUse{}, MagicUse{}, ForwardedUse{}, ServedUse{}, HandedUse{},
		objectSender{}, pestSender{}, literalName(""), mixinName(""), unreadName{},
		routeEntry{}, commandEntry{}, jobEntry{}, listenerEntry{}, modelHookEntry{}, phpunitEntry{}, pestTestEntry{}, everyRequestEntry{},
		macroEntry{}, driverEntry{}, configuredEntry{}, exceptionEntry{}, mcpEntry{}, providerEntry{},
	)
)

func fingerprint(identity []byte) []byte {
	sum := sha256.Sum256(slices.Concat(contentsCodec().Fingerprint(), factsCodec().Fingerprint(), identity))
	return sum[:]
}

func DecodeResults(data, identity []byte) (*Results, error) {
	mark := fingerprint(identity)
	if len(data) < len(mark) || !slices.Equal(data[:len(mark)], mark) {
		return nil, nil
	}
	data = data[len(mark):]
	size, err := frozen.Check(data)
	if err != nil {
		return nil, err
	}
	held := contentsCodec().Thaw(data)
	data = data[size:]
	r := &Results{trace: held.trace, texts: make([]string, len(held.texts)), facts: make(map[string][]byte, len(held.paths))}
	if data, err = r.readTexts(data, held); err != nil {
		return nil, err
	}
	for i, path := range held.paths {
		size, err := frozen.Check(data)
		if err != nil {
			return nil, fmt.Errorf(errLeftOver, err, i, len(held.paths))
		}
		r.facts[path] = data[:size:size]
		data = data[size:]
	}
	return r, nil
}

func (r *Results) readTexts(data []byte, held *contents) (left []byte, err error) {
	at := 0
	for i, size := range held.texts {
		end := at + int(size)
		if end > len(data) {
			return nil, fmt.Errorf(errLeftOver, ErrCorruptResults, i, len(held.texts))
		}
		r.texts[i] = unsafe.String(unsafe.SliceData(data[at:]), size) //nolint:gosec
		at = end
	}
	if crc32.ChecksumIEEE(data[:at]) != held.checksum {
		return nil, fmt.Errorf(errTexts, ErrCorruptResults)
	}
	return data[min(aligned(at), len(data)):], nil
}

func aligned(size int) int {
	return (size + frozen.Alignment - 1) / frozen.Alignment * frozen.Alignment
}

func (r *Results) Encode(w *bufio.Writer, identity []byte) error {
	paths := slices.Sorted(maps.Keys(r.facts))
	held := contents{trace: r.trace, texts: make([]uint32, len(r.texts)), paths: paths}
	size := 0
	for i, text := range r.texts {
		held.texts[i] = uint32(len(text))
		held.checksum = crc32.Update(held.checksum, crc32.IEEETable, unsafe.Slice(unsafe.StringData(text), len(text))) //nolint:gosec
		size += len(text)
	}
	head, err := contentsCodec().Freeze(&held)
	if err != nil {
		return err
	}
	for _, block := range [][]byte{fingerprint(identity), head} {
		if _, err := w.Write(block); err != nil {
			return err
		}
	}
	for _, text := range r.texts {
		if _, err := w.WriteString(text); err != nil {
			return err
		}
	}
	if _, err := w.Write(make([]byte, aligned(size)-size)); err != nil {
		return err
	}
	for _, path := range paths {
		if _, err := w.Write(r.facts[path]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Searcher) Reuse(r *Results, before func(changed map[string]index.Overlaid) (*index.Index, error)) (donor *index.Index, err error) {
	changed, ok := s.x.Since(&r.trace, r.texts)
	if !ok {
		return nil, nil
	}
	if len(changed) == 0 {
		s.hold(r)
		return nil, nil
	}
	if donor, err = before(changed); err != nil {
		return nil, err
	}
	from := New(donor, Runtime(donor))
	from.hold(r)
	s.ShareUnaffected(from, slices.Sorted(maps.Keys(changed)))
	return donor, nil
}

func (s *Searcher) hold(r *Results) {
	for i, source := range s.x.Sources() {
		if stored, ok := r.facts[source.Path]; ok {
			s.memos[i] = &memo{stored: stored}
		}
	}
}

func (s *Searcher) forgetStored(touched func(*index.Source) bool) {
	if !slices.ContainsFunc(s.memos, func(m *memo) bool { return m.stored != nil }) {
		return
	}
	moved := index.Names{}
	for _, source := range s.x.Sources() {
		if touched(source) {
			s.addInferred(source, moved)
		}
	}
	s.spread(moved)
	for i, source := range s.x.Sources() {
		if s.memos[i].stored != nil && moved.MentionedIn(source.Src) {
			s.memos[i] = &memo{}
		}
	}
}

func (s *Searcher) Results() (*Results, error) {
	if !slices.ContainsFunc(s.memos, (*memo).analysed) {
		return nil, nil
	}
	trace, ok := s.x.Trace()
	if !ok {
		return nil, nil
	}
	sources := s.x.Sources()
	stored, errs := make([][]byte, len(sources)), make([]error, len(sources))
	parallel.For(len(sources), func(i int) {
		m := s.memos[i]
		if !m.analysed() {
			stored[i] = m.stored
			return
		}
		block, err := factsCodec().Freeze(m.facts.Load())
		if err != nil && !errors.Is(err, frozen.ErrSkipped) {
			errs[i] = fmt.Errorf(errFreeze, sources[i].Path, err)
		}
		stored[i] = block
	})
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	r := &Results{trace: trace, texts: make([]string, len(sources)), facts: make(map[string][]byte, len(sources))}
	for i, block := range stored {
		r.texts[i] = sources[i].Src
		if block != nil {
			r.facts[sources[i].Path] = block
		}
	}
	return r, nil
}
