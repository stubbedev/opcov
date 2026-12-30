package pcre

import (
	"errors"

	"github.com/stubbedev/phpkit/token"
)

const (
	maxRepeat             = 65535
	maxVariableLookbehind = 255
)

// Check tells why PHP does not compile a pattern, with its delimiters and modifiers. It
// gives no error for one with syntax that the package does not know.
func Check(pattern string) error {
	body, modifiers, err := Split(pattern)
	if err != nil {
		return err
	}
	p := newParser(body, modifiers)
	defer p.release()
	if _, err := p.pattern(); err != nil {
		if errors.Is(err, ErrUnsupported) {
			return nil
		}
		return err
	}
	captures := 0
	for _, n := range p.nodes {
		if n.kind == kindCapturing || n.kind == kindNamed {
			captures++
		}
	}
	for _, n := range p.nodes {
		if n.lookbehind && !p.boundedLookbehind(n.children[0]) || n.refersPast(captures) {
			return ErrSyntax
		}
	}
	return nil
}

func (n node) refersPast(captures int) bool {
	return n.token == tokenBackreference && len(n.value) == 1 && int(n.value[0]-token.CharDigitZero) > captures
}

type length struct {
	min, max int
	unknown  bool
}

func (p *parser) boundedLookbehind(content int) bool {
	branches := []int{content}
	if n := p.nodes[content]; n.kind == kindAlternation {
		branches = n.children
	}
	for _, b := range branches {
		l := p.length(b)
		if !l.unknown && l.min != l.max && (l.max == unbounded || l.max > maxVariableLookbehind) {
			return false
		}
	}
	return true
}

func (p *parser) length(n int) length {
	switch nd := p.nodes[n]; nd.kind {
	case kindToken:
		return tokenLength(nd)
	case kindClass, kindNegatedClass:
		return length{min: 1, max: 1}
	case kindConcat:
		var sum length
		for _, c := range nd.children {
			sum = sum.plus(p.length(c))
		}
		return sum
	case kindAlternation:
		l := p.length(nd.children[0])
		for _, c := range nd.children[1:] {
			l = l.or(p.length(c))
		}
		return l
	case kindQuantified:
		return p.length(nd.children[0]).times(nd.min, nd.max)
	case kindCapturing, kindNamed, kindNonCapturing, kindReset:
		return p.length(nd.children[0])
	case kindAssertion, kindNegatedAssertion:
		return length{}
	}
	return length{unknown: true}
}

func tokenLength(nd node) length {
	switch nd.token {
	case tokenLiteral, tokenCharacter:
		if nd.value == token.TextNone {
			return length{}
		}
		return length{min: 1, max: 1}
	case tokenCharType:
		if nd.value[1] == escapeCluster || nd.value[1] == escapeNewline {
			return length{unknown: true}
		}
		return length{min: 1, max: 1}
	case tokenAnchor:
		return length{}
	}
	return length{unknown: true}
}

func (l length) plus(o length) length {
	sum := length{min: l.min + o.min, max: l.max + o.max, unknown: l.unknown || o.unknown}
	if l.max == unbounded || o.max == unbounded {
		sum.max = unbounded
	}
	return sum
}

func (l length) or(o length) length {
	either := length{min: min(l.min, o.min), max: max(l.max, o.max), unknown: l.unknown || o.unknown}
	if l.max == unbounded || o.max == unbounded {
		either.max = unbounded
	}
	return either
}

func (l length) times(low, high int) length {
	if l.max == 0 || high == 0 {
		return length{unknown: l.unknown}
	}
	repeated := length{min: l.min * low, max: unbounded, unknown: l.unknown}
	if l.max != unbounded && high != unbounded {
		repeated.max = l.max * high
	}
	return repeated
}

func (p *parser) posixEnd() int {
	kind := p.src[p.at+1]
	for i := p.at + 2; i+1 < len(p.src); i++ {
		switch c := p.src[i]; {
		case c == token.CharBackslash && (p.src[i+1] == token.CharRightBracket || p.src[i+1] == token.CharBackslash):
			i++
		case c == token.CharRightBracket, c == token.CharLeftBracket && p.src[i+1] == kind:
			return -1
		case c == kind && p.src[i+1] == token.CharRightBracket:
			return i + 2
		}
	}
	return -1
}
