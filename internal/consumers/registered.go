package consumers

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/token"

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

func (e exceptionEntry) Describe() string {
	handled := "any exception"
	if len(e.Exceptions) > 0 {
		handled = markdown.Codes(e.Exceptions)
	}
	return possibly(e.Resolution, "exception handler") + " when " + handled + " is " + strings.ReplaceAll(handlingNames[e.Handles], "_", " ")
}

type registry struct {
	members map[memberRef][]EntryPoint
	mixed   mixedMethods
	scripts map[string][]EntryPoint
	serving []serving
	untyped []Untyped
}

func newRegistry() registry {
	return registry{members: map[memberRef][]EntryPoint{}, mixed: mixedMethods{}, scripts: map[string][]EntryPoint{}}
}

func (r *registry) add(path string, runs runner, entry EntryPoint) {
	if runs == (runner{}) {
		r.scripts[path] = append(r.scripts[path], entry)
		return
	}
	at := runs.ref()
	r.members[at] = append(r.members[at], entry)
}

func (r *registry) merge(path string, found registered, configuration scripts.Configuration) {
	for _, n := range found.entries {
		entry := n.entry
		if driver, ok := entry.(driverEntry); ok && n.configKey != "" {
			if name, set := configuration.Get(n.configKey); set && name.Known() {
				driver.Resolution = target.Typed
				entry = driver
			}
		}
		r.add(path, n.runs, entry)
	}
	for _, m := range found.mixed {
		r.mixed.add(m.method, m.by)
	}
	r.serving = append(r.serving, found.serving...)
	for _, message := range found.untyped {
		r.untyped = append(r.untyped, Untyped{Path: path, Error: message})
	}
}

func (f *framework) configured(configuration scripts.Configuration) {
	f.logCallbacks(configuration)
	for _, listened := range configuration.Entries(scripts.OctaneListeners) {
		event, _ := listened.Key.Text()
		for _, class := range texts(listened.Value) {
			f.listen(class, f.entryMethod(class, methodHandle), event)
		}
	}
}

func (f *framework) logCallbacks(configuration scripts.Configuration) {
	for _, channel := range configuration.Entries(scripts.LogChannels) {
		name, _ := channel.Key.Text()
		if driver, _ := channel.Value.Lookup(optionDriver); slices.Contains(texts(driver), customDriver) {
			via, _ := channel.Value.Lookup(optionVia)
			f.logCallback(name, optionVia, texts(via))
		}
		tap, _ := channel.Value.Lookup(optionTap)
		f.logCallback(name, optionTap, texts(tap))
	}
}

func (f *framework) logCallback(channel, option string, classes []string) {
	key := scripts.ConfigKey(scripts.LogChannels, channel, option)
	for _, class := range classes {
		class, _, _ = strings.Cut(class, tapParameters)
		if declaring, ok := f.h.Declaring(target.Method, class, token.TextInvoke); ok {
			f.registry.add("", runner{class: declaring, member: token.TextInvoke}, configuredEntry{kinded: kindOf(entryConfigured), Key: key})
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
