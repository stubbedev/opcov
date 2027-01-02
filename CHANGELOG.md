# Changelog

Every notable change to opcov is recorded here, newest first. The format
follows [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and
versions follow [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html).
[docs/support.md](docs/support.md) says what a version number promises and which
PHP versions each release supports.

The release workflow publishes the section whose heading matches the pushed tag
as the release notes, and refuses to release a version that has no section here.

## [Unreleased]

### Removed

- The `opcov` command and the PHP package `opcov/phpunit`. This repository is
  now the extension and the report format, and
  [phpelt](https://github.com/stubbedev/phpelt) runs tests with the extension
  and reads its reports. The report stays `opcov-report/2`, which phpelt reads whichever
  release wrote it. `opcov/phpunit` 0.8 refuses an extension of another minor
  version, so replace both at once.

  | Until 0.8.4 | Now |
  |---|---|
  | `opcov-phpunit <command>`, `OpCov\PHPUnit\Extension` | `phpelt coverage run -- <command>` |
  | `opcov merge` | `phpelt coverage merge` |
  | `opcov convert`, `opcov-cov` | `phpelt coverage convert` |
  | `opcov gate` | `phpelt coverage gate` |
  | `opcov impact` | `phpelt coverage impact` |
  | `opcov stitch` | `phpelt coverage stitch` |
  | `opcov check` | `phpelt coverage check` |
  | `opcov doctor` | `phpelt coverage doctor` |
  | `opcov consumers` | `phpelt uses` |
  | `opcov graph` | `phpelt graph` |
  | `opcov serve` | nothing to keep running; `phpelt lsp` for editors |
  | `OpCov\PHPUnit\Driver` | nothing to name: `phpelt coverage run -- vendor/bin/phpunit --coverage-html build/html` writes the reports PHPUnit is asked for |

- The release assets `opcov-cli-*`, and `opcov-cli` in the flake's packages and
  overlay. The flake's default package is the extension for PHP 8.5 NTS.

## [0.8.4] - 2026-12-30

### Fixed

- `opcov consumers` names the syntax error of a file with `static` in a union
  or an intersection type of a parameter or a property, such as
  `self|static $x`. PHP does not compile such a file, and opcov took its code
  for consumers.

## [0.8.3] - 2026-12-30

### Fixed

- A constant made with `define()` has its type in functions declared after an
  `exit` or `return` of the file. It was unknown there.
- Such a constant is no longer taken to be possibly `false` after a check like
  `if (BASE === false) { exit(1); }`.
- An array that is written through a reference which a loop binds anew has the
  type that PHP gives it.

## [0.8.2] - 2026-12-29

### Changed

- `opcov convert` parses each source once for the formats that need
  php-code-coverage's analysis, instead of reading its tokens twice: 4.7% fewer
  instructions for that analysis.
- `opcov consumers`, `graph` and `check` do less work on a first run in code with
  large union types: joining their members is no longer quadratic.

### Fixed

- An edit that only changes which method of the parent a method calls, such as
  `parent::one()` to `parent::two()`, also updates the files that rest on that
  method. They kept the types stored before the edit.
- The gate reads what the closure given to a collection's `map()` returns when
  a function inside that closure is a generator. The closure itself was taken
  for one.

## [0.8.1] - 2026-12-24

### Changed

- `opcov consumers`, `graph` and `check` do less work after an edit: on monica a
  changed template takes about a fifth fewer instructions, and a run that
  rewrites a cache needs about 95 MB less memory.
- `OpCov\PHPUnit\Driver` no longer reads the branches of each file when PHPUnit
  collects line coverage only.
- Collecting coverage costs about a third fewer instructions per test on
  symfony/string: a `foreach` over an array reads its next step from the array,
  and most probes record without entering the slower guarded path.

### Fixed

- An edit that brings in a class opcov had not read before, or adds a class to
  the project, also updates the other files its methods can affect: those that
  pass a method name to a method that takes a callable, or a property to one that
  takes it by reference. They kept the types stored before the edit until
  something else in them changed.

## [0.8.0] - 2026-12-24

### Added

- `opcov check` runs without `--report`, for a PHP without the extension: it
  lists git's change since `HEAD` and its consumers, runs every test and exits 1
  with `check: coverage was not checked`. There is no test selection and no
  snapshot in that mode ([docs/cli.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/cli.md#opcov-check), #281).
- `\opcov\finish(?string $test = null)` ends a test like `\opcov\stop($test)` and
  `\opcov\reset()`, without building the hits as a PHP array. `opcov/phpunit` uses it,
  so it needs the extension of the same release
  ([docs/configuration.md](docs/configuration.md#collection-api)).
- `opcov convert` writes php-code-coverage's other formats: `text`, `crap4j`,
  `openclover`, `phpunit-xml`, `jsonl` and `php`, with the options PHPUnit has
  for them ([docs/cli.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/cli.md#opcov-convert)).
- `opcov convert --coverage-targeting <DIR>` limits what each test covers to the
  code its `#[CoversClass]`, `#[CoversMethod]` and other coverage attributes
  name, and `--strict-coverage` leaves out tests that run anything else, as
  PHPUnit does. Both apply to php-code-coverage's formats (#242).
- `opcov convert --format php-12` writes the `.cov` of php-code-coverage 12, for
  PHPUnit 12, Pest 4 and phpcov 11 (#242).
- `opcov.path_coverage=1` records the path each call takes through its function:
  the sequence of its decisions, with a loop run zero, one, or two or more
  times ([docs/configuration.md](docs/configuration.md#opcovpath_coverage), #241).
- `opcov gate --paths <PERCENT>` holds every changed function to a share of its
  feasible paths and lists the paths no test took. Paths that types, literals or
  assigned values make impossible do not count. `--path-limit <N>` exempts functions
  with more than `N` feasible paths and still names them
  ([docs/gate.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/gate.md#paths-no-test-took), #241).
- `opcov convert --path-coverage` writes path coverage in php-code-coverage's
  `text`, `crap4j`, `phpunit-xml`, `php` and `php-12` formats
  ([docs/cli.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/cli.md#path-coverage), #242).
- The PHPUnit extension has a `path_coverage` parameter, which makes `opcov-phpunit`
  record paths ([docs/phpunit.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/phpunit.md#register-the-extension)).

### Changed

- `opcov check --ignore` needs `--report`, and the error for a test command that
  wrote no report suggests leaving out `--report` to check without coverage (#281).
- `opcov consumers` and `graph` keep what each file uses in `.opcov/results-go.cache`. The next
  search analyses only the files a change can affect, and none when nothing changed
  ([docs/cli.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/cli.md#the-caches)).
- The extension finds a file's selection without allocating, and switching a function
  outside the collect paths back to its real handlers walks only the opcodes it uses:
  about 25M fewer instructions on symfony/string's suite.
- The extension needs less memory: the hits of a test take one to two bytes each instead
  of twelve, and a function keeps its branches and loops instead of its control-flow
  graph. `\opcov\write_report()` builds the entries of the report on every core.
- `opcov consumers`, `graph` and `check` analyse fewer files, and a trait once for all the
  classes it is the same in. With the stored index and results, a search on a large
  Laravel application (monica) with nothing changed takes about 5G instructions instead
  of 94G, one after an edit 9G to 14G, and Blade templates compile with a quarter of
  the memory. A search with nothing changed reuses the event listeners it found last
  time, and skips stored files that cannot use the changed members.
- The index and results caches are memory-go images mapped read-only. The first run
  after upgrading rebuilds both and says so once.
- A function is analysed and gets its probes when it first runs instead of when
  its file is compiled, so code no test calls costs neither time nor memory
  until the report is written
  ([docs/how-it-works.md](docs/how-it-works.md#compiling-a-file)).
- Collecting coverage costs less. A branch or loop that still has an unseen
  outcome no longer runs opcov's code each time it executes, where the outcome
  can be noticed when it happens. Carbon's suite runs 1.10x the instructions of
  a run without coverage instead of 1.54x
  ([docs/benchmarks.md](docs/benchmarks.md#results)).
- The `opcov` command is written in Go instead of Rust. Its asset names,
  checksums, attestations and version are what they were; on Linux it is still
  one static binary. Building it from source takes Go instead of
  `cargo install` ([docs/install.md](https://github.com/stubbedev/opcov/blob/v0.8.4/docs/install.md#the-opcov-command), #236).
  What differs in its behaviour:
  - `opcov graph --diff` with `--head` or `--link-template` is refused, since
    both only apply with `--base`; they were ignored before.
  - A PHP syntax error is worded as PHP words it (`syntax error, unexpected end
    of file, expected ')'`), and the position is that of the unexpected token.
  - A loop finding of the gate names an array without known keys or values
    `array` instead of `array<array-key, mixed>`.
  - A project whose `vendor/composer/autoload_real.php` is missing is refused
    like one without Composer's other generated files; run
    `composer dump-autoload`.
  - `opcov consumers`, `graph` and `check` find uses the Rust command missed:
    code Eloquent calls when a model of another class triggers it (an observer
    on `$note->save()`), and views that use a Blade component or component
    namespace a package's provider registers.
  - `$value['key']` on a value of unknown type, or on a model attribute cast to
    an array, is no longer a possible use of every `ArrayAccess` class once
    `isset($value['key'])` was checked. On an unknown type it is listed among
    the uses opcov could not type.
  - A trait method is listed once for a class that uses the trait, not again
    for each subclass that inherits it.
  - `switch ($name) { case 'title': $page->$name = 1; }` is not typed as a use
    of `title`, and of two `/** @var */` comments before one statement only the
    last is read. Both uses are listed among those opcov could not type.
  - A target whose class no autoloaded file declares is named under `untyped`.
  - `opcov graph --diff` accepts a diff that deletes a class which Composer's
    class map still names and other code still uses, instead of failing with
    "cannot read".
  - `opcov serve` notices edits of Laravel's discovery caches in
    `bootstrap/cache/`.
  - `opcov gate` lists some outcomes and loops it left out as proven: the
    fallback of `$a ??= $b` when `$a` may be null, and what only a package's
    conditional return type proves. A gate that passed can now list them.
  - `opcov gate` proves more loops non-empty: after a check of a variable that
    holds the array's `count()`, after `preg_match_all()` matched, and over an
    element of a constant array whose elements all have items.
  - A type in a gate finding may be worded differently, such as `array{1, 2}`
    for `list{int(1), int(2)}`.
- `opcov/phpunit` is a plain Composer library instead of a Composer plugin, so
  Composer no longer asks whether to trust it. An `allow-plugins` entry for
  `opcov/phpunit` no longer does anything and can be removed (#270).
- The `opcov` binary is downloaded on the first `vendor/bin/opcov` run, not
  during `composer install`. A CI job that goes offline after the install must
  run `vendor/bin/opcov --version` once before that, and an image build must run
  it as the user that will run the tests (#270).
- `vendor/bin/opcov` runs the binary from the user cache directory and writes
  nothing to `vendor/`, which may be read-only.
  `vendor/opcov/phpunit/bin/opcov-<platform>` is gone; the command is still
  `vendor/bin/opcov` (#270).

### Fixed

- A project reached through a symlink, such as one under macOS's `/tmp` or
  `/var/folders`, is read by its real path, the path PHP and Composer give its
  files. `consumers`, `graph` and `check` answered differently in their own
  process and from `opcov serve`, a cached index read every vendor file again,
  `impact` called files in `opcov.collect_paths` unmeasured, and
  `convert --coverage-targeting` called test directories outside `<source>`.
- `graph` and `consumers` answer in their own process when the project's socket
  path is too long for a Unix socket and `XDG_RUNTIME_DIR` is not set, instead of
  failing. `serve` and `check`, which start a server, still refuse (#282).
- `opcov consumers` reports uses whose name is not in the source, such as
  `$post->load($relation)`, also when nothing else in the file names the target.
  Only `opcov serve` found them.
- `opcov graph --diff` works on a diff that adds a Laravel migration, instead of
  failing with "cannot discover the Laravel runtime", and the base side reads the
  migrations the diff deletes.
- `opcov graph --diff` types the base side by its own migrations, `config/` and
  `bootstrap/` files when the diff changes them, instead of reusing the head's
  types for the files the diff leaves alone.
- `opcov consumers`, `graph` and `check` no longer run out of memory on a Laravel
  application whose code fills a nested array in nested loops. An array with too
  many possible contents counts as unknown, beside what is known of it where that
  still fits. An event taken from an array that is only unknown is not listed.
- `opcov consumers`, `graph` and `check` read a container key held in a private
  static property that nothing writes: with `private static $repo = Repo::class`,
  `app(self::$repo)->fetch()` is a typed use of `Repo::fetch` and no longer a
  possible use of every other `fetch` (#275).
- A `catch` that no exception matched, and the end of a `foreach` whose iterator
  threw, could be reported as covered when a later call of the same function
  passed the code after them. Reports can now list such branches as uncovered.
- `opcov gate` types an `if` or `elseif` condition written in extra parentheses,
  as in `if ((($row = $this->find($id))))`, instead of failing with "cannot type
  the if condition".
- `opcov` accepts a project without `vendor/composer/autoload_files.php`, which
  Composer leaves out when no package autoloads files.
- `opcov gate` names the outcomes of a `switch (true)` with only `===` cases
  `SwitchCase(n)` and `SwitchDefault` instead of `MatchArm(n)`, so markers on them
  apply, and no longer credits them to a `match` on the same line.
- `opcov gate` reports an untaken `match` arm that it left out when another
  `match` in the same function took the arm with the same number. A gate that
  passed can now list such arms.
- `opcov doctor --report` no longer lists these outcomes as having no source
  construct: the test of a `for` or `while` whose body always returns or throws,
  a loop inside a `for (;;)`, an `&&` or `||` in the first condition of a
  `match (true)` or `switch (true)`, and one in a chain whose other operands PHP
  evaluates while compiling.

## [0.7.0] - 2026-12-12

### Added

- What runs outside every test counts toward the gate. The report records it
  in buckets next to the tests: `bootstrap`, the data providers of a test
  class and its class setup (`setUpBeforeClass()`, `tearDownAfterClass()`,
  `#[BeforeClass]`, `#[AfterClass]`). A static cache that a data provider fills
  before the first test is no longer reported as never run. The gate counts a
  bucket's hits like a test's and names it: an outcome or loop finding only a
  bucket took is listed as taken only outside tests, and each line lists its
  buckets apart from its tests. `opcov impact` selects the test class of a
  provider or class setup that ran a changed function, and treats a change the
  bootstrap ran as unbounded; `merge` unites buckets and `stitch` keeps those
  of classes that did not rerun (#188, #180, #176).
- What runs outside every test and every other bucket, such as a destructor
  the garbage collector runs between two tests or after the last one, is
  recorded in a `between_tests` bucket by the next `\opcov\start()` or by
  `\opcov\write_report()` instead of being dropped. The gate counts it and
  lists it as `between tests`; `opcov impact` treats a change it ran as
  unbounded, since the test it depends on is unknown (#202).
- `\opcov\attribute_outside(string $bucket, ?string $class = null)` attributes
  what ran while no test was collected to a bucket and re-arms those probes;
  opcov/phpunit calls it when the bootstrap, a data provider or a class setup
  has run (#188).

- `// opcov: impossible <Outcome> <reason>` marks any outcome a fact about the
  data rules out, not only a loop's zero runs: an `if` or ternary side, the
  fallback of `??`, the null side of `?->`, a short-circuit, a `match` arm or
  its no-arm outcome, a `switch` case, a `catch` or a `finally`, named as the
  gate prints it (`IfFalse`, `CoalesceFallback`, `MatchArm(1)`, ...). Without
  an outcome on a function's closing line it marks that line as one that
  cannot run. The outcome is listed under "cannot be taken" with
  `"by": "marker"` and the reason. Facts about the database, a second query or
  a runtime invariant are marked instead of becoming gate rules (#187, #169,
  #175, #179, #183).
- A marker on an outcome or loop the analyzer's types already rule out is a
  finding ("the marker is redundant"), so markers do not outlive their fact; a
  marked loop or outcome is therefore typed like an unmarked one (#187).
- A marker the coverage contradicts is a finding ("the marker is stale"),
  naming the tests: one took the outcome it rules out, ran its loop zero times
  or ran its closing line.

### Changed

- The report schema is `opcov-report/2`: an entry of the test table is a test
  name or a bucket object (`{"bucket": "providers", "class": "..."}`).
  opcov and opcov/phpunit read version 2 only (#188).
- A value whose type only a docblock gives no longer proves it is not null: a
  `@param`, `@var`, `@property`, `@return` or `@method` tag of project code, a
  property type opcov inferred from writes in other methods, and a variable a
  function may overwrite through `global`, `extract()` or a variable variable.
  PHP enforces only native types, so a lookup that missed can reach such a
  value from another method. A native non-nullable type still proves the value
  non-null, but not what is read out of it, such as the items of a
  `Collection<int, File>` parameter.
- The missing-key taint tracks how deep the `null` may be: a list built from
  lookups that may miss, such as `array_map(fn ($r) => $map[$r], $rows)` over
  a non-empty `$rows`, is still proven non-empty, while its elements and a
  direct lookup prove nothing. An element of such a list, read by `foreach`, is
  no longer taken as non-null.
- A vendor call given a value that may be a missed lookup, or a callback (a
  closure or a first-class callable) that may return one, returns what may be
  null unless its native return type rules it out: a native scalar return
  holds nothing of it, and another native non-nullable return, or a stub
  return of `static` or one generic over the stub's templates, holds it only
  inside. A vendor return typed only by a concrete docblock type, such as a
  `reduce()` documented `@return string` over `map(fn ($k) => $map[$k])`, no
  longer proves it is not null.
- A variable passed to a by-reference parameter may hold whatever the callee
  wrote, since PHP checks that parameter's type only on entry: a project
  function, or a private or final method or one of a final class, declared in
  the same file is followed into, given what the caller passed; any other
  project callee and a call whose callee is unknown prove nothing about the
  variable afterwards, and a vendor callee is trusted unless it is passed a
  value that may be null.
- The parameters of an anonymous class's methods and the value a property
  `set` hook receives follow the native-type rule like those of named classes:
  a native non-nullable type proves the value non-null, a docblock does not.
  Before, both proved nothing, and `self::` in an anonymous class resolved to
  the enclosing named class.

- `opcov gate` proves an outcome impossible from the analyzer's narrowed type
  at its site instead of from a list of subject shapes: an `if`, `elseif` or
  ternary side whose condition is always truthy or falsy, the side of `?:`,
  `&&`, `||` its left side rules out, a `??` fallback whose left side is never
  null nor undefined, a `?->` null side on an object that is never null, and
  `MatchNoArm` when every value of the subject's type has an arm. Proven
  outcomes are listed under "cannot be taken" with the type (#184).
- The gate's JSON output replaces `exhaustive_matches` (with `enum`) by
  `impossible_outcomes`, whose entries carry `"by": "type"`, the `type` and
  `is` (`exhaustive`, `truthy`, `falsy`, `non_null` or `null`), and adds
  `unreachable_lines` (#184, #173).
- When the Composer project cannot be indexed, the gate's exit-2 error names
  the outcome that needed the analyzer's types (#184).
- What opcov knows about Laravel collections, chunk callbacks, `array_chunk`
  and plucked columns ships as analyzer stubs and providers instead of gate
  rules, so it holds at every outcome site, not only for loops: an `isEmpty()`
  guard or a chunk callback types the collection non-empty, `first()` and
  `last()` of it are never null, and `pluck()` of an integer `NOT NULL` column
  is an `int` (#185).
- A loop over `array_chunk()` of an array a guard proved non-empty is proven by
  its type instead of by the guard.
- Every loop is proven from the analyzer's narrowed type at the loop, and the
  gate's own loop analysis is gone: guards, chunk callbacks, methods whose
  every return is non-empty and `array_slice()` now hold through types, stubs
  and providers, the same at a loop as at any other outcome. A method declared
  only `array` is typed by its returns, `map()`, `values()`, `keyBy()`,
  `toArray()` and `groupBy()` by a scalar model column keep a collection
  non-empty, and `array_map()` keeps an array non-empty (#186, #168, #174,
  #175, #178).
- The gate's JSON output drops the loop reasons `"by": "returns"`, `"chunk"`
  and `"guarded"`, and `loops_never_zero` entries carry the iterated type as
  `iterates` instead of an `unproven` reason; a `for` loop's reason reads
  "its first check always holds" (#186).
- The index cache also keeps the return types opcov infers for functions and
  methods declared without one, so a gate or search over an unchanged project
  no longer infers them again. They are reused only while everything the
  index read before inferring them is unchanged: every file's content, every
  directory listing and existence check, the autoload maps, `composer.lock`
  for vendor files and the opcov build. On a 10,000-class project a warm
  `opcov gate` takes 1.0 to 1.3 s instead of 2.1 to 2.6 s, and 1.9 instead of
  15 CPU seconds. The scan cache format changed; the first run rebuilds the
  cache (#217).

### Removed

- opcov no longer reads foreign keys from migrations, raw DDL or a schema
  dump: no rule consumes them since facts about the data take a marker. A
  migration that adds or drops a foreign key no longer costs the gate its
  knowledge of the table's columns (#193).
- The foreign-key `whereIn` rule (a query on the ids a chunk holds finds a
  row), proofs from a guard on a related value or from a difference of two
  guarded integers, and parameters proven non-empty because every caller
  passes them so. These are facts about the data rather than types and need
  the `opcov: non-empty` marker (#186, #187).

### Fixed

- `opcov consumers` no longer keeps a readonly promoted property exact when a
  callable that is not a closure, a first-class callable or a literal name is
  handed to a native or vendor function taking a callable that opcov did not
  list, such as `set_error_handler($name)`, `register_shutdown_function()`,
  `spl_autoload_register()`, `ob_start()` or the last argument of
  `array_udiff()` and the other `u` diff and intersect functions: the
  callable parameters now come from the functions' signatures in the PHP
  stubs and the vendor code instead of a hand-kept list (#223).
- `opcov consumers` treats a method name written as a literal string,
  `$object->{'setValue'}()`, as the written-out `$object->setValue()`: it
  ends a readonly promoted property's exactness only when the receiver may
  be a class opcov does not read, instead of for every receiver (#224).
- `opcov consumers` no longer keeps a readonly promoted property exact when a
  `uopz_*()` function is called, written out, through a `use function`
  alias, as a string or as a first-class callable: `uopz_set_property()`
  writes a readonly property directly and the others replace any function or
  method, while the stubs' untyped `...$arguments` hid them from the
  callable parameters (#225).
- `opcov consumers` recognises `unserialize()`, `igbinary_unserialize()` and
  `clone()` imported under another name (`use function unserialize as
  restore;`), called or taken as a first-class callable, and no longer keeps
  a readonly promoted property exact through them (#226).
- `opcov consumers` treats a parenthesised literal member name,
  `$object->{('name')}`, as the written-out `$object->name`, as it already
  did for `$object->{'name'}`, instead of as a name built at run time: a file
  naming a member of an unknown receiver only that way is no longer analysed
  for every target method (#227).
- `opcov consumers` treats a parenthesised literal class constant name,
  `Foo::{('NAME')}`, as the written-out `Foo::NAME`, as it already did for
  `Foo::{'NAME'}`, instead of as a name built at run time: a file naming a
  constant of an unknown class only that way is no longer analysed for every
  target member (#228).
- `opcov consumers` no longer narrows a writable property a constructor
  assigns to the constructor parameter's class when something may write it
  through the object without naming it: a `foreach` by reference over the
  object (`foreach ($this as &$value)`), `array_walk()` or
  `array_walk_recursive()` over it, or an `ArrayObject` or `ArrayIterator`
  built over it or given it through `exchangeArray()`. Any such walk over a
  value whose type opcov cannot tell, or one named as a string or taken as a
  first-class callable, ends the narrowing too. A readonly property keeps it,
  since none of these can write it (#229).
- `opcov consumers` follows the whole-object writers into constructions it
  could not follow before: a spread argument to `new ArrayObject(...)` or to
  `new $class(...)` counts as each value its array or iterable type may hold
  instead of as any value, and `ReflectionClass::newInstance()` and
  `newInstanceArgs()` count like `new $class(...)` for the class the
  analyzer gives the reflection. The arguments of a construction whose
  class the analyzer cannot tell at all, spread ones included, now end a
  writable property's narrowing only when something opcov reads may write
  through an `ArrayObject` or `ArrayIterator` at that property, so an
  untyped `new $class(...$arguments)` no longer ends it everywhere (#230).
- `opcov consumers` keeps a writable protected or private property narrowed
  through a `foreach` by reference over the object from code that cannot
  see it: a class outside the hierarchy that declares it, or a function,
  iterates only public properties. A closure, a trait or a file's top-level
  code may run in the class's scope, and `array_walk()` and `ArrayObject`
  ignore visibility, so those still end it (#231).
- `opcov consumers` ends a writable property's narrowing when the
  constructor of an existing `ArrayObject` or `ArrayIterator` may run again
  over its holder: `ReflectionMethod::invoke()` or `invokeArgs()`, or a
  `getClosure()`, on a value that may be a `ReflectionMethod`, a callable
  naming `__construct` such as `call_user_func([$storage, '__construct'],
  $object)`, or `'__construct'`, `'invoke'`, `'invokeArgs'` or
  `'getClosure'` as a string now count like `exchangeArray()` (#232).
- `opcov consumers` no longer resolves `self`, `static` and `parent` inside a
  closure or arrow function to the enclosing class when it looks for an
  `ArrayObject` or `ArrayIterator` built over a holder: `Closure::bind()`,
  `bindTo()` or `call()`, in the project or in vendor code it cannot read,
  may move the closure into a storage's scope, so `new static($object)`
  there now ends the narrowing of a writable property of `$object` (#233).
- The gate no longer proves a `?->` or `??` on an element of an object a
  method call stored a lookup in, such as `$c->push($map[$k])` followed by
  `$c->each(fn ($x) => $x?->value)` or a `foreach` over `$c`. A method call
  given an argument that may be null now leaves the elements of its receiver
  possibly null, and for `$this->...()`, `parent::...()`, `self::...()` and
  `static::...()` the elements of `$this`, unless the method and every
  override of it are declared `@pure` or `@psalm-mutation-free` (#209).
- The gate no longer proves a `?->` or `??` on an element of a collection that
  code it cannot see may have filled. The elements of a `Traversable` whose
  class docblock fixes them (`@extends Collection<int, Type>`, also `$this` in
  such a class and a native `Pile $pile` parameter) and those of a collection
  a vendor property's docblock types prove nothing, so a lookup another method
  pushed into the object no longer reaches a proven `each()` or `foreach`. A
  collection a function makes itself keeps its elements only until it is
  passed to project code (a project function, method or constructor, a
  project method called on it), stored in a property or static property,
  yielded, returned next to a closure that reads it later, or named by
  `compact()`. A method that stores what a callback returns, such as
  `transform()`, leaves its receiver's elements possibly null (#211).
- The gate follows a collection through every variable that holds it: after
  `$alias = $types`, `$all = [$types]`, `$alias = $types->push(...)`, a
  `foreach` over an array holding it or a callback it is handed to, a lookup
  pushed through the other name reaches the elements read through
  `$types` (#212).
- The gate treats a generic container that is not `Traversable` as it treats a
  collection: any class one of whose instance methods returns one of its
  templates, such as a `Box` whose `get()` returns `TValue`. What such a
  method returns proves nothing when a class docblock fixes the template
  (`Registry extends Repo<Type>`, also `$this` inside such a class), and a
  container a function makes itself keeps its value only until it escapes to
  code opcov cannot follow. A callback parameter a stub types as generic over
  the class's templates, such as the `Collection<int, TValue>` a query
  builder's `chunk()` passes, is not null itself even then, only what is read
  out of it (#214).
- The gate no longer proves a `?->` or `??` on what the container hands
  project code beyond its native type. The parameters of a binding, extender
  or resolving closure (`function ($app)`, `function ($service)`), and a
  constructor parameter or promoted property narrowed to what a binding or a
  contextual binding gives, now count as typed by a docblock: they prove
  nothing about null that their native type does not, and the elements of a
  collection among them prove nothing either (#215).
- The gate no longer proves a `?->` or `??` on what `unserialize()` or
  `igbinary_unserialize()` returns, even under a `@var` tag: the data may
  encode `null` anywhere (#216).
- The gate no longer proves a `?->` or `??` on an untyped parameter of a
  closure passed to a method that stores it, such as a setter whose stored
  callback is later called with a lookup that missed. An untyped callback
  parameter now takes the type of the call's arguments only when the callee
  calls it with them: `array_map`, `array_filter`, `usort` and the other
  native callback functions, and the callable parameters of Laravel's
  collections and query builder chunking, unless a subclass overrides the
  method (#206).
- `opcov consumers` no longer lists calls on a readonly promoted property as
  consumers of a subclass override when the property's class is concrete and
  unbound and only the container builds its owner: the container injects that
  class itself, never a subclass (#172). This holds only while nothing can
  write the property again: not when it is `public(set)`, when a `__clone()`
  in its class's hierarchy reinitialises it (PHP 8.3), also through an alias
  of `$this` or a dynamic name, or when a `clone()` with properties (PHP 8.5)
  names it or builds its properties at run time (#210). Nor when a vendor
  class or trait is in the hierarchy, since opcov reads no vendor code (a
  vendor parent class cannot reach a private property), when a closure
  anywhere in the project writes a property of that name, since
  `Closure::bind()` may run it in the class, or when a reflection write such
  as `ReflectionProperty::setValue()` or `newInstanceWithoutConstructor()`
  is called (#213). Nor when `unserialize()` may build the class without its
  constructor (any class unless `allowed_classes` lists classes literally or
  is `false`), when a vendor hydrator such as `deserialize()`,
  `denormalize()`, `hydrate()` or `instantiate()` is called, or when a call
  names its function or method at run time (`$name(...)`,
  `$object->$method(...)`, a callable other than a closure, a first-class
  callable or a literal name handed to `call_user_func()` or `array_map()`),
  since such a name may be `clone` or a reflection write. A method call on a
  receiver whose whole hierarchy is project code (`$this`, `new Foo`, `Foo::`
  or a parameter natively typed `Foo` used only as a receiver) reaches only
  code opcov reads, so its name, written out or not, changes nothing (#216).
  Eloquent's `Model::hydrate()` and `Builder::hydrate()` keep exactness, since
  they build each model through `newFromBuilder()` and `newInstance()`, which
  run the constructor, as long as no vendor class or trait replaces a step of
  that path (#219). Such a callable handed to a vendor method parameter typed
  `callable` (natively, or by a docblock naming only callables and closures),
  such as `Collection::each($name)`, ends exactness too; a receiver opcov
  cannot type is matched against every loaded vendor method of that name
  (#218).
- `opcov consumers` no longer keeps a property's constructor-given class or
  strategy when a method of its class's hierarchy writes it through an object
  other than `$this` or through a dynamic name, or when a `clone()` with
  properties may set it (#210).
- `opcov convert` counts only tests as tests. lcov, Clover and Cobertura
  counted every bucket (bootstrap, data providers, class setup) as one more
  test on each line, branch and function it ran; they now leave buckets out.
  HTML names the buckets beside a line, marks a line only buckets ran, and
  counts neither (#204).
- `opcov-cov` counts only tests as tests. It appended every bucket to the
  `.cov` as one more php-code-coverage test id, with the lines and branches it
  ran; buckets now get no test id and no per-test data, so a line only buckets
  ran is not covered there, as in `opcov convert` (#207).
- `\opcov\reset()` attributes what fired after `stop()` outside every test,
  such as a destructor the garbage collector runs before the runner resets, to
  the `between_tests` bucket, as `start()` and `write_report()` do. It re-armed
  those probes and dropped their hits, so the gate demanded lines that ran
  (#208).
- A `foreach` over a generator that yields nothing is recorded as running
  zero times also when the generator's body throws and catches an exception
  before it ends, as code resolved through a container may: an exception now
  ends only the pending decisions of the frame that throws it, not the
  `foreach` waiting for the generator in a frame further up (#177).
- The gate no longer proves an outcome from a lookup `$map[$key]` whose key
  may be missing, which reads `null` although the analyzer types it as the
  map's value type: an `if`, ternary, `??`, `?->`, `match` or loop over such a
  read, over a variable assigned or destructured from one, or over a method
  returning one, now counts unless the key is a required shape key (#192).
- `docs/cli.md` showed gate JSON the gate no longer writes (`"unproven":
  {"why": "data"}` and the `guarded`, `chunk` and `returns` loop reasons); it
  now shows the current output, and a test reads the documented example back
  as the gate's output type (#194).
- A null check on `first()` or `last()` of the collection a `chunk` or
  `chunkById` callback is passed is no longer held to its true side, also when
  the parameter is declared as Eloquent's collection (#170).
- `is_numeric()` of a value plucked from an integer `NOT NULL` column is no
  longer held to its false side (#171).
- A check that a collection an `isEmpty()` guard returned on is empty, or a
  null check on its `first()` or `last()`, is no longer held to its true side
  after statements that run no code (#179), nor for a `chunk()` of it (#169).
- A guard no longer proves a collection non-empty past a call, a `new`, a
  write to a property or an `unset()` of an element, any of which may empty it
  through another reference; past an override of the method in a subclass; or
  for a `final` collection class, which the analyzer turned into an
  impossible type that left the code after the guard untyped.
- `pluck()` is typed by its column only when the query visibly selects the
  real column, so a `select` or `selectRaw` alias of the column's name, a
  global scope, or a builder from a variable or another method no longer types
  it by the migrations.
- A `Relation::macro()` named like a chunk method no longer lets the chunk
  callback's collection count as non-empty.
- A method whose body takes a reference is no longer typed by its returns.

- A loop over the keys of a `LazyCollection::chunk()` element is no longer held
  to zero runs (#181).
- The migrations' schema is rebuilt when a live index re-derives, instead of
  keeping the schema of the first build.
- A `match` over a nullable `bool` or nullable enum with an arm for `null` and
  every other value no longer demands `MatchNoArm` (#167).
- A `match` over an Eloquent attribute cast to an enum demands `MatchNoArm`
  unless it has a `null` arm, since the cast reads a null column as `null`.
- A natively declared method is typed by its declaration even when an
  `@method` tag of the class names it with another type.
- The closing brace after a body whose last statement is a call typed `never`
  is no longer a line to run (#173).

## [0.6.13] - 2026-12-08

### Changed

- CI runs one job per Nix check instead of one serial `nix flake check` per
  platform, and every platform but x86_64 Linux runs a representative slice:
  aarch64 Linux the static checks with the 8.5 NTS and 8.6 ZTS suites, arm64
  macOS `phpt-php85` and `cli-dist`. A release archive is gated on the whole
  `.phpt` suite only on x86_64 Linux, and on `tests/phpt/smoke` elsewhere, so
  cutting a release no longer reruns every suite on every platform.

### Fixed

- Searches running at the same time on one index no longer deadlock the
  analysis threads. A file's facts, the view data and the facts templates imply
  were computed under a lock whose computation fanned out onto the shared
  analysis pool; a thread waiting for that fan-out could pick up another
  search's work that waited on the same lock, and every analysis thread parked
  forever. Concurrent searches now each compute a missing value and keep the
  first one published, so no thread ever waits on work suspended beneath it
  (#166).
- `opcov gate` reads a `self::`, `parent::` or `Foo::` class constant the
  analyzer resolves to one integer as a known length or offset, so a loop over
  `array_chunk($source, self::CHUNK_SIZE)` or `array_slice($source,
  self::OFFSET, self::LENGTH)` is proven by the same rule as a literal one
  (#164).
- `opcov consumers` no longer treats an instance call `->from(...)`,
  `->optional(...)`, `->validateAndCreate(...)` or `->collect(...)` as
  spatie/laravel-data's static factory even when the receiver is typed as a
  Data class, so such a call no longer reaches that class's constructor,
  pipeline or validation hooks; an untyped receiver already did not (#165).

## [0.6.12] - 2026-12-07

### Fixed

- `opcov gate` no longer demands `MatchNoArm` on a `match` whose subject is
  `Enum::from(...)`, which returns the enum or throws, so every case arm is
  exhaustive (#160).
- `opcov gate` no longer selects a function because the lines deleted
  immediately above its declaration are only attribute lines, so deleting a
  swagger-php `#[...]` attribute no longer holds an empty method's closing
  brace to zero runs; a deleted run that carries the signature still selects it
  (#161).
- `opcov gate` proves a loop over `array_chunk($source, $length)` non-empty when
  a literal positive length keeps every non-empty source's first chunk, both
  when the chunked array is looped directly and when it is assigned first
  (#162).
- `opcov gate` keeps a loop's non-empty fact across an `unset()` of an element
  of another variable, and across a read of a public, unhooked property, so a
  second loop over the looped array is listed as non-empty instead of held to
  zero runs (#163).
- `opcov gate` no longer selects a function because a changed line lies only in
  its attribute list, so editing a swagger-php `#[...]` attribute no longer
  holds an empty method's closing brace to zero runs; a change to the signature,
  body or closing brace still selects it (#159).
- `opcov gate` proves `array_slice($source, $offset, $length)` non-empty only
  when a literal, non-negative offset and length keep a known element, and a
  loop whose emptiness depends on the data it iterates now says so instead of
  reading like a missing test (#158).

## [0.6.11] - 2026-12-04

### Fixed

- `opcov gate` keeps a loop's non-empty fact across a statement that only
  reads the looped variable, so a second `foreach` over it is listed as
  non-empty as well (#145).
- `opcov gate` keeps a loop's non-empty fact across an expression that only
  reads the looped variable, so a second condition that mentions it no longer
  holds the loop below it to zero runs (#149).
- `opcov gate` no longer drops a non-empty collection fact for a statement
  that neither writes the looped variable nor calls anything, so a loop after
  such a statement is listed as proven instead of held to zero runs (#150).
- `opcov gate` reads a class's `@method` tags, so a `match` whose subject is
  `Foo::run(...)` is exhaustive over the enum such a tag names, and its
  `MatchNoArm` outcome is not listed (#148).
- `opcov gate` resolves a return type only when exactly one report file
  declares it, so a class two report files declare no longer depends on the
  order the report lists them in (#154).
- A `@var` or `@method` tag whose type is a builtin word (`mixed`, `int`, `array`,
  `self`, ...) no longer records a class named after it in the report (#153).
- `opcov consumers` no longer treats `->from(...)` on an untyped receiver as
  spatie/laravel-data's static `Data::from()`, so a query builder's
  `->from('table')` or a mailer's `$message->from('...')` no longer matches
  every Data constructor a nested Data class reaches (#146).
- `opcov consumers` matches a read of one key of a changed array property,
  such as `$this->attributes['show_brand_section']`, only when that key's
  entry changed, so adding keys to a model's default `$attributes` no longer
  reaches every accessor and everything that loads the model (#147). A read of
  the whole array, a read with a dynamic key, a non-array property, a
  deletion and a hunk outside the entries all still count.
- `opcov consumers` resolves a middleware a controller's constructor builds with
  `new Middleware('can:...')` to the middleware's `__construct`, the name every
  other member is keyed by, so a `can:` ability bound to a route model
  authorizes the action; it covers a subclass of
  `Illuminate\Routing\Controllers\Middleware` too (#156).
- `opcov consumers` resolves a gate check, an MCP registrar, a mail,
  notification or broadcast entry, a queued job's `through()` and the
  registrations it reaches only for the call form they model, so
  `$facade->to(...)` or a class-side `onConnection(...)` on an unknown receiver
  no longer reaches the entry of the same name (#151, #155).
- A macro call's `__call` and `__callStatic` are told apart in the facts the
  registration rule sees, the same way a `->` call and a `::` call are, so a
  registration entry can state which of the two it answers (#157).

## [0.6.10] - 2026-12-03

### Fixed

- `opcov gate` proves a loop over a parameter non-empty when every call to
  its private method in the same file passes an argument the caller proves
  non-empty (#144).

## [0.6.9] - 2026-12-03

### Fixed

- `opcov gate` reads an enum's cases from the project index when neither the
  changed files nor the report declare it, so a `match` over an enum-typed
  parameter is exhaustive without the enum's file in the change (#142).
- `opcov gate` treats a `match` arm with several conditions as taken when any
  of its lines ran, and lists an untaken one once instead of once per line
  (#143).

## [0.6.8] - 2026-12-03

### Fixed

- `opcov gate` proves a loop over a variable assigned from a method whose
  every return is non-empty, so `$passes = $this->passes(); foreach ($passes
  ...)` is listed as non-empty like a loop over the call itself (#139).
- `opcov gate` no longer holds a `for` loop to a zero-iteration run when an
  earlier guard keeps its bound positive, such as `$toCreate = $minCount -
  $current` after `if ($current >= $minCount) { return; }` (#140).
- `opcov gate` treats a `match` on a model attribute cast to an enum as over
  that enum, so its `MatchNoArm` outcome is listed as exhaustive (#141).

## [0.6.7] - 2026-12-03

### Fixed

- `opcov gate` no longer holds a loop to a zero-iteration run when an earlier
  guard on a copy that keeps the count proves the iterated value non-empty,
  as `empty($ids)` with `$ids = array_map(…, $rows)` does (#136).
- `consumers` pins a `new $class(…)` whose class name is built from a
  namespace (`sprintf('%s\%s', __NAMESPACE__, …)` or a concatenation of it)
  to classes in that namespace, so a constructor elsewhere is no use of it
  (#138).

## [0.6.6] - 2026-12-03

### Fixed

- A `JsonResource` returned through `toResource()` or `toResourceCollection()`
  reaches the resource's render hooks, like `UserResource::make()` does (#131).
- A resource that is built inside a closure or arrow function but not returned
  by it no longer counts as responded, so it reaches no render hooks; the
  value a closure returns and the outermost call an arrow function returns
  still do (#132).
- `toResourceCollection()` whose resource is guessed reaches the resource's
  constructor as well as its item hooks, like `UserResource::collection()`
  does (#133).
- A base property that every subclass constructor assigns from a
  concrete-typed parameter now narrows to that class inside the subclass, so a
  changed implementation no longer reports every sibling's callers as its
  consumers (#134).
- A method inherited from a base class that calls an overridable method on
  `$this` no longer fans out to every subclass's override: a caller in a final
  subclass whose own override answers is not a consumer of a sibling's
  override (#135).
- `pin-project-lite` is off the yanked 0.2.18.

## [0.6.5] - 2026-12-02

### Fixed

- CI and release builds no longer fail when the binary cache cannot serve or
  accept a store path: Nix builds the missing path instead, and a failed cache
  push no longer fails a job whose checks passed. 0.6.4 could not publish its
  artefacts for that reason, so the binaries for the 0.6.4 fixes ship here.

## [0.6.4] - 2026-12-02

### Fixed

- `opcov gate` no longer counts `MatchNoArm` on an exhaustive `match` whose
  subject is `$object->property`, where the object's class is declared in the
  same file and the property is typed as the enum (#126).
- `opcov consumers` resolves a method call on a closure or arrow parameter by
  the parameter's declared class instead of by bare method name, so
  `fn (SavedDownloadSourceFolder $folder) => $folder->toArray()` no longer
  counts as an unrelated `BrandGuideResource::toArray` (#128).
- A changed statement in a provider's `boot()` no longer reports every call
  that reaches something the provider registers: a registration's consumers
  are found only for a change that touches the registered closure or method
  (#129).
- A `JsonResource` that is constructed, made or collected but never returned
  no longer reaches its render hooks (`toArray`, `with`, ...); a resource
  returned from a route action still does (#130).

## [0.6.3] - 2026-12-01

### Fixed

- `opcov consumers` no longer reaches every changed constructor from
  `new $class(...)` on an undetermined class: only constructors the call's
  arguments can call (enough arguments for the required parameters, object
  arguments PHP accepts for the declared types) are reached (#118).
- `opcov gate` lists `MatchNoArm` as cannot-be-taken when the `match` subject
  is the value of `Class::method()`, `self::`/`static::method()` or
  `$this->method()` declared to return exactly the enum whose every case the
  arms name, directly or through a variable assigned once from that call
  (#120).
- `parent::collection()` (and `parent::make()`) in a resource's own static
  method collects that resource, not every `JsonResource` (#121).
- An untyped parameter of a literally named macro closure is narrowed to the
  object classes the macro's call sites pass, so a response macro that
  renders `$data instanceof JsonResource` no longer consumes every
  resource's `toArray` (#121).

## [0.6.2] - 2026-12-01

### Added

- `opcov consumers` and `opcov graph` model the code a Laravel 13
  application runs without a visible call, so a change to it has consumers
  (epic #74). Each edge follows Laravel's own source; what the source does
  not decide is reported as `possible`, `by name` or an unresolved use,
  never guessed:
  - event listeners from every registration form (`subscribe()`, `$listen`,
    `Event::listen`, discovery, cached event maps, wildcard, string and
    `eloquent.*` events, functions and closures);
  - first-class, array and string callables, `__invoke`, `__toString`,
    `jsonSerialize`, property and method magic, `ArrayAccess`, iteration,
    `count`, `clone`, serialization hooks, `__destruct` and string coercion;
  - `routes/`, `bootstrap/`, `config/`, migrations and every file the
    application or a registered provider loads, as scripts, with a static
    route table read from them (groups, resources, middleware aliases and
    groups);
  - route middleware and controller constructors as route entries, global
    middleware as `every_request` entries, and `consumers --routes`;
  - container bindings in every form, typing `app()`, `make()`, `$app['key']`,
    injected parameters and facades, from the providers Laravel registers,
    package providers included;
  - Eloquent builders, collections and attribute types; scopes, accessors,
    mutators, casts, relations (properties and relation strings), global
    scopes, boot and initialize methods, model events, factories and
    pruning;
  - FormRequest hooks, rule objects and validator extensions, exception
    hooks and handlers, `Responsable`, API resources;
  - every hook the queue calls on jobs and queued listeners, and command
    lifecycle hooks;
  - mailable, notification, notifiable and broadcast hooks;
  - Gate abilities and policies from every check form, `can:` middleware
    included;
  - providers' `register`/`boot`, macros, mixins, Manager drivers, config
    callbacks and exception callbacks as entries;
  - Blade templates and Livewire components, compiled as Laravel and
    Livewire compile them and searched with typed view data; `view <name>`
    targets;
  - HTTP calls and mock expectations in PHPUnit and Pest tests;
  - spatie/laravel-data and laravel/mcp.
- `opcov consumers --tests` indexes the `autoload-dev` sources, served and in
  process.
- `opcov gate` proves a `foreach` over `$this->m()` non-empty through every
  return path of every method the call can reach, guards included, and says
  which return it could not prove when the loop is still held.
- `opcov serve --routes` builds the served index from Laravel's route table.
- Uses opcov cannot type (a receiver of unknown type, a member name the
  source does not spell) are reported apart as unresolved uses (text
  heading, JSON `unresolved_uses`, graph `untyped_uses` risk) and are no
  longer consumers, searched further or gated.
- Undecided interface or abstract dispatch is marked `possible`
  (`dispatched` in JSON) and is still searched and gated; strategies set
  through setters, constructor injection and container bindings narrow it.
- Typed receivers: the authenticated user from `config/auth.php`, return
  types inferred from method bodies (and refined for bare generic returns),
  model event closures, closures rebound by macros, drivers and
  `Closure::bind`, and Pest closures as their TestCase.
- `opcov gate` proves loops over chunk callbacks' rows and over keys plucked
  from them through foreign keys read from the migrations.

### Changed

- `--routes` expects `php artisan route:list --json -vv`; without `-vv` a
  middleware group is not expanded and the run stops and says so.
- Loads opcov cannot evaluate are reported under their own `unresolved` key
  and heading, not under `untyped`.
- The scan cache format changed; the first run rebuilds the cache.
- Protected members are used only from inside their class hierarchy.
- `opcov serve` re-derives every inferred and framework fact after a body
  edit; only a service-provider edit rebuilds.
- Analysis runs on a dedicated thread pool sized for mago's recursion caps.

### Fixed

- `opcov gate` no longer fails a `for` loop that cannot run zero times
  because its first check holds on constant bounds
  (`for ($i = 1; $i <= self::MAX; $i++)` with `MAX = 3`). The start and the
  bound must be constant expressions the analyzer resolves to one integer;
  the loop is listed with `because` (`its bounds are constant: 1 <= 3`). A
  start that fails the check, a variable or late-bound bound, or more than
  one condition still counts.
- A private method, property or constant is used only from its own class
  (and, for a trait's private member, the trait and the classes using it),
  instead of by every same-named call or read elsewhere. The framework never
  calls a private method: a subscriber's private helper no longer counts as
  a listener for the class of its first parameter, and a private `handle` is
  no job or command entry point.
- `opcov consumers` no longer counts a method call or property read on a
  receiver of unknown type (`mixed`, `object`, an untyped return or
  parameter) as a consumer of every changed member of that name: it is
  reported as an unresolved use. A consumer reached only through a framework
  registration the source does not decide is marked `by name` (`[depth N, by
  name]`, JSON `resolution`); it is not searched to the next depth, and
  `--format files` and `opcov check` leave it out of the gate, saying on
  standard error how many they left out. A changed `update()` no longer pulls
  every `->update()` in the app, and its callers, into the gate.
- `new $class()` where `$class` comes from an abstract, interface or
  overridden method returning `::class` constants matches only those classes'
  constructors, not every changed constructor (#103).
- A call to a scope by its public name is a consumer of the `scopeX` method,
  with Laravel's precedence for real methods, macros and relation resolvers.
- `app('auth')`, `app('db')` and similar keys resolve to their services
  instead of the facade class, and `app('redis')` to the `RedisManager`.
- `opcov gate` and `opcov doctor` document only the formats they accept.

## [0.6.1] - 2026-11-30

### Added

- `opcov gate` accepts `// opcov: non-empty <reason>` on the line a loop
  starts, and types every other `foreach` that no test ran zero times with
  the project's analyzer: a loop over a value declared non-empty anywhere
  (a parent class, a trait, another file, a `$this->` call in a closure, a
  union of non-empty arrays) is listed with `because` instead of failing the
  gate. A running `opcov serve` answers when available. A marker without a
  reason, with an unknown directive, or on a line where no single loop
  starts is a finding, so a marker cannot outlive its loop.

### Fixed

- Every link of a repeated chained property read (`$x->a->b`, `?->`
  included) binds to its declared class instead of matching same-named
  properties on other classes.
- A repeated read of a property through a typed variable binds to the
  declared class instead of matching every class with a property of that
  name.
- `new $class()` binds to the classes a function or method returns when
  each of its return expressions is a `Foo::class` constant, a `match` or
  ternary of them, or a local variable holding one, instead of matching
  every changed constructor. An overridable method takes the union over its
  overrides.
- `opcov gate` no longer fails on the `MatchNoArm` outcome of a `match`
  without `default` whose arms name every case of the subject's enum (`$this`
  in the enum, an enum-typed parameter or property, or an `@var` variable);
  it lists the outcome as one no value can take. A missing case, or a case
  the enum gains later, counts again.

## [0.6.0] - 2026-11-28

### Added

- `opcov graph --base <revision> [--head <revision>]` describes a change
  from git without a checkout: the diff is git's from the merge base, and
  the head's PHP sources are read with one `git cat-file --batch`.
  `--link-template` links each member in the markdown to its lines at the
  right commit, and docs/cli.md has a GitHub Actions workflow that posts the
  summary on every pull request.
- `opcov graph` asks a running `opcov serve`, which describes the change
  against its warm head index: a 59-file change in an 8,881-file Laravel
  application takes 2.0 s instead of 3.0 s, with the same output.
- A changed script in the graph carries the changed lines outside its
  functions.

### Changed

- A member a trait calls on `$this`, `self::` or `static::` but only its
  using classes declare has the type they declare, instead of matching by
  name.
- An untyped private or protected property has the types written to it when
  every write is a typed parameter, `new Foo` or `null`.
- A method a model forwards to its builder binds its parameters to the model,
  so the closure in `Post::chunk(100, fn ($posts) => …)` gets a collection of
  `Post`.
- On a 59-file change in a large Laravel application these three take the
  name-only uses in the graph from 480 to 325.
- A trait's uses are resolved once and specialised for each using class when
  they are matched, instead of once per using class: `graph --tests` on that
  application takes 6.6 s and 4.4 GB instead of 11.3 s and 8.4 GB.

### Fixed

- `opcov serve` rebuilt its index whenever a PHP file it never reads changed,
  such as a translation in `lang/`; such a file is now ignored.
- `opcov graph --routes` reported a route as broken when its controller is
  vendor code the index did not read. A route is broken only when the index
  has the controller without the method, or when the autoload maps put the
  missing controller in the project's sources.

## [0.5.0] - 2026-11-28

### Added

- `opcov graph` describes a PHP change for review tools as one JSON graph:
  the members the diff changes and the code that uses them, on both the base
  and the head side of the diff, with each member marked added, removed,
  modified or unchanged and each call kept, added, removed, or resolving to
  the member only on one side from code the diff does not touch. The base
  side is rebuilt from the working tree and the diff alone, so a removed
  member's callers are found without a second checkout. A file the change
  cannot affect is analysed once for both sides. On an 8,881-file Laravel
  application a ten-commit branch takes 4.4 s.
  - **Review data:** a modified member is `signature_changed`,
    `body_changed` or `formatting_changed`, compared as PHP tokens. Every
    edge and node says whether types prove it or it was matched by name.
    Each changed member carries its hunks on both sides and its impact: the
    callers that reach it, the proven ones, and their entry points.
  - **Entry points:** routes from `php artisan route:list --json`
    (`--routes`), console commands, queued jobs, event subscribers, model
    hooks, and PHPUnit and Pest tests (`--tests`).
  - **Coverage:** with a baseline report (`--report`), each member at the
    base gets its line and branch coverage and the tests that reached it.
  - **Risks:** untouched code that stops or starts reaching a member,
    untouched callers of changed signatures, uses matched by name, routes
    whose method is gone, and members no test reached.
  - `--format markdown` summarises all of it for a pull request comment.

### Changed

- The index builds the Eloquent facts of its models in parallel, so
  `opcov consumers` on an 8,881-file Laravel application takes 3.5 s instead
  of 3.8 s, with the same results.
- A search no longer analyses a file that names a target only as a variable
  (`$name`); `Class::$name` still counts as a use of a static property.

### Fixed

- `opcov consumers` matched every `$this->property` read by name, as if its
  receiver's type were unknown, so a property of one class was used by every
  class with a property of that name. `$this` is now the class the code runs
  in. On an 8,881-file Laravel application a 59-file change has 281
  consumers at depth 2 instead of 549.
- `parent::` in a trait resolves to the parent of each using class instead
  of matching by name.
- `Foo::run()`, `self::`, `parent::`, `new Foo` and class constants bind to
  the member their lookup finds, not to the overrides in subclasses:
  `parent::__construct()` no longer uses every sibling's constructor.
- A receiver whose type is only partly known (`Account|iterable`) matched by
  that part alone, missing the uses through the rest; the rest now matches
  by name. A receiver narrowed by a structural check (`method_exists`) keeps
  its class.

## [0.4.0] - 2026-11-26

### Added

- `opcov consumers` and `opcov serve` keep a cache of the project's index
  in `.opcov/index.cache`, so a search without a running server parses only
  the files that changed since the last one: a project file is reused while
  its content is the same, a vendor file while `composer.lock` is the same.
  On an 8,880-file Laravel application, a second search executes 22 G
  instructions instead of the first one's 44 G, with the same results, and
  leaves the cache file untouched. Each entry is LZ4-compressed, so that
  cache takes 40 MB instead of 98 MB. Its bytes depend only on the tree and
  the opcov build, so two cold runs write identical files that can be
  compared or stored by hash. A cache from another opcov build is ignored and
  a corrupt one is rebuilt.

### Changed

- The opcov CLI allocates memory with mimalloc. The released static Linux
  build used musl's allocator, which made a search on an 8,880-file Laravel
  application take 9.7 s instead of 3.5 s.

## [0.3.1] - 2026-11-26

### Fixed

- `opcov serve` no longer rebuilds its index in a loop while nothing
  changes. It queued every file watcher event, including the opens and reads
  of a rebuild, so reading `composer.json` or `vendor/composer/` triggered
  the next rebuild. Reads and metadata changes are now ignored, and a
  Composer file or `config/app.php` rebuilds the index only when its content
  differs from the one indexed.
- `opcov serve` resolves the project root to its real path, so file events
  for a root reached through a symbolic link (on macOS, the temporary
  directory) match the indexed sources instead of rebuilding the index.
- `opcov serve` accepts socket paths up to the platform's limit (103 bytes
  on macOS, 107 on Linux) instead of refusing any over 100.

## [0.3.0] - 2026-11-26

### Added

- `opcov serve` keeps a project's PHP index warm and follows edits: a body
  edit updates the index in place, any other change rebuilds it. While it
  runs, `opcov consumers` asks it, so a depth-2 search on a large Laravel
  application takes 20–40 ms instead of 5–7 s, with the same results.
  `--no-serve` searches in process.
- `opcov check` checks a change in one command and without git: it diffs
  the project's PHP files against its snapshot of the last check, runs the
  tests that reach the change through the given test command, stitches the
  run into the report, and gates the changed functions and their consumers.
  It starts `opcov serve` in the background when none runs, and
  `opcov serve --idle-timeout` stops a server nobody queries.

### Changed

- `opcov consumers` analyses each file at most once per run, however many
  depth levels search it, and only when it names a target as a whole word.
  On a large Laravel application a depth-2 search takes 35–43% fewer
  instructions.

### Fixed

- `opcov consumers` no longer skips a file the analyzer fails on: its uses
  are matched by name and the file is listed under `untyped`.
- Reading a project accepts an empty Composer autoload map.

## [0.2.0] - 2026-11-25

### Added

- `opcov consumers` finds the code that uses changed PHP members in process
  with mago, without running PHP. A use is matched by the receiver's type,
  including the code the framework calls: queued jobs, event subscribers,
  model events and console commands. The hooks come from the code itself:
  observers, `static::<event>()` closures, `$dispatchesEvents` and command
  names, so a request names only the changed members.
  - **Diffs and depth:** `--diff` takes the changed members from a diff,
    `--depth` follows the call graph level by level, and `--format files`
    lists the consumers for `opcov gate --files @-`.
  - **Laravel:** the types Laravel resolves at runtime are declared to the
    analyzer: model builders and static forwarding, scopes, dynamic wheres,
    relation properties, facades and root aliases.
  - **Indexing:** only the vendor code the project reaches through Composer's
    autoload maps is indexed.

### Fixed

- `opcov\get_debug_info()` keys the functions of `eval()`'d code by the
  entry's reported name, with its `#<digest>` suffix, as `opcov\executable()`
  and the report do; it left the suffix out of `{main}`, so the two did not
  match.

## [0.1.4] - 2026-11-25

### Fixed

- `opcov doctor` reports a ZTS PHP as ZTS. It compared `PHP_ZTS`, a bool on
  every supported PHP, with `1`, so the printed runtime and the JSON
  `runtime.zts` always said NTS.

## [0.1.3] - 2026-11-25

### Added

- `opcov stitch` lays a run of the tests a change reaches over the baseline
  report and writes the report a run of every test on the branch would write.
  `opcov impact --whole-files` selects the tests it needs: also those that ran
  a changed file. It refuses unbounded changes, a partial run without a
  selected test, a baseline test left with hits in a changed file, and reports
  of another tree.

## [0.1.2] - 2026-11-25

### Added

- `opcov impact` reads a baseline report and a diff, shows the baseline
  coverage of every changed function and the tests that reached it, and
  selects the tests that must run to measure the change, as text, JSON or a
  PHPUnit/Pest `--filter` expression. It rebuilds each changed file's base
  version from the diff and refuses a baseline whose hashes do not match, and
  it exits 1 for changes coverage cannot bound (declarations outside function
  bodies, test helpers, non-PHP files).

- Every release carries the `opcov` command as a native binary for x86_64 and
  aarch64 Linux (static, any libc) and macOS arm64, with checksums and
  attestations. `opcov/phpunit` is now an optional Composer plugin that
  downloads and verifies the binary for its version and installs it as
  `vendor/bin/opcov`, which also fetches it on first use when the plugin is not
  allowed.

### Changed

- The diff parser of `opcov gate` reads git's rename, copy, new-file,
  deleted-file and binary headers, so a rename without content changes and a
  binary file are recognised instead of skipped silently; the functions it
  checks are unchanged.

## [0.1.1] - 2026-11-24

### Fixed

- The aarch64 musl archives did not load in the official Alpine PHP images
  (`Error loading shared library libgcc_s.so.1`). The musl builds now link
  libgcc statically, so `opcov.so` depends on musl's libc only, and every musl
  archive is loaded in a clean official image before it is released.
- Hash-table access in the extension no longer dereferences a pointer that may
  be null (CodeQL `rust/access-invalid-pointer`).

### Added

- Pest 5 support in `opcov/phpunit`, tested alongside Pest 4 and PHPUnit 12/13.
- `opcov/phpunit` is published on Packagist from the read-only split
  `stubbedev/opcov-phpunit`; `opcov/opcov` installs with `pie install`, which
  every release now smoke-tests on x86_64 and aarch64 Linux (glibc, musl, ZTS)
  and macOS arm64.

## [0.1.0] - 2026-11-24

First release: opcode-level line, branch-outcome and loop coverage for PHP
8.4, 8.5 and 8.6 (NTS and ZTS) on Linux (glibc and musl, x86_64 and aarch64)
and macOS arm64.

### Added

- **The extension** (`opcov.so`), on opcov's own Zend bindings (bindgen over
  the target PHP's headers plus a C shim). Fire-once probes are swapped into
  opcode handlers and restore the real handler once they have seen everything,
  so measured code returns to full speed; HYBRID, CALL and TAILCALL VMs.
- **Coverage:** executable lines (PCOV's rules); every outcome of every
  branching construct (`if`/`elseif`/`else` including the implicit `else`,
  `&&`/`||`/`and`/`or`, `??`, `??=`, `?:`, `?->`, `match` arms including
  jump tables and no-arm, `switch` cases and default, `catch`, `finally` from
  normal flow and from an exception); loops that never ran zero times or never
  ran twice, for `foreach` (arrays, iterators, generators), `for`, `while`,
  `do`-`while`, including loops that only continue through a `catch`.
  `docs/branch-semantics.md` defines every outcome.
- **Collection API:** `\opcov\start()`, `stop(?string $test)`, `reset()`,
  `executable()`, `write_report()`, `ensure_can_collect()`, `get_status()`,
  `get_debug_info()`, with per-test attribution whose cost scales with the
  probes that fired.
- **File selection** (`opcov.collect_paths`, `opcov.exclude_paths`,
  `opcov.exclude_pattern`), decided once per compiled file; unselected files
  run as without opcov.
- **The canonical report** `opcov-report/1` (`docs/report-schema.md`),
  streamed by one writer and reader, with lossless encoding of names and paths
  that are not UTF-8, sha256 of every measured source, and one entry per
  distinct `eval()`'d source.
- **The `opcov` CLI:** `merge` (byte-reproducible, bounded memory), `convert`
  (lcov, Clover, Cobertura, HTML), `gate` (changed-code coverage from a diff,
  with exit codes for CI) and `doctor` (environment self-test and source
  mapping check). `docs/cli.md`, `docs/gate.md`.
- **Source mapping** of outcomes to constructs and exact spans through
  mago-syntax (99.94% of outcomes on a 4.97M-line corpus).
- **`opcov/phpunit`** for PHPUnit 12/13 and Pest 4: an extension, a launcher
  that sets the INI from PHPUnit's `<source>`, paratest support, a PHPUnit 13.3
  coverage driver with branch coverage, and a `.cov` converter.
  `docs/phpunit.md`.
- **Refusals with stable codes** for every unsupported setup (OPcache
  optimizer, JIT, file cache, preload, protected memory, OPcache under a
  shared SAPI, Xdebug or PCOV in coverage mode), each with an entry in
  `docs/troubleshooting.md`; per-file failures skip only that file.
- **Packaging:** release archives named for PIE, Docker layer images, Nix
  packages and an overlay. `docs/install.md`.

### Performance

Instructions relative to no coverage (`docs/benchmarks.md`): about 1.02x on a
Laravel package suite and 1.48x on Carbon's suite with full line, branch and
loop coverage, below PCOV's line-only overhead; on a real branch the
changed-code gate's coverage step is about 314x faster than Xdebug path
coverage. On a 4.97M-line corpus, compiling with every file selected takes
about 1.6x plain compilation (`docs/scale.md`).

[Unreleased]: https://github.com/stubbedev/opcov/compare/v0.8.4...main
[0.8.4]: https://github.com/stubbedev/opcov/compare/v0.8.3...v0.8.4
[0.8.3]: https://github.com/stubbedev/opcov/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/stubbedev/opcov/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/stubbedev/opcov/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/stubbedev/opcov/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/stubbedev/opcov/compare/v0.6.13...v0.7.0
[0.6.13]: https://github.com/stubbedev/opcov/compare/v0.6.12...v0.6.13
[0.6.12]: https://github.com/stubbedev/opcov/compare/v0.6.11...v0.6.12
[0.6.11]: https://github.com/stubbedev/opcov/compare/v0.6.10...v0.6.11
[0.6.10]: https://github.com/stubbedev/opcov/compare/v0.6.9...v0.6.10
[0.6.9]: https://github.com/stubbedev/opcov/compare/v0.6.8...v0.6.9
[0.6.8]: https://github.com/stubbedev/opcov/compare/v0.6.7...v0.6.8
[0.6.7]: https://github.com/stubbedev/opcov/compare/v0.6.6...v0.6.7
[0.6.6]: https://github.com/stubbedev/opcov/compare/v0.6.5...v0.6.6
[0.6.5]: https://github.com/stubbedev/opcov/compare/v0.6.4...v0.6.5
[0.6.4]: https://github.com/stubbedev/opcov/compare/v0.6.3...v0.6.4
[0.6.3]: https://github.com/stubbedev/opcov/compare/v0.6.2...v0.6.3
[0.6.2]: https://github.com/stubbedev/opcov/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/stubbedev/opcov/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/stubbedev/opcov/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/stubbedev/opcov/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/stubbedev/opcov/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/stubbedev/opcov/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/stubbedev/opcov/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/stubbedev/opcov/compare/v0.1.4...v0.2.0
[0.1.4]: https://github.com/stubbedev/opcov/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/stubbedev/opcov/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/stubbedev/opcov/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/stubbedev/opcov/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/stubbedev/opcov/releases/tag/v0.1.0
