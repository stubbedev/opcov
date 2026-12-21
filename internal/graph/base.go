package graph

import (
	"fmt"
	"maps"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	errBinary      = "cannot rebuild the base version of %s: the diff shows a binary change"
	errHeadMissing = "cannot rebuild the base version of %s: the diff changes it, but the head has no such file"
)

func shown(file changes.FilePatch) string {
	if file.New != "" {
		return file.New
	}
	return file.Old
}

func BaseOverlay(patch changes.Patch, head map[string]index.Overlaid, read func(path string) ([]byte, error)) (map[string]index.Overlaid, error) {
	overlay := make(map[string]index.Overlaid, len(head))
	maps.Copy(overlay, head)
	for _, file := range patch {
		if !scripts.IsPHP(file.Old) && !scripts.IsPHP(file.New) {
			continue
		}
		if file.Binary {
			return nil, fmt.Errorf(errBinary, shown(file))
		}
		if scripts.IsPHP(file.New) && file.New != file.Old {
			overlay[file.New] = index.Absent()
		}
		if !scripts.IsPHP(file.Old) {
			continue
		}
		var current []byte
		if file.New != "" {
			contents, err := headContents(head, file.New, read)
			if err != nil {
				return nil, err
			}
			current = contents
		}
		base, err := changes.Original(current, file.Hunks)
		if err != nil {
			return nil, fmt.Errorf(changes.ErrRebuild, file.Old, err)
		}
		overlay[file.Old] = index.Contents(base)
	}
	return overlay, nil
}

func headContents(head map[string]index.Overlaid, path string, read func(path string) ([]byte, error)) ([]byte, error) {
	entry, overlaid := head[path]
	if !overlaid {
		return read(path)
	}
	contents, present := entry.Read()
	if !present {
		return nil, fmt.Errorf(errHeadMissing, path)
	}
	return contents, nil
}

func HeadChanges(patch changes.Patch) []changes.File {
	files := changes.OfPatch(patch)
	for _, file := range patch {
		if !file.Binary && file.New != "" {
			files = append(files, changes.File{Path: file.New})
		}
	}
	return changes.Union(files)
}

func BaseChanges(patch changes.Patch) []changes.File {
	var files []changes.File
	for _, file := range patch {
		if !file.Binary && file.Old != "" {
			files = append(files, changes.BaseChange(file.Old, file.Hunks))
		}
	}
	return changes.Union(files)
}
