package filter

import (
	"iter"
	"runtime"
	"strings"
)

const (
	none               = ""
	collectIniName     = "opcov.collect_paths"
	excludeIniName     = "opcov.exclude_paths"
	listfileMarker     = "@"
	inlineSeparator    = ":"
	listfileSeparator  = "\n"
	caseInsensitiveOS  = "darwin"
	textNotCollected   = "not in " + collectIniName
	textExcludedByPath = "excluded by " + excludeIniName + " entry "
	textExcludedByPat  = "matched by opcov.exclude_pattern"
	textPatternFailed  = "opcov.exclude_pattern failed to match against its resolved path"
	textStreamWrapper  = "loaded through a stream wrapper, which is not selectable by path"
	textUnresolvable   = "its path cannot be resolved to an existing file"
)

type PathSetting uint8

const (
	Collect PathSetting = iota
	Exclude
)

func (s PathSetting) IniName() string {
	if s == Collect {
		return collectIniName
	}
	return excludeIniName
}

type CaseSensitivity uint8

const (
	Sensitive CaseSensitivity = iota
	Insensitive
)

func HostCase() CaseSensitivity {
	if runtime.GOOS == caseInsensitiveOS {
		return Insensitive
	}
	return Sensitive
}

type ReadListfile func(path string) (string, error)

type Realpath func(path string) (string, error)

func ParseSelection(collect, exclude string, read ReadListfile) (UnresolvedSelection, error) {
	collected, err := parseSetting(Collect, collect, read)
	if err != nil {
		return UnresolvedSelection{}, err
	}
	excluded, err := parseSetting(Exclude, exclude, read)
	if err != nil {
		return UnresolvedSelection{}, err
	}
	return UnresolvedSelection{collect: collected, exclude: excluded}, nil
}

func parseSetting(setting PathSetting, value string, read ReadListfile) ([]string, error) {
	listfile, isListfile := strings.CutPrefix(strings.TrimSpace(value), listfileMarker)
	if !isListfile {
		return splitEntries(listfile, inlineSeparator), nil
	}
	listfile = strings.TrimSpace(listfile)
	if len(listfile) == 0 {
		return nil, MissingListfileNameError{Setting: setting}
	}
	contents, err := read(listfile)
	if err != nil {
		return nil, ListfileUnreadableError{Setting: setting, Listfile: listfile, Err: err}
	}
	entries := splitEntries(contents, listfileSeparator)
	if len(entries) == 0 {
		return nil, EmptyListfileError{Setting: setting, Listfile: listfile}
	}
	return entries, nil
}

func splitEntries(text, separator string) []string {
	var entries []string
	for entry := range strings.SplitSeq(text, separator) {
		if entry = strings.TrimSpace(entry); len(entry) != 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}

type UnresolvedSelection struct {
	collect []string
	exclude []string
}

func SelectionFromEntries(collect, exclude []string) UnresolvedSelection {
	return UnresolvedSelection{collect: collect, exclude: exclude}
}

func (s UnresolvedSelection) Entries() iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, entries := range [...][]string{s.collect, s.exclude} {
			for _, entry := range entries {
				if !yield(entry) {
					return
				}
			}
		}
	}
}

func (s UnresolvedSelection) CollectEntries() []string {
	return s.collect
}

func (s UnresolvedSelection) ExcludeEntries() []string {
	return s.exclude
}

func (s UnresolvedSelection) Resolve(realpath Realpath, sensitivity CaseSensitivity) (Selection, error) {
	collected, err := resolveSetting(Collect, s.collect, realpath, sensitivity)
	if err != nil {
		return Selection{}, err
	}
	excluded, err := resolveSetting(Exclude, s.exclude, realpath, sensitivity)
	if err != nil {
		return Selection{}, err
	}
	return Selection{collect: collected, exclude: excluded}, nil
}

func resolveSetting(setting PathSetting, entries []string, realpath Realpath, sensitivity CaseSensitivity) (pathSet, error) {
	set := newPathSet(sensitivity)
	for _, entry := range entries {
		resolved, err := realpath(entry)
		if err != nil {
			return pathSet{}, EntryUnresolvableError{Setting: setting, Entry: entry, Err: err}
		}
		if !isCanonical(resolved) {
			return pathSet{}, NotCanonicalError{Setting: setting, Entry: entry, Resolved: resolved}
		}
		set.insert(resolved)
	}
	return set, nil
}

func isCanonical(path string) bool {
	if !strings.HasPrefix(path, rootComponent) {
		return false
	}
	for component := range components(path) {
		if component == parentComponent {
			return false
		}
	}
	return true
}

type Selection struct {
	collect pathSet
	exclude pathSet
}

type compiledKind uint8

const (
	compiledPath compiledKind = iota
	compiledStreamWrapper
	compiledUnresolvable
)

type CompiledFile struct {
	kind compiledKind
	name string
}

func ResolvedFile(path string) CompiledFile {
	return CompiledFile{kind: compiledPath, name: path}
}

func EvalFile(host string) CompiledFile {
	return CompiledFile{kind: compiledPath, name: host}
}

func StreamWrapperFile(name string) CompiledFile {
	return CompiledFile{kind: compiledStreamWrapper, name: name}
}

func UnresolvableFile(name string) CompiledFile {
	return CompiledFile{kind: compiledUnresolvable, name: name}
}

type PatternMatch uint8

const (
	Matched PatternMatch = iota
	Unmatched
	Failed
)

type SkipKind uint8

const (
	NotInCollectPaths SkipKind = iota
	ExcludedByPath
	ExcludedByPattern
	PatternFailed
	StreamWrapper
	Unresolvable
)

type SkipReason struct {
	Kind  SkipKind
	Entry string
}

func Skip(kind SkipKind) SkipReason {
	return SkipReason{Kind: kind}
}

func ExcludedBy(entry string) SkipReason {
	return SkipReason{Kind: ExcludedByPath, Entry: entry}
}

var skipTexts = [...]string{
	NotInCollectPaths: textNotCollected,
	ExcludedByPath:    textExcludedByPath,
	ExcludedByPattern: textExcludedByPat,
	PatternFailed:     textPatternFailed,
	StreamWrapper:     textStreamWrapper,
	Unresolvable:      textUnresolvable,
}

func (r SkipReason) String() string {
	return skipTexts[r.Kind] + r.Entry
}

func (s Selection) IsEmptyCollect() bool {
	return s.collect.isEmpty()
}

func (s Selection) Decide(file CompiledFile, pattern PatternMatch) (SkipReason, bool) {
	switch file.kind {
	case compiledStreamWrapper:
		return Skip(StreamWrapper), true
	case compiledUnresolvable:
		return Skip(Unresolvable), true
	case compiledPath:
	}
	if _, collected := s.collect.firstContaining(file.name); !collected {
		return Skip(NotInCollectPaths), true
	}
	if entry, excluded := s.exclude.firstContaining(file.name); excluded {
		return ExcludedBy(entry), true
	}
	switch pattern {
	case Matched:
		return Skip(ExcludedByPattern), true
	case Failed:
		return Skip(PatternFailed), true
	case Unmatched:
	}
	return SkipReason{}, false
}
