package cache

const (
	errShortRead      = "%w: %w"
	errNotEncoded     = "not an encoded %s: %w"
	errByteOrder      = "written in another byte order: %w"
	errFormat         = "format %d, want %d: %w"
	errHeaderChecksum = "header checksum mismatch: %w"
	errBodyChecksum   = "checksum mismatch: %w"
	errSchema         = "written by another build: %w"
	errVersion        = "parsed for PHP %s, want %s: %w"
	errMode           = "parsed in mode %d, want %d: %w"
	errSource         = "parsed from other source: %w"
	msgPadded         = "cache: %v has padding at byte %d, which would encode whatever memory held before"
)
