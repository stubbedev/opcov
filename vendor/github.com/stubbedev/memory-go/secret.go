package memory

import (
	"errors"
	"fmt"
	"unsafe"
)

// Secret is memory for keys, passwords and what is derived from them. It has pages
// of its own outside the Go heap, so the garbage collector never copies it and no
// other allocation shares its pages. Close erases it before the pages are given back.
// On Linux it is left out of core dumps.
//
// Only the bytes themselves are kept that way: a string or a slice made from them by
// copying is ordinary memory. A Secret takes at least a page and a system call, so
// keep one for a key, not one for every byte string.
type Secret struct {
	p      unsafe.Pointer
	n      int
	size   int
	locked bool
}

// NewSecret returns n zero bytes. They may still be written to swap; call Lock
// before storing anything in them to prevent that.
func NewSecret(n int) (*Secret, error) {
	if n <= 0 {
		return nil, fmt.Errorf("memory: a secret of %d bytes: %w", n, errNoBytes)
	}
	size, err := pageRound(n)
	if err != nil {
		return nil, fmt.Errorf("memory: a secret of %d bytes: %w", n, err)
	}
	p, err := osMap(size)
	if err != nil {
		return nil, fmt.Errorf("memory: map a secret of %d bytes: %w", n, err)
	}
	if err := osExcludeFromDumps(p, size); err != nil {
		return nil, errors.Join(fmt.Errorf("memory: exclude a secret of %d bytes from core dumps: %w", n, err), osUnmap(p, size))
	}
	return &Secret{p: p, n: n, size: size}, nil
}

// Lock keeps the pages of s in memory until Close, so they are never written to
// swap. The system limits how much a process may lock, on Unix to RLIMIT_MEMLOCK:
// past it Lock returns an error and s stays usable but unlocked, which the caller
// either refuses or accepts. Hibernation writes locked pages to disk too. It panics
// if s is closed.
func (s *Secret) Lock() error {
	s.checkOpen()
	if err := osLock(s.p, s.size); err != nil {
		return fmt.Errorf("memory: lock a secret of %d bytes in memory: %w", s.n, err)
	}
	s.locked = true
	return nil
}

// Bytes returns the bytes of s, valid until Close. It panics if s is closed.
func (s *Secret) Bytes() []byte {
	s.checkOpen()
	return unsafe.Slice((*byte)(s.p), s.n)
}

// Closed reports whether s was closed, so that it holds nothing any more. The zero
// Secret is closed.
func (s *Secret) Closed() bool { return s.p == nil }

func (s *Secret) checkOpen() {
	if s.Closed() {
		panic("memory: use of a secret after it was closed")
	}
}

// Close erases s and gives its pages back, invalidating every slice of it. Closing
// twice does nothing.
func (s *Secret) Close() error { return s.release(osUnmap) }

func (s *Secret) release(unmap func(p unsafe.Pointer, size int) error) error {
	if s.Closed() {
		return nil
	}
	closing := *s
	*s = Secret{}
	clear(unsafe.Slice((*byte)(closing.p), closing.size))
	var errs []error
	if closing.locked {
		if err := osUnlock(closing.p, closing.size); err != nil {
			errs = append(errs, fmt.Errorf("memory: unlock a secret of %d bytes: %w", closing.n, err))
		}
	}
	if err := unmap(closing.p, closing.size); err != nil {
		errs = append(errs, fmt.Errorf("memory: unmap a secret of %d bytes: %w", closing.n, err))
	}
	return errors.Join(errs...)
}
