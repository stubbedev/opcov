package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	pragmaMark            = "@"
	pragmaPHPStanNextLine = "@phpstan-ignore-next-line"
	pragmaPHPStanLine     = "@phpstan-ignore-line"
	pragmaPHPStan         = "@phpstan-ignore"
	pragmaPsalm           = "@psalm-suppress"
	pragmaMagoExpect      = "@mago-expect"
	pragmaMagoIgnore      = "@mago-ignore"
	magoCategory          = "analysis"
	pragmaSeparators      = " \t,"
	pragmaEnd             = "\r\n"
	pragmaSpace           = " \t*"
)

type reach uint8

const (
	reachLine reach = iota
	reachNextLine
	reachAuto
	reachStatement
)

// Pragmas is a set of tools whose comments silence issues.
type Pragmas uint8

const (
	PHPStanPragmas Pragmas = 1 << iota
	PsalmPragmas
	MagoPragmas

	AllPragmas = PHPStanPragmas | PsalmPragmas | MagoPragmas
)

// In tells whether src has a comment of one of these tools, and so may suppress issues.
func (p Pragmas) In(src string) bool {
	return slices.ContainsFunc(directives[:], func(d directive) bool { return p&d.tool != 0 && strings.Contains(src, d.text) })
}

type directive struct {
	text  string
	tool  Pragmas
	reach reach
	codes func(list string) silencedCodes
}

type silencedCodes struct {
	any     codeSet
	faulted [numFaults]codeSet
}

func (s silencedCodes) union(o silencedCodes) silencedCodes {
	s.any = s.any.union(o.any)
	for f := range s.faulted {
		s.faulted[f] = s.faulted[f].union(o.faulted[f])
	}
	return s
}

func (s silencedCodes) empty() bool { return s == silencedCodes{} }

func (s silencedCodes) cover(c Code, found faults) bool {
	if s.any.has(c) {
		return true
	}
	for f, silenced := range s.faulted {
		if found.has(fault(f)) && !silenced.has(c) {
			return false
		}
	}
	return true
}

var directives = [...]directive{
	{pragmaPHPStanNextLine, PHPStanPragmas, reachNextLine, everyCode},
	{pragmaPHPStanLine, PHPStanPragmas, reachLine, everyCode},
	{pragmaPHPStan, PHPStanPragmas, reachAuto, phpstanCodes},
	{pragmaPsalm, PsalmPragmas, reachStatement, psalmCodes},
	{pragmaMagoExpect, MagoPragmas, reachStatement, magoCodes},
	{pragmaMagoIgnore, MagoPragmas, reachStatement, magoCodes},
}

func everyCode(string) silencedCodes {
	var all codeSet
	for c := range registeredCodes() {
		if c != UnusedPragma {
			all.add(c)
		}
	}
	return silencedCodes{any: all}
}

func phpstanCodes(list string) silencedCodes {
	if cut := strings.IndexByte(list, token.CharLeftParen); cut >= 0 {
		list = list[:cut]
	}
	if strings.TrimSpace(list) == token.TextNone {
		return everyCode(list)
	}
	var set codeSet
	for id := range strings.FieldsFuncSeq(list, separator) {
		set = set.union(identifierCodes[id])
	}
	return silencedCodes{any: set}
}

func psalmCodes(list string) silencedCodes {
	var set silencedCodes
	for name := range strings.FieldsFuncSeq(list, separator) {
		set = set.union(psalmNames[name])
	}
	return set
}

func magoCodes(list string) silencedCodes {
	var set codeSet
	for field := range strings.FieldsSeq(list) {
		category, names, ok := strings.Cut(field, string(rune(token.CharColon)))
		if !ok || category != magoCategory {
			continue
		}
		for name := range strings.FieldsFuncSeq(names, separator) {
			if c, ok := ParseCode(name); ok {
				set.add(c)
			}
		}
	}
	return silencedCodes{any: set}
}

func separator(r rune) bool { return strings.ContainsRune(pragmaSeparators, r) }

var psalmNames = func() map[string]silencedCodes {
	m := make(map[string]silencedCodes, numCodes)
	silence := func(name string, c Code, covered faults) {
		set := m[name]
		if covered == 0 {
			set.any.add(c)
		}
		for f := range set.faulted {
			if covered.has(fault(f)) {
				set.faulted[f].add(c)
			}
		}
		m[name] = set
	}
	for name, reported := range PsalmIssueTypes() {
		covered := namedFaults(name)
		for _, c := range reported {
			if covered != 0 && aboutSameSubject(name, c) {
				silence(name, c, covered)
			}
		}
	}
	for c := range numCodes {
		name := codeTable[c].psalm
		covered := faults(0)
		if _, ok := faultSubjectOf(c); ok {
			covered = namedFaults(name)
		}
		silence(name, c, covered)
	}
	return m
}()

type pragma struct {
	from, to uint32
	codes    silencedCodes
	span     ast.Span
	used     bool
}

type pragmas struct {
	tools  Pragmas
	list   []pragma
	tokens []lexer.Token
}

func (p *pragmas) parse(tree *ast.File, src string) {
	p.list = p.list[:0]
	if !p.tools.In(src) {
		return
	}
	p.tokens = lexer.AppendSyntax(p.tokens[:0], src, token.Latest)
	for i, t := range p.tokens {
		if t.Kind != token.Comment && t.Kind != token.DocComment {
			continue
		}
		p.comment(tree, src, t, p.next(i))
	}
}

func (p *pragmas) next(i int) uint32 {
	for _, t := range p.tokens[i+1:] {
		if t.Kind != token.Comment && t.Kind != token.DocComment {
			return t.Start
		}
	}
	return 0
}

func (p *pragmas) comment(tree *ast.File, src string, c lexer.Token, next uint32) {
	text := c.Text(src)
	for at := strings.Index(text, pragmaMark); at >= 0; {
		rest := text[at:]
		end := strings.IndexAny(rest, pragmaEnd)
		if end < 0 {
			end = len(rest)
		}
		line := strings.TrimRight(strings.TrimSuffix(rest[:end], token.TextBlockCommentEnd), pragmaSpace)
		for _, d := range directives {
			if p.tools&d.tool == 0 {
				continue
			}
			list, ok := strings.CutPrefix(line, d.text)
			if !ok || list != token.TextNone && !separator(rune(list[0])) {
				continue
			}
			start := c.Start + uint32(at)
			span := ast.Span{Start: start, End: start + uint32(len(line))}
			from, to := p.reach(tree, src, d.reach, c, span, next)
			p.list = append(p.list, pragma{from: from, to: to, codes: d.codes(list), span: span})
			break
		}
		more := strings.Index(rest[1:], pragmaMark)
		if more < 0 {
			break
		}
		at += more + 1
	}
}

func (p *pragmas) reach(tree *ast.File, src string, r reach, c lexer.Token, directive ast.Span, next uint32) (uint32, uint32) {
	trailing := strings.TrimSpace(src[lineStart(src, c.Start):c.Start]) != token.TextNone
	switch {
	case r == reachLine, r != reachNextLine && trailing:
		return lineStart(src, directive.Start), lineEnd(src, directive.Start)
	case r == reachStatement && next > 0:
		if end, ok := statementAt(tree, next); ok {
			return next, end
		}
	}
	after := lineEnd(src, c.End)
	return after, lineEnd(src, after)
}

func lineStart(src string, at uint32) uint32 {
	return uint32(strings.LastIndexByte(src[:at], token.CharNewline) + 1)
}

func lineEnd(src string, at uint32) uint32 {
	if at >= uint32(len(src)) {
		return uint32(len(src))
	}
	i := strings.IndexByte(src[at:], token.CharNewline)
	if i < 0 {
		return uint32(len(src))
	}
	return at + uint32(i) + 1
}

func statementAt(tree *ast.File, at uint32) (uint32, bool) {
	root := tree.Program()
	var end uint32
	ast.Walk(root, func(n ast.Node) bool {
		span := n.Span()
		if span.Start > at || span.End <= at {
			return false
		}
		if span.Start == at && n.ID() != root.ID() {
			end = max(end, span.End)
		}
		return true
	})
	return end, end > 0
}

func (a *Analyzer) suppressed(i Issue) bool {
	var found faults
	for k := range a.pragmas.list {
		p := &a.pragmas.list[k]
		if i.Span.Start < p.from || p.to <= i.Span.Start {
			continue
		}
		if found == 0 {
			found = a.faultsOf(i)
		}
		if p.codes.cover(i.Code, found) {
			p.used = true
			return true
		}
	}
	return false
}

func (p *pragmas) unused() []pragma {
	var out []pragma
	for _, q := range p.list {
		if !q.used && !q.codes.empty() {
			out = append(out, q)
		}
	}
	return out
}
