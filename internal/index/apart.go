package index

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/project"
)

const errUnscanned = "cannot read the class %s: %w"

var (
	errNoClass = errors.New("the index has not scanned it")
	errNoFile  = errors.New("no autoloaded file declares it")
)

func (x *Index) Consult(class string) error {
	if strings.HasPrefix(class, anonymousOpen) || x.hierarchy.Exists(class) {
		return nil
	}
	if _, ok := x.project.ClassFile(class); !ok {
		return fmt.Errorf(errUnscanned, class, errNoFile)
	}
	symbolsIndex := project.NewWithBuiltins(x.project.Autoload(), x.builtin.table)
	apart := codex.NewWithBuiltins(symbolsIndex, x.builtin.scan)
	var unscanned []string
	seen := map[string]bool{}
	for pending := []string{class}; len(pending) > 0; pending = pending[1:] {
		abs, ok := x.project.ClassFile(pending[0])
		if !ok || seen[abs] {
			continue
		}
		seen[abs] = true
		f, err := scan(x.project, visit{abs: abs, reach: declarations})
		if err != nil {
			return fmt.Errorf(errUnscanned, class, err)
		}
		symbolsIndex.Set(abs, f.table)
		apart.Set(abs, f.source.Scan)
		for declared := range f.source.Scan.Classes() {
			unscanned = append(unscanned, declared.Name())
			pending = append(pending, declared.Parent())
			pending = slices.AppendSeq(pending, declared.Interfaces())
			pending = slices.AppendSeq(pending, declared.Traits())
		}
	}
	x.hierarchy.consult(apart, unscanned)
	return nil
}

func (x *Index) Parsed(class string) (source *Source, release func() error, err error) {
	k, ok := x.hierarchy.Class(class)
	if !ok {
		return nil, kept, fmt.Errorf(errUnscanned, class, errNoClass)
	}
	if source, release, err = x.ParsedFile(k.Decl().File().Path()); err != nil {
		return nil, kept, fmt.Errorf(errUnscanned, class, err)
	}
	return source, release, nil
}

func (x *Index) ParsedFile(abs string) (source *Source, release func() error, err error) {
	if source, ok := x.Source(x.project.Relative(abs)); ok {
		return source, kept, nil
	}
	f, err := scan(x.project, visit{abs: abs, reach: everything})
	if err != nil {
		return nil, kept, err
	}
	return f.source, f.source.Tree().Close, nil
}

func kept() error { return nil }
