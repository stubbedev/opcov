package discovery

import (
	"maps"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/token"
)

const (
	envFunction          = "env"
	basePathFunction     = "base_path"
	appPathFunction      = "app_path"
	configPathFunction   = "config_path"
	databasePathFunction = "database_path"
	langPathFunction     = "lang_path"
	publicPathFunction   = "public_path"
	resourcePathFunction = "resource_path"
	storagePathFunction  = "storage_path"
	appDir               = "app"
	databaseDir          = "database"
	langDir              = "lang"
	publicDir            = "public"
	resourcesDir         = "resources"
	storageDir           = "storage"
	storagePathVariable  = "LARAVEL_STORAGE_PATH"

	ClassStr        = `Illuminate\Support\Str`
	strAlias        = "Str"
	slugMethod      = "slug"
	snakeMethod     = "snake"
	lowerMethod     = "lower"
	upperMethod     = "upper"
	slugSeparator   = "-"
	snakeDelimiter  = "_"
	slugAt          = "@"
	slugAtWord      = "at"
	envTrue         = "true"
	envFalse        = "false"
	envNull         = "null"
	envEmpty        = "empty"
	envParenOpen    = "("
	envParenClose   = ")"
	quotedMinLength = 2
)

// Environment is what the code of an application may read of where it runs.
type Environment struct {
	Root    string
	Env     func(name string) (string, bool)
	Host    consteval.Host
	Version token.Version
}

func (e Environment) Options(file string) consteval.Options {
	functions := consteval.Builtins(e.Host, e.Version)
	maps.Copy(functions, e.helpers())
	return e.OptionsWith(file, functions)
}

// OptionsWith is Options for a caller that keeps the functions, which Options makes anew, or adds
// to them.
func (e Environment) OptionsWith(file string, functions consteval.Functions) consteval.Options {
	return consteval.Options{
		File:      consteval.StringValue(filepath.ToSlash(file)),
		Functions: functions,
		Constant:  e.constant,
		IndexRule: consteval.IndexRuleFor(e.Version),
	}
}

func (e Environment) constant(r names.Resolved) (consteval.Value, bool) {
	name := r.Effective()
	if v, ok := e.Host.Platform.Constant(name); ok {
		return v, true
	}
	return builtins.Constant(e.Version, name)
}

func (e Environment) helpers() consteval.Functions {
	functions := consteval.Functions{
		envFunction:          {MinArgs: 1, MaxArgs: 2, Call: e.env},
		basePathFunction:     e.path(token.TextNone),
		appPathFunction:      e.path(appDir),
		configPathFunction:   e.path(configDir),
		databasePathFunction: e.path(databaseDir),
		langPathFunction:     e.path(langDir),
		publicPathFunction:   e.path(publicDir),
		resourcePathFunction: e.path(resourcesDir),
		storagePathFunction: consteval.Strict(0, 1, func(args []consteval.Value) consteval.Value {
			base, set := e.Env(storagePathVariable)
			if !set {
				base = e.Root + token.TextPathSeparator + storageDir
			}
			return joinPath(base, args)
		}),
	}
	methods := map[string]consteval.Function{
		slugMethod:  consteval.Strict(1, 2, slug),
		snakeMethod: consteval.Strict(1, 2, snake),
		lowerMethod: textMethod(strings.ToLower),
		upperMethod: textMethod(strings.ToUpper),
	}
	for method, fn := range methods {
		functions[consteval.MethodKey(ClassStr, method)] = fn
		functions[consteval.MethodKey(strAlias, method)] = fn
	}
	return functions
}

func (e Environment) env(args []consteval.Value) consteval.Value {
	key, ok := args[0].StringCast()
	if !ok || args[0].Kind() == consteval.Array {
		return consteval.UnknownValue()
	}
	if raw, set := e.Env(key); set {
		return EnvValue(raw)
	}
	if len(args) > 1 {
		return args[1]
	}
	return consteval.Value{}
}

// EnvValue gives what env() makes of a text: true of "(true)", null of "null".
func EnvValue(raw string) consteval.Value {
	switch token.ToLowerASCII(raw) {
	case envTrue, envParenOpen + envTrue + envParenClose:
		return consteval.BoolValue(true)
	case envFalse, envParenOpen + envFalse + envParenClose:
		return consteval.BoolValue(false)
	case envNull, envParenOpen + envNull + envParenClose:
		return consteval.Value{}
	case envEmpty, envParenOpen + envEmpty + envParenClose:
		return consteval.StringValue(token.TextNone)
	}
	if len(raw) >= quotedMinLength && (raw[0] == token.CharDoubleQuote || raw[0] == token.CharSingleQuote) && raw[len(raw)-1] == raw[0] {
		return consteval.StringValue(raw[1 : len(raw)-1])
	}
	return consteval.StringValue(raw)
}

func (e Environment) path(dir string) consteval.Function {
	return consteval.Strict(0, 1, func(args []consteval.Value) consteval.Value {
		base := e.Root
		if dir != token.TextNone {
			base += token.TextPathSeparator + dir
		}
		return joinPath(base, args)
	})
}

func joinPath(base string, args []consteval.Value) consteval.Value {
	if len(args) == 0 {
		return consteval.StringValue(base)
	}
	rel, ok := textArg(args[0])
	if !ok {
		return consteval.UnknownValue()
	}
	if rel == token.TextNone {
		return consteval.StringValue(base)
	}
	return consteval.StringValue(base + token.TextPathSeparator + strings.TrimLeft(rel, token.TextPathSeparator))
}

func textArg(v consteval.Value) (string, bool) {
	if v.Kind() == consteval.Array {
		return token.TextNone, false
	}
	return v.StringCast()
}

func textMethod(convert func(string) string) consteval.Function {
	return consteval.Strict(1, 1, func(args []consteval.Value) consteval.Value {
		s, ok := textArg(args[0])
		if !ok {
			return consteval.UnknownValue()
		}
		return consteval.StringValue(convert(s))
	})
}

func optionalArg(args []consteval.Value, fallback string) (string, bool) {
	if len(args) < 2 {
		return fallback, true
	}
	return textArg(args[1])
}

func slug(args []consteval.Value) consteval.Value {
	title, ok := textArg(args[0])
	sep, sepOK := optionalArg(args, slugSeparator)
	if !ok || !sepOK || sep == token.TextNone || !isASCII(title) {
		return consteval.UnknownValue()
	}
	flip := slugSeparator
	if sep == slugSeparator {
		flip = snakeDelimiter
	}
	isSep := func(c byte) bool { return strings.IndexByte(sep, c) >= 0 }
	title = replaceRuns(title, func(c byte) bool { return c == flip[0] }, sep)
	title = strings.ReplaceAll(title, slugAt, sep+slugAtWord+sep)
	title = token.ToLowerASCII(title)
	kept := make([]byte, 0, len(title))
	for i := range len(title) {
		if c := title[i]; isSep(c) || isSpace(c) || token.IsLetterASCII(c) || token.IsDigit(c) {
			kept = append(kept, c)
		}
	}
	title = replaceRuns(string(kept), func(c byte) bool { return isSep(c) || isSpace(c) }, sep)
	return consteval.StringValue(strings.Trim(title, sep))
}

func snake(args []consteval.Value) consteval.Value {
	value, ok := textArg(args[0])
	delimiter, delimiterOK := optionalArg(args, snakeDelimiter)
	if !ok || !delimiterOK || !isASCII(value) {
		return consteval.UnknownValue()
	}
	if value != token.TextNone && strings.IndexFunc(value, func(r rune) bool { return !token.IsLowerASCII(byte(r)) }) < 0 {
		return consteval.StringValue(value)
	}
	value = replaceRuns(ucwords(value), isSpace, token.TextNone)
	var b strings.Builder
	b.Grow(len(value) + len(value)/2)
	for i := range len(value) {
		if i > 0 && token.IsUpperASCII(value[i]) {
			b.WriteString(delimiter)
		}
		b.WriteByte(value[i])
	}
	return consteval.StringValue(strings.ToLower(b.String()))
}

func ucwords(value string) string {
	out := []byte(value)
	for i := range out {
		if i == 0 || isSpace(out[i-1]) {
			out[i] = token.UpperASCII(out[i])
		}
	}
	return string(out)
}

func isSpace(c byte) bool { return strings.IndexByte(token.TextSpaces, c) >= 0 }

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func replaceRuns(text string, matches func(byte) bool, with string) string {
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); {
		if !matches(text[i]) {
			b.WriteByte(text[i])
			i++
			continue
		}
		b.WriteString(with)
		for i < len(text) && matches(text[i]) {
			i++
		}
	}
	return b.String()
}
