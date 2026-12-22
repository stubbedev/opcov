package checkup

import (
	"fmt"
	"io"
	"strings"

	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	lineEnd        = "\n"
	carriageReturn = "\r"
	unknown        = "unknown"
	noIniFile      = "(none)"
	ztsName        = "ZTS"
	ntsName        = "NTS"
	headLine       = "opcov doctor: %s\n"
	runtimeLine    = "  PHP %s %s (%s), opcov %s, VM %s\n"
	iniLine        = "  php.ini: %s\n"
	scannedLine    = "  scanned: %s\n"
	selfTestLine   = "  probe self-test: %s\n"
	problemLine    = "problem [%s]: %s\n"
	fixLine        = "  fix: %s\n"
	seeLine        = "  see: %s\n"
	startupHead    = "PHP printed while starting:\n"
	startupLine    = "  %s\n"
	summaryLine    = "doctor: %d problem(s)\n"

	fieldPHPBinary    = "php_binary"
	fieldRuntime      = "runtime"
	fieldPHP          = "php"
	fieldZTS          = "zts"
	fieldSAPI         = "sapi"
	fieldOpcov        = "opcov"
	fieldVMKind       = "vm_kind"
	fieldIniFile      = "ini_file"
	fieldScannedFiles = "scanned_files"
	fieldSelfTest     = "self_test"
	fieldFindings     = "findings"
	fieldCode         = "code"
	fieldProblem      = "problem"
	fieldFix          = "fix"
	fieldLink         = "link"
	fieldStartup      = "startup_output"
)

var selfTests = [...]struct{ shown, encoded string }{
	NotRun: {"not run", "not_run"},
	Passed: {"passed", "passed"},
	Failed: {"failed", "failed"},
}

func or(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func (r *Runtime) render(out *strings.Builder) {
	threads := ntsName
	if r.ZTS {
		threads = ztsName
	}
	fmt.Fprintf(out, runtimeLine, r.PHP, threads, r.SAPI, or(r.Opcov, unknown), or(r.VMKind, unknown))
	fmt.Fprintf(out, iniLine, or(r.IniFile, noIniFile))
	for _, scanned := range r.ScannedFiles {
		fmt.Fprintf(out, scannedLine, scanned)
	}
}

func RenderText(w io.Writer, c *Checkup) error {
	var out strings.Builder
	fmt.Fprintf(&out, headLine, c.PHPBinary)
	if c.Runtime != nil {
		c.Runtime.render(&out)
	}
	fmt.Fprintf(&out, selfTestLine, selfTests[c.SelfTest].shown)
	for _, finding := range c.Findings {
		fmt.Fprintf(&out, problemLine, finding.Code, finding.Problem)
		fmt.Fprintf(&out, fixLine, finding.Fix)
		fmt.Fprintf(&out, seeLine, finding.Link())
	}
	if c.Runtime == nil && strings.TrimSpace(c.StartupOutput) != "" {
		out.WriteString(startupHead)
		for _, line := range textLines(c.StartupOutput) {
			fmt.Fprintf(&out, startupLine, line)
		}
	}
	fmt.Fprintf(&out, summaryLine, len(c.Findings))
	_, err := io.WriteString(w, out.String())
	return err
}

func encodeText(e *strictjson.Encoder, key, value string) {
	e.Key(key)
	e.String(value)
}

func encodeOptional(e *strictjson.Encoder, key string, value *string) {
	e.Key(key)
	if value == nil {
		e.Null()
		return
	}
	e.String(*value)
}

func (r *Runtime) encode(e *strictjson.Encoder) {
	e.BeginObject()
	encodeText(e, fieldPHP, r.PHP)
	e.Key(fieldZTS)
	e.Bool(r.ZTS)
	encodeText(e, fieldSAPI, r.SAPI)
	encodeOptional(e, fieldOpcov, r.Opcov)
	encodeOptional(e, fieldVMKind, r.VMKind)
	encodeOptional(e, fieldIniFile, r.IniFile)
	e.Key(fieldScannedFiles)
	strictjson.EncodeSlice(e, r.ScannedFiles, (*strictjson.Encoder).String)
	e.EndObject()
}

func encodeFinding(e *strictjson.Encoder, finding Finding) {
	e.BeginObject()
	encodeText(e, fieldCode, finding.Code)
	encodeText(e, fieldProblem, finding.Problem)
	encodeText(e, fieldFix, finding.Fix)
	encodeText(e, fieldLink, finding.Link())
	e.EndObject()
}

func RenderJSON(w io.Writer, c *Checkup) error {
	var e strictjson.Encoder
	e.BeginObject()
	encodeText(&e, fieldPHPBinary, c.PHPBinary)
	e.Key(fieldRuntime)
	if c.Runtime == nil {
		e.Null()
	} else {
		c.Runtime.encode(&e)
	}
	encodeText(&e, fieldSelfTest, selfTests[c.SelfTest].encoded)
	e.Key(fieldFindings)
	strictjson.EncodeSlice(&e, c.Findings, encodeFinding)
	encodeText(&e, fieldStartup, c.StartupOutput)
	e.EndObject()
	encoded, err := e.Bytes()
	if err != nil {
		return err
	}
	_, err = w.Write(append(encoded, lineEnd...))
	return err
}
