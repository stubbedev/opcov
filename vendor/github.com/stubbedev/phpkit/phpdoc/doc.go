package phpdoc

import (
	"iter"
	"strings"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/token"
)

type TagFlags uint8

const (
	TagStatic TagFlags = 1 << iota
	TagByRef
	TagVariadic
	TagNegated
	TagEquality
	TagMethodCall
	TagInvalid
)

type Tag struct {
	Span        ast.Span
	Name        ast.Span
	Kind        TagKind
	Prefix      Prefix
	Variance    Variance
	Flags       TagFlags
	Type        Type
	Bound       Type
	Lower       Type
	Default     Type
	From        Type
	Templates   Type
	Variable    ast.Span
	Member      ast.Span
	Path        ast.Span
	Ident       ast.Span
	Alias       ast.Span
	Description ast.Span
}

func (t *Tag) VariableName(src string) string {
	return strings.TrimPrefix(t.Variable.Text(src), token.TextVariablePrefix)
}

// PathName gives what a @var tag is about when that is a property or an offset
// of a variable: a->b or a['b'].
func (t *Tag) PathName(src string) string {
	return strings.TrimPrefix(t.Path.Text(src), token.TextVariablePrefix)
}

type Doc struct {
	src         string
	Span        ast.Span
	Summary     ast.Span
	Description ast.Span
	Tags        []Tag
	Errors      []ast.Error
	nodes       []node
	lists       []TypeID
	p           parser
}

var docs = sync.Pool{New: func() any { return new(Doc) }}

func Inspect(use func(*Doc)) {
	d := docs.Get().(*Doc)
	defer d.release()
	use(d)
}

func (d *Doc) release() {
	clear(d.Errors)
	*d = Doc{
		Tags: packed.Emptied(d.Tags), Errors: d.Errors[:0], nodes: packed.Emptied(d.nodes), lists: packed.Emptied(d.lists),
		p: parser{toks: packed.Emptied(d.p.toks), stack: packed.Emptied(d.p.stack), lower: d.p.lower},
	}
	docs.Put(d)
}

func (d *Doc) Parse(src string, comment ast.Span) {
	d.src, d.Span = src, comment
	d.Summary, d.Description = ast.Span{}, ast.Span{}
	d.Tags, d.Errors = d.Tags[:0], d.Errors[:0]
	d.nodes, d.lists = append(d.nodes[:0], node{}), d.lists[:0]
	d.p.d = d
	body := ast.Span{Start: comment.Start, End: comment.End}
	if strings.HasPrefix(comment.Text(src), token.TextDocCommentStart) {
		body.Start += uint32(len(token.TextDocCommentStart))
	}
	if strings.HasSuffix(comment.Text(src), token.TextBlockCommentEnd) && body.End-body.Start >= uint32(len(token.TextBlockCommentEnd)) {
		body.End -= uint32(len(token.TextBlockCommentEnd))
	}
	prose := body
	first := true
	for line := range d.lines(body) {
		if line.Start >= line.End || src[line.Start] != token.CharAt {
			continue
		}
		if first {
			prose.End, first = line.Start, false
		}
		d.Tags = append(d.Tags, Tag{Span: ast.Span{Start: line.Start, End: body.End}})
	}
	for i := range d.Tags {
		if i+1 < len(d.Tags) {
			d.Tags[i].Span.End = d.Tags[i+1].Span.Start
		}
		d.Tags[i].Span.End = d.trimEnd(d.Tags[i].Span)
		d.p.tag(&d.Tags[i])
	}
	d.prose(prose)
}

func (d *Doc) lines(body ast.Span) iter.Seq[ast.Span] {
	return func(yield func(ast.Span) bool) {
		at := body.Start
		for at <= body.End {
			end, next := body.End, body.End+1
			if brk, after := token.LineBreak(d.src[at:body.End]); brk >= 0 {
				end, next = at+uint32(brk), at+uint32(after)
			}
			if !yield(ast.Span{Start: d.lineContent(at, end), End: end}) {
				return
			}
			at = next
		}
	}
}

func (d *Doc) lineContent(at, end uint32) uint32 {
	for at < end && isSpace(d.src[at]) {
		at++
	}
	if at < end && d.src[at] == token.CharAsterisk {
		at++
	}
	for at < end && isSpace(d.src[at]) {
		at++
	}
	return at
}

func (d *Doc) trimEnd(s ast.Span) uint32 {
	end := s.End
	for {
		for end > s.Start && isSpace(d.src[end-1]) {
			end--
		}
		if end == s.Start || d.src[end-1] != token.CharAsterisk {
			return end
		}
		before := end - 1
		for before > s.Start && isHorizontalSpace(d.src[before-1]) {
			before--
		}
		if before == s.Start || !token.IsLineBreak(d.src[before-1]) {
			return end
		}
		end = before
	}
}

func (d *Doc) prose(region ast.Span) {
	var summary, rest ast.Span
	inSummary, summaryDone := false, false
	for line := range d.lines(region) {
		end := d.trimEnd(line)
		switch {
		case line.Start >= end:
			summaryDone = summaryDone || inSummary
		case !inSummary:
			summary, inSummary = ast.Span{Start: line.Start, End: end}, true
		case !summaryDone:
			summary.End = end
		case rest.End == 0:
			rest = ast.Span{Start: line.Start, End: end}
		default:
			rest.End = end
		}
	}
	d.Summary, d.Description = summary, rest
}

func (d *Doc) Prose(s ast.Span) string {
	var b strings.Builder
	for line := range d.lines(s) {
		if b.Len() > 0 {
			b.WriteByte(token.CharNewline)
		}
		b.WriteString(ast.Span{Start: line.Start, End: d.trimEnd(line)}.Text(d.src))
	}
	return b.String()
}

func (d *Doc) Names() iter.Seq[Type] {
	return func(yield func(Type) bool) {
		for id := range d.nodes {
			if d.nodes[id].kind == KindName && !yield(Type{d, TypeID(id)}) {
				return
			}
		}
	}
}

func (d *Doc) TagsOf(kind TagKind) iter.Seq[*Tag] {
	return func(yield func(*Tag) bool) {
		for i := range d.Tags {
			if t := &d.Tags[i]; t.Kind == kind && t.Flags&TagInvalid == 0 && !yield(t) {
				return
			}
		}
	}
}

func (d *Doc) TypeAliases() iter.Seq[*Tag] {
	return func(yield func(*Tag) bool) {
		for i := range d.Tags {
			if t := &d.Tags[i]; t.Kind == TagTypeAlias && t.Ident.Start < t.Ident.End && !yield(t) {
				return
			}
		}
	}
}
