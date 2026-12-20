package syntax

import (
	"strings"

	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/cfg"
)

type placeholder interface {
	placeholder()
}

type namedPlaceholder struct {
	key cfg.FunctionKey
}

type closurePlaceholder struct{}

type anonymousMethodPlaceholder struct {
	method cfg.Identifier
}

type anonymousHookPlaceholder struct {
	property cfg.Identifier
	hook     cfg.HookKind
}

func (namedPlaceholder) placeholder()           {}
func (closurePlaceholder) placeholder()         {}
func (anonymousMethodPlaceholder) placeholder() {}
func (anonymousHookPlaceholder) placeholder()   {}

func placeholderOf(key cfg.FunctionKey) placeholder {
	switch key := key.(type) {
	case cfg.ClosureKey:
		return closurePlaceholder{}
	case cfg.MethodKey:
		if _, anonymous := key.Class.(cfg.AnonymousClass); anonymous {
			return anonymousMethodPlaceholder{method: key.Method}
		}
	case cfg.PropertyHookKey:
		if _, anonymous := key.Class.(cfg.AnonymousClass); anonymous {
			return anonymousHookPlaceholder{property: key.Property, hook: key.Hook}
		}
	}
	return namedPlaceholder{key: key}
}

type piece struct {
	kind     token.Kind
	text     string
	function placeholder
}

type placedPiece struct {
	piece piece
	line  cfg.Line
}

type Divergence struct {
	here     cfg.Line
	there    cfg.Line
	hasHere  bool
	hasThere bool
}

func (d Divergence) Here() (cfg.Line, bool) {
	return d.here, d.hasHere
}

func (d Divergence) There() (cfg.Line, bool) {
	return d.there, d.hasThere
}

type Outline struct {
	pieces []placedPiece
}

func (o Outline) DivergesFrom(other Outline) (Divergence, bool) {
	for index := 0; ; index++ {
		mine, haveMine := pieceAt(o.pieces, index)
		theirs, haveTheirs := pieceAt(other.pieces, index)
		if !haveMine && !haveTheirs {
			return Divergence{}, false
		}
		if haveMine && haveTheirs && mine.piece == theirs.piece {
			continue
		}
		return Divergence{here: mine.line, there: theirs.line, hasHere: haveMine, hasThere: haveTheirs}, true
	}
}

func (o Outline) Equal(other Outline) bool {
	_, diverges := o.DivergesFrom(other)
	return !diverges
}

func pieceAt(pieces []placedPiece, index int) (placedPiece, bool) {
	if index >= len(pieces) {
		return placedPiece{}, false
	}
	return pieces[index], true
}

func outermost(functions []FunctionSource) []*FunctionSource {
	var bodies []*FunctionSource
	for index := range functions {
		function := &functions[index]
		if _, main := function.key.(cfg.MainKey); main {
			continue
		}
		if len(bodies) > 0 && function.bytes.Start < bodies[len(bodies)-1].bytes.End {
			continue
		}
		bodies = append(bodies, function)
	}
	return bodies
}

func outline(src string, version token.Version, functions []FunctionSource, index lineIndex) Outline {
	bodies := outermost(functions)
	var pieces []placedPiece
	place := func(body *FunctionSource) {
		pieces = append(pieces, placedPiece{piece: piece{function: placeholderOf(body.key)}, line: index.line(body.bytes.Start)})
	}
	next := 0
	for _, tok := range lexer.Lex(src, version) {
		for next < len(bodies) && bodies[next].bytes.End <= tok.Start {
			place(bodies[next])
			next++
		}
		if next < len(bodies) && bodies[next].bytes.Start <= tok.Start {
			continue
		}
		if tok.Kind == token.Whitespace || tok.Kind == token.Comment {
			continue
		}
		text := strings.Clone(tok.Text(src))
		pieces = append(pieces, placedPiece{piece: piece{kind: tok.Kind, text: text}, line: index.line(tok.Start)})
	}
	for ; next < len(bodies); next++ {
		place(bodies[next])
	}
	return Outline{pieces: pieces}
}
