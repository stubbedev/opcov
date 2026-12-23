package nearest

// Index returns the first position below n that holds, trying those from near on before the earlier ones, or -1.
func Index(n, near int, holds func(at int) bool) int {
	near = min(near, n)
	for at := near; at < n; at++ {
		if holds(at) {
			return at
		}
	}
	for at := range near {
		if holds(at) {
			return at
		}
	}
	return -1
}
