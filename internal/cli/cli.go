package cli

import (
	"slices"
	"strings"
)

const (
	longPrefix      = "--"
	shortPrefix     = "-"
	valueSeparator  = "="
	helpID          = "help"
	versionID       = "version"
	helpLong        = "help"
	versionLong     = "version"
	helpShort       = 'h'
	versionShort    = 'V'
	helpText        = "Print help"
	versionText     = "Print version"
	helpCommand     = "help"
	helpAbout       = "Print this message or the help of the given subcommand(s)"
	helpCommandArg  = "COMMAND"
	helpCommandText = "Print help for the subcommand(s)"
	commandValue    = "COMMAND"
)

type Arg struct {
	ID             string
	Long           string
	Short          rune
	ValueName      string
	Help           string
	Positional     bool
	Multiple       bool
	Variadic       bool
	Required       bool
	Values         []string
	RequiredUnless string
	ConflictsWith  string
	Requires       string
}

func (a *Arg) takesValue() bool {
	return len(a.ValueName) > 0
}

type Command struct {
	Name        string
	About       string
	Version     string
	Args        []Arg
	Subcommands []Command
}

type Stream uint8

const (
	Stdout Stream = iota
	Stderr
)

type Exit struct {
	Text   string
	Stream Stream
}

type Matches struct {
	Subcommand string
	Sub        *Matches
	values     map[string][]string
}

func (m *Matches) Value(id string) string {
	return m.values[id][0]
}

func (m *Matches) Values(id string) []string {
	return m.values[id]
}

func (m *Matches) Has(id string) bool {
	_, present := m.values[id]
	return present
}

type level struct {
	command *Command
	path    []string
	args    []Arg
}

func newLevel(command *Command, path []string) *level {
	args := slices.Clone(command.Args)
	args = append(args, Arg{ID: helpID, Long: helpLong, Short: helpShort, Help: helpText})
	if len(command.Version) > 0 {
		args = append(args, Arg{ID: versionID, Long: versionLong, Short: versionShort, Help: versionText})
	}
	return &level{command: command, path: append(slices.Clone(path), command.Name), args: args}
}

func (l *level) subcommands() []Command {
	if len(l.command.Subcommands) == 0 {
		return nil
	}
	return append(slices.Clone(l.command.Subcommands), helpSubcommand())
}

func helpSubcommand() Command {
	return Command{Name: helpCommand, About: helpAbout}
}

func (l *level) subcommandNames() []string {
	commands := l.subcommands()
	names := make([]string, len(commands))
	for index := range commands {
		names[index] = commands[index].Name
	}
	return names
}

func (l *level) subcommand(name string) (*Command, bool) {
	commands := l.subcommands()
	index := slices.IndexFunc(commands, func(command Command) bool { return command.Name == name })
	if index < 0 {
		return nil, false
	}
	return &commands[index], true
}

func (l *level) long(name string) (*Arg, bool) {
	index := slices.IndexFunc(l.args, func(arg Arg) bool { return !arg.Positional && arg.Long == name })
	if index < 0 {
		return nil, false
	}
	return &l.args[index], true
}

func (l *level) short(name rune) (*Arg, bool) {
	index := slices.IndexFunc(l.args, func(arg Arg) bool { return !arg.Positional && arg.Short == name })
	if index < 0 {
		return nil, false
	}
	return &l.args[index], true
}

func (l *level) longs() []string {
	var names []string
	for index := range l.args {
		if !l.args[index].Positional {
			names = append(names, l.args[index].Long)
		}
	}
	return names
}

func (l *level) positionals() []*Arg {
	var found []*Arg
	for index := range l.args {
		if l.args[index].Positional {
			found = append(found, &l.args[index])
		}
	}
	return found
}

func Parse(root *Command, args []string) (*Matches, *Exit) {
	return parseLevel(newLevel(root, nil), args)
}

type parser struct {
	*level
	tokens   []string
	next     int
	values   map[string][]string
	used     []string
	trailing bool
	filled   int
}

func parseLevel(l *level, tokens []string) (*Matches, *Exit) {
	p := &parser{level: l, tokens: tokens, values: make(map[string][]string)}
	for p.next < len(p.tokens) {
		token := p.tokens[p.next]
		p.next++
		var exit *Exit
		var sub *Matches
		switch {
		case p.trailing:
			sub, exit = p.operand(token)
		case token == longPrefix:
			p.trailing = true
		case strings.HasPrefix(token, longPrefix):
			exit = p.longOption(token)
		case strings.HasPrefix(token, shortPrefix) && len(token) > len(shortPrefix):
			exit = p.shortOptions(token)
		default:
			sub, exit = p.operand(token)
		}
		if exit != nil || sub != nil {
			return sub, exit
		}
	}
	return p.finish()
}

func (p *parser) finish() (*Matches, *Exit) {
	if len(p.command.Subcommands) > 0 {
		return nil, &Exit{Text: p.help(), Stream: Stderr}
	}
	for index := range p.args {
		arg := &p.args[index]
		if p.present(arg.ID) && arg.ConflictsWith != "" && p.present(arg.ConflictsWith) {
			return nil, p.conflictError(arg, p.byID(arg.ConflictsWith))
		}
	}
	var missing []string
	for _, arg := range p.required() {
		if !p.present(arg.ID) {
			missing = append(missing, arg.spec())
		}
	}
	for index := range p.args {
		arg := &p.args[index]
		if arg.RequiredUnless != "" && !p.present(arg.ID) && !p.present(arg.RequiredUnless) {
			missing = append(missing, arg.spec())
		}
		if arg.Requires != "" && p.present(arg.ID) && !p.present(arg.Requires) {
			missing = append(missing, p.byID(arg.Requires).spec())
		}
	}
	if len(missing) > 0 {
		return nil, p.missingError(missing)
	}
	return &Matches{values: p.values}, nil
}

func (p *parser) present(id string) bool {
	_, present := p.values[id]
	return present
}

func (l *level) byID(id string) *Arg {
	return &l.args[slices.IndexFunc(l.args, func(arg Arg) bool { return arg.ID == id })]
}

func (p *parser) remaining() []string {
	return p.tokens[p.next:]
}

func (p *parser) operand(token string) (*Matches, *Exit) {
	if len(p.command.Subcommands) > 0 {
		return p.enter(token)
	}
	positionals := p.positionals()
	if p.filled >= len(positionals) {
		return nil, p.unknownError(token, "")
	}
	arg := positionals[p.filled]
	if len(token) == 0 {
		return nil, missingValueError(arg)
	}
	p.values[arg.ID] = append(p.values[arg.ID], token)
	p.used = append(p.used, arg.ID)
	if !arg.Multiple {
		p.filled++
	}
	return nil, nil
}

func (p *parser) enter(name string) (*Matches, *Exit) {
	if p.trailing {
		tip := ""
		if _, exists := p.subcommand(name); exists {
			tip = subcommandAfterSeparatorTip(name)
		}
		return nil, p.unknownError(name, tip)
	}
	command, exists := p.subcommand(name)
	if !exists {
		return nil, unrecognizedError(name, similar(name, p.subcommandNames()), p.usage(p.used))
	}
	if command.Name == helpCommand {
		return nil, p.helpFor(p.remaining())
	}
	sub, exit := parseLevel(newLevel(command, p.path), p.remaining())
	if exit != nil {
		return nil, exit
	}
	return &Matches{Subcommand: command.Name, Sub: sub, values: p.values}, nil
}

func (p *parser) helpFor(names []string) *Exit {
	current := p.level
	for _, name := range names {
		command, exists := current.subcommand(name)
		if !exists {
			return unrecognizedError(name, nil, current.usage(nil))
		}
		if command.Name == helpCommand {
			return &Exit{Text: renderHelpSubcommand(current.path)}
		}
		current = newLevel(command, current.path)
	}
	return &Exit{Text: current.help()}
}

func (p *parser) longOption(token string) *Exit {
	name, inline, hasInline := strings.Cut(strings.TrimPrefix(token, longPrefix), valueSeparator)
	arg, known := p.long(name)
	if !known {
		return p.unknownLong(name)
	}
	if !arg.takesValue() {
		if hasInline {
			p.used = append(p.used, arg.ID)
			return p.unexpectedValueError(inline, arg)
		}
		return p.flag(arg)
	}
	if hasInline {
		return p.assign(arg, inline)
	}
	return p.assignNext(arg)
}

func (p *parser) shortOptions(token string) *Exit {
	cluster := []rune(strings.TrimPrefix(token, shortPrefix))
	for index, name := range cluster {
		arg, known := p.short(name)
		if !known {
			flag := shortPrefix + string(name)
			return p.unknownError(flag, p.trailingTip(flag))
		}
		if !arg.takesValue() {
			if exit := p.flag(arg); exit != nil {
				return exit
			}
			continue
		}
		rest := strings.TrimPrefix(string(cluster[index+1:]), valueSeparator)
		if len(rest) > 0 || index+1 < len(cluster) {
			return p.assign(arg, rest)
		}
		return p.assignNext(arg)
	}
	return nil
}

func (p *parser) flag(arg *Arg) *Exit {
	switch arg.ID {
	case helpID:
		return &Exit{Text: p.help()}
	case versionID:
		return &Exit{Text: p.version()}
	}
	p.values[arg.ID] = nil
	p.used = append(p.used, arg.ID)
	return nil
}

func (p *parser) assignNext(arg *Arg) *Exit {
	if p.next >= len(p.tokens) {
		return missingValueError(arg)
	}
	next := p.tokens[p.next]
	if !flagLike(next) {
		p.next++
		if exit := p.assign(arg, next); exit != nil || !arg.Variadic {
			return exit
		}
		for p.next < len(p.tokens) && !flagLike(p.tokens[p.next]) {
			if exit := p.assign(arg, p.tokens[p.next]); exit != nil {
				return exit
			}
			p.next++
		}
		return nil
	}
	if known := p.knownFlag(next); !known {
		p.next++
		if long, isLong := strings.CutPrefix(next, longPrefix); isLong {
			name, _, _ := strings.Cut(long, valueSeparator)
			return p.unknownLong(name)
		}
		flag := shortPrefix + string([]rune(next)[1])
		return p.unknownError(flag, p.trailingTip(flag))
	}
	return missingValueError(arg)
}

func flagLike(token string) bool {
	return strings.HasPrefix(token, shortPrefix) && len(token) > len(shortPrefix)
}

func (p *parser) knownFlag(token string) bool {
	if token == longPrefix {
		return true
	}
	if long, isLong := strings.CutPrefix(token, longPrefix); isLong {
		name, _, _ := strings.Cut(long, valueSeparator)
		_, known := p.long(name)
		return known
	}
	_, known := p.short([]rune(token)[1])
	return known
}

func (p *parser) assign(arg *Arg, value string) *Exit {
	if _, present := p.values[arg.ID]; present && !arg.Multiple && !arg.Variadic {
		return p.repeatedError(arg)
	}
	if len(value) == 0 {
		return missingValueError(arg)
	}
	if len(arg.Values) > 0 && !slices.Contains(arg.Values, value) {
		return invalidValueError(arg, value)
	}
	p.values[arg.ID] = append(p.values[arg.ID], value)
	p.used = append(p.used, arg.ID)
	return nil
}

func (p *parser) unknownLong(name string) *Exit {
	token := longPrefix + name
	if suggestion, found := mostSimilar(name, p.longs()); found {
		arg, _ := p.long(suggestion)
		p.used = append(p.used, arg.ID)
		return p.unknownError(token, similarArgumentTip(longPrefix+suggestion))
	}
	if tip, found := p.subcommandFlagTip(name); found {
		return p.unknownError(token, tip)
	}
	return p.unknownError(token, p.trailingTip(token))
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
