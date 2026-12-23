package consteval

import (
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	urlFileScheme      = "file"
	urlHostEnd         = "/?#"
	urlPathEnd         = "?#"
	urlRelativePrefix  = "//"
	urlSchemePortLimit = 7
	urlPortDigits      = 5
	urlPortMax         = 1<<urlPortBits - 1
	urlControlMax      = 0x1f
	urlControlDelete   = 0x7f
)

type urlPart uint8

const (
	urlPartScheme urlPart = iota
	urlPartHost
	urlPartPort
	urlPartUser
	urlPartPass
	urlPartPath
	urlPartQuery
	urlPartFragment
	urlParts
)

var urlPartNames = [urlParts]string{urlScheme, urlHost, urlPort, urlUser, urlPass, urlPath, urlQuery, urlFragment}

type urlComponents [urlParts]Value

type urlParser struct {
	src        string
	keepsEmpty bool
	parts      urlComponents
	set        [urlParts]bool
	port       int64
}

func parsePHPURL(src string, v token.Version) (urlComponents, [urlParts]bool, bool) {
	p := urlParser{src: src, keepsEmpty: v >= token.PHP80}
	ok := p.parse()
	return p.parts, p.set, ok
}

func (p *urlParser) parse() bool {
	s := p.src
	e := strings.IndexByte(s, token.CharColon)
	switch {
	case e > 0 && !urlValidScheme(s[:e]):
		if e+1 < len(s) && e < urlSpanEnd(s, 0, urlPathEnd) {
			return p.parsePort(e)
		}
		if strings.HasPrefix(s, urlRelativePrefix) {
			return p.parseHost(len(urlRelativePrefix))
		}
		p.parsePath(0)
		return true
	case e > 0:
		return p.parseAfterScheme(e)
	case e == 0:
		return p.parsePort(e)
	case strings.HasPrefix(s, urlRelativePrefix):
		return p.parseHost(len(urlRelativePrefix))
	}
	p.parsePath(0)
	return true
}

func (p *urlParser) parseAfterScheme(e int) bool {
	s := p.src
	if e+1 == len(s) {
		p.text(urlPartScheme, s[:e])
		return true
	}
	if s[e+1] != token.CharSlash {
		end := e + 1
		for end < len(s) && token.IsDigit(s[end]) {
			end++
		}
		if (end == len(s) || s[end] == token.CharSlash) && end-e < urlSchemePortLimit {
			return p.parsePort(e)
		}
		p.text(urlPartScheme, s[:e])
		p.parsePath(e + 1)
		return true
	}
	p.text(urlPartScheme, s[:e])
	if e+2 >= len(s) || s[e+2] != token.CharSlash {
		p.parsePath(e + 1)
		return true
	}
	start := e + 3
	if token.EqualFoldASCII(s[:e], urlFileScheme) && start < len(s) && s[start] == token.CharSlash {
		if e+5 < len(s) && s[e+5] == token.CharColon {
			start = e + 4
		}
		p.parsePath(start)
		return true
	}
	return p.parseHost(start)
}

func (p *urlParser) parsePort(e int) bool {
	s := p.src
	relative := strings.HasPrefix(s, urlRelativePrefix)
	digits := e + 1
	end := digits
	for end < len(s) && end-digits <= urlPortDigits && token.IsDigit(s[end]) {
		end++
	}
	n := end - digits
	switch {
	case n > 0 && n <= urlPortDigits && (end == len(s) || s[end] == token.CharSlash):
		if !p.setPort(s[digits:end]) {
			return false
		}
	case n == 0 && end == len(s):
		return false
	case !relative:
		p.parsePath(0)
		return true
	}
	if relative {
		return p.parseHost(len(urlRelativePrefix))
	}
	return p.parseHost(0)
}

func (p *urlParser) parseHost(start int) bool {
	s := p.src
	e := urlSpanEnd(s, start, urlHostEnd)
	if at := strings.LastIndexByte(s[start:e], token.CharAt); at >= 0 {
		at += start
		if colon := strings.IndexByte(s[start:at], token.CharColon); colon >= 0 {
			p.text(urlPartUser, s[start:start+colon])
			p.text(urlPartPass, s[start+colon+1:at])
		} else {
			p.text(urlPartUser, s[start:at])
		}
		start = at + 1
	}
	hostEnd := e
	if start >= len(s) || s[start] != token.CharLeftBracket || s[e-1] != token.CharRightBracket {
		if colon := strings.LastIndexByte(s[start:e], token.CharColon); colon >= 0 {
			hostEnd = start + colon
			if p.port == 0 {
				digits := s[hostEnd+1 : e]
				if len(digits) > urlPortDigits {
					return false
				}
				if len(digits) > 0 && !p.setPort(digits) {
					return false
				}
			}
		}
	}
	if hostEnd <= start {
		return false
	}
	p.text(urlPartHost, s[start:hostEnd])
	if e < len(s) {
		p.parsePath(e)
	}
	return true
}

func (p *urlParser) parsePath(start int) {
	s := p.src
	e := len(s)
	if hash := strings.IndexByte(s[start:e], token.CharHash); hash >= 0 {
		hash += start
		p.optionalText(urlPartFragment, s[hash+1:e])
		e = hash
	}
	if question := strings.IndexByte(s[start:e], token.CharQuestion); question >= 0 {
		question += start
		p.optionalText(urlPartQuery, s[question+1:e])
		e = question
	}
	if start < e || start == len(s) {
		p.text(urlPartPath, s[start:e])
	}
}

func (p *urlParser) setPort(text string) bool {
	port, ok := urlStrtol(text)
	if !ok || port < 0 || port > urlPortMax {
		return false
	}
	p.port = port
	p.parts[urlPartPort], p.set[urlPartPort] = IntValue(port), true
	return true
}

func (p *urlParser) optionalText(part urlPart, s string) {
	if s == token.TextNone && !p.keepsEmpty {
		return
	}
	p.text(part, s)
}

func (p *urlParser) text(part urlPart, s string) {
	p.parts[part], p.set[part] = StringValue(urlReplaceControl(s)), true
}

func urlValidScheme(s string) bool {
	for i := range len(s) {
		c := s[i]
		if !token.IsLetterASCII(c) && !token.IsDigit(c) && c != token.CharPlus && c != token.CharDot && c != token.CharMinus {
			return false
		}
	}
	return true
}

func urlSpanEnd(s string, start int, stops string) int {
	if i := strings.IndexAny(s[start:], stops); i >= 0 {
		return start + i
	}
	return len(s)
}

func urlStrtol(s string) (int64, bool) {
	i := 0
	for i < len(s) && lexer.IsNumericSpace(s[i]) {
		i++
	}
	negative := false
	if i < len(s) && (s[i] == token.CharPlus || s[i] == token.CharMinus) {
		negative = s[i] == token.CharMinus
		i++
	}
	var n int64
	digits := i
	for i < len(s) && token.IsDigit(s[i]) {
		n = n*decimal + int64(s[i]-token.CharDigitZero)
		i++
	}
	if i == digits {
		return 0, false
	}
	if negative {
		n = -n
	}
	return n, true
}

func urlIsControl(c byte) bool { return c <= urlControlMax || c == urlControlDelete }

func urlReplaceControl(s string) string {
	first := 0
	for first < len(s) && !urlIsControl(s[first]) {
		first++
	}
	if first == len(s) {
		return s
	}
	b := []byte(s)
	for i := first; i < len(b); i++ {
		if urlIsControl(b[i]) {
			b[i] = token.CharUnderscore
		}
	}
	return string(b)
}
