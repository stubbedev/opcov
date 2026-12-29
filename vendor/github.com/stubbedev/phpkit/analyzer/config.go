package analyzer

import "slices"

// Level is a level of PHPStan, from which on an issue is reported.
type Level uint8

const (
	MaxLevel           Level = 10
	DefaultLevel       Level = 8
	optional                 = MaxLevel + 1
	strictRules              = MaxLevel + 2
	psalmRules               = MaxLevel + 3
	proofRules               = MaxLevel + 4
	maybesLevel        Level = 7
	nullsLevel         Level = 8
	mixedLevel         Level = 9
	implicitMixedLevel Level = 10
)

// Strictness is a set of ways to be stricter than the default rules are.
type Strictness uint16

const (
	StrictNulls Strictness = 1 << iota
	StrictMixed
	StrictImplicitMixed
	StrictFloats
	StrictMaybes
	StrictBuiltins
	// StrictAliases forgets what is known of a property once code that may
	// write it has run, or the same property of what may be the same object is
	// written.
	StrictAliases
	StrictNativeBranches
	// StrictCallees forgets what is known of a variable passed to a callee that
	// nothing is known of, or captured by a closure that may run. PHPStan and Psalm
	// keep its type; without this, so does the analyzer, but decides no condition
	// by it.
	StrictCallees
	// StrictUnpacking expects of an unpacked argument what its type says: that it may
	// have no value for a parameter, or one for each of several. PHPStan and Psalm take
	// it to have one value.
	StrictUnpacking
	// StrictKeyOrder lets a loop come to the items of an array in any order where its type
	// does not know theirs, or has more than it lists. PHPStan and Psalm go by the order in
	// which the type lists them.
	StrictKeyOrder

	everyStrictness = StrictNulls | StrictMixed | StrictImplicitMixed | StrictFloats | StrictMaybes | StrictBuiltins | StrictAliases | StrictNativeBranches | StrictCallees | StrictUnpacking | StrictKeyOrder
)

// Feature is a set of what the analyzer infers or reports beyond the default rules.
type Feature uint64

const (
	FeatureStaticVariablesFromUsages Feature = 1 << iota
	FeatureClosureSignaturesFromUsages
	FeatureCheckGenericIterableClasses
	FeatureCheckSkippedGenericClasses
	FeatureCheckMoreCastableFunctions
	FeatureReportMagicMethods
	FeatureUnresolvedTemplateArguments
	FeatureReportDeadWrites
	FeatureReportLoopOverwrites
	FeatureCheckInstantiatedTypes
	FeatureCheckAssertTags
	FeatureCheckUnpackedKeys
	FeatureCheckLoopConditions
	FeatureReportMagicProperties
	FeatureReportMixedMissingReturn
	FeatureReportMaybesInSignatures
	FeatureIsolateLoopScopes
	FeatureReportDynamicProperties
	FeatureReportPurityOverrides
	FeatureCheckDynamicNames
	FeatureReportUnnecessaryCoalesces
	FeatureCheckSwitchCases
	FeatureReportSortsWithoutEffect
	FeatureCheckReplacementCounts
	FeatureCheckHaystackValues
	FeatureReportTooWideBools
	FeatureKeepArraysApart
	FeatureSealShapes
	FeatureReportCastKeys
	FeatureFollowResources
	FeatureCheckForeachReferences
	FeatureCheckDurations
	FeatureReportUnusedParameters
	FeatureReportImportedTemplates
	FeatureCheckWholeVersionRange
	FeatureReportBuiltinFailures
	FeatureCheckCallableUnions
	// FeatureInferFromValidParts infers as Psalm does from the parts of a type that an
	// operation is valid for. Only the Psalm rules set it: neither the default mode nor
	// the proof rules have it.
	FeatureInferFromValidParts
	FeatureReportConditionsOnce
	FeatureCheckPlaceholderValues
	FeatureCheckPlaceholdersStrictly
	FeatureCheckAbstractInstantiation
	FeatureCheckInternalUsage
	// FeatureTrustCallables keeps what is known of $this when a callable the
	// analyzer cannot see runs.
	FeatureTrustCallables
	FeatureCheckListsAmongShapes
	FeatureCheckSpreadKeys
	// FeatureInferUndeclared reads bodies for the types that neither native
	// declarations nor docblocks give. Configure sets it, EnableProofRules clears it.
	FeatureInferUndeclared
	// FeatureFixVersion takes PHP_VERSION_ID, PHP_VERSION and its parts to be those of the
	// codebase's version, so that a branch for another version never runs. Without it they
	// may be of any version, as the code may run on later ones too.
	FeatureFixVersion
)

const BleedingEdge = FeatureStaticVariablesFromUsages | FeatureClosureSignaturesFromUsages |
	FeatureCheckGenericIterableClasses | FeatureCheckSkippedGenericClasses | FeatureCheckMoreCastableFunctions |
	FeatureUnresolvedTemplateArguments | FeatureReportDeadWrites | FeatureCheckInstantiatedTypes |
	FeatureCheckAssertTags | FeatureCheckUnpackedKeys | FeatureCheckLoopConditions | FeatureReportPurityOverrides |
	FeatureCheckDynamicNames | FeatureReportUnnecessaryCoalesces | FeatureCheckSwitchCases |
	FeatureReportSortsWithoutEffect | FeatureCheckReplacementCounts | FeatureCheckHaystackValues | FeatureReportTooWideBools |
	FeatureKeepArraysApart | FeatureSealShapes | FeatureCheckForeachReferences | FeatureCheckDurations |
	FeatureReportUnusedParameters | FeatureReportImportedTemplates | FeatureCheckWholeVersionRange |
	FeatureCheckPlaceholderValues | FeatureCheckAbstractInstantiation | FeatureCheckInternalUsage

const strictFeatures = FeatureReportLoopOverwrites | FeatureReportMixedMissingReturn | FeatureReportMaybesInSignatures |
	FeatureIsolateLoopScopes | FeatureReportDynamicProperties | FeatureReportCastKeys |
	FeatureCheckPlaceholdersStrictly

const rejectsCastKeys = BleedingEdge | FeatureReportCastKeys

var featureCodes = [...]struct {
	feature Feature
	codes   codeSet
}{
	{FeatureCheckDynamicNames, codes(InvalidDynamicName)},
	{FeatureReportUnnecessaryCoalesces, codes(UnnecessaryCoalesce)},
	{FeatureCheckSwitchCases, codes(DuplicateSwitchCase, RedundantSwitchCase, ImpossibleSwitchCase)},
	{FeatureReportSortsWithoutEffect, codes(SortWithoutEffect)},
	{FeatureCheckReplacementCounts, codes(TooFewReplacements)},
	{FeatureCheckPlaceholderValues, codes(InvalidPlaceholderValue)},
	{FeatureCheckAbstractInstantiation, codes(AbstractNewStatic)},
	{FeatureCheckInternalUsage, codes(InternalUsage)},
	{FeatureCheckHaystackValues, codes(ImpossibleHaystackValue)},
	{FeatureReportTooWideBools, codes(TooWideBool)},
	{FeatureCheckForeachReferences, codes(ForeachReferenceOverwrite)},
	{FeatureCheckDurations, codes(InvalidDuration)},
	{FeatureReportUnusedParameters, codes(UnusedLocalParameter, UnusedLocalParameterFlow, UnusedConstructorParameterFlow, UnusedClosureUseFlow)},
	{FeatureCheckAssertTags, codes(WeakerAssertTag)},
}

// Extender makes the extensions of an analyzer. It is called once for each.
type Extender func() Extensions

// Config tells what an analyzer reports and how it infers. Configure gives that of a level.
type Config struct {
	Severities [MaxCodes]Severity
	Strict     Strictness
	Features   Feature
	Extenders  []Extender
	Pragmas    Pragmas
	Analysed   func(path string) bool
	// Load gives the file at a path for its bodies to be read, or an empty Input
	// when only the declarations of it are kept.
	Load func(path string) Input
	// Lend lends an analyzer of the same configuration to trace what a file uses that was
	// inspected before, and gives false if the file changed since. Without it a new one is
	// made each time, and nothing may change the codebase meanwhile.
	Lend func(in Input, use func(*Analyzer)) bool
	// Asked is told of each file that code of another file asks something, also when
	// the bodies asked for are not at hand. What is found in a file rests on what its
	// asks give. Bodies rest on what their file asks in turn, and what they do does not.
	// Analyzers on several goroutines may call it at once, and more than once for the
	// same files.
	Asked func(by, of string, ask Ask)
	// Inferences are kept for all analyzers that are given them, also over changes of the
	// codebase, after which Inferences.Forget is to be told of the files that rest on
	// those. Without them what is inferred lives until a declaration changes.
	Inferences *Inferences
}

// Configure gives the rules of a PHPStan level, reported as errors, with inference on.
func Configure(level Level) Config {
	c := Config{Pragmas: AllPragmas, Features: FeatureInferUndeclared}
	for code := range registeredCodes() {
		if codeTable[code].level <= level {
			c.Severities[code] = Error
		}
	}
	if level >= maybesLevel {
		c.Strict |= StrictMaybes
	}
	if level >= nullsLevel {
		c.Strict |= StrictNulls
	}
	if level >= mixedLevel {
		c.Strict |= StrictMixed
	}
	if level >= implicitMixedLevel {
		c.Strict |= StrictImplicitMixed
	}
	return c
}

// EnableStrictRules adds the rules of phpstan-strict-rules.
func (c *Config) EnableStrictRules() {
	c.Features |= strictFeatures
	c.enableGroup(strictRules)
}

// EnablePsalmRules adds the rules that Psalm has and PHPStan lacks.
func (c *Config) EnablePsalmRules() {
	c.Features |= FeatureReportPurityOverrides | FeatureFollowResources | FeatureCheckForeachReferences |
		FeatureReportMagicMethods | FeatureReportMagicProperties | FeatureReportBuiltinFailures | FeatureCheckCallableUnions |
		FeatureInferFromValidParts | FeatureReportConditionsOnce | FeatureCheckInstantiatedTypes | FeatureCheckListsAmongShapes |
		FeatureCheckSpreadKeys
	c.Extenders = append(slices.Clone(c.Extenders), RuntimeValues)
	c.enableGroup(psalmRules)
	c.Severities[DeprecatedUsage] = Error
}

func (c *Config) enableGroup(group Level) {
	for code := range registeredCodes() {
		if codeTable[code].level == group {
			c.Severities[code] = Error
		}
	}
}

const setWords = MaxCodes / wordBits

const wordBits = 64

type codeSet [setWords]uint64

func (s codeSet) has(c Code) bool { return s[c/wordBits]&(1<<(c%wordBits)) != 0 }

func (s *codeSet) add(c Code) { s[c/wordBits] |= 1 << (c % wordBits) }

func (s codeSet) union(o codeSet) codeSet {
	for i := range s {
		s[i] |= o[i]
	}
	return s
}

func (s codeSet) without(o codeSet) codeSet {
	for i := range s {
		s[i] &^= o[i]
	}
	return s
}

func (s codeSet) intersects(o codeSet) bool {
	for i := range s {
		if s[i]&o[i] != 0 {
			return true
		}
	}
	return false
}

func codes(cs ...Code) codeSet {
	var s codeSet
	for _, c := range cs {
		s.add(c)
	}
	return s
}

func (c *Config) extensions() Extensions {
	sets := make([]Extensions, len(c.Extenders))
	for i, extend := range c.Extenders {
		sets[i] = extend()
	}
	return join(sets...)
}

func (c *Config) enabled() codeSet {
	var s codeSet
	for code, severity := range c.Severities {
		if severity != Off {
			s.add(Code(code))
		}
	}
	for _, gated := range featureCodes {
		if c.Features&gated.feature == 0 {
			s = s.without(gated.codes)
		}
	}
	return s
}
