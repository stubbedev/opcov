package index

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	variableSigil     = "$"
	digitSeparator    = "_"
	anonymousTemplate = "{anonymous-class:%s:%d:%d}"
	anonymousOpen     = "{anonymous-class:"
	anonymousClose    = "}"
	anonymousPlace    = ":"
	lineFeed          = "\n"
)

type Member struct {
	Path   string
	First  uint32
	Last   uint32
	Target target.Target
}

func (s *Source) LineCount() uint32 {
	count := strings.Count(s.Src, lineFeed)
	if s.Src != "" && !strings.HasSuffix(s.Src, lineFeed) {
		count++
	}
	return uint32(count)
}

func (m Member) Contains(line uint32) bool { return m.First <= line && line <= m.Last }

func (m Member) width() uint32 { return m.Last - m.First }

func Innermost(members []Member, line uint32) (Member, bool) {
	var found Member
	ok := false
	for _, m := range members {
		if m.Target.Kind.Callable() && m.Contains(line) && (!ok || m.width() < found.width()) {
			found, ok = m, true
		}
	}
	return found, ok
}

type entry struct {
	key         string
	first, last uint32
}

type Entries []entry

func (e Entries) Covering(first, last uint32) []string {
	var keys []string
	for _, item := range e {
		if item.first <= last && first <= item.last {
			keys = append(keys, item.key)
		}
	}
	return keys
}

func (e Entries) Covers(line uint32) bool {
	return slices.ContainsFunc(e, func(item entry) bool { return item.first <= line && line <= item.last })
}

type Members struct {
	Found   []Member
	Entries map[target.Target]Entries
}

type Lines struct{ lines ast.Lines }

func NewLines(src string) Lines { return Lines{ast.NewLines(src)} }

func (l Lines) Line(offset uint32) uint32 {
	line, _ := l.lines.Position(offset)
	return uint32(line) + 1
}

func (l Lines) column(offset uint32) uint32 {
	_, column := l.lines.Position(offset)
	return uint32(column) + 1
}

func AnonymousClass(path string, lines Lines, offset uint32) string {
	return fmt.Sprintf(anonymousTemplate, path, lines.Line(offset), lines.column(offset))
}

func (x *Index) AnalysedClass(class string) string {
	if name, ok := x.anonymousClass(class); ok {
		return name
	}
	return class
}

func (x *Index) anonymousClass(class string) (string, bool) {
	place, ok := strings.CutPrefix(class, anonymousOpen)
	if !ok {
		return "", false
	}
	place, ok = strings.CutSuffix(place, anonymousClose)
	if !ok {
		return "", false
	}
	rest, column, ok := strings.CutLast(place, anonymousPlace)
	if !ok {
		return "", false
	}
	path, line, ok := strings.CutLast(rest, anonymousPlace)
	if !ok {
		return "", false
	}
	source, found := x.Source(path)
	lineNumber, lineErr := strconv.Atoi(line)
	columnNumber, columnErr := strconv.Atoi(column)
	if !found || lineErr != nil || columnErr != nil {
		return "", false
	}
	offset, inside := NewLines(source.Src).lines.Offset(source.Src, lineNumber-1, columnNumber-1)
	if !inside {
		return "", false
	}
	name, named := "", false
	ast.Walk(source.Tree().Program().Node(), func(n ast.Node) bool {
		if named || n.Kind() != ast.KindNew || n.Span().Start != offset {
			return !named
		}
		if anonymous := ast.Narrow[ast.New](n).Anonymous(); !anonymous.IsNil() {
			name, named = codex.AnonymousClassName(source.Abs, anonymous.Span().Start), true
		}
		return false
	})
	return name, named
}

type collector struct {
	source  *Source
	lines   Lines
	members Members
}

func (s *Source) Members() Members {
	c := collector{source: s, lines: NewLines(s.Src), members: Members{Entries: map[target.Target]Entries{}}}
	c.walk(s.Tree().Program().Node(), "")
	return c.members
}

func (c *collector) push(kind target.Kind, class, name string, span ast.Span) {
	c.members.Found = append(c.members.Found, Member{
		Path:   c.source.Path,
		First:  c.lines.Line(span.Start),
		Last:   c.lines.Line(span.End),
		Target: target.Target{Kind: kind, Class: class, Member: name},
	})
}

func (c *collector) resolved(id ast.NodeID, written ast.Span) string {
	if name, ok := c.source.Names().Lookup(id); ok {
		return name.Name
	}
	return written.Text(c.source.Src)
}

func (c *collector) walk(n ast.Node, class string) {
	ast.Walk(n, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl:
			decl := ast.Narrow[ast.ClassDecl](n)
			if decl.Name().IsNil() {
				return true
			}
			c.classLike(c.resolved(decl.Name().ID(), decl.Name().Span()), decl.Members())
			return false
		case ast.KindInterfaceDecl:
			decl := ast.Narrow[ast.InterfaceDecl](n)
			c.classLike(c.resolved(decl.Name().ID(), decl.Name().Span()), decl.Members())
			return false
		case ast.KindTraitDecl:
			decl := ast.Narrow[ast.TraitDecl](n)
			c.classLike(c.resolved(decl.Name().ID(), decl.Name().Span()), decl.Members())
			return false
		case ast.KindEnumDecl:
			decl := ast.Narrow[ast.EnumDecl](n)
			c.classLike(c.resolved(decl.Name().ID(), decl.Name().Span()), decl.Members())
			return false
		case ast.KindNew:
			created := ast.Narrow[ast.New](n)
			if anonymous := created.Anonymous(); !anonymous.IsNil() {
				ast.Children(created.Node(), func(child ast.Node) {
					if child.ID() != anonymous.ID() {
						c.walk(child, class)
					}
				})
				c.classLike(AnonymousClass(c.source.Path, c.lines, created.Span().Start), anonymous.Members())
				return false
			}
		case ast.KindFunctionDecl:
			function := ast.Narrow[ast.FunctionDecl](n)
			c.push(target.Function, "", c.resolved(function.Name().ID(), function.Name().Span()), function.Span())
		case ast.KindConst:
			constant := ast.Narrow[ast.Const](n)
			for _, item := range constant.Items().All() {
				c.push(target.GlobalConstant, "", c.resolved(item.Name().ID(), item.Name().Span()), constant.Span())
			}
		}
		return true
	})
}

func (c *collector) classLike(class string, members ast.Nodes[ast.Member]) {
	for _, member := range members.All() {
		switch member.Kind() {
		case ast.KindMethod:
			method := ast.Narrow[ast.Method](member)
			name := method.Name().Span().Text(c.source.Src)
			c.push(target.Method, class, name, method.Span())
			if strings.EqualFold(name, token.TextConstructor) {
				c.promoted(class, method)
			}
			c.walk(method.Node(), class)
		case ast.KindClassConst:
			constant := ast.Narrow[ast.ClassConst](member)
			for _, item := range constant.Items().All() {
				c.push(target.Constant, class, item.Name().Span().Text(c.source.Src), constant.Span())
				c.walk(item.Value().Node(), class)
			}
		case ast.KindEnumCase:
			enumCase := ast.Narrow[ast.EnumCase](member)
			c.push(target.Constant, class, enumCase.Name().Span().Text(c.source.Src), enumCase.Span())
		case ast.KindProperty:
			c.property(class, ast.Narrow[ast.Property](member))
		}
	}
}

func (c *collector) promoted(class string, method ast.Method) {
	for _, param := range method.Params().All() {
		if param.Modifiers().Len() == 0 {
			continue
		}
		name := strings.TrimPrefix(param.Var().Span().Text(c.source.Src), variableSigil)
		c.push(target.Property, class, name, param.Span())
	}
}

func (c *collector) property(class string, property ast.Property) {
	for _, item := range property.Items().All() {
		name := strings.TrimPrefix(item.Var().Span().Text(c.source.Src), variableSigil)
		c.push(target.Property, class, name, property.Span())
		value := item.Default()
		if value.IsNil() {
			continue
		}
		c.walk(value.Node(), class)
		if entries, ok := c.entries(value); ok {
			c.members.Entries[target.Target{Kind: target.Property, Class: class, Member: name}] = entries
		}
	}
}

func (c *collector) entries(value ast.Expr) (Entries, bool) {
	array, ok := ast.As[ast.Array](value)
	if !ok {
		return nil, false
	}
	entries := Entries{}
	for _, item := range array.Items().All() {
		if item.Key().IsNil() {
			continue
		}
		key, ok := LiteralKey(item.Key(), c.source.Src)
		if !ok {
			continue
		}
		entries = append(entries, entry{key: key, first: c.lines.Line(item.Span().Start), last: c.lines.Line(item.Span().End)})
	}
	return entries, true
}

func LiteralKey(e ast.Expr, src string) (string, bool) {
	if literal, ok := ast.As[ast.Literal](e); ok && literal.Token() == token.IntegerLiteral {
		value, err := strconv.ParseInt(strings.ReplaceAll(literal.Span().Text(src), digitSeparator, ""), 0, 64)
		return strconv.FormatInt(value, 10), err == nil
	}
	return ast.StringValue(e, src)
}
