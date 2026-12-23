package zendsort

func Sort[T any](s []T, compare func(a, b T) int) {
	for {
		n := len(s)
		if n <= insertSortMax {
			insertSort(s, compare)
			return
		}
		offset := n >> 1
		if n>>fiveShift != 0 {
			delta := offset >> 1
			sort5(s, 0, delta, offset, offset+delta, n-1, compare)
		} else {
			sort3(s, 0, offset, n-1, compare)
		}
		s[1], s[offset] = s[offset], s[1]
		i := partition(s, compare)
		s[1], s[i-1] = s[i-1], s[1]
		if i-1 < n-i {
			Sort(s[:i-1], compare)
			s = s[i:]
		} else {
			Sort(s[i:], compare)
			s = s[:i-1]
		}
	}
}

const (
	insertSortMax = 16
	fiveShift     = 10
	sentry        = 6
)

func partition[T any](s []T, compare func(a, b T) int) int {
	const pivot = 1
	i, j := pivot+1, len(s)-1
	for {
		for compare(s[pivot], s[i]) > 0 {
			i++
			if i == j {
				return i
			}
		}
		j--
		if j == i {
			return i
		}
		for compare(s[j], s[pivot]) > 0 {
			j--
			if j == i {
				return i
			}
		}
		s[i], s[j] = s[j], s[i]
		i++
		if i == j {
			return i
		}
	}
}

func sort2[T any](s []T, a, b int, compare func(a, b T) int) {
	if compare(s[a], s[b]) > 0 {
		s[a], s[b] = s[b], s[a]
	}
}

func sort3[T any](s []T, a, b, c int, compare func(a, b T) int) {
	if compare(s[a], s[b]) <= 0 {
		if compare(s[b], s[c]) <= 0 {
			return
		}
		s[b], s[c] = s[c], s[b]
		sort2(s, a, b, compare)
		return
	}
	if compare(s[c], s[b]) <= 0 {
		s[a], s[c] = s[c], s[a]
		return
	}
	s[a], s[b] = s[b], s[a]
	sort2(s, b, c, compare)
}

func sort4[T any](s []T, a, b, c, d int, compare func(a, b T) int) {
	sort3(s, a, b, c, compare)
	if compare(s[c], s[d]) > 0 {
		s[c], s[d] = s[d], s[c]
		if compare(s[b], s[c]) > 0 {
			s[b], s[c] = s[c], s[b]
			sort2(s, a, b, compare)
		}
	}
}

func sort5[T any](s []T, a, b, c, d, e int, compare func(a, b T) int) {
	sort4(s, a, b, c, d, compare)
	if compare(s[d], s[e]) > 0 {
		s[d], s[e] = s[e], s[d]
		if compare(s[c], s[d]) > 0 {
			s[c], s[d] = s[d], s[c]
			if compare(s[b], s[c]) > 0 {
				s[b], s[c] = s[c], s[b]
				sort2(s, a, b, compare)
			}
		}
	}
}

func insertSort[T any](s []T, compare func(a, b T) int) {
	switch len(s) {
	case 0, 1:
		return
	case 2:
		sort2(s, 0, 1, compare)
		return
	case 3:
		sort3(s, 0, 1, 2, compare)
		return
	case 4:
		sort4(s, 0, 1, 2, 3, compare)
		return
	case 5:
		sort5(s, 0, 1, 2, 3, 4, compare)
		return
	}
	for i := 1; i < sentry; i++ {
		j := i - 1
		if compare(s[j], s[i]) <= 0 {
			continue
		}
		for j != 0 {
			j--
			if compare(s[j], s[i]) <= 0 {
				j++
				break
			}
		}
		rotate(s, j, i)
	}
	for i := sentry; i < len(s); i++ {
		j := i - 1
		if compare(s[j], s[i]) <= 0 {
			continue
		}
		for {
			j -= 2
			if compare(s[j], s[i]) <= 0 {
				j++
				if compare(s[j], s[i]) <= 0 {
					j++
				}
				break
			}
			if j == 0 {
				break
			}
			if j == 1 {
				j--
				if compare(s[i], s[j]) > 0 {
					j++
				}
				break
			}
		}
		rotate(s, j, i)
	}
}

func rotate[T any](s []T, j, i int) {
	for k := i; k > j; k-- {
		s[k], s[k-1] = s[k-1], s[k]
	}
}
