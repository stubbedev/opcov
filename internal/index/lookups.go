package index

import (
	"io/fs"
	"sync"
)

type nameSet struct{ names sync.Map }

func (s *nameSet) add(name string) { s.names.Store(name, struct{}{}) }

func (s *nameSet) has(name string) bool {
	_, ok := s.names.Load(name)
	return ok
}

type lookups struct {
	read, stated, listed nameSet
	variables            sync.Map
	disk                 *snapshot
}

type lookupFS struct {
	fs.FS
	lookups *lookups
}

func (l lookupFS) Open(name string) (fs.File, error) {
	l.lookups.read.add(name)
	return l.FS.Open(name)
}

func (l lookupFS) ReadFile(name string) ([]byte, error) {
	l.lookups.read.add(name)
	return fs.ReadFile(l.FS, name)
}

func (l lookupFS) Stat(name string) (fs.FileInfo, error) {
	l.lookups.stated.add(name)
	return fs.Stat(l.FS, name)
}

func (l lookupFS) ReadDir(name string) ([]fs.DirEntry, error) {
	l.lookups.listed.add(name)
	return fs.ReadDir(l.FS, name)
}
