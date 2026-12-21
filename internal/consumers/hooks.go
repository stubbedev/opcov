package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/routes"
)

type observation struct{ observer, model, provider string }

type closure struct{ owner, method, model, event string }

type dispatchedEvent struct{ model, event, eventClass string }

type commandSource uint8

const (
	fromSignature commandSource = iota
	fromAttribute
	fromName
)

type command struct {
	class, name string
	from        commandSource
}

type listenerRegistration struct{ provider, event, listener string }

type subscription struct{ provider, subscriber string }

type subscribed struct{ subscriber, event, class, method string }

type hooks struct {
	observers     []observation
	closures      []closure
	dispatched    []dispatchedEvent
	commands      []command
	registrations []listenerRegistration
	subscriptions []subscription
	subscribed    []subscribed
	gate          gate
	routes        routes.Script
	pest          []pestBinding
	queued        queued
	extensions    []ruleExtension
	scopes        []globalScope
	resolvers     []registeredName
	deferrals     []deferral
	managers      []declaredManager
	bootings      []booting
	primitives    []primitivesAdded
	listening     []listening
	registers     bool
	handles       bool
}

type hookScan struct {
	source  *index.Source
	scanned map[uint32]codex.ClassLike
	class   string
	method  string
	found   hooks
}

func scanHooks(source *index.Source) *hooks {
	s := &hookScan{source: source, scanned: map[uint32]codex.ClassLike{}}
	for class := range source.Scan.Classes() {
		s.scanned[class.Span().Start] = class
		s.properties(class)
	}
	s.walk(source.Tree.Program().Node())
	s.found.gate = scanGate(source, s.scanned)
	s.found.routes = routes.Collect(source.Parsed())
	s.found.pest = scanPest(source)
	return &s.found
}

func (s *hookScan) properties(class codex.ClassLike) {
	for m := range class.Members() {
		if m.Kind() != symbols.Property {
			continue
		}
		value := m.Value()
		switch strings.TrimPrefix(m.Name(), token.TextVariablePrefix) {
		case propertyDispatchesEvents:
			for key, eventClass := range shapeItems(value) {
				event, isEvent := literalText(key)
				fired, isClass := literalText(eventClass)
				if isEvent && isClass {
					s.found.dispatched = append(s.found.dispatched, dispatchedEvent{model: class.Name(), event: event, eventClass: fired})
				}
			}
		case propertySignature:
			s.command(class.Name(), value, fromSignature)
		case propertyName:
			s.command(class.Name(), value, fromName)
		case propertyListen:
			for key, listeners := range shapeItems(value) {
				event, ok := literalText(key)
				if !ok {
					continue
				}
				for _, listener := range shapeItems(listeners) {
					if named, ok := literalText(listener); ok {
						s.found.registrations = append(s.found.registrations, listenerRegistration{provider: class.Name(), event: event, listener: named})
					}
				}
			}
		case propertyObservers:
			for key, observers := range shapeItems(value) {
				model, ok := literalText(key)
				if !ok {
					continue
				}
				for _, observer := range listedStrings(observers) {
					s.found.observers = append(s.found.observers, observation{observer: observer, model: model, provider: class.Name()})
				}
			}
		case propertySubscribe:
			for _, subscriber := range shapeItems(value) {
				if named, ok := literalText(subscriber); ok {
					s.found.subscriptions = append(s.found.subscriptions, subscription{provider: class.Name(), subscriber: named})
				}
			}
		}
	}
}

func (s *hookScan) command(class string, value types.Type, from commandSource) {
	signature, ok := literalText(value)
	if !ok {
		return
	}
	if name, ok := commandName(signature); ok {
		s.found.commands = append(s.found.commands, command{class: class, name: name, from: from})
	}
}

func commandName(signature string) (string, bool) {
	fields := strings.Fields(signature)
	if len(fields) == 0 {
		return "", false
	}
	name, _, _ := strings.Cut(fields[0], signatureEnd)
	return name, name != ""
}

func shapeItems(t types.Type) func(yield func(types.Type, types.Type) bool) {
	return func(yield func(types.Type, types.Type) bool) {
		if t.IsNil() || t.Kind() != types.KindShape {
			return
		}
		for item := range t.Elems() {
			if !yield(item.Key(), item.Value()) {
				return
			}
		}
	}
}

func arrayItems(t types.Type) func(yield func(types.Type, types.Type) bool) {
	if t.Kind() == types.KindShape {
		return shapeItems(t)
	}
	return func(yield func(types.Type, types.Type) bool) {
		if t.Kind() == types.KindList {
			yield(types.Type{}, t.Value())
			return
		}
		for key := range t.Key().Atoms() {
			if !yield(key, t.Value()) {
				return
			}
		}
	}
}

func literalTexts(t types.Type) []string {
	var texts []string
	for atom := range t.Atoms() {
		if text, ok := literalText(atom); ok {
			texts = append(texts, text)
		}
	}
	return texts
}

func literalText(t types.Type) (string, bool) {
	if t.IsNil() {
		return "", false
	}
	switch t.Kind() {
	case types.KindStringLit:
		return t.Literal(), true
	case types.KindClassStringLit:
		return t.Class(), true
	}
	return "", false
}

func (s *hookScan) src() codex.Source {
	return codex.Source{Text: s.source.Src, Names: s.source.Names, In: codex.Enclosing{Self: s.class}}
}

func (s *hookScan) walk(root ast.Node) {
	ast.Walk(root, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindClassDecl, ast.KindInterfaceDecl, ast.KindTraitDecl, ast.KindEnumDecl:
			s.classLike(n)
			return false
		case ast.KindMethod:
			s.methodDecl(ast.Narrow[ast.Method](n))
			return false
		case ast.KindStaticCall:
			call := ast.Narrow[ast.StaticCall](n)
			s.registering(call.Name(), call.Args())
			s.relationResolver(call.Name(), s.calledClass(call.Class()), call.Args())
			s.staticCall(call)
		case ast.KindMethodCall:
			call := ast.Narrow[ast.MethodCall](n)
			s.registering(call.Name(), call.Args())
			s.relationResolver(call.Name(), nil, call.Args())
			s.queueCall(call)
			s.bootingCallback(call)
			if name, ok := memberName(call.Name(), s.source.Src); ok && s.validatorReceiver(call.Object()) {
				s.extension(name, call.Args())
			}
		case ast.KindAssign:
			s.addsPrimitives(ast.Narrow[ast.Assign](n))
		}
		return true
	})
}

func (s *hookScan) classLike(n ast.Node) {
	enclosing := s.class
	s.class = ""
	if declared, ok := s.scanned[n.Span().Start]; ok {
		s.class = declared.Name()
	}
	if decl, ok := ast.As[ast.ClassDecl](n); ok && s.class != "" {
		s.attributes(decl.Attrs())
	}
	ast.Children(n, s.walk)
	s.class = enclosing
}

func (s *hookScan) attributes(groups ast.Nodes[ast.AttributeGroup]) {
	for _, group := range groups.All() {
		for _, attribute := range group.Attrs().All() {
			name := s.className(attribute.Name())
			args := attribute.Args().Args()
			switch {
			case strings.EqualFold(name, classObservedBy):
				for _, arg := range args.All() {
					for _, observer := range s.classes(arg.Value()) {
						s.found.observers = append(s.found.observers, observation{observer: observer, model: s.class})
					}
				}
			case strings.EqualFold(name, classAsCommand) && args.Len() > 0:
				if signature, ok := ast.StringValue(args.At(0).Value(), s.source.Src); ok {
					if named, ok := commandName(signature); ok {
						s.found.commands = append(s.found.commands, command{class: s.class, name: named, from: fromAttribute})
					}
				}
			}
		}
	}
}

func (s *hookScan) className(name ast.Name) string {
	if resolved, ok := s.source.Names.Lookup(name.ID()); ok {
		return resolved.Name
	}
	return name.Span().Text(s.source.Src)
}

func (s *hookScan) methodDecl(m ast.Method) {
	enclosing := s.method
	s.method = m.Name().Span().Text(s.source.Src)
	if strings.EqualFold(s.method, methodSubscribe) && s.class != "" && !m.Body().IsNil() {
		s.subscribe(m.Body())
	}
	s.queueMethod(m)
	s.providerMethod(m)
	s.managerMethod(m)
	s.livewireListeners(m)
	ast.Children(m.Node(), s.walk)
	s.method = enclosing
}

func (s *hookScan) subscribe(body ast.Block) {
	for _, stmt := range body.Stmts().All() {
		ret, ok := ast.As[ast.Return](stmt)
		if !ok {
			continue
		}
		returned, ok := ast.As[ast.Array](ret.Value())
		if !ok {
			continue
		}
		for _, item := range returned.Items().All() {
			if item.IsNil() || item.Key().IsNil() {
				continue
			}
			event, ok := s.text(item.Key())
			if !ok {
				continue
			}
			for class, method := range s.handlers(item.Value()) {
				s.found.subscribed = append(s.found.subscribed, subscribed{subscriber: s.class, event: event, class: class, method: method})
			}
		}
	}
}

func (s *hookScan) handlers(value ast.Expr) func(yield func(string, string) bool) {
	return func(yield func(string, string) bool) {
		if method, ok := ast.StringValue(value, s.source.Src); ok {
			yield(s.class, method)
			return
		}
		pair, ok := ast.As[ast.Array](value)
		if !ok || pair.Items().Len() != 2 {
			return
		}
		holder, method := pair.Items().At(0), pair.Items().At(1)
		classes := s.classes(holder.Value())
		name, named := ast.StringValue(method.Value(), s.source.Src)
		if len(classes) == 1 && named {
			yield(classes[0], name)
		}
	}
}

func (s *hookScan) text(e ast.Expr) (string, bool) {
	if text, ok := ast.StringValue(e, s.source.Src); ok {
		return text, true
	}
	classes := s.classes(e)
	if len(classes) != 1 {
		return "", false
	}
	return classes[0], true
}

func (s *hookScan) classes(e ast.Expr) []string {
	if fetch, ok := ast.As[ast.ClassConstFetch](e); ok {
		name, literal := memberName(fetch.Name(), s.source.Src)
		if !literal || !strings.EqualFold(name, token.TextClass) {
			return nil
		}
		if ref, ok := codex.ClassOf(fetch.Class(), s.src()); ok && ref.Name != "" {
			return []string{ref.Name}
		}
		return nil
	}
	list, ok := ast.As[ast.Array](e)
	if !ok {
		return nil
	}
	var found []string
	for _, item := range list.Items().All() {
		if !item.IsNil() {
			found = append(found, s.classes(item.Value())...)
		}
	}
	return found
}

func (s *hookScan) staticCall(call ast.StaticCall) {
	name, ok := memberName(call.Name(), s.source.Src)
	if !ok {
		return
	}
	ref, ok := codex.ClassOf(call.Class(), s.src())
	if !ok || ref.Name == "" {
		return
	}
	if strings.EqualFold(ref.Name, laravelValidatorFacade) {
		s.extension(name, call.Args())
		return
	}
	if strings.EqualFold(name, methodObserve) {
		for _, arg := range call.Args().Args().All() {
			for _, observer := range s.classes(arg.Value()) {
				s.found.observers = append(s.found.observers, observation{observer: observer, model: ref.Name})
			}
		}
		return
	}
	if listed([]string{methodAddScope, methodAddScopes}, name) {
		s.globalScopes(ref.Name, name, call.Args())
		return
	}
	if _, ok := callsOf(name); ok && s.method != "" {
		s.found.closures = append(s.found.closures, closure{owner: s.class, method: s.method, model: ref.Name, event: name})
	}
}

func (s *hookScan) registering(name ast.Expr, args ast.ArgList) {
	member, ok := memberName(name, s.source.Src)
	if !ok {
		return
	}
	r, ok := registrars[strings.ToLower(member)]
	if !ok {
		return
	}
	switch r.kind {
	case registersMethods:
		s.found.registers = true
	case registersExceptions:
		s.found.handles = true
	case registersServers:
		s.found.registers = s.found.registers || listed(s.source.References, classMCPFacade) || listed(s.source.References, classMCPRegistrar)
	default:
		s.found.registers = s.found.registers || args.Args().Len() > 1
	}
}
