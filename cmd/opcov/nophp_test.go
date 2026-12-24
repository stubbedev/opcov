package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const (
	phpProgram   = "php"
	pathVariable = "PATH"
)

var toolsBesidePHP = []string{gitProgram, "sh", "cp"}

func pathWithout(t *testing.T, program string) {
	t.Helper()
	directory := t.TempDir()
	for _, tool := range toolsBesidePHP {
		found, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf(errSetup, tool, err)
		}
		if err := os.Symlink(found, filepath.Join(directory, tool)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(pathVariable, directory)
	if found, err := exec.LookPath(program); err == nil {
		t.Fatalf("%s is still on the PATH at %s", program, found)
	}
}

func TestEveryCommandButDoctorRunsWithoutPHP(t *testing.T) {
	pathWithout(t, phpProgram)
	for _, c := range []struct {
		name string
		want int
		run  func(t *testing.T) ran
	}{
		{"merge", exitOK, func(t *testing.T) ran {
			first, second, out := twoReports(t, versionOne)
			return runMerge(first, second, outputFlag, out)
		}},
		{"convert", exitOK, func(t *testing.T) ran {
			directory, reportPath := project(t, extras{})
			return runOpcov(convertCommandName, reportPath, formatFlag, lcovFormat, outputFlag, filepath.Join(directory, convertedName))
		}},
		{"gate", 1, func(t *testing.T) ran {
			directory, reportPath := project(t, extras{})
			return runOpcov(gateName, "--report", reportPath, "--base", directory, "--files", fixtureSource)
		}},
		{"impact", exitOK, func(t *testing.T) ran {
			p := suite(t, labelLine, labelEdit)
			return runOpcov(impactName, "--report", p.baseline, "--base", p.directory, "--diff", p.diff)
		}},
		{"stitch", exitOK, func(t *testing.T) ran {
			p := suite(t, labelLine, labelEdit)
			got, _ := p.stitch(t, rerunTests, p.rerun()...)
			return got
		}},
		{"consumers", exitOK, func(t *testing.T) ran {
			return runOpcov(consumersName, "--root", consumersProject(t), "--"+argNoServe, "--target", renderTarget)
		}},
		{"graph --diff", exitOK, func(t *testing.T) ran {
			root := consumersProject(t)
			return runOpcov(graphName, "--root", root, "--"+argNoServe, "--diff", graphBranch(t, root))
		}},
		{"graph --base", exitOK, func(t *testing.T) ran {
			root := consumersProject(t)
			gitIn(t, root, "init", "-q")
			gitIn(t, root, "add", "-A")
			gitIn(t, root, "commit", "-q", "-m", "base")
			return runOpcov(graphName, "--root", root, "--"+argNoServe, "--base", gitHead)
		}},
		{"serve", exitOK, func(t *testing.T) ran {
			return runOpcov(serveName, "--root", servedProject(t), "--stop")
		}},
		{"doctor --report", exitOK, func(t *testing.T) ran {
			_, reportPath := project(t, extras{})
			return runOpcov(doctorName, "--report", reportPath)
		}},
		{"check with --report", exitOK, func(t *testing.T) ran {
			return checkedProject(t).run(0, "--"+argNoServe)
		}},
		{"check without --report", 1, func(t *testing.T) ran {
			c := committed(t)
			writeFile(t, filepath.Join(c.root, fixtureSource), edited(t, labelLine, labelEdit))
			return c.runUncovered(0)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := c.run(t)
			if got.code != c.want {
				t.Errorf("exit %d, want %d\nstdout:\n%s\nstderr:\n%s", got.code, c.want, got.stdout, got.stderr)
			}
		})
	}
}
