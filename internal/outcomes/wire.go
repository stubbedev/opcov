package outcomes

import (
	"bytes"
	"encoding/gob"
	"fmt"
)

const errIterationKind = "cannot decode a typed loop: unknown iteration %d"

type iterationKind uint8

const (
	nonEmptyIteration iterationKind = iota
	maybeEmptyIteration
	enteredIteration
	maybeSkippedIteration
)

type wireLoop struct {
	Offset uint32
	Kind   iterationKind
	Type   string
	Typed  bool
	First  Check
}

func (l TypedLoop) GobEncode() ([]byte, error) {
	w := wireLoop{Offset: l.Offset}
	switch iteration := l.Iteration.(type) {
	case NonEmpty:
		w.Kind, w.Type = nonEmptyIteration, iteration.Type
	case MaybeEmpty:
		w.Kind, w.Type, w.Typed = maybeEmptyIteration, iteration.Type, iteration.Typed
	case Entered:
		w.Kind, w.First = enteredIteration, iteration.First
	case MaybeSkipped:
		w.Kind = maybeSkippedIteration
	}
	var b bytes.Buffer
	err := gob.NewEncoder(&b).Encode(w)
	return b.Bytes(), err
}

func (l *TypedLoop) GobDecode(data []byte) error {
	var w wireLoop
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&w); err != nil {
		return err
	}
	l.Offset = w.Offset
	switch w.Kind {
	case nonEmptyIteration:
		l.Iteration = NonEmpty{Type: w.Type}
	case maybeEmptyIteration:
		l.Iteration = MaybeEmpty{Type: w.Type, Typed: w.Typed}
	case enteredIteration:
		l.Iteration = Entered{First: w.First}
	case maybeSkippedIteration:
		l.Iteration = MaybeSkipped{}
	default:
		return fmt.Errorf(errIterationKind, w.Kind)
	}
	return nil
}
