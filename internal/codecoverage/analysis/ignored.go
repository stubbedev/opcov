package analysis

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

const (
	ignoreAttribute       = `PHPUnit\Framework\Attributes\CodeCoverageIgnore`
	ignoreAnnotation      = "@codeCoverageIgnore"
	ignoreStartAnnotation = ignoreAnnotation + "Start"
	ignoreEndAnnotation   = ignoreAnnotation + "End"
	deprecatedAnnotation  = "@deprecated"
	annotationTrimmed     = token.TextPathSeparator + phpTrimmed
)

type lineSet map[int]struct{}

func (s lineSet) add(line int) { s[line] = struct{}{} }

func (s lineSet) addRange(from, to int) {
	for line := from; line <= to; line++ {
		s.add(line)
	}
}

func (s lineSet) sorted() []int {
	lines := slices.AppendSeq(make([]int, 0, len(s)), maps.Keys(s))
	slices.Sort(lines)
	return lines
}

type ignorer struct {
	src      source
	resolved *names.Table
	comments comments
	options  Options
	lines    lineSet
	err      error
}

func ignoredLines(tree *ast.File, src source, resolved *names.Table, attached comments, options Options) ([]int, error) {
	v := &ignorer{src: src, resolved: resolved, comments: attached, options: options, lines: lineSet{}}
	if options.Annotations == HonourAnnotations {
		v.lineAnnotations()
	}
	ast.Children(tree.Program().Node(), func(n ast.Node) { v.walk(n, tree.Program().Node()) })
	return v.lines.sorted(), v.err
}

func (v *ignorer) lineAnnotations() {
	start, started := 0, false
	for t := range v.src.tokens {
		if !isComment(v.src.kind(t)) {
			continue
		}
		line := v.src.tokenLine(t)
		switch strings.Trim(v.src.tokenText(t), annotationTrimmed) {
		case ignoreAnnotation:
			v.lines.add(line)
		case ignoreStartAnnotation:
			start, started = line, true
		case ignoreEndAnnotation:
			if !started {
				start, started = line, true
			}
			v.lines.addRange(start, line)
		}
	}
}

func (v *ignorer) walk(n, parent ast.Node) {
	if n.Kind() == ast.KindAttributeGroup {
		ast.Children(n, func(attribute ast.Node) {
			v.attribute(ast.Narrow[ast.Attribute](attribute), parent)
			ast.Children(attribute, func(child ast.Node) { v.walk(child, attribute) })
		})
		return
	}
	v.declaration(n)
	ast.Children(n, func(child ast.Node) { v.walk(child, n) })
}

func (v *ignorer) declaration(n ast.Node) {
	switch n.Kind() {
	case ast.KindInterfaceDecl:
		v.lines.addRange(v.src.startLine(n.Span()), v.src.endLine(n.Span()))
	case ast.KindClassDecl:
		name := ast.Narrow[ast.ClassDecl](n).Name()
		if name.IsNil() {
			return
		}
		v.headLines(n.Span(), name.Span())
		v.docComment(n)
	case ast.KindTraitDecl:
		v.headLines(n.Span(), ast.Narrow[ast.TraitDecl](n).Name().Span())
		v.docComment(n)
	case ast.KindEnumDecl, ast.KindMethod, ast.KindFunctionDecl:
		v.docComment(n)
	}
}

func (v *ignorer) headLines(node, name ast.Span) {
	v.lines.add(v.src.startLine(node))
	v.lines.add(v.src.startLine(name))
}

func (v *ignorer) attribute(attribute ast.Attribute, attributed ast.Node) {
	name := attribute.Name()
	v.headLines(attribute.Span(), name.Span())
	if v.options.Annotations != HonourAnnotations {
		return
	}
	resolved, ok := v.resolved.Lookup(name.ID())
	if !ok {
		v.err = fmt.Errorf(errUnresolvedName, name.Span().Text(v.src.text), name.Span().Start)
		return
	}
	if resolved.Name == ignoreAttribute {
		v.lines.addRange(v.src.startLine(attributed.Span()), v.src.endLine(attributed.Span()))
		return
	}
	v.docComment(attribute.Node())
}

func (v *ignorer) docComment(n ast.Node) {
	if v.options.Annotations != HonourAnnotations {
		return
	}
	doc, ok := v.comments.docs[n.ID()]
	if !ok {
		return
	}
	text := v.src.tokenText(doc)
	if strings.Contains(text, ignoreAnnotation) || v.options.Deprecated == IgnoreDeprecated && strings.Contains(text, deprecatedAnnotation) {
		v.lines.addRange(v.src.startLine(n.Span()), v.src.endLine(n.Span()))
	}
}
