package codex

import (
	"cmp"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"sync"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/internal/embedphp"
	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	coreStubs       = "stubs/core.php"
	coreDir         = "stubs/core"
	acceptedStubs   = "stubs/accepted.php"
	deprecatedStubs = "stubs/deprecated.php"
	nullByteStubs   = "stubs/nullbytes.php"
	functionsDir    = "stubs/functions"
	AddedStubs      = "added"
	stubsPattern    = "*.php.gz"
	corePattern     = "*.php"
	errBuiltins     = "scanning the embedded PHP %s %s: %v"
	errDeprecation  = "%s: the deprecation of %s: %v"
)

//go:embed stubs
var stubs embed.FS

var builtinFiles = func() (files [token.Latest + 1]func() *File) {
	for v := range files {
		files[v] = sync.OnceValue(func() *File { return scanBuiltins(token.Version(v)) })
	}
	return files
}()

// Builtins gives the declarations of PHP itself in a version.
func Builtins(v token.Version) *File { return builtinFiles[v]() }

// EncodeBuiltins writes the scanned builtins of a version for DecodeBuiltins.
func EncodeBuiltins(w io.Writer, v token.Version) error {
	return Builtins(v).Encode(w, lexer.Stamp{})
}

// DecodeBuiltins reads what EncodeBuiltins wrote, under the terms of
// DecodeBorrowed. Bytes another build of this module wrote are ErrStale.
func DecodeBuiltins(data []byte, v token.Version) (*File, error) {
	return DecodeBorrowed(data, builtins.Path, lexer.Stamp{}, v, lexer.ModeFile)
}

type base struct {
	classes, functions, constants, members, params, issues int
	classOrder, functionOrder                              []byName
}

type byName struct {
	name text
	at   uint32
}

type callable struct{ class, name string }

func scanCallables(stub string, found func(callable, Member)) {
	s := scanners.Get().(*scanner)
	defer s.release()
	s.path = stub
	s.scanStub(token.Latest, stub)
	f := s.finish(token.Latest, lexer.ModeFile)
	for fn := range f.Functions() {
		found(callable{name: fn.Name()}, fn)
	}
	for class := range f.Classes() {
		for method := range class.members() {
			found(callable{class.Name(), method.Name()}, method)
		}
	}
}

var (
	accepting         = sync.OnceValue(func() map[callable]Member { return declaredIn(acceptedStubs) })
	handlingNullBytes = sync.OnceValue(func() map[callable]Member { return declaredIn(nullByteStubs) })
)

func declaredIn(stub string) map[callable]Member {
	found := map[callable]Member{}
	scanCallables(stub, func(c callable, m Member) { found[c] = m })
	return found
}

// Accepting declares the builtin function, or the method when class is not
// empty, with only the doc types of the parameters PHP rejects other values for
// and with what it raises then: a ValueError unless @throws names other classes,
// and a warning where that is ErrorException. A parameter with a native
// type has to be given. Without any such parameter the arguments do not show
// whether it raises.
func Accepting(class, name string) (Member, bool) {
	m, ok := accepting()[callable{class, name}]
	return m, ok
}

func NullBytes(class, name string) (Member, bool) {
	m, ok := handlingNullBytes()[callable{class, name}]
	return m, ok
}

// DeprecatedCall is a way to call a function of PHP that is deprecated Since a version, where
// Takes is the signature of it.
type DeprecatedCall struct {
	Written string
	Since   token.Version
	Takes   Member
}

var deprecated = sync.OnceValue(func() map[callable][]DeprecatedCall {
	found := map[callable][]DeprecatedCall{}
	scanCallables(deprecatedStubs, func(c callable, m Member) {
		for attr := range m.Attributes() {
			found[c] = append(found[c], deprecatedCall(attr, m))
		}
	})
	return found
})

func deprecatedCall(attr Attribute, m Member) DeprecatedCall {
	d := DeprecatedCall{Takes: m}
	for item := range attr.Args().Elems() {
		text, _ := item.Value().StringValue()
		if key, _ := item.Key().StringValue(); key != token.TextSince {
			d.Written = text
			continue
		}
		since, err := token.ParseVersion(text)
		if err != nil {
			panic(fmt.Sprintf(errDeprecation, deprecatedStubs, m.Name(), err))
		}
		d.Since = since
	}
	return d
}

// DeprecatedCalls gives the ways to call a function of PHP that are deprecated.
func DeprecatedCalls(class, name string) []DeprecatedCall {
	return deprecated()[callable{class, name}]
}

func scanBuiltins(v token.Version) *File {
	s := scanners.Get().(*scanner)
	defer s.release()
	var mode lexer.Mode
	s.path, s.version = builtins.Path, v
	builtins.Inspect(v, func(t *ast.File, src string, resolved *names.Table) {
		s.open(src, resolved, builtins.Table(v))
		mode = t.Mode
		ast.Walk(t.Program(), s.visit)
	})
	s.defines = s.defines[:0]
	s.markBase()
	s.scanStubs(v, token.TextNone)
	s.overlay(documenting)
	s.scanStubs(v, AddedStubs)
	s.overlay(adding)
	s.redeclare()
	s.scanStub(v, coreStubs)
	for _, name := range stubFiles(v, coreDir, corePattern) {
		s.scanStub(v, name)
	}
	s.overlay(stating)
	s.redeclare()
	return s.finish(v, mode)
}

func (s *scanner) scanStub(v token.Version, name string) {
	src, err := stubs.ReadFile(name)
	if err != nil {
		panic(fmt.Sprintf(errBuiltins, v, name, err))
	}
	s.scanSource(v, name, string(src))
}

func (s *scanner) scanStubs(v token.Version, dir string) {
	src, err := embedphp.Read(stubs, stubFiles(v, functionsDir, path.Join(dir, stubsPattern))...)
	if err != nil {
		panic(fmt.Sprintf(errBuiltins, v, path.Join(functionsDir, dir), err))
	}
	s.scanSource(v, functionsDir, src)
}

// stubFiles names the files that match a pattern in the directories of the version ranges
// a version is in.
func stubFiles(v token.Version, dir, pattern string) []string {
	var files []string
	for _, versions := range rangesOver(v) {
		pattern := path.Join(dir, versions.Dir(), pattern)
		matched, err := fs.Glob(stubs, pattern)
		if err != nil {
			panic(fmt.Sprintf(errBuiltins, v, pattern, err))
		}
		files = append(files, matched...)
	}
	return files
}

func (s *scanner) scanSource(v token.Version, name, src string) {
	err := parser.Inspect(src, builtins.Syntax, func(t *ast.File) {
		names.Inspect(t, src, func(resolved *names.Table) {
			s.src, s.names = src, resolved
			ast.Walk(t.Program(), s.visit)
		})
	})
	if err != nil {
		panic(fmt.Sprintf(errBuiltins, v, name, err))
	}
}

func (s *scanner) markBase() {
	s.base = base{
		classes: len(s.f.classes), functions: len(s.f.functions), constants: len(s.f.constants),
		members: len(s.f.members), params: len(s.f.params), issues: len(s.f.issues),
		classOrder:    order(s, s.base.classOrder[:0], s.f.classes, func(r *classRecord) text { return r.name }),
		functionOrder: order(s, s.base.functionOrder[:0], s.f.functions, func(r *memberRecord) text { return r.name }),
	}
}

func order[R any](s *scanner, dst []byName, records []R, name func(*R) text) []byName {
	for i := range records {
		dst = append(dst, byName{name: name(&records[i]), at: uint32(i)})
	}
	slices.SortStableFunc(dst, func(a, b byName) int { return token.CompareFoldASCII(s.bytes(a.name), s.bytes(b.name)) })
	return dst
}

func (s *scanner) find(in []byName, name text) (uint32, bool) {
	i, ok := slices.BinarySearchFunc(in, s.bytes(name), func(e byName, name []byte) int { return token.CompareFoldASCII(s.bytes(e.name), name) })
	if !ok {
		return 0, false
	}
	return in[i].at, true
}

func (s *scanner) bytes(t text) []byte { return s.text[t.at : t.at+t.length] }

type overlayMode uint8

const (
	documenting overlayMode = iota
	adding
	stating
)

func (s *scanner) overlay(mode overlayMode) {
	b := &s.base
	for _, stub := range s.f.classes[b.classes:] {
		at, ok := s.find(b.classOrder, stub.name)
		if !ok {
			continue
		}
		into := &s.f.classes[at]
		if stub.templates.count > 0 {
			into.templates = stub.templates
		}
		if stub.inherits.count > 0 {
			into.inherits = stub.inherits
		}
		if stub.mixins.count > 0 {
			into.mixins = stub.mixins
		}
		into.docFlags |= stub.docFlags
		if stub.allows != 0 {
			into.allows = stub.allows
		}
		for _, m := range cut(s.f.members, stub.members) {
			if member, ok := s.matching(cut(s.f.members, into.members), m); ok {
				s.overlayMember(member, m)
				s.complete(member, m, mode)
				continue
			}
			if m.kind != symbols.Method || mode == adding {
				s.redeclared = append(s.redeclared, redeclared{class: at, member: m})
			}
		}
	}
	for _, stub := range s.f.functions[b.functions:] {
		if at, ok := s.find(b.functionOrder, stub.name); ok {
			s.overlayMember(&s.f.functions[at], stub)
			s.complete(&s.f.functions[at], stub, mode)
		}
	}
	s.f.classes, s.f.functions, s.f.constants = s.f.classes[:b.classes], s.f.functions[:b.functions], s.f.constants[:b.constants]
	s.f.members, s.f.params, s.f.issues = s.f.members[:b.members], s.f.params[:b.params], s.f.issues[:b.issues]
}

func (s *scanner) stateNatives(into, from list) {
	params, stated := cut(s.f.params, into), cut(s.f.params, from)
	for i := range min(len(params), len(stated)) {
		if params[i].native != 0 && stated[i].native != 0 {
			params[i].native = stated[i].native
		}
	}
}

type redeclared struct {
	class  uint32
	member memberRecord
}

type movedParams struct {
	into *list
	from list
}

func (s *scanner) complete(into *memberRecord, stub memberRecord, mode overlayMode) {
	switch {
	case mode == adding && stub.params.count > into.params.count:
		s.moved = append(s.moved, movedParams{into: &into.params, from: stub.params})
	case mode == stating:
		s.stateNatives(into.params, stub.params)
	}
}

func (s *scanner) redeclare() {
	for i := range s.redeclared {
		params := &s.redeclared[i].member.params
		s.moved = append(s.moved, movedParams{into: params, from: *params})
	}
	slices.SortFunc(s.moved, func(x, y movedParams) int { return cmp.Compare(x.from.first, y.from.first) })
	stubs := s.f.params[:cap(s.f.params)]
	for _, m := range s.moved {
		first := len(s.f.params)
		s.f.params = append(s.f.params, cut(stubs, m.from)...)
		*m.into = s.since(first, len(s.f.params))
	}
	clear(s.moved)
	s.base.params, s.moved = len(s.f.params), s.moved[:0]
	if len(s.redeclared) == 0 {
		return
	}
	slices.SortStableFunc(s.redeclared, func(x, y redeclared) int { return cmp.Compare(x.class, y.class) })
	members := packed.Reserve(s.spareMembers[:0], max(cap(s.f.members), len(s.f.members)+len(s.redeclared)))
	next := 0
	for i := range s.f.classes {
		c := &s.f.classes[i]
		first := len(members)
		members = append(members, cut(s.f.members, c.members)...)
		for ; next < len(s.redeclared) && s.redeclared[next].class == uint32(i); next++ {
			members = append(members, s.redeclared[next].member)
		}
		c.members = s.since(first, len(members))
	}
	s.spareMembers, s.f.members, s.base.members = s.f.members, members, len(members)
	s.redeclared = s.redeclared[:0]
}

func (s *scanner) matching(in []memberRecord, m memberRecord) (*memberRecord, bool) {
	for i := range in {
		if in[i].kind == m.kind && token.CompareFoldASCII(s.bytes(in[i].name), s.bytes(m.name)) == 0 {
			return &in[i], true
		}
	}
	return nil, false
}

func (s *scanner) overlayMember(into *memberRecord, stub memberRecord) {
	if stub.docType != 0 {
		into.docType = stub.docType
	}
	into.flags |= stub.flags & symbols.Positional
	into.docFlags |= stub.docFlags
	into.stated |= stub.stated & statedEffects
	into.signature = s.mergeSignature(into.signature, stub.signature)
	for i := range min(into.params.count, stub.params.count) {
		param, from := &s.f.params[into.params.first+i], s.f.params[stub.params.first+i]
		if from.docType != 0 {
			param.docType = from.docType
		}
		if from.out != 0 {
			param.out = from.out
		}
		param.docFlags |= from.docFlags
	}
}

func (s *scanner) mergeSignature(into, from uint32) uint32 {
	if from == 0 {
		return into
	}
	if into == 0 {
		return from
	}
	merged, stub := &s.f.signatures[into-1], s.f.signatures[from-1]
	if stub.templates.count > 0 {
		merged.templates = stub.templates
	}
	if stub.throws.count > 0 {
		merged.throws = stub.throws
	}
	if stub.asserts.count > 0 {
		merged.asserts = stub.asserts
	}
	if stub.selfOut != 0 {
		merged.selfOut = stub.selfOut
	}
	if stub.ifThisIs != 0 {
		merged.ifThisIs = stub.ifThisIs
	}
	if stub.allows != 0 {
		merged.allows = stub.allows
	}
	return into
}
