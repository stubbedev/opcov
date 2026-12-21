package outcomes

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"testing"
)

func TestATypedLoopCrossesGobWithItsIteration(t *testing.T) {
	for _, iteration := range []Iteration{
		NonEmpty{Type: "non-empty-list<int>"},
		MaybeEmpty{Type: "list<int>", Typed: true},
		Entered{First: Check{Left: 0, Comparison: Less, Right: 3}},
		MaybeSkipped{},
	} {
		sent := Outcomes{Loops: []TypedLoop{{Offset: 42, Iteration: iteration}}}
		var b bytes.Buffer
		if err := gob.NewEncoder(&b).Encode(sent); err != nil {
			t.Fatalf("encode %#v: %v", iteration, err)
		}
		var received Outcomes
		if err := gob.NewDecoder(&b).Decode(&received); err != nil {
			t.Fatalf("decode %#v: %v", iteration, err)
		}
		if !reflect.DeepEqual(received, sent) {
			t.Errorf("sent %#v, received %#v", sent, received)
		}
	}
}
