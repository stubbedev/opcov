package consumers

import (
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/evaluate"
	"github.com/stubbedev/opcov/internal/fold"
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

type hooks struct {
	observers  []observation
	closures   []closure
	dispatched []dispatchedEvent
	commands   []command
	announces  bool
	fired      fired
	gate       gate
	routes     routes.Script
	pest       []pestBinding
	queued     queued
	extensions []ruleExtension
	scopes     []globalScope
	resolvers  []registeredName
	deferrals  []deferral
	managers   []declaredManager
	bootings   []booting
	primitives []primitivesAdded
	listening  []listening
	registers  bool
	handles    bool
	drives     bool
	computes   bool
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
	s.walk(source.Tree().Program().Node())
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
	return codex.Source{Text: s.source.Src, Names: s.source.Names(), In: codex.Enclosing{Self: s.class}}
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
			s.fires(call)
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
	if resolved, ok := s.source.Names().Lookup(name.ID()); ok {
		return resolved.Name
	}
	return name.Span().Text(s.source.Src)
}

func (s *hookScan) methodDecl(m ast.Method) {
	enclosing := s.method
	s.method = m.Name().Span().Text(s.source.Src)
	s.queueMethod(m)
	s.providerMethod(m)
	s.managerMethod(m)
	s.livewireListeners(m)
	ast.Children(m.Node(), s.walk)
	s.method = enclosing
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
		s.found.computes = s.found.computes || args.Args().Len() > 1
		return
	}
	s.found.announces = s.found.announces || evaluate.Registers(member)
	r, ok := fold.Lookup(registrars, member)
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
	case registersDrivers, registersGuards, registersUserProviders:
		s.found.drives = s.found.drives || args.Args().Len() > 1
		s.found.registers = s.found.registers || args.Args().Len() > 1
	case registersMacros:
		s.found.registers = s.found.registers || args.Args().Len() > 1
	}
}
