package analyzer

import (
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	functionIniGet             = "ini_get"
	functionMbInternalEncoding = "mb_internal_encoding"
	functionMbHTTPOutput       = "mb_http_output"
	functionMbRegexEncoding    = "mb_regex_encoding"

	settingDateTimezone         = "date.timezone"
	settingMemoryLimit          = "memory_limit"
	settingMaxMemoryLimit       = "max_memory_limit"
	settingMaxExecutionTime     = "max_execution_time"
	settingMaxInputTime         = "max_input_time"
	settingDefaultSocketTimeout = "default_socket_timeout"
	settingPrecision            = "precision"
)

var alwaysSetSettings = map[string]struct {
	flags types.StringFlags
	since token.Version
}{
	settingDateTimezone:         {},
	settingMemoryLimit:          {},
	settingMaxMemoryLimit:       {since: token.PHP85},
	settingMaxExecutionTime:     {flags: types.Numeric},
	settingMaxInputTime:         {flags: types.Numeric},
	settingDefaultSocketTimeout: {flags: types.Numeric},
	settingPrecision:            {flags: types.Numeric},
}

func iniGet(c Call) (types.Type, bool) {
	name, ok := c.arg(0)
	if !ok {
		return types.Type{}, false
	}
	var buf [literalBuffer]string
	names, ok := literalStrings(buf[:0], name)
	if !ok {
		return types.Type{}, false
	}
	values := c.Arena.Never()
	for _, name := range names {
		setting, known := alwaysSetSettings[name]
		if !known || c.from.cb.Version() < setting.since {
			return types.Type{}, false
		}
		values = c.Arena.Union(values, c.Arena.String(setting.flags))
	}
	return values, true
}

func currentEncoding(c Call) (types.Type, bool) {
	return c.Arena.String(0), len(c.Args) == 0
}
