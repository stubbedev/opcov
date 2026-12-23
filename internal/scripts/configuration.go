package scripts

import (
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/consteval"
)

const (
	keySeparator  = "."
	scriptSuffix  = ".php"
	connections   = "connections"
	guardsKey     = "guards"
	passwordsKey  = "passwords"
	authConfig    = "auth"
	loggingConfig = "logging"
	channelsKey   = "channels"
)

const (
	LogChannels     = loggingConfig + keySeparator + channelsKey
	OctaneListeners = "octane.listeners"

	DataCasts        = "data.casts"
	DataTransformers = "data.transformers"
)

var mergedOptions = map[string][]string{
	authConfig:     {guardsKey, providersKey, passwordsKey},
	"broadcasting": {connections},
	"cache":        {"stores"},
	"database":     {connections},
	"filesystems":  {"disks"},
	loggingConfig:  {channelsKey},
	"mail":         {"mailers"},
	"queue":        {connections},
}

type Configuration struct {
	own, framework map[string]consteval.Value
}

func ConfigKey(segments ...string) string { return strings.Join(segments, keySeparator) }

func loadConfiguration(files Files, app Application, frameworkConfig string) (Configuration, error) {
	var c Configuration
	cached, err := readParsed(files, app.configCache(files), func(p Parsed) {
		root, _ := consteval.Returned(p.Tree(), p.Src, p.Names())
		c.own = map[string]consteval.Value{}
		for _, item := range root.Items().All() {
			if name, ok := item.Key.Text(); ok {
				c.own[name] = item.Value
			}
		}
	})
	if err != nil || cached {
		return c, err
	}
	if c.own, err = configFiles(files, app.config); err != nil || frameworkConfig == "" {
		return c, err
	}
	c.framework, err = configFiles(files, frameworkConfig)
	return c, err
}

func configFiles(files Files, directory string) (map[string]consteval.Value, error) {
	found := map[string]consteval.Value{}
	for _, file := range files.Children(directory) {
		name, ok := strings.CutSuffix(path.Base(file), scriptSuffix)
		if !ok {
			continue
		}
		if _, err := readParsed(files, file, func(p Parsed) {
			found[name], _ = consteval.Returned(p.Tree(), p.Src, p.Names())
		}); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func readParsed(files Files, file string, inspect func(Parsed)) (bool, error) {
	p, err := Parse(files, file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	inspect(p)
	return true, p.Tree().Close()
}

func Undecided(value consteval.Value) bool {
	switch value.Kind() {
	case consteval.Unknown, consteval.Path, consteval.ThisFile, consteval.Composite:
		return true
	}
	return !value.Complete()
}

func Option(value consteval.Value, name string) (consteval.Value, bool) {
	if found, ok := value.Lookup(name); ok {
		return found, true
	}
	return consteval.UnknownValue(), Undecided(value)
}

func field(value consteval.Value, segments []string) (consteval.Value, bool) {
	for _, segment := range segments {
		found, ok := Option(value, segment)
		if !ok {
			return consteval.Value{}, false
		}
		value = found
	}
	return value, true
}

func (c Configuration) layers(segments []string) []consteval.Value {
	file, options := segments[0], segments[1:]
	own, configured := c.own[file]
	framework, shipped := c.framework[file]
	if !shipped {
		return []consteval.Value{own}
	}
	if !configured {
		return []consteval.Value{framework}
	}
	replaced := 1
	if len(options) > 0 && slices.Contains(mergedOptions[file], options[0]) {
		replaced++
	}
	if len(options) >= replaced {
		if _, ok := field(own, options[:replaced]); ok {
			return []consteval.Value{own}
		}
	}
	return []consteval.Value{own, framework}
}

func (c Configuration) Get(key string) consteval.Value {
	segments := strings.Split(key, keySeparator)
	for _, layer := range c.layers(segments) {
		if value, ok := field(layer, segments[1:]); ok {
			return value
		}
	}
	return consteval.Value{}
}

func (c Configuration) Entries(key string) []consteval.Item {
	segments := strings.Split(key, keySeparator)
	var found []consteval.Item
	for _, layer := range c.layers(segments) {
		value, _ := field(layer, segments[1:])
		for _, item := range value.Items().All() {
			name, named := item.Key.Text()
			if named && !slices.ContainsFunc(found, func(kept consteval.Item) bool {
				text, _ := kept.Key.Text()
				return text == name
			}) {
				found = append(found, item)
			}
		}
	}
	return found
}
