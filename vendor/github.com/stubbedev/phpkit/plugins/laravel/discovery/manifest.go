package discovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/stubbedev/phpkit/composer"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/phpfile"
	"github.com/stubbedev/phpkit/token"
)

const ignoreAll = "*"

type packageManifest []packageConfig

type packageConfig struct {
	Providers    jsonValue `json:"providers"`
	Aliases      jsonValue `json:"aliases"`
	DontDiscover []string  `json:"dont-discover"`
}

func (c *packageConfig) UnmarshalJSON(data []byte) error {
	type plain packageConfig
	return unmarshalObject(data, (*plain)(c))
}

type discovery struct {
	Laravel packageConfig `json:"laravel"`
}

func (d *discovery) UnmarshalJSON(data []byte) error {
	type plain discovery
	return unmarshalObject(data, (*plain)(d))
}

func unmarshalObject(data []byte, into any) error {
	if bytes.Equal(bytes.TrimSpace(data), emptyArray) {
		return nil
	}
	return json.Unmarshal(data, into)
}

type jsonValue struct{ consteval.Value }

func (v *jsonValue) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := decodeValue(d)
	v.Value = value
	return err
}

func decodeValue(d *json.Decoder) (consteval.Value, error) {
	t, err := d.Token()
	if err != nil {
		return consteval.Value{}, err
	}
	switch t := t.(type) {
	case json.Delim:
		return decodeArray(d, t == json.Delim(token.CharLeftBrace))
	case string:
		return consteval.StringValue(t), nil
	case bool:
		return consteval.BoolValue(t), nil
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return consteval.IntValue(n), nil
		}
		f, err := t.Float64()
		return consteval.FloatValue(f), err
	}
	return consteval.Value{}, nil
}

func decodeArray(d *json.Decoder, object bool) (consteval.Value, error) {
	b := consteval.NewArrayBuilder(0, consteval.IndexRuleUnknown)
	for d.More() {
		var key consteval.Value
		if object {
			var err error
			if key, err = decodeValue(d); err != nil {
				return consteval.Value{}, err
			}
		}
		value, err := decodeValue(d)
		if err != nil {
			return consteval.Value{}, err
		}
		if object {
			b.Set(key, value)
		} else {
			b.Push(value)
		}
	}
	_, err := d.Token()
	return b.Value(), err
}

func (p Project) manifest() (packageManifest, error) {
	f, err := phpfile.Open(p.FS, PackagesCachePath(p.Autoload.Dir(), p.Env))
	if errors.Is(err, fs.ErrNotExist) {
		return discoveredPackages(p.Autoload.Extra(), p.Packages)
	}
	if err != nil {
		return nil, err
	}
	manifest, err := cachedManifest(f)
	return manifest, errors.Join(err, f.Close())
}

func discoveredPackages(rootExtra json.RawMessage, packages []composer.Package) (packageManifest, error) {
	var root discovery
	if err := unmarshalExtra(rootExtra, &root); err != nil {
		return nil, fmt.Errorf(errExtra, rootPackage, err)
	}
	ignored := root.Laravel.DontDiscover
	extras := make([]discovery, len(packages))
	for i, p := range packages {
		if err := unmarshalExtra(p.Extra, &extras[i]); err != nil {
			return nil, fmt.Errorf(errExtra, p.Name, err)
		}
		ignored = append(ignored, extras[i].Laravel.DontDiscover...)
	}
	if slices.Contains(root.Laravel.DontDiscover, ignoreAll) {
		return nil, nil
	}
	manifest := make(packageManifest, 0, len(packages))
	for i, p := range packages {
		if !slices.Contains(ignored, p.Name) {
			manifest = append(manifest, extras[i].Laravel)
		}
	}
	return manifest, nil
}

func unmarshalExtra(extra json.RawMessage, into *discovery) error {
	if len(extra) == 0 {
		return nil
	}
	return into.UnmarshalJSON(extra)
}

func cachedManifest(f *phpfile.File) (packageManifest, error) {
	returned, err := f.Returned()
	if err != nil {
		return nil, err
	}
	v, ok := f.Eval(returned.Expr())
	if !ok {
		return nil, f.NotStatic(returned.Node())
	}
	manifest := make(packageManifest, 0, v.Items().Len())
	for _, item := range v.Items().All() {
		if item.Value.Kind() != consteval.Array {
			return nil, f.NotStatic(returned.Node())
		}
		providers, _ := item.Value.Lookup(providersKey)
		aliases, _ := item.Value.Lookup(aliasesKey)
		if !providers.Known() || !aliases.Known() {
			return nil, f.NotStatic(returned.Node())
		}
		manifest = append(manifest, packageConfig{Providers: jsonValue{providers}, Aliases: jsonValue{aliases}})
	}
	return manifest, nil
}

func (m packageManifest) providers() ([]string, error) {
	var providers []string
	for _, item := range m.merged(func(c packageConfig) consteval.Value { return c.Providers.Value }) {
		class, err := configuredClass(providersKey, item)
		if err != nil {
			return nil, err
		}
		providers = append(providers, class)
	}
	return providers, nil
}

func (m packageManifest) aliases() (Aliases, error) {
	aliases := Aliases{}
	for _, item := range m.merged(func(c packageConfig) consteval.Value { return c.Aliases.Value }) {
		alias, named := item.Key.Text()
		if !named {
			continue
		}
		class, err := configuredClass(aliasesKey, item)
		if err != nil {
			return nil, err
		}
		aliases[alias] = class
	}
	return aliases, nil
}

func (m packageManifest) merged(config func(packageConfig) consteval.Value) []consteval.Item {
	b := consteval.NewArrayBuilder(len(m), consteval.IndexRuleUnknown)
	for _, c := range m {
		b.Merge(arrayCast(config(c)))
	}
	var kept []consteval.Item
	for _, item := range b.Value().Items().All() {
		if truthy, _ := item.Value.BoolCast(); truthy {
			kept = append(kept, item)
		}
	}
	return kept
}

func arrayCast(v consteval.Value) consteval.Value {
	if v.Kind() == consteval.Array {
		return v
	}
	b := consteval.NewArrayBuilder(1, consteval.IndexRuleUnknown)
	if v.Kind() != consteval.Null {
		b.Push(v)
	}
	return b.Value()
}

func configuredClass(key string, item consteval.Item) (string, error) {
	class, ok := item.Value.Text()
	if !ok {
		return token.TextNone, fmt.Errorf(errClass, key, item.Value.Kind(), ErrNotClass)
	}
	return class, nil
}
