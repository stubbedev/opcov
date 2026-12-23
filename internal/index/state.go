package index

import (
	"syscall"
	"time"

	"github.com/stubbedev/phpkit/hostfs"
)

const settling = 2 * time.Second

type fileState struct{ size, modified, changed, inode uint64 }

func (s *fileState) parts() [4]*uint64 {
	return [...]*uint64{&s.size, &s.modified, &s.changed, &s.inode}
}

func (s fileState) settled() bool { return s != fileState{} }

func (s *snapshot) state(abs string) fileState {
	info, err := s.Stat(hostfs.Name(abs))
	if err != nil {
		return fileState{}
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileState{}
	}
	changed := changedAt(stat)
	if s.taken.Sub(changed) < settling {
		return fileState{}
	}
	return fileState{size: uint64(info.Size()), modified: uint64(info.ModTime().UnixNano()), changed: uint64(changed.UnixNano()), inode: stat.Ino}
}
