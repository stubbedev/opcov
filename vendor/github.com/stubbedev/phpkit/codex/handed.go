package codex

import (
	"iter"
	"math"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"
)

const handedStored = math.MaxUint32

type handedVia uint32

const (
	handedOwn handedVia = iota
	handedParent
	handedChained
)

type handedRecord struct {
	target text
	param  uint32
	arg    uint32
	via    handedVia
}

// Stored says that a method stores a parameter in a property.
type Stored struct {
	Property string
	Param    int
}

// Passed says that a method passes a parameter on to another one.
type Passed struct {
	Method string
	Param  int
	Arg    int
}

func (b Body) Stores() iter.Seq[Stored] {
	return func(yield func(Stored) bool) {
		for _, h := range b.handed() {
			if h.arg == handedStored && !yield(Stored{Property: b.m.f.str(h.target), Param: int(h.param)}) {
				return
			}
		}
	}
}

func (b Body) Passes() iter.Seq[Passed] { return b.passes(handedOwn, handedOwn) }

func (b Body) ParentPasses() iter.Seq[Passed] { return b.passes(handedParent, handedParent) }

func (b Body) PassesThroughChain() iter.Seq[Passed] { return b.passes(handedOwn, handedChained) }

func (b Body) passes(via, or handedVia) iter.Seq[Passed] {
	return func(yield func(Passed) bool) {
		for _, h := range b.handed() {
			if h.arg != handedStored && (h.via == via || h.via == or) && !yield(Passed{Method: b.m.f.str(h.target), Param: int(h.param), Arg: int(h.arg)}) {
				return
			}
		}
	}
}

func (b Body) handed() []handedRecord {
	l := b.r().handed
	return b.m.f.handed()[l.first : l.first+l.count]
}

func (s *scanner) handed(m ast.Method, flags BodyFlags) list {
	if m.Params().Len() == 0 || len(s.written)+len(s.called)+len(s.parentCalled) == 0 {
		return list{}
	}
	stmts := m.Body().Stmts()
	end := stmts.Len()
	for end > 0 && !handsVariable(stmts.At(end-1)) {
		end--
	}
	if end == 0 {
		return list{}
	}
	s.unspoiled = s.unspoiled[:0]
	for _, p := range m.Params().All() {
		name := token.TextNone
		if !p.ByRef() && !p.Variadic() {
			name = ast.VariableName(s.src, p.Var())
		}
		s.unspoiled = append(s.unspoiled, name)
	}
	first := len(s.f.handed)
	for i := range end {
		st := stmts.At(i)
		if s.handedBy(st) {
			continue
		}
		if leaves(st) {
			break
		}
		s.spoil(st.Node())
	}
	kept := s.onlyOnce(m.Body(), s.f.handed[first:])
	if flags&WritesUnnamed != 0 {
		kept = slices.DeleteFunc(kept, func(h handedRecord) bool { return h.via != handedParent })
	}
	s.f.handed = s.f.handed[:first+len(kept)]
	if len(s.f.handed) == first {
		return list{}
	}
	return s.since(first, len(s.f.handed))
}

func evaluated(st ast.Stmt) ast.Expr {
	switch st.Kind() {
	case ast.KindExprStmt:
		return ast.Narrow[ast.ExprStmt](st).Expr()
	case ast.KindReturn:
		return ast.Narrow[ast.Return](st).Value()
	}
	return ast.Expr{}
}

func calledWith(x ast.Expr) ast.ArgList {
	switch x.Kind() {
	case ast.KindMethodCall:
		return ast.Narrow[ast.MethodCall](x).Args()
	case ast.KindStaticCall:
		return ast.Narrow[ast.StaticCall](x).Args()
	}
	return ast.ArgList{}
}

func handsVariable(st ast.Stmt) bool {
	x := evaluated(st)
	if as, ok := ast.As[ast.Assign](x); ok {
		return as.Value().Kind() == ast.KindVariable
	}
	for {
		for _, arg := range calledWith(x).Args().All() {
			if arg.Value().Kind() == ast.KindVariable {
				return true
			}
		}
		call, ok := ast.As[ast.MethodCall](x)
		if !ok {
			return false
		}
		x = call.Object()
	}
}

func (s *scanner) handedBy(st ast.Stmt) bool {
	x := evaluated(st)
	if as, ok := ast.As[ast.Assign](x); ok {
		name, written := OwnState(as.Target(), s.src)
		param, isParam := s.paramOf(as.Value())
		if written != WritesThis || as.Target().Kind() != ast.KindPropertyFetch || as.Op() != token.Equals || as.ByRef() || !isParam {
			return false
		}
		s.f.handed = append(s.f.handed, handedRecord{target: s.intern(name), param: param, arg: handedStored})
		return st.Kind() == ast.KindExprStmt
	}
	if st.Kind() == ast.KindReturn && s.handedChain(x) {
		return false
	}
	name, via, isCall := s.handedCall(x.Node())
	if !isCall || calledWith(x).RestPlaceholder() {
		return false
	}
	s.handedArgs(name, via, calledWith(x))
	return st.Kind() == ast.KindExprStmt
}

func (s *scanner) handedArgs(name string, via handedVia, args ast.ArgList) {
	target := s.intern(name)
	for i, arg := range args.Args().All() {
		param, ok := s.paramOf(arg.Value())
		if !ok || arg.Unpack() || !arg.Name().IsNil() {
			s.spoil(arg.Node())
			continue
		}
		s.f.handed = append(s.f.handed, handedRecord{target: target, param: param, arg: uint32(i), via: via})
	}
}

func (s *scanner) handedChain(x ast.Expr) bool {
	var rooted bool
	if s.links, rooted = s.thisChain(x, s.links[:0]); !rooted || len(s.links) < 2 {
		return false
	}
	for _, link := range s.links {
		if call, ok := ast.As[ast.MethodCall](link); ok && call.Nullsafe() {
			return false
		}
		if _, named := ast.As[ast.IdentifierExpr](linkName(link)); !named || calledWith(link).RestPlaceholder() {
			return false
		}
	}
	for _, link := range slices.Backward(s.links) {
		s.handedArgs(linkName(link).Span().Text(s.src), handedChained, calledWith(link))
	}
	return true
}

func linkName(call ast.Expr) ast.Expr {
	if m, ok := ast.As[ast.MethodCall](call); ok {
		return m.Name()
	}
	return ast.Narrow[ast.StaticCall](call).Name()
}

func (s *scanner) ownChained(handed list) {
	for i := handed.first; i < handed.first+handed.count; i++ {
		if s.f.handed[i].via == handedChained {
			s.f.handed[i].via = handedOwn
		}
	}
}

func (s *scanner) handedCall(n ast.Node) (string, handedVia, bool) {
	if name, ok := s.parentCall(n); ok {
		return name, handedParent, true
	}
	name, called, ok := s.memberCall(n)
	return name, handedOwn, ok && called == 0
}

func (s *scanner) callsThrough(n ast.Node, via handedVia) (string, bool) {
	if via == handedParent {
		return s.parentCall(n)
	}
	name, _, ok := s.memberCall(n)
	return name, ok && name != token.TextNone
}

func (s *scanner) paramOf(x ast.Expr) (uint32, bool) {
	v, ok := ast.As[ast.Variable](x)
	if !ok {
		return 0, false
	}
	name := ast.VariableName(s.src, v)
	i := slices.Index(s.unspoiled, name)
	return uint32(max(i, 0)), i >= 0 && name != token.TextNone
}

func leaves(st ast.Stmt) bool {
	left := false
	ast.WalkOwnCode(st.Node(), func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClosure, ast.KindArrowFunction, ast.KindFunctionDecl:
			return false
		case ast.KindReturn, ast.KindGoto, ast.KindLabel, ast.KindYield, ast.KindYieldFrom:
			left = true
		}
		return !left
	})
	return left
}

func (s *scanner) spoil(root ast.Node) {
	s.heldParams = s.heldParams[:0]
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindBinary:
			bin := ast.Narrow[ast.Binary](n)
			s.heldParams = append(s.heldParams, bin.Left().ID(), bin.Right().ID())
		case ast.KindInstanceOf:
			s.heldParams = append(s.heldParams, ast.Narrow[ast.InstanceOf](n).Operand().ID())
		case ast.KindPropertyFetch:
			s.heldParams = append(s.heldParams, ast.Narrow[ast.PropertyFetch](n).Object().ID())
		case ast.KindMethodCall:
			s.heldParams = append(s.heldParams, ast.Narrow[ast.MethodCall](n).Object().ID())
		case ast.KindVariable:
			if i, ok := s.paramOf(ast.Narrow[ast.Expr](n)); ok && !slices.Contains(s.heldParams, n.ID()) {
				s.unspoiled[i] = token.TextNone
			}
		}
		return true
	})
}

func (s *scanner) onlyOnce(body ast.Block, handed []handedRecord) []handedRecord {
	return slices.DeleteFunc(handed, func(h handedRecord) bool {
		if h.arg == handedStored && slices.Contains(s.lent, h.target) {
			return true
		}
		target, times := string(s.text[h.target.at:h.target.at+h.target.length]), 0
		ast.WalkOwnCode(body.Node(), func(n ast.Node) bool {
			if h.arg != handedStored {
				if name, ok := s.callsThrough(n, h.via); ok && strings.EqualFold(name, target) {
					times++
				}
				return true
			}
			WriteTargets(n, func(x ast.Expr) {
				if name, written := OwnState(x, s.src); written == WritesThis && name == target {
					times++
				}
			})
			return true
		})
		return times != 1
	})
}
