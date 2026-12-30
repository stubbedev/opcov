package pcre

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

// Text is what is known of the text that a part of a pattern matches.
type Text struct {
	Null     bool
	Literals []string
	Constant bool
	NonEmpty bool
	NonFalsy bool
	Numeric  bool
}

type Group struct {
	Index int
	Name  string
	Texts []Text

	alternation    int
	branch         int
	optionalQuant  bool
	parent         int
	resetsCounter  bool
	forcedRequired bool
	forcedBranch   bool
}

// ResetsCounter tells that the group is in a (?|...), whose branches number their groups
// alike.
func (g Group) ResetsCounter() bool { return g.resetsCounter }

// Alternation is the number of the alternation that the group is a branch of or in one, for
// Pattern.Alternation, and negative when there is none.
func (g Group) Alternation() int { return g.alternation }

type container struct {
	alternation   int
	optionalQuant bool
	parent        int
	capture       int
	reset         bool
}

type Alternation struct {
	Branches int
	repeated bool
	groups   [][]int
}

// Pattern is what is known of the groups of a regular expression.
type Pattern struct {
	Groups       []Group
	Subject      Text
	containers   []container
	alternations []Alternation
}

const (
	none             = -1
	literalsLimit    = 100
	alternativeLimit = 1024
	repeatedLimit    = 1024
	leastWalked      = 1 << 12
	walkedPerNode    = 16
)

// Parse reads the capturing groups of a pattern and what they match. It gives ErrUnsupported
// for syntax that the package does not know.
func Parse(pattern string) (*Pattern, error) {
	body, modifiers, err := Split(pattern)
	if err != nil {
		return nil, err
	}
	if strings.IndexByte(modifiers, modifierDupNames) >= 0 {
		return nil, ErrUnsupported
	}
	p := newParser(body, modifiers)
	defer p.release()
	root, err := p.pattern()
	if err != nil {
		return nil, err
	}
	w := walker{nodes: p.nodes, extended: p.extended, caseless: strings.IndexByte(modifiers, modifierCaseless) >= 0}
	out := &Pattern{}
	w.groups(out, root, frame{alternation: none, parent: none}, strings.IndexByte(modifiers, modifierNamedOnly) >= 0)
	whole := w.walk(root, false, walk{constant: true})
	if !whole.mightBeEmptyLiteral() && !w.contains(root, tokenMatchReset) {
		out.Subject = Text{NonFalsy: whole.nonFalsy == yes, NonEmpty: whole.nonEmpty == yes || whole.nonFalsy == yes}
	}
	return out, nil
}

type tri int8

const (
	no tri = iota - 1
	maybe
	yes
)

func (t tri) and(o tri) tri { return min(t, o) }
func (t tri) or(o tri) tri  { return max(t, o) }

type walk struct {
	optional bool
	literals []string
	constant bool
	nonEmpty tri
	nonFalsy tri
	numeric  tri
}

func (r walk) mightBeEmptyLiteral() bool {
	return r.constant && slices.Contains(r.literals, token.TextNone)
}

func (r walk) withLiterals(l []string, constant bool) walk {
	if len(l) > alternativeLimit {
		l, constant = nil, false
	}
	r.literals, r.constant = l, constant
	return r
}

func (r walk) unknown() walk {
	r = r.withLiterals(nil, false)
	r.numeric = no
	return r
}

type walker struct {
	nodes    []node
	extended bool
	caseless bool
	walked   int
}

type frame struct {
	alternation int
	branch      int
	optional    bool
	parent      int
	repeated    bool
}

func (w *walker) contains(n int, kind tokenKind) bool {
	nd := w.nodes[n]
	if nd.kind == kindToken && nd.token == kind {
		return true
	}
	for _, c := range nd.children {
		if w.contains(c, kind) {
			return true
		}
	}
	return false
}

func (w *walker) groups(out *Pattern, n int, f frame, namedOnly bool) {
	nd := w.nodes[n]
	switch nd.kind {
	case kindCapturing, kindNamed:
		index := len(out.Groups) + 1
		parentReset := f.parent != none && out.containers[f.parent].reset
		g := Group{
			Index: index, Name: nd.value, alternation: f.alternation, branch: f.branch, optionalQuant: f.optional,
			parent: f.parent, resetsCounter: parentReset,
			Texts: w.groupTexts(n, !w.caseless && !f.repeated && !parentReset),
		}
		out.containers = append(out.containers, container{alternation: f.alternation, optionalQuant: f.optional, parent: f.parent, capture: len(out.Groups)})
		f.parent = len(out.containers) - 1
		if !namedOnly || nd.kind == kindNamed {
			if f.alternation != none {
				out.alternations[f.alternation].groups[f.branch] = append(out.alternations[f.alternation].groups[f.branch], len(out.Groups))
			}
			out.Groups = append(out.Groups, g)
		} else {
			out.containers[f.parent].capture = none
		}
	case kindNonCapturing, kindReset, kindNegatedAssertion, kindCondition:
		optional := f.optional || nd.kind == kindNegatedAssertion || nd.kind == kindCondition
		out.containers = append(out.containers, container{alternation: f.alternation, optionalQuant: optional, parent: f.parent, capture: none, reset: nd.kind == kindReset})
		f.parent = len(out.containers) - 1
	}
	f.optional = false
	if nd.kind == kindQuantified {
		f.optional = nd.min == 0
		f.repeated = f.repeated || nd.max == unbounded || nd.max > 1
	}
	if nd.kind == kindAlternation {
		out.alternations = append(out.alternations, Alternation{Branches: len(nd.children), repeated: f.repeated, groups: make([][]int, len(nd.children))})
		f.alternation = len(out.alternations) - 1
		for i, c := range nd.children {
			f.branch = i
			w.groups(out, c, f, namedOnly)
		}
		return
	}
	for _, c := range nd.children {
		w.groups(out, c, f, namedOnly)
	}
}

func (w *walker) groupTexts(n int, constants bool) []Text {
	nd := w.nodes[n]
	if content := w.nodes[nd.children[0]]; content.kind == kindAlternation {
		var out []Text
		for _, branch := range content.children {
			out = append(out, w.text(branch, constants)...)
		}
		return out
	}
	return w.text(n, constants)
}

func (w *walker) text(n int, constants bool) []Text {
	r := w.walk(n, false, walk{constant: true})
	if constants && r.constant && len(r.literals) > 0 {
		out := make([]Text, len(r.literals))
		for i, l := range r.literals {
			out[i] = Text{Literals: []string{l}, Constant: true}
		}
		return out
	}
	switch {
	case r.numeric == yes && r.nonFalsy == yes:
		return []Text{{Numeric: true, NonEmpty: true, NonFalsy: true}}
	case r.numeric == yes && r.nonEmpty != yes:
		return []Text{{Constant: true, Literals: []string{token.TextNone}}, {Numeric: true, NonEmpty: true}}
	case r.numeric == yes:
		return []Text{{Numeric: true, NonEmpty: true}}
	case r.nonFalsy == yes:
		return []Text{{NonEmpty: true, NonFalsy: true}}
	case r.nonEmpty == yes:
		return []Text{{NonEmpty: true}}
	}
	return []Text{{}}
}

func (w *walker) walk(n int, inClass bool, r walk) walk {
	nd := w.nodes[n]
	if w.walked++; w.walked > leastWalked+walkedPerNode*len(w.nodes) {
		return r.unknown()
	}
	switch nd.kind {
	case kindAssertion, kindNegatedAssertion:
		return r
	case kindCondition:
		return r.unknown()
	case kindConcat:
		if !r.optional && len(nd.children) > 0 {
			meaningful := 0
			for _, c := range nd.children {
				nonFalsy := false
				if w.maybeEmpty(c, &nonFalsy) {
					continue
				}
				meaningful++
				if nonFalsy {
					r.nonFalsy = yes
					break
				}
			}
			if meaningful > 0 {
				r.nonEmpty = yes
				if meaningful > 1 {
					r.nonFalsy = yes
				}
			}
		}
	case kindQuantified:
		if nd.min == 0 {
			r.optional = true
		}
		atomNonFalsy := false
		if !r.optional && !w.maybeEmpty(nd.children[0], &atomNonFalsy) {
			if nd.min >= 1 {
				r.nonEmpty = yes
			}
			if nd.min >= 2 {
				r.nonFalsy = yes
			}
		}
		quantified, ok := w.quantifiedLiterals(nd, inClass, r)
		for _, c := range nd.children {
			r = w.walk(c, inClass, r)
		}
		return r.withLiterals(quantified, ok)
	case kindClass:
		if r.constant {
			inClass = true
			var next []string
			for _, c := range nd.children {
				old, oldConstant := r.literals, r.constant
				w.literal(c, &old, &oldConstant, true, true)
				if oldConstant {
					next = append(next, old...)
				}
			}
			r = r.withLiterals(next, true)
		}
	case kindToken:
		literals, constant := r.literals, r.constant
		value, ok := w.literal(n, &literals, &constant, !inClass, false)
		r = r.withLiterals(literals, constant)
		if nd.token == tokenBackreference {
			r.numeric = no
		}
		if ok {
			switch {
			case !allDigits(value):
				r.numeric = no
			case r.numeric == maybe:
				r.numeric = yes
			}
			if !r.optional && value != token.TextNone {
				r.nonEmpty = yes
			}
		}
	case kindCapturing, kindNamed, kindAlternation:
	default:
		r = r.withLiterals(nil, false)
	}
	if nd.kind == kindAlternation {
		return w.alternative(nd, inClass, r)
	}
	if nd.kind == kindNegatedClass {
		r.numeric = no
	}
	for _, c := range nd.children {
		r = w.walk(c, inClass, r)
	}
	return r
}

func (w *walker) alternative(nd node, inClass bool, r walk) walk {
	if len(nd.children) == 0 {
		return r
	}
	prefix, prefixConstant := r.literals, r.constant
	var next []string
	nextConstant := true
	nonEmpty, nonFalsy, numeric := yes, yes, yes
	for _, c := range nd.children {
		child := r.withLiterals(nil, true)
		child.nonEmpty, child.nonFalsy, child.numeric = maybe, maybe, maybe
		child = w.walk(c, inClass, child)
		nonEmpty, nonFalsy, numeric = nonEmpty.and(child.nonEmpty), nonFalsy.and(child.nonFalsy), numeric.and(child.numeric)
		if !nextConstant {
			continue
		}
		if !prefixConstant || !child.constant || len(child.literals) == 0 {
			next, nextConstant = nil, false
			continue
		}
		if next = combine(next, prefix, child.literals); len(next) > alternativeLimit {
			next, nextConstant = nil, false
		}
	}
	r = r.withLiterals(next, nextConstant)
	r.nonEmpty, r.nonFalsy, r.numeric = r.nonEmpty.or(nonEmpty), r.nonFalsy.or(nonFalsy), r.numeric.and(numeric)
	return r
}

func combine(into, prefixes, suffixes []string) []string {
	for _, s := range suffixes {
		if len(prefixes) == 0 {
			into = append(into, s)
			continue
		}
		for _, p := range prefixes {
			into = append(into, p+s)
		}
	}
	return into
}

func allDigits(s string) bool {
	if s == token.TextNone {
		return false
	}
	for i := range len(s) {
		if !token.IsDigit(s[i]) {
			return false
		}
	}
	return true
}

func (w *walker) quantifiedLiterals(nd node, inClass bool, r walk) ([]string, bool) {
	if !r.constant || nd.max == unbounded {
		return nil, false
	}
	atom := r.withLiterals(nil, true)
	atom.optional = false
	atom = w.walk(nd.children[0], inClass, atom)
	if !atom.constant {
		return nil, false
	}
	repeated, ok := repeat(atom.literals, nd.min, nd.max)
	if !ok {
		return nil, false
	}
	out := combine(nil, r.literals, repeated)
	if len(out) > literalsLimit {
		return nil, false
	}
	return out, true
}

func repeat(literals []string, low, high int) ([]string, bool) {
	var collected []string
	seen := map[string]bool{}
	collect := func(s string) {
		if !seen[s] {
			seen[s] = true
			collected = append(collected, s)
		}
	}
	if low == 0 {
		collect(token.TextNone)
	}
	current, from := []string{token.TextNone}, 1
	if len(literals) == 1 && low > from {
		if len(literals[0])*low > repeatedLimit {
			return nil, false
		}
		current, from = []string{strings.Repeat(literals[0], low-1)}, low
	}
	for k := from; k <= high; k++ {
		var next []string
		for _, prefix := range current {
			for _, l := range literals {
				if len(prefix)+len(l) > repeatedLimit {
					return nil, false
				}
				next = append(next, prefix+l)
			}
			if len(next) > literalsLimit {
				return nil, false
			}
		}
		current = next
		if k < low {
			continue
		}
		for _, v := range current {
			collect(v)
		}
		if len(collected) > literalsLimit {
			return nil, false
		}
	}
	return collected, true
}

func (w *walker) maybeEmpty(n int, nonFalsy *bool) bool {
	nd := w.nodes[n]
	switch nd.kind {
	case kindAssertion, kindNegatedAssertion, kindCondition:
		return true
	case kindQuantified:
		if nd.min > 0 {
			atomNonFalsy := false
			return w.maybeEmpty(nd.children[0], &atomNonFalsy)
		}
		return true
	}
	var literals []string
	constant := false
	if value, ok := w.literal(n, &literals, &constant, false, false); ok {
		if value != token.TextNone && !w.mayBeZero(n, false) {
			*nonFalsy = true
		}
		return value == token.TextNone
	}
	if nd.kind == kindClass || nd.kind == kindNegatedClass {
		if !w.mayBeZero(n, false) {
			*nonFalsy = true
		}
		return false
	}
	if nd.kind == kindAlternation {
		empty, allNonFalsy := false, true
		for _, c := range nd.children {
			childNonFalsy := false
			if w.maybeEmpty(c, &childNonFalsy) {
				empty = true
			}
			allNonFalsy = allNonFalsy && childNonFalsy
		}
		if allNonFalsy {
			*nonFalsy = true
		}
		return empty
	}
	for _, c := range nd.children {
		if !w.maybeEmpty(c, nonFalsy) {
			return false
		}
	}
	return true
}

func (w *walker) mayBeZero(n int, inClass bool) bool {
	nd := w.nodes[n]
	switch nd.kind {
	case kindClass:
		return slices.ContainsFunc(nd.children, func(c int) bool { return w.mayBeZero(c, true) })
	case kindNegatedClass:
		return !slices.ContainsFunc(nd.children, w.takesZero)
	case kindRange:
		low, high := w.nodes[nd.children[0]], w.nodes[nd.children[1]]
		return low.token != tokenLiteral || high.token != tokenLiteral || low.value <= digitText && digitText <= high.value
	case kindToken:
		switch nd.token {
		case tokenLiteral:
			return nd.value == digitText || nd.value == anyChar && !nd.escaped && !inClass
		case tokenCharacter:
			return strings.IndexByte(characterEscapes, nd.value[1]) < 0
		case tokenCharType:
			return strings.IndexByte(typesWithoutDigits, nd.value[1]) < 0
		case tokenPosix:
			return !strings.Contains(posixWithoutDigits, nd.value)
		}
	}
	return true
}

func (w *walker) takesZero(n int) bool {
	nd := w.nodes[n]
	return nd.kind == kindToken && (nd.token == tokenLiteral && nd.value == digitText || nd.token == tokenCharType && (nd.value == digitEscape || nd.value == wordEscape)) ||
		nd.kind == kindRange && w.mayBeZero(n, true) && w.nodes[nd.children[0]].token == tokenLiteral && w.nodes[nd.children[1]].token == tokenLiteral
}

const (
	posixDigit  = "[:digit:]"
	posixBlank  = "[:blank:]"
	posixCntrl  = "[:cntrl:]"
	posixSpace  = "[:space:]"
	posixPunct  = "[:punct:]"
	posixAlpha  = "[:alpha:]"
	posixAlnum  = "[:alnum:]"
	posixUpper  = "[:upper:]"
	posixLower  = "[:lower:]"
	posixWord   = "[:word:]"
	posixASCII  = "[:ascii:]"
	posixPrint  = "[:print:]"
	posixXdigit = "[:xdigit:]"
	posixGraph  = "[:graph:]"
	posixWords  = posixAlpha + posixAlnum + posixUpper + posixLower + posixWord + posixASCII + posixPrint + posixXdigit + posixGraph
	letterText  = "a"
	blankText   = " \t"
	cntrlText   = "\x00\x1F"
	spaceText   = " \t\r\n\v\f"
	punctText   = "!\"#$%&'()*+,\\-./:;<=>?@[\\]^_`{|}~"
	digitEscape = "\\d"
	wordEscape  = "\\w"

	typesWithoutDigits = "DWshvR"
	posixWithoutDigits = posixAlpha + posixUpper + posixLower + posixBlank + posixCntrl + posixSpace + posixPunct
	anyChar            = "."
)

func (w *walker) literal(n int, literals *[]string, constant *bool, appendLiterals, inClass bool) (string, bool) {
	nd := w.nodes[n]
	if nd.kind != kindToken {
		return token.TextNone, false
	}
	switch nd.token {
	case tokenLiteral:
		if w.extended && strings.TrimSpace(nd.value) == token.TextNone && nd.value != token.TextNone && !nd.escaped {
			return token.TextNone, false
		}
		if appendLiterals && *constant {
			if nd.value == anyChar && !nd.escaped && !inClass {
				*literals, *constant = nil, false
			} else if len(*literals) == 0 {
				*literals = []string{nd.value}
			} else {
				next := make([]string, len(*literals))
				for i, l := range *literals {
					next[i] = l + nd.value
				}
				*literals = next
			}
		}
		return nd.value, true
	}
	*literals, *constant = nil, false
	switch nd.token {
	case tokenCharacter:
		return nd.value, true
	case tokenCharType:
		if nd.value == digitEscape {
			return digitText, true
		}
		return nd.value, true
	case tokenPosix:
		switch {
		case nd.value == posixDigit:
			return digitText, true
		case strings.Contains(posixWords, nd.value):
			return letterText, true
		case nd.value == posixBlank:
			return blankText, true
		case nd.value == posixCntrl:
			return cntrlText, true
		case nd.value == posixSpace:
			return spaceText, true
		case nd.value == posixPunct:
			return punctText, true
		}
	case tokenAnchor, tokenMatchReset:
		return token.TextNone, true
	}
	return token.TextNone, false
}

// Optional tells whether the pattern can match without the group. Groups are counted from 0
// here and in all methods, which is one less than in PHP.
func (p *Pattern) Optional(g int) bool {
	group := p.Groups[g]
	switch {
	case group.forcedRequired:
		return false
	case group.forcedBranch:
		return p.optionalInBranch(group)
	}
	return group.alternation != none || group.optionalQuant || p.containerOptional(group.parent)
}

func (p *Pattern) containerOptional(c int) bool {
	for ; c != none; c = p.containers[c].parent {
		k := p.containers[c]
		if k.capture != none && p.Groups[k.capture].forcedRequired {
			return false
		}
		if k.alternation != none || k.optionalQuant {
			return true
		}
	}
	return false
}

func (p *Pattern) optionalInBranch(g Group) bool {
	if g.optionalQuant {
		return true
	}
	for c := g.parent; c != none && p.containers[c].alternation == g.alternation; c = p.containers[c].parent {
		if p.containers[c].optionalQuant {
			return true
		}
	}
	return false
}

func (p *Pattern) topLevel(g int) bool {
	for c := p.Groups[g].parent; c != none; c = p.containers[c].parent {
		if p.containers[c].capture != none {
			return false
		}
	}
	return true
}

// CapturedIn tells whether the group is within one of the groups outer.
func (p *Pattern) CapturedIn(g int, outer []int) bool {
	for c := p.Groups[g].parent; c != none; c = p.containers[c].parent {
		if k := p.containers[c].capture; k != none && slices.Contains(outer, k) {
			return true
		}
	}
	return false
}

// TrailingOptionals counts the optional groups at the end, which preg_match() leaves out of
// $matches when they do not match. Those that are removed do not count.
func (p *Pattern) TrailingOptionals(removed []int) int {
	n := 0
	for i := range slices.Backward(p.Groups) {
		switch {
		case slices.Contains(removed, i):
		case !p.Optional(i):
			return n
		default:
			n++
		}
	}
	return n
}

// OnlyOptionalTopLevelGroup gives the only group that is not within another one, if it is
// optional.
func (p *Pattern) OnlyOptionalTopLevelGroup() (int, bool) {
	found := none
	for i := range p.Groups {
		if !p.topLevel(i) {
			continue
		}
		if !p.Optional(i) || found != none {
			return none, false
		}
		found = i
	}
	return found, found != none
}

// OnlyTopLevelAlternation gives the alternation that all groups are in which are not within
// another group, if there is one and it is not repeated.
func (p *Pattern) OnlyTopLevelAlternation() (int, bool) {
	found := none
	for i, g := range p.Groups {
		if !p.topLevel(i) {
			continue
		}
		if g.alternation == none || p.alternations[g.alternation].repeated {
			return none, false
		}
		if found == none {
			found = g.alternation
		} else if found != g.alternation {
			return none, false
		}
	}
	return found, found != none
}

func (p *Pattern) Alternation(a int) Alternation { return p.alternations[a] }

// Combinations counts the branches that have groups.
func (a Alternation) Combinations() int {
	n := 0
	for _, g := range a.groups {
		if len(g) > 0 {
			n++
		}
	}
	return n
}

// Branch gives the groups of a branch.
func (a Alternation) Branch(i int) []int { return a.groups[i] }

// ResetsCounter tells whether Group.ResetsCounter holds for any group.
func (p *Pattern) ResetsCounter() bool {
	for _, g := range p.Groups {
		if g.resetsCounter {
			return true
		}
	}
	return false
}

// DuplicateNames tells whether two groups have the same name.
func (p *Pattern) DuplicateNames() bool {
	seen := map[string]bool{}
	for _, g := range p.Groups {
		if g.Name == token.TextNone {
			continue
		}
		if seen[g.Name] {
			return true
		}
		seen[g.Name] = true
	}
	return false
}

// WithRequired gives the pattern as it is when the group matched. What the group is in then
// makes none of those within it optional.
func (p *Pattern) WithRequired(g int) *Pattern {
	out := p.clone()
	out.Groups[g].forcedRequired = true
	return out
}

// WithBranchMatched gives the pattern as it is when the branch matched that the group is in.
// The group is optional only if it is so within the branch.
func (p *Pattern) WithBranchMatched(g int) *Pattern {
	out := p.clone()
	out.Groups[g].forcedBranch = true
	return out
}

// WithUnmatched gives the pattern as it is when the group did not match and its item is
// there all the same, with the text.
func (p *Pattern) WithUnmatched(g int, text Text) *Pattern {
	out := p.clone()
	out.Groups[g].forcedRequired = true
	out.Groups[g].Texts = []Text{text}
	return out
}

// InOptionalAlternation tells whether the alternation that the group is in may be left out
// as a whole.
func (p *Pattern) InOptionalAlternation(g int) bool {
	group := p.Groups[g]
	if group.alternation == none {
		return false
	}
	c := group.parent
	for ; c != none && p.containers[c].alternation == group.alternation; c = p.containers[c].parent {
		if p.containers[c].capture != none {
			return false
		}
	}
	return c != none && p.containerOptional(c)
}

func (p *Pattern) clone() *Pattern {
	out := *p
	out.Groups = append([]Group(nil), p.Groups...)
	return &out
}
