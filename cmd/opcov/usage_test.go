package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/casefile"
)

const (
	usageCases     = "usage.cases"
	usageDir       = "testdata/usage"
	stdoutSuffix   = ".stdout"
	stderrSuffix   = ".stderr"
	errUsageCode   = "opcov %q exits %d, want %d"
	errUsageStream = "opcov %q writes to %s:\n%s\nwant:\n%s"
)

func expectedStream(t *testing.T, name, suffix string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(usageDir, name+suffix))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatalf(errSetup, name+suffix, err)
	}
	return strings.ReplaceAll(string(content), versionToken, testVersion)
}

func TestHelpVersionAndUsageErrorsAreRenderedAsClapRendersThem(t *testing.T) {
	for _, fields := range casefile.Read(t, usageCases) {
		name, code, args := fields[0], casefile.Int(t, fields[1]), fields[2:]
		t.Run(name, func(t *testing.T) {
			got := runOpcov(args...)
			if got.code != code {
				t.Errorf(errUsageCode, args, got.code, code)
			}
			if want := expectedStream(t, name, stdoutSuffix); got.stdout != want {
				t.Errorf(errUsageStream, args, stdoutSuffix, got.stdout, want)
			}
			if want := expectedStream(t, name, stderrSuffix); got.stderr != want {
				t.Errorf(errUsageStream, args, stderrSuffix, got.stderr, want)
			}
		})
	}
}
