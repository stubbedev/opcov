package ast

import "iter"

// WalkOwnCode is Walk without the code of the classes declared below a node, which does not run
// where that of the node does. What an anonymous class is constructed with does run there. The
// closures and functions declared below are visited: enter tells whether to go into them.
func WalkOwnCode(root Node, enter func(Node) bool) {
	var own func(Node) bool
	own = func(n Node) bool {
		if n.id == root.id {
			return enter(n)
		}
		switch n.Kind() {
		case KindInterfaceDecl, KindTraitDecl, KindEnumDecl:
			return false
		case KindClassDecl:
			if args := Narrow[ClassDecl](n).Args(); !args.IsNil() {
				walk(args.Node(), own)
			}
			return false
		}
		return enter(n)
	}
	walk(root, own)
}

// walkSame is WalkOwnCode without what other functions run.
func walkSame(root Node, enter func(Node) bool) {
	WalkOwnCode(root, func(n Node) bool {
		if n.id != root.id {
			switch n.Kind() {
			case KindClosure, KindArrowFunction, KindFunctionDecl, KindMethod, KindPropertyHook:
				return false
			}
		}
		return enter(n)
	})
}

func returnsValue(k Kind) bool { return k == KindReturn }

func yieldsValue(k Kind) bool { return k == KindYield || k == KindYieldFrom }

func own[T View[T]](root Node, is func(Kind) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		more := true
		walkSame(root, func(n Node) bool {
			if more && is(n.Kind()) {
				more = yield(Narrow[T](n))
			}
			return more
		})
	}
}

func hasOwn(root Node, is func(Kind) bool) bool {
	found := false
	walkSame(root, func(n Node) bool {
		found = found || is(n.Kind())
		return !found
	})
	return found
}

// Returns gives the return statements of the code of a function or a statement, in order and
// without those of the functions, closures and classes that it declares. What an arrow function
// gives is its Body, for which there is no statement.
func Returns[V View[V]](code V) iter.Seq[Return] {
	return own[Return](code.base().Node(), returnsValue)
}

// Yields is Returns for each Yield and YieldFrom, any of which makes a function a generator.
func Yields[V View[V]](code V) iter.Seq[Expr] { return own[Expr](code.base().Node(), yieldsValue) }

// HasReturn tells whether there are any Returns.
func HasReturn[V View[V]](code V) bool { return hasOwn(code.base().Node(), returnsValue) }

// HasYield tells whether there are any Yields: whether the code of a function makes it a generator.
func HasYield[V View[V]](code V) bool { return hasOwn(code.base().Node(), yieldsValue) }
