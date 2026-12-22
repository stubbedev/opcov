package targeting

import (
	"path/filepath"
	"strings"

	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/codecoverage"
	"github.com/stubbedev/opcov/internal/codecoverage/analysis"
)

const namespaceSeparator = `\`

type File struct {
	Path  string
	Found analysis.Result
}

type unitSpan struct {
	name string
	span
}

type Sources struct {
	directories []string
	files       map[string]Spans
	named       map[kind]*index
	parents     map[string]string
	units       map[string][]unitSpan
}

func NewSources(files []File, directories []string) *Sources {
	s := &Sources{
		directories: directories,
		files:       make(map[string]Spans, len(files)),
		named:       make(map[kind]*index),
		parents:     make(map[string]string),
		units:       make(map[string][]unitSpan, len(files)),
	}
	for _, each := range []kind{classKind, extendingKind, implementingKind, traitKind, methodKind, functionKind, namespaceKind} {
		s.named[each] = newIndex()
	}
	for _, file := range files {
		s.files[file.Path] = Spans{{first: 1, last: file.Found.Lines.Lines}}
		for _, trait := range file.Found.Traits {
			s.declareUnit(traitKind, file.Path, trait)
		}
	}
	traits := s.named[traitKind]
	for _, file := range files {
		for _, trait := range file.Found.Traits {
			s.absorbTraits(traits.declare(trait.NamespacedName), trait)
		}
	}
	for _, file := range files {
		s.declareClassesAndFunctions(file)
	}
	for _, file := range files {
		for _, class := range file.Found.Classes {
			s.inherit(file.Path, class)
		}
	}
	return s
}

func (s *Sources) declareNamespace(path, namespace string, lines span) {
	if namespace == "" {
		return
	}
	parts := strings.Split(namespace, namespaceSeparator)
	for count := range parts {
		s.named[namespaceKind].declare(strings.Join(parts[:count+1], namespaceSeparator)).add(path, lines)
	}
}

func (s *Sources) declareUnit(of kind, path string, unit analysis.Unit) {
	lines := span{first: unit.StartLine, last: unit.EndLine}
	s.declareNamespace(path, unit.Namespace, lines)
	s.named[of].declare(unit.NamespacedName).add(path, lines)
	for _, method := range unit.Methods {
		s.declareCallable(methodKind, path, unit.NamespacedName+token.TextDoubleColon+method.Name, span{first: method.StartLine, last: method.EndLine})
	}
}

func (s *Sources) declareCallable(of kind, path, name string, lines span) {
	s.named[of].declare(name).add(path, lines)
	s.units[path] = append(s.units[path], unitSpan{name: name, span: lines})
}

func (s *Sources) absorbTraits(into Lines, unit analysis.Unit) {
	for _, trait := range unit.Traits {
		into.absorb(s.named[traitKind].lines[trait])
	}
}

func (s *Sources) declareClassesAndFunctions(file File) {
	for _, each := range file.Found.Interfaces {
		s.named[implementingKind].declare(each)
	}
	for _, class := range file.Found.Classes {
		s.declareUnit(classKind, file.Path, class)
		s.absorbTraits(s.named[classKind].declare(class.NamespacedName), class)
		s.named[extendingKind].declare(class.NamespacedName)
		s.parents[class.NamespacedName] = class.Parent
	}
	for _, function := range file.Found.Functions {
		lines := span{first: function.StartLine, last: function.EndLine}
		s.declareNamespace(file.Path, function.Namespace, lines)
		s.declareCallable(functionKind, file.Path, function.NamespacedName, lines)
	}
}

func (s *Sources) inherit(path string, class analysis.Unit) {
	lines := span{first: class.StartLine, last: class.EndLine}
	for _, each := range class.Interfaces {
		if implementing, declared := s.named[implementingKind].lines[each]; declared {
			implementing.add(path, lines)
		}
	}
	for _, ancestor := range s.ancestors(class.NamespacedName) {
		inherited, declared := s.named[classKind].lines[ancestor]
		if !declared {
			return
		}
		s.named[classKind].lines[class.NamespacedName].absorb(inherited)
		s.named[extendingKind].lines[ancestor].add(path, lines)
	}
}

func (s *Sources) ancestors(class string) []string {
	var found []string
	seen := map[string]bool{class: true}
	for parent := s.parents[class]; parent != "" && !seen[parent]; parent = s.parents[parent] {
		seen[parent] = true
		found = append(found, parent)
	}
	return found
}

var (
	comparatorName  = codecoverage.ComparatorClass[strings.LastIndex(codecoverage.ComparatorClass, namespaceSeparator)+1:]
	comparatorSpace = strings.TrimSuffix(codecoverage.ComparatorClass, comparatorName)
)

func (s *Sources) comparator(class string) bool {
	for _, ancestor := range s.ancestors(class) {
		if strings.HasPrefix(ancestor, comparatorSpace) && strings.HasSuffix(ancestor, comparatorName) {
			return true
		}
	}
	return false
}

func (s *Sources) unit(path string, line int) (string, bool) {
	name, found := "", false
	for _, each := range s.units[path] {
		if each.first <= line && line <= each.last {
			name, found = each.name, true
		}
	}
	return name, found
}

func (s *Sources) lines(target Target) (Lines, bool) {
	if target.onDisk() {
		return s.under(target)
	}
	declared := s.named[target.kind]
	if lines := declared.lines[target.name]; len(lines) > 0 {
		return lines, true
	}
	for _, name := range declared.order {
		if lines := declared.lines[name]; len(lines) > 0 && token.EqualFoldASCII(name, target.name) {
			return lines, true
		}
	}
	return nil, false
}

func (s *Sources) under(target Target) (Lines, bool) {
	found := make(Lines)
	for path, spans := range s.files {
		var admitted bool
		switch target.kind {
		case fileKind:
			admitted = path == target.name
		case directoryKind:
			admitted = filepath.Dir(path) == target.name
		default:
			admitted = within(target.name, path)
		}
		if admitted {
			found.add(path, spans...)
		}
	}
	return found, len(found) > 0
}

func within(directory, path string) bool {
	return strings.HasPrefix(path, directory+string(filepath.Separator))
}

func (s *Sources) firstParty(target Target) bool {
	if target.kind == fileKind {
		_, collected := s.files[target.name]
		return collected
	}
	for _, directory := range s.directories {
		if target.name == directory || within(directory, target.name) {
			return true
		}
	}
	return false
}
