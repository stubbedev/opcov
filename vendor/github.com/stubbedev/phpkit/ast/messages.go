package ast

const (
	ClosedMessage          = "ast: syntax tree used after Close"
	msgListIndexOutOfRange = "ast: list index %d out of range [0,%d)"
	msgNodeOutOfRange      = "ast: node %d out of range [0,%d)"
	msgListsInterleaved    = "ast: list %d used while list %d is open"
	msgGraftOutside        = "ast: grafted subtree refers to %d outside [%d,%d)"

	errSyntax = "%s:%d:%d: %s"

	errAllocatingTree = "allocating a syntax tree of %d nodes: %w"
	errFreeingTree    = "freeing the syntax tree: %w"
	errFreeingBuilder = "freeing a syntax tree builder: %w"
	errAddingNodes    = "adding %d nodes: %w"
	errAddingWords    = "adding %d words of node data: %w"
	errAddingDoc      = "adding a doc comment: %w"
	errAddingParens   = "adding %d parenthesized spans: %w"

	errEncoding            = "writing a syntax tree of %d nodes: %w"
	errDecodingHeader      = "reading a syntax tree header: %w"
	errDecodingDiagnostics = "reading %d bytes of diagnostics: %w"
	errDecodingTree        = "reading a syntax tree of %d nodes: %w"
)
