package index

import (
	"slices"

	"github.com/stubbedev/opcov/internal/target"
)

func (x *Index) Members(path string) Members {
	source, ok := x.Source(path)
	if !ok {
		return Members{}
	}
	members := source.Members()
	template, ok := x.views.Template(path)
	if !ok {
		return members
	}
	name, named := template.PrimaryName()
	if !named {
		return members
	}
	classLines, _ := template.ClassLines()
	members.Found = append(
		slices.DeleteFunc(members.Found, func(m Member) bool { return m.Last > classLines }),
		Member{Path: path, First: 1, Last: template.Lines(), Target: target.Target{Kind: target.View, Member: name}},
	)
	return members
}

func (x *Index) LineCount(path string) (uint32, bool) {
	if template, ok := x.views.Template(path); ok {
		return template.Lines(), true
	}
	source, ok := x.Source(path)
	if !ok {
		return 0, false
	}
	return source.LineCount(), true
}
