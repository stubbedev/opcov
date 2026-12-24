# How opcov works

opcov is a Zend extension written in Rust (`crates/opcov-ext`, on the bindings
of `crates/opcov-sys`). It measures code without rewriting it: it marks chosen
opcodes with a **probe**, a handler that records what happened and then puts
the opcode's real handler back. A line that has been seen runs at full speed
again until the next `reset()`. This is turbocov's mechanism, extended to
branch outcomes and loops. What the outcomes mean is in
[branch-semantics.md](branch-semantics.md); the binding choice and every engine
symbol used are in [ADR 0001](adr/0001-bindings.md); the outcome design and its
measurements are in [ADR 0002](adr/0002-outcome-probes.md).

```mermaid
flowchart TD
    A[module startup] -->|opcov.enabled=1| B[reserve op_array slot, register zend_extension for op_array_dtor]
    B --> C[first request: check conflicts, register probe handler for every opcode, wrap compile hooks]
    C --> D[PHP compiles a file]
    D --> E{selected?}
    E -->|no| F[real handlers, jump tables kept: runs as without opcov]
    E -->|yes| G[compiled without jump tables]
    G --> H[zend_build_cfg, classify edges, plan outcomes and loops]
    H --> I[restore real handlers, then put the probe label on probed opcodes]
    I --> J[code runs: a probe fires]
    J --> K[record hit, restore real handler once every role is done]
    K --> L["stop(): hits since start()"]
    L --> M["reset(): re-arm only the probes that fired"]
    M --> J
```

## Startup

At module startup opcov registers its INI settings and, only when
`opcov.enabled=1`, reserves an `op_array.reserved` slot
(`zend_get_resource_handle`) and registers a `zend_extension` whose only hook is
`op_array_dtor`. With `opcov.enabled=0` it does nothing else.

At the first request (not at module startup) opcov:

1. claims the current thread as the owner of the probes (ZTS, see
   [Limits](#limits));
2. reads the selection settings ([configuration.md](configuration.md)) and
   checks for conflicting setups (OPcache JIT, file cache, preload, optimizer,
   Xdebug coverage, PCOV); with a conflict it installs nothing and refuses
   collection ([troubleshooting.md](troubleshooting.md));
3. saves the user opcode handlers other extensions registered and registers
   its own probe callback for every opcode except `ZEND_USER_OPCODE`;
4. computes the **probe label** (below);
5. wraps `zend_compile_file` and `zend_compile_string`.

Every request also installs the probe label on the engine's own
`ZEND_HANDLE_EXCEPTION` opcodes, which run in each frame an exception passes
through.

Hooking at the first request rather than at startup means opcov wraps the
compile hooks of extensions that started before it, such as OPcache.

## The probe label

While a user handler is registered for an opcode, the VM assigns that opcode
the handler of `ZEND_USER_OPCODE`, which calls the user handler. opcov asks
`zend_vm_set_opcode_handler()` for the handler of a dummy `NOP` while its
handlers are registered: the address it gets back is the probe label. Writing
the label into any opcode's `handler` field makes that opcode call opcov's
callback the next time it runs; writing the saved real handler back removes
the probe. Probing and unprobing are single pointer writes.

The callback returns `ZEND_USER_OPCODE_CONTINUE` once it has restored the real
handler, so the VM re-dispatches the same opcode with it. While the probe must
stay (a branch source still waiting for an outcome), it forwards to the
previously registered user handler, or returns `ZEND_USER_OPCODE_DISPATCH` so
the real handler runs this once.

The engine self-test (`tests/phpt/engine/selftest.phpt`) proves the trick on
the HYBRID, CALL and TAILCALL VMs.

## Compiling a file

```mermaid
sequenceDiagram
    participant VM as PHP compiler
    participant O as opcov compile hook
    participant P as previous hook (OPcache)
    VM->>O: zend_compile_file(handle)
    O->>O: decide selection from opened_path or zend_resolve_path
    O->>P: compile, with ZEND_COMPILE_NO_JUMPTABLES if selected
    P-->>O: op array (pass_two gave every opcode the probe label)
    O->>O: fingerprint the compiled bytes
    O->>O: main code and its closures: real handlers, CFG snapshot, plan, probes
    O->>O: functions, methods, property hooks: tag as deferred
    O-->>VM: op array
    VM->>O: first opcode of a deferred function
    O->>O: real handlers, CFG snapshot, plan, probes
```

- **Functions wait until they run.** After a compilation every opcode still
  carries the probe label, so the first opcode a function executes reaches
  opcov, which only then sets the function's real handlers and places its
  probes. A function no test calls costs its tag and 24 bytes. `executable()`,
  `get_status()` and `write_report()` analyse the functions that never ran,
  without probes, because a report lists them too. The code of a file outside
  any function is handled at once with its closures: PHP frees it when the
  `include` ends, and does not run it at all when it only declares things.

- **Source identity.** The report records the SHA-256 of every measured
  file as PHP compiled it. SHA-256 is slow on CPUs without SHA extensions
  (about 40 % of opcov's compile-time cost when everything is selected), so
  the compile hook keeps only a 64-bit fingerprint (foldhash) of the bytes
  PHP read. `write_report()` reads every measured file again on a pool of
  worker threads that lives only inside the call (no thread exists across
  `pcntl_fork()`), checks the fingerprint and computes the SHA-256; the
  output is the same for any number of workers. The trade-off: a file
  changed or removed on disk after it was compiled fails the report with an
  error naming it, instead of being hashed from bytes opcov would otherwise
  have to keep for every file. A file compiled again from different bytes
  in one process fails the same way. `eval()`'d code has no file; its
  string is hashed when it is compiled.
- **Selection** is decided once per resolved file name and cached for the
  process. An absolute file name is resolved by opcov itself (below);
  only a relative one goes through `zend_resolve_path` first. A function of an unselected file gets its real handlers back and the tag "no probes" in the
  reserved slot when it first runs, and keeps its jump tables: from then on it runs
  exactly as without opcov.
  Resolving a name canonicalizes its directory once per process and then
  costs one `lstat` per file (a symlinked file is resolved in full); on a
  case-insensitive file system (macOS) every name is canonicalized in full.
- **Jump tables.** Selected files are compiled with
  `ZEND_COMPILE_NO_JUMPTABLES`, so a `switch` becomes comparisons and jumps that
  probes can see ([configuration.md](configuration.md#jump-tables)). The
  decision is needed before compilation, hence the path resolution.
- **Real handlers.** `pass_two()` gives every opcode of a newly compiled op
  array the probe label, because opcov's handlers are registered. To place a
  function's probes opcov removes its handler for the opcodes the op array
  contains (and only those), calls `zend_vm_set_opcode_handler()` on every
  opcode to get the real handlers, and registers again.
  Keeping the handlers unregistered while PHP compiles, which would make the
  reset unnecessary, is not safe: user code can run in the middle of
  `zend_compile_file` (a user error handler for a compile-time deprecation,
  a garbage-collection run that calls destructors, in PHP 8.5+ the
  destructor of a freed fatal-error backtrace), and a probe that fires while
  no handler is registered calls a null handler. Unregistering only around
  `pass_two()` has no hook at its end, and every re-registration point
  (error observer, `gc_collect_cycles`, exception hook) would have to be
  proven to precede all of these paths in every supported PHP version.
- **CFG snapshot.** For each function, opcov runs the engine's own
  `zend_build_cfg` in a temporary arena, copies the blocks, successors and
  try/catch/finally boundaries into the owned model of `opcov-core`
  (`opcov_core::cfg::Function`) and frees the arena. opcov-core finds the
  loops itself, counting an exception in a `try` as an edge to its `catch`
  and `finally`: the engine's `zend_cfg_identify_loops` skips catch blocks,
  which have no CFG predecessors, so it misses retry loops that only
  continue through a `catch` and loops inside a `catch`.
  The engine's CFG already understands every jump opcode, `try`/`catch`/
  `finally`, generators and unreachable blocks. A function whose snapshot
  fails leaves its file out with `snapshot-failed` in `get_status()`'s
  `failed_files`; every other file is still measured. What stays is the site,
  line and kind of each outcome and loop; `\opcov\get_debug_info()` takes the
  snapshot again from the live code.
- **Plan.** `opcov_core::cfg::Plan` classifies every edge, numbers the
  outcomes (`o0`, `o1`, ... by site and successor) and loops (`l0`, ... by
  header). `internal/plan` is the Go command's copy, held to the same golden
  CFG fixtures.
- **Probes** are placed: the label is written into each probed opcode. A
  unit keeps the opcode indexes of its probes in one sorted array of 4-byte
  entries and the probes (24 bytes each) in a parallel array. A table of 4
  bytes per opcode of the function gives a firing opcode's probe. Its branches
  are flat arrays too: 24 bytes per source, 8 per successor, 4 per outcome;
  the rarer comparison handlers, loop-entry and finally roles live in side
  tables of the unit.

Every step is linear in the size of the function: edges, outcomes and loops
are looked up through sorted indexes, never by scanning the whole function per
item. [scale.md](scale.md#engine) has the measurements.

**Frameless calls.** An unqualified call of a frameless internal function
inside a namespace (`max($a, $x ?? 1)` in `namespace App`) compiles its
arguments twice: once for the namespaced call `App\max()`, the fallback
copy that runs only when such a function exists at run time, and once for
the frameless call of the global function. `Plan` recognizes the two copies
from the `JMP_FRAMELESS` structure and, when their outcomes match one to
one, numbers only the frameless copy's outcomes; the fallback copy's
branches are probed as twins that record the same outcome ids, so the
report shows one set of outcomes whichever copy runs. A line that only the
fallback copy has (an argument on its own line that the frameless call
takes as an operand) is not executable, and the fallback copy probes only
lines the rest of the function has too.

`eval()`'d code goes through `zend_compile_string` the same way and is measured
when the file that called `eval()` is selected.

## Probe roles

One probe slot per probed opcode carries a set of roles; the slot keeps the
label while any role is armed:

| Role | Placed on | Job |
|---|---|---|
| `Line` | the first opcode of each line per block entry | record the line, then disarm |
| `Source` | a branching opcode | decide or watch its outcome |
| `Landing` | the first opcode of a block that only one branch leads to | record that outcome, then disarm |
| `Watch` | the first opcode of a successor block, temporarily | resolve the outcome of a pending source |
| `LoopEntry` | the jump that enters a `for`/`while` from outside | start a loop activation |
| `FinallyEntry` | the first opcode of a `finally` block | detect entry by exception |
| `PathEntry` | the opcode a path starts at, with `opcov.path_coverage=1` | start the frame's path; never disarms |
| `PathExit` | the opcodes that leave the function, with `opcov.path_coverage=1` | record the frame's path; never disarms |

`\opcov\get_debug_info($file)` lists every probe with its armed roles.

### Line probes

A line probe fires once, records the line and restores the handler. Which
opcodes are lines follows PCOV's rules
([configuration.md](configuration.md#executable-lines)); `new` and its
constructor call count once, and a line that only consumes the value of a
multi-line expression gets no probe
([branch-semantics.md](branch-semantics.md#multi-line-expressions)).

### Branch outcomes

A source learns the outcome one of two ways:

- **Evaluate in the probe.** For opcodes whose decision is a pure function of
  an operand that is already computed, the probe reads the operand before the
  real handler runs: truthiness for `JMPZ`/`JMPNZ`/`_EX`/`JMP_SET`, set and not
  null for `COALESCE`, null for `JMP_NULL`, the jump-table lookup for `MATCH`,
  always the target for `JMP` and `FAST_CALL`, the class of the exception for
  `CATCH` (looked up without autoloading, as PHP does), an array with elements
  for `FE_RESET_*`, and whether an array has an element left for `FE_FETCH_R`.
- **Successor watch.** For everything else (a `foreach` over an object or by
  reference, engine jumps), and whenever evaluating could run user code or emit
  a warning (an undefined variable, an object with a cast handler such as GMP),
  the source watches instead. So does a `foreach` whose next element replaces an
  array, an object or a reference in the loop variable: that can run a destructor
  or throw, and then the body is not entered. The source puts one-shot `Watch` roles on its successors that still have an
  unseen outcome and records the frame as pending. A jump transfers control
  directly, so the next probe that fires in the same frame is on the successor
  that was taken.

```mermaid
sequenceDiagram
    participant VM
    participant S as Source probe (FE_FETCH over an iterator)
    participant W as Watch probe (successor)
    VM->>S: execute source
    S->>S: no pure decision: watch successors, pending = (frame, source)
    S-->>VM: forward to the real handler (source stays armed)
    VM->>W: first opcode of the successor taken
    W->>W: same frame: record that outcome, clear pending, remove watches
    W-->>VM: continue
```

Rules that keep attribution exact:

- A probe that fires in another frame (an iterator's `valid()`, a resumed
  generator) leaves the pending entry alone; any other armed probe that fires
  in the same frame discards it, because control did not reach a successor.
- `ZEND_HANDLE_EXCEPTION` discards the pending watch of the frame it runs in, so
  an exception thrown in
  the condition, in an iterator method or by an error handler never completes
  an outcome.
- When two outcomes of one source lead into the same block, the watch cannot
  tell them apart and records nothing rather than guess.
- **Smart branches.** PHP fuses a comparison with the `JMPZ`/`JMPNZ` after it:
  the comparison jumps itself and the `JMPZ` never runs. While such a source is
  armed, opcov clears the fusion flag and gives the comparison its plain
  handler; when the source saturates, the fused handler comes back.

Where a branch is observed follows from the outcomes it has not shown since the
last `reset()`:

- **All seen:** nowhere. The source and its successors carry their real
  handlers. The spike in ADR 0002 measured a loop over saturated sources within
  noise of the run without the extension.
- **Each unseen outcome leads to a block nothing else enters:** a `Landing`
  probe on that block's first opcode. Reaching it proves the outcome, and until
  then the branch runs at full speed.
- **Otherwise:** a `Source` probe on the branch. This includes an `if` without
  `else`, whose code after the `if` is also reached from its body, a block that
  is a catch, a `finally` or starts with `YIELD FROM` (which runs again on every
  resume), a branch a loop still needs (below), and every branch with
  `opcov.path_coverage=1`.

A `Source` that stays armed often fires for an outcome it has already shown.
After the first such firing, two bits in the opcode's table entry say which
values of its operand teach nothing (for `FE_RESET_*`: an array with elements;
for `FE_FETCH_R`: an array with, or without, an element left).
Later firings read the operand, find the bit and return before the engine is
entered. Arming, disarming or a new outcome clears the bits.

### Catch and finally

A `catch` clause's outcome is the edge of its `CATCH` opcode. A `finally` block
is entered either by `FAST_CALL` (normal flow, evaluated as always taking its
target) or by an exception unwinding into it, which is not a CFG edge. The
`FinallyEntry` probe on the block's first opcode reads the block's fast-call
variable: the engine stores the exception there before jumping in, `FAST_CALL`
stores `NULL`. A non-null value records `FinallyException`.

### Loops

- **`foreach`**: the probe on `FE_FETCH_*` reads, before the handler runs,
  whether this activation already fetched (the array position, the hash
  iterator position, or `zend_object_iterator.index` for iterators and
  generators). It never calls user code. The body entered after a fetch that
  was not the first is "two or more"; the exit taken by the first fetch, or
  `FE_RESET`'s skip, is "zero". Only an empty array or an iterator can run zero
  times, so once "two or more" was seen, `FE_RESET_*` checks what it iterates
  and looks at the first fetch only for those.
- **`for`/`while`**: the `LoopEntry` probe on the jump that enters the loop
  starts an activation keyed by (frame, unit, loop) in a per-process map; the
  test entering the body when the activation already entered it is "two or
  more", the test leaving a fresh activation is "zero". The map only holds
  loops whose probes are armed and is cleared when the loop saturates, at
  `reset()` and when the code is freed. Once "two or more" was seen, the test is
  observed only while an activation has not reached its first test.
- **`do`-`while`**: the back edge is "two or more"; zero is impossible.

A loop is observed until "zero" (when possible), "two or more" and every
outcome of its test were seen since the last reset.

### Paths

With `opcov.path_coverage=1` opcov plans a **path graph** per function when the
file is compiled: a graph without cycles whose edges are the outcomes a call can
take one after the other. A loop is unrolled to zero, one, and two or more
iterations; what happens from the second iteration on does not change the path.
`Engine` and `LoopEnter` outcomes are not decisions and are left out. A `finally`
block appears once per way into it, so a path leaves it where it came from.

`Source` probes then stay armed, and every outcome moves the frame's position in
the graph:

- **Activations** are keyed by frame and unit, so recursive calls, and generators
  and fibers that are resumed between other calls, each have their own position.
- **Exceptions.** A call an exception leaves takes no path. One that catches it
  starts a new path at the `catch`, or at the `finally` the exception entered.
- **Test boundaries.** A call still running at `start()` or `stop()` takes no
  path: no one test ran all of it.

The sequence is stored as a number in a per-function prefix tree, so a call that
repeats a path stores nothing new, and a path is attributed once per test.

What cannot be recorded is named in the report as a gap of the function, never
left out silently:

| Gap | Meaning |
|---|---|
| `graph_too_large` | the graph has more than 4096 nodes |
| `irreducible_loop` | a `goto` enters a loop other than through its head |
| `entry_in_loop` | a path would start inside a loop |
| `ambiguous_outcomes` | one outcome would lead to two places |
| `unresolved_outcome` | a call took an outcome the graph does not have there |
| `too_many_paths` | the calls took more than 16384 distinct path prefixes |
| `too_many_activations` | more than 65536 calls were open at once |
| `not_recorded` | a merged report comes from a run that did not record paths |

The first four leave the function without a graph.

## Units and their lifetime

A **unit** is the probe state of one `opcodes` array, keyed by its address and
found through the op array's reserved slot.

- Closures created from the same declaration, trait methods copied into
  several classes and op arrays that OPcache serves again in the same process
  share their opcodes, and therefore share one unit and its probes.
- PHP compiles the arguments of an unqualified call to a frameless function
  inside a namespace twice, once for the `JMP_FRAMELESS` fast path and once
  for the namespaced call, so a closure among them has two op arrays with
  identical code. opcov recognizes such twins (same parent, identical
  opcodes, a `JMP_FRAMELESS` in the parent), gives them one key and ordinal,
  and both units record into that one function, so the report shows the union
  of their hits.
- When the engine destroys an op array (`op_array_dtor`), its unit loses its
  opcodes. A unit with no pending hits is freed at once; one with hits not yet
  reported lives until they are re-armed (`reset()`, `attribute_outside()` or
  `start()` for strays, request shutdown).
- An op array compiled outside the compile hooks while opcov's handlers are
  registered (the closure of a partial function application, which PHP 8.6
  compiles at run time) carries the probe label on every opcode. Its first
  probe finds an untagged reserved slot and **adopts** it: opcov builds its
  unit on the spot and continues.

## Collection and reset

```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Collecting: start() attributes strays to between_tests and re-arms them
    Collecting --> Stopped: stop(test) returns and attributes hits
    Stopped --> Idle: reset() re-arms fired probes
    Idle --> Idle: probes that fire become strays
    Idle --> Idle: attribute_outside(bucket) attributes and re-arms strays
```

Hits are not stored per line in a table. Each fired probe appends a
`(unit, hit)` reference to a list: hits while collecting, **strays** while not.
While collecting it also appends the covered item (file and line, or function
and outcome), read from the unit and probe the callback has just touched, so
that `stop()` does not visit them again. `stop()` sorts and deduplicates
those items as packed 128-bit keys and builds the result arrays from them; `reset()` walks the list and
re-arms exactly those probes. Its cost is proportional to the probes that
fired, not to the probes installed (`tests/phpt/units/reset-cost.phpt`:
100,000 lines installed, a handful fired). `attribute_outside()` reads the
covered items of the strays from their units, attributes them to a bucket
(bootstrap, data providers, class setup) and re-arms them; `start()` and
`write_report()` attribute the strays no bucket took to the `between_tests`
bucket and re-arm them, so code that ran during bootstrap is seen again inside
a test. Request shutdown
re-arms everything. Per-test attribution for `write_report()` accumulates as a
sorted list of covered items per test id and per bucket.

## Other extensions and failures

- **User opcode handlers** of other extensions are saved before opcov
  registers its own; a probe that does not take over forwards to them.
- **`zend_execute_ex` replacements** (phpdbg) call opcode handlers directly
  and ignore `opline->handler`, so an opcode whose probe already fired calls
  the callback again; the probe's state makes that a no-op
  (`tests/phpt/engine/execute-ex.phpt`). Xdebug's coverage mode and an enabled
  PCOV are refused, because both measure the same opcodes.
- **Panics** are caught at every engine entry point. The first one turns
  collection off with the reason, puts the real handler back on every probed
  opcode and lets PHP continue ([ADR 0001](adr/0001-bindings.md)).
- **Fatal errors** inside opcov's own engine calls are caught at the call and
  resumed from the entry point, so opcov's state stays usable in shutdown
  functions (`tests/phpt/engine/bailout.phpt`).

## Limits

- **OPcache and JIT.** Probes write into `zend_op.handler`. That works with
  OPcache under the CLI, where the cache is private to the process; it does
  not work under server SAPIs (shared memory), with `opcache.protect_memory`,
  the file cache, preloading, the optimizer or any JIT mode. Each is refused
  at startup with the setting to change: see
  [troubleshooting.md](troubleshooting.md#opcache-shared-sapi) and the
  following entries.
- **One PHP thread.** The user opcode handler table is process-wide, so only
  the first thread that runs a request owns the probes. When a second PHP
  thread starts a request (FrankenPHP workers, ext-parallel), collection goes
  off for the process ([troubleshooting.md](troubleshooting.md#second-thread)).
  A ZTS build with one PHP thread is fully supported.
- **Processes.** After `pcntl_fork()` each process records and reports only its
  own hits.
- **Files not selectable by path.** Files loaded through a stream wrapper
  (`phar://`, `vfs://`) run unmeasured; `eval()`'d code is measured as one
  entry per distinct source, `<file>(<line>) : eval()'d code #<digest prefix>`
  ([configuration.md](configuration.md#eval-and-stream-wrappers)).
- **Compiled code only.** opcov sees opcodes, which have no columns; spans
  come from the source when a report is read, and a construct PHP compiles to
  no branch has no outcome.

Supported PHP versions and platforms are in [support.md](support.md).
