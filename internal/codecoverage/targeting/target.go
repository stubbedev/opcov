package targeting

import "github.com/stubbedev/opcov/internal/codecoverage/analysis"

const (
	attributes          = `PHPUnit\Framework\Attributes\`
	coversPrefix        = attributes + "Covers"
	usesPrefix          = attributes + "Uses"
	parameterClass      = "className"
	parameterMethod     = "methodName"
	parameterInterface  = "interfaceName"
	parameterTrait      = "traitName"
	parameterFunction   = "functionName"
	parameterNamespace  = "namespace"
	parameterPath       = "path"
	parameterDirectory  = "directory"
	descriptionSpacing  = " "
	invalidTargetSuffix = " is not a valid target for code coverage"
	foreignTargetSuffix = " is outside of the code that is configured to be first-party code using <source>, the attribute is ignored"
)

type kind uint8

const (
	classKind kind = iota
	extendingKind
	implementingKind
	traitKind
	methodKind
	functionKind
	namespaceKind
	fileKind
	directoryKind
	recursiveKind
)

type kindInfo struct {
	attribute   string
	description string
	parameters  []string
	releases    []analysis.Release
}

var (
	everyRelease = []analysis.Release{analysis.Release12, analysis.Release14}
	release14    = []analysis.Release{analysis.Release14}
)

var kinds = [...]kindInfo{
	classKind:        {attribute: "Class", description: "Class", parameters: []string{parameterClass}, releases: everyRelease},
	extendingKind:    {attribute: "ClassesThatExtendClass", description: "Classes that extend class", parameters: []string{parameterClass}, releases: everyRelease},
	implementingKind: {attribute: "ClassesThatImplementInterface", description: "Classes that implement interface", parameters: []string{parameterInterface}, releases: everyRelease},
	traitKind:        {attribute: "Trait", description: "Trait", parameters: []string{parameterTrait}, releases: everyRelease},
	methodKind:       {attribute: "Method", description: "Method", parameters: []string{parameterClass, parameterMethod}, releases: everyRelease},
	functionKind:     {attribute: "Function", description: "Function", parameters: []string{parameterFunction}, releases: everyRelease},
	namespaceKind:    {attribute: "Namespace", description: "Namespace", parameters: []string{parameterNamespace}, releases: everyRelease},
	fileKind:         {attribute: "File", description: "File", parameters: []string{parameterPath}, releases: release14},
	directoryKind:    {attribute: "Directory", description: "Directory", parameters: []string{parameterDirectory}, releases: release14},
	recursiveKind:    {attribute: "DirectoryRecursively", description: "Directory (recursively)", parameters: []string{parameterDirectory}, releases: release14},
}

type Target struct {
	kind kind
	name string
}

func (t Target) String() string {
	return kinds[t.kind].description + descriptionSpacing + t.name
}

func (t Target) onDisk() bool {
	return t.kind == fileKind || t.kind == directoryKind || t.kind == recursiveKind
}
