package blade

import (
	"crypto/sha256"
	"errors"
	"io"
	"slices"
	"sync"

	"github.com/stubbedev/opcov/internal/frozen"
)

type question uint8

const (
	asksClass question = iota
	asksEntry
	asksContents
)

type answer struct {
	question question
	name     string
	known    bool
	class    ClassShape
	entry    Entry
	contents string
}

func (a answer) again(lookup Lookup) answer { return ask(lookup, a.question, a.name) }

func ask(lookup Lookup, asked question, name string) answer {
	found := answer{question: asked, name: name}
	switch asked {
	case asksClass:
		found.class, found.known = lookup.Class(name)
	case asksEntry:
		found.entry, found.known = lookup.Entry(name)
	case asksContents:
		found.contents, found.known = lookup.Contents(name)
	}
	return found
}

func (a answer) equal(b answer) bool {
	return a.known == b.known && a.entry == b.entry && a.contents == b.contents && slices.Equal(a.class.Parameters, b.class.Parameters)
}

type recorder struct {
	lookup  Lookup
	answers []answer
}

func (r *recorder) ask(asked question, name string) answer {
	found := ask(r.lookup, asked, name)
	r.answers = append(r.answers, found)
	return found
}

func (r *recorder) Class(name string) (ClassShape, bool) {
	found := r.ask(asksClass, name)
	return found.class, found.known
}

func (r *recorder) Entry(path string) (Entry, bool) {
	found := r.ask(asksEntry, path)
	return found.entry, found.known
}

func (r *recorder) Contents(path string) (string, bool) {
	found := r.ask(asksContents, path)
	return found.contents, found.known
}

type kept struct {
	source   [sha256.Size]byte
	answers  []answer
	compiled *Compiled
	failure  string
}

// Kinds has a value of every type a directive, its pieces or the arguments of a
// Livewire component can have, for what stores them.
func Kinds() []any {
	return []any{
		includeAlias{},
		AttributeArguments{},
		ExpressionArguments(""),
		TemplateHandler{},
		OpaqueHandler{},
		condition{},
		endCondition{},
		componentAlias{},
		endComponentAlias{},
		TextPiece(""),
		ExpressionPiece{},
	}
}

func codec[T any](implementations ...any) func() *frozen.Codec[T] {
	return sync.OnceValue(func() *frozen.Codec[T] { return frozen.MustCodec[T](implementations...) })
}

var (
	keptCodec        = codec[kept](Kinds()...)
	environmentCodec = codec[Environment](Kinds()...)
)

func KeptFingerprint() []byte {
	return slices.Concat(keptCodec().Fingerprint(), environmentCodec().Fingerprint())
}

type Keeper struct {
	environment *Environment
	digest      [sha256.Size]byte
}

func NewKeeper(environment *Environment) (*Keeper, error) {
	stored, err := environmentCodec().Freeze(environment)
	if err != nil {
		return nil, err
	}
	return &Keeper{environment: environment, digest: sha256.Sum256([]byte(stored))}, nil
}

type Kept struct {
	Stored string
	Fresh  bool
}

func (k *Keeper) Compile(previous, template, path string, lookup Lookup) (*Compiled, Kept, error) {
	hash := sha256.New()
	hash.Write(k.digest[:])
	_, _ = io.WriteString(hash, path)
	hash.Write([]byte{0})
	_, _ = io.WriteString(hash, template)
	source := [sha256.Size]byte(hash.Sum(nil))
	if previous != "" {
		if held := keptCodec().Thaw(previous); held.source == source && held.answeredBy(lookup) {
			return held.compiled, Kept{Stored: previous}, held.failed()
		}
	}
	recording := &recorder{lookup: lookup}
	compiled, err := Compile(template, path, k.environment, recording)
	made := kept{source: source, answers: recording.answers, compiled: compiled}
	if err != nil {
		made.failure = err.Error()
	}
	stored, unstored := keptCodec().Freeze(&made)
	if unstored != nil {
		return nil, Kept{}, unstored
	}
	return compiled, Kept{Stored: stored, Fresh: true}, made.failed()
}

func (k *kept) failed() error {
	if k.failure == "" {
		return nil
	}
	return errors.New(k.failure)
}

func (k *kept) answeredBy(lookup Lookup) bool {
	for _, held := range k.answers {
		if !held.equal(held.again(lookup)) {
			return false
		}
	}
	return true
}
