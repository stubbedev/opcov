# Gating a change on coverage

`opcov gate` checks the functions a change touches against the coverage of a
test run: lines no test ran, branch outcomes no test took, and loops that no
test ran zero times or two or more times ([cli.md](cli.md#opcov-gate)). This
page shows how to run it in CI, compares it with a traditional gate built on
Xdebug's branch and path coverage on a real branch, and says which rules of
such a gate become plain coverage checks with opcov and which stay
mutation-based.

## Running the gate in CI

The gate needs two inputs: the canonical report of the test run and the
changed lines.

1. Install the extension ([install.md](install.md)) and the PHPUnit package
   (`composer require --dev opcov/phpunit`), and register the extension in
   the PHPUnit configuration with the report as `output`
   ([phpunit.md](phpunit.md#register-the-extension)):

   ```xml
   <extensions>
       <bootstrap class="OpCov\PHPUnit\Extension">
           <parameter name="output" value="build/opcov.json"/>
       </bootstrap>
   </extensions>
   ```

2. Run the tests through the launcher, which turns `<source>` into the opcov
   INI settings ([phpunit.md](phpunit.md#with-the-launcher)):

   ```sh
   vendor/bin/opcov-phpunit vendor/bin/phpunit
   ```

3. Diff the branch against the commit it forked from and gate on it. Use the
   merge base (`origin/main...HEAD`, three dots), so commits that landed on
   `main` since the fork are not counted as changes of the branch; fetch enough
   history for the merge base to exist (`fetch-depth: 0` in
   `actions/checkout`). Run the gate from the directory the report's paths are
   relative to (the working directory of the test run, unless the extension's
   `root` parameter says otherwise), or pass that directory with `--base`:

   ```sh
   git fetch origin main
   git diff -U0 origin/main...HEAD | opcov gate --report build/opcov.json --diff -
   ```

   Exit code 0 passes, 1 means findings, 2 means the gate could not run (an
   unreadable report, a source file that changed after the test run). Add
   `--format json` for a machine-readable result.

With paratest, every worker writes its own report and `opcov merge` joins
them before the gate ([phpunit.md](phpunit.md#parallel-runs-with-paratest)):

```xml
<parameter name="output" value="build/opcov.{TEST_TOKEN}.json"/>
```

```sh
vendor/bin/opcov-phpunit vendor/bin/paratest -c phpunit-paratest.xml -p 8
opcov merge build/opcov.*.json -o build/opcov.json
git diff -U0 origin/main...HEAD | opcov gate --report build/opcov.json --diff -
```

Pest 4 reads the same PHPUnit configuration: run
`vendor/bin/opcov-phpunit vendor/bin/pest` (or `--parallel`, with the
`{TEST_TOKEN}` output and `opcov merge`).

A GitHub Actions job:

```yaml
gate:
  runs-on: ubuntu-latest
  steps:
    - uses: actions/checkout@v4
      with:
        fetch-depth: 0
    - run: composer install --no-interaction
    - run: vendor/bin/opcov-phpunit vendor/bin/phpunit
    - run: git diff -U0 "origin/${{ github.base_ref }}...HEAD" | opcov gate --report build/opcov.json --diff -
```

### Files no test loads

The extension measures the files PHP compiles during the run, so a changed
file that no test loads is not in the report. The gate fails on it (exit code
1) when the run would have measured it, that is when it is a `.php` file below
the report's `collect_paths` and below none of its `exclude_paths`: it is
reported as "never loaded by any test" with its changed lines, and counts as
one finding. php-code-coverage does the same by default
(`includeUncoveredFiles`), so an Xdebug-based gate fails on the same files.
The comparison below does not hit this, because the full suite loads every
changed file; running only `--filter ByteStringTest` leaves
`Slugger/AsciiSlugger.php` unloaded, which the Xdebug gate reports with 54
uncovered lines.

Changed files the run cannot measure (not `.php`, outside the collect paths or
excluded by an exclude path, outside the report's root, deleted) are listed
under "not in the report" and are not findings. A report with an
`exclude_pattern` is the one case the gate cannot decide, since the pattern is
a PCRE only PHP evaluates; such files are listed with that reason
([cli.md](cli.md#changed-files-the-report-does-not-contain)).

### Callers of changed members

The gate checks the functions the diff touches. A change to a method can break
its callers, which the diff does not touch; opcov builds no call graph, so pass
the callers you want checked as extra `--files path:start-end` entries. A
changed line selects a function when it lies in its signature, body or closing
brace; a line that lies only in the function's attribute list (the `#[...]`
lines before `function`) does not, since those carry no executable code. When an
attribute and the declaration share a line, the line still selects the
function, because a diff line carries no column. A run of deleted lines
immediately above the declaration is attribute-only when every removed line
lies inside a `#[...]` attribute, so deleting the last attribute selects
nothing; a removed run that also carries the signature still selects it.

### Outcomes the analyzer proves impossible

Some outcomes cannot be taken whatever the input, and a test cannot reach
them. The gate asks the analyzer (run over the changed files in the
Composer project) for the narrowed type at the outcome's site, the type the
value has at that point after every guard above it, and lists an outcome the
type rules out under "cannot be taken" instead of counting it:

| Outcome | Cannot be taken when |
|---|---|
| `IfTrue` / `IfFalse` of an `if`, `elseif` or ternary | the condition's type is always falsy / always truthy |
| `TernaryValue` / `TernaryFallback` of `?:` | the left side's type is always falsy / always truthy |
| `Evaluate` / `ShortCircuit` of `&&` and `and` | the left side's type is always falsy / always truthy |
| `ShortCircuit` / `Evaluate` of `\|\|` and `or` | the left side's type is always falsy / always truthy |
| `CoalesceFallback` / `CoalesceValue` of `??` and `??=` | the left side's type is never null nor undefined / always null |
| `NullsafeNull` / `NullsafeValue` of `?->` | the object's type is never null / always null |
| `MatchNoArm` | the subject's type is a finite set of values (`null`, `true`, `false`, enum cases, int and string literals) and every value has an arm |

A nullable `bool` subject has three values, `null`, `true` and `false`; a
nullable enum has `null` and each case; `Enum::from()` returns the enum and
`Enum::tryFrom()` the enum or `null`. An object is always truthy. An Eloquent
attribute is typed by the model's casts and accessors, so an enum cast reads
as the enum or `null`. The cast is assumed to hold at runtime, unless the
project calls `mergeCasts()` or `withCasts()` or writes to `$casts` anywhere,
or the model or a subclass declares an accessor for the attribute.

`??` is never proven for a value that may be unset at that point: an array
offset that may be missing, a `static` local, a static property, or a typed
property without a default value or a promoted constructor parameter, since
reading an uninitialized property under `??` takes the fallback.

A lookup `$map[$key]` reads `null` when the key is missing, but the analyzer
types it as the map's value type. So no outcome, loop included, is proven from
an operand that reads an offset unless the key is a required key of a shape or
a list element the type lists as present, and the same holds for a variable
assigned from such a read in the same function (also by destructuring
`[$a, $b] = ...` or `foreach (... as [$a, $b])`, or through a property or
element written from it), or for a call of a method that returns such a read
(see below).

What may be null is tracked by depth: an array, a closure or an object built
from such a read is not null itself, only what is read out of it. So
`array_map(fn ($row) => $map[$row], $rows)` over a non-empty `$rows`, or the
literal `[$map['a'], $map['b']]`, is a non-empty list a loop over it is proven
by, while an element of it, like `$map[$key]` itself, proves nothing.

A missing key also leaves the function, so a type only a docblock gives is not
trusted for it: PHP rejects a `null` for a native type, not for a `@param`,
`@var` or `@return` tag. A parameter, a property of a project class (also an
`@property` tag or a type opcov inferred from its writes) or the return of a
project function or method (also an `@method` tag, or a type opcov inferred
from its returns) typed by anything but its native type proves nothing about
being null; when its native type is not nullable, the value is
proven non-null but what is read out of it, like the items of a
`Collection<int, File>`, is not. The same native-type rule holds for the
methods of an anonymous class and for the value a `set` hook receives (its
parameter's native type, or the property's when the hook names no type).

What vendor code hands project code is typed the same way. A type opcov gives
the parameters of a container binding, extender or resolving closure
(`function ($app)`, `function ($service)`), or a constructor parameter or
promoted property it narrows to what a binding or contextual binding gives,
proves nothing beyond its native type, as a docblock would; an event listener
or pipeline stage registered with vendor code keeps only its own native types.
What `unserialize()` or `igbinary_unserialize()` returns proves nothing at
any depth, whatever a `@var` tag says.

A builtin's array is not proven non-empty when an argument may be null or
coerced to a value that makes it empty: the count of `array_fill`, the length of
`array_pad` or `array_slice`, the string of `str_split`, the limit of `explode`.
An argument that cannot empty the array does not matter to a `foreach` over it:
the string of `explode`, the bounds and step of `range`, the length of
`array_chunk` (PHP throws below one) or the array of `array_pad` with a non-zero
length.

A vendor API is trusted as its stubs type it only while nothing that may be
null reaches it. A vendor call given such a value, or a callback that may
return one (a closure, or a first-class callable `$this->find(...)` of a
function typed by a docblock), returns what may be null too, unless its native
return type rules it out: a native scalar type (`string`, `int`, ...) returns
nothing of it, and another native non-nullable type, a stub return of `static`
or one generic over the stub's templates (`static<TKey, TMapValue>`,
`array<TKey, TValue>`) only holds it inside. So
`$items->map(fn ($k) => $map[$k])` is a collection whose items prove nothing,
and a `reduce()` over it that a docblock types `string` proves nothing either.

An untyped parameter of a closure passed to a call takes what the call is given
only when the callee is known to call the closure with it: the callback of
`array_map`, `array_filter`, `array_reduce`, `array_walk`, `usort` and the
other native functions that call back with their arguments, and a callable
parameter of Laravel's `Collection`, `LazyCollection`, `Enumerable` and the
query builder's chunk methods, as long as no subclass overrides the method.
Any other callee may store the closure and call it later with a value that may
be null, so such a parameter proves nothing.
A parameter the callable's stub types as generic over the class's templates,
such as the `Collection<int, TValue>` a query builder's `chunk()` passes, holds
what it is given inside: it is not null itself, but what is read out of it
proves nothing when the call is given something that may be null.

A method may store what it is given in its receiver, so a call given a value
that may be null leaves the receiver's elements possibly null:
`$types->push($map[$key])` makes the elements `each()` or a `foreach` hands
out prove nothing, as `$types[] = $map[$key]` does. A call on `$this` or
through `parent::`, `self::` or `static::` does the same to `$this`. Only a
method that it and every override of it declare `@pure` or
`@psalm-mutation-free` keeps its arguments out of its receiver. A callback
whose declared return type is one of the class's templates, as
`transform(callable(TValue, TKey): TValue $callback)` declares, may have its
results stored the same way, so `$types->transform(fn ($t) => $map[$t])`
leaves the elements possibly null.

PHP checks no element type, so the elements of a collection (an object that is
`Traversable`) are typed only by docblocks, and any code holding the object may
have pushed a lookup that missed into it. Two kinds of collection therefore
prove nothing about their elements, wherever they are read (`each()`,
`foreach`, `first()`, a templated property such as `$this->items`): one
without type arguments of its own, whose elements a class docblock fixes
(`@extends Collection<int, Type>`, also `$this` inside such a class or a native
`Pile $pile` parameter), and one a vendor property's docblock types. A
collection a function makes itself, such as `new Collection([...])` or a vendor
call's result (`User::all()`), keeps its elements while no code outside the
function can reach it: it loses them when it is passed to a project function,
method or constructor (or to a vendor one also given something that may be
null, or a callable that is not a closure written there), when a project
method is called on it, when it is stored in a property, a static property or
an object a parameter holds, when it is yielded, returned from a function that
also makes a closure it does not hand to a calling callee, or named by
`compact()`, and when `get_defined_vars()` or a variable variable reads it. A
variable assigned the collection, an array holding it, a `foreach` variable or
a callback parameter it is handed to is the same object, so what is pushed
through one reaches the elements read through the other.

A generic container that is not `Traversable` counts as a collection: any
class one of whose instance methods returns one of its templates, such as a
`Box` whose `get()` returns `TValue` or a `Registry` that extends `Repo<Type>`.
What such a method returns follows the rules above, so `$registry->find($id)`
proves nothing, while a `Box` a function makes keeps its value until it
escapes.

PHP checks a by-reference parameter's type only when the call starts, so a
variable passed to one holds whatever the callee wrote. A project function, or
a private or final method or one of a final class, declared in the same file is
followed into: the variable then may be null exactly when what the callee
writes may be, given what the caller passed in. Any other project callee, and a
call whose callee is not known (`$callback($value)`), may have written null; a
vendor callee is trusted unless something that may be null is passed to it.
`global`, `extract()` and a variable variable (`$$name = ...`, also passed to a
call) may overwrite a variable, so a variable of a function that uses them
proves nothing either.

A path only an untrusted type rules out is still taken. When `@param string $id`
is all that says `$id === 1` is false, `if ($id === 1) { $found = 1; }` leaves
`$found` unproven after it, and so does a branch or loop that such a type
makes always or never run. A variable compared with an untrusted value,
or checked by a project function's `@phpstan-assert`, keeps no type from that.
A check past the path proves again: after `if (empty($rows)) { return; }` a
`foreach` over the array `$rows` is entered whichever path was taken.

An integer that overflows becomes a float, and a decimal string used as an
array key becomes an integer. So the result of `+`, `-`, `*`, `/`, `**`, `++`,
`--`, `abs()`, `array_sum()` or `array_product()` that may leave the integer
range, and a key typed as a string that may be decimal, prove that they are not
null and whether they are truthy, but not what `is_int()`, `is_string()` or a
comparison answers. A `(string)` cast or a concatenation is a string again.

A conditional return type (`@return ($key is null ? null : string)`) proves
nothing outside PHP's own functions, a package's included: no declaration backs
the choice between its parts.

The narrowed type is otherwise the analyzer's: a tag narrows it like a native
type, for example `non-empty-list` on a native `array`. A method the class
declares natively is typed by its declaration, even when an `@method` tag of
the class names the same method with another type. A tag does type a method the
class inherits, unless the declaration contradicts it.

The outcome stays in the report and in the output with the type that proves
it (`impossible_outcomes` in `--format json`, each with `"by": "type"`, the
`type` and what the type is: `exhaustive`, `truthy`, `falsy`, `non_null` or
`null`), so a guard that changes later, or an enum that gains a case, counts
again. In the same way, the closing brace after a body whose last statement is
a call typed `never` cannot run and is listed under `unreachable_lines`
instead of as an uncovered line.

Typing needs the Composer project. Without one (no `composer.json`), no
outcome is proven and every outcome counts. When the project exists but cannot
be indexed, for example because `vendor/composer` is missing, the gate fails
with exit code 2 instead of guessing, and the error names the outcome that
needed typing and why the analyzer could not be run.

The gate also follows whether a Laravel collection or an array has rows:

| Code | What is proven |
|---|---|
| `Collection::isEmpty()` returned false, or `isNotEmpty()` true | the collection in that variable has at least one row, also when its class is `final` |
| the parameter of the closure that `chunk`, `chunkById`, `chunkByIdDesc` or `orderedChunkById` of a query builder or relation calls | a collection with at least one row |
| `chunk()` of a collection or a `LazyCollection` | each chunk has at least one row |
| on a collection with rows | `isEmpty()` is false and `isNotEmpty()` true, `count()` is at least 1, `all()` and `toArray()` return non-empty arrays, and `keys()`, `values()`, `map()`, `keyBy()`, `chunk()` with a size known to be positive and `groupBy('column')` return collections with rows; for `groupBy()` the items must be models whose attribute, in every subclass, never reads as an array |
| `first()` and `last()` without arguments on a collection with rows | a value of the item type, when the rows come from a query builder's `get()` or `chunk()`, are chunks or groups, or were made by `map()` with a closure whose result is trusted |
| `array_chunk()`, `array_map()`, `array_keys()` and `array_values()` of a non-empty array | a non-empty array |
| `array_slice($array, $offset, $length)` | non-empty when the known elements of the array reach past `$offset` and `$length` leaves one |
| `$rows[$key][] = $value` into an array that starts empty | every inner array is non-empty, until one is overwritten, popped or unset |
| a loop over what a method of the project returns, called in the loop or assigned to a variable first | non-empty when every implementation the call can reach returns a non-empty array: each override in a subclass, and in a trait each class that uses it |

A guard on a `LazyCollection` proves nothing, because every iteration runs its
source again. Any other method on a collection with rows, such as `filter()`, returns
one that may be empty.

`pluck('column')` on `Model::query()` gives integers or numeric strings (or
`null` for a nullable column) when the migrations make the column an integer and
none of them alters its table in a way that cannot be read, such as a table name
in a variable. The query may only filter, order or select literal columns, and
the model must read the column as it is stored: no cast, accessor, global scope,
other connection or overridden query method. Any other `pluck()` gives values of
no known type, as does one in a project that loads migrations from another
directory.

A collection is an object that other code may empty, so a variable keeps its rows
only until code runs that could reach it: a call or `new` other than the methods
above or a side-effect-free PHP function, a write to anything but a local
variable or array, a property read through `__get` or a hook, or reading
attributes of items whose class runs project code. A collection the function made
itself, with `get()` or one of the methods above, or that a query builder handed
to its closure, and that has not been assigned, passed or captured since, keeps
them across such code. Branches, loops, `switch`, `try` and `finally` keep only
what holds on every path that reaches a line.

A method of a collection class that the project overrides proves nothing on any
collection that may be of that class. A builder's chunk method proves nothing
when the project overrides it, when a macro may have replaced it, or when a scope
in the call chain is not declared to return a builder.

An arm that lists several conditions, on one line or across several, is one
arm: it counts as taken when any of its condition lines ran, and an untaken
one is listed once, on its first line, instead of once per line. The report
carries one `MatchArm` outcome per condition line, so the gate groups them by
`match` and arm before deciding.

### Loops that cannot run zero times

A loop no test ran zero times is a finding, but some loops cannot run zero
times: a `foreach` over a list that always has an element. The gate lists such
a loop under "cannot run zero times" (`loops_non_empty` in `--format json`,
with the reason in `because`) instead of counting it, when

- the loop's line carries a marker `opcov: non-empty <reason>` (see
  [Markers for facts about the data](#markers-for-facts-about-the-data)); it
  names the loop that starts on its line (the line of `foreach`, `for`,
  `while` or `do`);
- or the analyzer's narrowed type of the expression a `foreach` iterates
  cannot be empty (`"by": "type"`): every part of it is a non-empty array
  (`non-empty-list`, `non-empty-array`, a shape with a required key) or a
  collection proven to have rows as above. The type is the one at the
  loop, after every guard above it, so `if (empty($ids)) { return; }`,
  `$c->isEmpty()`, a chunk callback, a method whose every implementation
  returns a non-empty value, and the calls in the table above all prove a loop
  through the same rule. A method declared only `array` is typed by its `return`
  statements when every implementation is in the project and none takes a
  reference. A `foreach` over a variable the function takes a reference to
  (`&$items`, also in a closure's `use`) still counts, and so does a lookup
  `$map[$key]` unless `$key` is a required key of a shape, since a missing key
  reads `null` (see the lookup rule above);
- or a `for` loop's first check always holds (`"by": "bounds"`): its single
  condition compares the counter, whose last initialiser assigns it a constant
  integer, with a bound whose integer type makes the check hold for every
  value, such as `1 <= self::MAX` or `0 < $n` after a guard that made `$n`
  positive. `because` shows the check, such as `1 <= 3`.

Inside a loop the type is the one the analyzer settles on after every pass,
so a value an outer loop writes later does not prove an inner loop by its type
before the outer loop.

What the types cannot say still counts: a guard on a related value (an array
mapped from the iterated one, a difference of two guarded integers), that
every caller passes a parameter non-empty, or that a query finds a row. Those
need the marker. A loop that is not proven lists the iterated type, when there
is one, as `iterates` in JSON, without the `non-empty` a type claims but the gate
does not trust. `non-empty-string` does not count: `foreach` over a string runs
zero times.

Typing a loop needs the project's index, so the gate builds it only when a
changed function has a `foreach` or `for` loop that no test ran zero times,
also when the loop carries a marker, which is typed to tell whether the marker
is still needed. It indexes the Composer project at the report's
`paths.root` (or `--base` for a report with absolute paths), the way
`opcov consumers` does, and asks a running [`opcov serve`](cli.md#opcov-serve)
for that root instead when there is one. When the root has no `composer.json`, or the changed file
is not one of the project's autoloaded sources, the loop is not typed and
counts. A Composer project that cannot be indexed (missing autoload maps, an
unreadable file) is an error (exit code 2).

### Paths no test took

Every outcome can be covered while a combination of them is not: with
`$a ? 'a' : '-'` followed by `$b ? 'b' : '-'`, two tests cover all four outcomes and
two of the four paths. `opcov gate --paths <PERCENT>` holds every changed function
to a share of its feasible paths and lists the ones no test took, each by the
decisions that define it. The run needs
[`opcov.path_coverage=1`](configuration.md#opcovpath_coverage); a report without
paths is an error (exit code 2).

A path is the sequence of outcomes one call takes, with each loop run zero, one,
or two or more times ([how-it-works.md](how-it-works.md#paths)). The gate counts
them on the function's graph without listing them, so millions of paths in one
function are counted too.

A path is left out only when it is impossible:

- it takes an outcome the gate lists as "cannot be taken", or skips a loop it lists
  as "cannot run zero times", by type or by marker;
- it goes on after a call the analyzer types `never`, where the block of a
  decision ends with that call as a statement;
- it needs two answers from one variable that did not change in between:
  `$s === null` and later `is_string($s)` for a `?string $s`, `$a && $b` and later
  `!$a`, or `$k === 3` after the `match` arm for `1`;
- it needs an answer that the value assigned to the variable rules out:
  `if ($found)` when `$found = false` ran and the `if` around `$found = true` was not
  entered, or `if ($first)` after `$first = $k === 1` when `$k` was `2`.

The last two rules cover comparisons with literals and class constants, truth
tests, `is_*()`, `isset`, `empty`, `??`, `instanceof`, `match` and `switch` on a
local variable or parameter, and the conditions of `match (true)`, `match (false)`,
`switch (true)` and `switch (false)`. A value is followed from a statement that
assigns it, at the top of the function or of a branch of an `if`: a literal, a
condition, `new`, a closure, a cast or an array gives what is known about it. The
rules ignore a variable that is bound by reference, static or global, written
inside a loop, `switch` or `match`, or passed to a call whose signature is not in the
same class or PHP itself.

Properties, array elements, what a call returns and a value assigned by a `?:` or
`??` are not followed, so some listed paths cannot happen (`$id = $map[$key] ?? null`
falling back, followed by `if ($id)`). They count against the threshold, so 100% is
not always reachable. A path a test took that these rules call impossible stops the
gate with an error: a type or docblock the gate relied on is wrong, or the rule is.

When the combinations of variable states to follow exceed 65536, the function's
count is an upper bound, shown as "at most". The percentage is then too low, never
too high.

A function with thousands of paths fails every threshold. `--path-limit <N>`
exempts a changed function with more than `N` feasible paths from `--paths`. The
gate still names it with its path count and the limit, in text and JSON, and it
still counts for every other finding. For a count shown as "at most", the
bound is compared with the limit. A function whose paths could not be drawn has no
count and stays a finding. There is no default: choose the limit for your code
([an example](#results)).

### Markers for facts about the data

Some outcomes cannot be taken only because of a fact about the data that no
type states: a relation eager-loaded with the filter that selected its rows is
never empty, a list is non-empty because an earlier `count()` of the same
query was positive, a query on the ids a foreign key points at finds a row.
Such an outcome gets a marker, a `//` or `#` comment on the line where the
outcome's construct starts, with a required reason that is shown with the
outcome:

| Marker | Rules out |
|---|---|
| `opcov: non-empty <reason>` | the loop starting on the line running zero times |
| `opcov: impossible <Outcome> <reason>` | the named outcome of the construct starting on the line: an `if`, `elseif` or ternary condition, the left side of `?:`, `&&`, `\|\|`, `??`, `??=` or `?->`, a `match`, `switch`, `catch` or `finally` |
| `opcov: impossible <reason>` on a function's closing line | that line running, for a body that cannot fall off its end (it always throws or exits through a call the analyzer does not type `never`) |

`<Outcome>` is spelled as the gate prints it: `IfTrue`, `IfFalse`,
`TernaryValue`, `TernaryFallback`, `Evaluate`, `ShortCircuit`,
`CoalesceValue`, `CoalesceFallback`, `NullsafeValue`, `NullsafeNull`,
`MatchArm(1)` (arms count from 0), `MatchNoArm`, `SwitchCase(0)`,
`SwitchDefault`, `Catch`, `Finally` or `FinallyException`. A loop's outcomes
take `opcov: non-empty` instead. The outcome is listed under "cannot be taken"
with `"by": "marker"` and the reason (a loop under "cannot run zero times", a
line under "cannot run").

```php
foreach ($this->sheetsFor($file) as [$sheet, $title]) { // opcov: non-empty every file has a cover sheet
$owner = $file->owner ?? $this->fallbackOwner(); // opcov: impossible CoalesceFallback owner_id is a NOT NULL foreign key
```

When proving an outcome impossible needs reasoning about the database, a
second query or a runtime invariant, the answer is a marker, not a new gate
rule: the gate's own facts are only those true of a type or an API contract,
listed in the table above. The foreign-key `whereIn` rule, which read
the schema to prove that a query on the ids a chunk holds finds a row, is gone
for this reason; such a loop takes a marker.

A marker is a finding, listed under the function (`stray_markers` in
`--format json`), when the function around it changes and it does not
acknowledge exactly one outcome: it has no reason, its `opcov:` directive is
unknown, it names a loop outcome after `impossible`, no construct starting on
its line has the named outcome or a loop (it was removed or moved), several
do, or it names no outcome on a line that is not a function's closing line. A
marker on an outcome the analyzer's types already rule out is a finding too,
"the marker is redundant", with the proof, so markers do not outlive the fact
they stand for. So is a marker the coverage contradicts, "the marker is stale",
naming the tests: a test took the outcome it rules out, ran its loop zero
times or ran its closing line. Without a Composer project nothing is typed,
and a marker is taken as written unless a test contradicts it.

### Running only the tests the change can reach

The gate looks only at the changed functions, so only the tests that reach
them need to run. `opcov impact` picks them from a baseline report, a run of
the commit the branch starts from that the main branch's CI keeps anyway
([cli.md](cli.md#opcov-impact)):

```sh
git diff -U0 "$BASELINE_COMMIT" > branch.diff
status=0
filter="$(opcov impact --report baseline.json --diff branch.diff --ignore docs --format filter)" || status=$?
case "$status" in
  0) [ -z "$filter" ] || vendor/bin/opcov-phpunit vendor/bin/phpunit --filter "$filter" ;;
  1) vendor/bin/opcov-phpunit vendor/bin/phpunit ;;
  *) exit "$status" ;;
esac
if [ -f build/opcov.json ]; then
  opcov gate --report build/opcov.json --diff branch.diff
else
  opcov impact --report baseline.json --diff branch.diff --ignore docs --format json \
    | jq -e '[.changes[].functions // [] | .[]] | length == 0'
fi
```

Exit code 0 is a selection that bounds the change; exit code 1 means a change
the baseline cannot bound (a constant, a new method, a test helper, a non-PHP
file), and the full suite runs. A baseline of another commit is refused (exit
code 2), since it would choose the wrong tests.

An empty filter means no baseline test reached a changed function, so no test
reaches it on the branch either and there is no report to gate. The change
passes only when it changed no function at all (comments, whitespace, ignored
or never-loaded files); otherwise every changed function is uncovered, which
the last command turns into a failure and `impact`'s text output lists.

### A report of the whole branch

The filtered run's report covers only the selected tests. When a report of
the whole branch is needed too (coverage totals, an lcov or Clover upload, the
next baseline), select with `--whole-files` and stitch the run over the
baseline ([cli.md](cli.md#opcov-stitch)):

```sh
git diff -U0 "$BASELINE_COMMIT" > branch.diff
status=0
filter="$(opcov impact --report baseline.json --diff branch.diff --ignore docs --whole-files --format filter)" || status=$?
case "$status" in
  0)
    if [ -n "$filter" ]; then
      vendor/bin/opcov-phpunit vendor/bin/phpunit --filter "$filter"
      opcov stitch --baseline baseline.json --partial build/opcov.json \
        --diff branch.diff --ignore docs -o branch.json
    else
      cp baseline.json branch.json
    fi
    ;;
  1)
    vendor/bin/opcov-phpunit vendor/bin/phpunit
    cp build/opcov.json branch.json
    ;;
  *) exit "$status" ;;
esac
opcov gate --report branch.json --diff branch.diff
```

The whole-file selection is larger than the function selection: it also
reruns the tests that ran only the unchanged functions of a changed file. An
empty filter means no baseline test ran a changed file, so the baseline is
already the branch's report; it stays valid only if the change touched no
file the baseline measured, which an empty whole-file selection guarantees.

In GitHub Actions the baseline is the main branch's last report, uploaded as
an artifact with a file `commit` holding the commit it was built from;
download it (for example with `actions/download-artifact` and the run id of
that workflow run) and run the script above with
`BASELINE_COMMIT="$(cat baseline/commit)"`. Check out with `fetch-depth: 0` so
the commit exists.

## Comparison with an Xdebug-based gate

`tools/measure/gate/` runs a real branch of a pinned corpus project through
both gates and diffs their findings:

```sh
tools/measure/gate/gate collect --rounds 3   # run the suite without coverage, under Xdebug and under opcov, 3 times each
tools/measure/gate/gate compare              # diff the findings, print the table below
tools/measure/gate/gate compare --write-docs # and rewrite the results section of this page
```

- **The branch** (`tools/measure/gate/branch.json`): a range of commits of a
  project from `tools/measure/corpus.json`, whose head is the commit the
  corpus pins, so the pinned checkout and its locked dependencies run the
  changed code. The changed lines are `git diff -U0 base head`.
- **The Xdebug gate** (`tools/measure/gate/php/reference.php`): the test suite
  runs under Xdebug 3 with PHPUnit's own coverage, `--coverage-php
  coverage.cov --path-coverage`, as a traditional gate collects it. Xdebug is
  loaded from an INI file in `PHP_INI_SCAN_DIR`, as from `php.ini` in CI, so
  the child processes of process-isolated tests load it too. The
  reference script loads the serialized php-code-coverage object, parses the
  changed files with `nikic/php-parser`, selects the changed functions by the
  same rules as `opcov gate` (the innermost function around a changed line or
  around a run of removed lines that no new lines replace, plus the closures
  inside it) and reports per function
  the lines php-code-coverage counts as executable and not covered, and the
  branches never taken. A branch is Xdebug's notion: a basic block of the
  function, taken when any test executed it. php-code-coverage records hits
  per block, not per edge, so its reports show the blocks a test ran.
- **The opcov gate**: the same suite runs through the `opcov-phpunit` launcher
  with `OpCov\PHPUnit\Extension` added to a copy of the project's PHPUnit
  configuration; then `opcov gate --report opcov.json --diff branch.diff
  --format json`.
- **The diff of the findings**
  (`tools/measure/gate/php/src/Comparison.php`) matches the two gates per
  changed function:
  - lines: uncovered for both, or for one of them (then whether the other
    counts the line as covered or not executable);
  - every Xdebug branch never taken must be matched by an opcov finding: an
    uncovered line inside the block, or an unseen outcome on the line of the
    decision that leads into it, or the block is only reachable from other
    blocks that never ran. A block entered by an outcome opcov reports but
    excludes from verdicts (`Engine`: the `JMP_FRAMELESS` check of an
    unqualified call in a namespace; `LoopEnter`/`LoopSkip` of `foreach`) is
    an Xdebug-only finding explained by rule;
  - every unseen opcov outcome is on an uncovered line, leads into an Xdebug
    block that never ran, is a `??`/`?:`/`?->` side (Xdebug compiles no branch
    for `COALESCE`, `JMP_SET`, `JMP_NULL`), or is an edge whose target block
    ran through another edge (the implicit `else` of an `if`, the
    short-circuit of `&&`/`||` into a join block that the other operand also
    reaches, a loop exit): Xdebug's block-level view counts that block as
    taken;
  - loops never run zero times or never run two or more times are opcov-only
    by rule: Xdebug cannot express them;
  - an unseen outcome of a construct on a covered line whose outcomes were
    all never taken, on a line with a never-taken `Engine` outcome before it,
    is a copy of the construct in the `JMP_FRAMELESS` fallback (PHP compiles
    the arguments of an unqualified frameless call in a namespace twice); it
    is counted separately and needs an entry, because no test can take it.

  Every other difference needs an entry in
  `tools/measure/gate/explanations.json` (category, file, function, lines,
  reason). `compare` exits 1 on an unexplained difference or an entry that
  matches nothing.
- **Matching by line.** Xdebug's branch numbers are opcode indexes of an op
  array compiled with `EXT_STMT` and with jump tables, opcov's sites are
  indexes of an op array compiled without either, so the two are matched by
  line, not by opcode.
- **Timing.** Each coverage step is the whole PHPUnit run that produces the
  gate's input: no coverage (the baseline), Xdebug with path coverage writing
  `coverage.cov`, opcov writing `opcov.json`. The three run one after another
  in each round, under the same clean environment (OPcache off,
  `memory_limit=-1`), and the table reports the median wall-clock time of the
  rounds. The gate evaluations are timed separately.

### Results

<!-- gate:results:begin -->
Branch: the symfony/string 8.1 patch releases v8.1.0 to v8.1.10, `afd5944f4005..6c6110979c01` of [symfony/string](https://github.com/symfony/string) (2932 tests at the head). Versions: PHP 8.5.13, opcov 0.1.0, Xdebug 3.5.3, phpunit/php-code-coverage 12.5.x-dev@eb15ced29842, phpunit/phpunit 12.5.x-dev@0cc607272780; opcov built from commit c41de9bbf440 with uncommitted changes to crates/. Machine at the start of the collection: cpu Intel(R) Core(TM) i5-10400F CPU @ 2.90GHz, logical cpus 12, governor powersave, turbo on (intel_pstate), kernel Linux 6.18.64, memory 31.3 GiB, load average at start 2.32 1.35 1.20.

#### Coverage step, median of 3 runs

| step | median s | min s | max s | x no coverage | peak RSS MiB |
|---|---|---|---|---|---|
| no coverage | 1.0 | 1.0 | 1.1 | 1.00 | 77 |
| Xdebug path coverage, php-code-coverage `--coverage-php --path-coverage` | 370.8 | 368.0 | 382.4 | 362.47 | 781 |
| opcov, `opcov-phpunit` launcher and `OpCov\PHPUnit\Extension` | 1.2 | 1.2 | 1.9 | 1.16 | 84 |

Xdebug path coverage takes 313.8x as long as opcov.

Evaluating the gate from the finished coverage (median): `opcov gate` 0.025 s, the Xdebug reference gate 0.406 s (loading the `.cov` file).

#### Findings

35 changed functions checked by both gates. Xdebug's path coverage enumerated 14839 paths through them, 14699 never taken; opcov has no paths and they are not compared.

| finding | reported by | count | explained |
|---|---|---|---|
| uncovered line, both | both | 16 | agree |
| Xdebug branch never ran, opcov has an uncovered line in it | both | 18 | agree |
| Xdebug branch never ran, opcov has an unseen outcome into it | both | 7 | agree |
| Xdebug branch never ran, entered by an outcome opcov excludes from verdicts (`Engine`, `LoopEnter`/`LoopSkip`) | Xdebug only | 47 | by rule |
| Xdebug branch never ran, no opcov finding | Xdebug only | 2 | per entry |
| unseen outcome on a line no test ran | both | 2 | agree |
| unseen outcome into an Xdebug branch that never ran | both | 18 | agree |
| unseen `??`/`?:`/`?->` outcome (Xdebug has no branch) | opcov only | 5 | by rule |
| unseen outcome whose target block ran through another edge (Xdebug counts blocks) | opcov only | 9 | by rule |
| loop never ran zero times | opcov only | 9 | by rule |
| loop never ran two or more times | opcov only | 2 | by rule |

Differences explained per entry (`tools/measure/gate/explanations.json`):

| where | difference | reason |
|---|---|---|
| Resources/data/wcswidth_table_wide.php:12 {main}@Resources/data/wcswidth_table_wide.php | Xdebug branch never ran, no opcov finding (block at opcode 0, lines 12-1204, entered from line(s) none) | Xdebug 3.5.3 artifact: the file's only block (`return [...]`) ran in `ByteStringTest::testWidth#3`, the test both drivers attribute line 12 to, but Xdebug reports its branch `hit` as 0 because the file is `require`d from inside a method (`self::$tableWide ??= require ...` in `AbstractUnicodeString::wcswidth`). The same file required from top-level code reports `hit` 1. Not a coverage gap. |
| Resources/data/wcswidth_table_zero.php:12 {main}@Resources/data/wcswidth_table_zero.php | Xdebug branch never ran, no opcov finding (block at opcode 0, lines 12-1504, entered from line(s) none) | Same Xdebug artifact as wcswidth_table_wide.php: the only block ran in `ByteStringTest::testWidth#3` (line 12 covered for both drivers), required from `AbstractUnicodeString::wcswidth`, and Xdebug reports the branch as never hit. |

Verdict: every difference is explained. 0 unexplained difference(s), 0 stale explanation(s).
<!-- gate:results:end -->

What the run shows:

- **Speed.** The coverage step under opcov costs about as much as the test
  suite without coverage (1.16x); under Xdebug with path coverage it takes
  314 times as long as under opcov, far beyond the 10x target. No other
  measurement ran during the collection; the load average at its start
  includes the release build that preceded it. Peak memory follows the same
  pattern (84 MiB against 781 MiB).
- **Same set of functions.** Both gates selected the same changed functions
  (no "selected by one gate only" row).
- **opcov is as strict or stricter.** Every Xdebug finding is matched by an
  opcov finding, except the blocks behind `Engine` outcomes (the never-taken
  `JMP_FRAMELESS` fallback of unqualified calls like `str_contains()` in a
  namespace, which no test can take and opcov excludes from verdicts by
  design) and an Xdebug artifact on two data files. opcov's additional
  findings are the `??`/`?:` sides, `&&`/`||` short-circuits whose join block
  ran anyway, and loops never run zero or two or more times.
- **The frameless-call defect is gone.** The previous run (opcov built from
  fdf74e8dc0ad) had four unseen `??` outcomes and one uncovered line that
  came from the copy of an unqualified frameless call's arguments in its
  never-taken `JMP_FRAMELESS` fallback (same root as
  [#34](https://github.com/stubbedev/opcov/issues/34)). opcov now records
  the fallback copy's outcomes as twins of the frameless copy's and does not
  count lines only the fallback has
  ([how-it-works.md](how-it-works.md#compiling-a-file)), so those findings and
  their three explanations are gone and no row needs an opcov-defect entry.
- **Paths.** Xdebug enumerated 14839 paths through the changed functions, 14699
  never taken. `opcov gate --paths 100` on the same branch, in a separate run,
  measured the 32 changed functions that have code. 11 of them have every feasible
  path taken. With `--path-limit 50` four are named and not held:
  `UnicodeString::indexOfLast` (114 paths), `AbstractString::wordwrap` (1598),
  `AsciiSlugger::slug` (2088) and `AbstractUnicodeString::wcswidth` (26754157). The
  other 28 have 345 feasible paths, of which the suite took 133:

  | `--paths` | functions below it | untaken paths to test |
  |---|---|---|
  | 25 | 4 | 12 |
  | 50 | 10 | 69 |
  | 75 | 14 | 142 |
  | 100 | 17 | 212 |

  The tests for 25 can be written: calls with random strings, offsets and locales
  bring all 28 functions above it. Those for 50 cannot all be written. Every string of
  up to 7 characters over `.`, `a`, `b` and `c` takes 13 of the 43 paths of
  `quoteCharRanges`, which looks at most 3 characters ahead, so 30% is its
  maximum: the gate does not know that `$i + 3 < $n` means `$chars[$i + 1]` exists.
  `AsciiSlugger::createTransliterator` can take at most 7 of 19, because
  `$id = self::LOCALE_TO_TRANSLITERATOR_ID[$locale] ?? null` is followed by `if ($id)`. Use
  `--paths 25 --path-limit 50` here and read the listed paths; a higher share
  asks for tests that cannot exist.

### Cost of recording paths

The symfony/string suite above, on an Intel Core Ultra 7 258V with PHP 8.5.13:

| run | user-space instructions, median of 7 | x no coverage |
|---|---|---|
| no coverage | 4926 M | 1.000 |
| opcov | 5390 M | 1.094 |
| opcov, `opcov.path_coverage=1` | 5473 M | 1.111 |

The table counts instructions because other work kept the machine at a load of
about 20, which moved wall-clock times by more than the difference; the counts of
one run differ by less than 0.02% between repetitions. The report grew from 834 to
975 kB. The gate took 0.73 s of CPU time without `--paths` and 0.79 s with it
(median of 15).

## Migration notes

A traditional gate on Xdebug coverage combines a coverage threshold on the
changed code (lines, often branches, sometimes paths) with mutation testing
(Infection) for what coverage cannot see. With opcov, some of the mutation
rules become coverage rules, the coverage rules get stricter, and paths are
counted without the impossible ones.

### Rules that become plain coverage checks

| Traditional rule | Why it needed mutation testing or paths | opcov finding |
|---|---|---|
| The fallback of `$a ?? $b` (and `??=`) ran | Xdebug compiles no branch for `COALESCE`: the line is covered as soon as `$a` is evaluated. Only a mutant that removes the fallback, surviving, showed that no test reached it. | unseen `CoalesceValue` / `CoalesceFallback` |
| Both sides of `$a ?: $b` ran | Same, for `JMP_SET`. | unseen `TernaryValue` / `TernaryFallback` |
| `$o?->m()` met `null` | Same, for `JMP_NULL`: a mutant replacing `?->` by `->` survives when no test passes `null`. | unseen `NullsafeNull` / `NullsafeValue` |
| A loop ran with no element and with several | Xdebug's branches only say the body ran; a loop exercised with exactly one element covers every block. Boundary mutants (empty iterable, `<` to `<=`) or path coverage (a path through the back edge) showed the gap. | loop never ran zero times (`zero`), never ran two or more times (`second`) |
| The implicit `else` of an `if` ran | php-code-coverage counts blocks: the block after the `if` runs whenever the condition is true too, so it is taken without the condition ever being false. Path coverage showed the missing path. | unseen `IfFalse` |
| `&&`/`||` short-circuited and evaluated | The join block after the condition runs on both outcomes, so block coverage cannot tell which one happened. | unseen `ShortCircuit` / `Evaluate` |

A path-coverage threshold becomes [`--paths`](#paths-no-test-took), but not at the
same number: opcov leaves impossible paths out and counts loop iterations
differently. Paths grow exponentially with the decisions of a function, so a high
threshold holds only for small functions; `--path-limit` exempts the others. "No unseen outcome and no loop finding
in the changed functions" is the rule to start with.

The executable lines differ in two documented places
([branch-semantics.md](branch-semantics.md#executable-lines)): a line that
only consumes a multi-line expression is covered only when one of its own
operands ran, and a file that only declares has no executable line.

### Rules that stay mutation-based

Coverage says a test ran the code and took the outcome; it does not say a test
would fail if the code were wrong. These stay with mutation testing:

- **Whether a test fails on the other outcome.** A test that takes
  `CoalesceFallback` but asserts nothing about the result passes with the
  fallback replaced. opcov makes the precondition visible (the outcome was
  taken, by which tests); whether the assertion catches a change is the
  mutant's question.
- **Boundaries and operators inside one outcome.** `<` versus `<=`, an
  off-by-one in an index, a wrong arithmetic operator or a negated return
  value change no control flow and produce no outcome of their own.
- **Removed calls and statements.** Coverage cannot tell that deleting a call
  would go unnoticed.

The gate output lists, for every executable line of a changed function, the
tests that ran it (`lines` in `--format json`). Feed those tests to the
mutation step (for example Infection's `--filter` on the changed files and a
test-framework filter on the listed tests), so mutation testing runs only the
mutants of the change against only the tests that reach them.
