package composer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strconv"

	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/token"
)

const configSection = "config"

func readIfFile(fsys fs.FS, name string) ([]byte, bool, error) {
	f, err := fsys.Open(hostfs.Name(name))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		if info, statErr := fs.Stat(fsys, hostfs.Name(name)); statErr != nil || !info.Mode().IsRegular() {
			return nil, false, nil
		}
		return nil, false, hostfs.ReadError(name, err)
	}
	data, found, err := readRegular(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, false, hostfs.ReadError(name, err)
	}
	return data, found, nil
}

func readRegular(f fs.File) ([]byte, bool, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false, err
	}
	data, err := io.ReadAll(f)
	return data, err == nil, err
}

func phpArrayEntries(data []byte) (map[string]json.RawMessage, bool, error) {
	var value json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, false, err
	}
	switch value[0] {
	case token.CharLeftBrace:
		var entries map[string]json.RawMessage
		return entries, true, json.Unmarshal(value, &entries)
	case token.CharLeftBracket:
		var items []json.RawMessage
		if err := json.Unmarshal(value, &items); err != nil {
			return nil, false, err
		}
		entries := make(map[string]json.RawMessage, len(items))
		for i, item := range items {
			entries[strconv.Itoa(i)] = item
		}
		return entries, true, nil
	}
	return nil, false, nil
}

func readConfigFile(fsys fs.FS, name string) (map[string]json.RawMessage, error) {
	data, found, err := readIfFile(fsys, name)
	if !found || err != nil {
		return nil, err
	}
	top, array, err := phpArrayEntries(data)
	switch {
	case err != nil:
		return nil, fmt.Errorf(errConfigFile, name, err, ErrConfigSource)
	case !array:
		return nil, fmt.Errorf(errConfigFile, name, errNotPHPArray, ErrConfigSource)
	}
	section, ok := top[configSection]
	if !ok {
		return nil, nil
	}
	settings, _, err := phpArrayEntries(section)
	return settings, err
}

func readAuthFile(fsys fs.FS, name string) (map[string]json.RawMessage, error) {
	data, found, err := readIfFile(fsys, name)
	if !found || err != nil {
		return nil, err
	}
	auth, _, err := phpArrayEntries(data)
	if err != nil {
		return nil, fmt.Errorf(errConfigFile, name, err, ErrConfigSource)
	}
	return auth, nil
}

func readLocalAuthFile(fsys fs.FS, name string) (map[string]json.RawMessage, error) {
	data, found, err := readIfFile(fsys, name)
	if !found || err != nil {
		return nil, err
	}
	auth, err := decodeAuth(data)
	if err != nil {
		return nil, fmt.Errorf(errConfigFile, name, err, ErrConfigSource)
	}
	return auth, nil
}

func decodeAuth(data []byte) (map[string]json.RawMessage, error) {
	auth, array, err := phpArrayEntries(data)
	switch {
	case err != nil:
		return nil, err
	case !array:
		return nil, errNotPHPArray
	}
	maps.DeleteFunc(auth, func(key string, _ json.RawMessage) bool { return !slices.Contains(authSettings, key) })
	return auth, nil
}
