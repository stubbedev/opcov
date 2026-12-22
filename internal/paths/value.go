package paths

import (
	"maps"
	"slices"
)

type class uint16

const (
	classNull class = 1 << iota
	classFalse
	classTrue
	classZero
	classInt
	classFloatZero
	classFloat
	classEmptyString
	classStringZero
	classString
	classEmptyArray
	classArray
	classObject
	classResource
	classLimit
)

const (
	anyClass   = classLimit - 1
	anyBool    = classFalse | classTrue
	anyInt     = classZero | classInt
	anyFloat   = classFloatZero | classFloat
	anyString  = classEmptyString | classStringZero | classString
	anyArray   = classEmptyArray | classArray
	falsy      = classNull | classFalse | classZero | classFloatZero | classEmptyString | classStringZero | classEmptyArray | classObject
	truthy     = classTrue | classInt | classFloat | classString | classArray | classObject | classResource
	singletons = classNull | anyBool | classZero | classEmptyString | classStringZero | classEmptyArray
)

type literal struct {
	class class
	text  string
}

type value struct {
	classes  class
	only     []string
	excluded []string
	answers  map[string]bool
}

type test interface {
	assert(v value, holds bool) (value, bool)
}

type classTest struct {
	yes class
	no  class
}

func (t classTest) assert(v value, holds bool) (value, bool) {
	allowed := t.no
	if holds {
		allowed = t.yes
	}
	v.classes &= allowed
	return v, v.classes != 0
}

type literalTest struct {
	literals []literal
}

func (v value) mayBe(l literal) bool {
	if v.classes&l.class == 0 || slices.Contains(v.excluded, l.text) {
		return false
	}
	return v.only == nil || slices.Contains(v.only, l.text)
}

func (t literalTest) assert(v value, holds bool) (value, bool) {
	if holds {
		return t.among(v)
	}
	for _, l := range t.literals {
		if v.only != nil {
			v.only = slices.DeleteFunc(slices.Clone(v.only), func(text string) bool { return text == l.text })
		}
		if l.class&singletons != 0 {
			v.classes &^= l.class
			continue
		}
		if at, found := slices.BinarySearch(v.excluded, l.text); !found {
			v.excluded = slices.Insert(slices.Clone(v.excluded), at, l.text)
		}
	}
	return v, v.classes != 0 && (v.only == nil || len(v.only) > 0)
}

func (t literalTest) among(v value) (value, bool) {
	only := []string{}
	var classes class
	for _, l := range t.literals {
		if v.mayBe(l) {
			only = append(only, l.text)
			classes |= l.class
		}
	}
	slices.Sort(only)
	v.only = slices.Compact(only)
	v.classes &= classes
	return v, len(only) > 0
}

type looseTest struct {
	literal literal
	alike   class
	answer  answerTest
}

func (t looseTest) assert(v value, holds bool) (value, bool) {
	same := literalTest{literals: []literal{t.literal}}
	if v.classes&^t.alike == 0 {
		return same.assert(v, holds)
	}
	if !holds {
		different, possible := same.assert(v, false)
		if !possible {
			return v, false
		}
		v = different
	}
	return t.answer.assert(v, holds)
}

type answerTest struct {
	question   string
	unstable   class
	onlyWhenIs class
	onceTrue   bool
}

func (t answerTest) assert(v value, holds bool) (value, bool) {
	if holds && t.onlyWhenIs != 0 {
		v.classes &= t.onlyWhenIs
		if v.classes == 0 {
			return v, false
		}
	}
	if known, answered := v.answers[t.question]; answered {
		return v, known == holds || v.classes&t.unstable != 0
	}
	if !holds && t.onceTrue {
		return v, true
	}
	v.answers = maps.Clone(v.answers)
	if v.answers == nil {
		v.answers = map[string]bool{}
	}
	v.answers[t.question] = holds
	return v, true
}
