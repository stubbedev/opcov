package types

const keySetsCountedLimit = 62

func (a *Arena) unionShapes(j joining, y, x Type) (Type, bool) {
	switch {
	case IsEmptyShape(y) && x.has(flagNonEmpty):
		return a.possiblyEmpty(x), true
	case IsEmptyShape(x) && y.has(flagNonEmpty):
		return a.possiblyEmpty(y), true
	}
	if y.Unsealed() || x.Unsealed() {
		return a.unionUnsealed(y, x)
	}
	bigger, smaller := x, y
	if y.Len() > x.Len() {
		bigger, smaller = y, x
	}
	if merged, ok := a.unionSealed(bigger, smaller); ok {
		return merged, true
	}
	if !j.emptyShape {
		return Type{}, false
	}
	return a.unionBesideEmpty(bigger, smaller)
}

func (a *Arena) possiblyEmpty(shape Type) Type {
	spec := shape.Spec()
	spec.NonEmpty = false
	return a.Shape(spec)
}

func (a *Arena) unionSealed(bigger, smaller Type) (Type, bool) {
	if bigger.KeyOrderKnown() && smaller.KeyOrderKnown() && !sharesKeyOrder(bigger, smaller) {
		return a.unionSealed(a.forgetKeyOrder(bigger), a.forgetKeyOrder(smaller))
	}
	index := a.indexItems(smaller)
	defer a.release(index)
	matched, differing := 0, 0
	for at := range bigger.Len() {
		item := bigger.At(at)
		match, ok := index.find(item.Key())
		if !ok {
			differing++
			continue
		}
		matched++
		if item.Optional() != match.Optional() || !Equal(item.Value(), match.Value()) {
			differing++
		}
	}
	switch {
	case matched != smaller.Len():
		return Type{}, false
	case differing == 0 && !sharesKeyOrder(bigger, smaller) && bigger.KeyOrderKnown():
		return a.mergeShapes(smaller, bigger), true
	case differing == 0 && !sharesKeyOrder(bigger, smaller):
		return a.mergeShapes(bigger, smaller), true
	case differing == 0 && bigger.NonEmpty() && !smaller.NonEmpty():
		return smaller, true
	case differing == 0:
		return bigger, true
	case differing == 1 && smaller.Len() > 0:
		if bigger.Len() == 1 && a.keyedByValue(bigger.At(0).Value(), smaller.At(0).Value()) {
			return Type{}, false
		}
		return a.mergeShapes(bigger, smaller), true
	case a.listsOfOneLengthRange(bigger, smaller):
		return a.mergeShapes(bigger, smaller), true
	}
	return Type{}, false
}

func (a *Arena) keyedByValue(x, y Type) bool {
	return a.disjoint(x, y) && a.Union(x, y).IsUnion()
}

type holding struct {
	checked int
	holds   bool
}

func (a *Arena) listsOfOneLengthRange(bigger, smaller Type) bool {
	if !bigger.IsList() || !smaller.IsList() {
		return false
	}
	biggerMax, smallerMax := bigger.Len(), smaller.Len()
	biggerMin, smallerMin := requiredItems(bigger), requiredItems(smaller)
	if smallerMax == 0 || smallerMax < biggerMin-1 {
		return false
	}
	minLength := min(biggerMin, smallerMin)
	differing := a.places[:0]
	a.places = nil
	defer func() { a.places = differing[:0] }()
	biggerHolds, smallerHolds := holding{holds: true}, holding{holds: true}
	for length := 1; length <= biggerMax; length++ {
		i := length - 1
		if i < smallerMax && !Equal(bigger.At(i).Value(), smaller.At(i).Value()) {
			differing = append(differing, i)
		}
		if length < minLength {
			continue
		}
		inBigger := length >= biggerMin
		inSmaller := length >= smallerMin && length <= smallerMax
		switch {
		case inBigger && inSmaller:
			if len(differing) > 1 && !a.holdValuesAt(bigger, smaller, differing, &biggerHolds) && !a.holdValuesAt(smaller, bigger, differing, &smallerHolds) {
				return false
			}
		case inBigger:
			if !a.holdValuesAt(bigger, smaller, differing, &biggerHolds) {
				return false
			}
		case !a.holdValuesAt(smaller, bigger, differing, &smallerHolds):
			return false
		}
	}
	return true
}

func (a *Arena) holdValuesAt(holder, held Type, positions []int, h *holding) bool {
	for h.holds && h.checked < len(positions) {
		i := positions[h.checked]
		h.checked++
		h.holds = a.holdsValue(holder.At(i).Value(), held.At(i).Value())
	}
	return h.holds
}

func (a *Arena) holdsValue(holder, held Type) bool {
	return a.contains(holder.id, held.id) && Equal(a.Union(holder, held), holder)
}

func (a *Arena) unionBesideEmpty(bigger, smaller Type) (Type, bool) {
	if bigger.IsList() || smaller.IsList() || smaller.Len() == 0 {
		return Type{}, false
	}
	index := a.indexItems(bigger)
	defer a.release(index)
	biggerRequired := requiredItems(bigger)
	smallerRequired, bothRequire, eitherRequires, biggerRequiredInSmaller := 0, 0, biggerRequired, 0
	for at := range smaller.Len() {
		item := smaller.At(at)
		match, ok := index.find(item.Key())
		if !ok || !Equal(match.Value(), item.Value()) {
			return Type{}, false
		}
		if !match.Optional() {
			biggerRequiredInSmaller++
		}
		if item.Optional() {
			continue
		}
		smallerRequired++
		if match.Optional() {
			eitherRequires++
		} else {
			bothRequire++
		}
	}
	biggerCount, smallerCount := bigger.Len(), smaller.Len()
	if biggerCount-bothRequire > keySetsCountedLimit {
		return Type{}, false
	}
	merged := keySets(biggerCount-bothRequire) - oneIf(bothRequire == 0)
	var shared uint64
	if biggerRequiredInSmaller == biggerRequired {
		shared = keySets(smallerCount - eitherRequires)
	}
	union := keySets(biggerCount-biggerRequired) + keySets(smallerCount-smallerRequired) - shared - oneIf(biggerRequired == 0 || smallerRequired == 0)
	if merged != union {
		return Type{}, false
	}
	return a.mergeShapes(bigger, smaller), true
}

func keySets(optional int) uint64 { return 1 << optional }

func oneIf(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

func requiredItems(shape Type) int {
	n := 0
	for at := range shape.Len() {
		if !shape.At(at).Optional() {
			n++
		}
	}
	return n
}

func (a *Arena) unionUnsealed(y, x Type) (Type, bool) {
	switch {
	case a.keysSupersetOf(x, y):
		return a.restOnly(a.mergeShapes(x, y)), true
	case a.keysSupersetOf(y, x):
		return a.restOnly(a.mergeShapes(y, x)), true
	}
	return Type{}, false
}

func (a *Arena) restOnly(shape Type) Type {
	if shape.Len() > 0 {
		return shape
	}
	key, value := a.restParams(shape)
	if shape.IsList() {
		return a.List(value, MaybeEmpty)
	}
	return a.Array(key, value, MaybeEmpty)
}

func (a *Arena) keysSupersetOf(this, other Type) bool {
	switch {
	case other.Len() == 0 && !other.Unsealed():
		return requiredItems(this) == 0
	case this.Unsealed() && other.Unsealed():
		return true
	}
	open, closed := this, other
	if other.Unsealed() {
		open, closed = other, this
	}
	return a.keysAndValuesSupersetOf(this, other) || a.restTakesRequired(open, closed)
}

func (a *Arena) restTakesRequired(open, closed Type) bool {
	for at := range closed.Len() {
		if item := closed.At(at); !item.Optional() && !a.restTakes(open, item.Key(), item.Value()) {
			return false
		}
	}
	return true
}

func (a *Arena) restTakes(shape, key, value Type) bool {
	if !shape.Unsealed() {
		return false
	}
	restKey, restValue := a.restParams(shape)
	return !a.disjoint(restKey, key) && !a.disjoint(restValue, value)
}

func (a *Arena) keysAndValuesSupersetOf(this, other Type) bool {
	if this.Len() < other.Len() {
		return false
	}
	if other.Len() == 0 {
		return this.Len() == 0
	}
	for at := range other.Len() {
		if _, ok := findItem(this, other.At(at).Key(), at); !ok {
			return false
		}
	}
	extraRequired := 0
	for at := range this.Len() {
		item := this.At(at)
		if _, ok := findItem(other, item.Key(), at); ok || item.Optional() {
			continue
		}
		if extraRequired++; extraRequired > 1 {
			return false
		}
	}
	failOnDifferent := this.Len() != other.Len() || this.Len() < 2
	for at := range other.Len() {
		item := other.At(at)
		match, _ := findItem(this, item.Key(), at)
		if !a.disjoint(item.Value(), match.Value()) {
			continue
		}
		if failOnDifferent {
			return false
		}
		failOnDifferent = true
	}
	return true
}

func (a *Arena) disjoint(x, y Type) bool {
	return a.normalizer().Intersect(a, x, y).Kind() == KindNever
}

type itemIndex struct {
	shape Type
	slots map[ID]keySlots
}

func (a *Arena) indexItems(shape Type) itemIndex {
	if shape.Len() <= indexedMerge || !a.ownsKeys(shape) {
		return itemIndex{shape: shape}
	}
	slots := a.keyIndex
	a.keyIndex = nil
	if slots == nil {
		slots = map[ID]keySlots{}
	}
	for at := range shape.Len() {
		if key := shape.At(at).Key().id; slots[key].y == 0 {
			slots[key] = keySlots{y: at + 1}
		}
	}
	return itemIndex{shape: shape, slots: slots}
}

func (a *Arena) release(index itemIndex) {
	if index.slots == nil {
		return
	}
	clear(index.slots)
	a.keyIndex = index.slots
}

func (index itemIndex) find(key Type) (Type, bool) {
	if index.slots == nil {
		return findItem(index.shape, key, 0)
	}
	at := index.slots[key.id].y
	if at == 0 || key.a != index.shape.a {
		return Type{}, false
	}
	return index.shape.At(at - 1), true
}
