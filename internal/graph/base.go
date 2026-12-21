package graph

import (
	"fmt"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const errBinary = "cannot rebuild the base version of %s: the diff shows a binary change"

func shown(file changes.FilePatch) string {
	if file.New != "" {
		return file.New
	}
	return file.Old
}

func BaseOverlay(patch changes.Patch, read func(path string) ([]byte, error)) (map[string]index.Overlaid, error) {
	overlay := map[string]index.Overlaid{}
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
			contents, err := read(file.New)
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
