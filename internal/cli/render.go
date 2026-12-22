package cli

import (
	"fmt"
	"slices"
	"strings"
)

const (
	space             = " "
	newline           = "\n"
	sectionIndent     = "  "
	columnGap         = "  "
	noShortIndent     = "    "
	shortSeparator    = ", "
	valueOpen         = "<"
	valueClose        = ">"
	optionalOpen      = "["
	optionalClose     = "]"
	repeated          = "..."
	optionsMarker     = "[OPTIONS]"
	usagePrefix       = "Usage: "
	commandsHeading   = "Commands:"
	argumentsHeading  = "Arguments:"
	optionsHeading    = "Options:"
	defaultOpen       = " [default: "
	possibleOpen      = " [possible values: "
	possibleClose     = "]"
	listSeparator     = ", "
	alternative       = "|"
	explanation       = ": "
	errorPrefix       = "error: "
	tipPrefix         = "  tip: "
	moreInformation   = "For more information, try '--help'."
	quote             = "'"
	possibleLine      = "  [possible values: "
	errUnrecognized   = "unrecognized subcommand "
	errMissing        = "the following required arguments were not provided:"
	errInvalidValue   = "invalid value "
	errFor            = " for "
	errValueRequired  = "a value is required for "
	errNoneSupplied   = " but none was supplied"
	errRepeatedStart  = "the argument "
	errRepeatedEnd    = " cannot be used multiple times"
	errConflictsWith  = " cannot be used with"
	errUnexpectedVal  = "unexpected value "
	errNoMoreExpected = " found; no more were expected"
	tipSimilarArg     = "a similar argument exists: "
	tipSimilarValue   = "a similar value exists: "
	tipSimilarCommand = "a similar subcommand exists: "
	tipSimilarMany    = "some similar subcommands exist: "
	tipTrailingStart  = "to pass "
	tipTrailingMiddle = " as a value, use "
	tipSubcommandFlag = " exists"
	tipAfterSeparator = "subcommand %s exists; to use it, remove the '--' before it"
	unexpectedFound   = "unexpected argument "
	found             = " found"
)

func quoted(text string) string {
	return quote + text + quote
}

func (a *Arg) spec() string {
	switch {
	case a.Positional && a.Required:
		return valueOpen + a.ValueName + valueClose + a.repetition()
	case a.Positional:
		return optionalOpen + a.ValueName + optionalClose + a.repetition()
	case a.takesValue() && a.Variadic:
		return longPrefix + a.Long + space + valueOpen + a.ValueName + valueClose + repeated
	case a.takesValue():
		return longPrefix + a.Long + space + valueOpen + a.ValueName + valueClose
	}
	return longPrefix + a.Long
}

func (a *Arg) repetition() string {
	if a.Multiple {
		return repeated
	}
	return ""
}

func (a *Arg) helpSpec() string {
	if a.Positional {
		return a.spec()
	}
	if a.Short == 0 {
		return noShortIndent + a.spec()
	}
	return shortPrefix + string(a.Short) + shortSeparator + a.spec()
}

func (a *Arg) helpText() string {
	text := a.Help
	if a.Default != "" {
		text += defaultOpen + a.Default + possibleClose
	}
	if len(a.Values) > 0 {
		text += possibleOpen + strings.Join(a.Values, listSeparator) + possibleClose
	}
	return text
}

func (l *level) commandPath() string {
	return strings.Join(l.path, space)
}

func builtIn(arg *Arg) bool {
	return arg.ID == helpID || arg.ID == versionID
}

func (l *level) usage(used []string) string {
	parts := []string{l.commandPath()}
	if len(used) == 0 && l.hasOptional() {
		parts = append(parts, optionsMarker)
	}
	parts = append(parts, l.optionSpecs(append(l.required(), used...))...)
	for _, arg := range l.positionals() {
		if arg.Last {
			parts = append(parts, longPrefix)
		}
		parts = append(parts, arg.spec())
	}
	if len(l.command.Subcommands) > 0 {
		parts = append(parts, valueOpen+commandValue+valueClose)
	}
	return strings.Join(parts, space)
}

func (l *level) hasOptional() bool {
	return slices.ContainsFunc(l.args, func(arg Arg) bool {
		return !arg.Positional && !arg.Required && !builtIn(&arg) && !l.grouped(arg.ID)
	})
}

func (l *level) optionSpecs(ids []string) []string {
	var options, groups []string
	for _, id := range ids {
		arg, isArg := l.byID(id)
		switch {
		case !isArg:
			groups = appendNew(groups, l.groupSpec(l.group(id)))
		case !arg.Positional && !l.covered(ids, id):
			options = appendNew(options, arg.spec())
		}
	}
	return append(options, groups...)
}

func (l *level) covered(ids []string, id string) bool {
	return slices.ContainsFunc(l.command.Groups, func(group ExactlyOne) bool {
		return slices.Contains(ids, group.ID) && slices.Contains(group.Args, id)
	})
}

func (l *level) groupSpec(group *ExactlyOne) string {
	members := make([]string, len(group.Args))
	for index, id := range group.Args {
		arg, _ := l.byID(id)
		members[index] = arg.spec()
	}
	return valueOpen + strings.Join(members, alternative) + valueClose
}

func appendNew(items []string, item string) []string {
	if slices.Contains(items, item) {
		return items
	}
	return append(items, item)
}

func (l *level) required() []string {
	var required []string
	for index := range l.args {
		if l.args[index].Required {
			required = append(required, l.args[index].ID)
		}
	}
	for _, group := range l.command.Groups {
		required = append(required, group.ID)
	}
	return required
}

type row struct {
	spec string
	help string
}

func section(out *strings.Builder, heading string, rows []row) {
	if len(rows) == 0 {
		return
	}
	width := 0
	for _, each := range rows {
		width = max(width, len(each.spec))
	}
	out.WriteString(newline + heading + newline)
	for _, each := range rows {
		out.WriteString(sectionIndent + each.spec + strings.Repeat(space, width-len(each.spec)) + columnGap + each.help + newline)
	}
}

func (l *level) help() string {
	var out strings.Builder
	out.WriteString(l.command.About + newline + newline + usagePrefix + l.usage(nil) + newline)
	var commands, positionals, options []row
	for _, command := range l.subcommands() {
		commands = append(commands, row{spec: command.Name, help: command.About})
	}
	for index := range l.args {
		arg := &l.args[index]
		if arg.Positional {
			positionals = append(positionals, row{spec: arg.helpSpec(), help: arg.helpText()})
			continue
		}
		options = append(options, row{spec: arg.helpSpec(), help: arg.helpText()})
	}
	section(&out, commandsHeading, commands)
	section(&out, argumentsHeading, positionals)
	section(&out, optionsHeading, options)
	return out.String()
}

func helpLevel(path []string) *level {
	command := helpSubcommand()
	return &level{
		command: &command,
		path:    append(slices.Clone(path), command.Name),
		args:    []Arg{{ID: helpCommandArg, ValueName: helpCommandArg, Help: helpCommandText, Positional: true, Multiple: true}},
	}
}

func (l *level) version() string {
	return l.command.Name + space + l.command.Version + newline
}

func usageError(message string, tips []string, usage string) *Exit {
	return &Exit{Text: usageText(message, tips, usage) + newline + moreInformation + newline, Stream: Stderr}
}

func usageText(message string, tips []string, usage string) string {
	text := errorPrefix + message + newline + newline
	if len(tips) > 0 {
		text += tipPrefix + strings.Join(tips, newline+tipPrefix) + newline + newline
	}
	return text + usagePrefix + usage + newline
}

func valueError(message string, possible []string, tip string) *Exit {
	text := errorPrefix + message + newline
	if len(possible) > 0 {
		text += possibleLine + strings.Join(possible, listSeparator) + possibleClose + newline
	}
	if len(tip) > 0 {
		text += newline + tipPrefix + tip + newline
	}
	return &Exit{Text: text + newline + moreInformation + newline, Stream: Stderr}
}

func unknownError(token string, tips []string, usage string) *Exit {
	return usageError(unexpectedFound+quoted(token)+found, tips, usage)
}

func (l *level) trailingTip(token string) []string {
	if len(l.positionals()) == 0 {
		return nil
	}
	return []string{tipTrailingStart + quoted(token) + tipTrailingMiddle + quoted(longPrefix+space+token)}
}

func similarArgumentTip(name string) string {
	return tipSimilarArg + quoted(name)
}

func subcommandFlagTip(command, flag string) string {
	return quoted(command+space+flag) + tipSubcommandFlag
}

func subcommandAfterSeparatorTip(name string) string {
	return fmt.Sprintf(tipAfterSeparator, quoted(name))
}

func unrecognizedError(name string, suggestions []string, usage string) *Exit {
	var tips []string
	switch len(suggestions) {
	case 0:
	case 1:
		tips = []string{tipSimilarCommand + quoted(suggestions[0])}
	default:
		names := make([]string, len(suggestions))
		for index, suggestion := range suggestions {
			names[index] = quoted(suggestion)
		}
		tips = []string{tipSimilarMany + strings.Join(names, listSeparator)}
	}
	return usageError(errUnrecognized+quoted(name), tips, usage)
}

func (l *level) missingError(missing, used []string) *Exit {
	specs := l.optionSpecs(missing)
	for _, arg := range l.positionals() {
		if slices.Contains(missing, arg.ID) {
			specs = append(specs, arg.spec())
		}
	}
	return usageError(errMissing+itemized(specs), nil, l.usage(used))
}

func itemized(specs []string) string {
	return newline + sectionIndent + strings.Join(specs, newline+sectionIndent)
}

func invalidValueError(arg *Arg, value string) *Exit {
	tip := ""
	if suggestion, found := mostSimilar(value, arg.Values); found {
		tip = tipSimilarValue + quoted(suggestion)
	}
	return valueError(errInvalidValue+quoted(value)+errFor+quoted(arg.spec()), arg.Values, tip)
}

func unparsableError(arg *Arg, value, problem string) *Exit {
	return valueError(errInvalidValue+quoted(value)+errFor+quoted(arg.spec())+explanation+problem, nil, "")
}

func missingValueError(arg *Arg, possible []string) *Exit {
	return valueError(errValueRequired+quoted(arg.spec())+errNoneSupplied, possible, "")
}

func (l *level) conflictError(arg *Arg, conflicts []*Arg, used []string) *Exit {
	message := errRepeatedStart + quoted(arg.spec()) + errConflictsWith
	if len(conflicts) == 1 {
		return usageError(message+space+quoted(conflicts[0].spec()), nil, l.usage(used))
	}
	specs := make([]string, len(conflicts))
	for index, conflict := range conflicts {
		specs[index] = conflict.spec()
	}
	return usageError(message+strings.TrimSuffix(explanation, space)+itemized(specs), nil, l.usage(used))
}

func (p *parser) repeatedError(arg *Arg) *Exit {
	return usageError(errRepeatedStart+quoted(arg.spec())+errRepeatedEnd, nil, p.usage(nil))
}

func (p *parser) unexpectedValueError(value string, arg *Arg) *Exit {
	_ = p.resolve()
	return usageError(errUnexpectedVal+quoted(value)+errFor+quoted(arg.spec())+errNoMoreExpected, nil, p.usage(append(p.matches.given, arg.ID)))
}
