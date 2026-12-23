package composer

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
)

func (l *locator) checkGlobalComposer(created config, manifestDir string) error {
	home, err := l.setting(keyHome)
	if err != nil {
		return err
	}
	realHome, err := l.paths.resolve(l.dir, home)
	if err != nil || realHome == manifestDir {
		return err
	}
	if l.globalManifest, err = l.homeFile(defaultManifest); err != nil {
		return err
	}
	data, found, err := readIfFile(l.host.FS, l.globalManifest)
	if err != nil || !found || checkSchema(data) != nil {
		return nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return fmt.Errorf(errDecoding, l.globalManifest, err)
	}
	var settings map[string]json.RawMessage
	if section, ok := top[configSection]; ok {
		if settings, _, err = phpArrayEntries(section); err != nil {
			return fmt.Errorf(errDecoding, l.globalManifest, err)
		}
	}
	global := &locator{host: l.host, paths: l.paths, env: l.env, dir: l.dir, config: maps.Clone(created)}
	if err := global.config.merge(withoutHome(settings)); err != nil {
		return fmt.Errorf(errInFile, l.globalManifest, err)
	}
	reached, err := l.reachGlobalRootPackage(global)
	if !reached || err != nil {
		return err
	}
	if err := checkRootPackage(data, rootVersion{globalRootVersion, true}); errors.Is(err, errRootTypeError) {
		return fmt.Errorf(errInFile, l.globalManifest, err)
	}
	return nil
}

func (l *locator) reachGlobalRootPackage(global *locator) (bool, error) {
	realManifest, err := l.paths.resolve(filepath.Dir(l.globalManifest), filepath.Base(l.globalManifest))
	if err != nil {
		return false, err
	}
	l.globalLocalAuth = filepath.Join(filepath.Dir(realManifest), authFile)
	auth, err := readLocalAuthFile(l.host.FS, l.globalLocalAuth)
	if err != nil {
		return false, nil
	}
	if err := global.config.merge(auth); err != nil {
		return false, fmt.Errorf(errInFile, l.globalManifest, err)
	}
	if err := global.mergeAuthEnv(); err != nil {
		return false, err
	}
	if _, err := global.vendorDir(); err != nil {
		return false, fmt.Errorf(errInFile, l.globalManifest, err)
	}
	disabled, err := global.get(keyDisableTLS)
	if err != nil || disabled == true {
		return err == nil, err
	}
	err = global.checkTLS()
	l.globalCafile, l.globalCapath = global.cafile, global.capath
	if errors.Is(err, ErrEnvironment) {
		return false, nil
	}
	return err == nil, err
}

func withoutHome(settings map[string]json.RawMessage) map[string]json.RawMessage {
	settings = maps.Clone(settings)
	delete(settings, keyHome)
	return settings
}
