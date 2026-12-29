package names

import (
	"bytes"
	"cmp"
	"slices"
	"strings"
	"sync"

	memory "github.com/stubbedev/memory-go"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/internal/intern"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
)

const (
	separator    = token.CharBackslash
	triviaStarts = string(rune(token.CharSpace)) + string(rune(token.CharTab)) + token.TextNewline + string(rune(token.CharCarriageReturn)) + string(rune(token.CharVerticalTab)) + string(rune(token.CharFormFeed)) + string(rune(token.CharSlash)) + string(rune(token.CharHash))
	bitsPerWord  = 64
	fieldEnd     = 0
)

var builtinConsts = set(token.TextTrue, token.TextFalse, token.TextNull)

var startsTrivia = func() (table [256]bool) {
	for i := range len(triviaStarts) {
		table[triviaStarts[i]] = true
	}
	return table
}()

func hasTrivia(text string) bool {
	for i := range len(text) {
		if startsTrivia[text[i]] {
			return true
		}
	}
	return false
}

func set(words ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(words))
	for _, w := range words {
		m[w] = struct{}{}
	}
	return m
}

type resolver struct {
	tree     *ast.File
	src      string
	version  token.Version
	scopes   scopes
	imports  []importAt
	scoped   view
	claimed  []uint64
	entries  []entry
	text     []byte
	interned intern.Set
	out      []byte
	key      []byte
	lent     Table
}

var resolvers = sync.Pool{New: func() any { return &resolver{interned: intern.New()} }}

// Resolve finds the full name of every class, function and constant that a file names or
// declares.
func Resolve(tree *ast.File, src string) *Table {
	return Update(nil, tree, src, nil)
}

// Inspect resolves the names of tree like Resolve and lends use the table,
// whose memory is reused once use returns: neither the table nor a name read
// from it may outlive the call.
func Inspect(tree *ast.File, src string, use func(*Table)) {
	r := resolvers.Get().(*resolver)
	defer r.release()
	r.resolve(nil, tree, src, nil)
	r.lent = Table{entries: r.entries, text: packed.Text(r.text), scopes: r.scopes, imports: r.imports, shapeLength: uint32(len(r.scoped.text))}
	use(&r.lent)
}

// Update resolves the names of a file that was edited, taking what lies in the reused parts
// from prev.
func Update(prev *Table, tree *ast.File, src string, reused []ast.Relocation) *Table {
	r := resolvers.Get().(*resolver)
	defer r.release()
	r.resolve(prev, tree, src, reused)
	return r.pack()
}

func (r *resolver) resolve(prev *Table, tree *ast.File, src string, reused []ast.Relocation) {
	r.tree, r.src, r.version = tree, src, tree.Version
	r.readScopes(tree.Program())
	if prev == nil || prev.shape() != r.scoped.text {
		reused = nil
	}
	r.scan(prev, reused)
	slices.SortFunc(r.entries, func(a, b entry) int { return cmp.Compare(a.id, b.id) })
}

func (r *resolver) pack() *Table {
	entries, scopes, imports := uint32(len(r.entries)), uint32(len(r.scopes)), uint32(len(r.imports))
	block := packed.Block(packed.Size[entry](entries) + packed.Size[scope](scopes) + packed.Size[importAt](imports) + len(r.text))
	at := copy(block, memory.BorrowBytes(r.entries))
	at += copy(block[at:], memory.BorrowBytes(r.scopes))
	at += copy(block[at:], memory.BorrowBytes(r.imports))
	copy(block[at:], r.text)
	t := &Table{shapeLength: uint32(len(r.scoped.text))}
	t.text = packed.Text(packed.Cut(&t.imports, packed.Cut(&t.scopes, packed.Cut(&t.entries, block, entries), scopes), imports))
	return t
}

func (r *resolver) release() {
	r.interned.Reset()
	r.tree, r.src, r.scoped, r.lent = nil, token.TextNone, view{}, Table{}
	r.scopes, r.imports, r.claimed, r.entries, r.text = r.scopes[:0], r.imports[:0], r.claimed[:0], r.entries[:0], r.text[:0]
	resolvers.Put(r)
}

func (r *resolver) readScopes(program ast.Program) {
	r.open(0, token.TextNone)
	for _, s := range program.Stmts().All() {
		r.topLevel(s)
	}
	r.closeScope()
	r.scoped = view{packed.Text(r.text), r.imports}
	for _, sc := range r.scopes {
		slices.SortStableFunc(r.imports[sc.imports.at:sc.imports.at+sc.imports.length], byKey(r.scoped.text))
	}
}

func (r *resolver) open(start uint32, namespace string) {
	if len(r.scopes) > 0 {
		r.closeScope()
	}
	at := len(r.text)
	r.text = append(append(r.text, namespace...), fieldEnd)
	r.scopes = append(r.scopes, scope{
		start: start, namespace: span{uint32(at), uint32(len(namespace))}, imports: span{at: uint32(len(r.imports))},
	})
}

func (r *resolver) closeScope() {
	sc := &r.scopes[len(r.scopes)-1]
	sc.imports.length = uint32(len(r.imports)) - sc.imports.at
}

func (r *resolver) topLevel(s ast.Stmt) {
	switch s.Kind() {
	case ast.KindNamespace:
		ns := ast.Narrow[ast.Namespace](s)
		name := token.TextNone
		if n := ns.Name(); !n.IsNil() {
			name = r.canonical(n.Span().Text(r.src))
		}
		r.open(ns.Span().Start, name)
		if !ns.Braced() {
			return
		}
		for _, inner := range ns.Stmts().All() {
			r.topLevel(inner)
		}
		r.open(ns.Span().End, token.TextNone)
	case ast.KindUse:
		r.use(ast.Narrow[ast.Use](s))
	}
}

func (r *resolver) use(u ast.Use) {
	prefix := token.TextNone
	if p := u.Prefix(); !p.IsNil() {
		prefix = lexer.TrimLeadingSeparator(r.canonical(p.Span().Text(r.src)))
	}
	for _, item := range u.Items().All() {
		if item.IsNil() || item.Name().IsNil() {
			continue
		}
		name := item.Name()
		sym := importSymbol(item.Token())
		r.out = r.out[:0]
		if prefix != token.TextNone {
			r.out = append(append(r.out, prefix...), separator)
		}
		r.out = append(r.out, lexer.TrimLeadingSeparator(r.canonical(name.Span().Text(r.src)))...)
		r.text = append(r.text, byte(sym))
		key := len(r.text)
		if a := item.Alias(); !a.IsNil() {
			r.text = appendKey(r.text, a.Span().Text(r.src), sym)
		} else {
			r.text = appendKey(r.text, r.out[bytes.LastIndexByte(r.out, separator)+1:], sym)
		}
		keyLength := len(r.text) - key
		r.text = append(r.text, fieldEnd)
		target := r.remember()
		r.text = append(r.text, fieldEnd)
		r.imports = append(r.imports, importAt{symbol: sym, key: span{uint32(key), uint32(keyLength)}, target: target, at: u.Span().End})
		r.record(name.ID(), sym, Import, false, target)
	}
}

func importSymbol(k token.Kind) Symbol {
	switch k {
	case token.Function:
		return Function
	case token.Const:
		return Constant
	}
	return Class
}

func (r *resolver) scan(prev *Table, reused []ast.Relocation) {
	n := r.tree.NumNodes()
	words := (n + bitsPerWord - 1) / bitsPerWord
	r.claimed = slices.Grow(r.claimed[:0], words)[:words]
	clear(r.claimed)
	next := len(reused) - 1
	for id := ast.NodeID(n - 1); id > 0; id-- {
		if next >= 0 && id < reused[next].To().End {
			r.relocate(prev, reused[next])
			id = reused[next].To().Start
			next--
			continue
		}
		r.node(r.tree.Node(id))
	}
}

func (r *resolver) relocate(prev *Table, moved ast.Relocation) {
	from := moved.From()
	start, _ := slices.BinarySearchFunc(prev.entries, from.Start, byID)
	end, _ := slices.BinarySearchFunc(prev.entries[start:], from.End, byID)
	for _, e := range slices.Backward(prev.entries[start : start+end]) {
		if e.role == Import {
			continue
		}
		r.add(moved.ID(e.id), e.symbol, e.role, e.fallback, resolution{tail: prev.text[e.at : e.at+e.length]})
	}
}

func (r *resolver) claim(e ast.Expr, sym Symbol) {
	fetch, ok := ast.As[ast.ConstFetch](e)
	if !ok || sym == Class && e.Parenthesized() {
		return
	}
	r.claimed[fetch.ID()/bitsPerWord] |= 1 << (fetch.ID() % bitsPerWord)
	r.reference(fetch.Name(), sym)
}

func (r *resolver) isClaimed(id ast.NodeID) bool {
	return r.claimed[id/bitsPerWord]&(1<<(id%bitsPerWord)) != 0
}

func (r *resolver) classes(names ast.Nodes[ast.Name]) {
	for _, name := range names.All() {
		r.reference(name, Class)
	}
}

func (r *resolver) node(n ast.Node) {
	switch n.Kind() {
	case ast.KindCall:
		r.claim(ast.Narrow[ast.Call](n).Callee(), Function)
	case ast.KindNew:
		r.claim(ast.Narrow[ast.New](n).Class(), Class)
	case ast.KindStaticCall:
		r.claim(ast.Narrow[ast.StaticCall](n).Class(), Class)
	case ast.KindClassConstFetch:
		r.claim(ast.Narrow[ast.ClassConstFetch](n).Class(), Class)
	case ast.KindStaticPropertyFetch:
		r.claim(ast.Narrow[ast.StaticPropertyFetch](n).Class(), Class)
	case ast.KindInstanceOf:
		r.claim(ast.Narrow[ast.InstanceOf](n).Class(), Class)
	case ast.KindConstFetch:
		if !r.isClaimed(n.ID()) {
			r.reference(ast.Narrow[ast.ConstFetch](n).Name(), Constant)
		}
	case ast.KindNamedType:
		r.typeName(ast.Narrow[ast.NamedType](n).Name())
	case ast.KindAttribute:
		r.reference(ast.Narrow[ast.Attribute](n).Name(), Class)
	case ast.KindCatch:
		r.classes(ast.Narrow[ast.Catch](n).Types())
	case ast.KindTraitUse:
		r.classes(ast.Narrow[ast.TraitUse](n).Traits())
	case ast.KindTraitAdaptation:
		a := ast.Narrow[ast.TraitAdaptation](n)
		r.reference(a.Trait(), Class)
		r.classes(a.InsteadOf())
	case ast.KindClassDecl:
		c := ast.Narrow[ast.ClassDecl](n)
		r.declare(c.Name(), Class)
		r.reference(c.Extends(), Class)
		r.classes(c.Implements())
	case ast.KindInterfaceDecl:
		i := ast.Narrow[ast.InterfaceDecl](n)
		r.declare(i.Name(), Class)
		r.classes(i.Extends())
	case ast.KindEnumDecl:
		e := ast.Narrow[ast.EnumDecl](n)
		r.declare(e.Name(), Class)
		r.classes(e.Implements())
	case ast.KindTraitDecl:
		r.declare(ast.Narrow[ast.TraitDecl](n).Name(), Class)
	case ast.KindFunctionDecl:
		r.declare(ast.Narrow[ast.FunctionDecl](n).Name(), Function)
	case ast.KindConst:
		for _, item := range ast.Narrow[ast.Const](n).Items().All() {
			if !item.IsNil() {
				r.declare(item.Name(), Constant)
			}
		}
	}
}

func (r *resolver) declare(id ast.Identifier, sym Symbol) {
	if id.IsNil() {
		return
	}
	span := id.Span()
	r.add(id.ID(), sym, Declaration, false, r.scoped.qualify(r.scopes.at(span.Start), span.Text(r.src)))
}

func isQualified(k token.Kind) bool {
	return k == token.NameQualified || k == token.NameFullyQualified || k == token.NameRelative
}

func (r *resolver) typeName(name ast.Name) {
	if name.IsNil() || name.Token() != token.Identifier && !isQualified(name.Token()) {
		return
	}
	text := r.canonical(name.Span().Text(r.src))
	if name.Token() == token.Identifier && (token.IsClassFetchWord(text) || token.IsBuiltinType(text, r.version)) {
		return
	}
	r.resolveText(name, text, Class)
}

func (r *resolver) reference(name ast.Name, sym Symbol) {
	if name.IsNil() || name.Token() != token.Identifier && !isQualified(name.Token()) {
		return
	}
	text := r.canonical(name.Span().Text(r.src))
	if name.Token() == token.Identifier {
		switch {
		case sym == Class && token.IsClassFetchWord(text):
			return
		case sym == Constant && r.isOneOf(text, builtinConsts):
			return
		}
	}
	r.resolveText(name, text, sym)
}

func (r *resolver) resolveText(name ast.Name, text string, sym Symbol) {
	ref := reference{text: text, form: name.Token(), sym: sym, at: name.Span().Start}
	res, fallback := r.scoped.resolve(r.scopes.at(ref.at), ref)
	r.add(name.ID(), sym, Reference, fallback, res)
}

func (r *resolver) isOneOf(text string, words map[string]struct{}) bool {
	_, ok := words[string(r.aliasKey(text, Class))]
	return ok
}

func (r *resolver) add(id ast.NodeID, sym Symbol, role Role, fallback bool, res resolution) {
	start := len(r.text)
	r.text = res.appendTo(packed.Reserve(r.text, len(res.head)+1+len(res.tail)))
	length := uint32(len(r.text) - start)
	if length == 0 {
		return
	}
	var at uint32
	r.text, at = r.interned.Dedupe(r.text, start)
	r.record(id, sym, role, fallback, span{at, length})
}

func (r *resolver) aliasKey(alias string, sym Symbol) []byte {
	r.key = appendKey(r.key[:0], alias, sym)
	return r.key
}

func (r *resolver) remember() span {
	at := len(r.text)
	r.text = append(r.text, r.out...)
	r.interned.Keep(r.text, at)
	return span{uint32(at), uint32(len(r.out))}
}

func (r *resolver) record(id ast.NodeID, sym Symbol, role Role, fallback bool, name span) {
	r.entries = append(packed.Reserve(r.entries, 1), entry{id: id, at: name.at, length: name.length, symbol: sym, role: role, fallback: fallback})
}

func (r *resolver) canonical(text string) string {
	if !hasTrivia(text) {
		return text
	}
	var b strings.Builder
	for _, t := range lexer.Significant(lexer.LexCode(text, r.version)) {
		b.WriteString(t.Text(text))
	}
	return b.String()
}
