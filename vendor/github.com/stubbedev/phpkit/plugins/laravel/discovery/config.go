package discovery

import (
	"path/filepath"
)

// ConfigPaths gives the project's configuration file, then the framework's.
func (r Installation) ConfigPaths(name string) [2]string {
	return [...]string{filepath.Join(r.Autoload.Dir(), configDir, name), filepath.Join(r.Dir, configDir, name)}
}
