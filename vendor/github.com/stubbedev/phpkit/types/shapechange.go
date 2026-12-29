package types

// ChangedKeys visits the keys of the items that one of two shapes has and the
// other lacks or has otherwise. It is not ok where more than items may differ.
func ChangedKeys(x, y Type, visit func(key Type)) bool {
	if x == y {
		return true
	}
	if x.a != y.a || x.Kind() != KindShape || y.Kind() != KindShape || x.Unsealed() != y.Unsealed() || x.Key() != y.Key() || x.Value() != y.Value() {
		return false
	}
	xs, ys := x.a.list(*x.n()), y.a.list(*y.n())
	for len(xs) > 0 && len(ys) > 0 && xs[0] == ys[0] {
		xs, ys = xs[1:], ys[1:]
	}
	for len(xs) > 0 && len(ys) > 0 && xs[len(xs)-1] == ys[len(ys)-1] {
		xs, ys = xs[:len(xs)-1], ys[:len(ys)-1]
	}
	aligned := len(xs) == len(ys)
	for i, id := range xs {
		if !aligned || id != ys[i] {
			visit(x.a.Type(id).Key())
		}
	}
	for i, id := range ys {
		if !aligned || id != xs[i] {
			visit(y.a.Type(id).Key())
		}
	}
	return true
}
