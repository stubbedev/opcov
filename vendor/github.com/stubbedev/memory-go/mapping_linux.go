package memory

import (
	"fmt"
	"math"
)

// Resize makes m map n bytes from the same offset, on Linux only. The mapping may
// move, which invalidates every slice taken from it, but its pages stay resident, so
// following a file that grew costs no page faults for the bytes already used. Resize
// the file first: bytes past its end fault. On error m is unchanged. It panics if m
// is closed.
func (m *Mapping) Resize(n int) error {
	old := len(m.Bytes())
	if n <= 0 {
		return fmt.Errorf("memory: resize a mapping of %d bytes to %d: %w", old, n, errNoBytes)
	}
	if n > math.MaxInt-m.r.lead {
		return fmt.Errorf("memory: resize a mapping of %d bytes to %d: %w", old, n, ErrTooLarge)
	}
	size := m.r.lead + n
	p, _, err := osGrow(m.r.file.p, m.r.file.size, size)
	if err != nil {
		return fmt.Errorf("memory: resize a mapping of %d bytes to %d: %w", old, n, err)
	}
	m.r.file, m.r.n = fileMapping{p: p, size: size}, n
	return nil
}
