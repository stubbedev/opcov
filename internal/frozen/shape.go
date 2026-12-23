package frozen

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"unsafe"
)

const (
	wordSize  = unsafe.Sizeof(uintptr(0))
	Alignment = 8

	skipTag   = "frozen"
	skipValue = "-"

	errHolds    = "%w: %s"
	errUnlisted = "%w: no implementation of %s is listed"
)

var ErrUnsupported = errors.New("a value of this type cannot be frozen")

type operation uint8

const (
	freezesText operation = iota
	freezesSlice
	freezesPointer
	freezesInterface
	freezesMap
	freezesNothing
)

type field struct {
	offset    uintptr
	operation operation
	element   *shape
	key       *shape
	typ       reflect.Type
	number    uint32
}

type gap struct{ from, to uintptr }

type shape struct {
	typ    reflect.Type
	size   uintptr
	fields []field
	gaps   []gap
}

type implementation struct {
	table uintptr
	shape *shape
}

type dynamic struct{ declared, concrete reflect.Type }

type shapes struct {
	concrete        []reflect.Type
	known           map[reflect.Type]*shape
	numbers         map[dynamic]uint32
	implementations []implementation
	maps            []field
	described       io.Writer
}

func (s *shapes) of(t reflect.Type) (*shape, error) {
	if known, ok := s.known[t]; ok {
		return known, nil
	}
	found := &shape{typ: t, size: t.Size()}
	s.known[t] = found
	if _, err := fmt.Fprintf(s.described, "%s %d\n", t, t.Size()); err != nil {
		return nil, err
	}
	return found, s.collect(found, t, 0)
}

func (s *shapes) collect(into *shape, t reflect.Type, at uintptr) error {
	if _, err := fmt.Fprintf(s.described, "%d %s %s\n", at, t.Kind(), t); err != nil {
		return err
	}
	f := field{offset: at, typ: t}
	var err error
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return nil
	case reflect.Struct:
		end := at
		for inner := range t.Fields() {
			into.pad(end, at+inner.Offset)
			end = at + inner.Offset + inner.Type.Size()
			if inner.Tag.Get(skipTag) == skipValue {
				into.fields = append(into.fields, field{offset: at + inner.Offset, operation: freezesNothing, typ: inner.Type})
				continue
			}
			if err := s.collect(into, inner.Type, at+inner.Offset); err != nil {
				return fmt.Errorf("%s.%s: %w", t, inner.Name, err)
			}
		}
		into.pad(end, at+t.Size())
		return nil
	case reflect.Array:
		for i := range t.Len() {
			if err := s.collect(into, t.Elem(), at+uintptr(i)*t.Elem().Size()); err != nil {
				return err
			}
		}
		return nil
	case reflect.String:
		f.operation = freezesText
	case reflect.Slice:
		f.operation = freezesSlice
		f.element, err = s.of(t.Elem())
	case reflect.Pointer:
		f.operation = freezesPointer
		f.element, err = s.of(t.Elem())
	case reflect.Map:
		f.operation = freezesMap
		f.number = uint32(len(s.maps))
		s.maps = append(s.maps, f)
		if f.key, err = s.of(t.Key()); err == nil {
			f.element, err = s.of(t.Elem())
		}
		s.maps[f.number] = f
	case reflect.Interface:
		f.operation = freezesInterface
		err = s.implement(t)
	default:
		return fmt.Errorf(errHolds, ErrUnsupported, t)
	}
	into.fields = append(into.fields, f)
	return err
}

func (s *shape) pad(from, to uintptr) {
	if from < to {
		s.gaps = append(s.gaps, gap{from: from, to: to})
	}
}

func (s *shapes) implement(declared reflect.Type) error {
	listed := false
	for _, concrete := range s.concrete {
		if !concrete.Implements(declared) {
			continue
		}
		listed = true
		key := dynamic{declared: declared, concrete: concrete}
		if _, known := s.numbers[key]; known {
			continue
		}
		s.numbers[key] = uint32(len(s.implementations))
		held := reflect.New(declared)
		held.Elem().Set(reflect.Zero(concrete))
		s.implementations = append(s.implementations, implementation{table: *(*uintptr)(held.UnsafePointer())})
		if storedDirectly(concrete) {
			return fmt.Errorf(errHolds, ErrUnsupported, concrete)
		}
		found, err := s.of(concrete)
		if err != nil {
			return err
		}
		s.implementations[s.numbers[key]].shape = found
	}
	if !listed {
		return fmt.Errorf(errUnlisted, ErrUnsupported, declared)
	}
	return nil
}

func storedDirectly(t reflect.Type) bool {
	if t.Size() != wordSize {
		return false
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return true
	case reflect.Struct:
		for inner := range t.Fields() {
			if storedDirectly(inner.Type) {
				return true
			}
		}
	case reflect.Array:
		return storedDirectly(t.Elem())
	}
	return false
}
