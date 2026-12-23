package ast

func MemberAccess(n Node) (receiver, name Expr, static bool) {
	switch n.Kind() {
	case KindMethodCall:
		c := MethodCall{node: n.node}
		return c.Object(), c.Name(), false
	case KindPropertyFetch:
		f := PropertyFetch{node: n.node}
		return f.Object(), f.Name(), false
	case KindStaticCall:
		c := StaticCall{node: n.node}
		return c.Class(), c.Name(), true
	case KindStaticPropertyFetch:
		f := StaticPropertyFetch{node: n.node}
		return f.Class(), f.Name(), true
	case KindClassConstFetch:
		f := ClassConstFetch{node: n.node}
		return f.Class(), f.Name(), true
	}
	return Expr{}, Expr{}, false
}

func IsMissing(e Expr) bool {
	span := e.Span()
	return e.Kind() == KindBadExpr && span.Start == span.End
}

func ExprSpanning(root Node, span Span) Expr {
	var found Expr
	Walk(root, func(n Node) bool {
		if !found.IsNil() {
			return false
		}
		b := n.Span()
		if b.Start > span.Start || b.End < span.End {
			return false
		}
		if e, ok := As[Expr](n); ok && b == span {
			found = e
			return false
		}
		return true
	})
	return found
}
