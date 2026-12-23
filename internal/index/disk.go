package index

import (
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/stubbedev/phpkit/hostfs"

	"github.com/stubbedev/opcov/internal/scripts"
)

type disk interface {
	fs.FS
	phpFiles(entry string) []string
}

type liveDisk struct{ fs.FS }

func (d liveDisk) phpFiles(entry string) []string {
	var files []string
	_ = hostfs.Walk(d.FS, entry, func(abs string, dir bool) bool {
		if !dir && scripts.IsPHP(abs) {
			files = append(files, strings.Clone(abs))
		}
		return true
	})
	return files
}

type memo[V any] struct {
	mu    sync.RWMutex
	known map[string]V
}

func (m *memo[V]) of(key string, find func() V) V {
	m.mu.RLock()
	v, ok := m.known[key]
	m.mu.RUnlock()
	if ok {
		return v
	}
	v = find()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.known == nil {
		m.known = map[string]V{}
	}
	m.known[key] = v
	return v
}

type stated struct {
	info fs.FileInfo
	err  error
}

type listed struct {
	entries []fs.DirEntry
	err     error
}

type heldFS struct {
	fs.FS
	texts map[string]string
}

func (h heldFS) ReadFile(name string) ([]byte, error) {
	if text, ok := h.texts[name]; ok {
		return []byte(text), nil
	}
	return fs.ReadFile(h.FS, name)
}

func (h heldFS) Stat(name string) (fs.FileInfo, error) { return fs.Stat(h.FS, name) }

func (h heldFS) ReadDir(name string) ([]fs.DirEntry, error) { return fs.ReadDir(h.FS, name) }

type snapshot struct {
	taken    time.Time
	live     liveDisk
	stats    memo[stated]
	listings memo[listed]
	walks    memo[[]string]
}

func newSnapshot() *snapshot { return &snapshot{taken: time.Now(), live: liveDisk{hostfs.OS()}} }

func (s *snapshot) phpFiles(entry string) []string {
	return s.walks.of(entry, func() []string { return s.live.phpFiles(entry) })
}

func (s *snapshot) Open(name string) (fs.File, error) { return s.live.Open(name) }

func (s *snapshot) ReadFile(name string) ([]byte, error) { return fs.ReadFile(s.live.FS, name) }

func (s *snapshot) Stat(name string) (fs.FileInfo, error) {
	found := s.stats.of(name, func() stated {
		info, err := fs.Stat(s.live.FS, name)
		return stated{info, err}
	})
	return found.info, found.err
}

func (s *snapshot) ReadDir(name string) ([]fs.DirEntry, error) {
	found := s.listings.of(name, func() listed {
		entries, err := fs.ReadDir(s.live.FS, name)
		return listed{entries, err}
	})
	return found.entries, found.err
}
