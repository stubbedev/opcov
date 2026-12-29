package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionBcDiv      = "bcdiv"
	functionBcMod      = "bcmod"
	functionBcPowMod   = "bcpowmod"
	functionGlob       = "glob"
	functionIdnToASCII = "idn_to_ascii"

	methodGetAttributes = "getAttributes"

	constantGlobBrace    = "GLOB_BRACE"
	constantGlobErr      = "GLOB_ERR"
	constantGlobMark     = "GLOB_MARK"
	constantGlobNoCheck  = "GLOB_NOCHECK"
	constantGlobNoEscape = "GLOB_NOESCAPE"
	constantGlobNoSort   = "GLOB_NOSORT"
	constantGlobOnlyDir  = "GLOB_ONLYDIR"

	constantCurrentAsPathname = token.TextFilesystemIterator + token.TextDoubleColon + "CURRENT_AS_PATHNAME"
	constantCurrentAsSelf     = token.TextFilesystemIterator + token.TextDoubleColon + "CURRENT_AS_SELF"
	constantKeyAsFilename     = token.TextFilesystemIterator + token.TextDoubleColon + "KEY_AS_FILENAME"
	constantFollowSymlinks    = token.TextFilesystemIterator + token.TextDoubleColon + "FOLLOW_SYMLINKS"
	constantSkipDots          = token.TextFilesystemIterator + token.TextDoubleColon + "SKIP_DOTS"
	constantUnixPaths         = token.TextFilesystemIterator + token.TextDoubleColon + "UNIX_PATHS"

	msgRejected = "%s takes %s, but %s is given, and the call fails or does nothing for the rest"
)

type narrowParam struct {
	at    int
	needs func(*Analyzer) types.Type
}

type narrowParams struct {
	least  int
	params []narrowParam
}

func textOf(flags types.StringFlags) func(*Analyzer) types.Type {
	return func(a *Analyzer) types.Type { return a.arena.String(flags) }
}

func anyClassName(a *Analyzer) types.Type {
	return a.arena.ClassString(types.AnyClass, types.Type{})
}

func classNameOrObject(a *Analyzer) types.Type {
	return a.arena.Union(anyClassName(a), a.arena.Object())
}

func maskOf(constants ...string) func(*Analyzer) types.Type {
	return func(a *Analyzer) types.Type {
		mark := len(a.typeBuf)
		defer func() { a.typeBuf = a.typeBuf[:mark] }()
		for _, name := range constants {
			if bit, ok := a.constantValue(name); ok {
				a.typeBuf = append(a.typeBuf, bit)
			}
		}
		return a.arena.Evaluate(a.arena.Operator(types.IntMask, a.typeBuf[mark:]...))
	}
}

var (
	patternParam   = narrowParams{params: []narrowParam{{firstArg, textOf(types.NonEmpty)}}}
	functionParam  = narrowParams{params: []narrowParam{{firstArg, textOf(types.CallableString)}}}
	classParam     = narrowParams{params: []narrowParam{{firstArg, anyClassName}}}
	ownerParam     = narrowParams{least: 2, params: []narrowParam{{firstArg, anyClassName}}}
	directoryFlags = narrowParams{params: []narrowParam{{secondArg, maskOf(constantCurrentAsPathname, constantCurrentAsSelf, constantKeyAsFilename, constantFollowSymlinks, constantSkipDots, constantUnixPaths)}}}
	numericNeeded  = textOf(types.Numeric)
	narrowOf       = map[Callee]narrowParams{
		{Name: functionPregMatch}:                                          patternParam,
		{Name: functionBcDiv}:                                              {params: []narrowParam{{firstArg, numericNeeded}, {secondArg, numericNeeded}}},
		{Name: functionBcMod}:                                              {params: []narrowParam{{firstArg, numericNeeded}, {secondArg, numericNeeded}}},
		{Name: functionBcPowMod}:                                           {params: []narrowParam{{firstArg, numericNeeded}, {secondArg, numericNeeded}, {thirdArg, numericNeeded}}},
		{Name: functionGetClassMethods}:                                    classParam,
		{Name: functionGetClassVars}:                                       classParam,
		{Name: functionGetParentClass}:                                     classParam,
		{Name: functionGlob}:                                               {params: []narrowParam{{secondArg, maskOf(constantGlobBrace, constantGlobErr, constantGlobMark, constantGlobNoCheck, constantGlobNoEscape, constantGlobNoSort, constantGlobOnlyDir)}}},
		{Name: functionIdnToASCII}:                                         patternParam,
		{Name: functionIsA}:                                                {params: []narrowParam{{secondArg, anyClassName}}},
		{Name: functionIsSubclassOf}:                                       {params: []narrowParam{{secondArg, anyClassName}}},
		{Name: functionMethodExists}:                                       {params: []narrowParam{{firstArg, classNameOrObject}}},
		{Name: functionPregMatchAll}:                                       patternParam,
		{Name: functionPregReplace}:                                        patternParam,
		{Name: functionPregReplaceCallback}:                                patternParam,
		{Name: functionPregSplit}:                                          patternParam,
		{Class: token.TextDateTimeZone, Name: token.TextConstructor}:       patternParam,
		{Class: token.TextFilesystemIterator, Name: token.TextConstructor}: directoryFlags,
		{Class: token.TextRecursiveDirectoryIterator, Name: token.TextConstructor}: directoryFlags,
		{Class: token.TextReflectionClass, Name: methodGetAttributes}:              classParam,
		{Class: token.TextReflectionConst, Name: methodGetAttributes}:              classParam,
		{Class: token.TextReflectionFunc, Name: methodGetAttributes}:               classParam,
		{Class: token.TextReflectionFunc, Name: token.TextConstructor}:             functionParam,
		{Class: token.TextReflectionMethod, Name: methodGetAttributes}:             classParam,
		{Class: token.TextReflectionMethod, Name: token.TextConstructor}:           ownerParam,
		{Class: token.TextReflectionObject, Name: methodGetAttributes}:             classParam,
		{Class: token.TextReflectionParam, Name: methodGetAttributes}:              classParam,
		{Class: token.TextReflectionProp, Name: methodGetAttributes}:               classParam,
	}
)

type rejectedChecking struct{}

func (rejectedChecking) Callees() []Callee {
	callees := make([]Callee, 0, len(narrowOf))
	for callee := range narrowOf {
		callees = append(callees, callee)
	}
	return callees
}

func (rejectedChecking) CheckCall(c Call) { c.from.rejectedArguments(c.Callee, c.args) }

func (a *Analyzer) rejectedArguments(callee Callee, args []argument) {
	narrow, ok := narrowOf[callee]
	if !ok || len(args) < narrow.least || !a.reports(codes(UnprovenArgument)) {
		return
	}
	for _, param := range narrow.params {
		if param.at >= len(args) || args[param.at].unpack || args[param.at].name != token.TextNone {
			continue
		}
		arg, needs := args[param.at], param.needs(a)
		if a.partlyRejected(arg.typ, needs) {
			a.breach(UnprovenArgument, arg.span, msgRejected, subject{class: callee.Class, name: callee.Name}, needs, arg.typ)
		}
	}
}

func (a *Analyzer) partlyRejected(given, needs types.Type) bool {
	if isUnknown(given) {
		return false
	}
	return a.anyOf(given, func(atom types.Type) bool {
		if isArray(atom) {
			_, value := a.keyValue(atom)
			return a.partlyRejected(value, needs)
		}
		return (isString(atom) || isInt(atom)) && !a.check.Contains(needs, atom)
	})
}
