package composer

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/token"
)

const (
	uriHierarchical = `^([a-zA-Z][a-zA-Z0-9+\-.]*)://(?:([^:@/?#]+)(?::([^@/?#]*))?@)?([a-zA-Z0-9._~-]+|\[[a-fA-F0-9:.]+\])(?::([0-9]{1,5}))?(/[a-zA-Z0-9._~!$&'()*+,;=:@/%-]*)*(\?([^#]*))?(#(.*))?` + goSubjectEnd
	uriOpaque       = `^([a-zA-Z]+):(.+)` + goSubjectEnd
	uriMailto       = `^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}` + goSubjectEnd
	uriNewsGroup    = `^[a-zA-Z0-9]+(\.[a-zA-Z0-9]+)*` + goSubjectEnd
	uriTel          = `^\+?[0-9.\-() ]+` + goSubjectEnd

	uriGroupHost = 4
	uriGroupPort = 5
	uriPortMin   = 1
	uriPortMax   = 65535

	schemeMailto = "mailto"
	schemeData   = "data"
	schemeURN    = "urn"
	schemeNews   = "news"
	schemeTel    = "tel"
	schemeFile   = "file"

	phpFalsyString = "0"
	hostDotDot     = ".."
)

var (
	uriHierarchicalRe = lazyRegexp(uriHierarchical)
	uriOpaqueRe       = lazyRegexp(uriOpaque)
	uriMailtoRe       = lazyRegexp(uriMailto)
	uriNewsGroupRe    = lazyRegexp(uriNewsGroup)
	uriTelRe          = lazyRegexp(uriTel)
)

func validURI(s string) bool {
	if m := uriHierarchicalRe().FindStringSubmatch(s); m != nil {
		if host := m[uriGroupHost]; host != phpFalsyString && strings.Contains(host, hostDotDot) {
			return false
		}
		port := m[uriGroupPort]
		if port == token.TextNone || port == phpFalsyString {
			return true
		}
		n, err := strconv.Atoi(port)
		return err == nil && n >= uriPortMin && n <= uriPortMax
	}
	m := uriOpaqueRe().FindStringSubmatch(s)
	if m == nil {
		return false
	}
	switch strings.ToLower(m[1]) {
	case schemeMailto:
		return uriMailtoRe().MatchString(m[2])
	case schemeNews:
		return uriNewsGroupRe().MatchString(m[2])
	case schemeTel:
		return uriTelRe().MatchString(m[2])
	case schemeData, schemeURN, schemeFile:
		return true
	}
	return false
}

const (
	emailMaxBytes     = 320
	emailMaxUnits     = 255
	emailMaxLocal     = 65
	emailMaxLabel     = 64
	emailIPv6Prefix   = len("[IPv6:")
	emailCompPairs    = 7
	emailV4CompPairs  = 5
	emailUnitASCIIMax = 0x7E
	longS             = 0x17F
	kelvinSign        = 0x212A

	emailHex   = `[a-f0-9]`
	emailH16   = emailHex + `{1,4}`
	emailIPv4  = `(?:(?:25[0-5])|(?:2[0-4][0-9])|(?:1[0-9]{2})|(?:[1-9]?[0-9]))(?:\.(?:(?:25[0-5])|(?:2[0-4][0-9])|(?:1[0-9]{2})|(?:[1-9]?[0-9]))){3}`
	emailLocal = `(?i)^(?:(?:[\x21\x23-\x27\x2A\x2B\x2D\x2F-\x39\x3D\x3F\x5E-\x7E\pL\pN]+)|(?:\x22(?:[\x01-\x08\x0B\x0C\x0E-\x1F\x21\x23-\x5B\x5D-\x7F\pL\pN]|(?:\x5C[\x00-\x7F]))*\x22))(?:\.(?:(?:[\x21\x23-\x27\x2A\x2B\x2D\x2F-\x39\x3D\x3F\x5E-\x7E\pL\pN]+)|(?:\x22(?:[\x01-\x08\x0B\x0C\x0E-\x1F\x21\x23-\x5B\x5D-\x7F\pL\pN]|(?:\x5C[\x00-\x7F]))*\x22)))*@`
	emailHost  = `(?i)^(?:(?:(?:xn--)?[a-z0-9]+(?:-+[a-z0-9]+)*\.){1,126}){1,}(?:(?:[a-z][a-z0-9]*)|(?:(?:xn--)[a-z0-9]+))(?:-+[a-z0-9]+)*\z`
	emailV6    = `(?i)^\[IPv6:` + emailH16 + `(?::` + emailH16 + `){7}\]\z`
	emailV6C   = `(?i)^\[IPv6:(?:` + emailH16 + `(?::` + emailH16 + `){0,5})?::(?:` + emailH16 + `(?::` + emailH16 + `){0,5})?\]\z`
	emailV4    = `(?i)^\[` + emailIPv4 + `\]\z`
	emailV6V4  = `(?i)^\[IPv6:` + emailH16 + `(?::` + emailH16 + `){5}:` + emailIPv4 + `\]\z`
	emailV6V4C = `(?i)^\[IPv6:(?:` + emailH16 + `(?::` + emailH16 + `){0,3})?::(?:` + emailH16 + `(?::` + emailH16 + `){0,3}:)?` + emailIPv4 + `\]\z`
)

var (
	emailLocalRe = lazyRegexp(emailLocal)
	emailHostRe  = lazyRegexp(emailHost)
	emailV6Re    = lazyRegexp(emailV6)
	emailV6CRe   = lazyRegexp(emailV6C)
	emailV4Re    = lazyRegexp(emailV4)
	emailV6V4Re  = lazyRegexp(emailV6V4)
	emailV6V4CRe = lazyRegexp(emailV6V4C)
)

func validEmail(s string) bool {
	if len(s) > emailMaxBytes || !utf8.ValidString(s) {
		return false
	}
	local := emailLocalRe().FindStringIndex(s)
	if local == nil || !emailUnitsAllowed([]rune(s)) {
		return false
	}
	return validEmailDomain(s[local[1]:])
}

func validEmailDomain(domain string) bool {
	switch {
	case emailHostRe().MatchString(domain):
		return longestLabel(domain) < emailMaxLabel
	case emailV6Re().MatchString(domain), emailV4Re().MatchString(domain), emailV6V4Re().MatchString(domain):
		return true
	case emailV6CRe().MatchString(domain):
		return hexBefore(domain[emailIPv6Prefix:], token.CharColon, token.CharRightBracket) < emailCompPairs
	case emailV6V4CRe().MatchString(domain):
		return hexBefore(domain[emailIPv6Prefix:], token.CharColon, token.CharColon) < emailV4CompPairs
	}
	return false
}

func longestLabel(domain string) int {
	longest, run := 0, 0
	for _, r := range domain {
		if r == token.CharDot {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}

func hexBefore(s string, a, b byte) int {
	n := 0
	for i := 0; i+1 < len(s); i++ {
		if _, ok := hexValue(s[i]); ok && (s[i+1] == a || s[i+1] == b) {
			n++
		}
	}
	return n
}

func emailUnitsAllowed(r []rune) bool {
	n := len(r)
	reach := make([]int, n+1)
	for i := range reach {
		reach[i] = -1
	}
	reach[0] = 0
	for i := range n {
		if reach[i] < 0 {
			continue
		}
		for start := i; start <= i+quoteAt(r, i); start++ {
			core := emailUnitCore(r, start)
			if core < 0 {
				continue
			}
			for end := core; end <= core+quoteAt(r, core); end++ {
				reach[end] = max(reach[end], reach[i]+1)
			}
		}
	}
	for i, units := range reach {
		if units >= emailMaxUnits || (units >= emailMaxLocal && i < n && r[i] == token.CharAt) {
			return false
		}
	}
	return true
}

func quoteAt(r []rune, i int) int {
	if i < len(r) && r[i] == token.CharDoubleQuote {
		return 1
	}
	return 0
}

func emailUnitCore(r []rune, i int) int {
	if i >= len(r) {
		return -1
	}
	switch r[i] {
	case token.CharBackslash:
		if i+1 < len(r) && (r[i+1] <= emailUnitASCIIMax || r[i+1] == longS || r[i+1] == kelvinSign) {
			return i + 2
		}
		return -1
	case token.CharDoubleQuote:
		return -1
	}
	return i + 1
}
