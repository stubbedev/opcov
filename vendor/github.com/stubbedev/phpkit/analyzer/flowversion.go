package analyzer

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	releaseMark = " "
	reachingKey = constantKey + releaseMark
)

type releaseSet uint16

func setOf(r codex.Release) releaseSet { return 1 << r }

func (s releaseSet) has(r codex.Release) bool { return s&setOf(r) != 0 }

var everyRelease = func() (every releaseSet) {
	for r := range codex.Releases() {
		every |= setOf(r)
	}
	return every
}()

type versionChecks struct {
	read    bool
	assumed codex.Release
}

type elsewhere struct {
	only     bool
	releases releaseSet
}

func (a *Analyzer) assumedConstant(name string) (types.Type, bool) {
	if !codex.NamesVersion(name) {
		return types.Type{}, false
	}
	a.versions.read, a.fn.asksVersion = true, true
	if a.versions.assumed == codex.NoRelease {
		return types.Type{}, false
	}
	return a.versions.assumed.Constant(a.arena, name)
}

func phpVersion(c Call) (types.Type, bool) {
	c.from.versions.read, c.from.fn.asksVersion = true, true
	switch {
	case len(c.Args) > 0:
		return types.Type{}, false
	case c.from.versions.assumed == codex.NoRelease:
		return c.Arena.String(0), true
	}
	return c.from.versions.assumed.Text(c.Arena), true
}

func (a *Analyzer) checksVersion(e ast.Expr) bool {
	found := false
	ast.Walk(e, func(n ast.Node) bool {
		if name, ok := ast.As[ast.ConstFetch](n); ok {
			text := lexer.TrimLeadingSeparator(name.Name().Span().Text(a.src.Text))
			found = found || codex.NamesVersion(text) || strings.EqualFold(text, functionPHPVersion)
		}
		return !found && !nestsBody(n)
	})
	return found
}

func connects(cond ast.Expr) bool {
	switch cond.Kind() {
	case ast.KindUnary:
		op := ast.Narrow[ast.Unary](cond).Op()
		return op == token.Bang || op == token.At
	case ast.KindBinary:
		return ast.Narrow[ast.Binary](cond).Op().Connective() != token.Invalid
	}
	return castsToBool(cond)
}

func (a *Analyzer) narrowReleases(cond ast.Expr, s *scope, truthy bool) {
	if a.versions.read && a.checksVersion(cond) {
		a.keepReleases(s, func(tested *scope) types.Truth { return types.Truthiness(a.quietly(cond, tested).typ) }, truthy)
	}
}

func (a *Analyzer) narrowReleasesTo(subject, value ast.Expr, s *scope, identical, truthy bool) {
	if !a.versions.read || !a.checksVersion(subject) && !a.checksVersion(value) {
		return
	}
	a.keepReleases(s, func(tested *scope) types.Truth {
		held, with := a.quietly(subject, tested).typ, a.quietly(value, tested).typ
		if identical {
			return a.identical(held, with)
		}
		return a.looseRelation(held, with)
	}, truthy)
}

func (a *Analyzer) keepReleases(s *scope, truth func(*scope) types.Truth, truthy bool) {
	if a.versions.assumed != codex.NoRelease {
		return
	}
	recorder := a.rec
	a.rec = nil
	held := a.heldReleases(s)
	kept := held
	for r := range codex.Releases() {
		if !held.has(r) {
			continue
		}
		a.versions.assumed = r
		tested := a.clone(s)
		if t := truth(tested); t != types.MaybeTruthy && (t == types.AlwaysTruthy) != truthy {
			kept &^= setOf(r)
		}
		a.release(tested)
	}
	a.versions.assumed, a.rec = codex.NoRelease, recorder
	if kept != held {
		s.narrowPath(reachingKey, certain(a.arena.IntLit(int64(kept))))
		a.holdsConstants = true
	}
}

func (a *Analyzer) heldReleases(s *scope) releaseSet {
	held, ok := a.constantAt([]byte(reachingKey), s)
	if !ok {
		return everyRelease
	}
	var reaching releaseSet
	for atom := range held.Atoms() {
		reaching |= releaseSet(atom.IntValue())
	}
	return reaching
}

func (a *Analyzer) releasesReaching(s *scope) elsewhere {
	reaching := a.heldReleases(s)
	return elsewhere{only: !reaching.has(codex.ReleaseOf(a.cb.Version())), releases: reaching}
}

func (a *Analyzer) enterReleases(s *scope) (outer elsewhere) {
	outer = a.elsewhere
	a.elsewhere = a.releasesReaching(s)
	return outer
}

var (
	missingSymbolCodes = codes(NonExistentFunction, NonExistentClass, NonExistentConstant, NonExistentMethod, NonExistentClassConstant, NonExistentProperty)
	deprecatedCodes    = codes(DeprecatedSyntax, RequiredAfterOptional)
)

func (a *Analyzer) onlyHere(i Issue) bool {
	switch {
	case !a.elsewhere.only:
		return false
	case deprecatedCodes.has(i.Code):
		return true
	case missingSymbolCodes.has(i.Code):
		return a.holdsElsewhere(func(f *codex.File) bool { return declaresMissing(f, i) })
	case i.Code == InvalidNamedArgument:
		class, name, method := strings.Cut(i.subject.class, token.TextDoubleColon)
		if !method {
			class, name = token.TextNone, class
		}
		return a.calledDifferently(subject{class: class, name: name}, func(_, there codex.Member) bool {
			_, ok := memberParam(there, 0, i.subject.name)
			return ok
		})
	case i.Code == TooFewArguments:
		return a.calledDifferently(i.subject, func(here, there codex.Member) bool { return requiredParams(there) < requiredParams(here) })
	case i.Code == TooManyArguments:
		return a.calledDifferently(i.subject, func(here, there codex.Member) bool { return there.NumParams() > here.NumParams() })
	case argumentCodes.has(i.Code):
		return a.calledDifferently(i.subject, func(here, there codex.Member) bool { return !sameParam(here, there, i.name) })
	}
	return false
}

func (a *Analyzer) holdsElsewhere(holds func(*codex.File) bool) bool {
	for r := range codex.Releases() {
		if a.elsewhere.releases.has(r) && !holds(codex.Builtins(r.Version())) {
			return false
		}
	}
	return a.elsewhere.releases != 0
}

func declaresMissing(f *codex.File, i Issue) bool {
	switch i.Code {
	case NonExistentFunction:
		_, ok := builtinFunction(f, i.name)
		return ok
	case NonExistentClass:
		_, ok := builtinClass(f, i.name)
		return ok
	case NonExistentConstant:
		for k := range f.Constants() {
			if k.Name() == lexer.TrimLeadingSeparator(i.name) {
				return true
			}
		}
		return false
	}
	_, ok := builtinMember(f, i.subject)
	return ok
}

func builtinFunction(f *codex.File, name string) (codex.Member, bool) {
	name = lexer.TrimLeadingSeparator(name)
	for fn := range f.Functions() {
		if strings.EqualFold(fn.Name(), name) {
			return fn, true
		}
	}
	return codex.Member{}, false
}

func builtinClass(f *codex.File, name string) (codex.ClassLike, bool) {
	name = lexer.TrimLeadingSeparator(name)
	for k := range f.Classes() {
		if strings.EqualFold(k.Name(), name) {
			return k, true
		}
	}
	return codex.ClassLike{}, false
}

func builtinMember(f *codex.File, called subject) (codex.Member, bool) {
	k, ok := builtinClass(f, called.class)
	if !ok {
		return codex.Member{}, false
	}
	for m := range k.Members(codex.Unnoted{}) {
		if strings.EqualFold(m.Name(), called.name) {
			return m, true
		}
	}
	return codex.Member{}, false
}

func builtinCallable(f *codex.File, called subject) (codex.Member, bool) {
	if called.class == token.TextNone {
		return builtinFunction(f, called.name)
	}
	return builtinMember(f, called)
}

func (a *Analyzer) calledDifferently(called subject, differs func(here, there codex.Member) bool) bool {
	here, ok := builtinCallable(codex.Builtins(a.cb.Version()), called)
	return ok && a.holdsElsewhere(func(f *codex.File) bool {
		there, ok := builtinCallable(f, called)
		return ok && differs(here, there)
	})
}

func sameParam(here, there codex.Member, name string) bool {
	for i := range here.NumParams() {
		if p := here.Param(i); p.Name() == name {
			q, ok := memberParam(there, i, token.TextNone)
			return ok && p.Type().Describe() == q.Type().Describe()
		}
	}
	return true
}
