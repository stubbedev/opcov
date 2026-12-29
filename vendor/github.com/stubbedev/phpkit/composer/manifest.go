package composer

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"github.com/stubbedev/phpkit/hostfs"
)

type manifest struct {
	Config      map[string]json.RawMessage `json:"config"`
	Autoload    manifestRules              `json:"autoload"`
	AutoloadDev manifestRules              `json:"autoload-dev"`
	IncludePath []string                   `json:"include-path"`
	Extra       json.RawMessage            `json:"extra"`
}

type manifestRules struct {
	PSR4     map[string]paths `json:"psr-4"`
	PSR0     map[string]paths `json:"psr-0"`
	Classmap []string         `json:"classmap"`
	Files    []string         `json:"files"`
}

type paths []string

func (p *paths) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*p = paths{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*p = many
	return nil
}

func readManifest(fsys fs.FS, name string) (manifest, []byte, error) {
	var m manifest
	data, err := hostfs.ReadFile(fsys, name)
	if err != nil {
		return m, nil, hostfs.ReadError(name, err)
	}
	if err := checkSchema(data); err != nil {
		return m, nil, fmt.Errorf(errInFile, name, err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, nil, fmt.Errorf(errDecoding, name, err)
	}
	return m, data, nil
}

func (r manifestRules) in(root string) Rules {
	join := func(dirs []string) []string {
		out := make([]string, len(dirs))
		for i, d := range dirs {
			out[i] = resolve(root, d)
		}
		return out
	}
	ruled := func(prefixes map[string]paths) []Rule {
		out := make([]Rule, 0, len(prefixes))
		for _, prefix := range slices.Sorted(maps.Keys(prefixes)) {
			out = append(out, Rule{Prefix: prefix, Dirs: join(prefixes[prefix])})
		}
		return out
	}
	return Rules{PSR4: ruled(r.PSR4), PSR0: ruled(r.PSR0), ClassMap: join(r.Classmap), Files: join(r.Files)}
}

func (m manifest) root(dir string) RootRules {
	return RootRules{Autoload: m.Autoload.in(dir), AutoloadDev: m.AutoloadDev.in(dir)}
}

func (a *Autoload) addManifest(m manifest) {
	merge := func(pick func(Rules) []Rule, add func(prefix string, dirs []string)) {
		merged := map[string][]string{}
		for _, r := range [...]Rules{a.root.Autoload, a.root.AutoloadDev} {
			for _, rule := range pick(r) {
				merged[rule.Prefix] = append(merged[rule.Prefix], rule.Dirs...)
			}
		}
		for _, prefix := range slices.Backward(slices.Sorted(maps.Keys(merged))) {
			add(prefix, merged[prefix])
		}
	}
	merge(func(r Rules) []Rule { return r.PSR4 }, a.addPSR4)
	merge(func(r Rules) []Rule { return r.PSR0 }, a.addPSR0)
	for _, r := range [...]Rules{a.root.Autoload, a.root.AutoloadDev} {
		a.classPaths = append(a.classPaths, r.ClassMap...)
		a.files = append(a.files, r.Files...)
	}
	for _, dir := range m.IncludePath {
		a.includePaths = append(a.includePaths, resolve(a.layout.Dir, dir))
	}
}
