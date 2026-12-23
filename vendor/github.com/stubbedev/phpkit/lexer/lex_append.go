package lexer

import (
	"slices"

	"github.com/stubbedev/phpkit/token"
)

// AppendLex is Lex, appending the tokens to dst: a caller that lexes many
// sources and keeps few of their tokens reuses one buffer, as
// AppendLex(buf[:0], src, version).
func AppendLex(dst []Token, src string, version token.Version) []Token {
	return appendingLexer(dst, src, version).run()
}

// AppendLexCode is LexCode, appending the tokens to dst.
func AppendLexCode(dst []Token, src string, version token.Version) []Token {
	l := appendingLexer(dst, src, version)
	l.scripting(false)
	return l.run()
}

// AppendLexSource is LexSource, appending the tokens to dst.
func AppendLexSource(dst []Token, src string, version token.Version) []Token {
	tokens := AppendLex(dst, src, version)
	if len(tokens) == len(dst)+1 && tokens[len(dst)].Kind == token.InlineHTML {
		return AppendLexCode(tokens[:len(dst)], src, version)
	}
	return tokens
}

// AppendSyntax is AppendLex without the whitespace tokens: what a parser
// reads, comments included.
func AppendSyntax(dst []Token, src string, version token.Version) []Token {
	l := appendingLexer(dst, src, version)
	l.dropWhitespace = true
	return l.run()
}

// AppendSyntaxCode is AppendLexCode without the whitespace tokens.
func AppendSyntaxCode(dst []Token, src string, version token.Version) []Token {
	l := appendingLexer(dst, src, version)
	l.dropWhitespace = true
	l.scripting(false)
	return l.run()
}

func appendingLexer(dst []Token, src string, version token.Version) *lexer {
	tokens := slices.Grow(dst, expectedTokens(src))
	return &lexer{version: version, src: src, tokens: tokens, grownLen: len(dst), fastUntil: cap(tokens)}
}
