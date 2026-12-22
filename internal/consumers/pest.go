package consumers

import (
	"path"
	"reflect"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	pestFunctions     = "vendor/pestphp/pest/src/Functions.php"
	pestPlugin        = `Pest\Laravel\`
	pestConfiguration = "tests/Pest.php"
	testsDirectory    = "tests"
	classPHPUnitCase  = `PHPUnit\Framework\TestCase`
	pestUses          = "uses"
	pestEntry         = "pest"
	pestExtend        = "extend"
	pestIn            = "in"
	pathSeparator     = "/"
)

type pestBinding struct {
	classes []string
	within  []string
	scoped  bool
}

func fromPestPlugin(function string) bool {
	return len(function) >= len(pestPlugin) && strings.EqualFold(function[:len(pestPlugin)], pestPlugin)
}

func scanPest(source *index.Source) []pestBinding {
	src := codex.Source{Text: source.Src, Names: source.Names}
	var found []pestBinding
	for _, stmt := range source.Tree.Program().Stmts().All() {
		expression, ok := ast.As[ast.ExprStmt](stmt)
		if !ok {
			continue
		}
		if b, ok := pestBound(src, expression.Expr()); ok {
			found = append(found, b)
		}
	}
	return found
}

func pestBound(src codex.Source, e ast.Expr) (pestBinding, bool) {
	var found pestBinding
	for {
		switch e.Kind() {
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](e)
			method, ok := memberName(call.Name(), src.Text)
			if !ok {
				return pestBinding{}, false
			}
			switch {
			case strings.EqualFold(method, pestExtend):
				found.classes = append(found.classes, boundClasses(src, call.Args())...)
			case strings.EqualFold(method, pestIn):
				found.scoped = true
				for _, value := range scripts.ArgumentValues(call.Args()) {
					if directory, ok := pestDirectory(src.Text, value); ok {
						found.within = append(found.within, directory)
					}
				}
			}
			e = call.Object()
		case ast.KindCall:
			call := ast.Narrow[ast.Call](e)
			fetch, ok := ast.As[ast.ConstFetch](call.Callee())
			if !ok {
				return pestBinding{}, false
			}
			name := index.ShortName(lexer.TrimLeadingSeparator(fetch.Name().Span().Text(src.Text)))
			switch {
			case strings.EqualFold(name, pestUses):
				found.classes = append(found.classes, boundClasses(src, call.Args())...)
			case !strings.EqualFold(name, pestEntry):
				return pestBinding{}, false
			}
			return found, len(found.classes) > 0
		default:
			return pestBinding{}, false
		}
	}
}

func boundClasses(src codex.Source, args ast.ArgList) []string {
	var found []string
	for _, value := range scripts.ArgumentValues(args) {
		if class, ok := classConstant(src, value); ok {
			found = append(found, class)
		}
	}
	return found
}

func classFetched(src codex.Source, e ast.Expr) (codex.ClassRef, bool) {
	fetch, ok := ast.As[ast.ClassConstFetch](e)
	if !ok {
		return codex.ClassRef{}, false
	}
	if name, literal := memberName(fetch.Name(), src.Text); !literal || !strings.EqualFold(name, token.TextClass) {
		return codex.ClassRef{}, false
	}
	ref, ok := codex.ClassOf(fetch.Class(), src)
	return ref, ok && ref.Name != ""
}

func classConstant(src codex.Source, e ast.Expr) (string, bool) {
	ref, ok := classFetched(src, e)
	return ref.Name, ok
}

func pestDirectory(src string, e ast.Expr) (string, bool) {
	if literal, ok := ast.StringValue(e, src); ok {
		return literal, true
	}
	switch e.Kind() {
	case ast.KindMagicConst:
		return "", ast.Narrow[ast.MagicConst](e).Token() == token.DirConst
	case ast.KindBinary:
		b := ast.Narrow[ast.Binary](e)
		if b.Op() != token.Dot {
			return "", false
		}
		left, ok := pestDirectory(src, b.Left())
		if !ok {
			return "", false
		}
		right, ok := pestDirectory(src, b.Right())
		return left + right, ok
	}
	return "", false
}

func (b pestBinding) covers(file string) bool {
	relative, ok := strings.CutPrefix(file, testsDirectory)
	if !ok {
		return false
	}
	relative = strings.TrimLeft(relative, pathSeparator)
	for _, directory := range b.within {
		directory = strings.Trim(directory, pathSeparator)
		if directory == "" || relative == directory || strings.HasPrefix(relative, directory+pathSeparator) {
			return true
		}
	}
	return false
}

type pestCases struct {
	h        *index.Hierarchy
	relative func(abs string) string
	bound    map[string][]pestBinding
}

func newPestCases(x *index.Index, all []*hooks) *pestCases {
	p := &pestCases{h: x.Hierarchy(), relative: x.Project().Relative, bound: map[string][]pestBinding{}}
	for i, source := range x.Sources() {
		if found := all[i].pest; len(found) > 0 {
			p.bound[source.Path] = found
		}
	}
	return p
}

func (p *pestCases) same(other *pestCases) bool { return reflect.DeepEqual(p.bound, other.bound) }

func (p *pestCases) boundCase(b pestBinding) (string, bool) {
	for _, class := range b.classes {
		if k, ok := p.h.Class(class); ok && !p.h.IsTrait(class) {
			return k.Name(), true
		}
	}
	return "", false
}

func (p *pestCases) testCase(file string) string {
	for _, b := range p.bound[file] {
		if bound, ok := p.boundCase(b); ok && !b.scoped {
			return bound
		}
	}
	for _, b := range p.bound[pestConfiguration] {
		if bound, ok := p.boundCase(b); ok && b.scoped && b.covers(file) {
			return bound
		}
	}
	return classPHPUnitCase
}

func (p *pestCases) declares(function string) bool {
	declared, ok := p.h.Codebase().Function(function)
	return ok && path.Clean(p.relative(declared.File().Path())) == pestFunctions
}

func pestFunction(table *names.Table, fetch ast.ConstFetch, src string) (written, resolved string) {
	written = lexer.TrimLeadingSeparator(fetch.Name().Span().Text(src))
	resolved = written
	if found, ok := table.Lookup(fetch.Name().ID()); ok {
		resolved = found.Name
	}
	return written, resolved
}
