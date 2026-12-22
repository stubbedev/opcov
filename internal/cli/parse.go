package cli

import (
	"slices"
	"strings"
)

type pending struct {
	arg    *Arg
	values []string
}

type parser struct {
	*level
	matches  *Matches
	tokens   []string
	next     int
	pending  *pending
	awaiting bool
	trailing bool
	filled   int
}

func Parse(root *Command, args []string) (*Matches, *Exit) {
	return parseLevel(newLevel(root, nil), args)
}

func parseLevel(l *level, tokens []string) (*Matches, *Exit) {
	p := &parser{level: l, tokens: tokens, matches: &Matches{values: map[string][]string{}, numbers: map[string]uint64{}}}
	for p.next < len(p.tokens) {
		token := p.tokens[p.next]
		p.next++
		var exit *Exit
		switch {
		case p.trailing:
			exit = p.operand(token)
		case token == longPrefix:
			p.trailing, p.awaiting = true, false
		case strings.HasPrefix(token, longPrefix):
			exit = p.longOption(token)
		case strings.HasPrefix(token, shortPrefix) && len(token) > len(shortPrefix):
			exit = p.shortOptions(token)
		case p.awaiting:
			p.pending.values = append(p.pending.values, token)
			p.awaiting = p.pending.arg.Variadic
		default:
			exit = p.operand(token)
		}
		if exit != nil {
			return nil, exit
		}
		if p.matches.Sub != nil {
			return p.matches, nil
		}
	}
	return p.finish()
}

func (p *parser) finish() (*Matches, *Exit) {
	if exit := p.resolve(); exit != nil {
		return nil, exit
	}
	if len(p.command.Subcommands) > 0 {
		return nil, &Exit{Text: p.help(), Stream: Stderr}
	}
	if exit := p.checkConflicts(); exit != nil {
		return nil, exit
	}
	if exit := p.checkRequired(); exit != nil {
		return nil, exit
	}
	for index := range p.args {
		arg := &p.args[index]
		if arg.Default == "" || p.matches.Has(arg.ID) {
			continue
		}
		if exit := p.accept(arg, arg.Default); exit != nil {
			return nil, exit
		}
	}
	return p.matches, nil
}

func (p *parser) conflicting(arg, other *Arg) bool {
	if arg.ConflictsWith == other.ID || other.ConflictsWith == arg.ID {
		return true
	}
	return slices.ContainsFunc(p.command.Groups, func(group ExactlyOne) bool {
		return slices.Contains(group.Args, arg.ID) && slices.Contains(group.Args, other.ID)
	})
}

func (p *parser) givenArgs() []*Arg {
	given := make([]*Arg, len(p.matches.given))
	for index, id := range p.matches.given {
		given[index], _ = p.byID(id)
	}
	return given
}

func (p *parser) checkConflicts() *Exit {
	given := p.givenArgs()
	for _, arg := range given {
		var conflicts []*Arg
		for _, other := range given {
			if other != arg && p.conflicting(arg, other) {
				conflicts = append(conflicts, other)
			}
		}
		if len(conflicts) == 0 {
			continue
		}
		var used, required []string
		for _, other := range given {
			if !slices.Contains(conflicts, other) {
				used = append(used, other.ID)
			}
		}
		for _, id := range used {
			if arg, _ := p.byID(id); arg.Requires != "" && !p.matches.Has(arg.Requires) {
				required = append(required, arg.Requires)
			}
		}
		return p.conflictError(arg, conflicts, append(required, used...))
	}
	return nil
}

func (p *parser) satisfied(id string) bool {
	if _, isArg := p.byID(id); isArg {
		return p.matches.Has(id)
	}
	return slices.ContainsFunc(p.group(id).Args, p.matches.Has)
}

func (p *parser) checkRequired() *Exit {
	var implied, conditional []string
	for _, arg := range p.givenArgs() {
		if arg.Requires != "" {
			implied = append(implied, arg.Requires)
		}
	}
	for index := range p.args {
		if arg := &p.args[index]; arg.RequiredUnless != "" && !p.matches.Has(arg.RequiredUnless) {
			conditional = append(conditional, arg.ID)
		}
	}
	missing := slices.DeleteFunc(slices.Concat(p.required(), implied, conditional), p.satisfied)
	if len(missing) == 0 {
		return nil
	}
	return p.missingError(missing, slices.Concat(implied, p.matches.given, missing))
}

func (p *parser) remaining() []string {
	return p.tokens[p.next:]
}

func (p *parser) operand(token string) *Exit {
	if len(p.command.Subcommands) > 0 {
		return p.enter(token)
	}
	positionals := p.positionals()
	if p.filled >= len(positionals) {
		return unknownError(token, nil, p.usage(nil))
	}
	arg := positionals[p.filled]
	if arg.Last && !p.trailing {
		return unknownError(token, nil, p.usage(nil))
	}
	if p.pending == nil || p.pending.arg != arg {
		if exit := p.resolve(); exit != nil {
			return exit
		}
		p.pending = &pending{arg: arg}
	}
	p.pending.values = append(p.pending.values, token)
	if !arg.Multiple {
		p.filled++
	}
	return nil
}

func (p *parser) enter(name string) *Exit {
	if p.trailing {
		var tips []string
		if _, exists := p.subcommand(name); exists {
			tips = []string{subcommandAfterSeparatorTip(name)}
		}
		return unknownError(name, tips, p.usage(nil))
	}
	command, exists := p.subcommand(name)
	if !exists {
		return unrecognizedError(name, similar(name, p.subcommandNames()), p.usage(nil))
	}
	if command.Name == helpCommand {
		return p.helpFor(p.remaining())
	}
	sub, exit := parseLevel(newLevel(command, p.path), p.remaining())
	if exit != nil {
		return exit
	}
	p.matches.Subcommand, p.matches.Sub = command.Name, sub
	return nil
}

func (p *parser) helpFor(names []string) *Exit {
	current := p.level
	for index, name := range names {
		command, exists := current.subcommand(name)
		if !exists {
			return unrecognizedError(name, nil, current.usage(nil))
		}
		if command.Name == helpCommand {
			help := helpLevel(current.path)
			if rest := names[index+1:]; len(rest) > 0 {
				return &Exit{Text: usageText(errUnrecognized+quoted(rest[0]), nil, help.usage(nil)), Stream: Stderr}
			}
			return &Exit{Text: help.help()}
		}
		current = newLevel(command, current.path)
	}
	return &Exit{Text: current.help()}
}

func (p *parser) longOption(token string) *Exit {
	name, inline, hasInline := strings.Cut(strings.TrimPrefix(token, longPrefix), valueSeparator)
	arg, known := p.long(name)
	switch {
	case !known:
		return p.unknownLong(name)
	case !arg.takesValue() && hasInline:
		return p.unexpectedValueError(inline, arg)
	case !arg.takesValue():
		return p.react(arg, nil)
	case hasInline:
		return p.react(arg, []string{inline})
	}
	return p.await(arg)
}

func (p *parser) shortOptions(token string) *Exit {
	cluster := []rune(strings.TrimPrefix(token, shortPrefix))
	for index, name := range cluster {
		arg, known := p.short(name)
		if !known {
			flag := shortPrefix + string(name)
			return unknownError(flag, p.trailingTip(flag), p.usage(nil))
		}
		if !arg.takesValue() {
			if exit := p.react(arg, nil); exit != nil {
				return exit
			}
			continue
		}
		if index+1 < len(cluster) {
			return p.react(arg, []string{strings.TrimPrefix(string(cluster[index+1:]), valueSeparator)})
		}
		return p.await(arg)
	}
	return nil
}

func (p *parser) await(arg *Arg) *Exit {
	if exit := p.resolve(); exit != nil {
		return exit
	}
	p.pending, p.awaiting = &pending{arg: arg}, true
	return nil
}

func (p *parser) resolve() *Exit {
	if p.pending == nil {
		return nil
	}
	resolved := p.pending
	p.pending, p.awaiting = nil, false
	return p.react(resolved.arg, resolved.values)
}

func (p *parser) react(arg *Arg, values []string) *Exit {
	if exit := p.resolve(); exit != nil {
		return exit
	}
	switch {
	case arg.ID == helpID:
		return &Exit{Text: p.help()}
	case arg.ID == versionID:
		return &Exit{Text: p.version()}
	case arg.takesValue() && len(values) == 0:
		return missingValueError(arg, arg.Values)
	case p.matches.Has(arg.ID) && !arg.repeatable():
		p.matches.given = slices.DeleteFunc(p.matches.given, func(id string) bool { return id == arg.ID })
		return p.repeatedError(arg)
	}
	p.give(arg)
	for _, value := range values {
		if exit := p.accept(arg, value); exit != nil {
			return exit
		}
	}
	return nil
}

func (p *parser) give(arg *Arg) {
	if !p.matches.Has(arg.ID) {
		p.matches.given = append(p.matches.given, arg.ID)
	}
}

func (p *parser) accept(arg *Arg, value string) *Exit {
	switch {
	case arg.Accepts == NonEmpty && value == "":
		return missingValueError(arg, arg.Values)
	case len(arg.Values) > 0 && !slices.Contains(arg.Values, value):
		return invalidValueError(arg, value)
	case arg.Accepts == Uint32:
		return p.acceptNumber(arg, value, parseUint32)
	case arg.Accepts == Uint64:
		return p.acceptNumber(arg, value, parseUint64)
	}
	p.matches.values[arg.ID] = append(p.matches.values[arg.ID], value)
	return nil
}

func (p *parser) acceptNumber(arg *Arg, value string, parse func(string) (uint64, string)) *Exit {
	number, problem := parse(value)
	if problem != "" {
		return unparsableError(arg, value, problem)
	}
	p.matches.numbers[arg.ID] = number
	return nil
}

func (p *parser) unknownLong(name string) *Exit {
	token := longPrefix + name
	if suggestion, found := mostSimilar(name, p.longs()); found {
		tips := []string{similarArgumentTip(longPrefix + suggestion)}
		if slices.ContainsFunc(p.args, func(arg Arg) bool { return arg.Last }) {
			tips = append(tips, p.trailingTip(token)...)
		}
		arg, _ := p.long(suggestion)
		_ = p.resolve()
		p.give(arg)
		return unknownError(token, tips, p.usage(p.matches.given))
	}
	tips := p.trailingTip(token)
	if tip, found := p.subcommandFlagTip(name); found {
		tips = append(tips, tip)
	}
	_ = p.resolve()
	return unknownError(token, tips, p.usage(p.matches.given))
}

func (p *parser) subcommandFlagTip(name string) (string, bool) {
	best, tip := -1, ""
	for _, command := range p.command.Subcommands {
		suggestion, found := mostSimilar(name, newLevel(&command, p.path).longs())
		if !found {
			continue
		}
		position := slices.Index(p.remaining(), command.Name)
		if position < 0 || (best >= 0 && position >= best) {
			continue
		}
		best, tip = position, subcommandFlagTip(command.Name, longPrefix+suggestion)
	}
	return tip, best >= 0
}
