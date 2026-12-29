package project

const (
	errNotAbsolute = "workspace dir %s is not an absolute path"

	errAutoload = "loading the Composer autoload rules of %s: %w"
	errSources  = "listing the sources of %s: %w"
	errIndexing = "indexing the sources of %s: %w"

	errSupplied          = "project: parsing the supplied source of %s at %s: %w"
	errSuppliedElsewhere = "project: the source supplied at %s does not declare %s"
	errSuppliedBinding   = "project: the supplied source of %s at %s binds a closure into %s"
)
