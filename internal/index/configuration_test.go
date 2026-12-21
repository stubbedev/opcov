package index_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stubbedev/phpkit/consteval"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	ownLogging       = "config/logging.php"
	frameworkLogging = "vendor/laravel/framework/config/logging.php"
	cachedConfig     = "bootstrap/cache/config.php"
)

func TestTheConfigurationMergesTheFrameworkDefaultsLikeLaravel(t *testing.T) {
	contents := map[string]index.Overlaid{
		ownLogging:       index.Contents([]byte("<?php\n\nreturn ['default' => env('LOG'), 'channels' => ['daily' => ['driver' => 'own']], 'extra' => ['a' => 'own']];\n")),
		frameworkLogging: index.Contents([]byte("<?php\n\nreturn ['level' => 'debug', 'channels' => ['daily' => ['driver' => 'x', 'tap' => 'T'], 'syslog' => ['driver' => 'syslog']], 'extra' => ['b' => 'x']];\n")),
	}
	configuration := func(contents map[string]index.Overlaid) scripts.Configuration {
		_, x := loadedBy(t, overlay(t, open(t, filepath.Join(fixtures, "registrations")), contents))
		return x.Configuration()
	}
	merged := configuration(contents)
	for key, want := range map[string]string{
		"logging.level": "debug", "logging.channels.daily.driver": "own", "logging.channels.syslog.driver": "syslog", "logging.extra.a": "own",
		"logging.default": "", "logging.channels.daily.tap": "", "logging.extra.b": "", "missing.key": "",
	} {
		if got, _ := merged.Get(key).Text(); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	var channels []string
	for _, item := range merged.Entries(scripts.LogChannels) {
		name, _ := item.Key.Text()
		channels = append(channels, name)
	}
	if want := []string{"daily", "syslog"}; !slices.Equal(channels, want) {
		t.Errorf("channels = %v, want %v", channels, want)
	}
	contents[ownLogging] = index.Contents([]byte("<?php\n\nreturn array_replace(logging(), ['level' => 'own']);\n"))
	if got := configuration(contents).Get("logging.level").Kind(); got != consteval.Unknown {
		t.Errorf("logging.level = %s, want it unknown where the file's array is", got)
	}
	contents[cachedConfig] = index.Contents([]byte("<?php return ['logging' => ['level' => 'cached']];"))
	cached := configuration(contents)
	if text, _ := cached.Get("logging.level").Text(); text != "cached" {
		t.Errorf("logging.level = %q, want the cached configuration", text)
	}
	if cached.Get("logging.channels.daily").Kind() != consteval.Null {
		t.Error("a cached configuration is not merged with the files it was built from")
	}
}
