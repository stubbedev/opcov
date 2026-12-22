package cli

import "slices"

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

type Accepts uint8

const (
	NonEmpty Accepts = iota
	AnyText
	Uint32
	Uint64
)

type Arg struct {
	ID             string
	Long           string
	Short          rune
	ValueName      string
	Help           string
	Default        string
	Accepts        Accepts
	Positional     bool
	Last           bool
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

func (a *Arg) repeatable() bool {
	return a.Multiple || a.Variadic
}

type ExactlyOne struct {
	ID   string
	Args []string
}

type Command struct {
	Name        string
	About       string
	Version     string
	Args        []Arg
	Groups      []ExactlyOne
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
	numbers    map[string]uint64
	given      []string
}

func (m *Matches) Value(id string) string {
	return m.values[id][0]
}

func (m *Matches) Values(id string) []string {
	return m.values[id]
}

func (m *Matches) Number(id string) uint64 {
	return m.numbers[id]
}

func (m *Matches) Has(id string) bool {
	return slices.Contains(m.given, id)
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

func (l *level) byID(id string) (*Arg, bool) {
	index := slices.IndexFunc(l.args, func(arg Arg) bool { return arg.ID == id })
	if index < 0 {
		return nil, false
	}
	return &l.args[index], true
}

func (l *level) group(id string) *ExactlyOne {
	return &l.command.Groups[slices.IndexFunc(l.command.Groups, func(group ExactlyOne) bool { return group.ID == id })]
}

func (l *level) grouped(id string) bool {
	return slices.ContainsFunc(l.command.Groups, func(group ExactlyOne) bool { return slices.Contains(group.Args, id) })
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
