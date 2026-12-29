package composer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	envAssign = string(rune(token.CharEquals))
	phpZero   = "0"
)

type Environment interface {
	Lookup(name string) (string, bool)
	HasPrefix(prefix string) bool
}

type environList map[string]string

// Environ reads a list of NAME=value, as os.Environ gives it.
func Environ(environ []string) Environment {
	env := make(environList, len(environ))
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, envAssign); ok {
			env[envKey(name)] = value
		}
	}
	return env
}

func (e environList) Lookup(name string) (string, bool) {
	v, ok := e[envKey(name)]
	return v, ok
}

func (e environList) HasPrefix(prefix string) bool {
	for name := range e {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// EnvInputs are the variables that were asked for, so that a cache can tell whether one changed.
type EnvInputs struct {
	Names    []string
	Prefixes []string
}

type envReads struct {
	env      Environment
	names    []string
	prefixes []string
}

func (r *envReads) get(name string) (string, bool) {
	if !slices.Contains(r.names, name) {
		r.names = append(r.names, name)
	}
	return r.env.Lookup(name)
}

func (r *envReads) truthy(name string) (string, bool) {
	v, ok := r.get(name)
	return v, ok && phpTruthyString(v)
}

func (r *envReads) packed() (names, prefixes string) {
	return packEnvNames(r.names), packEnvNames(r.prefixes)
}

func packEnvNames(names []string) string {
	return strings.Join(slices.Sorted(slices.Values(names)), envAssign)
}

func unpackEnvNames(packed string) []string {
	if packed == token.TextNone {
		return nil
	}
	return strings.Split(packed, envAssign)
}
