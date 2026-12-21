package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/scripts"
	"github.com/stubbedev/opcov/internal/target"
)

const methodToResponse = "toResponse"

type moment uint8

const (
	momentThrown moment = iota
	momentResponded
	momentCount
)

var momentWords = [momentCount][]string{
	momentThrown:    {token.TextThrow, "throw_if", "throw_unless"},
	momentResponded: {token.TextReturn, token.TextFn, "abort", "abort_if", "abort_unless"},
}

var momentReadings = [momentCount]reading{momentThrown: readClassNames, momentResponded: readObjects}

type handing struct {
	function  string
	position  int
	parameter string
	moment    moment
}

var handings = []handing{
	{function: "throw_if", position: 1, parameter: "exception", moment: momentThrown},
	{function: "throw_unless", position: 1, parameter: "exception", moment: momentThrown},
	{function: "abort", position: 0, parameter: "code", moment: momentResponded},
	{function: "abort_if", position: 1, parameter: "code", moment: momentResponded},
	{function: "abort_unless", position: 1, parameter: "code", moment: momentResponded},
}

type momentHook struct {
	hooked  hooked
	moments []moment
}

var momentHooks = []momentHook{
	{hooked: hooked{requires: []string{laravelResponsable}, members: []string{methodToResponse}}, moments: []moment{momentResponded, momentThrown}},
}

type HandedUse struct {
	Moment  moment
	Classes Classes
}

func (r HandedUse) word() string { return momentWords[r.Moment][0] }

func (r HandedUse) forCopy(user, parent string) Reference {
	r.Classes = r.Classes.forCopy(user, parent)
	return r
}

type met struct {
	moment  moment
	classes Classes
}

func (met) occurs() {}

type meets struct {
	moment moment
	runs   runs
}

func (m meets) reached(f *framework, o occurrence) (target.Resolution, bool) {
	at, ok := o.(met)
	if !ok || at.moment != m.moment {
		return 0, false
	}
	return at.classes.matching(func(class string) bool { return f.h.Exists(class) && m.runs.creates(f.h, class) })
}

func (m meets) needles(*framework) []string {
	needles := slices.Clone(momentWords[m.moment])
	for _, h := range handings {
		if h.moment == m.moment {
			needles = append(needles, h.function)
		}
	}
	return needles
}

func (f *framework) metHooks(class, method string) []trigger {
	var found []trigger
	for _, h := range momentHooks {
		if !f.hooked([]hooked{h.hooked}, class, method) {
			continue
		}
		occasions := make([]occasion, 0, len(h.moments))
		for _, m := range h.moments {
			occasions = append(occasions, meets{moment: m, runs: runs{class: class, method: method}})
		}
		found = append(found, trigger{occasions: occasions, resolution: target.Typed})
	}
	return found
}

func (c *collector) handed(m moment, value ast.Expr) (HandedUse, bool) {
	classes := classesOf(c.typeOf(value.ID()), c.this(), momentReadings[m])
	return HandedUse{Moment: m, Classes: classes}, len(classes.Known) > 0 || classes.Open
}

func (c *collector) hand(m moment, value ast.Expr) {
	if reference, ok := c.handed(m, value); ok {
		c.push(value.Node(), reference)
	}
}

func (c *collector) handedArguments(function string, args ast.ArgList) {
	for _, h := range handings {
		if !strings.EqualFold(function, h.function) {
			continue
		}
		if value, ok := scripts.Argument(args, c.source.Src, h.position, h.parameter); ok {
			c.hand(h.moment, value)
		}
	}
}
