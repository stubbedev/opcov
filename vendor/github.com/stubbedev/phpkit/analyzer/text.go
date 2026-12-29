package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

// TextPart is a part of a text. Where Of is 0 the part is known: a consteval.PartText, or a
// consteval.PartFile for __FILE__ or a consteval.PartDir, of which Text is the path that leads
// to it from __DIR__: "." for itself and ".." for dirname(__DIR__). Else it is the text of the value of the expression Of, and TypeOf tells
// which that may be.
type TextPart struct {
	consteval.Part
	Of ast.NodeID
}

// Text gives the parts of the text that an expression has, in order: of a path to include,
// of the name in new $class, $object->$name and $name(), or of any other. It goes through
// concatenation, "$x", string casts and the variables that Origins gives one origin for.
// It has none where the analyzer has not seen the expression.
func (r Result) Text(e ast.NodeID) []TextPart {
	if r.TypeOf(e).IsNil() {
		return nil
	}
	t := textSearch{r: r, origins: newOriginSearch(r.traced())}
	t.add(e)
	return t.parts
}

type textSearch struct {
	r       Result
	origins *originSearch
	within  []ast.NodeID
	parts   []TextPart
}

func (t *textSearch) add(id ast.NodeID) {
	if text, ok := literalText(t.r.TypeOf(id)); ok {
		t.known(consteval.Part{Kind: consteval.PartText, Text: text})
		return
	}
	mark := len(t.parts)
	if slices.Contains(t.within, id) || !t.split(id) {
		t.parts = append(t.parts[:mark], TextPart{Of: id})
	}
}

func (t *textSearch) known(p consteval.Part) {
	last := len(t.parts) - 1
	switch {
	case p.Kind != consteval.PartText:
	case p.Text == token.TextNone:
		return
	case last >= 0 && t.parts[last].Of == 0 && t.parts[last].Kind == consteval.PartText:
		t.parts[last].Text += p.Text
		return
	}
	t.parts = append(t.parts, TextPart{Part: p})
}

// split adds the parts that an expression is made of, and tells whether it has any.
func (t *textSearch) split(id ast.NodeID) bool {
	t.within = append(t.within, id)
	defer func() { t.within = t.within[:len(t.within)-1] }()
	in := t.r.inspection
	switch n := in.tree.Node(id); n.Kind() {
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](n)
		if b.Op() != token.Dot {
			return t.traced(id)
		}
		t.add(b.Left().ID())
		t.add(b.Right().ID())
	case ast.KindAssign:
		as := ast.Narrow[ast.Assign](n)
		if as.Op() != token.ConcatEqual {
			return t.traced(id)
		}
		t.add(as.Target().ID())
		t.add(as.Value().ID())
	case ast.KindCast:
		c := ast.Narrow[ast.Cast](n)
		if c.Token() != token.StringCast {
			return false
		}
		t.add(c.Operand().ID())
	case ast.KindInterpolatedString:
		return t.interpolated(ast.Narrow[ast.InterpolatedString](n))
	case ast.KindMagicConst, ast.KindCall:
		return t.evaluated(ast.Narrow[ast.Expr](n))
	default:
		return t.traced(id)
	}
	return true
}

func (t *textSearch) interpolated(s ast.InterpolatedString) bool {
	if s.Token() != token.DoubleQuote {
		return false
	}
	for _, part := range s.Parts().All() {
		if part.Kind() != ast.KindStringPart {
			t.add(part.ID())
			continue
		}
		text, ok := lexer.UnescapeStringPart(part.Span().Text(t.r.inspection.src))
		if !ok {
			return false
		}
		t.known(consteval.Part{Kind: consteval.PartText, Text: text})
	}
	return true
}

func (t *textSearch) evaluated(e ast.Expr) bool {
	in := t.r.inspection
	evaluator := consteval.New(in.src, in.namesAt, consteval.Symbolic(consteval.IndexRuleUnknown))
	parts, ok := evaluator.Eval(e).Parts()
	if !ok || slices.ContainsFunc(parts, func(p consteval.Part) bool {
		return p.Kind == consteval.PartConstant || p.Kind == consteval.PartConstantOrGlobal
	}) {
		return false
	}
	for _, p := range parts {
		t.known(p)
	}
	return true
}

// traced adds the parts of the one expression that a value comes from.
func (t *textSearch) traced(id ast.NodeID) bool {
	origins, all := t.origins.origins(id)
	if !all || len(origins) != 1 || origins[0] == id || slices.Contains(t.within, origins[0]) {
		return false
	}
	switch t.r.inspection.tree.Node(origins[0]).Kind() {
	case ast.KindBinary, ast.KindAssign, ast.KindCast, ast.KindInterpolatedString, ast.KindMagicConst, ast.KindCall:
		return t.split(origins[0])
	}
	return false
}
