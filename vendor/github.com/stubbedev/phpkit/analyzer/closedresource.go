package analyzer

import (
	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionFclose          = "fclose"
	functionPclose          = "pclose"
	functionClosedir        = "closedir"
	functionProcClose       = "proc_close"
	functionGzclose         = "gzclose"
	functionBzclose         = "bzclose"
	functionGetResourceID   = "get_resource_id"
	functionGetResourceType = "get_resource_type"
)

const closedArg = 0

var closesResource = map[string]bool{
	functionFclose: true, functionPclose: true, functionClosedir: true, functionProcClose: true, functionGzclose: true, functionBzclose: true,
}

var takesClosedResource = map[string]bool{functionGetResourceID: true, functionGetResourceType: true}

// resourcesUsed follows which resources a builtin closes and reports the use
// of a closed one, for which PHP throws a TypeError.
func (a *Analyzer) resourcesUsed(d declared, args []argument, s *scope) {
	if a.strict&StrictBuiltins == 0 || d.kind != FunctionCall || !d.ok || !a.cb.Builtin(d.member.File()) {
		return
	}
	name := d.member.Name()
	for i, arg := range args {
		p, ok := memberParam(d.member, i, arg.name)
		if ok && a.mayBeClosed(arg, s) && a.anyOf(a.arena.Import(p.Type()), isResource) && !takesClosedResource[name] {
			a.unprovenCall(name, d.at)
		}
	}
	if !closesResource[name] || len(args) <= closedArg || !a.anyOf(args[closedArg].typ, isResource) {
		return
	}
	a.closeResource(args[closedArg], s)
}

// closeResource closes what a variable holds, for every variable that holds the
// same resource. A closed key marks one that is closed on some path only.
func (a *Analyzer) closeResource(handle argument, s *scope) {
	closed := func(t types.Type) types.Type {
		return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
			return a.arena.Resource(types.ClosedResource), isResource(atom)
		})
	}
	key, ok := a.stateKey(handle.value)
	if !ok {
		return
	}
	shared := s.pushAliasesOf(key)
	a.reassign(handle.value, documented(closed(handle.typ)), s)
	s.enterState(closedKey, key)
	for _, alias := range shared[1:] {
		s.enterState(closedKey, alias.key)
		i := s.find(alias.key)
		switch {
		case !alias.certain:
		case i < 0:
			s.narrowPath(alias.key, documented(closed(handle.typ)))
		default:
			s.vars[i].valued = s.vars[i].each(closed)
		}
	}
	s.popAliasClass(shared)
}

func (a *Analyzer) mayBeClosed(handle argument, s *scope) bool {
	if a.anyOf(handle.typ, closedResource) {
		return true
	}
	key, ok := a.stateKey(handle.value)
	return ok && s.inState(closedKey, key)
}

// narrowOpen takes a value that is_resource accepts for open.
func (a *Analyzer) narrowOpen(c ast.Expr, s *scope) {
	if a.strict&StrictBuiltins == 0 {
		return
	}
	name, args, ok := a.calledFunction(c)
	if !ok || name != functionIsResource || args.Args().Len() != 1 {
		return
	}
	tested := args.Args().At(0).Value()
	key, ok := a.stateKey(tested)
	if !ok {
		return
	}
	s.leaveStates(key)
	a.refine(tested, s, refinement{removed: a.arena.Resource(types.ClosedResource)})
}

func isResource(t types.Type) bool { return t.Kind() == types.KindResource }

func closedResource(t types.Type) bool { return isResource(t) && t.Resource() == types.ClosedResource }
