package phpfile

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/internal/parallel"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
)

const (
	envFunction       = "env"
	envDefaultAt      = 1
	scanGrain         = 64
	fnArrayMerge      = "array_merge"
	fnArrayMergeDeep  = "array_merge_recursive"
	fnArrayReplace    = "array_replace"
	fnArrayReplaceAll = "array_replace_recursive"

	msgNotStatic = "not a value that can be read without running it"
	errAt        = "%s: %s: %w"
	errNoClass   = "finding %s: %w"
	errNoMethod  = "%s: %s has no method %s"
)

var ErrNotStatic = errors.New(msgNotStatic)

type File struct {
	Name  string
	Src   string
	Tree  *ast.File
	Names *names.Table
	eval  consteval.Evaluator
}

func MissingClass(class string) error { return fmt.Errorf(errNoClass, class, fs.ErrNotExist) }

func MissingMethod(name, class, method string) error {
	return fmt.Errorf(errNoMethod, name, class, method)
}

func OpenClass(fsys fs.FS, autoload *composer.Autoload, class string) (*File, error) {
	for candidate := range autoload.Candidates(class) {
		f, err := open(fsys, candidate, class)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return f, err
	}
	return nil, MissingClass(class)
}

func Open(fsys fs.FS, name string) (*File, error) { return open(fsys, name, token.TextNone) }

func open(fsys fs.FS, name, class string) (*File, error) {
	src, err := hostfs.ReadString(fsys, name)
	if err != nil {
		return nil, hostfs.ReadError(name, err)
	}
	tree, err := parser.Parse(src, token.Latest)
	if err != nil {
		return nil, parser.FileError(name, err)
	}
	return newFile(name, src, class, tree, names.Resolve(tree, src)), nil
}

func Inspect(name, src string, use func(*File)) error {
	if err := parser.Inspect(src, token.Latest, func(tree *ast.File) { use(New(name, src, tree, names.Resolve(tree, src))) }); err != nil {
		return parser.FileError(name, err)
	}
	return nil
}

type scanned struct {
	src string
	err error
}

func Scan(files *hostfs.Reader, paths []string, interesting func(src []byte) bool, use func(*File)) error {
	out := make([]scanned, len(paths))
	parallel.For(len(paths), scanGrain, func(w int) func(int) {
		r := files
		if w > 0 {
			r = files.Clone()
		}
		return func(i int) {
			data, err := r.Read(paths[i])
			if err != nil {
				out[i].err = hostfs.ReadError(paths[i], err)
				return
			}
			if interesting(data) {
				out[i].src = string(data)
			}
		}
	})
	for i, s := range out {
		if s.err != nil {
			return s.err
		}
		if s.src == token.TextNone {
			continue
		}
		if err := Inspect(paths[i], s.src, use); err != nil {
			return err
		}
	}
	return nil
}

// New reads a file the caller has already parsed and resolved. The caller keeps
// the tree and the table alive for as long as the file is used.
func New(name, src string, tree *ast.File, table *names.Table) *File {
	return newFile(name, src, token.TextNone, tree, table)
}

func newFile(name, src, class string, tree *ast.File, table *names.Table) *File {
	opts := consteval.Symbolic(consteval.IndexRuleUnknown)
	opts.Self = class
	return &File{Name: name, Src: src, Tree: tree, Names: table, eval: consteval.New(src, table, opts)}
}

func (f *File) Close() error { return f.Tree.Close() }

func (f *File) Eval(x ast.Expr) (consteval.Value, bool) {
	v := f.eval.Eval(x)
	return v, v.Known()
}

func (f *File) Returned() (ast.Array, error) {
	for _, s := range f.Tree.Program().Stmts().All() {
		ret, ok := ast.As[ast.Return](s)
		if !ok {
			f.eval.Exec(s)
			continue
		}
		if array, ok := ast.As[ast.Array](ret.Value()); ok {
			return array, nil
		}
		return ast.Array{}, f.NotStatic(ret.Value().Node())
	}
	return ast.Array{}, f.NotStatic(f.Tree.Program().Node())
}

func (f *File) Item(a ast.Array, key string) (ast.Expr, bool) {
	for _, item := range a.Items().All() {
		if text, ok := f.Text(item.Key()); ok && text == key {
			return item.Value(), true
		}
	}
	return ast.Expr{}, false
}

func (f *File) ArrayItem(a ast.Array, key string) (ast.Array, bool) {
	if a.IsNil() {
		return ast.Array{}, false
	}
	x, ok := f.Item(a, key)
	if !ok {
		return ast.Array{}, false
	}
	return ast.As[ast.Array](x)
}

func (f *File) TextItem(a ast.Array, key string) (string, bool) {
	x, ok := f.Item(a, key)
	if !ok {
		return token.TextNone, false
	}
	return f.Text(x)
}

func (f *File) BoolItem(a ast.Array, key string) (bool, bool) {
	x, ok := f.Item(a, key)
	if !ok {
		return false, false
	}
	v, ok := f.Eval(x)
	if !ok {
		return false, false
	}
	return v.Bool()
}

func (f *File) Literal(x ast.Expr) (string, bool) {
	v, ok := f.Eval(x)
	if !ok {
		return token.TextNone, false
	}
	return v.Text()
}

func (f *File) Text(x ast.Expr) (string, bool) {
	if v, ok := f.Eval(x); ok {
		return v.Text()
	}
	call, ok := ast.As[ast.Call](x)
	if !ok {
		return token.TextNone, false
	}
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	args := call.Args().Args()
	if !ok || f.Function(fetch) != envFunction || args.Len() <= envDefaultAt {
		return token.TextNone, false
	}
	return f.Text(args.At(envDefaultAt).Value())
}

func (f *File) Method(name string) (ast.Method, bool) {
	var found ast.Method
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		m, ok := ast.As[ast.Method](n)
		if ok && strings.EqualFold(m.Name().Span().Text(f.Src), name) {
			found = m
		}
		return found.IsNil()
	})
	return found, !found.IsNil()
}

func (f *File) ClassName(x ast.Expr) string {
	fetch, ok := ast.As[ast.ConstFetch](x)
	if !ok {
		return token.TextNone
	}
	r, ok := f.Names.Lookup(fetch.Name().ID())
	if !ok {
		return token.TextNone
	}
	return r.Name
}

func (f *File) Declared(decl symbols.ClassDecl) (string, bool) {
	if decl.Name.IsNil() {
		return token.TextNone, false
	}
	r, ok := f.Names.Lookup(decl.Name.ID())
	return r.Name, ok
}

// Classes gives the names of the classes, traits, interfaces and enums f
// declares.
func (f *File) Classes() []string {
	var out []string
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		if decl, ok := symbols.ClassDeclOf(n); ok {
			if class, ok := f.Declared(decl); ok {
				out = append(out, class)
			}
		}
		return true
	})
	return out
}

// Inherited gives the parents and the traits of the classes f declares.
func (f *File) Inherited() []string {
	var out []string
	add := func(n ast.Name) {
		if r, ok := f.Names.Lookup(n.ID()); ok {
			out = append(out, r.Name)
		}
	}
	ast.Walk(f.Tree.Program().Node(), func(n ast.Node) bool {
		if class, ok := ast.As[ast.ClassDecl](n); ok && !class.Extends().IsNil() {
			add(class.Extends())
		}
		if use, ok := ast.As[ast.TraitUse](n); ok {
			for _, name := range use.Traits().All() {
				add(name)
			}
		}
		return true
	})
	return out
}

func (f *File) TypeName(t ast.Type) (string, bool) {
	named, ok := ast.As[ast.NamedType](t)
	if !ok {
		return token.TextNone, false
	}
	r, ok := f.Names.Lookup(named.Name().ID())
	return r.Name, ok
}

func (f *File) Function(fetch ast.ConstFetch) string {
	r, ok := f.Names.Lookup(fetch.Name().ID())
	if !ok {
		return token.TextNone
	}
	return strings.ToLower(r.Effective())
}

func (f *File) Merges(call ast.Call) bool {
	fetch, ok := ast.As[ast.ConstFetch](call.Callee())
	if !ok {
		return false
	}
	switch f.Function(fetch) {
	case fnArrayMerge, fnArrayMergeDeep, fnArrayReplace, fnArrayReplaceAll:
		return true
	}
	return false
}

func (f *File) Identifier(x ast.Expr) string {
	id, ok := ast.As[ast.IdentifierExpr](x)
	if !ok {
		return token.TextNone
	}
	return id.Span().Text(f.Src)
}

func (f *File) Is(x ast.Expr, name string) bool {
	id, ok := ast.As[ast.IdentifierExpr](x)
	return ok && strings.EqualFold(id.Span().Text(f.Src), name)
}

func (f *File) Variable(v ast.Variable) string {
	return ast.VariableName(f.Src, v)
}

func (f *File) IsThis(x ast.Expr) bool {
	v, ok := ast.As[ast.Variable](x)
	return ok && f.Variable(v) == token.TextThis
}

func (f *File) NotStatic(n ast.Node) error {
	return fmt.Errorf(errAt, f.Name, n.Span().Text(f.Src), ErrNotStatic)
}
