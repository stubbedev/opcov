package composer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/consteval"
	"github.com/stubbedev/phpkit/hostfs"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/parser"
	"github.com/stubbedev/phpkit/token"
)

const (
	psr4File            = "autoload_psr4.php"
	psr0File            = "autoload_namespaces.php"
	classMapFile        = "autoload_classmap.php"
	filesFile           = "autoload_files.php"
	includePathsFile    = "include_paths.php"
	realFile            = "autoload_real.php"
	loaderFile          = "ClassLoader.php"
	authoritativeMethod = "setClassMapAuthoritative"
)

type generatedFile uint8

const (
	psr4Generated generatedFile = iota
	psr0Generated
	classMapGenerated
	filesGenerated
	includePathsGenerated
	realGenerated
	numGenerated
)

var generatedFiles = [numGenerated]string{
	psr4Generated:         psr4File,
	psr0Generated:         psr0File,
	classMapGenerated:     classMapFile,
	filesGenerated:        filesFile,
	includePathsGenerated: includePathsFile,
	realGenerated:         realFile,
}

func (f generatedFile) in(dir string) string { return filepath.Join(dir, generatedFiles[f]) }

func mapsDir(vendorDir string) string { return filepath.Join(vendorDir, generatedDir) }

var pharParts = [...]consteval.PartKind{consteval.PartText, consteval.PartDir, consteval.PartText}

type generated struct {
	fsys      fs.FS
	dir       string
	header    string
	dirs      baseDirs
	dirsKnown bool
}

func (a *Autoload) readGenerated(fsys fs.FS, dir string) error {
	g := &generated{fsys: fsys, dir: dir}
	psr4, err := g.rules(psr4Generated)
	if errors.Is(err, fs.ErrNotExist) {
		return errNotGenerated
	}
	if err != nil {
		return err
	}
	for _, r := range psr4 {
		a.addPSR4(r.prefix, r.dirs)
	}
	psr0, err := g.rules(psr0Generated)
	if err != nil {
		return err
	}
	for _, r := range psr0 {
		a.addPSR0(r.prefix, r.dirs)
	}
	if err := g.classMap(a); err != nil {
		return err
	}
	if a.files, err = g.files(); err != nil {
		return err
	}
	if err := g.includePaths(a); err != nil {
		return err
	}
	a.loader = filepath.Join(dir, loaderFile)
	a.authoritative, err = g.authoritative()
	return err
}

func (g *generated) read(file generatedFile) (string, error) {
	name := file.in(g.dir)
	src, err := hostfs.ReadString(g.fsys, name)
	if err != nil {
		return token.TextNone, hostfs.ReadError(name, err)
	}
	return src, nil
}

func (g *generated) evaluate(file generatedFile, src string, read func(tree *ast.File, table *names.Table) error) error {
	var readErr error
	if err := parser.Inspect(src, token.Latest, func(tree *ast.File) {
		readErr = read(tree, names.Resolve(tree, src))
	}); err != nil {
		return parser.FileError(file.in(g.dir), err)
	}
	return readErr
}

func (g *generated) array(file generatedFile) (consteval.Value, error) {
	src, err := g.read(file)
	if err != nil {
		return consteval.Value{}, err
	}
	return g.returnedArray(file, src)
}

func (g *generated) returnedArray(file generatedFile, src string) (consteval.Value, error) {
	var v consteval.Value
	err := g.evaluate(file, src, func(tree *ast.File, table *names.Table) error {
		var ok bool
		if v, ok = consteval.Returned(tree, src, table); !ok || v.Kind() != consteval.Array {
			return fmt.Errorf(errNotMap, file.in(g.dir), ErrFormat)
		}
		return nil
	})
	return v, err
}

func (g *generated) path(v consteval.Value) (string, bool) {
	if p, ok := v.Path(); ok {
		return joinClean(g.dir, p), true
	}
	if s, ok := v.Text(); ok && isAbsolute(s) {
		return resolve(g.dir, s), true
	}
	return token.TextNone, false
}

func (g *generated) badEntry(file generatedFile, key consteval.Value) error {
	k, _ := key.Text()
	return fmt.Errorf(errEntry, file.in(g.dir), k, ErrFormat)
}

func (g *generated) rules(file generatedFile) ([]rule, error) {
	src, err := g.read(file)
	if err != nil {
		return nil, err
	}
	if s, ok := g.scanner(file, src); ok {
		if rules, ok := s.rules(&g.dirs); ok {
			return rules, nil
		}
	}
	m, err := g.returnedArray(file, src)
	if err != nil {
		return nil, err
	}
	rules := make([]rule, 0, m.Items().Len())
	for _, item := range m.Items().All() {
		prefix, ok := item.Key.Text()
		if !ok || item.Value.Kind() != consteval.Array {
			return nil, g.badEntry(file, item.Key)
		}
		dirs := make([]string, 0, item.Value.Items().Len())
		for _, d := range item.Value.Items().All() {
			dir, ok := g.path(d.Value)
			if !ok {
				return nil, g.badEntry(file, item.Key)
			}
			dirs = append(dirs, dir)
		}
		rules = append(rules, rule{prefix, dirs})
	}
	return rules, nil
}

func (g *generated) file(v consteval.Value) (string, bool) {
	parts, _ := v.Parts()
	if len(parts) == 0 || parts[0].Kind != consteval.PartText || !strings.HasPrefix(parts[0].Text, pharScheme) {
		return g.path(v)
	}
	archive := parts[0].Text[len(pharScheme):]
	switch {
	case len(parts) == 1 && isAbsolute(archive):
		return pharScheme + resolve(g.dir, archive), true
	case archive == token.TextNone && slices.EqualFunc(parts, pharParts[:], func(p consteval.Part, kind consteval.PartKind) bool { return p.Kind == kind }) &&
		strings.HasPrefix(parts[2].Text, token.TextPathSeparator):
		return pharScheme + filepath.Join(joinClean(g.dir, parts[1].Text), parts[2].Text), true
	}
	return token.TextNone, false
}

func (g *generated) classMap(a *Autoload) error {
	src, err := g.read(classMapGenerated)
	if err != nil {
		return err
	}
	if s, ok := g.scanner(classMapGenerated, src); ok {
		if t, ok := scanClassTable(s, g.dirs); ok {
			a.classTable = t
			return nil
		}
	}
	m, err := g.returnedArray(classMapGenerated, src)
	if err != nil {
		return err
	}
	items := m.Items()
	a.classMap = make(map[string]string, items.Len())
	for _, item := range items.All() {
		class, ok := item.Key.Text()
		file, isFile := g.file(item.Value)
		if !ok || !isFile {
			return g.badEntry(classMapGenerated, item.Key)
		}
		a.mapClass(class, file)
	}
	return nil
}

func (g *generated) scanner(file generatedFile, src string) (entryScanner, bool) {
	s, ok := scanEntries(src)
	return s, ok && g.evaluateDirs(file, s.header())
}

func (g *generated) evaluateDirs(file generatedFile, header string) bool {
	assignments := strings.TrimPrefix(header, commentStart+generatedFiles[file]+generatedBy)
	if g.header == assignments {
		return g.dirsKnown
	}
	g.header, g.dirsKnown = assignments, false
	dirs, err := g.returnedArray(file, header+dirsReturn)
	items := dirs.Items()
	if err != nil || items.Len() != int(absoluteBase) {
		return false
	}
	for i, item := range items.All() {
		if g.dirs[i], g.dirsKnown = g.path(item.Value); !g.dirsKnown {
			return false
		}
	}
	g.dirs[absoluteBase] = g.dir
	return true
}

func (g *generated) files() ([]string, error) {
	src, err := g.read(filesGenerated)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if s, ok := g.scanner(filesGenerated, src); ok {
		if files, ok := s.files(&g.dirs); ok {
			return files, nil
		}
	}
	m, err := g.returnedArray(filesGenerated, src)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, m.Items().Len())
	for _, item := range m.Items().All() {
		file, ok := g.file(item.Value)
		if !ok {
			return nil, g.badEntry(filesGenerated, item.Key)
		}
		files = append(files, file)
	}
	return files, nil
}

func (g *generated) includePaths(a *Autoload) error {
	m, err := g.array(includePathsGenerated)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, item := range m.Items().All() {
		dir, ok := g.path(item.Value)
		if !ok {
			return g.badEntry(includePathsGenerated, item.Key)
		}
		a.includePaths = append(a.includePaths, dir)
	}
	return nil
}

func (g *generated) authoritative() (bool, error) {
	src, err := g.read(realGenerated)
	if err != nil {
		return false, err
	}
	found := false
	err = g.evaluate(realGenerated, src, func(tree *ast.File, table *names.Table) error {
		e := consteval.New(src, table, consteval.Symbolic(consteval.IndexRuleUnknown))
		ast.Walk(tree.Program(), func(n ast.Node) bool {
			call, ok := ast.As[ast.MethodCall](n)
			if !ok || call.Args().Args().Len() == 0 {
				return true
			}
			name, ok := ast.As[ast.IdentifierExpr](call.Name())
			if !ok || !strings.EqualFold(name.Span().Text(src), authoritativeMethod) {
				return true
			}
			on, _ := e.Eval(call.Args().Args().At(0).Value()).Bool()
			found = found || on
			return true
		})
		return nil
	})
	return found, err
}

func joinClean(dir, rel string) string {
	for strings.HasPrefix(rel, token.TextParentDirPrefix) {
		dir, rel = filepath.Dir(dir), rel[len(token.TextParentDirPrefix):]
	}
	switch rel {
	case token.TextCurrentDir:
		return dir
	case token.TextParentDir:
		return filepath.Dir(dir)
	}
	if os.IsPathSeparator(dir[len(dir)-1]) {
		return dir + filepath.FromSlash(rel)
	}
	return dir + string(filepath.Separator) + filepath.FromSlash(rel)
}
