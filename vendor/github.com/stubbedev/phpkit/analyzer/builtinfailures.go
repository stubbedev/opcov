package analyzer

import "github.com/stubbedev/phpkit/types"

const (
	functionConvertUudecode   = "convert_uudecode"
	functionGetBrowser        = "get_browser"
	functionGlob              = "glob"
	functionPack              = "pack"
	functionRealpath          = "realpath"
	functionStreamGetContents = "stream_get_contents"
	functionStrpbrk           = "strpbrk"
	functionUnpack            = "unpack"
)

var toleratedFailures = map[string]bool{
	functionArrayCombine:             true,
	functionBase64Decode:             true,
	functionClassImplements:          true,
	functionClassParents:             true,
	functionClassUses:                true,
	functionConvertUudecode:          true,
	functionGetBrowser:               true,
	functionGlob:                     true,
	functionJSONEncode:               true,
	functionKey:                      true,
	functionMbConvertEncoding:        true,
	functionPack:                     true,
	functionPregGrep:                 true,
	functionPregMatch:                true,
	functionPregMatchAll:             true,
	functionPregReplace:              true,
	functionPregReplaceCallback:      true,
	functionPregReplaceCallbackArray: true,
	functionPregSplit:                true,
	functionRealpath:                 true,
	functionStrchr:                   true,
	functionStreamGetContents:        true,
	functionStristr:                  true,
	functionStrpbrk:                  true,
	functionStrrchr:                  true,
	functionStrstr:                   true,
	functionSubstr:                   true,
	functionUnpack:                   true,
}

func (a *Analyzer) withFailure(function string, returned types.Type) types.Type {
	if a.features&FeatureReportBuiltinFailures == 0 || !returned.Benevolent() || toleratedFailures[function] ||
		!a.anyOf(returned, isFalseAtom) && !a.anyOf(returned, isNull) || a.anyOf(returned, isFloat) {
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
