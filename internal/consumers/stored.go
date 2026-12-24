package consumers

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/opcov/internal/frozen"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/mapped"
	"github.com/stubbedev/opcov/internal/parallel"
	"github.com/stubbedev/opcov/internal/routes"
)

const (
	resultsKind = "opcov results 4"

	errLeftOver  = "%w: %d of %d stored results are there"
	errSpare     = "%w: %d byte(s) are left over after the stored %s"
	errImage     = "%w: %w"
	errTexts     = "%w: the checksum of the stored %s does not match"
	errFreeze    = "cannot store what %s uses: %w"
	errReturns   = "cannot read the stored return types: %w"
	errListeners = "cannot read the stored listeners: %w"
)

var ErrCorruptResults = frozen.ErrCorrupt

type part uint8

const (
	partFacts part = iota
	partHooks
	partWiring
	partCount
)

const (
	resultsMark = iota
	resultsHead
	resultsTexts
	resultsHeard
	resultsParts
	resultsReturns
	resultsListeners
	resultsSections
)

type partSizes [partCount]uint32

type contents struct {
	trace   index.Trace
	texts   lengths
	heard   lengths
	untyped []string
	paths   []string
	parts   []partSizes
}

type lengths struct {
	sizes    []uint32
	checksum uint32
}

func lengthsOf(all []string) lengths {
	l := lengths{sizes: make([]uint32, len(all))}
	for i, one := range all {
		l.sizes[i] = uint32(len(one))
		l.checksum = frozen.Checksum(l.checksum, one)
	}
	return l
}

func (l lengths) split(data, what string) ([]string, error) {
	if frozen.Checksum(0, data) != l.checksum {
		return nil, fmt.Errorf(errTexts, ErrCorruptResults, what)
	}
	split := make([]string, len(l.sizes))
	for i, size := range l.sizes {
		if int(size) > len(data) {
			return nil, fmt.Errorf(errLeftOver, ErrCorruptResults, i, len(l.sizes))
		}
		split[i], data = data[:size], data[size:]
	}
	if len(data) > 0 {
		return nil, fmt.Errorf(errSpare, ErrCorruptResults, len(data), what)
	}
	return split, nil
}

type storedFile [partCount]string

// The texts and files of decoded results are views of the data they were
// decoded from.
type Results struct {
	trace     index.Trace
	texts     []string
	heard     []string
	untyped   []string
	paths     []string
	files     []storedFile
	returns   string
	listeners string
}

type storedListeners struct {
	found   listeners
	untyped []Untyped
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
	contentsCodec  = codecOf[contents]()
	factsCodec     = codecOf[facts](occurring...)
	hooksCodec     = codecOf[hooks](occurring...)
	wiringCodec    = codecOf[wiring](occurring...)
	returnsCodec   = codecOf[storedReturns]()
	listenersCodec = codecOf[storedListeners]()
)

func fingerprint(identity []byte) []byte {
	sum := sha256.Sum256(slices.Concat(contentsCodec().Fingerprint(), factsCodec().Fingerprint(), hooksCodec().Fingerprint(), wiringCodec().Fingerprint(), returnsFingerprint(), listenersCodec().Fingerprint(), identity))
	return sum[:]
}

func ReadResults(path string, identity []byte) (*mapped.File, *Results, error) {
	file, err := mapped.Open(path, resultsKind)
	switch {
	case errors.Is(err, memory.ErrImageMismatch):
		return nil, nil, nil
	case errors.Is(err, memory.ErrNotImageFile):
		return nil, nil, fmt.Errorf(errImage, ErrCorruptResults, err)
	case err != nil:
		return nil, nil, err
	}
	sections, err := file.Sections(resultsSections)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf(errImage, ErrCorruptResults, err), file.Close())
	}
	r, err := decodeResults(sections, identity)
	if err != nil || r == nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	return file, r, nil
}

func decodeResults(sections []string, identity []byte) (*Results, error) {
	if sections[resultsMark] != string(fingerprint(identity)) {
		return nil, nil
	}
	if err := frozen.Check(sections[resultsHead]); err != nil {
		return nil, err
	}
	held := contentsCodec().Thaw(sections[resultsHead])
	r := &Results{trace: held.trace, untyped: held.untyped, paths: held.paths, files: make([]storedFile, len(held.paths)), returns: sections[resultsReturns], listeners: sections[resultsListeners]}
	var err error
	if r.texts, err = held.texts.split(sections[resultsTexts], "sources"); err != nil {
		return nil, err
	}
	if r.heard, err = held.heard.split(sections[resultsHeard], "words"); err != nil {
		return nil, err
	}
	data := sections[resultsParts]
	for i, sizes := range held.parts {
		for one, size := range sizes {
			if size == 0 {
				continue
			}
			if int(size) > len(data) {
				return nil, fmt.Errorf(errLeftOver, ErrCorruptResults, i, len(held.parts))
			}
			if err := frozen.Check(data[:size]); err != nil {
				return nil, fmt.Errorf(errLeftOver, err, i, len(held.parts))
			}
			r.files[i][one], data = data[:size], data[size:]
		}
	}
	if len(data) > 0 {
		return nil, fmt.Errorf(errSpare, ErrCorruptResults, len(data), "results")
	}
	if err := frozen.Check(r.returns); err != nil {
		return nil, fmt.Errorf(errReturns, err)
	}
	if r.listeners == "" {
		return r, nil
	}
	if err := frozen.Check(r.listeners); err != nil {
		return nil, fmt.Errorf(errListeners, err)
	}
	return r, nil
}

func (r *Results) Write(path string, identity []byte) error {
	held := contents{trace: r.trace, texts: lengthsOf(r.texts), heard: lengthsOf(r.heard), untyped: r.untyped, paths: r.paths, parts: make([]partSizes, len(r.files))}
	blocks := make([]string, 0, int(partCount)*len(r.files))
	for i, file := range r.files {
		for one, block := range file {
			held.parts[i][one] = uint32(len(block))
			blocks = append(blocks, block)
		}
	}
	head, err := contentsCodec().Freeze(&held)
	if err != nil {
		return err
	}
	sections := make([][]string, resultsSections)
	sections[resultsMark], sections[resultsHead], sections[resultsTexts], sections[resultsHeard], sections[resultsParts], sections[resultsReturns], sections[resultsListeners] = []string{string(fingerprint(identity))}, []string{head}, r.texts, r.heard, blocks, []string{r.returns}, []string{r.listeners}
	return mapped.Write(path, resultsKind, sections...)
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
		s.heldListeners = r.listeners
		return nil, nil
	}
	if donor, err = before(changed); err != nil {
		return nil, err
	}
	from := New(donor, Runtime(donor))
	from.hold(r)
	from.holdHooks(r)
	from.holdWirings(r)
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
		m := &memo{stored: stored, unstorable: stored == ""}
		if stored != "" {
			m.heard, m.untyped = r.heard[at], r.untyped[at]
		}
		s.memos[i] = m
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
		if stored == "" || source.Src != r.texts[at] {
			return
		}
		s.surveys[i] = &survey{source: source, stored: stored, hooks: sync.OnceValue(func() *hooks { return hooksCodec().Thaw(stored) })}
	})
}

func (s *Searcher) holdWirings(r *Results) {
	s.eachStored(r, func(i, at int) { s.wiringData[i] = r.files[at][partWiring] })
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
	r := &Results{trace: trace, texts: make([]string, len(sources)), heard: make([]string, len(sources)), untyped: make([]string, len(sources)), paths: make([]string, len(sources)), files: make([]storedFile, len(sources))}
	errs := make([]error, len(sources))
	parallel.For(len(sources), func(i int) {
		r.texts[i], r.paths[i] = sources[i].Src, sources[i].Path
		m, scanned := s.memos[i], s.surveys[i]
		r.files[i] = storedFile{partFacts: m.stored, partHooks: scanned.stored, partWiring: s.wiringData[i]}
		r.heard[i], r.untyped[i] = m.heard, m.untyped
		if known := m.facts.Load(); known != nil {
			r.heard[i], r.untyped[i] = known.heard(), known.untyped
		}
		var failed [partCount]error
		if m.analysed() {
			r.files[i][partFacts], failed[partFacts] = frozenPart(factsCodec(), m.facts.Load())
		}
		if scanned.stored == "" {
			r.files[i][partHooks], failed[partHooks] = frozenPart(hooksCodec(), scanned.hooks())
		}
		if s.wiringData[i] == "" {
			r.files[i][partWiring], failed[partWiring] = frozenPart(wiringCodec(), wirings[i])
		}
		if err := errors.Join(failed[:]...); err != nil {
			errs[i] = fmt.Errorf(errFreeze, sources[i].Path, err)
		}
	})
	returns, err := returnsCodec().Freeze(s.returned().stored())
	r.listeners = s.heldListeners
	if r.listeners == "" && s.listened != nil {
		var unstored error
		r.listeners, unstored = frozenPart(listenersCodec(), s.listened)
		err = errors.Join(err, unstored)
	}
	if err = errors.Join(append(errs, err)...); err != nil {
		return nil, err
	}
	r.returns = returns
	return r, nil
}

func frozenPart[T any](codec *frozen.Codec[T], value *T) (string, error) {
	block, err := codec.Freeze(value)
	if errors.Is(err, frozen.ErrSkipped) {
		return "", nil
	}
	return block, err
}
