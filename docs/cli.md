# The `opcov` command-line tool

`opcov` reads the canonical opcov report ([report-schema.md](report-schema.md))
and merges, converts and checks it. Every subcommand prints `--help`.

| Subcommand | Purpose |
|---|---|
| `opcov merge` | Merge the reports of parallel workers into one report. |
| `opcov convert` | Write a report as lcov, Clover XML, Cobertura XML, HTML or one of php-code-coverage's reports. |
| `opcov gate` | Check the functions a change touches: uncovered lines, unseen outcomes, loops. |
| `opcov impact` | From a baseline report, show the coverage of the functions a change touches and choose the tests that can reach them. |
| `opcov stitch` | Lay a run of the tests a change reaches over the baseline report, giving the report a run of every test would give. |
| `opcov consumers` | Find the code that uses changed PHP members, including the code the framework calls. |
| `opcov graph` | Describe a PHP change for review tools: its changed members and their consumers on both sides of the diff, as one JSON graph. |
| `opcov serve` | Keep a project's PHP index warm and up to date, so `opcov consumers` answers in milliseconds. |
| `opcov check` | Check a PHP change in one command: run the tests that reach it, keep the report current, and gate the changed code and its consumers. |
| `opcov doctor` | Check that a PHP binary can collect coverage with opcov, or with `--report` diagnose a report: outcomes that match no source construct. |

## Exit codes

| Code | `merge` | `convert` | `gate` | `impact` | `stitch` | `consumers` | `graph` | `serve` | `check` | `doctor` | `doctor --report` |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 0 | merged | converted | pass: no findings | the selection bounds the change | stitched | searched | described | stopped | pass, or nothing changed | PHP loads opcov and the probe self-test passed | every outcome that counts toward verdicts has a source construct |
| 1 | refused: the inputs do not merge (mismatching generator, settings, paths, file hash or model) | (not used) | findings | run every test: a change the baseline cannot bound | refused: a change the baseline cannot bound, a selected test the partial run lacks, or reports that do not merge | (not used) | (not used) | (not used) | findings, a failing test command, changed functions no test reaches, or a check without `--report`, which checks no coverage | problems found | findings |
| 2 | could not run | could not run | could not run | could not run, or the baseline is not of the diff's base | could not run, the baseline is not of the diff's base, or the partial report is not of the working tree | could not run: no targets, an invalid request, no Composer autoload maps, or an error from `opcov serve` | could not run: no Composer autoload maps, a diff whose head is not the working tree, or a binary change to a PHP file | could not run, or already running for the project | could not run, or the test command wrote no report at `--report` | could not run | could not run |

"Could not run" covers usage errors, unreadable or invalid reports, missing or
unreadable inputs, a source file whose SHA-256 differs from the report's, a
source file that does not parse, and write errors. The message on standard
error names the input and the cause. Output files are written to a temporary
file next to the target and renamed into place, so a failed run never leaves a
partial file.

## Large reports

Every subcommand reads reports as a stream, one `files` entry at a time, and
never holds a whole report in memory, so memory does not grow with the number
of files:

- The reader splits the document into entries with a byte scanner and decodes
  each entry on its own; the header (`generator`, `settings`, `paths`,
  `tests`) is read once.
- `convert`, `gate` and `doctor` decode and process entries on a pool of
  worker threads, one per available core, while the next entries are read.
  At most 64 entries per worker are in flight; results are emitted in report
  order, so the output is byte-identical whatever the core count.
- Sources (`gate`, `doctor`, `convert --format html`) are read, hash-checked
  and parsed on the same workers, so parsing runs on every core.
- `convert` to Clover, Cobertura and HTML reads the report twice: once for the
  totals their headers carry, once to write the files. Clover groups files by
  package, so the second pass spools the rendered `<file>` elements to an
  unlinked temporary file in the system temporary directory and copies them
  out per package.
- `gate` decodes only the entries of the changed files; the others are
  scanned and skipped.
- `merge` reads and decodes every input on its own thread, a few entries
  ahead of the merge.

Peak memory is a small multiple of the largest file entry times the worker
count, plus one small record per file for the two-pass formats. Measurements
are in [scale.md](scale.md#reports-and-cli).

## Source files

`gate`, `doctor` and `convert` (unless `--disable-coverage-ignore` is given
with `lcov`, `clover` or `cobertura`) read the measured sources. A file
key of the report resolves against `paths.root` in relative mode, or is used
as is in absolute mode. The file's SHA-256 must equal the report's `sha256`;
otherwise the run stops with exit code 2, because the coverage belongs to a
different version of the file. A source that does not parse is a hard error
naming the file and position.

## `opcov merge`

```sh
opcov merge out.*.json -o out.json
```

See [Merging](report-schema.md#merging) for the semantics.

## `opcov convert`

```sh
opcov convert out.json --format lcov -o coverage.lcov
opcov convert out.json --format clover -o clover.xml
opcov convert out.json --format cobertura -o cobertura.xml
opcov convert out.json --format html -o coverage.html
opcov convert out.json --format text -o coverage.txt
opcov convert out.json --format phpunit-xml -o coverage-xml
```

| Flag | Meaning |
|---|---|
| `<REPORT>` | The opcov report to read. |
| `--format <FORMAT>` | The format to write: `clover`, `cobertura`, `lcov`, `html`, or php-code-coverage's `text`, `crap4j`, `openclover`, `phpunit-xml`, `jsonl`, `php` or `php-12`. |
| `-o, --output <OUT>` | The file to write; a directory for `phpunit-xml` and `jsonl`. |
| `--coverage-filter <DIR>` | Convert only the files under this directory. Repeatable; every format. |
| `--disable-coverage-ignore` | Disregard `@codeCoverageIgnore`, `@codeCoverageIgnoreStart`/`End` and the `#[CodeCoverageIgnore]` attribute. Every format. |

A directory output is written beside its target and renamed into place; an
existing directory at the target is swapped out and removed, so it never holds
a mix of old and new files.

The output is a pure function of the report and the sources (only the report
for `lcov`, `clover` and `cobertura` with `--disable-coverage-ignore`), so the
same report always converts to the same bytes. Timestamps that the formats
require are written as `0`, or the Unix epoch, because the report records none.

### Common mapping

These rules apply to every format.

- **Counts are numbers of tests.** The report records which tests hit a line,
  not how often, so a line's count is the number of tests in its hit list. A
  bucket of what ran outside every test ([report-schema.md](report-schema.md#tests))
  is no test: lcov, Clover and Cobertura leave buckets out, so a line, branch
  or function only buckets ran shows as not covered there, and HTML names the
  buckets beside the line without counting them. The gate, which reads the
  report itself, counts buckets as covering.
- **Branches.** Every outcome is one branch, except the outcomes that do not
  count toward verdicts (`Engine`, and the
  `LoopEnter`/`LoopSkip` of `foreach`), which are left out. Every loop adds
  "ran two or more times" (taken by the tests in its `second` list) and, unless
  its `zero` is `null` (a loop that cannot run zero times), "ran zero times"
  (its `zero` list). A branch is
  covered when at least one test took it.
- **Functions.** A function's line range is its `span`, or for closures and
  arrow functions without a span the line range in their key. Each executable
  line belongs to the innermost function whose range contains it. A function
  counts as executed by the tests that executed any line it owns. A function
  with neither a span nor a line range in its key (for example `{main}` while
  the producer writes `span: null`) gets no function record; its lines and
  branches are still reported.
- **Classes.** Methods and property hooks belong to the class in their key.
  Closures and arrow functions belong to the class of the innermost method or
  hook that contains them. Everything else (functions, `{main}`, closures at
  file level) belongs to the file.
- **Ignored code.** Lines `@codeCoverageIgnore`, `@codeCoverageIgnoreStart`/`End`
  or the `#[CodeCoverageIgnore]` attribute exclude, found by the same analysis
  as php-code-coverage's, are left out with the branches on them, and a
  function whose range starts on an ignored line is left out entirely, as
  php-code-coverage leaves them out of its reports. Only the annotations
  apply: the lines php-code-coverage ignores on its own (class and interface
  declarations) stay as the report recorded them, and `@deprecated` is
  honoured only by `--ignore-deprecated-code` in php-code-coverage's formats.
  `--disable-coverage-ignore` reports every line as recorded.
- **Names that are not UTF-8.** Paths and function keys may hold bytes that
  are not UTF-8, which reports encode as `%XX` (see "Bytes that are not
  UTF-8" in `docs/report-schema.md`). lcov writes `SF` as the raw path, so
  tools can open the file, and `FN`/`FNDA` names in their encoded form;
  Clover, Cobertura and HTML cannot hold invalid bytes and use the encoded
  form throughout.

### lcov

One record per file:

```
TN:
SF:/srv/app/app/Foo.php
FN:9,App\Foo::bar
FNDA:2,App\Foo::bar
FNF:1
FNH:1
BRDA:9,4,1,1
BRDA:13,5,2,0
BRF:2
BRH:1
DA:9,2
LF:1
LH:1
end_of_record
```

- `SF` is the absolute path (`paths.root` joined with the file key).
- `FN:<line>,<name>`: the name is the function key; the line is the
  function's first executable line, or its span start when it owns none
  (`genhtml` rejects function records on lines without `DA`).
- `FNDA:<tests>,<name>`; `FNF`/`FNH` count functions with a record.
- `BRDA:<line>,<block>,<branch>,<taken>`, numbered from the report's ids so the
  numbering is stable across runs:
  - functions are numbered by their position `i` in the file's `functions`
    (0-based, in report order);
  - outcome `o<n>` of function `i` is block `2i`, branch `n`;
  - loop `l<n>` of function `i` is block `2i + 1`, with branch `2n` for "ran
    zero times" and `2n + 1` for "ran two or more times";
  - `<taken>` is the number of tests that took the branch, or `-` when the
    branch was never taken and its line never ran.
- `DA:<line>,<tests>` for every executable line; `LF`/`LH` count them.

### Clover XML

opcov writes the Clover dialect of PHP's php-code-coverage, which Codecov,
Coveralls and SonarQube read:

```xml
<coverage clover="0.1.0" generated="0">
  <project timestamp="0">
    <metrics packages="1" files="1" classes="1" .../>
    <package name="App">
      <metrics files="1" classes="1" .../>
      <file name="/srv/app/app/Foo.php" path="/srv/app/app/Foo.php">
        <metrics classes="1" .../>
        <class name="App\Foo" namespace="App"><metrics .../></class>
        <line num="7" type="method" name="bar" complexity="0" count="2"/>
        <line num="11" type="stmt" count="1"/>
        <line num="13" type="cond" count="1" truecount="1" falsecount="3"/>
      </file>
    </package>
  </project>
</coverage>
```

- A file goes into the package named after the namespace of its first named
  class; files without a namespaced class sit directly in `project`.
- `line type="method"` sits on the function's span start line with the number
  of tests that executed the function. As in php-code-coverage, it replaces the
  statement entry of that line.
- `line type="cond"` is a line with branches: `truecount` is the number of its
  branches that were taken, `falsecount` the number never taken. Lines without
  branches are `type="stmt"`. `count` is the number of tests that ran the line.
- `metrics`: `statements` are executable lines, `conditionals` branches,
  `methods` functions with a record, `elements` their sum; the `covered*`
  attributes count the covered ones. `complexity` is not computed and is `0`.
- Validates against `cmd/opcov/testdata/schemas/clover-php.xsd`, OpenClover's
  schema relaxed for the PHP dialect (see the README next to it).

### Cobertura XML

Cobertura 04 DTD structure, laid out like php-code-coverage's Cobertura report:

- `sources/source` is `paths.root` (absent in absolute mode); `filename`
  attributes are file keys.
- One `package` per file, named by its key, holding one `class` per class unit
  (see "Classes" above); the file-level unit is a class named by the file key.
- `method` elements for the functions with a record, `signature=""`, each with
  the lines it owns; `class/lines` holds every line of the class.
- `line hits` is the number of tests; a line with branches has `branch="true"`
  and `condition-coverage="<percent>% (<covered>/<total>)"`, the percent
  truncated to an integer.
- `line-rate` and `branch-rate` are covered/total truncated to four decimals,
  `1` when there is nothing to cover. `complexity` is not computed and is `0`.
- Validates against Cobertura's `coverage-04.dtd` (fetched from upstream when
  validating; not vendored, since Cobertura is GPL-2.0).

### HTML

A single self-contained page: a summary table (lines, branches and functions
per file) and every source file with each line's number of tests, covered
branches and the buckets that ran it, coloured covered, uncovered, partially
covered or run only outside tests. It reads every
source file (hash-checked), so it needs the sources at `paths.root`. Bytes that
are not UTF-8 render as U+FFFD.

### php-code-coverage's reports

`text`, `crap4j`, `openclover`, `phpunit-xml` (PHPUnit's `--coverage-xml`),
`jsonl` and `php` (the serialized `.cov` of `--coverage-php`) are the reports
php-code-coverage 14.5.2, the version PHPUnit 13 uses, writes for the same
run, byte for byte. They are built as PHPUnit builds them from opcov's driver:
each test's lines and taken outcomes go through php-code-coverage's filters,
using a Go port of its static analysis of each source (code units,
signatures, complexity, lines of code, executable and dead lines, and ignored
lines). The sources must be present and unchanged, as for HTML. Branches are
opcov's outcomes and loop branches numbered as the PHP driver numbers them,
so the branch counts are the ones PHPUnit shows with opcov; the buckets are
not tests.

`php-12` is the `.cov` of php-code-coverage 12.5.8, which PHPUnit 12 and Pest 4
use: the serialized `CodeCoverage` object, computed with that version's
rules for executable and ignored lines, as `vendor/bin/opcov-cov` writes it next
to PHPUnit 12. Choose it by the version of phpcov or PHPUnit that will read the
file; the report does not say which one that is.

| Flag | Formats | Meaning |
|---|---|---|
| `--ignore-deprecated-code` | all seven | Leave out code marked `@deprecated`. |
| `--only-summary-for-coverage-text` | `text` | Write only the summary. |
| `--show-uncovered-for-coverage-text` | `text` | Also list classes no test executed. |
| `--colors` | `text` | Colour the report. |
| `--low-upper-bound <N>`, `--high-lower-bound <N>` | `text` | Colour thresholds, 50 and 90 by default as in PHPUnit. |
| `--crap4j-threshold <N>` | `crap4j` | CRAP index from which a method counts as crappy, 30 by default. |
| `--exclude-source-from-xml-coverage` | `phpunit-xml` | Leave the tokenised source out of the per-file reports. |
| `--path-coverage` | `text`, `crap4j`, `phpunit-xml`, `php`, `php-12` | Also write path coverage, from a run with `opcov.path_coverage=1`. See [Path coverage](#path-coverage). |
| `--coverage-targeting <DIR>` | all seven | Count for each test only the code its attributes name. `<DIR>` holds the test classes. Repeatable. See [Coverage targeting](#coverage-targeting). |
| `--strict-coverage` | all seven | Leave out the tests that run code their attributes do not name. Needs `--coverage-targeting`. |

The time a report was generated is written as the Unix epoch (`1970-01-01
00:00:00` UTC, timestamp `0`), so a conversion is reproducible; the tests carry
size and status `unknown` and time `0`, because the report records neither.
OpenClover's project is named `OpenClover Coverage` as PHPUnit names it.

#### Path coverage

With `--path-coverage` a function also gets the paths of its graph
([report-schema.md](report-schema.md#paths-of-a-function)), each the list of the
branches it takes, with the tests that took it:

| Format | What changes |
|---|---|
| `text` | `Paths:` in the summary and for each class |
| `crap4j`, `phpunit-xml` | the CRAP index, which php-code-coverage computes from path coverage when a path was taken, else from line coverage |
| `php`, `php-12` | the paths of every function, for the path pages of phpcov's HTML |

php-code-coverage writes nothing about paths in `openclover` and `jsonl`, so the
option is refused for them.

Every path is counted, also the ones [`opcov gate --paths`](gate.md#paths-no-test-took)
rules out as impossible, because Xdebug counts them too. The numbers still differ
from Xdebug's:

- a path is a sequence of opcov's outcomes, not of Xdebug's opcode blocks;
- a loop runs zero, one, or two or more times, and a path with the last repeats
  the loop's branch. Xdebug follows each jump between blocks once;
- code reached by an exception, a `catch` or `finally`, starts paths of its own;
- a function without a decision has no branch in opcov and so no path, where
  Xdebug counts one.

A path through a branch on an ignored line is left out, as php-code-coverage does.

The formats need every path listed, so a function with more than 65536 is an error
that names it and its count: a shorter list would give a wrong total. Annotate the
function with `@codeCoverageIgnore`, or convert without the option and use
`opcov gate --paths`, which counts paths without listing them. A function whose paths could
not be recorded at all is an error too. When only some taken paths may be missing,
a message on standard error names the function.

#### Coverage targeting

PHPUnit limits what a test covers to the code its class names in
`#[CoversClass]`, `#[CoversMethod]`, `#[CoversFunction]`, `#[CoversTrait]`,
`#[CoversNamespace]`, `#[CoversClassesThatExtendClass]`,
`#[CoversClassesThatImplementInterface]`, `#[CoversFile]`, `#[CoversDirectory]`
and `#[CoversDirectoryRecursively]`. The report holds everything each test ran,
so by default a conversion equals PHPUnit's `--disable-coverage-targeting`. With
`--coverage-targeting` the conversion applies the attributes as PHPUnit does:

```sh
opcov convert out.json --format openclover -o openclover.xml --coverage-targeting tests
```

- The attributes are read from the PHP files under `<DIR>`, as they are now: the
  report does not record the test files, so convert with the tests that ran. An
  argument must be a string, `Foo::class`, or a concatenation of those with
  `__DIR__`, `__FILE__` and `DIRECTORY_SEPARATOR`.
- Every test in the report named `Class::method` needs its class, and the trait
  or parent that declares the method, under one of the directories; otherwise
  the conversion fails and names the test. A PHPT test has no attributes and is
  counted in full.
- `#[CoversNothing]` on the class or the method leaves the test out.
- A test that names code which does not exist is left out, as PHPUnit leaves it
  out, with PHPUnit's message on standard error. `#[CoversFile]` and the
  directory attributes are ignored, with a message, when they point outside the
  collected code.
- The code that can be named is every PHP file under the report's
  `collect_paths`, less `exclude_paths`, whether or not a test loaded it, and
  every file in the report. `exclude_pattern` is not applied: a file it excludes
  can still be named.
- `--strict-coverage` is PHPUnit's option: a test with `#[Covers...]` attributes
  that runs code neither they nor its `#[Uses...]` attributes name is left out,
  and the code is listed on standard error. Tests marked `#[Medium]` or
  `#[Large]` are exempt, as are subclasses of `sebastian/comparator`'s
  `Comparator`.
- `php-12` follows PHPUnit 12, which has no file and directory attributes.

The exit code stays 0 when tests are left out. PHPUnit's
`--require-coverage-metadata` and `--require-coverage-contribution` mark tests as
risky while they run and do not change what a conversion writes.

#### php-code-coverage's HTML report

`--format html` is opcov's own page. php-code-coverage's HTML report comes from
the `.cov`, rendered by php-code-coverage itself:

```sh
opcov convert out.json --format php -o cov/opcov.cov
phpcov merge --html coverage-html cov
```

phpcov 13.1.1 to 13.2.1 read `php`, phpcov 11 reads `php-12`. The result is the
report php-code-coverage renders from the same data, so `opcov convert` has no format of
its own for it: it would be a copy of php-code-coverage's templates, styles and
scripts that has to follow each of its releases.

Left out, with the reason:

- **Coverage targeting of Pest tests** (`covers()`, `mutates()`): Pest declares
  them by calling functions, not in attributes, and generates the test classes
  while it runs, so there is no class to read and `--coverage-targeting` fails
  on a report with such tests.
- **Test sizes and results** (the size columns and `status` attributes): not
  in the report.

## `opcov gate`

```sh
git diff -U0 origin/main... | opcov gate --report out.json --diff -
opcov gate --report out.json --files @changed.txt --format json
opcov gate --report out.json --files app/Foo.php:10-20,31 app/Bar.php
```

| Flag | Meaning |
|---|---|
| `--report <REPORT>` | The opcov report to check. |
| `--diff <DIFF>` | A unified diff (any context size; `git diff -U0` is smallest), or `-` for standard input. |
| `--files <ENTRY>...` | Changed files as `path[:start-end[,start-end...]]`, or `@listfile` with one entry per line; `@-` reads the list from standard input. A bare path means the whole file; `:N` means line `N`. |
| `--strip <N>` | Leading path components to remove from diff paths, as `patch -p` (default 1, which removes git's `a/` and `b/`). |
| `--base <DIR>` | The directory changed paths are relative to (default: the current directory). They are resolved lexically against it and then made relative to the report's `paths.root`. |
| `--paths <PERCENT>` | Also require this share, 1 to 100, of the feasible paths of every changed function ([gate.md](gate.md#paths-no-test-took)). Needs a report from a run with `opcov.path_coverage=1`. Without the option paths are neither checked nor shown. |
| `--path-limit <N>` | Do not hold a function with more than `N` feasible paths to `--paths`, which it needs. The function is still named with its path count, and its other findings count. No default. |
| `--format <text\|json>` | Output format (default `text`). `text` lists the findings per changed file and function and ends with a summary line; `json` writes the same result as one object on one line. Both are shown below. |

Exactly one of `--diff` and `--files` is required.

### Which functions are checked

- A changed line selects the innermost function (by source span) that contains
  it. A run of removed lines that the diff replaces by new lines selects only
  through the new lines. A run of removed lines with no new lines in its place
  (a pure deletion) selects the innermost function that contains the gap it
  left (a deletion between two methods selects neither method, only the file's
  `{main}`). A bare path selects every function of the file.
- A selected function also selects the closures and arrow functions nested in
  it, since they are part of its code.
- Function ranges come from parsing the current source.
- A changed file the report does not contain is handled as described in
  [Changed files the report does not contain](#changed-files-the-report-does-not-contain).
- **Callers of changed members.** Finding the consumers of a changed member
  needs a call graph, which opcov does not build. Pass the consumers' ranges as
  extra `--files` entries; they are checked like any other change.

### Findings per function

| Finding | Meaning |
|---|---|
| uncovered lines | executable lines the function owns that no test or bucket ran |
| unseen outcomes | outcomes no test or bucket took, except those that do not count toward verdicts (`Engine`, and the `LoopEnter`/`LoopSkip` of `foreach`) |
| loops never zero | loops no test or bucket ran zero times (never a loop whose `zero` is `null`) |
| loops never twice | loops no test or bucket ran two or more times |
| stray markers | `opcov:` markers that acknowledge no single outcome, that the analyzer's types make redundant, or that a test contradicts ([gate.md](gate.md#markers-for-facts-about-the-data)) |

With `--paths`, a changed function whose tests took less than the given share of
its feasible paths is one more finding, unless `--path-limit` exempts it.

A bucket is what ran outside every test: the bootstrap, the data providers of
a test class, its class setup, or between tests (a destructor the garbage
collector ran between two tests) ([phpunit.md](phpunit.md#what-a-test-is-attributed)).
It counts like a test, since that code runs on every run and a test cannot run
it again without resetting private static state, but it is never silent: an
outcome or loop finding only buckets took is listed as taken only outside
tests (`outcomes_outside_tests`, `loops_outside_tests` in JSON, each with the
`outside` buckets), and each line lists the buckets that ran it apart from the
tests (`outside`, left out when empty).

The output also lists, for every executable line of the function, the tests
that ran it, so a mutation step can rerun only those. A function that the
source declares but the report lacks is marked "not in the report" and only
its lines are checked.

### Changed files the report does not contain

The extension measures the files PHP compiles during the run, so a changed file
that no test loaded is not in the report. The gate decides for each such file
whether the run would have measured it, from the report's `settings`:

| The changed file | Result |
|---|---|
| does not end in `.php` | not in the report, `not a .php file` |
| is outside the report's `paths.root` | not in the report, `outside the report's root` |
| does not exist | not in the report, `does not exist` (`--files` naming a deleted file; a diff never lists deleted files) |
| is not below a `collect_paths` entry, or is below an `exclude_paths` entry | not in the report, with the reason as the extension states it (`not in opcov.collect_paths`, `excluded by opcov.exclude_paths entry <entry>`) |
| is selected by the paths while the report has an `exclude_pattern` | not in the report: the pattern is a PCRE that only PHP evaluates, so the gate cannot tell whether it excludes the file |
| is selected | **a finding**: "never loaded by any test", with its changed lines and the gaps of removed lines, or the whole file for a bare path |

A file that no test loaded is one finding, whatever the number of its changed
lines: the report holds no executable lines for it, and the gate does not
guess them from the source. This matches php-code-coverage, which includes the
uncovered files of `<source>` by default, so an Xdebug-based gate fails on them
too.

Relative `collect_paths` and `exclude_paths` entries are resolved against
`--base` (the working directory of the test run, which the extension resolved
them against), and the changed file by its real path, as the extension does.
An entry that no longer resolves is an error (exit code 2).

Text output:

```
app/Foo.php
  App\Foo::bar (lines 7-27)
    unseen outcome o6 LoopSkip at line 13
    outcome o7 IfFalse at line 15 cannot be taken: marked impossible: every caller passes a flag
    outcome o9 MatchNoArm at line 21 cannot be taken: every value of its subject's type enum(App\Suit) has an arm
    loop l1 (Foreach, line 13) never ran zero times; it iterates list<App\Row>, which may be empty
    loop l2 (Foreach, line 18) cannot run zero times: marked non-empty: rows come from a fixed table
    loop l1 (Foreach, line 13) never ran two or more times
    opcov marker on line 25: no loop starts on this line
    line 9: T\A::one, T\B::two
app/New.php
  never loaded by any test: changed lines 3-5; lines removed before 9
not in the report: README.md (not a .php file)
gate: 5 finding(s) in 1 changed function(s) and 1 changed file(s) no test loaded
```

JSON output (one line):

```json
{"verdict":"findings","findings":5,"files":[{"path":"app/Foo.php","functions":[{
  "key":"App\\Foo::bar","span":[7,5,27,6],"in_report":true,"uncovered_lines":[],
  "unreachable_lines":[],
  "unseen_outcomes":[{"id":"o6","kind":"LoopSkip","line":13,"span":null}],
  "impossible_outcomes":[{"id":"o7","kind":"IfFalse","line":15,"span":null,
    "by":"marker","reason":"every caller passes a flag"},
    {"id":"o9","kind":"MatchNoArm","line":21,"span":null,
    "by":"type","type":"enum(App\\Suit)","is":"exhaustive"}],
  "loops_never_zero":[{"id":"l1","kind":"Foreach","line":13,"iterates":"list<App\\Row>"}],
  "loops_non_empty":[{"id":"l2","kind":"Foreach","line":18,
    "because":{"by":"marker","reason":"rows come from a fixed table"}}],
  "loops_never_twice":[{"id":"l1","kind":"Foreach","line":13}],
  "stray_markers":[{"line":25,"problem":"no loop starts on this line"}],
  "lines":[{"line":9,"tests":["T\\A::one","T\\B::two"]}]}]}],
  "unloaded":[{"path":"app/New.php","changed":{"parts":{"lines":[3,4,5],"removed_before":[9]}}}],
  "unmeasured":[{"path":"README.md","reason":"not a .php file"}]}
```

`verdict` is `pass` or `findings`; `kind` uses the report's outcome and loop
kind spelling. `findings` counts every function finding plus one per
`unloaded` file. `impossible_outcomes` (an outcome the narrowed type at its
site rules out, with `"by":"type"`, the `type`, and `is`: `exhaustive` for a
`match` with an arm for every value of its subject's type, `truthy`, `falsy`,
`non_null` or `null` for the condition or left side that decides an `if`,
ternary, `?:`, `&&`, `||`, `??` or `?->`; or one an `opcov: impossible` marker
rules out, with `"by":"marker"` and the `reason`), `unreachable_lines` (a
closing brace after a call typed `never`, with `"by":"type","type":"never"`, or
a closing line an `opcov: impossible` marker rules out, with
`"by":"marker"`; it is not counted as an uncovered line) and `loops_non_empty`
(a loop that cannot run zero times, with `because` saying why:
`{"by":"marker","reason":...}` for an `opcov: non-empty` marker,
`{"by":"type","type":...}` for a `foreach` whose iterated type cannot be
empty, and `{"by":"bounds","first":{"left":...,"comparison":...,"right":...}}`
for a `for` loop whose first check always holds) are listed but are not
findings. Every `stray_markers` entry is one: a marker that acknowledges no
single outcome, one on an outcome the types already rule out, whose
`problem` starts with "the marker is redundant" and gives the proof, or one
the coverage contradicts, whose `problem` starts with "the marker is stale"
and names the tests that took the outcome, ran the loop zero times or ran the
closing line.
[gate.md](gate.md) says when each applies. A `loops_never_zero` entry carries the iterated type as `iterates`
when the analyzer typed the loop's expression, and no `iterates` when it did
not (a `for`, `while` or `do` loop, no Composer project, or an expression it
could not type).
An `unloaded` file's `changed` is `"whole_file"` or `parts`:
its changed lines, and the lines that runs of removed lines stood before.

With `--paths 80` each function also has its paths. Text:

```
    paths: 1 of 2 feasible taken (50%), below 80%
    untaken path: o1 IfFalse at line 9 -> o3 IfFalse at line 12
```

JSON, a member of the function:

```json
"paths":{"taken":1,"feasible":"2","exact":true,"threshold":80,"gaps":[],
  "untaken":[[{"id":"o1","kind":"IfFalse","line":9,"span":null},
    {"id":"o3","kind":"IfFalse","line":12,"span":null}]]}
```

`feasible` is a decimal string, since the number can exceed 64 bits, and `null`
when the paths could not be counted, which is a finding. `exact` is `false` when it
is an upper bound (text: "at most"). `untaken` lists up to 20 paths, each as the
outcomes that define it. `gaps` says why `taken` may be incomplete.

With `--path-limit 1` as well, the same function is named and not held:

```
    paths: 1 of 2 feasible taken (50%), not held to 80%: over the limit of 1
```

In JSON, `"limit":"1","held":false` follow `threshold`. Every function has both
members when the option is given, with `"held":true` for one within the limit, and
`limit` is a decimal string like `feasible`.

### Diff input

The parser reads `git diff` output and plain unified diffs: file headers
`--- old` / `+++ new` (paths may be C-quoted by git; a tab and timestamp after
the path are ignored), hunks `@@ -a[,b] +c[,d] @@` and their `+`, `-`, ` ` and
`\ No newline at end of file` lines, git's `new file mode`, `deleted file
mode`, `rename from`/`rename to`, `copy to` and `Binary files ... differ`
lines. New files (`--- /dev/null`) change every line; deleted files (`+++
/dev/null`) change nothing; renamed files are checked under their new path;
pure renames, mode changes and binary files have no hunks and change nothing.
Other lines (`index`, `similarity index`, ...) are skipped. A hunk before a
`+++` header, a malformed hunk header, a line that does not fit the hunk's
counts and a diff that ends inside a hunk are errors naming the line.

## `opcov impact`

```sh
git diff -U0 "$BASELINE_COMMIT" | opcov impact --report baseline.json --diff -
opcov impact --report baseline.json --diff branch.diff --format json
vendor/bin/phpunit --filter "$(opcov impact --report baseline.json --diff branch.diff --format filter)"
```

`impact` answers two questions from a baseline report, without running a
test: what coverage the functions a change touches had, and which tests must
run to measure them again. The baseline is a report of the commit the diff
starts from, typically the last run on `main`; the diff goes from that commit
to the working tree.

| Option | Meaning |
|---|---|
| `--report <REPORT>` | The baseline report. |
| `--diff <DIFF>` | A unified diff from the baseline's commit to the working tree, or `-` for standard input. Any context size works; `git diff -U0` is smallest. |
| `--strip <N>` | Leading path components to remove from diff paths, as for `gate` (default 1). |
| `--base <DIR>` | The directory changed paths are relative to, as for `gate`. |
| `--ignore <PATH>` | A file or directory, relative to the base, whose changes cannot affect a test, such as `docs` or `README.md`. Repeatable. |
| `--whole-files` | Also select every test that ran a changed file, the selection [`stitch`](#opcov-stitch) needs. |
| `--format <text\|json\|filter>` | Output format (default `text`). `filter` prints a PHPUnit/Pest `--filter` expression for the selection. |

### Why tests can be skipped

A test's run on the changed code can only differ from its run on the
baseline's commit once it executes changed code: until then it runs the same
code with the same inputs. A test that never entered a changed function in the
baseline therefore cannot reach the change, and its coverage of the changed
functions is empty either way. The tests that did enter one are the
selection; running them and gating their report checks the change as a run of
the whole suite would.

### Checking the baseline

The baseline must be of the diff's base, file for file, or the selection is
wrong. `impact` checks it instead of trusting it:

- For every changed file, it rebuilds the base version from the working tree
  file and the diff (the diff holds the removed lines) and compares its
  SHA-256 with the baseline's. A context or added line that differs from the
  working tree is an error naming the line.
- Every other file of the baseline must still have its recorded SHA-256 on
  disk.

A mismatch exits 2 and lists the files; diff against the commit the baseline
was built from.

### What a change selects

| Change | Selection |
|---|---|
| Function bodies of a measured file, with nothing else changed outside them | the tests that hit a line, outcome or loop of each changed function in the baseline; functions are chosen from the base version by the rules of [`gate`](#which-functions-are-checked) |
| Only comments and whitespace outside function bodies | nothing |
| Any other change outside function bodies of a measured file: constants, properties, attributes, imports, doc comments, an added, removed or renamed method, top-level code | unbounded: coverage cannot tell which tests read a constant or reach a new override |
| A deleted or renamed measured file | every test that hit the file |
| A changed function or a deleted or renamed file that a data provider or class setup ran ([buckets](report-schema.md#tests)) | the test classes of those buckets, whole (`classes`): their tests depend on what the provider or setup computed |
| A changed function or a deleted or renamed file that the bootstrap ran | unbounded: every test may depend on what the bootstrap set up |
| A changed function or a deleted or renamed file that ran between tests (the `between_tests` bucket) | unbounded: the test that left it to run, for example by creating the object a destructor belongs to, is unknown |
| A file whose every class is the class of a baseline test, with no other functions | those test classes, whole (`classes`) |
| A new file | its classes, whole, so new test classes run; unchanged code cannot reach a file that did not exist |
| A changed `.php` file below the collect paths that no baseline test loaded | nothing: no test reached it |
| Anything else: test helpers and base classes outside the collect paths, other files, binary files, files outside the report's root | unbounded, unless `--ignore` covers them |

Doc comments count as declarations because PHP code can read them through
reflection. A test class is recognised by name: the part of a test id before
`::`.

### Output

The text output lists every changed file with its effect. A changed function
shows its base lines, its baseline coverage (covered executable lines and
branch outcomes that count toward verdicts) and the tests that reached it. The
last line is the verdict: `impact: run N test(s) and M test class(es)`, or
`impact: run every test, ...` with exit code 1.

`--format json` writes one object: `verdict` (`bounded` or `unbounded`),
`tests` (the selected baseline tests, without those of selected classes),
`classes` (test classes to run whole) and `changes`, one entry per changed
file with `old`, `new` and an `effect` (`functions`, `whole_file`,
`test_classes`, `new_file`, `never_loaded`, `ignored`, `unbounded`) with its
details. A changed function lists the buckets that ran it as `outside`
(`{"bucket":"providers","class":...}` or `{"bucket":"class_setup","class":...}`),
left out when empty; their classes are part of `classes`. With
`--whole-files`, a change whose file is in the baseline also has `file_tests`,
the tests that ran the file, and they are part of `tests`; the classes of the
buckets that ran it (`file_outside`) are part of `classes`.

`--format filter` prints a regular expression for PHPUnit's and Pest's
`--filter`, one alternative per class: the selected methods with every data
set, and whole classes. It prints nothing when no test needs to run (exit 0),
and for an unbounded change it prints nothing, writes the text output to
standard error and exits 1. Tests whose ids are not `Class::method` (`.phpt`
tests) cannot be selected by `--filter`; when the selection holds one, the
filter format exits 1 as well.

## `opcov stitch`

```sh
git diff -U0 "$BASELINE_COMMIT" > branch.diff
vendor/bin/opcov-phpunit vendor/bin/phpunit --filter "$(opcov impact --report baseline.json --diff branch.diff --whole-files --format filter)"
opcov stitch --baseline baseline.json --partial build/opcov.json --diff branch.diff -o branch.json
```

`stitch` writes the report a run of every test on the working tree would
write, from the baseline and a run of only the tests `impact --whole-files`
selects. The result serves everything a full report does: `convert`, coverage
totals, `gate`, and the baseline of the next change.

| Option | Meaning |
|---|---|
| `--baseline <REPORT>` | The baseline report: a run of every test on the commit the diff starts from. |
| `--partial <REPORT>` | The working tree's run of the selected tests. |
| `--diff <DIFF>`, `--strip <N>`, `--base <DIR>`, `--ignore <PATH>` | As for [`impact`](#opcov-impact). |
| `-o, --output <OUT>` | The stitched report to write. |

### Why the result is exact

A test that is not rerun never entered a changed function, so on the branch
it runs what it ran on the base ([Why tests can be skipped](#why-tests-can-be-skipped)):
its baseline hits are its branch hits. In unchanged files they sit at the same
lines, outcomes and loops; in a changed file they do not, since lines, spans
and outcome ids move. `--whole-files` therefore also selects every test that
ran a changed file, so no test that stays in the baseline has a hit in one.

The stitched report holds:

- **The test table:** the baseline's tests that were not rerun, and the partial
  run's tests. Rerun tests and the tests of selected classes leave the
  baseline, so a test the branch removed is gone.
- **The buckets:** the partial run's, and the baseline's data-provider and
  class-setup buckets of classes none of whose tests reran. Such a bucket ran
  no changed function and no changed file, or `impact` would have selected its
  class, so it runs on the branch as on the base. The partial run always runs
  the bootstrap, so its `bootstrap` bucket replaces the baseline's. The
  baseline's `between_tests` bucket is dropped as well: no changed function
  ran between tests, or `impact` would have been unbounded, and what ran
  between the rerun tests is in the partial run's.
- **Changed and new files:** the partial run's entry. A changed file that no
  rerun test loaded has no entry.
- **Unchanged files:** the baseline's entry without the rerun tests' hits,
  united with the partial run's entry. An unchanged file keeps its entry when
  only rerun tests loaded it and they no longer do; it then shows as
  uncovered.

### What it refuses

`stitch` evaluates the change like `impact --whole-files`, including the
baseline checks, and refuses rather than guesses:

- **A change the baseline cannot bound** (exit 1). Only a run of every test
  measures it.
- **A selected test missing from the partial report** (exit 1). The partial
  run was not the selection's run.
- **A baseline test with a hit in a changed file that is not rerun** (exit 1).
- **An unchanged file with another SHA-256 in the partial report** (exit 1).
- **Headers that differ** (exit 1): generator, settings or paths.
- **A baseline that is not of the diff's base** (exit 2).
- **A partial report whose files differ from the working tree** (exit 2).

Selected test classes are not checked against the partial report, since a
class the branch deleted has no tests to run. The partial report must
therefore be the run of the selection's filter, or a superset of it: extra
tests in the partial report replace their baseline data too.

The result assumes tests do not depend on what earlier tests left behind. A
test that only ran code memoised by an earlier rerun test, or that loaded a
file first, keeps the baseline's attribution of that code.

## `opcov consumers`

```sh
git diff -U0 origin/main... | opcov consumers --diff - --depth 2 --path app
opcov consumers --target 'method App\Actions\Publish::handle' --path app
opcov consumers --diff branch.diff --depth 2 --path app --format files | opcov gate --report build/opcov.json --files @-
```

`consumers` finds the code that uses changed members of a PHP project, so the
code that calls a change can be checked along with it. It analyses the project
in process, without running PHP.

| Option | Meaning |
|---|---|
| `--root <DIR>` | The project root: the directory with `composer.json` and `vendor/` (default: the current directory). |
| `--target <TARGET>` | A member to find the uses of (repeatable): `method Class::name`, `constant Class::NAME` (enum cases too), `property Class::name`, `function name` or `global-constant NAME`. |
| `--request <FILE>` | A JSON request, or `-` for standard input (see below). |
| `--path <PATH>` | Search only this directory or file, relative to the root (repeatable). The default is every source the root `composer.json` autoloads. |
| `--no-serve` | Search in this process even when `opcov serve` runs for the project. |
| `--diff <DIFF>` | A unified diff of the change, relative to the root (`git diff -U0`), or `-` for standard input. The members it changes are targets. |
| `--strip <N>` | Leading path components to remove from diff paths (default 1, which removes git's `a/` and `b/`). |
| `--depth <N>` | Call-graph levels to follow (default 1). At depth 2, the code that uses the typed consumers is found too. |
| `--format <text\|json\|files>` | Output format (default `text`). `files` prints one `path:first-last` per typed consumer, for `opcov gate --files @-`. |
| `--tests` | Also index and search the `autoload-dev` sources, so the tests that use the targets are consumers. `opcov serve` keeps a second index for these searches, built on the first one. |
| `--routes <JSON>` | Laravel's route table, as `php artisan route:list --json -vv` writes it. Each changed member and consumer a route runs lists that route under `routes`, as `graph --routes` lists it in `entries`. |

### Which code is indexed

The project's own sources are the paths in the `autoload` section of the root
`composer.json`. Vendor code is indexed only where those sources reach it:
`consumers` follows every class the code and its docblocks name through
Composer's generated autoload maps (`vendor/composer/autoload_*.php`), so a
large `vendor/` costs only the parts the application uses. Run
`composer install` (or `composer dump-autoload`) first; without the maps
`consumers` cannot run.

When `bootstrap/app.php` exists, opcov also indexes the files Laravel loads
outside the autoloader: `bootstrap/app.php`, the provider list
(`bootstrap/providers.php`, or `.laravel/providers.php`) when
`Application::configure()` keeps it, every PHP file under the config
directory, and every file the application loads from there or from any
source: `require`/`include`, `withRouting(web:, api:, commands:, channels:)`,
`withBroadcasting`, `withCommands`, `Route::group(…, $file)` and
`->group($file)`, `loadRoutesFrom`, and `foreach (glob(…) as $f) require $f`.
Paths are evaluated from literals, `__DIR__`, `dirname`, the `*_path()`
helpers, `$app->basePath()`, class constants, static methods that return a
path, and method parameters filled by a static call; `configure(basePath:)`
and `useConfigPath()` move the paths. A file reached only through a path opcov
cannot evaluate is listed under `untyped` with the line that loads it. Uses in
scripts are consumers like any others, with `member` null for code outside a
function. Config files make their `::class` references visible; which config
keys are calls is not modelled.

### The caches

A search in process keeps two files in `<root>/.opcov/`, and the next search
starts from them. Add `.opcov/` to `.gitignore`.

`index-go.cache` holds what opcov read from each file. The next search parses
only the files that changed: a project file is reused while its content is the
same, a vendor file while its size, inode and timestamps are the same.
It also holds the compiled Blade templates. A template is compiled again when
its text changed, or a setting, component class or view its compilation looked
up.

`results-go.cache` holds what each project file uses. When nothing changed, the
next search analyses no file. After an edit it analyses the changed files and
those the edit can affect. The results are dropped as a whole when something
else they depend on changed: a vendor file, a Composer or framework file opcov
read, a directory listing, whether some file exists, or an environment
variable. An edit that adds or removes a class other files refer to, or changes
what the framework registers, can also drop them. The first search writes the file, except when a
file outside the project sources changed in the two seconds before it.

A cache written by another opcov build is ignored, and a corrupt one is rebuilt
with a note on standard error; either way the results are the same as without a
cache. Both files are written to a temporary file and renamed into place, so
concurrent searches never read a partial one. `opcov graph` uses both files
like a search, and `opcov serve` reads them when it starts. With `--tests`
neither is written.

### What a use is

- **A member use is matched by the receiver's type.** `$report->render()`
  reaches `Report::render`. A same-named method of an unrelated class does
  not, and neither does an override in a subclass.
- **Interface dispatch can be possible:** when the receiver is an interface
  or abstract class with more than one implementation of the method and
  nothing determines which one runs, the use is `possible` (`dispatched` in
  JSON); it is searched further and gated like a typed use. After
  `$o->setX(new Foo)` (or `app(Foo::class)`, a delegating setter, or
  `$o->prop = …`) in the same function, `$o->getX()->m()`, `$o->prop->m()`
  and a method of `$o` calling `$this->prop->m()` reach `m` only on `Foo`,
  until `$o` is reassigned, passed on, stored, captured or referenced, a
  method that may write the property is called, or a branch, loop or `try`
  that sets it ends. A constructor parameter the container fills takes its
  contextual or unconditional binding, and so does a property assigned only
  from it, unless the class is constructed explicitly.
- **A strategy configured in the constructor holds in every method:** after
  `$this->ctx->setStrategy(...)` in the constructor, calls through
  `$this->ctx` in any method of the class and its subclasses see that
  strategy when `ctx` is a promoted readonly property nothing writes again
  (the conditions of the exact class below), the container builds its object
  fresh for this class (no binding, alias, contextual binding or
  `#[Singleton]`/`#[Scoped]` for its class, and the class is never
  constructed explicitly), no other method writes the strategy or passes
  `$this->ctx` on, and no code reads `->ctx` from an object that may be this
  class except to call a method that cannot write it or to iterate it.
- **Supertypes match:** a call through a supertype or interface the target
  implements matches, since dispatch can land on the target. That holds for
  an object receiver and for `static::` and `new static`, which dispatch
  late.
- **A class-qualified use binds early:** `Foo::run()`, `self::run()`,
  `parent::run()`, `new Foo`, `self::LIMIT` and `Foo::$cache` reach only the
  member that looking it up from that class finds, never an override in a
  subclass. A call forwarded by a facade or a model still reaches the
  forwarded class's subclasses.
- **`$this` is the class the code runs in,** also where the analyzer records
  no type for it, as in a property read `$this->client`.
- **Unknown receivers match by name:** a receiver whose type is unknown
  (`mixed`, `object`) matches. When only part of its type is unknown
  (`Account|iterable`), the known part matches by type and the rest by name.
  A missed use is worse than an extra one, but a use matched by name is no
  proof: its consumer is reported `by name`, is not searched further, and is
  not gated (see [Changed members and depth](#changed-members-and-depth)).
- **A private member is used only from its class:** a private method,
  property or constant matches only code in the class that declares it, and
  for a trait's private member the trait and the classes that use it. The
  framework never calls a private method, so it is no event or model
  listener, queued job or command entry point.
- **Rebound closures run as their bound class:** a macro (`Macroable::macro`,
  a static Eloquent `Builder::macro`) or a closure returned by a mixin method
  runs as the macroable class, a manager `extend` driver as the manager, an
  `Artisan::command` closure as `ClosureCommand`, `Blade::directive(…, true)`
  as the Blade compiler, `buildTemporaryUrlsUsing` as the filesystem adapter,
  a factory `state` closure with the factory as `$this`, and `Closure::bind`,
  `bindTo` and `call` as the object and scope they are given; `self::` names
  the scope and `static::` the bound object's class. Pest's `test`, `it`,
  `beforeEach` and `afterEach` closures run as Pest's generated subclass of
  the file's TestCase (its private members are not visible), and
  `beforeAll`/`afterAll` with that scope and no `$this`. When a binding
  cannot be decided, the closure's member uses stay reachable by name.
  Registrations made inside a plain function count like those in a method.
- **An untyped macro parameter is what the macro's calls pass:** in a
  closure registered with `macro('name', function ($data) { … })`, a
  parameter with no native or docblock type, not by reference or variadic,
  that the closure never reassigns (no assignment, `++`/`--`, `&`, `foreach`
  target, `catch`, `global`, `static`, `unset`, by-reference argument,
  `use (&$data)`, variable variable, `extract`, `parse_str`, `compact` or
  `get_defined_vars`) is used as an
  object of the classes the positional argument has at every call naming
  the macro, on any receiver. A member use on it then reaches only what both
  the analyzer's type there (narrowed by `instanceof`, `match (true)`) and
  some passed class allow, so `$data instanceof JsonResource ?
  $data->toArray() : …` reaches the collections the callers pass and not
  every resource. The parameter keeps its analyzed type when no call names
  the macro, a call passes no positional argument there (a spread, a named
  argument, a default) or one of unknown type, or the name also appears as
  a string or a first-class callable, since the macro may then be called
  where opcov cannot see.
- **A protected member is used only from inside its hierarchy:** the class
  that first declares it (for a method or property, the topmost ancestor
  declaring it non-private), that class's ancestors and descendants, and the
  classes using a trait that declares it. A read or call outside that
  hierarchy is never a use, not even by name on a receiver of unknown type;
  inside it, an unknown receiver is still a by-name use. A property Laravel
  reads when it constructs an Artisan command (`$signature`, `$name`,
  `$description`, `$help`, `$hidden`, `$aliases`, and
  `$isolated`/`$isolatedExitCode` on an `Isolatable` command) is used
  wherever that command, or a subclass inheriting it, runs.
- **Traits are analysed per using class.** A use the using class decides
  (`(new static())->handle()` in a trait) is reported as
  `<target> via <class>`; any other use belongs to the trait. `parent::` in
  a trait is the parent of each using class. A member the trait calls on
  `$this`, `self::` or `static::` but only its using classes declare
  (`$this->columns()`) has the type those classes declare for it.
- **An untyped property has the types written to it** when every write is
  visible: a private property is written only by its class and the traits
  it uses, a protected one also by its subclasses. When each write assigns a
  typed parameter, `new Foo` or `null`, the property is the union of those
  types and `null`. Any other write (an untyped value, `.=`, `[] =`, a
  reference, a dynamic `$this->$name =`, or passing it to a by-reference
  parameter) leaves it untyped.
- **A first-class callable is the call it names:** `$order->total(...)`,
  `Order::find(...)` and `helper(...)` match as `$order->total()`,
  `Order::find()` and `helper()` do.
- **A callable value is a use where it is taken as a callable.** The value
  is in a callable position when:
  - it is passed to a parameter whose declared or documented type accepts a
    callable (`callable`, `Closure`, `callable-string`, `callable-array`,
    `callable-object`, `array{class-string, string}`, or a template
    bounded by one of them), or to a parameter the function asserts is
    callable when it returns true (`is_callable`). That covers PHP's
    built-ins (`array_map`, `usort`, `call_user_func`,
    `Closure::fromCallable`) and Laravel's docblocks
    (`Route::get(string $uri, array|string|callable|null $action)`,
    `Gate::define`, `Container::call`, `Event::listen`). A facade call
    reads both the facade's `@method` and the class it forwards to, a
    method a class does not declare is looked up in its `@mixin` classes,
    and `$this` in a trait is each class that uses it;
  - it is returned from a function, method, closure or arrow function whose
    return type accepts a callable;
  - it is assigned to a property, or is a property's default, whose type
    accepts a callable;
  - it is invoked: `$value(…)` or `… |> $value`.

  In that position `[$object, 'm']` matches as `$object->m()`,
  `[Foo::class, 'm']`, `[self::class, 'm']` and `[static::class, 'm']` as
  `Foo::m()`, `self::m()` and `static::m()`, `'Foo::m'` as `Foo::m()`,
  `'Foo@m'` (Laravel's form) as a call of `m` on a `Foo` instance,
  `'name'` as the function `name()`, and an object as its `__invoke`. A
  value that is no literal (`$handler`, `$this->callback`, `new Foo`) is
  read from its type the same way. A parameter, return or property with
  no type at all may take a callable, so a callable there, and one passed
  to a call whose target is unknown, matches by name. Anywhere else (a
  `mixed`, `array` or `string` parameter, `in_array`, a plain array) it is
  no use.
- **A member name the source does not spell matches every member by
  name.** `$service->$name()`, `[$service, $name]` in a callable position,
  `$service->$property`, `Foo::{$constant}` and `Foo::$$property` match
  each method, property or constant of the receiver's type by name, or of
  any class when the receiver's type is unknown too. A name the analyzer
  narrows to literal strings (`$name = 'save'`) is those members, typed.
- **PHP's implicit calls are uses of the magic methods they call,** matched
  through the value's type like any receiver:
  - `__toString` where an object becomes a string: `(string)`, `echo`,
    `print`, interpolation in a string or heredoc, `.` and `.=`;
  - `jsonSerialize` for an object passed to `json_encode`, also inside an
    array;
  - `__invoke` where an object is invoked or taken as a callable (above);
  - `__get`, `__set`, `__isset` and `__unset` for a read, a write, an
    `isset()` and an `unset()` of an instance property the class does not
    declare or that the calling code may not access; `empty()` and `??`
    call `__isset` then `__get`, `??=` and `++` also `__set`;
  - `__call` and `__callStatic` for a call of a method the class does not
    declare (a `@method` tag or a method Laravel declares to the analyzer
    is no declaration) or that the calling code may not access. A
    `self::`, `static::` or `parent::` call, or a call on a class `$this`
    is an instance of, from code with `$this` goes to `__call`.

  An implicit call on a value of unknown type matches by name, as a call
  on an unknown receiver does.
- **Code the framework calls is used where it is triggered.** `consumers`
  reads the hooks from the code itself:
  - a queued job's `handle` and `failed` where the job is created or
    dispatched;
  - an event listener where its event is created or dispatched. Listeners
    are read from what Laravel registers: the arrays `subscribe()` returns
    and the `listen()` calls it makes (method names, lists, `[Class, 'm']`,
    `'Class@m'`, closures, first-class callables, and maps built in loops,
    branches, `array_merge`, spreads and class constants) for subscribers in
    an `EventServiceProvider`'s `$subscribe` or passed to
    `Event::subscribe()`; the `$listen` array; `Event::listen()` and
    `listen()` on the dispatcher anywhere, where a closure listens to its
    first parameter's types; and event discovery as `bootstrap/app.php`
    (`withEvents`) and the providers (`shouldDiscoverEvents`,
    `discoverEventsWithin`) configure it, where each public `handle*` or
    `__invoke` method listens to its first parameter's classes. A class
    event is heard for that class or an interface it implements; a string
    event where it is dispatched by name; a wildcard on every event it
    matches; `eloquent.<event>: <Model>` on the calls that fire that model
    event. A public method `subscribe()` does not map is no listener. A
    registration whose event or listener the source does not decide makes
    the listener a `by name` consumer;
  - a model event handler by the calls that fire the event. That covers an
    observer registered with `Model::observe()` or `#[ObservedBy]`, a
    `static::<event>()` closure registered in a model's or trait's method,
    and a subscriber of an event in `$dispatchesEvents`. A trait as the
    model stands for every class that uses it;
  - a console command's `handle` where it is run by its name or class. The
    name comes from `#[AsCommand]`, `$signature` or `$name`.

### Laravel

Laravel resolves much of its API at runtime. `consumers` declares the facts it
needs to the analyzer, so chains keep their types instead of becoming `mixed`:

- **Model builders:** a model's builder is read the way Laravel picks it: a
  `newEloquentBuilder()` override's return type, `#[UseEloquentBuilder]` (on
  the class, its traits or a parent), `protected static string $builder`,
  `@use HasBuilder<B>`, or else `Builder<Model>`. Static calls on the model forward to that
  builder and to the query builder, and `query()` returns it. A forwarded
  method's parameters are bound to the model too, so the closure in
  `Post::chunk(100, function ($posts) {…})` gets a collection of `Post`.
- **Scopes:** `scopeX` and `#[Scope]` methods become builder methods, and a
  call by the scope's public name (`Post::published()`,
  `Post::query()->published()`, `$post->published()`,
  `$post->comments()->published()`) is a consumer of the scope method,
  including scopes in traits the model uses, wherever Laravel would really
  dispatch to it: a real method of that name on the model, builder or
  relation, a `Model::__call` pass-through (`increment*`), a relation
  resolver, or a builder or relation macro or mixin registered with that
  name takes the call first, and a registration whose name cannot be read
  makes the edge `by name`. A private scope has no consumers, because Laravel
  cannot call it. A job dispatched through the Bus (`Job::dispatch()`) is not
  an event dispatch.
- **Dynamic wheres:** `where{Column}()` returns the builder.
- **Model collections:** a model's collection is read from a `newCollection()`
  override, `#[CollectedBy]`, `protected static string $collectionClass` or
  `@use HasCollection<C>`, and types to-many relation properties,
  `Model::all()` and every builder or relation call that returns the Eloquent
  collection.
- **Attribute reads:** `$model->attribute` carries the type Laravel returns, in
  Laravel's precedence: a declared property or `@property` docblock, then a
  `getXAttribute` accessor (its declared return type), then an
  `x(): Attribute` accessor (typed from an `Attribute<TGet, TSet>` return
  docblock), then the `$casts` cast, then `created_at`/`updated_at` as the
  model's `asDateTime` type while timestamps are on. Casts cover the date
  casts (`immutable_*` through `toImmutable()`), the scalar casts,
  `collection`, `encrypted:*`, enums, cast classes (the declared return of
  `get`) and `Castable` classes (through `castUsing`). An attribute whose type
  cannot be read (`array`/`json`/`object` casts, inbound-only casts, an
  accessor without a declared type, or a model whose casts come from a
  `casts()` method) stays untyped and matches by name.
- **Relations:** a relation method with a generic `@return` (`HasMany<Post, $this>`) gives
  the model a typed property: the related model, or a collection of it.
- **Relation chains:** calls on a relation reach the related model's builder.
- **Container bindings:** one binding table is built from every way the
  application binds: `bind`, `singleton`, `scoped`, `instance` and their `*If`
  forms (called on the container or the `App` facade, never on other objects
  such as `Route::bind`), a closure bound by its return type, a provider's
  `$bindings` and `$singletons`, `withBindings`/`withSingletons`/
  `withScopedSingletons` in `bootstrap/app.php`, `#[Bind]`/`#[BindWhen]` on a
  class, `alias()`, `tag()`, `extend()` and the aliases Laravel registers in
  `Application::registerCoreContainerAliases` (`'cache'` is a `CacheManager`).
  A closure binds the union of what it returns, or its declared return type.
  Closures the container calls get their untyped parameters typed: a binding's
  concrete closure receives the container, an `extend()` closure the service it
  extends, and `resolving()`/`afterResolving()` callbacks the resolved object.
- **Container resolution:** `app('key')`, `resolve()`, `make()`, `makeWith()`,
  `get()`, `App::make()`, `$app['key']` and `$app->key` return what the key is
  bound to, and `tagged()` what its tagged bindings resolve to. A class name
  narrows to its concrete only when it is bound once and unconditionally (not
  in a branch, closure or loop, not by a `*If` form, not by an
  environment-specific `#[Bind]`); otherwise it keeps the class. A key whose
  binding cannot be typed stays untyped and matches by name. The key may be held
  in a private static property (`app(self::$repo)`) that keeps its string or
  `::class` default: nothing opcov reads may write it or lend it by reference,
  including a trait, a closure bound to the class and reflection, and no subclass
  may redeclare it. Any other static property leaves the key unknown.
- **Injected parameters:** `when(A::class)->needs(B::class)->give(…)`,
  `when([A::class, B::class])`, a builder kept in a local variable, and
  `giveTagged()` type the parameter of A's constructor, including readonly
  promoted properties A inherits. `#[Give]`, `#[Tag]` and any other contextual
  attribute (`#[DB]`, an application's own) type it by what the attribute
  resolves to, when that is narrower than the declared type. `giveConfig`,
  `#[Config]` and other runtime values keep the declared type.
- **Facades:** a facade resolves to what its accessor is bound to, forwarding
  to each class when that is a union, and a real-time facade `Facades\App\X`
  to `App\X`.
- **Aliases:** the root aliases in `config/app.php` (`Artisan`, `DB`, …)
  resolve to their classes.

- **Service providers:** bindings, listeners and registrations are read from
  the providers Laravel registers, computed as Laravel does: the framework's
  base providers, the providers the application builder registers,
  `config/app.php` `providers` (including `ServiceProvider::defaultProviders()`
  with `merge()`/`replace()`/`except()`, or the framework's configuration when
  the key is absent), `withProviders()`, `bootstrap/providers.php`, providers
  discovered from installed packages (`extra.laravel.providers`, honouring
  `dont-discover`), and providers registered from other providers' `register()`
  and `boot()`, including an `AggregateServiceProvider`'s `$providers`. A
  cached `bootstrap/cache/packages.php` or `bootstrap/cache/config.php` is read
  as Laravel reads it. Deferred providers count as registered, and providers in
  vendor bind like your own. A provider class nothing registers binds nothing,
  and one registered in a branch binds conditionally. Package facade aliases
  (`extra.laravel.aliases`) resolve like configured ones. A static property
  only its default ever sets, such as a package's `static::$abstract`, names
  its container key. A registration opcov cannot evaluate is listed under
  `untyped`.

- **Scripts, continued:** scripts also include migrations
  (`database/migrations/*_*.php`, every `loadMigrationsFrom` path and
  `Migrator::path()` directories), files loaded through
  `File::requireOnce`/`getRequire`, files a loop requires (`foreach` over an
  array, `glob`, `scandir`, `File::files`/`allFiles`, a Symfony `Finder`;
  `array_map`/`array_walk`/`collect()->each` callbacks), files passed to a
  method that loads its parameter (followed from every static,
  `self`/`static`/`parent` and `$this` call, through inherited methods), and
  the files registered providers load, packages included. A registered
  provider's loads include those in its parent classes, except a method the
  provider overrides without calling `parent::`. A load opcov cannot evaluate,
  including a call whose path argument it cannot evaluate, is listed under its
  own `unresolved` heading and key (also per side in `graph`), not under
  `untyped`. Without `basePath:`, the base path is `APP_BASE_PATH` from opcov's
  environment, else the Composer root, as Laravel infers it. `opcov serve`
  watches each script's directory, the config directory and `bootstrap/`, and
  rebuilds on `composer.json` or `vendor/composer/installed.json` changes.

- **Implicit PHP calls are uses:** `$x[k]` and `isset`/`unset`/`??` on it
  reach the `ArrayAccess` methods; `foreach`, `yield from`, spread and
  `iterator_*` reach `getIterator` or the `Iterator` methods; `count()` reaches
  `Countable::count`; `clone`, `new`, `serialize`/`unserialize`, `var_export`
  and `var_dump`/`print_r` reach `__clone`, `__destruct`,
  `__serialize`/`__sleep`, `__unserialize`/`__wakeup`, `__set_state` and
  `__debugInfo`; outside `strict_types=1` an object given to a `string`
  parameter, return or property reaches `__toString`; `'self::m'` and
  `'parent::m'` strings and callable parameter defaults are callables.
- **Laravel's class-string handlers are uses:** a route action,
  `Container::call`, `Schedule::call` and `Gate::define` reach `__invoke`;
  validator extensions `validate`, replacers `replace`, view composers
  `compose`, creators `create`, route binders `bind`; pipes and
  `Bus::pipeThrough` the `via()` method (`handle`), falling back to
  `__invoke`; `Bus::map` handlers `handle`.
- **Responses serialize their data:** `response()->json`, `JsonResponse`,
  `response()`/`Response` content and values returned from routes reach
  `toJson`, `jsonSerialize`, `toArray`, `render` or `__toString` in Laravel's
  order; a model's `toJson` reaches its `toArray`, and a collection serializes
  its items.

- **Evaluated registrations:** listeners set in `$listen`/`$subscribe` by
  `register()` or the constructor count, while writes in `boot()` do not,
  because Laravel reads both before `boot()` runs. When
  `bootstrap/cache/events.php` exists, each provider's cached map replaces
  `$listen` and discovery. A `DiscoverEvents::guessClassNamesUsing()` callback
  makes discovered listeners `by name`. Contextual bindings
  (`when()->needs()->give()`) are followed when the builder is passed to or
  returned from another method.

- **Queued jobs:** `new Job`, `Job::dispatch()` and `Schedule::job(Job::class)`
  reach `handle` (or `__invoke` without one), `failed`, `middleware()` and the
  `handle` of each middleware it returns or `through()` passes, `displayName`,
  `tries`, `backoff`, `retryUntil`, `queue`, `messageGroup`,
  `deduplicationId`, `debounceId`, `debounceVia`; `uniqueId`/`uniqueFor`/
  `uniqueVia` on `ShouldBeUnique` jobs; `prepareForDispatch` on
  `PreparesForDispatch` jobs; `tags` when Telescope is installed. Only classes
  the Bus dispatches are jobs: queued mailables, notifications, broadcasts and
  listeners run through their own wrappers.
- **Queued listeners** (`ShouldQueue`): the events they hear reach
  `shouldQueue`, `viaConnection`, `viaQueue`, `withDelay`, `backoff`,
  `retryUntil`, `tries`, `messageGroup`, `deduplicator`, `deduplicationId`,
  `middleware`, `debounceId`, `debounceVia`, `failed`, and the unique-lock
  hooks on `ShouldBeUnique` listeners.
- **Commands:** a command's name or class (`Artisan::call`,
  `Schedule::command`, `$this->call`, `$this->artisan()` in tests) reaches
  `handle` (or `__invoke`), `isHidden`, `initialize`, `interact`, the
  `Isolatable` hooks and the `PromptsForMissingInput` hooks.

- **Request lifecycle:** a parameter the container resolves (a controller
  action or constructor, a command or job `handle`, a route closure, a
  `Container::call` closure, or `app()`/`resolve()`/`make()`) reaches the form
  request's hooks (`authorize`, `rules`, `prepareForValidation`, `messages`,
  `attributes`, `withValidator`, `after`, `passedValidation`,
  `failedValidation`, …) and `validateResolved`. A controller method is a
  route action when the route scripts or `--routes` register it, whether or
  not the controller extends `Illuminate\Routing\Controller`; any other
  public method resolves it by name. Constructing a rule object reaches
  `validate`, `__invoke`, `passes`, `message`, `setData` and `setValidator`,
  and a rule string reaches the callable `Validator::extend`,
  `extendImplicit`, `extendDependent` or `replacer` registered for it.
  `throw`, `throw_if` and `throw_unless` reach the exception's `report`,
  `context` and `render` and the application handler's report and render
  methods; `report()` reaches only the reporting ones; `abort()` reaches the
  handler. A `Responsable` returned from a route or passed to `abort()`
  reaches `toResponse`. Creating a resource (`new`, `make`, `collection`,
  `toResource`, `toResourceCollection`, with or without a class) reaches
  `toArray`, `with`, `withResponse` and the other rendering hooks, and a
  resource collection reaches the `toArray` of the resource it collects.

- **Mail, notifications and broadcasts:** a mailable's `build`, `envelope`,
  `content`, `attachments`, `headers` and queue hooks run where it is created;
  a notification's `via`, `shouldSend`, `toMail`, `toDatabase`, `toArray`,
  `toBroadcast` and other hooks where it is created, any other public
  `to{Channel}` method `by name`; a notifiable's
  `routeNotificationFor{Channel}`, `receivesBroadcastNotificationsOn` and
  `preferredLocale` where it is notified. A `ShouldBroadcast` event's
  `broadcastOn`, `broadcastAs`, `broadcastWith`, `broadcastWhen` and queue
  hooks run where it is created or dispatched, and
  `broadcast($event)->toOthers()`/`->via()` reach its
  `dontBroadcastToCurrentUser`/`broadcastVia`; a `BroadcastsEvents` model's
  hooks run with the model events that broadcast; a channel class's `join`
  where `Broadcast::channel()` registers it.

- **Gate and policies:** an ability checked with a literal ability
  (`Gate::allows`/`denies`/`check`/`any`/`none`/`authorize`/`inspect`/`raw`,
  `$user->can`/`canAny`/`cannot`, `$this->authorize()` with the ability
  guessed through `resourceAbilityMap`, `authorizeResource`, `Route::can`,
  `can:` middleware on routes or controllers, `@can` in compiled Blade)
  reaches the policy method of the subject's class (an explicit mapping,
  `#[UsePolicy]`, the `Policies` naming convention, a mapped parent class),
  else the `Gate::define`/`Gate::resource` callback, plus the policy's
  `before` and every `Gate::before`/`after` callback. An ability or subject
  the source does not decide makes it `by name`; on an object of unknown type
  only a method the gate alone has, or a literal ability, makes a call a
  check.

- **Route table without `--routes`:** routes are read from the scripts the
  application loads (route files, `withRouting` files and closures, provider
  routes), with groups, prefixes, names, resources and controller groups, and
  middleware aliases and groups resolved from `withMiddleware` or a legacy HTTP
  kernel as Laravel resolves them. With `--routes`, that table replaces the
  scripts' routes for every feature that reads it.
- **Test-side edges:** with tests indexed, a test's HTTP call (`get`,
  `getJson`, `post`, `json`, `call`, …, and Pest's `Pest\Laravel` functions)
  uses the action, controller constructor and middleware of the route it
  requests, by `route()` name, `action()` or URI; a URI opcov cannot evaluate
  reaches every route by name. Pest closures are bound to the TestCase
  `tests/Pest.php` or the file names. A Mockery, facade or PHPUnit expectation
  (`shouldReceive('m')`, `expects`, `allows`, `spy`, `partialMock`,
  `createMock(C::class)->method('m')`, `onlyMethods`) uses `m` of the mocked
  class or of the facade's bound class. Fake assertions only name classes and
  reach nothing.

- **Packages:** spatie/laravel-data and laravel/mcp are modelled when
  installed. `X::from`, `optional`, `validateAndCreate`, `collect`, `factory`
  and container injection of a Data class reach the magic `from*`/`collect*`
  creator the payload's type selects, and `pipeline`, `normalizers`,
  `prepareForPipeline`, the constructor and `#[WithCast]` and `config/data.php`
  casts when no creator surely takes the payload. These creators are static:
  an instance call such as `$query->from('table')` reaches none of them,
  whatever the receiver's type. Validation hooks are certain
  for requests, `validate` and `validateAndCreate`, and by name otherwise.
  Transforming or returning Data reaches `with`, the `include`/`exclude` hooks
  and transformers. `Mcp::web` and `Mcp::local` reach the server's
  `boot`/`handle` and the hooks of every tool, resource and prompt it lists,
  including those its constructor and `boot` add, and are graph entry points
  (`mcp_server`).

- **Implicit Eloquent calls:** reading, writing or filling an attribute
  (`$m->x`, `fill`/`create`/`update`/`firstOrCreate` keys, `setAttribute`)
  reaches `getXAttribute`, `setXAttribute`, `x(): Attribute` and the
  attribute's cast class (`get`/`set`/`castUsing`); serialising a model or
  collection reaches `$appends` accessors and `toArray` overrides. A relation
  property read and every relation string (`with`, `load*`, `has`,
  `whereHas`, `withCount`, `with*`, nested `a.b`, closures, `:columns`,
  `as alias`, `loadMorph` maps, `whereBelongsTo`, factory `has`/`for`)
  calls the relation on the model at each step, with relations typed from
  their body when they declare no generics. `#[ScopedBy]` and
  `addGlobalScope` scopes apply on executing queries and relation fetches;
  `boot*`, `booted`, `#[Boot]` and `initialize*` run where the model is
  instantiated or fetched; `retrieved`, external `Model::creating(fn)`,
  `$touches` and `EventServiceProvider::$observers` fire model hooks;
  `X::factory()` is typed and reaches `definition`/`configure`;
  `model:prune` reaches `prunable`/`pruning`. A `casts()` method is evaluated
  and merged over `$casts`, and an `Attribute` getter closure types its
  attribute. A file is searched for a model's implicit calls only when it
  references a class that can reach the model.

- **Blade templates and Livewire components are searched:** every
  `.blade.php` under the view paths (`config/view.php`, `loadViewsFrom`,
  `View::addNamespace`/`addLocation`, anonymous component paths, Livewire
  component locations and namespaces) is compiled as Laravel and Livewire
  compile it, and uses inside it are reported at the template's path and
  line. Variables are typed from what the views that render the template pass
  (`view('x', [...])`), from component public properties, and from `$this` in
  Livewire views; other variables match by name. `<x-component>` reaches the
  component's constructor and `render`; Livewire tags and `wire:` directives
  reach the component's lifecycle hooks, actions and `updating*`/`updated*`
  hooks; `#[On]` listeners are reached by `dispatch`, `#[Computed]` methods by
  `$this->name`, and view composers and creators by every render of a matching
  view, including through `@extends`, `@include` and components. Directives
  registered with `Blade::directive` and `Blade::if` compile when their
  handler returns a string template.

- **Evaluated values follow statement order:** registrations, bindings,
  casts and listener properties are evaluated flow-sensitively: a
  reassignment replaces, branches join where they meet, loops iterate to a
  fixed point, `return`/`break`/`continue`/`throw`/`exit` end their path,
  writes inside one expression follow PHP's order, and a helper called on
  `$this` sees and returns the caller's property state. Event listeners can
  be functions (`Event::listen(X::class, my_function(...))`), dispatching a
  variable (`event($e)`) reaches the listeners of its type and, by name, its
  subclasses', and observer methods for custom events (`$observables`,
  `addObservableEvents`, `getObservableEvents()`) run where a model method
  fires them. A provider without `listens()` registers nothing.

- **More implicit calls:** inherited constants through `self::{$c}`,
  destructuring patterns at any depth over `ArrayAccess` elements, `serialize`
  and `var_dump`/`dd`/`dump` following into the objects a value holds,
  string coercion of `@method` parameters, middleware given to `through()` on
  a job held in a variable, and resource collections (constructed or typed)
  reaching their items' constructor and array hooks.

- **Class strings through dispatch:** `new $class()` where `$class` comes
  from `$this->m()` takes the `::class` constants every implementation late
  static binding can reach returns (abstract and interface methods, overrides,
  traits); if any of them returns something else, the instantiation stays
  `by name`.

- **Livewire listeners and anonymous classes:** a Livewire component's
  `getListeners()` override is evaluated, `@each` types its item from the
  collection's element type, a mailable's public properties and a
  `MailMessage`'s view data type its view, and registrations inside
  `callAfterResolving`/`afterResolving` callbacks or through injected Blade,
  view and Livewire services count like the facade forms. Members of an
  anonymous class are addressed as `{anonymous-class:<path>:<line>:<column>}`,
  for example `method {anonymous-class:resources/views/components/⚡poll.blade.php:6:1}::vote`.
- **Views as targets:** `view <name>` (for example `view profile`,
  `view shop::cart`) is a target, used wherever the view renders: `view()`,
  `View::make`, `response()->view`, `Route::view`, a mailable's
  `Content(view:)`, `@include`/`@extends`/`@component`, `<x-…>` components and
  the classes whose `render()` returns it. A changed Blade template is itself
  a changed member, so depth 2 continues to the code that renders it. Data
  passed with `->with()`, `@include` (with its parent's variables),
  `Content(with:)`, `Route::view` and component attributes types the
  template; Livewire's `$listeners`, single-file and multi-file components,
  runtime `View::getFinder()`/`app('view')` registrations and a closure
  invoked from a variable are followed.

- **Unknown receivers are no uses:** a call or read on a receiver whose type
  is unknown (`mixed`, `object`, an untyped parameter, an element of a bare
  `Collection`), or whose member name the source does not spell, matches no
  member. It is listed apart under the uses opcov could not type, with the
  reason (`receiver` or `name`), and is never a consumer, searched further or
  gated. A receiver typed `stdClass` (query builder rows) or an `object{...}`
  shape declares no members, so a read on it is no use. A closure parameter
  hinted with a generic class without type arguments (`function (Collection
  $rows)`) takes the type the callable it is passed to promises, such as the
  rows a builder's `chunkById` passes. The text output lists these under
  `uses opcov could not type, so they are no consumers:` and JSON under
  `unresolved_uses` (`path`, `line`, `member`, `target`, `reason`); `graph`
  lists them per side and as the `untyped_uses` risk.

- **The authenticated user:** `Auth::user()`, `auth()->user()`,
  `$request->user()` and a guard's `user()` return the model of the guard's
  Eloquent user provider in `config/auth.php`, or null; a guard named
  literally is that guard's model, and the default guard is any configured
  guard, since the `auth` middleware switches it. A guard whose driver
  Laravel does not build itself, a provider registered with `Auth::provider`,
  or a config value that is not a literal leaves the user untyped.
- **Inferred returns:** a method without a return type, or declared with a
  generic class without type arguments (`: Builder`), returns what its
  `return` statements return (null when it can end without one) when that
  fits; an overridable method returns what any override returns.
- **Model event closures:** a closure given to `created()`, `saving()` and
  the other model event registrars receives the model, so an untyped first
  parameter is that model: `static::created()` in a model or trait, and
  `Client::created()` anywhere.

- **Constructor injection narrows through subclasses and dynamic
  constructions:** a property fed only by constructor parameters (its
  class's, or a subclass's) takes the union of what they receive, a subclass
  passing its parameter to `parent::__construct()` keeps the parent narrowed
  when its parameter fits, and `new $class(…)` counts only for the classes
  the analyzer gives `$class`, or, when it gives none, for each class whose
  constructor the arguments could satisfy. Only `make()` on the container
  counts as a container construction.
- **An unbound class the container injects is exactly that class:** a
  readonly promoted constructor property typed by a concrete class that
  nothing binds, extends or binds contextually, of a class only the container
  builds (no `new`, no `make()` with that parameter, and every subclass
  constructs through a constructor that forwards its own parameter of that
  same class), holds an instance of
  that class itself, so a call on `$this->property` does not reach an
  override in one of its subclasses. That holds only while nothing can write
  the property again: it is not `public(set)`; no method, closure or
  `__clone()` of a class or trait in its class's hierarchy writes it, also
  through an alias of `$this`, another object or a dynamic name; no vendor
  class in the hierarchy may write it (opcov reads no vendor code, so a
  vendor trait, or a vendor parent class when the property is not private,
  counts as writing it); no closure anywhere in the project writes a property
  of that name or uses a dynamic property name on `$this` or as a write
  target, since `Closure::bind()` may run it in the class; no `clone()` with properties (PHP 8.5) names it or builds its
  properties at run time (`clone($o, $properties)`, `clone(...$args)`), and
  no code calls `clone` as a string or `clone(...)`; and nothing calls a
  reflection write that may set it (`setValue()`, `setRawValue()`,
  `newInstanceWithoutConstructor()`, the lazy-object initialisers), also
  through a callable or a string naming it (`'ReflectionProperty::setValue'`
  included). Nor may anything build the object without its constructor:
  `unserialize()` or `igbinary_unserialize()` ends exactness for every class
  unless its `allowed_classes` option lists the classes literally (then for
  those classes and their hierarchy) or is `false`, and a vendor hydrator
  (`deserialize()`, `denormalize()`, `hydrate()`, `instantiate()`) ends it
  for every class, since it may build whatever the types of the properties it
  fills name. A name built at run time may be any of these, so a call whose
  function or method name is not written out (`$name(...)`,
  `$object->$method(...)`, `$object->{'set' . $suffix}(...)`) ends exactness
  for every class, unless the method's receiver is a class whose whole
  hierarchy is project code (`$this` outside a closure, `new Foo`, `Foo::`,
  `self::`, or a parameter natively typed `Foo` that is only ever a receiver),
  since then every method the name may pick is one opcov reads; the same holds
  for a reflection write or hydrator called by its own name. A callable that
  is not a closure, a first-class callable, a literal name or a variable
  holding only closures ends exactness for every class when it is handed to
  `Closure::fromCallable()` or to a parameter of a native or vendor function
  typed `callable` natively or by a docblock naming only callables and
  closures (`call_user_func()`, `array_map()`, `set_error_handler()`,
  `spl_autoload_register()`, `ob_start()` and every other such function the
  PHP stubs declare), as the last argument of `array_udiff()`,
  `array_diff_ukey()` and the other `u` diff and intersect functions (the last
  two of `array_udiff_uassoc()` and `array_uintersect_uassoc()`), whose stubs
  leave the callable untyped, and when it is handed to a vendor method
  parameter typed the same way (`$collection->each($name)`); a receiver opcov
  cannot type is matched against every vendor method of that name the index
  loads. A method name written as a literal string (`$object->{'setValue'}()`)
  is the written-out name. A
  `Closure` parameter the function never writes, and a variable assigned only
  closures and only called, are not names. Eloquent's `hydrate()`, on a model
  or an Eloquent builder, is not such a hydrator: it builds each model through
  `newFromBuilder()` and `newInstance()`, which run the constructor, so it
  keeps exactness unless a vendor class or trait replaces one of the methods
  on that path. A property a subclass constructor writes itself may still
  hold a subclass.
- **A property a constructor assigns holds the parameter's class:** a
  property whose class's own constructor is the single assignment
  `$this->property = $parameter;` from a parameter typed by a strict subtype
  of the property's declared type holds that parameter's class, readonly or
  not, under the same conditions that end the exact class above. A writable
  property also loses it when something may write it through the object
  without naming it: a `foreach` by reference over the object
  (`foreach ($this as &$value)`) where it can see the property (a public one
  anywhere, a protected one in a class sharing the hierarchy that declares
  it, a private one in its declaring class, any in a closure, a trait or a
  file's top-level code, which may run in the class's scope, and any of a
  `Traversable`, whose iterator the class writes), `array_walk()` or `array_walk_recursive()`
  over it, or an `ArrayObject` or `ArrayIterator` (or a subclass) built over
  it, handed it through `exchangeArray()` or given it by its constructor run
  again (`$storage->__construct($object)`, `ReflectionMethod::invoke()`,
  `invokeArgs()` or `getClosure()` on a value that may be a
  `ReflectionMethod`, or any of those methods or `__construct` named in a
  callable or a string), anywhere opcov reads, when the analyzer types that
  value as the class, a class in its hierarchy, a trait or not at all; a by-reference walk named as a string or taken as a
  first-class callable ends it for every writable property. `new static`,
  `new self` and `new parent` count when the class they name (in a trait,
  any class using it, and in a closure or arrow function, which
  `Closure::bind()`, `bindTo()` or `call()` may move into any class's
  scope, any class at all) may be such a storage, and `new $class(…)`,
  `ReflectionClass::newInstance()` and `newInstanceArgs()` when the analyzer
  names such a storage; a spread argument, and each element of the
  `newInstanceArgs()` array, counts as every value its array or iterable
  type may hold. When the analyzer cannot tell the class at all, its
  arguments count only for a property something opcov reads may write
  through such a storage: an offset write, reference, `unset()` or
  `offsetSet()` at that property's name or a key the analyzer cannot tell,
  a write to that property on a value that may be a storage, or a
  by-reference `foreach` or `array_walk()` over such a value or
  `offsetSet` named as a string, which count for every property.

### Request

```json
{
    "targets": ["method App\\Jobs\\SendDigest::handle", "method App\\Observers\\PostObserver::created"],
    "within": ["app"]
}
```

`targets` is required. `within` limits the search like `--path`.

### Changed members and depth

A member is changed when a changed line falls inside it, or when lines were
deleted inside it. Members are methods, functions, class constants, enum
cases, properties (including promoted constructor parameters) and global
constants. Members of anonymous classes are not members of their own: their
lines belong to the enclosing function.

Each use belongs to its consumer: the innermost method or function around
it, or the line itself for code outside any function. A use in a trait that
the using class decides (`<target> via <class>`) belongs to that class's
copy of the trait method, so the next level looks for the callers of
`<class>::<method>`. Each level searches for the consumers the previous level
found, until `--depth` levels or no new consumer.

A consumer is `typed` when a chain of uses matched by type connects it to a
changed member, and `by name` when every chain passes through a use matched
by name, as `resolution` means for the nodes of [`opcov graph`](#opcov-graph).
Only typed consumers are searched at the next level: a by-name consumer is
reported, but the code that calls it is not, so a changed `update()` does not
pull in the callers of every `->update()` on an unknown receiver.

### Output

The text output lists the changed members and then the consumers, each as
`path:first-last`, the member, its depth (`[depth 2]`, or `[depth 2, by name]`
for a by-name consumer) and the targets it uses, then a summary that counts
the by-name consumers. `--format json` writes
`{"changed": [{"path", "first", "last", "target"}], "consumers": [{"depth", "path", "first", "last", "member", "uses", "resolution"}], "analysed", "untyped": [{"path", "error"}], "index"}`;
`member` is null for code outside any function, `resolution` is `typed` or
`by_name`, and `served` says whether `opcov serve` answered.

With `--routes`, the text output adds `entered by routes:`, one line per
member and route (`method Class::name<TAB>GET|HEAD uri (middleware with 60,1)`),
and the JSON adds
`"routes": [{"member", "routes": [{"methods", "uri", "name", "domain", "as", "parameters", "ability"}]}]`,
empty without `--routes`. `as` is `action`, `controller`, `middleware` or
`ability`; `parameters` is present only for `middleware` (its parameters,
`[]` for none) and `ability` only for `ability` (the ability the route's
`can` middleware checks, which reaches the member as a gate callback or
policy method).

`--format files` lists only the typed consumers, since it feeds the gate, and
says on standard error how many by-name consumers it left out. The text and
JSON outputs list them for review.

Every searched file is analysed, or its results are taken from
[the results cache](#the-caches), at most once however many levels search it;
`analysed` counts those files. When the analyzer fails on a file, its uses are matched
by name, as for a receiver of unknown type, and the file is listed under
`untyped` with the analyzer's error.

## `opcov graph`

```sh
git diff "$(git merge-base origin/main HEAD)" | opcov graph --diff - > graph.json
opcov graph --diff branch.diff --depth 3 --path app
```

`graph` describes a change for a tool that renders it for review. It finds
the members the diff changes and the code that uses them, as `consumers`
does, on both sides of the diff: the base the branch merges into and the
head in the working tree. It writes one JSON document with every member and
call it found, each marked with how the change affected it. A member removed
by the branch is found with its callers on the base side, and a call that
moved, disappeared or started to land elsewhere shows on the side it is on.

| Option | Meaning |
|---|---|
| `--root <DIR>` | The project root, checked out at the head of the change (default: the current directory). |
| `--diff <DIFF>` | A unified diff from the base to the working tree, relative to the root, or `-` for standard input. Any context size works, `-U0` too. |
| `--base <REVISION>` | Instead of `--diff`: the git revision the change merges into. The change is git's diff from their merge base to `--head`. |
| `--head <REVISION>` | With `--base`: the git revision to describe instead of the working tree. Its PHP sources are read from git, without a checkout. |
| `--strip <N>` | Leading path components to remove from diff paths (default 1, which removes git's `a/` and `b/`). |
| `--path <PATH>` | Search only this directory or file, relative to the root (repeatable), on both sides. The default is every source the root `composer.json` autoloads. |
| `--depth <N>` | Call-graph levels of consumers to follow (default 2). |
| `--routes <JSON>` | Laravel's route table at the head, as `php artisan route:list --json -vv` writes it. Without `-vv`, `route:list` leaves middleware groups such as `web` unexpanded, and a middleware that names no class stops the run. Each route is listed on the methods it runs: its action, its controller's constructor, and each middleware's constructor, `handle` (or `__invoke` without one) and `terminate`. |
| `--tests` | Also index the `autoload-dev` sources, so the tests that use changed code are nodes. The head index then reads the cache without writing it. On an 8,881-file Laravel application with 3,543 test files, a 59-file change takes 6.6 s and 4.4 GB instead of 4 s and 2.9 GB; `--report` names the tests that reached each member without indexing them. |
| `--report <REPORT>` | A baseline opcov report of the base. Each member at the base gets its coverage and the tests that reached it. |
| `--format <FORMAT>` | `json` (default), the whole graph, or `markdown`, a summary for a pull request comment. |
| `--link-template <URL>` | With `--base`: link each member in the markdown to its lines. `{commit}`, `{path}`, `{first}` and `{last}` are filled in with the merge base for a member found only at the base and the head commit otherwise, e.g. `https://github.com/OWNER/REPO/blob/{commit}/{path}#L{first}-L{last}`. |
| `--no-serve` | Describe the change in this process even when `opcov serve` runs for the project. |

### The base side

`graph` needs no second checkout. It rebuilds the base version of every
changed PHP file by applying the diff in reverse to the head, and
indexes the project a second time with those versions in place: a file the
branch deleted is back, a file it created or renamed away is gone. The
working tree must be the head of the diff; a file that does not match the
diff's context and added lines stops the run with the file and the line.
Only the autoloaded PHP sources take their base version. `composer.json`,
the autoload maps, `vendor/` and `config/` are read from the working tree for
both sides, so a class the base autoloads only through a classmap entry the
branch removed is not found on the base side.

With `--head`, the head is that revision: every PHP file that differs between
the working tree and it takes its content from git, and a PHP file it does
not have, untracked ones included, is absent. One `git cat-file --batch`
reads them all. The rest of the project, `vendor/` and the autoload maps
included, comes from the working tree as for `--diff`.

The head index is cached in `<root>/.opcov/index-go.cache` like a search by
`consumers`, and the base index reuses that cache for every unchanged file
without writing to it. With `--head` or `--tests` the head index reads the
cache without writing it. Both indexes are built at the same time, so both
are held at once.

When `opcov serve` runs for the project, `graph` asks it, unless `--tests`,
`--head` or `--no-serve` is given: the server builds only the base index and
describes the change against its warm head index, with the analyses its
earlier answers left. On an 8,881-file Laravel application a 59-file change
takes 2.0 s that way instead of 3.0 s, with the same output. `graph` never
starts a server.

A file the change cannot affect is analysed once, for both sides. That is a
file whose contents are the same on both sides, that does not hold a trait
whose using classes differ, and that names none of the declarations whose
signature the change alters: a changed, added or removed method, property,
constant or function, a class that exists on one side only, or the class of
a changed constructor and its subclasses. A name written only as a variable
does not count. Each other file is analysed on each side. Each side analyses
every file itself when the change alters a class header (its docblock,
`extends`, `implements`, attributes or trait uses), a method PHP calls
implicitly (magic methods, `ArrayAccess`, iterators, `Countable`,
`JsonSerializable`) or the class a facade or a model forwards to, when a
class one side lacks is referenced by an unchanged file, when a changed file
declares a class twice, or when it changes a PHP file the index scans but
does not search.

On an 8,881-file Laravel application, a ten-commit branch at depth 2 takes
4.4 s and 2.9 GB, or 5.6 s without a cache, where
`consumers --depth 2 --no-serve` takes 3.3 s.

### How both sides are searched

Each level searches both sides for the same members: the changed members of
either side first, then every consumer either side found at the level
before. A call missing from one side is therefore missing from that side's
code, not from its search. What a use is follows `consumers`, so a call
through a typed receiver still matches a member the branch removed: a
`kept` edge into a `removed` node is a caller the branch did not update.

### Output

```json
{
  "version": 1,
  "depth": 2,
  "risks": {
    "stops_resolving": [{"from": "method App\\Uses\\Overriding::run", "to": "method App\\Services\\Report::render", "via": null}],
    "starts_resolving": [], "untouched_signature_callers": [], "unproven_uses": [],
    "broken_routes": [{"route": {"methods": ["DELETE"], "uri": "gone", "name": null, "domain": null}, "as": "action", "method": "App\\Http\\Controllers\\PingController@gone"}],
    "untested": null
  },
  "nodes": [
    {"id": "method App\\Services\\Report::render", "kind": "method", "change": "body_changed",
     "resolution": "typed", "depth": 0,
     "entries": [{"kind": "route", "methods": ["GET", "HEAD"], "uri": "report", "name": "report.show", "domain": null, "as": "action"}],
     "impact": {"callers": 3, "proven_callers": 2, "entry_points": 1},
     "coverage": {"state": "measured", "lines": {"covered": 6, "total": 6}, "outcomes": {"covered": 5, "total": 6}, "tests": ["Tests\\ReportTest::renders"]},
     "changed": {"base": {"ranges": [[22, 22]], "removed_before": []}, "head": {"ranges": [[20, 20]], "removed_before": []}},
     "base": {"path": "app/Services/Report.php", "first": 20, "last": 23},
     "head": {"path": "app/Services/Report.php", "first": 18, "last": 21}}
  ],
  "edges": [
    {"from": "method App\\Uses\\Receivers::run", "to": "method App\\Services\\Report::render",
     "via": null, "change": "kept", "resolution": "typed",
     "base": [{"path": "app/Uses/Receivers.php", "line": 15}],
     "head": [{"path": "app/Uses/Receivers.php", "line": 15}]}
  ],
  "untyped": {"base": [{"path", "error"}], "head": []},
  "index": {"base": {"scanned", "sources", "models", "facades"}, "head": {}}
}
```

`version` is the version of this layout. Nodes are ordered by `depth` and
`id`, edges by `from`, `to` and `via`, and the document is byte-identical
across runs.

**Nodes** are members, with the target syntax of `consumers` as `id`
(`method Class::name`, `constant Class::NAME`, `property Class::name`,
`function name`, `global-constant NAME`), and the code outside any function
in a file, `script <path>`. `kind` is `method`, `constant`, `property`,
`function`, `global-constant` or `script`. `depth` is 0 for a changed member
and otherwise the level at which either side first reached it. `base` and
`head` are its lines on that side, or null where it does not exist; a
script's lines span the uses found in it.

| `change` | Member | Script |
|---|---|---|
| `signature_changed` | The diff changes it, it exists on both sides, and its declaration differs: the docblock and everything before the body, or the whole declaration of a constant or property. | |
| `body_changed` | The diff changes it, its declaration is the same, and its body differs. | Its file is in the diff on both sides. |
| `formatting_changed` | The diff changes its lines, but its tokens are the same on both sides: only whitespace, comments, a trailing comma or its position changed. | |
| `added` | The diff changes its lines and it exists only on the head. | Its file exists only on the head side of the diff. |
| `removed` | The diff changes its lines and it exists only on the base. | Its file exists only on the base side of the diff. |
| `unchanged` | A consumer the diff does not touch. | Its file is not in the diff. |

Declarations and bodies are compared as PHP tokens without whitespace and
comments. A docblock is compared with its whitespace collapsed, and a string
or a number exactly as written.

`resolution` is `typed` when a chain of `typed` edges, on either side,
connects the node to a changed member, and `by_name` when every chain passes
through a use matched by name. `changed` lists, for a changed member, the
changed line ranges inside it on each side and the lines before which the
other side's lines were removed.

`entries` lists how the framework or a test runner enters the member:

| `kind` | Entered |
|---|---|
| `route` | By the route, from `--routes`. `as` says how: `action`, the method the route runs, including one a controller inherits; `controller`, the constructor the router runs when it makes the controller; `middleware`, a middleware's constructor, `handle` (or `__invoke`) and `terminate`, with the `parameters` after its `:` (`throttle:60,1` gives `["60", "1"]`). The route table already holds the controller's own middleware (`$this->middleware()`, `HasMiddleware`, `#[Middleware]`) and resolves aliases; global middleware is not in it. |
| `command` | As the console command `name`. |
| `job` | As a queued job's `handle` or `failed`. |
| `listener` | By an event listener registration, for `events`. |
| `model_hook` | By a model event of `model`, fired by the `instance` and `query` calls. |
| `every_request` | As the global middleware `middleware`: its `handle` (or `__invoke`), `__construct` and `terminate`, read from `withMiddleware` in `bootstrap/app.php` (`use`, `append`, `prepend`, `remove`, `replace`, `insertBefore`, `insertAfter`, over Laravel's default stack) or, without it, from the HTTP kernel's `$middleware`. Middleware added under a condition is `by_name`; group middleware comes from `--routes`. |
| `provider` | As a registered service provider's `register` or `boot` (`phase`), or a method they hand to `booting()`/`booted()`, on every request and command. `registered: "conditionally"` when the registration sits under a condition; `load: {"deferred": {"services": [...], "events": [...]}}` for a deferrable provider, entered when a service from its `provides()` is resolved or one of its `when()` events fires; `services` is `null` when `provides()` cannot be read. |
| `macro` | As a macro `name` registered with `macro()` or `mixin()` on `classes`, reached by calls the class serves through `__call`/`__callStatic`. |
| `driver` | As a custom driver of `manager` (`extend`, `addConnector`, `Auth::provider`, `Auth::viaRequest`, `DB::extend` by connection name or driver, `Redis::extend` by client, `MultipleInstanceManager` instances, `Storage::cloud()`), reached when a call selects an instance whose config uses that driver, forwards to the configured default, or dispatches a queued job to that connection. |
| `configured` | As a callback named in config at `key`, such as `logging.channels.X.tap` or `.via`, or an Octane listener. |
| `exception_handler` | As a `reportable`/`renderable` (or `withExceptions` `report`/`render`/…) callback for `exceptions`, or for any exception when that list is empty. |

A `listener` or `model_hook` entry carries `resolution: "by_name"` when its registration was not decided by the source (shown as a possible listener or model hook in markdown); it is left out when typed.
| `phpunit_test` | As a PHPUnit test in each concrete class of `classes` that runs it: a public method named `test…` or marked `#[Test]`. |
| `pest_test` | As a Pest test file, which calls Pest's `test()`, `it()` or `describe()`. |

Tests are nodes only with `--tests`. `impact`, on a changed member, counts
the nodes that reach it (`callers`), those a chain of typed edges connects
to it (`proven_callers`), and the entry points among them and itself.

`coverage`, with `--report`, describes the member at the base: `measured`
with its line and branch-outcome coverage and the tests that reached it, as
`impact` measures a function, `never_loaded` when the baseline run never
loaded its file, or `unmeasured` with the reason, such as a method without a
body. Every file it reads must have the sha256 the report records for the
base, or the run stops with the files that differ.

**Edges** go from the consumer to the member it uses. `base` and `head` list
the lines of the uses on each side; a `kept` edge whose lists differ gained
or lost uses. `via` is the using class when the use is a trait's
`(new static())->member()`; `from` is then that class's copy of the trait
method. `resolution` is `typed` when the receiver's type proves at least one
use, and `by_name` when every use matched by name because the receiver's
type is unknown.

| `change` | Meaning |
|---|---|
| `kept` | Used on both sides. |
| `added` | Used only on the head, and the code around the use changed. |
| `removed` | Used only on the base, and the code around the use changed. |
| `now_resolves` | Used only on the head, from code the diff does not touch: a change elsewhere, such as a new class or a removed override, made the call land on the member. |
| `no_longer_resolves` | Used only on the base, from code the diff does not touch: a change elsewhere, such as an override the branch added, sends the call to another member. |

The code around a use is the method or function that holds it on that side,
the trait's own method for a trait copy, or the whole file for code outside
any function.

**Risks** collect what deserves a reviewer's eye:

| Risk | Meaning |
|---|---|
| `stops_resolving` | The `no_longer_resolves` edges. |
| `starts_resolving` | The `now_resolves` edges. |
| `untouched_signature_callers` | Uses at the head, from unchanged code, of a member whose signature changed. |
| `unproven_uses` | Uses at the head of a changed member, matched by name only. |
| `broken_routes` | Routes from `--routes` whose method the head does not have: an action, or a middleware without `handle` or `__invoke`, whose class the head lacks or the autoload maps put in the sources. `method` is `Class@method` and `as` says which. |
| `untested` | With `--report`, the members no baseline test reached; null without a report. |

`untyped` lists, per side, the files the analyzer could not type, whose uses
were matched by name, and `index` counts each side's index as `consumers`
does.

`--format markdown` writes the same findings for a pull request comment: a
count of the changed members by kind of change, each risk as a list, the
changed members as a table ranked by entry points, proven callers and
callers (with coverage columns when `--report` is given), the entry points
the change reaches, and the unchanged callers folded by namespace. A list
longer than 50 items says how many more there are.

### In CI

This GitHub Actions workflow posts the markdown summary on each pull request
and updates the same comment on every push. It needs the full history for
the merge base, reads the head from git, and links every member to its
lines. The route table step needs the application to boot; drop `--routes`
when it cannot. A baseline report of the base branch, from the job that
measures coverage, adds `--report`.

```yaml
name: Change review
on: pull_request
permissions:
  contents: read
  pull-requests: write
jobs:
  graph:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - run: composer install --no-interaction --no-progress
      - name: Install opcov
        run: |
          version=0.8.0
          base="https://github.com/stubbedev/opcov/releases/download/v${version}"
          asset="opcov-cli-v${version}-x86_64-linux-musl"
          curl -fsSLO "${base}/${asset}"
          curl -fsSLO "${base}/SHA256SUMS"
          grep " ${asset}\$" SHA256SUMS | sha256sum -c -
          install -m 0755 "${asset}" /usr/local/bin/opcov
      - run: php artisan route:list --json -vv > "$RUNNER_TEMP/routes.json"
      - name: Describe the change
        env:
          BASE: origin/${{ github.base_ref }}
          HEAD: ${{ github.event.pull_request.head.sha }}
        run: |
          opcov graph --base "$BASE" --head "$HEAD" \
            --routes "$RUNNER_TEMP/routes.json" \
            --format markdown \
            --link-template "https://github.com/${GITHUB_REPOSITORY}/blob/{commit}/{path}#L{first}-L{last}" \
            > "$RUNNER_TEMP/review.md"
      - name: Post or update the comment
        env:
          GH_TOKEN: ${{ github.token }}
          PR: ${{ github.event.pull_request.number }}
        run: |
          marker='<!-- opcov graph -->'
          body="$(printf '%s\n\n' "$marker"; cat "$RUNNER_TEMP/review.md")"
          id="$(gh api --paginate "repos/${GITHUB_REPOSITORY}/issues/${PR}/comments" \
            --jq ".[] | select(.body | startswith(\"${marker}\")) | .id" | head -n 1)"
          if [ -n "$id" ]; then
            gh api -X PATCH "repos/${GITHUB_REPOSITORY}/issues/comments/${id}" -f body="$body"
          else
            gh api "repos/${GITHUB_REPOSITORY}/issues/${PR}/comments" -f body="$body"
          fi
```

`--format json` writes the whole graph instead, for a tool that renders it;
upload it as an artifact with the summary.

## `opcov serve`

```sh
opcov serve --root . &
git diff -U0 | opcov consumers --diff - --depth 2
opcov serve --stop
```

`opcov serve` indexes the project once, analyses every project file, and
then keeps the index up to date as files change. While it runs,
`opcov consumers` for the same root asks it instead of indexing the project
itself, so a search after an edit takes milliseconds instead of seconds.
`opcov graph` and `opcov gate` (to type the loops it checks) ask it too. The
results are the same either way.

| Option | Meaning |
|---|---|
| `--root <DIR>` | The project root (default: the current directory). |
| `--stop` | Stop the server running for the project. |
| `--idle-timeout <SECONDS>` | Stop after this many seconds without a query. By default the server runs until stopped. |

**Staying current.** The server watches the autoloaded source directories,
`composer.json`, `composer.lock`, `config/`, `vendor/composer/` and the
directory of the Laravel discovery caches (`bootstrap/cache/`). Each
`opcov consumers` call also hands it the files its diff names, so a search
right after a save sees the save. An edit inside method or function bodies
updates the index in place: the file's declarations are replaced and only
its own facts are recomputed. A change to a declaration, a new or deleted
file, a file whose body feeds the framework facts (facades, service
providers, Eloquent builders and relations), a Composer change or an
`config/app.php` change rebuilds the index. Opening or reading a file, or
touching it without changing its content, changes nothing. The server logs each update and
rebuild with its duration on standard error.

**The socket.** The server listens on a Unix socket in `$XDG_RUNTIME_DIR`,
named after a digest of the project root, or in `<root>/.opcov/` when
`XDG_RUNTIME_DIR` is unset. A
client of another opcov version is refused with a message to restart the
server.

## `opcov check`

```sh
opcov check --report build/opcov.json -- vendor/bin/opcov-phpunit vendor/bin/phpunit
opcov check --report build/opcov.json -- docker compose exec -T php vendor/bin/opcov-phpunit vendor/bin/phpunit
opcov check -- vendor/bin/phpunit
```

With `--report`, `opcov check` checks the change since the previous check in
one command, without git:

1. It finds the change by comparing the project's PHP files (the
   `autoload` and `autoload-dev` sources of `composer.json`) with its
   snapshot of them, taken when the report was last written.
2. It finds the changed members and their consumers to `--depth`, through
   [`opcov serve`](#opcov-serve). When no server runs for the project, the
   check starts one in the background with a one-hour idle timeout, so the
   next check finds the index warm.
3. It selects the tests that reach the change from the report, as
   [`impact --whole-files`](#opcov-impact) does, and runs the test command
   with `--filter <selection>` appended. When the report cannot bound the
   change it runs every test; when no test reaches it, it runs none.
4. It lays the run over the report, as [`stitch`](#opcov-stitch) does, so
   the report stays the report of a run of every test and is the baseline
   of the next check.
5. It gates the changed functions and the typed consumers' line ranges
   against the report and prints the verdict. The by-name consumers are not
   gated; standard error says how many were left out, and the summary
   counts them.

The first check, or one after the report was written by something else,
runs every test and takes the snapshot. A check with no change returns at
once. The test command runs in the root, with its output on standard error,
and must write the report given with `--report` (the opcov PHPUnit
extension's `output`). While it runs, the previous report is kept next to
it as `<report>.base` and put back if the run fails. The snapshot is kept
next to the report in `<report>.snapshot/`.

Without `--report`, for a PHP without the extension, the check gates no
coverage. It takes the change from git, as `git diff HEAD` does (untracked
files are not part of it), lists the changed members and their consumers as
`opcov consumers` does, runs every test, and exits 1 with
`check: coverage was not checked`. With no report there is no test selection
and no snapshot. A check with no change against `HEAD` exits 0 and runs no
test.

| Option | Meaning |
|---|---|
| `--report <REPORT>` | The report the test command writes, kept as the baseline between checks. Without it, coverage is not checked (see above). |
| `--root <DIR>` | The project root (default: the current directory). |
| `--depth <N>` | Call-graph levels of consumers to gate (default 2). |
| `--ignore <PATH>` | A file or directory, relative to the root, whose changes cannot affect a test. Repeatable; needs `--report`. |
| `--no-serve` | Search for consumers in this process instead of starting or asking `opcov serve`. |
| `-- <COMMAND>...` | The test command. |

## `opcov doctor`

```sh
opcov doctor
opcov doctor --php /usr/bin/php8.5 --format json
opcov doctor --report out.json
opcov doctor --report out.json --format json
```

| Flag | Meaning |
|---|---|
| `--php <BINARY>` | The PHP binary to check (default `php` from `PATH`). Not with `--report`. |
| `--report <REPORT>` | The opcov report to diagnose instead of checking PHP. |
| `--format <text\|json>` | Output format (default `text`). `text` lists the problems found and ends with a count; `json` writes the same diagnosis as one object on one line. Both are shown below for each mode. |

### Environment self-test

Without `--report`, doctor checks that the PHP binary can collect coverage
with this opcov. It writes a small probe file and a script to a fresh
temporary directory and runs the binary on them with `opcov.enabled=1` and
`opcov.collect_paths` set to that directory, with the binary's own INI files
(so the check sees the same `php.ini` and extensions as the test suite). The
child reports whether the extension loaded, its version, the PHP version,
thread safety, SAPI, the loaded INI files and `opcov\get_status()`, and runs
the probe: `start()`, one call through an `if`, `stop()`, and
`executable()` of the probe file. The self-test passes when exactly the
expected lines are covered and executable and the branch reports one outcome.
The child is stopped after 60 seconds and the directory is removed.

Each problem is reported with a code, the problem, the fix and a link to the
matching entry of [troubleshooting.md](troubleshooting.md):

| Code | Problem |
|---|---|
| `extension-not-loaded` | the binary does not load opcov |
| `build-mismatch` | opcov was built for another PHP minor version or another thread-safety (ZTS/NTS) or debug build; recognised from the loader's message |
| `version-mismatch` | the extension and the CLI come from different opcov releases |
| the code of a startup refusal or conflict | opcov loaded but refuses to collect (for example an unsupported OPcache or JIT setting), with the extension's own fix |
| `self-test-failed` | the probe covered the wrong lines or outcomes, or threw |

Anything PHP printed while starting (warnings, failed `extension=` lines) is
shown under "PHP printed while starting". Text output:

```
opcov doctor: php
  PHP 8.5.13 NTS (cli), opcov 0.1.0, VM HYBRID
  php.ini: /etc/php/php.ini
  probe self-test: passed
doctor: 0 problem(s)
```

JSON output is one object with `php_binary`, `runtime` (`php`, `zts`, `sapi`,
`opcov`, `vm_kind`, `ini_file`, `scanned_files`; `null` when the extension did
not load), `self_test` (`passed`, `not_run` or `failed`), `findings` (`code`,
`problem`, `fix`, `link`) and `startup_output`.

### Diagnosing a report

With `--report`, for every file of the report, doctor parses the source and matches every
outcome of every function to the source construct that produced it (by line and
construct kind; outcomes with the same
`site` belong to one construct, and the constructs of one kind on a line are
matched to the distinct sites on it in source order). It lists:

- outcomes that match no construct, with the reason (no construct of that kind
  on the line, more opcodes than candidate constructs, a construct claimed from
  several lines, a construct that cannot produce the outcome, an arm that does
  not exist, or an engine-internal outcome);
- report functions the source does not declare.

Exit code 1 when a function is missing or an unmatched outcome counts toward
verdicts; unmatched `Engine` outcomes are listed as "excluded from verdicts"
and do not fail the run.

Every outcome records its `site`, the index of the opcode it came from, so
doctor groups outcomes by site and matches each group to one construct.

Text output:

```
app/Foo.php
  App\Foo::bar o8 IfTrue on line 14: no source construct of this kind can produce an opcode on this line
doctor: 1 of 8 outcome(s) have no source construct
```

JSON output is one object with `outcomes`, `unmatched`,
`unchecked_eval_entries` and `files`, each file with `path`,
`missing_functions` (`function`, `reason`) and `unmatched_outcomes`
(`function`, `id`, `kind`, `line`, `counts_toward_verdict`, `reason`).
