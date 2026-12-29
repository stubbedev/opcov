package analyzer

import (
	"regexp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionMD5            = "md5"
	fileFunctionSuffix     = "_file"
	functionMD5File        = functionMD5 + fileFunctionSuffix
	functionSHA1           = "sha1"
	functionSHA1File       = functionSHA1 + fileFunctionSuffix
	functionHash           = "hash"
	functionHashFile       = "hash_file"
	functionHashInit       = "hash_init"
	functionOpenSSLDigest  = "openssl_digest"
	functionOpenSSLDecrypt = "openssl_decrypt"
	functionMTSeed         = "mt_srand"
	functionSeed           = "srand"
	functionSetCookie      = "setcookie"
	functionSetRawCookie   = "setrawcookie"
	functionLoadXMLString  = "simplexml_load_string"
	functionLoadXMLFile    = "simplexml_load_file"
	methodTwister          = `Random\Engine\Mt19937` + token.TextDoubleColon + token.TextConstructor
	methodSimpleXML        = token.TextSimpleXMLElement + token.TextDoubleColon + token.TextConstructor
	methodDOMLoad          = token.TextDOMDocument + token.TextDoubleColon + "load"
	methodDOMLoadXML       = token.TextDOMDocument + token.TextDoubleColon + "loadXML"
	methodXMLFromFile      = `Dom\XMLDocument::createFromFile`
	methodXMLFromString    = `Dom\XMLDocument::createFromString`

	paramAlgorithm       = "algo"
	paramDigestAlgorithm = "digest_algo"
	paramCipherAlgorithm = "cipher_algo"
	paramSeed            = "seed"
	paramSecure          = "secure"
	paramCookieOptions   = "expires_or_options"

	algorithmMD2 = "md2"
	algorithmMD4 = "md4"

	xmlSubstituteEntities = "LIBXML_NOENT"
	xmlLoadDTD            = "LIBXML_DTDLOAD"
	weakCipherPattern     = `(?i)^(?:des|rc2|rc4|bf|blowfish|cast5|idea)\b|-ecb$`

	msgWeakHash         = "%s hashes with %s, which collisions break"
	msgWeakCipher       = "%s uses the cipher %s, which is weak"
	msgWeakRandom       = "%s seeds a generator whose values anyone who knows the seed can predict"
	msgInsecureCookie   = "%s sets the cookie without the secure flag, so it is also sent over plain HTTP"
	msgExternalEntities = "%s is given %s, so the parser loads the external entities of the document"
)

var (
	insecureCodes  = codes(WeakHash, WeakCipher, WeakRandom, InsecureCookie, ExternalEntities)
	weakAlgorithms = []string{algorithmMD2, algorithmMD4, functionMD5, functionSHA1}
	weakCipher     = regexp.MustCompile(weakCipherPattern)
	entityOptions  = []string{xmlSubstituteEntities, xmlLoadDTD}
)

type securityCheck func(a *Analyzer, c callee, matched []pairing, at ast.Span)

var securityChecks = map[string]securityCheck{
	functionMD5: hashesWeakly, functionMD5File: hashesWeakly, functionSHA1: hashesWeakly, functionSHA1File: hashesWeakly,
	functionHash: weakAlgorithm(paramAlgorithm), functionHashFile: weakAlgorithm(paramAlgorithm), functionHashInit: weakAlgorithm(paramAlgorithm),
	functionOpenSSLDigest: weakAlgorithm(paramDigestAlgorithm), functionOpensslEncrypt: encryptsWeakly, functionOpenSSLDecrypt: encryptsWeakly,
	functionMTSeed: seedsRandom, functionSeed: seedsRandom, methodTwister: seedsRandom,
	functionSetCookie: setsPlainCookie, functionSetRawCookie: setsPlainCookie,
	functionLoadXMLString: loadsEntities, functionLoadXMLFile: loadsEntities, methodSimpleXML: loadsEntities, methodDOMLoad: loadsEntities,
	methodDOMLoadXML: loadsEntities, methodXMLFromFile: loadsEntities, methodXMLFromString: loadsEntities,
}

func (a *Analyzer) insecureCall(c callee, matched []pairing, at ast.Span) {
	if !a.reports(insecureCodes) || !a.builtin(c) {
		return
	}
	var buf [foldBuffer]byte
	if check, ok := securityChecks[string(c.subject.appendName(buf[:0]))]; ok {
		check(a, c, matched, at)
	}
}

func argumentFor(matched []pairing, param string) types.Type {
	i := slices.IndexFunc(matched, func(m pairing) bool { return m.param.name == param })
	if i < 0 {
		return types.Type{}
	}
	return matched[i].arg.typ
}

func literalMatching(t types.Type, matches func(string) bool) (string, bool) {
	for atom := range t.Atoms() {
		if atom.Kind() == types.KindStringLit && matches(atom.Literal()) {
			return atom.Literal(), true
		}
	}
	return token.TextNone, false
}

func hashesWeakly(a *Analyzer, c callee, _ []pairing, at ast.Span) {
	a.breach(WeakHash, at, msgWeakHash, c.subject, strings.TrimSuffix(c.subject.name, fileFunctionSuffix))
}

func weakAlgorithm(param string) securityCheck {
	return func(a *Analyzer, c callee, matched []pairing, at ast.Span) {
		if name, ok := literalMatching(argumentFor(matched, param), func(name string) bool { return slices.Contains(weakAlgorithms, strings.ToLower(name)) }); ok {
			a.breach(WeakHash, at, msgWeakHash, c.subject, name)
		}
	}
}

func encryptsWeakly(a *Analyzer, c callee, matched []pairing, at ast.Span) {
	if name, ok := literalMatching(argumentFor(matched, paramCipherAlgorithm), weakCipher.MatchString); ok {
		a.breach(WeakCipher, at, msgWeakCipher, c.subject, name)
	}
}

func seedsRandom(a *Analyzer, c callee, matched []pairing, at ast.Span) {
	seed := argumentFor(matched, paramSeed)
	if seed.IsNil() || isNull(seed) && (c.subject.class != token.TextNone || a.cb.Version() >= token.PHP83) {
		return
	}
	a.breach(WeakRandom, at, msgWeakRandom, c.subject)
}

func setsPlainCookie(a *Analyzer, c callee, matched []pairing, at ast.Span) {
	secure := argumentFor(matched, paramSecure)
	if options := argumentFor(matched, paramCookieOptions); !options.IsNil() && a.anyOf(options, isArray) {
		if options.Kind() != types.KindShape || options.Unsealed() {
			return
		}
		secure, _ = a.shapeItem(options, a.arena.StringLit(paramSecure))
	}
	if secure.IsNil() || secure.Kind() == types.KindFalse {
		a.breach(InsecureCookie, at, msgInsecureCookie, c.subject)
	}
}

func loadsEntities(a *Analyzer, c callee, matched []pairing, at ast.Span) {
	given := int64(0)
	for atom := range argumentFor(matched, paramOptions).Atoms() {
		if atom.Kind() == types.KindIntLit {
			given |= atom.IntValue()
		}
	}
	for _, name := range entityOptions {
		if option, ok := a.intConstant(name); ok && given&option != 0 {
			a.breach(ExternalEntities, at, msgExternalEntities, c.subject, name)
			return
		}
	}
}
