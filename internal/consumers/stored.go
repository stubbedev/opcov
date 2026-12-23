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
	"github.com/stubbedev/opcov/internal/routes"
)

const (
	errLeftOver = "%w: %d of %d stored results are there"
	errTexts    = "%w: the checksum of the sources does not match"
	errFreeze   = "cannot store what %s uses: %w"
	errReturns  = "cannot read the stored return types: %w"
)

var ErrCorruptResults = frozen.ErrCorrupt

type part uint8

const (
	partFacts part = iota
	partHooks
	partWiring
	partCount
)

type parts uint8

func (p parts) has(one part) bool { return p&(1<<one) != 0 }

type contents struct {
	trace    index.Trace
	texts    []uint32
	checksum uint32
	paths    []string
	parts    []parts
}

type storedFile [partCount][]byte

// The texts and files of decoded results are views of the data they were
// decoded from.
type Results struct {
	trace   index.Trace
	texts   []string
	paths   []string
	files   []storedFile
	returns []byte
}

func codecOf[T any](implementations ...any) func() *frozen.Codec[T] {
	return sync.OnceValue(func() *frozen.Codec[T] { return frozen.MustCodec[T](implementations...) })
}

var (
	occurring = append(routes.Registrations(),
		FunctionUse{},
		ConstantUse{},
		MethodUse{},
		StaticUse{},
		NewUse{},
		ClassConstantUse{},
		PropertyUse{},
		PassedUse{},
		AnyUse{},
		RelationUse{},
		RuledUse{},
		SerializedUse{},
		RequestUse{},
		ExpectedUse{},
		AttributeUse{},
		MagicUse{},
		ForwardedUse{},
		ServedUse{},
		HandedUse{},
		objectSender{},
		pestSender{},
		literalName(""), mixinName(""),
		unreadName{},
		routeEntry{},
		commandEntry{},
		jobEntry{},
		listenerEntry{},
		modelHookEntry{},
		phpunitEntry{},
		pestTestEntry{},
		everyRequestEntry{},
		macroEntry{},
		driverEntry{},
		configuredEntry{},
		exceptionEntry{},
		mcpEntry{},
		providerEntry{},
	)
	contentsCodec = codecOf[contents]()
	factsCodec    = codecOf[facts](occurring...)
	hooksCodec    = codecOf[hooks](occurring...)
	wiringCodec   = codecOf[wiring](occurring...)
	returnsCodec  = codecOf[storedReturns]()
)

func fingerprint(identity []byte) []byte {
	sum := sha256.Sum256(slices.Concat(contentsCodec().Fingerprint(), factsCodec().Fingerprint(), hooksCodec().Fingerprint(), wiringCodec().Fingerprint(), returnsFingerprint(), identity))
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
	r := &Results{trace: held.trace, texts: make([]string, len(held.texts)), paths: held.paths, files: make([]storedFile, len(held.paths))}
	if data, err = r.readTexts(data, held); err != nil {
		return nil, err
	}
	for i, stored := range held.parts {
		for one := range partCount {
			if !stored.has(one) {
				continue
			}
			size, err := frozen.Check(data)
			if err != nil {
				return nil, fmt.Errorf(errLeftOver, err, i, len(held.parts))
			}
			r.files[i][one] = data[:size:size]
			data = data[size:]
		}
	}
	if size, err = frozen.Check(data); err != nil {
		return nil, fmt.Errorf(errReturns, err)
	}
	r.returns = data[:size:size]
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
	return data[min(frozen.Aligned(at), len(data)):], nil
}

func (r *Results) Encode(w *bufio.Writer, identity []byte) error {
	held := contents{trace: r.trace, texts: make([]uint32, len(r.texts)), paths: r.paths, parts: make([]parts, len(r.files))}
	for i, file := range r.files {
		for one, block := range file {
			if block != nil {
				held.parts[i] |= 1 << one
			}
		}
	}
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
	if _, err := w.Write(frozen.Padding(size)); err != nil {
		return err
	}
	for _, file := range r.files {
		for _, block := range file {
			if _, err := w.Write(block); err != nil {
				return err
			}
		}
	}
	_, err = w.Write(r.returns)
	return err
}

func (s *Searcher) Reuse(r *Results, before func(changed map[string]index.Overlaid) (*index.Index, error)) (donor *index.Index, err error) {
	s.holdHooks(r)
	changed, ok := s.x.Since(&r.trace, r.texts)
	if !ok {
		return nil, nil
	}
	if len(changed) == 0 {
		s.hold(r)
		s.holdWirings(r)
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

func (s *Searcher) eachStored(r *Results, visit func(i, at int)) {
	for at, path := range r.paths {
		if i, ok := s.x.Position(path); ok {
			visit(i, at)
		}
	}
}

func (s *Searcher) hold(r *Results) {
	s.eachStored(r, func(i, at int) {
		stored := r.files[at][partFacts]
		s.memos[i] = &memo{stored: stored, unstorable: stored == nil}
	})
	s.returned = sync.OnceValue(func() *inferredReturns {
		returns := s.inferReturns()
		returnsCodec().Thaw(r.returns).into(returns)
		return returns
	})
}

func (s *Searcher) holdHooks(r *Results) {
	s.eachStored(r, func(i, at int) {
		source, stored := s.x.Sources()[i], r.files[at][partHooks]
		if stored == nil || source.Src != r.texts[at] {
			return
		}
		s.surveys[i] = &survey{source: source, stored: stored, hooks: sync.OnceValue(func() *hooks { return hooksCodec().Thaw(stored) })}
	})
}

func (s *Searcher) holdWirings(r *Results) {
	parallel.For(len(r.files), func(at int) {
		if i, ok := s.x.Position(r.paths[at]); ok && r.files[at][partWiring] != nil {
			s.wirings[i] = wiringCodec().Thaw(r.files[at][partWiring])
		}
	})
}

func (s *Searcher) Results() (*Results, error) {
	if !slices.ContainsFunc(s.memos, func(m *memo) bool { return m.analysed() && !m.unstorable }) {
		return nil, nil
	}
	trace, ok := s.x.Trace()
	if !ok {
		return nil, nil
	}
	sources, wirings := s.x.Sources(), s.wired()
	r := &Results{trace: trace, texts: make([]string, len(sources)), paths: make([]string, len(sources)), files: make([]storedFile, len(sources))}
	errs := make([]error, len(sources))
	parallel.For(len(sources), func(i int) {
		r.texts[i], r.paths[i] = sources[i].Src, sources[i].Path
		m, scanned := s.memos[i], s.surveys[i]
		r.files[i] = storedFile{partFacts: m.stored, partHooks: scanned.stored}
		var failed [partCount]error
		if m.analysed() {
			r.files[i][partFacts], failed[partFacts] = frozenPart(factsCodec(), m.facts.Load())
		}
		if scanned.stored == nil {
			r.files[i][partHooks], failed[partHooks] = frozenPart(hooksCodec(), scanned.hooks())
		}
		r.files[i][partWiring], failed[partWiring] = frozenPart(wiringCodec(), wirings[i])
		if err := errors.Join(failed[:]...); err != nil {
			errs[i] = fmt.Errorf(errFreeze, sources[i].Path, err)
		}
	})
	returns, err := returnsCodec().Freeze(s.returned().stored())
	if err = errors.Join(append(errs, err)...); err != nil {
		return nil, err
	}
	r.returns = returns
	return r, nil
}

func frozenPart[T any](codec *frozen.Codec[T], value *T) ([]byte, error) {
	block, err := codec.Freeze(value)
	if errors.Is(err, frozen.ErrSkipped) {
		return nil, nil
	}
	return block, err
}
