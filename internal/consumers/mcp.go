package consumers

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/target"
)

const (
	classMCPServer    = `Laravel\Mcp\Server`
	classMCPPrimitive = `Laravel\Mcp\Server\Primitive`
	classMCPRegistrar = `Laravel\Mcp\Server\Registrar`
	classMCPFacade    = `Laravel\Mcp\Facades\Mcp`
	functionMerge     = "array_merge"
	unreadServer      = "a server class opcov cannot resolve"
)

type transport uint8

const (
	webMCP transport = iota
	localMCP
	transportCount
)

var (
	transportNames   = [transportCount]string{webMCP: "web", localMCP: "local"}
	transportUnnamed = [transportCount]string{webMCP: "at a route opcov cannot read", localMCP: "under a handle opcov cannot read"}

	primitiveLists = []string{"tools", "resources", "prompts"}
	serverBooting  = []string{token.TextConstructor, methodBoot}

	serverHooks = []string{
		token.TextConstructor, "start", methodBoot, methodHandle, "createContext", "handleMessage", "runMethodHandle",
		"handleInitializeMessage", "generateSessionId",
	}
	primitiveHooks = []string{
		token.TextConstructor, "eligibleForRegistration", "shouldRegister", methodHandle, "name", "title", "description", "meta", "toArray",
		"toMethodCall", "annotations", "schema", "outputSchema", "uri", "mimeType", "uriTemplate", "arguments", "complete",
	}
)

func (t transport) MarshalText() ([]byte, error) { return []byte(transportNames[t]), nil }

type serving struct {
	transport transport
	handle    *string
	servers   Classes
}

type mcpEntry struct {
	kinded
	Transport  transport         `json:"transport"`
	Handle     *string           `json:"handle"`
	Server     *string           `json:"server"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (mcpEntry) kind() entryKind { return entryMCPServer }

func (e mcpEntry) compareSame(other EntryPoint) int {
	o := other.(mcpEntry)
	return cmp.Or(cmp.Compare(e.Transport, o.Transport), compareOptional(e.Handle, o.Handle), compareOptional(e.Server, o.Server), cmp.Compare(e.Resolution, o.Resolution))
}

func (e mcpEntry) Describe() string {
	return possibly(e.Resolution, "MCP "+transportNames[e.Transport]+" server") + " " + codeOr(e.Handle, transportUnnamed[e.Transport]) +
		" (" + codeOr(e.Server, unreadServer) + ")"
}

type ServedUse struct {
	Transport transport
	Servers   Classes
}

func (r ServedUse) appendWords(words []string) []string {
	return append(words, transportNames[r.Transport])
}

func (r ServedUse) forCopy(user, parent string) Reference {
	r.Servers = r.Servers.forCopy(user, parent)
	return r
}

type served struct{ servers Classes }

func (served) occurs() {}

type serves struct{ server string }

func (s serves) reached(_ *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(served)
	if !ok {
		return 0, false
	}
	return at.servers.matching(func(server string) bool { return strings.EqualFold(server, s.server) })
}

func (serves) needles(*framework) []string { return transportNames[:] }

func (c *collector) registersServer(call registeringCall, over transport) {
	handle, handled := call.argument(0)
	server, given := call.argument(1)
	if !handled || !given || !slices.ContainsFunc(call.receivers.Known, func(class string) bool { return c.isA(class, classMCPRegistrar) }) {
		return
	}
	s := serving{transport: over, servers: c.concrete(c.classes(server.ID()))}
	if literal, ok := c.literal(handle); ok {
		s.handle = &literal
	}
	c.registered.serving = append(c.registered.serving, s)
	c.push(call.args.Node(), ServedUse{Transport: over, Servers: s.servers})
}

type primitives struct {
	classes []string
	open    bool
}

type primitivesAdded struct {
	at    runner
	added primitives
}

func (s *hookScan) addsPrimitives(assign ast.Assign) {
	if s.class == "" || !listed(serverBooting, s.method) {
		return
	}
	to := assign.Target()
	if element, ok := ast.As[ast.ArrayDimFetch](to); ok {
		to = element.Array()
	}
	if !s.primitiveList(to) {
		return
	}
	added := primitivesAdded{at: runner{class: s.class, member: s.method}}
	s.primitives(assign.Value(), &added.added)
	s.found.primitives = append(s.found.primitives, added)
}

func (s *hookScan) primitiveList(e ast.Expr) bool {
	fetch, ok := ast.As[ast.PropertyFetch](e)
	if !ok || !codex.IsThis(fetch.Object(), s.source.Src) {
		return false
	}
	name, ok := memberName(fetch.Name(), s.source.Src)
	return ok && slices.Contains(primitiveLists, name)
}

func (s *hookScan) primitives(e ast.Expr, found *primitives) {
	if s.primitiveList(e) {
		return
	}
	switch e.Kind() {
	case ast.KindArray:
		for _, item := range ast.Narrow[ast.Array](e).Items().All() {
			if !item.IsNil() {
				s.primitives(item.Value(), found)
			}
		}
		return
	case ast.KindNew:
		if ref, ok := codex.ClassOf(ast.Narrow[ast.New](e).Class(), s.src()); ok && ref.Name != "" {
			found.classes = append(found.classes, ref.Name)
			return
		}
	case ast.KindCall:
		call := ast.Narrow[ast.Call](e)
		if strings.EqualFold(strings.TrimPrefix(call.Callee().Span().Text(s.source.Src), nsSeparator), functionMerge) {
			for _, arg := range call.Args().Args().All() {
				s.primitives(arg.Value(), found)
			}
			return
		}
	default:
		if name, ok := s.text(e); ok {
			found.classes = append(found.classes, name)
			return
		}
	}
	found.open = true
}

func (f *framework) primitivesOf(all []*hooks) map[string]primitives {
	if !f.h.Exists(classMCPServer) {
		return nil
	}
	added := map[memberRef][]primitives{}
	for _, found := range all {
		for _, a := range found.primitives {
			added[a.at.ref()] = append(added[a.at.ref()], a.added)
		}
	}
	servers := map[string]primitives{}
	for _, server := range f.h.Descendants(classMCPServer) {
		var listing primitives
		for _, property := range primitiveLists {
			if lookup, ok := f.h.Lookup(target.Property, server, property); ok {
				listing.defaults(lookup.Member().Value())
			}
		}
		for _, method := range serverBooting {
			declaring, ok := f.h.Declaring(target.Method, server, method)
			if !ok {
				continue
			}
			for _, a := range added[refOf(declaring, method)] {
				listing.classes = append(listing.classes, a.classes...)
				listing.open = listing.open || a.open
			}
		}
		servers[server] = listing
	}
	return servers
}

func (p *primitives) defaults(value types.Type) {
	if value.IsNil() || value.Kind() != types.KindShape {
		p.open = true
		return
	}
	for _, item := range shapeItems(value) {
		if class, ok := literalText(item); ok {
			p.classes = append(p.classes, class)
			continue
		}
		p.open = true
	}
}

type servedBy struct {
	server     string
	resolution target.Resolution
}

func (f *framework) mcpServers(class, method string) []servedBy {
	if len(f.servers) == 0 {
		return nil
	}
	if _, private := f.h.Private(target.Method, class, method); private {
		return nil
	}
	var found []servedBy
	for server, listing := range f.servers {
		switch {
		case listed(serverHooks, method) && declares(f.h, server, class, method):
			found = append(found, servedBy{server: server, resolution: target.Typed})
		case !listed(primitiveHooks, method) || !f.basedOn(class, classMCPPrimitive):
		case slices.ContainsFunc(listing.classes, func(primitive string) bool { return declares(f.h, primitive, class, method) }):
			found = append(found, servedBy{server: server, resolution: target.Typed})
		case listing.open:
			found = append(found, servedBy{server: server, resolution: target.ByName})
		}
	}
	slices.SortFunc(found, func(a, b servedBy) int { return cmp.Compare(a.server, b.server) })
	return found
}

func (f *framework) mcpEntries(member target.Target) []EntryPoint {
	var entries []EntryPoint
	for _, by := range f.mcpServers(member.Class, member.Member) {
		for _, s := range f.registry.serving {
			entry := mcpEntry{kinded: kindOf(entryMCPServer), Transport: s.transport, Handle: s.handle, Resolution: by.resolution}
			reached, ok := s.servers.matching(func(server string) bool { return strings.EqualFold(server, by.server) })
			if !ok {
				continue
			}
			if reached == target.Typed {
				entry.Server = &by.server
			} else {
				entry.Resolution = target.ByName
			}
			entries = append(entries, entry)
		}
	}
	return entries
}

func (f *framework) served(class, method string) []trigger {
	var found []trigger
	for _, by := range f.mcpServers(class, method) {
		found = append(found, trigger{occasions: []occasion{serves{server: by.server}}, resolution: by.resolution})
	}
	return found
}
