package consumers

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	dataContract        = `Spatie\LaravelData\Contracts\BaseData`
	dataCreationContext = `Spatie\LaravelData\Support\Creation\CreationContext`

	methodDataFrom              = "from"
	methodDataOptional          = "optional"
	methodDataValidateAndCreate = "validateAndCreate"
	methodDataCollect           = "collect"
)

var (
	dataCreates    = []string{methodDataFrom, methodDataOptional, methodDataValidateAndCreate, methodDataCollect}
	dataValidates  = []string{"validate", "getValidationRules"}
	dataTransforms = []string{"transform", methodToArray, methodToJSON, methodJSONSerialize, "all", methodToResponse}
	dataUnmagical  = []string{methodDataFrom, methodDataCollect, methodCollection}
)

type dataStage uint8

const (
	dataMagic dataStage = iota
	dataCollecting
	dataResolved
	dataPiped
	dataConstructed
	dataAuthorized
	dataValidated
	dataTransformed
	dataResponded
)

func (s dataStage) nests() bool { return s != dataAuthorized && s != dataResponded }

var dataStages = []struct {
	stage   dataStage
	members []string
}{
	{dataResolved, []string{"pipeline", "normalizers"}},
	{dataPiped, []string{"prepareForPipeline"}},
	{dataConstructed, []string{token.TextConstructor}},
	{dataAuthorized, []string{"authorize"}},
	{dataValidated, []string{
		methodRules, "messages", "attributes", "stopOnFirstFailure", "withValidator", "redirect", "redirectRoute", "errorBag",
	}},
	{dataTransformed, []string{
		"with", "defaultWrap", "includeProperties", "excludeProperties", "onlyProperties", "exceptProperties",
	}},
	{dataResponded, []string{
		"allowedRequestIncludes", "allowedRequestExcludes", "allowedRequestOnly", "allowedRequestExcept", "calculateResponseStatus",
	}},
}

func dataMagical(look codex.Lookup, prefix string) bool {
	m := look.Member()
	return m.Flags()&symbols.Static != 0 && look.Visibility() == symbols.Public &&
		(prefix == methodDataFrom || !m.Native().IsNil()) &&
		strings.HasPrefix(look.Name(), prefix) && !slices.Contains(dataUnmagical, look.Name())
}

func dataStageOf(look codex.Lookup) (dataStage, bool) {
	switch {
	case dataMagical(look, methodDataFrom):
		return dataMagic, true
	case dataMagical(look, methodDataCollect):
		return dataCollecting, true
	}
	for _, s := range dataStages {
		if listed(s.members, look.Name()) {
			return s.stage, true
		}
	}
	return 0, false
}

type dataDepth uint8

const (
	dataDirect dataDepth = iota
	dataNested
)

type dataUse struct {
	data   string
	method string
	stage  dataStage
	depth  dataDepth
}

type dataEntry interface {
	enters(f *framework, u dataUse, class string) decision
}

type dataValidation struct{}

func (dataValidation) enters(_ *framework, u dataUse, _ string) decision {
	return decision{resolution: target.Typed, reached: u.stage == dataValidated}
}

type dataTransformation struct{ responds bool }

func (t dataTransformation) enters(_ *framework, u dataUse, _ string) decision {
	return decision{resolution: target.Typed, reached: u.stage == dataTransformed || u.stage == dataResponded && t.responds}
}

func (u dataUse) over(f *framework, classes Classes, entry dataEntry) decision {
	r, ok := classes.resolving(func(class string) (target.Resolution, bool) {
		if !declares(f.h, class, u.data, u.method) {
			return 0, false
		}
		d := entry.enters(f, u, class)
		return d.resolution, d.reached
	})
	if _, unknown := r.Unknown(); unknown {
		ok = entry.enters(f, u, u.data).reached
	}
	return decision{resolution: r, reached: ok}
}

func (u dataUse) passed(f *framework, p passes) decision {
	if p.calling != onClass || !listed(dataCreates, p.member) {
		return decision{}
	}
	if strings.EqualFold(p.member, methodDataCollect) {
		collection := dataCollection{into: len(p.arguments) > 1 || p.open}
		if len(p.arguments) > 0 {
			collection.items = p.arguments[0].payload
		}
		return u.over(f, p.receivers, collection)
	}
	creation := dataCreation{payloads: payloads{open: p.open}}
	for _, argument := range p.arguments {
		creation.payloads.given = append(creation.payloads.given, argument.payload)
	}
	if strings.EqualFold(p.member, methodDataValidateAndCreate) {
		creation.validation = validatesAlways
	}
	return u.over(f, p.receivers, creation)
}

func (u dataUse) called(f *framework, at called) decision {
	switch {
	case at.calling == onObject && listed(dataTransforms, at.member):
		return u.over(f, at.receivers, dataTransformation{responds: strings.EqualFold(at.member, methodToResponse)})
	case at.calling == onClass && listed(dataValidates, at.member):
		return u.over(f, at.receivers, dataValidation{})
	case at.calling == onClass && strings.EqualFold(at.member, methodFactory):
		return decision{resolution: target.ByName, reached: u.over(f, at.receivers, dataCreation{payloads: payloads{open: true}}).reached}
	}
	return decision{}
}

func (u dataUse) met(f *framework, at met) decision {
	if f.basedOn(at.scope.Class, dataContract) {
		return decision{}
	}
	var entry dataEntry
	switch at.moment {
	case momentResolved:
		entry = dataCreation{payloads: payloads{given: []payload{requestPayload}}}
	case momentResponded:
		entry = dataTransformation{responds: true}
	default:
		return decision{}
	}
	d := u.over(f, at.classes, entry)
	d.resolution = d.resolution.Max(at.resolution)
	return d
}

func (u dataUse) reached(f *framework, o occurrence) (target.Resolution, bool) {
	var d decision
	switch at := o.(type) {
	case passes:
		d = u.passed(f, at)
	case called:
		d = u.called(f, at)
	case met:
		d = u.met(f, at)
	}
	if u.depth == dataNested {
		d.resolution = d.resolution.Max(target.ByName)
	}
	return d.resolution, d.reached
}

func (u dataUse) needles(f *framework) []string {
	needles := slices.Concat(dataCreates, dataValidates, dataTransforms, []string{methodFactory}, momentResolved.needles(), momentResponded.needles())
	for _, class := range f.h.Runtimes(u.data) {
		needles = append(needles, index.ShortName(class))
	}
	return needles
}

func (f *framework) dataTriggers(class, method string) []trigger {
	occasions := append(f.dataHooks(class, method), f.dataCasts(class, method)...)
	if len(occasions) == 0 {
		return nil
	}
	return []trigger{{occasions: occasions, resolution: target.Typed}}
}

func (f *framework) dataHooks(class, method string) []occasion {
	if !f.basedOn(class, dataContract) {
		return nil
	}
	look, ok := f.h.Lookup(target.Method, class, method)
	if !ok {
		return nil
	}
	stage, ok := dataStageOf(look)
	if !ok {
		return nil
	}
	return f.dataUses(class, method, stage)
}

func (f *framework) dataUses(data, method string, stage dataStage) []occasion {
	occasions := []occasion{dataUse{data: data, method: method, stage: stage}}
	if !stage.nests() {
		return occasions
	}
	for _, outer := range f.dataOuters(data, method) {
		occasions = append(occasions, dataUse{data: outer, stage: stage, depth: dataNested})
	}
	return occasions
}
