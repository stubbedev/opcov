package analyzer

import "slices"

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

type Strictness uint8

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
	// StrictNativeBranches checks a branch that only doc types rule out with
	// the native types its variables have there.
	StrictNativeBranches
)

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
	FeatureIgnoreClosedResources
	FeatureCheckForeachReferences
	FeatureCheckDurations
	FeatureReportUnusedParameters
	FeatureReportImportedTemplates
	FeatureCheckWholeVersionRange
	FeatureReportBuiltinFailures
	FeatureCheckCallableUnions
	FeatureInferFromValidParts
	FeatureReportConditionsOnce
	FeatureCheckPlaceholderValues
	FeatureCheckPlaceholdersStrictly
	FeatureCheckAbstractInstantiation
	FeatureCheckInternalUsage
	// FeatureTrustCallables keeps what is known of $this when a callable the
	// analyzer cannot see runs.
	FeatureTrustCallables
	// FeatureCheckListsAmongShapes reports an item that a shape holds and a list
	// in union with it may lack.
	FeatureCheckListsAmongShapes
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

type Extender func() Extensions

type Config struct {
	Severities [MaxCodes]Severity
	Strict     Strictness
	Features   Feature
	Extenders  []Extender
	Pragmas    Pragmas
	Analysed   func(path string) bool
	Load       func(path string) Input
}

func Configure(level Level) Config {
	c := Config{Pragmas: AllPragmas}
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

func (c *Config) EnableStrictRules() {
	c.Features |= strictFeatures
	c.enableGroup(strictRules)
}

func (c *Config) EnablePsalmRules() {
	c.Features |= FeatureReportPurityOverrides | FeatureIgnoreClosedResources | FeatureCheckForeachReferences |
		FeatureReportMagicMethods | FeatureReportMagicProperties | FeatureReportBuiltinFailures | FeatureCheckCallableUnions |
		FeatureInferFromValidParts | FeatureReportConditionsOnce | FeatureCheckInstantiatedTypes | FeatureCheckListsAmongShapes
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
