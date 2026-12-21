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
	possibleOpen      = " [possible values: "
	possibleClose     = "]"
	listSeparator     = ", "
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
	errConflictsWith  = " cannot be used with "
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
	if len(a.Values) == 0 {
		return a.Help
	}
	return a.Help + possibleOpen + strings.Join(a.Values, listSeparator) + possibleClose
}

func (l *level) commandPath() string {
	return strings.Join(l.path, space)
}

func builtIn(arg *Arg) bool {
	return arg.ID == helpID || arg.ID == versionID
}

func (l *level) usage(used []string) string {
	parts := []string{l.commandPath()}
	optional := false
	var options []string
	for index := range l.args {
		arg := &l.args[index]
		if arg.Positional {
			continue
		}
		switch {
		case arg.Required || slices.Contains(used, arg.ID):
			options = append(options, arg.spec())
		case !builtIn(arg):
			optional = true
		}
	}
	if optional {
		parts = append(parts, optionsMarker)
	}
	parts = append(parts, options...)
	for _, arg := range l.positionals() {
		parts = append(parts, arg.spec())
	}
	if len(l.command.Subcommands) > 0 {
		parts = append(parts, valueOpen+commandValue+valueClose)
	}
	return strings.Join(parts, space)
}

func (l *level) required() []*Arg {
	var options, positionals []*Arg
	for index := range l.args {
		arg := &l.args[index]
		if !arg.Required {
			continue
		}
		if arg.Positional {
			positionals = append(positionals, arg)
			continue
		}
		options = append(options, arg)
	}
	return append(options, positionals...)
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

func renderHelpSubcommand(path []string) string {
	command := helpSubcommand()
	helpLevel := &level{
		command: &command,
		path:    append(slices.Clone(path), command.Name),
		args:    []Arg{{ID: helpCommandArg, ValueName: helpCommandArg, Help: helpCommandText, Positional: true, Multiple: true}},
	}
	return helpLevel.help()
}

func (l *level) version() string {
	return l.command.Name + space + l.command.Version + newline
}

func usageError(message, tip, usage string) *Exit {
	text := errorPrefix + message + newline + newline
	if len(tip) > 0 {
		text += tipPrefix + tip + newline + newline
	}
	return &Exit{Text: text + usagePrefix + usage + newline + newline + moreInformation + newline, Stream: Stderr}
}

func valueError(message string, arg *Arg, tip string) *Exit {
	text := errorPrefix + message + newline
	if len(arg.Values) > 0 {
		text += possibleLine + strings.Join(arg.Values, listSeparator) + possibleClose + newline
	}
	if len(tip) > 0 {
		text += newline + tipPrefix + tip + newline
	}
	return &Exit{Text: text + newline + moreInformation + newline, Stream: Stderr}
}

func (p *parser) unknownError(token, tip string) *Exit {
	return usageError(unexpectedFound+quoted(token)+found, tip, p.usage(p.used))
}

func (p *parser) trailingTip(token string) string {
	if p.trailing || len(p.positionals()) == 0 {
		return ""
	}
	return tipTrailingStart + quoted(token) + tipTrailingMiddle + quoted(longPrefix+space+token)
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
	tip := ""
	switch len(suggestions) {
	case 0:
	case 1:
		tip = tipSimilarCommand + quoted(suggestions[0])
	default:
		names := make([]string, len(suggestions))
		for index, suggestion := range suggestions {
			names[index] = quoted(suggestion)
		}
		tip = tipSimilarMany + strings.Join(names, listSeparator)
	}
	return usageError(errUnrecognized+quoted(name), tip, usage)
}

func (p *parser) missingError(missing []string) *Exit {
	return usageError(errMissing+newline+sectionIndent+strings.Join(missing, newline+sectionIndent), "", p.usage(p.used))
}

func invalidValueError(arg *Arg, value string) *Exit {
	tip := ""
	if suggestion, found := mostSimilar(value, arg.Values); found {
		tip = tipSimilarValue + quoted(suggestion)
	}
	return valueError(errInvalidValue+quoted(value)+errFor+quoted(arg.spec()), arg, tip)
}

func missingValueError(arg *Arg) *Exit {
	return valueError(errValueRequired+quoted(arg.spec())+errNoneSupplied, arg, "")
}

func (p *parser) conflictError(arg, other *Arg) *Exit {
	return usageError(errRepeatedStart+quoted(arg.spec())+errConflictsWith+quoted(other.spec()), "", p.usage(p.used))
}

func (p *parser) repeatedError(arg *Arg) *Exit {
	return usageError(errRepeatedStart+quoted(arg.spec())+errRepeatedEnd, "", p.usage(p.used))
}

func (p *parser) unexpectedValueError(value string, arg *Arg) *Exit {
	return usageError(errUnexpectedVal+quoted(value)+errFor+quoted(arg.spec())+errNoMoreExpected, "", p.usage(p.used))
}
