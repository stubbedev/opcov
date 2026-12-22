package syntax

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

const (
	engineConstantPrefix = "PHP_"
	jumpTableConditions  = 2
)

type presence uint8

const (
	emitted presence = iota
	conditional
	optimizedAway
)

var presences = [...]presence{optimizedAway, conditional, emitted}

type folding struct {
	certain bool
	truthy  bool
	falsy   bool
}

var (
	unfolded       = folding{}
	possiblyFolded = folding{truthy: true, falsy: true}
	alwaysFolded   = folding{certain: true, truthy: true, falsy: true}
)

func (f folding) possible() bool {
	return f.truthy || f.falsy
}

func (f folding) negated() folding {
	return folding{certain: f.certain, truthy: f.falsy, falsy: f.truthy}
}

func (f folding) with(other folding) folding {
	if !f.possible() || !other.possible() {
		return unfolded
	}
	return folding{certain: f.certain && other.certain, truthy: true, falsy: true}
}

func (f folding) presence() presence {
	switch {
	case f.certain:
		return optimizedAway
	case f.possible():
		return conditional
	}
	return emitted
}

func (f folding) skips(op token.Kind) bool {
	if op == token.BooleanAnd || op == token.And {
		return f.falsy
	}
	return f.truthy
}

func whenSkipped(skipped bool) presence {
	if skipped {
		return conditional
	}
	return emitted
}

func bothOperands(left, right folding) folding {
	return folding{
		certain: left.certain && right.certain,
		truthy:  left.truthy && right.truthy,
		falsy:   left.falsy || left.truthy && right.falsy,
	}
}

func (c *collector) resolved(name ast.Name) (names.Resolved, bool) {
	if c.names == nil {
		c.names = names.Resolve(c.tree, c.src)
	}
	return c.names.Lookup(name.ID())
}

func (c *collector) folds(e ast.Expr) folding {
	switch e.Kind() {
	case ast.KindLiteral:
		return alwaysFolded
	case ast.KindMagicConst:
		if ast.Narrow[ast.MagicConst](e).Token() == token.ClassConst {
			return possiblyFolded
		}
		return alwaysFolded
	case ast.KindConstFetch:
		return c.constantFolds(ast.Narrow[ast.ConstFetch](e).Name())
	case ast.KindClassConstFetch:
		return classConstantFolds(ast.Narrow[ast.ClassConstFetch](e), c.src)
	case ast.KindArray:
		folded := alwaysFolded
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if item.ByRef() {
				return unfolded
			}
			if key := item.Key(); !key.IsNil() {
				folded = folded.with(c.folds(key))
			}
			folded = folded.with(c.folds(item.Value()))
		}
		return folded
	case ast.KindUnary:
		return c.unaryFolds(ast.Narrow[ast.Unary](e))
	case ast.KindBinary:
		return c.binaryFolds(ast.Narrow[ast.Binary](e))
	case ast.KindCall:
		return c.callFolds(ast.Narrow[ast.Call](e))
	}
	return unfolded
}

func (c *collector) constantFolds(name ast.Name) folding {
	if text := name.Span().Text(c.src); name.Token() == token.Identifier && isKeywordConstant(text) {
		return folding{certain: true, truthy: token.EqualFoldASCII(text, token.TextTrue), falsy: !token.EqualFoldASCII(text, token.TextTrue)}
	}
	resolved, found := c.resolved(name)
	if !found || resolved.Fallback {
		return unfolded
	}
	if isEngineConstant(resolved.Name) {
		return alwaysFolded
	}
	return possiblyFolded
}

func isEngineConstant(name string) bool {
	return strings.HasPrefix(name, engineConstantPrefix) || name == token.TextDirectorySeparator || name == token.TextPathSeparatorConstant
}

func isKeywordConstant(name string) bool {
	return token.EqualFoldASCII(name, token.TextTrue) || token.EqualFoldASCII(name, token.TextFalse) || token.EqualFoldASCII(name, token.TextNull)
}

func classConstantFolds(fetch ast.ClassConstFetch, src string) folding {
	if fetch.Class().Kind() != ast.KindConstFetch || token.EqualFoldASCII(fetch.Class().Span().Text(src), token.TextStatic) {
		return unfolded
	}
	return possiblyFolded
}

func (c *collector) unaryFolds(unary ast.Unary) folding {
	operand := c.folds(unary.Operand())
	if unary.Op() == token.Bang {
		return operand.negated()
	}
	if isArithmeticSign(unary.Op()) {
		return operand.with(operand)
	}
	return unfolded
}

func isArithmeticSign(op token.Kind) bool {
	return op == token.Minus || op == token.Plus || op == token.Tilde
}

func (c *collector) binaryFolds(binary ast.Binary) folding {
	left, right := binary.Left(), binary.Right()
	switch binary.Op() {
	case token.BooleanAnd, token.And:
		return bothOperands(c.folds(left), c.folds(right))
	case token.BooleanOr, token.Or:
		return bothOperands(c.folds(left).negated(), c.folds(right).negated()).negated()
	case token.Pipe, token.Coalesce:
		return unfolded
	}
	return c.folds(left).with(c.folds(right))
}

func (c *collector) callFolds(call ast.Call) folding {
	if !c.callsBuiltin(call, token.TextDefined) {
		return unfolded
	}
	return folding{truthy: true}
}

func (c *collector) callsBuiltin(call ast.Call, function string) bool {
	callee, named := ast.As[ast.ConstFetch](call.Callee())
	if !named || !mayName(callee.Name().Span().Text(c.src), function) {
		return false
	}
	resolved, found := c.resolved(callee.Name())
	return found && !resolved.Fallback && names.SameName(names.Function, resolved.Name, function)
}

func (c *collector) jumpTableKey(condition ast.Expr) folding {
	if literal, isLiteral := ast.As[ast.Literal](condition); isLiteral {
		if literal.Token() == token.FloatLiteral {
			return unfolded
		}
		return alwaysFolded
	}
	if !c.folds(condition).possible() || isKeywordConstant(condition.Span().Text(c.src)) {
		return unfolded
	}
	return possiblyFolded
}

func mayName(text, function string) bool {
	return len(text) >= len(function) && token.EqualFoldASCII(text[len(text)-len(function):], function)
}
