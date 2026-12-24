package frozen_test

import (
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/opcov/internal/frozen"
)

type shape interface{ area() int }

type square struct {
	side int
	name string
}

type unit struct{}

type nested struct {
	of   shape
	many map[string][]string
}

func (s square) area() int { return s.side * s.side }
func (unit) area() int     { return 1 }
func (n nested) area() int { return n.of.area() }

type key struct{ a, b string }

type sample struct {
	small  uint8
	text   string
	empty  []string
	texts  []string
	inner  [2]key
	link   *square
	twice  *square
	shapes []shape
	table  map[key][]shape
	flags  map[string]bool
	bytes  []byte
	deep   map[string]map[string]int
	apart  func() `frozen:"-"`
}

func filled() sample {
	linked := &square{side: 4, name: "linked"}
	return sample{
		small: 7, text: "text", empty: []string{}, texts: []string{"a", "", "text", strings.Repeat("long", 5000)},
		inner: [2]key{{"x", "y"}, {"", "z"}}, link: linked, twice: linked,
		shapes: []shape{square{side: 2, name: "two"}, nil, unit{}, nested{of: square{side: 3}, many: map[string][]string{"k": {"v", "w"}, "n": nil}}},
		table:  map[key][]shape{{"a", "b"}: {unit{}, square{name: "in a map"}}, {"c", ""}: nil},
		flags:  map[string]bool{}, bytes: []byte("bytes"),
		deep: map[string]map[string]int{"outer": {"inner": 1}, "nil": nil},
	}
}

func frozenSample(t testing.TB, value sample) (*frozen.Codec[sample], string) {
	t.Helper()
	c, err := frozen.NewCodec[sample](square{}, unit{}, nested{})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := c.Freeze(&value)
	if err != nil {
		t.Fatal(err)
	}
	return c, stored
}

func TestAFrozenValueThawsAsItWas(t *testing.T) {
	for name, want := range map[string]sample{"filled": filled(), "zero": {}} {
		c, stored := frozenSample(t, want)
		if err := frozen.Check(stored); err != nil {
			t.Errorf("%s: Check = %v", name, err)
		}
		if err := frozen.Check(stored + "trailing"); !errors.Is(err, frozen.ErrCorrupt) {
			t.Errorf("%s: Check with trailing bytes = %v, want %v", name, err, frozen.ErrCorrupt)
		}
		got := c.Thaw(stored)
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("%s: thawed %+v, want %+v", name, *got, want)
		}
		if got.link != got.twice {
			t.Errorf("%s: a shared pointer thawed as two", name)
		}
	}
}

func TestAPartOfAThawedValueKeepsWhatItHoldsAlive(t *testing.T) {
	value := filled()
	c, stored := frozenSample(t, value)
	parts := make([]shape, 200)
	tables := make([]map[key][]shape, len(parts))
	for i := range parts {
		thawed := c.Thaw(stored)
		parts[i], tables[i] = thawed.shapes[3], thawed.table
	}
	for range 5 {
		runtime.GC()
		for range 1000 {
			runtime.KeepAlive(filled())
		}
	}
	for i := range parts {
		if !reflect.DeepEqual(parts[i], value.shapes[3]) || !reflect.DeepEqual(tables[i], value.table) {
			t.Fatalf("after a collection the parts are %+v and %+v", parts[i], tables[i])
		}
	}
}

func TestAThawedValueIsCollected(t *testing.T) {
	c, stored := frozenSample(t, filled())
	const thaws = 50
	collected := make(chan struct{}, thaws)
	for range thaws {
		thawed := c.Thaw(stored)
		runtime.AddCleanup(thawed, func(done chan struct{}) { done <- struct{}{} }, collected)
	}
	for range 20 {
		runtime.GC()
	}
	for range thaws {
		<-collected
	}
}

func TestADamagedValueIsRefused(t *testing.T) {
	_, stored := frozenSample(t, filled())
	for at := 0; at < len(stored); at += 97 {
		damaged := []byte(stored)
		damaged[at] ^= 0x10
		if err := frozen.Check(string(damaged)); !errors.Is(err, frozen.ErrCorrupt) {
			t.Fatalf("Check of a value damaged at %d = %v, want %v", at, err, frozen.ErrCorrupt)
		}
		if err := frozen.Check(stored[:at]); !errors.Is(err, frozen.ErrCorrupt) {
			t.Fatalf("Check of the first %d bytes = %v, want %v", at, err, frozen.ErrCorrupt)
		}
	}
}

func TestEqualValuesFreezeToTheSameBytes(t *testing.T) {
	_, first := frozenSample(t, filled())
	for range 20 {
		if _, again := frozenSample(t, filled()); again != first {
			t.Fatal("freezing an equal value again gives other bytes")
		}
	}
	type padded struct {
		small uint8
		wide  uint64
		last  uint8
	}
	c, err := frozen.NewCodec[padded]()
	if err != nil {
		t.Fatal(err)
	}
	var stored [2]string
	for i, garbage := range []byte{0, 0xff} {
		var value padded
		raw := memory.BorrowValueBytes(&value)
		for at := range raw {
			raw[at] = garbage
		}
		value.small, value.wide, value.last = 1, 2, 3
		if stored[i], err = c.Freeze(&value); err != nil {
			t.Fatal(err)
		}
	}
	if stored[0] != stored[1] {
		t.Error("the padding of a value is stored")
	}
}

func TestEqualValuesAreStoredOnce(t *testing.T) {
	one := sample{shapes: []shape{square{side: 1, name: "same"}}, deep: map[string]map[string]int{"a": {"x": 1}}}
	many := one
	for range 1000 {
		many.shapes = append(many.shapes, square{side: 1, name: "same"})
	}
	_, small := frozenSample(t, one)
	_, large := frozenSample(t, many)
	const interfaceWords = 2
	if limit := len(small) + 1000*interfaceWords*(8+4) + 64; len(large) > limit {
		t.Errorf("1000 equal values take %d bytes beside %d for one, want at most %d", len(large), len(small), limit)
	}
}

type ring struct{ next *ring }

func TestWhatCannotBeFrozenIsRefused(t *testing.T) {
	if _, err := frozen.NewCodec[struct{ f func() }](); !errors.Is(err, frozen.ErrUnsupported) {
		t.Errorf("NewCodec of a function = %v, want %v", err, frozen.ErrUnsupported)
	}
	if _, err := frozen.NewCodec[struct{ s shape }](); !errors.Is(err, frozen.ErrUnsupported) {
		t.Errorf("NewCodec of an interface without implementations = %v, want %v", err, frozen.ErrUnsupported)
	}
	rings, err := frozen.NewCodec[ring]()
	if err != nil {
		t.Fatal(err)
	}
	var around ring
	around.next = &around
	if _, err := rings.Freeze(&around); !errors.Is(err, frozen.ErrUnsupported) {
		t.Errorf("Freeze of a cycle = %v, want %v", err, frozen.ErrUnsupported)
	}
	c, err := frozen.NewCodec[sample](square{})
	if err != nil {
		t.Fatal(err)
	}
	for name, refused := range map[string]struct {
		value sample
		err   error
	}{
		"an unlisted implementation": {sample{shapes: []shape{unit{}}}, frozen.ErrUnsupported},
		"a filled skipped field":     {sample{apart: func() {}}, frozen.ErrSkipped},
	} {
		if _, err := c.Freeze(&refused.value); !errors.Is(err, refused.err) {
			t.Errorf("Freeze of %s = %v, want %v", name, err, refused.err)
		}
	}
}

func BenchmarkThaw(b *testing.B) {
	for name, value := range map[string]sample{"filled": filled(), "zero": {}} {
		b.Run(name, func(b *testing.B) {
			c, stored := frozenSample(b, value)
			b.ReportAllocs()
			for b.Loop() {
				c.Thaw(stored)
			}
		})
	}
}
