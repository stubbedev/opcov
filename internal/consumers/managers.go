package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
)

const (
	methodInstanceConfig = "getInstanceConfig"
	keySegments          = "."
)

var defaultMethods = []string{"getDefaultDriver", "getDefaultInstance"}

type managerDefault struct{ literal, key string }

type declaredManager struct {
	at         memberRef
	fallback   managerDefault
	collection string
}

type managerMethods struct {
	defaults  map[memberRef]managerDefault
	instances map[memberRef]string
}

func declaredManagers(all []*hooks) managerMethods {
	methods := managerMethods{defaults: map[memberRef]managerDefault{}, instances: map[memberRef]string{}}
	for _, found := range all {
		for _, m := range found.managers {
			if m.collection != "" {
				methods.instances[m.at] = m.collection
				continue
			}
			methods.defaults[m.at] = m.fallback
		}
	}
	return methods
}

func (s *hookScan) managerMethod(m ast.Method) {
	configures := strings.EqualFold(s.method, methodInstanceConfig)
	if s.class == "" || m.Body().IsNil() || !configures && !listed(defaultMethods, s.method) {
		return
	}
	value, ok := returnedValue(m.Body())
	if !ok {
		return
	}
	found := declaredManager{at: refOf(s.class, s.method)}
	if configures {
		found.collection, ok = configCollection(s.src(), value)
	} else if found.fallback.literal, ok = ast.StringValue(value, s.source.Src); !ok {
		found.fallback.key, ok = configKey(s.src(), value)
	}
	if ok {
		s.found.managers = append(s.found.managers, found)
	}
}

func returnedValue(body ast.Block) (ast.Expr, bool) {
	for _, stmt := range body.Stmts().All() {
		if returned, ok := ast.As[ast.Return](stmt); ok {
			return returned.Value(), !returned.Value().IsNil()
		}
	}
	return ast.Expr{}, false
}

func configKey(src codex.Source, e ast.Expr) (string, bool) {
	key, ok := configArgument(src, e)
	if !ok {
		return "", false
	}
	return ast.StringValue(key, src.Text)
}

func configCollection(src codex.Source, e ast.Expr) (string, bool) {
	key, ok := configArgument(src, e)
	if !ok {
		return "", false
	}
	concatenated, ok := ast.As[ast.Binary](key)
	if !ok || concatenated.Op() != token.Dot {
		return "", false
	}
	prefix, ok := ast.StringValue(concatenated.Left(), src.Text)
	if !ok {
		return "", false
	}
	return strings.CutSuffix(prefix, keySegments)
}

func configArgument(src codex.Source, e ast.Expr) (ast.Expr, bool) {
	switch e.Kind() {
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		fetch, ok := ast.As[ast.ConstFetch](call.Callee())
		if !ok || !strings.EqualFold(strings.TrimLeft(fetch.Name().Span().Text(src.Text), nsSeparator), functionConfig) {
			return ast.Expr{}, false
		}
		return argumentAt(call.Args(), 0)
	case ast.KindMethodCall:
		call := ast.Narrow[ast.MethodCall](e)
		if name, ok := memberName(call.Name(), src.Text); !ok || !strings.EqualFold(name, methodGet) || !configRepository(src, call.Object()) {
			return ast.Expr{}, false
		}
		return argumentAt(call.Args(), 0)
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		return fetch.Dim(), !fetch.Dim().IsNil() && configRepository(src, fetch.Array())
	}
	return ast.Expr{}, false
}

func configRepository(src codex.Source, e ast.Expr) bool {
	switch e.Kind() {
	case ast.KindPropertyFetch:
		fetch := ast.Narrow[ast.PropertyFetch](e)
		name, ok := memberName(fetch.Name(), src.Text)
		return ok && codex.IsThis(fetch.Object(), src.Text) && name == functionConfig
	case ast.KindArrayDimFetch:
		fetch := ast.Narrow[ast.ArrayDimFetch](e)
		if fetch.Dim().IsNil() {
			return false
		}
		key, ok := ast.StringValue(fetch.Dim(), src.Text)
		return ok && key == functionConfig
	}
	return false
}
