package consumers

import (
	"strings"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	eloquentPrunable     = `Illuminate\Database\Eloquent\Prunable`
	eloquentMassPrunable = `Illuminate\Database\Eloquent\MassPrunable`
	classPruneCommand    = `Illuminate\Database\Console\PruneCommand`
	pruneCommandName     = "model:prune"
	methodPruneAll       = "pruneAll"
)

var pruneHooks = []struct {
	method   string
	requires []string
	calls    []string
}{
	{"prunable", []string{eloquentPrunable, eloquentMassPrunable}, []string{methodPruneAll}},
	{"pruning", []string{eloquentPrunable}, []string{methodPruneAll, "prune"}},
}

func (f *framework) pruneTriggers(class, method string) []trigger {
	if !f.basedOn(class, index.EloquentModel) && !f.h.IsTrait(class) {
		return nil
	}
	for _, hook := range pruneHooks {
		if !strings.EqualFold(hook.method, method) {
			continue
		}
		for _, used := range hook.requires {
			if !f.h.Exists(used) || !f.h.UsesTrait(class, used) {
				continue
			}
			command := func(kind eventKind, name string) occasion {
				return announced{channel: commandChannel, event: event{kind: kind, name: name}}
			}
			return []trigger{{occasions: []occasion{
				command(eventClass, classPruneCommand),
				command(eventNamed, pruneCommandName),
				command(eventPattern, pruneCommandName+" "+eventWildcard),
				call{side: instanceSide, class: class, members: hook.calls},
			}, resolution: target.Typed}}
		}
	}
	return nil
}
