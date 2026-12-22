package consumers

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/markdown"
	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	optionDriver  = "driver"
	optionVia     = "via"
	optionTap     = "tap"
	customDriver  = "custom"
	tapParameters = ":"
)

type exceptionHandling uint8

const (
	reported exceptionHandling = iota
	rendered
	reportedAndRendered
	handlingCount
)

var handlingNames = [handlingCount]string{reported: "reported", rendered: "rendered", reportedAndRendered: "reported_and_rendered"}

var handlingMoments = [handlingCount][]moment{reported: onThrowOrReport, rendered: onThrow, reportedAndRendered: onThrowOrReport}

func (h exceptionHandling) MarshalText() ([]byte, error) { return []byte(handlingNames[h]), nil }

func compareOptional(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return cmp.Compare(*a, *b)
}

func codeOr(name *string, unknown string) string {
	if name == nil {
		return unknown
	}
	return markdown.Code(*name)
}

type macroEntry struct {
	kinded
	Classes    []string          `json:"classes"`
	Name       *string           `json:"name"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (macroEntry) kind() entryKind { return entryMacro }

func (e macroEntry) compareSame(other EntryPoint) int {
	o := other.(macroEntry)
	return cmp.Or(slices.Compare(e.Classes, o.Classes), compareOptional(e.Name, o.Name), cmp.Compare(e.Resolution, o.Resolution))
}

func (e macroEntry) Describe() string {
	named, on := "a macro opcov cannot name", "a macroable class opcov cannot resolve"
	if e.Name != nil {
		named = "macro " + markdown.Code(*e.Name)
	}
	if len(e.Classes) > 0 {
		on = markdown.Codes(e.Classes)
	}
	return possibly(e.Resolution, named) + " on " + on
}

type driverEntry struct {
	kinded
	Manager    string            `json:"manager"`
	Driver     *string           `json:"driver"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (driverEntry) kind() entryKind { return entryDriver }

func (e driverEntry) compareSame(other EntryPoint) int {
	o := other.(driverEntry)
	return cmp.Or(cmp.Compare(e.Manager, o.Manager), compareOptional(e.Driver, o.Driver), cmp.Compare(e.Resolution, o.Resolution))
}

func (e driverEntry) Describe() string {
	return possibly(e.Resolution, "driver "+codeOr(e.Driver, "opcov cannot name")) + " of " + markdown.Code(e.Manager)
}

type configuredEntry struct {
	kinded
	Key string `json:"key"`
}

func (configuredEntry) kind() entryKind { return entryConfigured }

func (e configuredEntry) compareSame(other EntryPoint) int {
	return cmp.Compare(e.Key, other.(configuredEntry).Key)
}

func (e configuredEntry) Describe() string { return "callback configured at " + markdown.Code(e.Key) }

type exceptionEntry struct {
	kinded
	Handles    exceptionHandling `json:"handles"`
	Exceptions []string          `json:"exceptions"`
	Resolution target.Resolution `json:"resolution,omitempty"`
}

func (exceptionEntry) kind() entryKind { return entryException }

func (e exceptionEntry) compareSame(other EntryPoint) int {
	o := other.(exceptionEntry)
	return cmp.Or(cmp.Compare(e.Handles, o.Handles), slices.Compare(e.Exceptions, o.Exceptions), cmp.Compare(e.Resolution, o.Resolution))
}

func (e exceptionEntry) occasions() []occasion {
	var found []occasion
	for _, m := range handlingMoments[e.Handles] {
		if len(e.Exceptions) == 0 {
			found = append(found, meets{moment: m, subject: anyInstance})
		}
		for _, exception := range e.Exceptions {
			found = append(found, meets{moment: m, runs: runs{class: exception}, subject: everyInstance})
		}
	}
	return found
}

func (e exceptionEntry) Describe() string {
	handled := "any exception"
	if len(e.Exceptions) > 0 {
		handled = markdown.Codes(e.Exceptions)
	}
	return possibly(e.Resolution, "exception handler") + " when " + handled + " is " + strings.ReplaceAll(handlingNames[e.Handles], "_", " ")
}

type registeredReach struct {
	entry     EntryPoint
	closure   changes.LineRange
	occasions []occasion
}

func (r registeredReach) runs(changed []changes.LineRange) bool {
	return changed == nil || r.closure == (changes.LineRange{}) ||
		slices.ContainsFunc(changed, func(lines changes.LineRange) bool {
			return lines.First <= r.closure.Last && r.closure.First <= lines.Last
		})
}

type registry struct {
	members map[memberRef][]registeredReach
	mixed   mixedMethods
	scripts map[string][]EntryPoint
	serving []serving
	names   []registeredName
	untyped []Untyped
}

func newRegistry() registry {
	return registry{members: map[memberRef][]registeredReach{}, mixed: mixedMethods{}, scripts: map[string][]EntryPoint{}}
}

func (r *registry) add(path string, runs runner, reach registeredReach) {
	if runs == (runner{}) {
		r.scripts[path] = append(r.scripts[path], reach.entry)
		return
	}
	at := runs.ref()
	r.members[at] = append(r.members[at], reach)
}

func (r *registry) merge(source *index.Source, found registered, s selecting) {
	lines := index.NewLines(source.Src)
	for _, n := range found.entries {
		reach := n.reach(s)
		if n.closure != (ast.Span{}) {
			reach.closure = changes.LineRange{First: lines.Line(n.closure.Start), Last: lines.Line(n.closure.End)}
		}
		r.add(source.Path, n.runs, reach)
	}
	for _, m := range found.mixed {
		r.mixed.add(m.method, m.by)
	}
	r.serving = append(r.serving, found.serving...)
	r.names = append(r.names, found.names...)
	for _, message := range found.untyped {
		r.untyped = append(r.untyped, Untyped{Path: source.Path, Error: message})
	}
}

func resolutionOf(entry EntryPoint) target.Resolution {
	switch e := entry.(type) {
	case macroEntry:
		return e.Resolution
	case driverEntry:
		return e.Resolution
	case exceptionEntry:
		return e.Resolution
	}
	return target.Typed
}

func (n registration) reach(s selecting) registeredReach {
	reach := registeredReach{entry: n.entry}
	switch entry := n.entry.(type) {
	case macroEntry:
		reach.occasions = []occasion{runsMacro{name: entry.Name, stores: entry.Classes}}
		if len(n.mixin.holders) > 0 {
			reach.occasions = append(reach.occasions, n.mixin)
		}
	case driverEntry:
		names := s.names(n.driver)
		if !names.any.reached {
			entry.Resolution = target.Typed
			reach.entry = entry
		}
		reach.occasions = []occasion{selects{s.registered(n.driver, names)}}
	case exceptionEntry:
		reach.occasions = entry.occasions()
	}
	return reach
}

func (f *framework) registeredTriggers(t target.Target, changed []changes.LineRange) []trigger {
	var found []trigger
	at := refOf(t.Class, t.Member)
	for _, r := range f.registry.members[at] {
		if r.runs(changed) {
			found = append(found, trigger{occasions: r.occasions, resolution: resolutionOf(r.entry)})
		}
	}
	return append(found, f.deferredLoads(at)...)
}

func (f *framework) configured(s selecting) {
	f.logCallbacks(s)
	for _, listened := range s.configuration.Entries(scripts.OctaneListeners) {
		event, _ := listened.Key.Text()
		for _, class := range texts(listened.Value) {
			f.listeners.registrations = append(f.listeners.registrations, listenerRegistration{event: f.classify(event), handler: handler{class: class, method: methodHandle}})
		}
	}
}

func (f *framework) logCallbacks(s selecting) {
	for _, channel := range s.configuration.Entries(scripts.LogChannels) {
		name, _ := channel.Key.Text()
		runs := []occasion{selects{s.logChannel(name)}}
		if driver, _ := channel.Value.Lookup(optionDriver); slices.Contains(texts(driver), customDriver) {
			via, _ := channel.Value.Lookup(optionVia)
			f.logCallback(name, optionVia, texts(via), runs)
		}
		tap, _ := channel.Value.Lookup(optionTap)
		f.logCallback(name, optionTap, texts(tap), runs)
	}
}

func (f *framework) logCallback(channel, option string, classes []string, runs []occasion) {
	key := scripts.ConfigKey(scripts.LogChannels, channel, option)
	for _, class := range classes {
		class, _, _ = strings.Cut(class, tapParameters)
		if declaring, ok := f.h.Declaring(target.Method, class, token.TextInvoke); ok {
			reach := registeredReach{entry: configuredEntry{kinded: kindOf(entryConfigured), Key: key}, occasions: runs}
			f.registry.add("", runner{class: declaring, member: token.TextInvoke}, reach)
		}
	}
}

func texts(value consteval.Value) []string {
	if text, ok := value.Text(); ok {
		return []string{text}
	}
	var found []string
	for _, item := range value.Items().All() {
		if text, ok := item.Value.Text(); ok {
			found = append(found, text)
		}
	}
	return found
}
