package extension

import "strings"

type Member struct {
	Class, Name string
}

type Memo[V any] map[string]V

func (m Memo[V]) Get(key string, compute func() V) V {
	if v, ok := m[key]; ok {
		return v
	}
	key = strings.Clone(key)
	var zero V
	m[key] = zero
	v := compute()
	m[key] = v
	return v
}

type Members[V any] map[Member]V

func (m Members[V]) Get(class, name string, compute func() V) V {
	if v, ok := m[Member{class, name}]; ok {
		return v
	}
	v := compute()
	m[Member{strings.Clone(class), strings.Clone(name)}] = v
	return v
}
