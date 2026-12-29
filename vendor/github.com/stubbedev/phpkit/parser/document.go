package parser

import (
	"fmt"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// Document is a source that is edited: each parse takes over what the edit left as it was.
type Document struct {
	in                  input
	file                *ast.File
	syntax, spareSyntax lexer.Syntax
	trace, spare        trace
	reused              []ast.Relocation
}

// NewDocument parses a file that will be edited.
func NewDocument(src string, version token.Version, mode lexer.Mode) (*Document, error) {
	d := &Document{in: input{src, version, mode}}
	d.syntax = lexer.Syntax{}.Lex(src, version, mode)
	toks := make([]lexer.Token, 0, len(d.syntax.Tokens))
	file, err := takeWorkspace().parse(d.in, d.syntax.Tokens, toks, &increment{record: &d.trace})
	if err != nil {
		return nil, err
	}
	d.file = file
	return d, nil
}

// File gives the tree of the text as it is now.
func (d *Document) File() *ast.File { return d.file }

// Reused gives the parts that the last update took from the tree before.
func (d *Document) Reused() []ast.Relocation { return d.reused }

// Update parses the changed text, taking over what the edit left alone.
func (d *Document) Update(src string) (*ast.File, error) {
	return d.apply(src, lexer.Diff(d.in.src, src))
}

// Replace updates the text between two offsets.
func (d *Document) Replace(start, end int, text string) (*ast.File, error) {
	old := d.in.src
	if start < 0 || start > end || end > len(old) {
		return nil, fmt.Errorf(errReplaceOutside, start, end, len(old))
	}
	return d.apply(old[:start]+text+old[end:], lexer.Edit{Start: start, OldEnd: end, NewEnd: start + len(text)})
}

func (d *Document) apply(src string, edit lexer.Edit) (*ast.File, error) {
	in := input{src, d.in.version, d.in.mode}
	syntax, unchanged := d.spareSyntax.Relex(d.syntax, edit, src, in.version, in.mode)
	from := &reuse{file: d.file, old: &d.trace, edit: edit, unchanged: unchanged, reused: d.reused[:0]}
	inc := &increment{from: from, record: &d.spare}
	file, err := takeWorkspace().parse(in, syntax.Tokens, d.spare.tokens[:0], inc)
	if err != nil {
		return nil, err
	}
	previous := d.file
	d.in, d.file, d.reused = in, file, inc.from.reused
	d.syntax, d.spareSyntax = syntax, d.syntax
	d.trace, d.spare = d.spare, d.trace
	if err := previous.Close(); err != nil {
		return nil, fmt.Errorf(errUpdating, len(src), err)
	}
	return file, nil
}

// Close frees the tree.
func (d *Document) Close() error { return d.file.Close() }
