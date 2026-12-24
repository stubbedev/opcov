package index

import (
	"bytes"
	"fmt"

	"github.com/stubbedev/phpkit/builtins"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/symbols"
)

const (
	errCacheBuiltins  = "cannot decode the cached builtins of PHP: %w"
	errEncodeBuiltins = "cannot encode the builtins of PHP for the index cache: %w"
)

type builtin struct {
	scan  *codex.File
	table *symbols.Table
}

type cachedBuiltin struct {
	scan  []byte
	table []byte
}

func (c cachedBuiltin) empty() bool { return len(c.scan) == 0 }

func readBuiltin() builtin {
	return builtin{scan: codex.Builtins(Version), table: builtins.Table(Version)}
}

func (c cachedBuiltin) decode() (builtin, error) {
	scan, err := codex.DecodeBuiltins(bytes.Clone(c.scan), Version)
	if err != nil {
		return builtin{}, fmt.Errorf(errCacheBuiltins, err)
	}
	table, err := builtins.DecodeTable(bytes.Clone(c.table), Version)
	if err != nil {
		return builtin{}, fmt.Errorf(errCacheBuiltins, err)
	}
	return builtin{scan: scan, table: table}, nil
}

func encodeBuiltin() (cachedBuiltin, error) {
	var scan, table bytes.Buffer
	if err := codex.EncodeBuiltins(&scan, Version); err != nil {
		return cachedBuiltin{}, fmt.Errorf(errEncodeBuiltins, err)
	}
	if err := builtins.EncodeTable(&table, Version); err != nil {
		return cachedBuiltin{}, fmt.Errorf(errEncodeBuiltins, err)
	}
	return cachedBuiltin{scan: scan.Bytes(), table: table.Bytes()}, nil
}
