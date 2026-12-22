package targeting

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
)

const (
	coversNothing    = coversPrefix + "Nothing"
	sizeSmall        = attributes + "Small"
	sizeMedium       = attributes + "Medium"
	sizeLarge        = attributes + "Large"
	datasetMark      = "#"
	attemptMark      = " ("
	errParse         = "parse test file %s: %w"
	errClassTwice    = "test class %s is declared in both %s and %s"
	errArgument      = "cannot evaluate argument %s of #[%s] on test class %s in %s"
	errNoClass       = "cannot find the class of test %s: no PHP file in the directories of the tests declares %s"
	errNoMethod      = "cannot find the method of test %s: %s does not declare it, and neither do the traits and parents found in the directories of the tests"
	errNoDeclaration = "name %q in %s was not resolved"
)

type size uint8

const (
	unknownSize size = iota
	smallSize
	mediumSize
	largeSize
)

var sizes = map[string]size{sizeSmall: smallSize, sizeMedium: mediumSize, sizeLarge: largeSize}

type alias struct {
	name   string
	method string
}

type testClass struct {
	name           string
	file           string
	parent         string
	traits         []string
	aliases        []alias
	methods        map[string]bool
	coversNothing  bool
	size           size
	covers         []Target
	uses           []Target
	undeterminable error
	duplicate      error
}

type Suite struct {
	classes map[string]*testClass
}

type TestFile struct {
	Path string
	Text string
}

func ReadClasses(file TestFile, version token.Version, release analysis.Release) (Suite, error) {
	suite := Suite{classes: make(map[string]*testClass)}
	err := parser.Inspect(file.Text, version, func(tree *ast.File) {
		if len(tree.Errors) > 0 {
			return
		}
		r := reader{file: file, resolved: names.Resolve(tree, file.Text), release: release}
		ast.Walk(tree.Program(), func(n ast.Node) bool {
			if class := r.class(n); class != nil {
				suite.classes[token.ToLowerASCII(class.name)] = class
			}
			return true
		})
	})
	if err != nil {
		return Suite{}, fmt.Errorf(errParse, file.Path, err)
	}
	return suite, nil
}

func MergeSuites(suites []Suite) Suite {
	merged := Suite{classes: make(map[string]*testClass)}
	for _, suite := range suites {
		for name, class := range suite.classes {
			if first, declared := merged.classes[name]; declared {
				twice := *first
				twice.duplicate = fmt.Errorf(errClassTwice, first.name, first.file, class.file)
				class = &twice
			}
			merged.classes[name] = class
		}
	}
	return merged
}

type reader struct {
	file     TestFile
	resolved *names.Table
	release  analysis.Release
}

func (r reader) class(n ast.Node) *testClass {
	switch n.Kind() {
	case ast.KindClassDecl:
		decl := ast.Narrow[ast.ClassDecl](n)
		if decl.Name().IsNil() {
			return nil
		}
		class := r.members(decl.Name(), decl.Members())
		if !decl.Extends().IsNil() {
			class.parent = r.name(class, decl.Extends().ID(), decl.Extends().Span())
		}
		r.attributes(class, decl.Attrs())
		return class
	case ast.KindTraitDecl:
		decl := ast.Narrow[ast.TraitDecl](n)
		return r.members(decl.Name(), decl.Members())
	}
	return nil
}

func (r reader) name(class *testClass, id ast.NodeID, at ast.Span) string {
	resolved, found := r.resolved.Lookup(id)
	if !found {
		class.undeterminable = fmt.Errorf(errNoDeclaration, at.Text(r.file.Text), r.file.Path)
	}
	return resolved.Name
}

func (r reader) members(name ast.Identifier, members ast.Nodes[ast.Member]) *testClass {
	class := &testClass{file: r.file.Path, methods: make(map[string]bool)}
	class.name = r.name(class, name.ID(), name.Span())
	for _, member := range members.All() {
		if method, isMethod := ast.As[ast.Method](member); isMethod {
			class.methods[r.identifier(method.Name())] = r.declares(class, method.Attrs(), coversNothing)
			continue
		}
		use, isUse := ast.As[ast.TraitUse](member)
		if !isUse {
			continue
		}
		for _, trait := range use.Traits().All() {
			class.traits = append(class.traits, r.name(class, trait.ID(), trait.Span()))
		}
		for _, adaptation := range use.Adaptations().All() {
			if !adaptation.Alias().IsNil() {
				class.aliases = append(class.aliases, alias{name: r.identifier(adaptation.Alias()), method: r.identifier(adaptation.Method())})
			}
		}
	}
	return class
}

func (r reader) identifier(name ast.Identifier) string {
	return token.ToLowerASCII(name.Span().Text(r.file.Text))
}

func (r reader) each(class *testClass, groups ast.Nodes[ast.AttributeGroup], visit func(name string, args ast.ArgList)) {
	for _, group := range groups.All() {
		for _, attribute := range group.Attrs().All() {
			visit(r.name(class, attribute.Name().ID(), attribute.Name().Span()), attribute.Args())
		}
	}
}

func (r reader) declares(class *testClass, groups ast.Nodes[ast.AttributeGroup], wanted string) bool {
	declared := false
	r.each(class, groups, func(name string, _ ast.ArgList) { declared = declared || name == wanted })
	return declared
}

func (r reader) attributes(class *testClass, groups ast.Nodes[ast.AttributeGroup]) {
	r.each(class, groups, func(name string, args ast.ArgList) {
		if name == coversNothing {
			class.coversNothing = true
			return
		}
		if declared, isSize := sizes[name]; isSize {
			if class.size == unknownSize {
				class.size = declared
			}
			return
		}
		if suffix, covers := strings.CutPrefix(name, coversPrefix); covers {
			class.covers = r.appendTarget(class, class.covers, name, suffix, args)
		}
		if suffix, uses := strings.CutPrefix(name, usesPrefix); uses {
			class.uses = r.appendTarget(class, class.uses, name, suffix, args)
		}
	})
}

func (r reader) appendTarget(class *testClass, targets []Target, attribute, suffix string, args ast.ArgList) []Target {
	of := slices.IndexFunc(kinds[:], func(info kindInfo) bool { return info.attribute == suffix && slices.Contains(info.releases, r.release) })
	if of < 0 {
		return targets
	}
	values := make([]string, len(kinds[of].parameters))
	for position, parameter := range kinds[of].parameters {
		value, known := r.text(args, position, parameter)
		if !known {
			class.undeterminable = fmt.Errorf(errArgument, parameter, strings.TrimPrefix(attribute, attributes), class.name, r.file.Path)
			return targets
		}
		values[position] = value
	}
	return append(targets, Target{kind: kind(of), name: strings.Join(values, token.TextDoubleColon)})
}

func (r reader) text(args ast.ArgList, position int, parameter string) (string, bool) {
	argument, found := args.Find(position, parameter, r.file.Text)
	if !found {
		return "", false
	}
	evaluator := consteval.New(r.file.Text, r.resolved, consteval.Options{File: consteval.StringValue(r.file.Path), Constant: directorySeparator})
	text, known := evaluator.Eval(argument).Text()
	return strings.Clone(text), known
}

func directorySeparator(name names.Resolved) (consteval.Value, bool) {
	return consteval.StringValue(token.TextPathSeparator), name.Effective() == token.TextDirectorySeparator
}

func (s Suite) class(name string) (*testClass, bool) {
	class, found := s.classes[token.ToLowerASCII(name)]
	return class, found
}

func (s Suite) methodCoversNothing(class *testClass, method string) (nothing, found bool) {
	if nothing, found = class.methods[method]; found {
		return nothing, true
	}
	for _, each := range class.aliases {
		if each.name == method {
			if nothing, found = s.inherited(class.traits, each.method); found {
				return nothing, true
			}
		}
	}
	if nothing, found = s.inherited(class.traits, method); found {
		return nothing, true
	}
	return s.inherited([]string{class.parent}, method)
}

func (s Suite) inherited(from []string, method string) (nothing, found bool) {
	for _, name := range from {
		if class, declared := s.class(name); declared && class.duplicate == nil {
			if nothing, found = s.methodCoversNothing(class, method); found {
				return nothing, true
			}
		}
	}
	return false, false
}

func splitTest(test string) (class, method string, isMethod bool) {
	class, method, isMethod = strings.Cut(test, token.TextDoubleColon)
	for _, mark := range []string{datasetMark, attemptMark} {
		method, _, _ = strings.Cut(method, mark)
	}
	return class, method, isMethod
}

type declarations struct {
	class   *testClass
	nothing bool
}

func (s Suite) declarations(test, className, method string) (declarations, error) {
	class, found := s.class(className)
	if !found {
		return declarations{}, fmt.Errorf(errNoClass, test, className)
	}
	if err := cmp.Or(class.duplicate, class.undeterminable); err != nil {
		return declarations{}, err
	}
	if class.coversNothing {
		return declarations{class: class, nothing: true}, nil
	}
	nothing, found := s.methodCoversNothing(class, token.ToLowerASCII(method))
	if !found {
		return declarations{}, fmt.Errorf(errNoMethod, test, className)
	}
	return declarations{class: class, nothing: nothing}, nil
}
