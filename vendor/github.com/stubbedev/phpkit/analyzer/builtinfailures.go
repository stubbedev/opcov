package analyzer

import "github.com/stubbedev/phpkit/types"

const (
	functionPack              = "pack"
	functionStreamGetContents = "stream_get_contents"
	functionUnpack            = "unpack"
)

func (a *Analyzer) withFailure(function string, returned types.Type) types.Type {
	if a.features&FeatureReportBuiltinFailures == 0 || !returned.Benevolent() || function == functionStreamGetContents ||
		!a.anyOf(returned, isFalseAtom) && !a.anyOf(returned, isNull) || a.anyOf(returned, isFloat) {
		return returned
	}
	return a.withoutLeniency(returned)
}

// failing takes the leniency from a failure where the configuration asks for those of what is
// built in.
func (a *Analyzer) failing(returned types.Type) types.Type {
	if a.features&FeatureReportBuiltinFailures == 0 && a.strict&StrictBuiltins == 0 || !returned.Benevolent() {
		return returned
	}
	return a.withoutLeniency(returned)
}

func (a *Analyzer) withoutLeniency(returned types.Type) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for atom := range returned.Atoms() {
		a.typeBuf = append(a.typeBuf, atom)
	}
	return a.arena.Union(a.typeBuf[mark:]...)
}
