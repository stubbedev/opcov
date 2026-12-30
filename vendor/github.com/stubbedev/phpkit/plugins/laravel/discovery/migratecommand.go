package discovery

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/token"
)

const (
	artisanFacade         = `Illuminate\Support\Facades\Artisan`
	artisanAlias          = "Artisan"
	commandParam          = "command"
	parametersParam       = "parameters"
	argumentsParam        = "arguments"
	callMethod            = "call"
	queueMethod           = "queue"
	callSilentMethod      = "callSilent"
	callSilentlyMethod    = "callSilently"
	artisanMethod         = "artisan"
	migrateCommand        = "migrate"
	migrateFreshCommand   = "migrate:fresh"
	migrateRefreshCommand = "migrate:refresh"
	pathOption            = "--path"
	realpathOption        = "--realpath"
	commandAt             = 0
	parametersAt          = 1
)

type commandInput uint8

const (
	parametersInput commandInput = iota
	commandLineInput
)

type commandCaller struct {
	method     string
	parameters string
	input      commandInput
}

var (
	artisanCallers = [...]commandCaller{
		{callMethod, parametersParam, commandLineInput},
		{queueMethod, parametersParam, commandLineInput},
	}
	thisCallers = [...]commandCaller{
		{callMethod, argumentsParam, parametersInput},
		{callSilentMethod, argumentsParam, parametersInput},
		{callSilentlyMethod, argumentsParam, parametersInput},
		{artisanMethod, parametersParam, commandLineInput},
	}
	migratingCommands = [...]string{migrateCommand, migrateFreshCommand, migrateRefreshCommand}
)

func isArtisan(class string) bool {
	return strings.EqualFold(class, artisanFacade) || strings.EqualFold(class, artisanAlias)
}

func commandRegistration(f *phpfile.File, method ast.Expr, args ast.ArgList, callers []commandCaller) registration {
	at := slices.IndexFunc(callers, func(c commandCaller) bool { return f.Is(method, c.method) })
	if at < 0 {
		return registration{}
	}
	x, ok := args.Find(commandAt, commandParam, f.Src)
	if !ok {
		return registration{}
	}
	command, ok := f.Literal(x)
	if !ok || !slices.Contains(migratingCommands[:], commandName(command)) {
		return registration{}
	}
	c := callers[at]
	return registration{kind: runsCommand, args: args, param: c.parameters, position: parametersAt, input: c.input, command: command}
}

func commandName(command string) string {
	if end := strings.IndexFunc(command, unicode.IsSpace); end >= 0 {
		return command[:end]
	}
	return command
}

type migrateOptions struct {
	paths    []string
	realpath bool
}

func (e Environment) migrated(f *phpfile.File, r registration) (paths []string, known bool) {
	opts, known := e.migrateOptions(f, r)
	resolve := func(path string) string { return filepath.Join(e.Root, path) }
	if opts.realpath {
		resolve = e.absolute
	}
	for i, path := range opts.paths {
		opts.paths[i] = resolve(path)
	}
	return opts.paths, known
}

func (e Environment) migrateOptions(f *phpfile.File, r registration) (migrateOptions, bool) {
	x, given := r.args.Find(r.position, r.param, f.Src)
	if !given {
		return r.commandLine()
	}
	in := consteval.New(f.Src, f.Names, e.Options(f.Name))
	v := in.Eval(x)
	switch {
	case v.Kind() != consteval.Array:
		return migrateOptions{}, false
	case v.Items().Len() == 0 && v.Complete():
		return r.commandLine()
	case commandName(r.command) != r.command:
		return migrateOptions{}, true
	}
	opts, known := migrateOptions{}, v.Complete()
	for _, item := range v.Items().All() {
		key, named := item.Key.Text()
		var ok bool
		switch {
		case !named:
			continue
		case key == pathOption:
			opts.paths, ok = optionPaths(item.Value)
		case key == realpathOption:
			opts.realpath, ok = item.Value.BoolCast()
		default:
			continue
		}
		known = known && ok
	}
	return opts, known
}

func optionPaths(v consteval.Value) ([]string, bool) {
	if given, ok := v.BoolCast(); !ok || !given {
		return nil, ok
	}
	if v.Kind() != consteval.Array {
		path, ok := v.StringCast()
		return []string{strings.Clone(path)}, ok
	}
	paths := texts(v)
	return paths, v.Complete() && len(paths) == v.Items().Len()
}

func (r registration) commandLine() (migrateOptions, bool) {
	var opts migrateOptions
	if r.input != commandLineInput {
		return opts, true
	}
	words := strings.Fields(r.command)
	for i := 1; i < len(words); i++ {
		word := words[i]
		if strings.ContainsRune(word, token.CharDoubleQuote) || strings.ContainsRune(word, token.CharSingleQuote) {
			return opts, false
		}
		name, value, valued := strings.Cut(word, string(token.CharEquals))
		switch name {
		case realpathOption:
			opts.realpath = true
		case pathOption:
			if !valued {
				if i+1 == len(words) || words[i+1][0] == token.CharMinus {
					return opts, false
				}
				i++
				value = words[i]
			}
			opts.paths = append(opts.paths, strings.Clone(value))
		}
	}
	return opts, true
}
