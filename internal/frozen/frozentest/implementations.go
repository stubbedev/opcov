package frozentest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	sourcePattern = "*.go"
	testSuffix    = "_test.go"
)

type declarations struct {
	interfaces map[string]*ast.InterfaceType
	methods    map[string]map[string]string
}

// EveryImplementation fails when a type of the package in dir implements the
// named interface and no value of it is listed. Freezing an unlisted one is an
// error only once a project holds it.
func EveryImplementation(t *testing.T, dir, name string, listed []any) {
	t.Helper()
	declared := read(t, dir)
	wanted, ok := declared.interfaces[name]
	if !ok {
		t.Fatalf("%s declares no interface %s", dir, name)
	}
	known := map[string]bool{}
	for _, value := range listed {
		known[reflect.TypeOf(value).Name()] = true
	}
	found := 0
	for typ, methods := range declared.methods {
		if !declared.implements(methods, wanted) {
			continue
		}
		found++
		if !known[typ] {
			t.Errorf("%s implements %s and is not listed", typ, name)
		}
	}
	if found == 0 {
		t.Errorf("nothing in %s implements %s", dir, name)
	}
}

func read(t *testing.T, dir string) declarations {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, sourcePattern))
	if err != nil {
		t.Fatal(err)
	}
	found := declarations{interfaces: map[string]*ast.InterfaceType{}, methods: map[string]map[string]string{}}
	for _, path := range slices.DeleteFunc(paths, func(path string) bool { return strings.HasSuffix(path, testSuffix) }) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range file.Decls {
			found.add(declaration)
		}
	}
	return found
}

func (d declarations) add(declaration ast.Decl) {
	switch declaration := declaration.(type) {
	case *ast.GenDecl:
		for _, spec := range declaration.Specs {
			if typ, ok := spec.(*ast.TypeSpec); ok {
				if inner, ok := typ.Type.(*ast.InterfaceType); ok {
					d.interfaces[typ.Name.Name] = inner
				}
			}
		}
	case *ast.FuncDecl:
		if declaration.Recv == nil {
			return
		}
		receiver, ok := declaration.Recv.List[0].Type.(*ast.Ident)
		if !ok {
			return
		}
		if d.methods[receiver.Name] == nil {
			d.methods[receiver.Name] = map[string]string{}
		}
		d.methods[receiver.Name][declaration.Name.Name] = signature(declaration.Type)
	}
}

func (d declarations) implements(methods map[string]string, wanted *ast.InterfaceType) bool {
	for _, field := range wanted.Methods.List {
		if embedded, ok := field.Type.(*ast.Ident); ok {
			if inner, ok := d.interfaces[embedded.Name]; !ok || !d.implements(methods, inner) {
				return false
			}
			continue
		}
		written, ok := field.Type.(*ast.FuncType)
		if !ok || methods[field.Names[0].Name] != signature(written) {
			return false
		}
	}
	return true
}

func signature(f *ast.FuncType) string {
	return listOf(f.Params) + " " + listOf(f.Results)
}

func listOf(fields *ast.FieldList) string {
	var all []string
	if fields != nil {
		for _, field := range fields.List {
			for range max(len(field.Names), 1) {
				all = append(all, types.ExprString(field.Type))
			}
		}
	}
	return strings.Join(all, ",")
}
