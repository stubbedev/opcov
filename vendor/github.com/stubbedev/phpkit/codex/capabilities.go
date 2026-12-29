package codex

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/token"
)

// Capabilities is a set of what code that is declared to be pure to some degree may still do.
type Capabilities uint16

const (
	ReadsProperties Capabilities = 1 << iota
	WritesOwnProperties
	WritesProperties
	ReadsGlobals
	WritesGlobals
	WritesCaches
	WritesReferences
	DoesIO
	ReadsTime
	Restricted
	UnresolvedCapabilities

	Unrestricted = Restricted - 1
)

const (
	nameReadsProperties   = "read-props"
	nameWritesOwn         = "write-this-props"
	nameWritesProperties  = "write-props"
	nameReadsGlobals      = "read-globals"
	nameWritesGlobals     = "write-globals"
	nameWritesReferences  = "write-refs"
	nameDoesIO            = "io"
	nameReadsTime         = "time"
	nameWritesCaches      = "write-caches"
	externallyMutable     = ReadsProperties | WritesOwnProperties | WritesReferences
	capabilitiesSeparator = " \t\r\n"
)

var capabilityNames = map[string]Capabilities{
	phpdoc.TagPure.String(): 0, nameReadsProperties: ReadsProperties, nameWritesOwn: WritesOwnProperties, nameWritesProperties: WritesProperties,
	nameReadsGlobals: ReadsGlobals, nameWritesGlobals: WritesGlobals | WritesCaches, nameWritesReferences: WritesReferences, nameDoesIO: DoesIO,
	nameReadsTime: ReadsTime, nameWritesCaches: WritesCaches, phpdoc.TagImpure.String(): Unrestricted,
}

var capabilityTags = [...]struct {
	tag    phpdoc.TagKind
	allows Capabilities
}{
	{phpdoc.TagPure, 0},
	{phpdoc.TagImmutable, ReadsProperties},
	{phpdoc.TagMutationFree, ReadsProperties},
	{phpdoc.TagExternalMutationFree, externallyMutable},
	{phpdoc.TagMutable, Unrestricted},
}

var capabilityAttributes = map[string]Capabilities{
	token.ToLowerASCII(token.TextPsalmImmutable): ReadsProperties, token.ToLowerASCII(token.TextJetBrainsImmutable): ReadsProperties,
	token.ToLowerASCII(token.TextPsalmExternalMutationFree): externallyMutable,
}

func (s *scanner) attributeCapabilities(groups ast.Nodes[ast.AttributeGroup]) Capabilities {
	for _, g := range groups.All() {
		for _, attr := range g.Attrs().All() {
			if allows, ok := capabilityAttributes[string(s.lowered(s.attributeName(attr)))]; ok {
				return allows | Restricted
			}
		}
	}
	return 0
}

func (c Capabilities) Allowed() Capabilities {
	if c&Restricted == 0 {
		return Unrestricted
	}
	return c &^ Restricted
}

func (c Capabilities) Allows(other Capabilities) bool {
	return (c|other)&UnresolvedCapabilities != 0 || other.Allowed()&^c.Allowed() == 0
}

func capabilities(doc *phpdoc.Doc, src string) Capabilities {
	for _, t := range capabilityTags {
		for range doc.TagsOf(t.tag) {
			return t.allows | Restricted
		}
	}
	return namedCapabilities(doc, src)
}

// memberCapabilities leaves out what the flags of a member say already.
func memberCapabilities(doc *phpdoc.Doc, src string) Capabilities {
	for range doc.TagsOf(phpdoc.TagExternalMutationFree) {
		return externallyMutable | Restricted
	}
	return namedCapabilities(doc, src)
}

func namedCapabilities(doc *phpdoc.Doc, src string) Capabilities {
	var allows Capabilities
	for t := range doc.TagsOf(phpdoc.TagCapabilities) {
		listed, ok := listedCapabilities(src[t.Name.End:t.Span.End])
		if !ok {
			return Restricted | UnresolvedCapabilities
		}
		allows |= listed | Restricted
	}
	return allows
}

func listedCapabilities(text string) (Capabilities, bool) {
	text = strings.TrimLeft(text, capabilitiesSeparator)
	if end := strings.IndexAny(text, capabilitiesSeparator); end >= 0 {
		text = text[:end]
	}
	var allows Capabilities
	for name := range strings.SplitSeq(text, phpdoc.TextUnion) {
		listed, ok := capabilityNames[name]
		if !ok {
			return 0, false
		}
		allows |= listed
	}
	return allows, true
}

type Templating uint8

const ConsistentTemplates Templating = 1

func templating(doc *phpdoc.Doc) Templating {
	for range doc.TagsOf(phpdoc.TagConsistentTemplates) {
		return ConsistentTemplates
	}
	return 0
}
