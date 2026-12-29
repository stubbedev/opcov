package consteval

import (
	"runtime"

	"github.com/stubbedev/phpkit/token"
)

const windowsOS = "windows"

type Platform uint8

const (
	Unix Platform = iota
	Windows
	numPlatforms
)

type platformText struct {
	directorySeparator, pathSeparator, eol string
}

var platformTexts = [numPlatforms]platformText{
	Unix:    {token.TextPathSeparator, string(rune(token.CharColon)), token.TextNewline},
	Windows: {string(rune(token.CharBackslash)), string(rune(token.CharSemicolon)), token.TextCRLF},
}

func hostPlatform() Platform {
	if runtime.GOOS == windowsOS {
		return Windows
	}
	return Unix
}

// Constant gives a constant of PHP that differs between operating systems, such as PHP_EOL.
func (p Platform) Constant(name string) (Value, bool) {
	t := platformTexts[p]
	switch name {
	case token.TextDirectorySeparator:
		return StringValue(t.directorySeparator), true
	case token.TextPathSeparatorConstant:
		return StringValue(t.pathSeparator), true
	case token.TextEOLConstant:
		return StringValue(t.eol), true
	}
	return Value{}, false
}
