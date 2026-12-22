package checkup

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/failure"
)

const (
	troubleshooting = "https://github.com/stubbedev/opcov/blob/main/docs/troubleshooting.md#"
	codeSelfTest    = "self-test-failed"
	reasonLink      = " (see https://"
	probeOutcomes   = 1
	listSeparator   = ", "

	problemProbe   = "the probe self-test covered lines %s of %s with %d outcome(s), expected lines %s of %s with %d outcome"
	problemRefused = "the probe self-test failed: "
	fixProbe       = "file a bug with this output and `opcov\\get_debug_info()` of the probe file"
	fixRefused     = "file a bug with this output"
	fixOff         = "follow the troubleshooting entry"
)

var (
	probeCovered    = []uint32{4, 5}
	probeExecutable = []uint32{4, 5, 7}
)

type Finding struct {
	Code    string
	Problem string
	Fix     string
}

func newFinding(code, problem, fix string) Finding {
	return Finding{Code: code, Problem: problem, Fix: fix}
}

func (f Finding) Link() string { return troubleshooting + f.Code }

type SelfTest uint8

const (
	NotRun SelfTest = iota
	Passed
	Failed
)

type Runtime struct {
	PHP          string
	ZTS          bool
	SAPI         string
	Opcov        *string
	VMKind       *string
	IniFile      *string
	ScannedFiles []string
}

type Checkup struct {
	PHPBinary     string
	Runtime       *Runtime
	SelfTest      SelfTest
	Findings      []Finding
	StartupOutput string
}

func (c *Checkup) Verdict() failure.Verdict {
	if len(c.Findings) == 0 {
		return failure.Clean
	}
	return failure.Findings
}

func withoutLink(reason string) string {
	text, _, linked := strings.CutLast(reason, reasonLink)
	if !linked {
		return reason
	}
	return text
}

func (s *status) findings() []Finding {
	var findings []Finding
	for _, c := range s.conflicts {
		findings = append(findings, newFinding(c.code, c.problem, c.fix))
	}
	if s.offReason == nil || s.offCode == nil || slices.ContainsFunc(s.conflicts, func(c conflict) bool { return c.code == *s.offCode }) {
		return findings
	}
	return append(findings, newFinding(*s.offCode, withoutLink(*s.offReason), fixOff))
}

func lineList(lines []uint32) string {
	shown := make([]string, len(lines))
	for index, line := range lines {
		shown[index] = strconv.FormatUint(uint64(line), 10)
	}
	return "[" + strings.Join(shown, listSeparator) + "]"
}

func (p *probeRun) verdict() (SelfTest, []Finding) {
	if slices.Equal(p.covered, probeCovered) && slices.Equal(p.executable, probeExecutable) && p.outcomes == probeOutcomes {
		return Passed, nil
	}
	problem := fmt.Sprintf(problemProbe, lineList(p.covered), lineList(p.executable), p.outcomes, lineList(probeCovered), lineList(probeExecutable), probeOutcomes)
	return Failed, []Finding{newFinding(codeSelfTest, problem, fixProbe)}
}

func (c *childReport) selfTest(explained bool) (SelfTest, []Finding) {
	switch {
	case c.probe != nil:
		return c.probe.verdict()
	case c.refusal != nil && !explained:
		return Failed, []Finding{newFinding(codeSelfTest, problemRefused+withoutLink(*c.refusal), fixRefused)}
	}
	return NotRun, nil
}

func (c *childReport) runtime() *Runtime {
	r := &Runtime{PHP: c.php, ZTS: c.zts, SAPI: c.sapi, Opcov: c.version, IniFile: c.iniFile}
	if c.status != nil {
		r.VMKind = &c.status.vmKind
	}
	if c.scannedFiles != nil {
		for file := range strings.SplitSeq(*c.scannedFiles, ",") {
			if file = strings.TrimSpace(file); file != "" {
				r.ScannedFiles = append(r.ScannedFiles, file)
			}
		}
	}
	return r
}

func assess(phpBinary, cliVersion string, child *childReport, startupOutput string) Checkup {
	c := Checkup{PHPBinary: phpBinary, StartupOutput: startupOutput}
	if child == nil || !child.loaded {
		c.Findings = []Finding{notLoaded(phpBinary, startupOutput)}
		return c
	}
	if child.version != nil {
		if mismatch, found := versionMismatch(*child.version, cliVersion); found {
			c.Findings = append(c.Findings, mismatch)
		}
	}
	if child.status != nil {
		c.Findings = append(c.Findings, child.status.findings()...)
	}
	selfTest, findings := child.selfTest(len(c.Findings) > 0)
	c.Runtime, c.SelfTest, c.Findings = child.runtime(), selfTest, append(c.Findings, findings...)
	return c
}
