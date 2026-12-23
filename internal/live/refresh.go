package live

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	composerLock    = "composer.lock"
	appConfig       = "config/app.php"
	configDirectory = "config"
	bootstrapApp    = "bootstrap/app.php"
	autoloadMaps    = "vendor/composer"

	reasonInput     = "%s changed"
	reasonBootstrap = "%s changed, which configures the application and the scripts it loads"
	reasonNotSource = "%s is not an indexed project source"
	reasonDeleted   = "%s was deleted"
	reasonEdit      = "%s: %s"
	errRead         = "cannot read %s: %w"
	errList         = "cannot list %s: %w"
	errEdit         = "cannot apply the edit of %s: %w"
)

var rebuildFiles = []string{index.RootManifest, composerLock, appConfig}

type Refresh interface{ refresh() }

type Unchanged struct{}

type Updated struct{ Files []string }

type Rebuild struct{ Reason string }

func (Unchanged) refresh() {}
func (Updated) refresh()   {}
func (Rebuild) refresh()   {}

type fingerprint struct {
	digest  [sha256.Size]byte
	present bool
}

type inputs map[string]fingerprint

func digest(path string) (fingerprint, error) {
	data, err := os.ReadFile(path) //nolint:gosec
	if errors.Is(err, fs.ErrNotExist) {
		return fingerprint{}, nil
	}
	if err != nil {
		return fingerprint{}, fmt.Errorf(errRead, path, err)
	}
	return fingerprint{digest: sha256.Sum256(data), present: true}, nil
}

func readInputs(root string, caches []string) (inputs, error) {
	found := inputs{}
	paths := make([]string, len(rebuildFiles))
	for i, file := range rebuildFiles {
		paths[i] = filepath.Join(root, file)
	}
	autoload := filepath.Join(root, autoloadMaps)
	entries, err := os.ReadDir(autoload)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf(errList, autoload, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			paths = append(paths, filepath.Join(autoload, entry.Name()))
		}
	}
	for _, path := range slices.Concat(paths, caches) {
		if found[path], err = digest(path); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func IsInput(root, abs string) bool {
	relative, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	relative = filepath.ToSlash(relative)
	return slices.Contains(rebuildFiles, relative) || filepath.ToSlash(filepath.Dir(relative)) == autoloadMaps
}

func Relevant(root, abs string) bool {
	return scripts.IsPHP(abs) || IsInput(root, abs)
}

func (l *Live) isInput(abs string) bool {
	return IsInput(l.project.Root(), abs) || slices.Contains(l.caches, abs)
}

func (l *Live) changedInput(paths []string) (string, error) {
	for _, path := range paths {
		if !l.isInput(path) {
			continue
		}
		now, err := digest(path)
		if err != nil {
			return "", err
		}
		if now != l.inputs[path] {
			return fmt.Sprintf(reasonInput, l.project.Relative(path)), nil
		}
	}
	return "", nil
}

func (l *Live) Refresh(paths []string) (Refresh, error) {
	paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return !Relevant(l.project.Root(), path) })
	slices.Sort(paths)
	paths = slices.Compact(paths)
	reason, err := l.changedInput(paths)
	if err != nil || reason != "" {
		return Rebuild{Reason: reason}, err
	}
	var updated []string
	for _, path := range paths {
		if l.isInput(path) {
			continue
		}
		edited, reason, err := l.edit(path)
		if err != nil || reason != "" {
			return Rebuild{Reason: reason}, err
		}
		if edited {
			updated = append(updated, l.project.Relative(path))
		}
	}
	if len(updated) == 0 {
		return Unchanged{}, nil
	}
	return Updated{Files: updated}, nil
}

func (l *Live) reads(abs string) bool {
	relative := l.project.Relative(abs)
	return l.index.Reads(abs) || l.project.Covers(abs) || l.index.Views().Holds(abs) || strings.HasPrefix(relative, configDirectory+"/") || slices.Contains(l.index.ScriptDirectories(), filepath.Dir(abs))
}

func (l *Live) edit(abs string) (bool, string, error) {
	relative := l.project.Relative(abs)
	if relative == bootstrapApp {
		return false, fmt.Sprintf(reasonBootstrap, relative), nil
	}
	source, ok := l.index.Source(relative)
	if !ok {
		if l.reads(abs) {
			return false, fmt.Sprintf(reasonNotSource, relative), nil
		}
		return false, "", nil
	}
	contents, err := os.ReadFile(abs) //nolint:gosec
	if errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Sprintf(reasonDeleted, relative), nil
	}
	if err != nil {
		return false, "", fmt.Errorf(errRead, abs, err)
	}
	if bytes.Equal(contents, []byte(source.Src)) {
		return false, "", nil
	}
	rebuild, err := l.searcher.Edit(relative, contents)
	if err != nil {
		return false, "", fmt.Errorf(errEdit, relative, err)
	}
	if rebuild != index.InPlace {
		return false, fmt.Sprintf(reasonEdit, relative, rebuild), nil
	}
	return true, "", nil
}
