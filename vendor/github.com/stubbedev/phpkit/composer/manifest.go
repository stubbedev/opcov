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
	Autoload    rules                      `json:"autoload"`
	AutoloadDev rules                      `json:"autoload-dev"`
	IncludePath []string                   `json:"include-path"`
	Extra       json.RawMessage            `json:"extra"`
}

type rules struct {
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

func (a *Autoload) addManifest(root string, m manifest) {
	sets := []rules{m.Autoload, m.AutoloadDev}
	join := func(dirs []string) []string {
		out := make([]string, len(dirs))
		for i, d := range dirs {
			out[i] = resolve(root, d)
		}
		return out
	}
	merge := func(pick func(rules) map[string]paths) map[string][]string {
		merged := map[string][]string{}
		for _, r := range sets {
			for prefix, dirs := range pick(r) {
				merged[prefix] = append(merged[prefix], join(dirs)...)
			}
		}
		return merged
	}
	psr4 := merge(func(r rules) map[string]paths { return r.PSR4 })
	for _, prefix := range slices.Backward(slices.Sorted(maps.Keys(psr4))) {
		a.addPSR4(prefix, psr4[prefix])
	}
	psr0 := merge(func(r rules) map[string]paths { return r.PSR0 })
	for _, prefix := range slices.Backward(slices.Sorted(maps.Keys(psr0))) {
		a.addPSR0(prefix, psr0[prefix])
	}
	for _, r := range sets {
		a.classPaths = append(a.classPaths, join(r.Classmap)...)
		a.files = append(a.files, join(r.Files)...)
	}
	a.includePaths = join(m.IncludePath)
}
