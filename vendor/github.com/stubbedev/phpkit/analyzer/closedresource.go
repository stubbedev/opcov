package analyzer

import (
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
		if ok && a.anyOf(arg.typ, closedResource) && a.anyOf(a.arena.Import(p.Type()), isResource) && !takesClosedResource[name] {
			a.unprovenCall(name, d.at)
		}
	}
	if !closesResource[name] || len(args) <= closedArg || !a.anyOf(args[closedArg].typ, isResource) {
		return
	}
	a.reassign(args[closedArg].value, documented(a.arena.Map(args[closedArg].typ, func(atom types.Type) (types.Type, bool) {
		return a.arena.Resource(types.ClosedResource), isResource(atom)
	})), s)
}

func isResource(t types.Type) bool { return t.Kind() == types.KindResource }

func closedResource(t types.Type) bool { return isResource(t) && t.Resource() == types.ClosedResource }
