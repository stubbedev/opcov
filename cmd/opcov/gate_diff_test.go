package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	fooDiffHeader = "diff --git a/app/Foo.php b/app/Foo.php\nindex 1111111..2222222 100644\n--- a/app/Foo.php\n+++ b/app/Foo.php\n"
	bazDiff       = "@@ -21 +21 @@\n-        return $x * 3;\n+        return $x * 2;\n"
	fooBar        = `App\Foo::bar`
	fooBaz        = `App\Foo::baz`
	fooHelper     = `App\helper`
	fooClosure    = "{closure}@app/Foo.php:27-27"
	fooMain       = "{main}@app/Foo.php"
)

func gateDiff(t *testing.T, diff string, args ...string) ran {
	t.Helper()
	directory, reportPath := gateProject(t)
	patch := filepath.Join(directory, "change.diff")
	writeFile(t, patch, diff)
	return runGate(t, directory, reportPath, append([]string{"--diff", patch, "--format", formatJSON}, args...)...)
}

func addedFile(source string) string {
	lines := strings.SplitAfter(strings.TrimSuffix(source, lineEnd), lineEnd)
	return "diff --git a/app/Foo.php b/app/Foo.php\nnew file mode 100644\nindex 0000000..2222222\n--- /dev/null\n+++ b/app/Foo.php\n@@ -0,0 +1,29 @@\n+" + strings.Join(lines, "+") + lineEnd
}

func TestGateChecksTheFunctionsAroundTheLinesADiffChanges(t *testing.T) {
	for _, c := range []struct {
		name string
		diff string
		args []string
		want []string
	}{
		{
			name: "a modified line",
			diff: fooDiffHeader + "@@ -14 +14 @@ class Foo\n-            $label .= $item;\n+            $label .= $item . ',';\n",
			want: []string{fooBar},
		},
		{
			name: "the gap a deletion leaves inside a function",
			diff: fooDiffHeader + "@@ -21,1 +20,0 @@\n-        return $x * 3;\n",
			want: []string{fooBaz},
		},
		{
			name: "a method deleted between two others touches only the top level",
			diff: fooDiffHeader + "@@ -18,2 +17,0 @@\n-\n-    public function old() {}\n",
			want: []string{fooMain},
		},
		{
			name: "a replaced first line leaves no gap before the function",
			diff: fooDiffHeader + "@@ -19 +19 @@ class Foo\n-    public function baz(int $y): int\n+    public function baz(int $x): int\n",
			want: []string{fooBaz},
		},
		{
			name: "removed lines after added ones are the same replacement",
			diff: fooDiffHeader + "@@ -25,2 +25 @@\n+function helper(): int\n-function helper()\n-    : int\n",
			want: []string{fooHelper, fooClosure},
		},
		{
			name: "an inserted line",
			diff: fooDiffHeader + "@@ -20,0 +21 @@\n+        return $x * 2;\n",
			want: []string{fooBaz},
		},
		{
			name: "a replacement and a deletion in one hunk",
			diff: fooDiffHeader + "@@ -14,10 +14,9 @@\n-            $label .= $item . ',';\n+            $label .= $item;\n         }\n         return $label;\n     }\n \n     public function baz(int $x): int\n     {\n-        $x++;\n         return $x * 2;\n     }\n",
			want: []string{fooBar, fooBaz},
		},
		{
			name: "context lines advance the new side",
			diff: fooDiffHeader + "@@ -19,4 +19,4 @@\n     public function baz(int $x): int\n     {\n-        return $x * 3;\n+        return $x * 2;\n     }\n",
			want: []string{fooBaz},
		},
		{
			name: "every function of a new file",
			diff: addedFile(readFile(t, filepath.Join(fixtureDir, fixtureSource))),
			want: []string{fooMain, fooBar, fooBaz, fooHelper, fooClosure},
		},
		{
			name: "removed lines of a deleted file are no header, and a pure rename has no hunk",
			diff: "diff --git a/app/Old.php b/app/Old.php\ndeleted file mode 100644\nindex 3333333..0000000\n--- a/app/Old.php\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-<?php\n-+++ b/app/Foo.php\ndiff --git a/app/Same.php b/app/Moved.php\nsimilarity index 100%\nrename from app/Same.php\nrename to app/Moved.php\n" + fooDiffHeader + bazDiff,
			want: []string{fooBaz},
		},
		{
			name: "a renamed file under its new path",
			diff: "diff --git a/app/Bar.php b/app/Foo.php\nsimilarity index 90%\nrename from app/Bar.php\nrename to app/Foo.php\nindex 1111111..2222222 100644\n--- a/app/Bar.php\n+++ b/app/Foo.php\n" + bazDiff,
			want: []string{fooBaz},
		},
		{
			name: "markers of a missing final newline are no lines",
			diff: fooDiffHeader + "@@ -29 +29 @@\n-}\n\\ No newline at end of file\n+}\n\\ No newline at end of file\n",
			want: []string{fooHelper, fooClosure},
		},
		{
			name: "a quoted path with an octal escape",
			diff: "--- \"a/app/F\\157o.php\"\n+++ \"b/app/F\\157o.php\"\n" + bazDiff,
			want: []string{fooBaz},
		},
		{
			name: "a path with a timestamp and no prefix to strip",
			diff: "--- app/Foo.php\t2026-01-01 00:00:00\n+++ app/Foo.php\t2026-01-02 00:00:00\n" + bazDiff,
			args: []string{"--strip", "0"},
			want: []string{fooBaz},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := gateResult(t, gateDiff(t, c.diff, c.args...)).keys()
			slices.Sort(got)
			slices.Sort(c.want)
			if !slices.Equal(got, c.want) {
				t.Errorf("functions %q, want %q", got, c.want)
			}
		})
	}
}

func TestGateReadsTheDiffFromStandardInput(t *testing.T) {
	directory, reportPath := gateProject(t)
	got := runOpcovWith(fooDiffHeader+bazDiff, "gate", "--report", reportPath, "--base", directory, "--diff", "-")
	expectCode(t, got, exitRefused)
	expectText(t, got.stdout, "uncovered lines: 21")
}

func TestGateRefusesAMalformedDiffWithItsLine(t *testing.T) {
	for _, c := range []struct{ diff, want string }{
		{"@@ -1 +1 @@\n-a\n+b\n", "line 1: hunk before a `+++` file header"},
		{fooDiffHeader + "@@ -21,2 +21,2 @@\n-x\n+y\n", "the diff ends inside a hunk"},
		{fooDiffHeader + "@@ -a +1 @@\n", "line 5: malformed hunk header"},
	} {
		got := gateDiff(t, c.diff)
		expectCode(t, got, exitFailed, c.diff)
		expectText(t, got.stderr, c.want)
	}
}
