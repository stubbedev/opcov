package composer

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

type pcrePattern struct {
	match   *regexp.Regexp
	exclude *regexp.Regexp
	repeats []pcreRepeat
	budget  int
}

type pcreRepeat struct {
	group int
	body  *regexp.Regexp
	words int
}

type jitFrame struct {
	words    int
	overhead int
}

func (p pcrePattern) matches(s string) bool {
	loc := p.match.FindStringSubmatchIndex(s)
	if loc == nil || p.exclude != nil && p.exclude.MatchString(s[loc[1]:]) {
		return false
	}
	return p.fitsJITStack(s, loc)
}

func (p pcrePattern) fitsJITStack(s string, loc []int) bool {
	words := 0
	for _, r := range p.repeats {
		if start, end := loc[2*r.group], loc[2*r.group+1]; start >= 0 {
			words += r.words * len(r.body.FindAllStringIndex(s[start:end], -1))
		}
	}
	return words <= p.budget
}

const (
	pcreJITStackBytes = 192 * 1024
	pcreJITWordBytes  = 8
	pcreJITStackWords = pcreJITStackBytes / pcreJITWordBytes
	pcreVendorRepeat  = `([_.-]?[a-z0-9]+)*`
	pcrePackageRepeat = `(([_.]|-{1,2})?[a-z0-9]+)*`
	pcreVersionRepeat = `(?:[.-]?\d+)*`
)

var jitFrames = map[string]jitFrame{
	pcreVendorRepeat:  {words: 5, overhead: 11},
	pcrePackageRepeat: {words: 10, overhead: 11},
	pcreVersionRepeat: {words: 4, overhead: 16},
}

const (
	pcreNegativeLookahead = "(?!"
	pcreNonCapturing      = "(?:"
	pcreQuantifierNoMin   = "{,"
	pcrePosixClass        = "[:"
	pcreLeadingBracket    = "[]"
	pcreNegatedBracket    = "[^]"
	pcreMetaCharacters    = `\.^$|?*+()[]{}`
	pcreDigit             = 'd'
	pcreSpace             = 's'
	goUnicodeDigit        = `\p{Nd}`
	goSubjectEnd          = `(?:\n?\z)`
	goAnchoredGroup       = `^(?:%s)`
	goNamedGroup          = `(?P<%s>`
	goRepeatName          = "repeat%d"
	pcreQuantifierNoMax   = ",}"
	pcreUCPSpaceSet       = `\t\n\v\f\r \x{85}\x{A0}\x{1680}\x{180E}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}`

	errPatternEscape     = "pattern %q: escape \\%c at offset %d has no RE2 equivalent under PHP's /u modifier"
	errPatternConstruct  = "pattern %q: construct at offset %d has no RE2 equivalent"
	errPatternDollar     = "pattern %q: $ at offset %d does not end a top-level alternative"
	errPatternLookahead  = "pattern %q: a negative lookahead is supported only as the last group after an anchored literal"
	errPatternUnbalanced = "pattern %q: unbalanced parentheses"
	errPatternCompile    = "pattern %q: %w"
	errPatternRepeat     = "pattern %q: repeated group %s has no measured PCRE JIT frame size"
)

func compilePCRE(pattern string) (pcrePattern, error) {
	at := strings.Index(pattern, pcreNegativeLookahead)
	if at < 0 {
		return compileMatch(pattern, pattern)
	}
	end, err := groupEnd(pattern, at)
	if err != nil {
		return pcrePattern{}, err
	}
	prefix := pattern[:at]
	if end != len(pattern)-1 || prefix == token.TextNone || prefix[0] != token.CharCaret || strings.ContainsAny(prefix[1:], pcreMetaCharacters) {
		return pcrePattern{}, fmt.Errorf(errPatternLookahead, pattern)
	}
	p, err := compileMatch(pattern, prefix)
	if err != nil {
		return pcrePattern{}, err
	}
	lookahead, err := translatePCRE(pattern[at+len(pcreNegativeLookahead) : end])
	if err != nil {
		return pcrePattern{}, err
	}
	if len(lookahead.repeats) > 0 {
		return pcrePattern{}, fmt.Errorf(errPatternLookahead, pattern)
	}
	if p.exclude, err = compileRE2(pattern, fmt.Sprintf(goAnchoredGroup, lookahead.text)); err != nil {
		return pcrePattern{}, err
	}
	return p, nil
}

func compileMatch(pattern, part string) (pcrePattern, error) {
	t, err := translatePCRE(part)
	if err != nil {
		return pcrePattern{}, err
	}
	match, err := compileRE2(pattern, t.text)
	if err != nil {
		return pcrePattern{}, err
	}
	p := pcrePattern{match: match, repeats: make([]pcreRepeat, len(t.repeats)), budget: pcreJITStackWords}
	for i, r := range t.repeats {
		frame, ok := jitFrames[r.source]
		if !ok {
			return pcrePattern{}, fmt.Errorf(errPatternRepeat, pattern, r.source)
		}
		body, err := compileRE2(pattern, r.body)
		if err != nil {
			return pcrePattern{}, err
		}
		p.repeats[i] = pcreRepeat{group: match.SubexpIndex(repeatName(i)), body: body, words: frame.words}
		p.budget = min(p.budget, pcreJITStackWords-frame.overhead)
	}
	return p, nil
}

func compileRE2(pattern, translated string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(translated)
	if err != nil {
		return nil, fmt.Errorf(errPatternCompile, pattern, err)
	}
	return re, nil
}

func repeatName(i int) string { return fmt.Sprintf(goRepeatName, i) }

func groupEnd(pattern string, open int) (int, error) {
	depth := 0
	inClass := false
	for i := open; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == token.CharBackslash:
			i++
		case inClass:
			inClass = c != token.CharRightBracket
		case c == token.CharLeftBracket:
			inClass = true
		case c == token.CharLeftParen:
			depth++
		case c == token.CharRightParen:
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return 0, fmt.Errorf(errPatternUnbalanced, pattern)
}

type pcreTranslation struct {
	text    string
	repeats []pcreRepeatSource
}

type pcreRepeatSource struct {
	source string
	body   string
}

type pcreOpenGroup struct {
	source int
	out    int
}

func translatePCRE(pattern string) (pcreTranslation, error) {
	var t pcreTranslation
	var out []byte
	var open []pcreOpenGroup
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == token.CharBackslash:
			if i+1 == len(pattern) {
				return pcreTranslation{}, fmt.Errorf(errPatternConstruct, pattern, i)
			}
			i++
			var err error
			if out, err = translateEscape(out, pattern, i, inClass); err != nil {
				return pcreTranslation{}, err
			}
		case inClass:
			if strings.HasPrefix(pattern[i:], pcrePosixClass) {
				return pcreTranslation{}, fmt.Errorf(errPatternConstruct, pattern, i)
			}
			inClass = c != token.CharRightBracket
			out = append(out, c)
		case c == token.CharLeftBracket:
			if strings.HasPrefix(pattern[i:], pcreLeadingBracket) || strings.HasPrefix(pattern[i:], pcreNegatedBracket) {
				return pcreTranslation{}, fmt.Errorf(errPatternConstruct, pattern, i)
			}
			inClass = true
			out = append(out, c)
		case c == token.CharLeftParen:
			if pattern[i+1:] != token.TextNone && pattern[i+1] == token.CharQuestion && !strings.HasPrefix(pattern[i:], pcreNonCapturing) {
				return pcreTranslation{}, fmt.Errorf(errPatternConstruct, pattern, i)
			}
			open = append(open, pcreOpenGroup{source: i, out: len(out)})
			out = append(out, c)
		case c == token.CharRightParen:
			if len(open) == 0 {
				return pcreTranslation{}, fmt.Errorf(errPatternUnbalanced, pattern)
			}
			group := open[len(open)-1]
			open = open[:len(open)-1]
			out = append(out, c)
			n := unboundedQuantifier(pattern[i+1:])
			if n == 0 {
				break
			}
			t.repeats = append(t.repeats, pcreRepeatSource{source: pattern[group.source : i+1+n], body: string(out[group.out:])})
			out = slices.Insert(out, group.out, []byte(fmt.Sprintf(goNamedGroup, repeatName(len(t.repeats)-1)))...)
			out = append(append(out, pattern[i+1:i+1+n]...), token.CharRightParen)
			i += n
		case c == token.CharDollar:
			if len(open) != 0 || (i+1 < len(pattern) && pattern[i+1] != token.CharVerticalBar) {
				return pcreTranslation{}, fmt.Errorf(errPatternDollar, pattern, i)
			}
			out = append(out, goSubjectEnd...)
		case strings.HasPrefix(pattern[i:], pcreQuantifierNoMin):
			return pcreTranslation{}, fmt.Errorf(errPatternConstruct, pattern, i)
		default:
			out = append(out, c)
		}
	}
	t.text = string(out)
	return t, nil
}

func unboundedQuantifier(rest string) int {
	n := 0
	switch {
	case rest == token.TextNone:
		return 0
	case rest[0] == token.CharAsterisk || rest[0] == token.CharPlus:
		n = 1
	case rest[0] == token.CharLeftBrace:
		end := 1
		for end < len(rest) && token.IsDigit(rest[end]) {
			end++
		}
		if end == 1 || !strings.HasPrefix(rest[end:], pcreQuantifierNoMax) {
			return 0
		}
		n = end + len(pcreQuantifierNoMax)
	default:
		return 0
	}
	if n < len(rest) && (rest[n] == token.CharQuestion || rest[n] == token.CharPlus) {
		n++
	}
	return n
}

func translateEscape(out []byte, pattern string, at int, inClass bool) ([]byte, error) {
	switch e := pattern[at]; {
	case e == pcreDigit:
		return append(out, goUnicodeDigit...), nil
	case e == pcreSpace && inClass:
		return append(out, pcreUCPSpaceSet...), nil
	case e == pcreSpace:
		out = append(out, token.CharLeftBracket)
		return append(append(out, pcreUCPSpaceSet...), token.CharRightBracket), nil
	case isASCIIPunctuation(e):
		return append(out, token.CharBackslash, e), nil
	}
	return nil, fmt.Errorf(errPatternEscape, pattern, pattern[at], at-1)
}

func isASCIIPunctuation(c byte) bool {
	return (c > token.CharSpace && c < token.CharDigitZero) ||
		(c > token.CharDigitNine && c < token.CharUpperA) ||
		(c > token.CharUpperZ && c < token.CharLowerA) ||
		(c > token.CharLowerZ && c < asciiDelete)
}

const asciiDelete = 0x7F
