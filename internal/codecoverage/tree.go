package codecoverage

import (
	"path"
	"slices"
	"strings"
)

const (
	pathSeparator    = "/"
	currentDirectory = "."
	rootID           = "index"
	idSeparator      = "/"
	driveColon       = ":"
	driveUnderscore  = "_"
)

type Directory struct {
	Name        string
	ID          string
	Path        string
	Directories []*Directory
	Files       []*Entry
	Totals      Totals
}

type Entry struct {
	Name     string
	ID       string
	Path     string
	Relative string
	Index    int
	Totals   Totals
	parents  []*Directory
}

type Tree struct {
	Root    *Directory
	Entries []*Entry
	Ordered []*Entry
}

func commonRoot(paths []string) (string, []string) {
	if len(paths) == 1 {
		return path.Dir(paths[0]), []string{path.Base(paths[0])}
	}
	parts := make([][]string, len(paths))
	for index, each := range paths {
		parts[index] = strings.Split(each, pathSeparator)
		if parts[index][0] == "" {
			parts[index][0] = pathSeparator
		}
	}
	var common strings.Builder
	for len(parts[0]) > 0 {
		first := parts[0][0]
		if slices.ContainsFunc(parts, func(each []string) bool { return len(each) == 0 || each[0] != first }) {
			break
		}
		if first == pathSeparator {
			common.WriteString(first)
		} else {
			common.WriteString(first + pathSeparator)
		}
		for index := range parts {
			parts[index] = parts[index][1:]
		}
	}
	relative := make([]string, len(paths))
	for index, each := range parts {
		relative[index] = strings.Join(each, pathSeparator)
		if relative[index] == "" {
			relative[index] = paths[index]
		}
	}
	root := strings.TrimSuffix(common.String(), pathSeparator)
	if common.Len() == 0 {
		root = ""
	}
	return root, relative
}

func nodeName(name string) string {
	return strings.TrimSuffix(name, pathSeparator)
}

func childID(parent *Directory, name string) string {
	if parent.ID == rootID {
		return strings.ReplaceAll(name, driveColon, driveUnderscore)
	}
	return parent.ID + idSeparator + name
}

func (d *Directory) directory(name string) *Directory {
	for _, existing := range d.Directories {
		if existing.Name == name {
			return existing
		}
	}
	child := &Directory{Name: name, ID: childID(d, name), Path: d.Path + pathSeparator + name}
	d.Directories = append(d.Directories, child)
	return child
}

func (t Tree) Record(index int, totals Totals) {
	entry := t.Entries[index]
	entry.Totals = totals
	for _, parent := range entry.parents {
		parent.Totals.Absorb(totals)
	}
}

func NewTree(paths []string) Tree {
	order := make([]int, len(paths))
	for index := range order {
		order[index] = index
	}
	slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(paths[a], paths[b]) })
	sorted := make([]string, len(order))
	for position, index := range order {
		sorted[position] = paths[index]
	}
	tree := Tree{Entries: make([]*Entry, len(paths))}
	if len(paths) == 0 {
		tree.Root = &Directory{Name: currentDirectory, ID: rootID, Path: currentDirectory}
		return tree
	}
	common, relative := commonRoot(sorted)
	if common == "" {
		common = currentDirectory
	}
	root := nodeName(common)
	tree.Root = &Directory{Name: root, ID: rootID, Path: root}
	for position, index := range order {
		segments := strings.Split(relative[position], pathSeparator)
		parent := tree.Root
		parents := []*Directory{parent}
		for _, segment := range segments[:len(segments)-1] {
			parent = parent.directory(segment)
			parents = append(parents, parent)
		}
		name := segments[len(segments)-1]
		entry := &Entry{Name: name, ID: childID(parent, name), Path: parent.Path + pathSeparator + name, Relative: relative[position], Index: index, parents: parents}
		parent.Files = append(parent.Files, entry)
		tree.Entries[index] = entry
		tree.Ordered = append(tree.Ordered, entry)
	}
	return tree
}
