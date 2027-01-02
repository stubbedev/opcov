# Benchmarks

The benchmark harness runs the same PHP workloads under every coverage driver
and reports, per driver and workload, hardware counters (instructions, the
primary metric, cycles, branches and branch misses, cache misses, page faults,
task clock), allocation counts, peak memory, the size of the data each driver
hands back and, as a secondary column, wall time (median of the runs, with
min and max). It shares the driver matrix, the PHP
provisioning and the PHPUnit integration with the parity suite
(`docs/parity.md`).

## Running it

```sh
tools/measure/bench                                        # every workload, every driver that builds, 3 runs
tools/measure/bench --workload branchy --runs 3            # one workload
tools/measure/bench --driver none --driver opcov --check   # regression check against bench/baseline.json
tools/measure/bench --write-docs                           # rewrite this page's tables for this PHP
tools/measure/bench --update-baseline                      # store opcov's overhead as the new baseline
tools/measure/bench report --write-docs --update-baseline  # the same outputs from the recorded samples, without measuring
OPCOV_MEASURE_PHP=php84 tools/measure/bench
```

Options: `--workload` and `--driver` (repeatable), `--runs <n>` (default 3),
`--timeout-minutes <n>` per driver run (default 15; a driver that exceeds it
is shown as "> n min" and skipped for the rest of that workload), `--fresh`,
`--check`, `--update-baseline`, `--write-docs`.

Every measurement (a driver's payload run, each timed round, the
`USE_ZEND_ALLOC=0` run, or a timeout) is appended to
`target/measure-cache/bench/<php>/samples.jsonl` as soon as it finishes, one
JSON object per line, keyed by workload, driver, step and round and tagged
with the build it measured: the PHP release, the measurement environment's
Nix store path and, for opcov, the SHA-256 of the extension. A run skips every
sample already recorded for the same build, so an interrupted or restarted
run resumes where it stopped and loses at most the run in progress. A recorded
timeout is kept only while `--timeout-minutes` is not larger than the limit it
hit; raising the limit measures that driver again. `--fresh` discards the
recorded samples of the selected workloads and drivers for this build and
measures them again. Rebuilding opcov changes its hash, so only opcov is
measured again.

`tools/measure/bench report` takes the same `--workload`, `--driver` and
`--runs` selection and the `--write-docs`, `--update-baseline` and `--check`
outputs, and works from the recorded samples alone. It fails, naming the
missing sample and the command that measures it, when a selected workload,
driver or round has not been recorded for this build. The machine description
in the tables is the one recorded with the earliest sample the report uses.

## Method

- **Pinning.** The issue asked for a pinned Docker image; the harness pins with
  Nix instead. `tools/measure/env.nix` takes PHP, PCOV, Xdebug, composer, GNU
  time and perf from the nixpkgs revision locked in `flake.lock` and builds
  turbocov 0.1.1 from its tagged source with a fixed hash, so a run is
  reproducible from the repository alone, without Docker. The corpus suites
  are pinned by commit and stored composer lock (`tools/measure/corpus/`).
- **Drivers.** `none` (no coverage extension loaded), opcov (lines, branch
  outcomes and loops: the extension has no lines-only mode), PCOV, Xdebug
  lines (`XDEBUG_CC_UNUSED | XDEBUG_CC_DEAD_CODE`), Xdebug branch (plus
  `XDEBUG_CC_BRANCH_CHECK`), turbocov. turbocov and PCOV do not build for
  PHP 8.6 (nor Xdebug), so 8.6 measures `none` and opcov only. Every process loads at most one coverage extension,
  OPcache is off, and each driver is limited to the measured source directory.
- **Calls.** Each driver is called the way its PHPUnit driver calls it, once
  per test (opcov `start`/`finish($testId)`, PCOV
  `start`/`stop`/`waiting`/`collect`/`clear`, Xdebug
  `start`/`get`/`stop`, turbocov `start`/`stop`). The data is dropped in the
  timed runs; an extra untimed run measures its size (the serialized length of
  everything `stop()` returned, which opcov then calls instead of `finish()`, summed over the tests, the "payload" column).
  The same untimed run has opcov write its canonical report with
  `\opcov\write_report()` (the "report" column); the other drivers have no
  report of their own (php-code-coverage writes theirs), so theirs is `n/a`.
  The `none` runs load the same PHPUnit extension and make no driver calls, so
  the event overhead is the same everywhere.
- **Counters.** Every timed run is wrapped as `timeout perf stat -x, -e
  instructions,cycles,branches,branch-misses,cache-misses,page-faults,task-clock
  -- time --verbose env LD_PRELOAD=... php ...`. perf counts the process tree
  under it (PHP and the few instructions of GNU time's own start). The table
  header names the events as perf reported them: with
  `kernel.perf_event_paranoid` at 2 (recorded with the machine) perf counts
  user space only (`cycles:u`); with a lower setting it counts kernel time
  too. An event perf cannot count is recorded as unavailable instead of
  failing the run. Instructions do not depend on clock speed, turbo or other
  load, so they are the primary metric and the regression check uses them;
  cycles depend on the cache and branch predictor state the machine leaves
  behind and vary more.
- **Allocations.** `tools/measure/alloc/count.c`, built into the measurement
  environment, is preloaded into PHP. It counts calls of `malloc`, `calloc`,
  `realloc`, `memalign`/`aligned_alloc`/`posix_memalign`/`valloc` (summed as
  "allocation calls"), `free`, and the bytes requested, with atomic counters,
  and each process writes its counts to `<run>.alloc.<pid>` at exit. A forked
  child starts from zero, so nothing is counted twice, and the harness sums
  the files of the process tree. PHP's own allocator (Zend MM) takes memory in
  2 MiB chunks with `mmap` and serves `emalloc` from them, so in the timed runs
  ("Zend MM" columns) the counts cover what bypasses Zend MM: the extensions'
  own heaps (opcov's Rust allocations, PCOV's and Xdebug's `malloc`s), libc
  and PHP's persistent allocations. One extra run per driver with
  `USE_ZEND_ALLOC=0` ("USE_ZEND_ALLOC=0" columns) sends every PHP allocation
  through `malloc` and so counts per-object allocations; it is not timed.
  "PHP peak" is `memory_get_peak_usage(true)` read inside PHP at the end of
  the timed run (the Zend MM chunks in use at the peak).
- **Timing.** Wall time of the whole PHP process, measured around a blocking
  `proc_close`, is kept as a secondary column; peak RSS comes from GNU time's
  `--verbose` report. Rounds are interleaved (every driver once per round) so
  that drift in clock speed or background load spreads over all drivers. The
  counting shim and perf stay in place for every driver, including `none`, so
  their small cost is the same everywhere. Three rounds are enough for the
  instruction counts: in the run below the five runs of a driver agree to
  within 0.01%, except on Carbon (up to 3.4%, its tests depend on the clock).
- **Machine state.** CPU model, governor, turbo state and the load average at
  the start are recorded with every result. The numbers below come from a
  developer machine with turbo on and other work running, not from an isolated
  runner; read min and max, not only the median.

## Workloads

| Workload | What it stresses |
|---|---|
| `branchy` | steady-state cost: one collection around 400k calls of a function full of branches. Line probes are gone after the first call, but four branch sources never see all their outcomes (the fallbacks of two `??` that always find a value, and the `foreach` that never runs zero times), so they stay armed and fire on every call |
| `tiny-tests` | per-test cost: 20,000 tiny tests over the same class, each with start, stop and the per-test reset |
| `carbon` | a large unit suite: Carbon 3.15.1 (the results below) or the corpus pin `e4f5856`, which changes only tests and docblocks, 6,349 tests, `src/Carbon` measured |
| `laravel-query-builder` | framework-heavy feature tests: spatie/laravel-query-builder 7.3.9 on Laravel 12 through Orchestra Testbench, in-memory SQLite, Pest |

## Results

Measured on 2026-12-24 with a release build of opcov 0.8.0 from commit 1cad599
(`tools/measure/bench --update-baseline --write-docs`, all four workloads,
every driver, 3 rounds). Machine: Intel Core i5-10400F, 6 cores and 12
threads, `powersave` governor with turbo on (intel_pstate), Linux 6.18.68,
31.3 GiB RAM, PHP 8.5.13 NTS from the locked nixpkgs,
`kernel.perf_event_paranoid` 2, so every counter is user space only. It is a
developer desktop that was busy with other work: the load average was 41 when
PCOV, Xdebug and turbocov were measured, and about 5 when no coverage and opcov
were measured again after opcov's last change. Xdebug lines on Carbon was
measured on its own with a 30-minute limit. Instruction counts are unaffected
by load, so the instruction ratios compare every driver. Cycles and wall time
are not: their ratios compare opcov with no coverage, which ran at the same
load, but not the other drivers, and their spread between runs of one driver
is in the tables.

The tables end each test with `finish()`, which phpelt calls after each test. Against
0.7.0, opcov alone, instructions relative to no coverage in the same run:

| workload | 0.7.0 | 0.8.0 |
|---|---|---|
| branchy | 1.99 | 1.05 |
| tiny-tests | 3.87 | 3.17 |
| carbon | 1.54 | 1.10 |
| laravel-query-builder | 1.01 | 1.01 |

Code that still ends a test with `stop()` and `reset()` pays more per very
small test than with 0.7.0: tiny-tests ran 4.05 times the instructions of no
coverage that way. `bench/baseline.json` holds the 0.8.0 column.

<!-- bench:php85:begin -->
PHP 8.5.13, median of 3 runs. Machine: cpu Intel(R) Core(TM) i5-10400F CPU @ 2.90GHz, logical cpus 12, governor powersave, turbo on (intel_pstate), kernel Linux 6.18.68, memory 31.3 GiB, perf_event_paranoid 2, load average at start 41.44 34.30 23.58.

Drivers: PHP 8.5.13, opcov 0.8.0, pcov 1.0.12, xdebug 3.5.3, xdebug 3.5.3, turbocov 0.1.1.

Counters: `instructions:u`, `cycles:u`, `branches:u`, `branch-misses:u`, `cache-misses:u`, `page-faults:u`, `task-clock:u`, as `perf stat` reported them.

#### branchy

Synthetic branch-heavy CPU loop: one collection around 400k calls of a function with if/elseif, &&/||, ??, ?:, match, switch, foreach and ?->; 2 tests.

| driver | instructions | x none | cycles | x none | branch misses | cache misses | page faults | task-clock s | wall s (min-max) | x none | peak RSS MiB |
|---|---|---|---|---|---|---|---|---|---|---|---|
| no coverage | 2.374 G | 1.00 | 1.054 G | 1.00 | 2.483 M | 479.613 k | 3.386 k | 0.267 | 0.283 (0.282-0.295) | 1.00 | 37.2 |
| opcov (lines, outcomes, loops) | 2.487 G | 1.05 | 1.111 G | 1.05 | 2.772 M | 513.344 k | 3.439 k | 0.277 | 0.292 (0.291-0.344) | 1.03 | 38.7 |
| PCOV | 8.666 G | 3.65 | 5.733 G | 5.44 | 9.016 M | 4.966 M | 3.396 k | 1.579 | 1.838 (1.575-1.947) | 6.49 | 37.4 |
| Xdebug (lines) | 40.947 G | 17.25 | 31.337 G | 29.74 | 49.693 M | 21.355 M | 3.538 k | 8.527 | 9.051 (8.719-9.216) | 31.94 | 38.2 |
| Xdebug (branch) | > 15 min |  |  |  |  |  |  |  |  |  |  |
| turbocov | 2.402 G | 1.01 | 1.830 G | 1.74 | 3.097 M | 1.476 M | 3.397 k | 0.518 | 0.606 (0.568-0.686) | 2.14 | 37.2 |

| driver | allocation calls (Zend MM) | x none | bytes allocated (Zend MM) | allocation calls (USE_ZEND_ALLOC=0) | x none | bytes allocated (USE_ZEND_ALLOC=0) | PHP peak MiB | payload MiB | report MiB |
|---|---|---|---|---|---|---|---|---|---|
| no coverage | 40.381 k | 1.00 | 5.9 MiB | 4.578 M | 1.00 | 565.8 MiB | 2.0 | 0.00 | n/a |
| opcov (lines, outcomes, loops) | 41.158 k | 1.02 | 6.0 MiB | 4.580 M | 1.00 | 566.2 MiB | 2.0 | 0.00 | 0.00 |
| PCOV | 40.456 k | 1.00 | 5.9 MiB | 4.578 M | 1.00 | 567.1 MiB | 2.0 | 0.00 | n/a |
| Xdebug (lines) | 848.902 k | 21.02 | 18.9 MiB | 46.359 M | 10.13 | 5854.0 MiB | 2.0 | 0.00 | n/a |
| Xdebug (branch) | > 15 min |  |  |  |  |  |  |  |  |
| turbocov | 40.473 k | 1.00 | 5.9 MiB | 4.578 M | 1.00 | 566.0 MiB | 2.0 | 0.00 | n/a |

#### tiny-tests

20,000 tiny tests touching the same class, each bracketed by the driver's start and stop (opcov `finish()`, PCOV `collect()` and `clear()`); 20001 tests.

| driver | instructions | x none | cycles | x none | branch misses | cache misses | page faults | task-clock s | wall s (min-max) | x none | peak RSS MiB |
|---|---|---|---|---|---|---|---|---|---|---|---|
| no coverage | 303.198 M | 1.00 | 156.695 M | 1.00 | 620.946 k | 407.027 k | 3.460 k | 0.048 | 0.063 (0.063-0.064) | 1.00 | 37.5 |
| opcov (lines, outcomes, loops) | 960.322 M | 3.17 | 421.467 M | 2.69 | 1.080 M | 539.424 k | 4.701 k | 0.115 | 0.131 (0.130-0.139) | 2.07 | 43.8 |
| PCOV | 1.129 G | 3.72 | 872.688 M | 5.57 | 1.503 M | 793.036 k | 3.480 k | 0.252 | 0.278 (0.150-0.306) | 4.38 | 37.7 |
| Xdebug (lines) | 18.030 G | 59.47 | 13.404 G | 85.54 | 29.766 M | 10.264 M | 4.089 k | 3.595 | 3.620 (2.882-4.314) | 57.05 | 40.5 |
| Xdebug (branch) | 45.794 G | 151.04 | 85.393 G | 544.96 | 238.896 M | 1.258 G | 31.053 k | 23.002 | 23.374 (20.054-23.508) | 368.35 | 145.7 |
| turbocov | 477.214 M | 1.57 | 380.977 M | 2.43 | 699.328 k | 1.003 M | 3.477 k | 0.124 | 0.153 (0.128-0.200) | 2.41 | 37.6 |

| driver | allocation calls (Zend MM) | x none | bytes allocated (Zend MM) | allocation calls (USE_ZEND_ALLOC=0) | x none | bytes allocated (USE_ZEND_ALLOC=0) | PHP peak MiB | payload MiB | report MiB |
|---|---|---|---|---|---|---|---|---|---|
| no coverage | 40.381 k | 1.00 | 5.9 MiB | 264.892 k | 1.00 | 30.3 MiB | 2.0 | 0.04 | n/a |
| opcov (lines, outcomes, loops) | 121.220 k | 3.00 | 17.1 MiB | 346.518 k | 1.31 | 42.1 MiB | 2.0 | 17.26 | 4.29 |
| PCOV | 40.456 k | 1.00 | 5.9 MiB | 465.054 k | 1.76 | 1457.3 MiB | 4.0 | 8.39 | n/a |
| Xdebug (lines) | 36.767 M | 910.51 | 1323.4 MiB | 40.313 M | 152.18 | 1862.8 MiB | 2.0 | 18.10 | n/a |
| Xdebug (branch) | 71.039 M | 1759.22 | 5986.2 MiB | 96.294 M | 363.52 | 8128.7 MiB | 4.0 | 208.17 | n/a |
| turbocov | 40.487 k | 1.00 | 5.9 MiB | 385.137 k | 1.45 | 81.8 MiB | 2.0 | 5.72 | n/a |

#### carbon

Carbon's PHPUnit suite (large unit suite, many small tests, `src/Carbon` measured); 6349 tests.

| driver | instructions | x none | cycles | x none | branch misses | cache misses | page faults | task-clock s | wall s (min-max) | x none | peak RSS MiB |
|---|---|---|---|---|---|---|---|---|---|---|---|
| no coverage | 225.069 G | 1.00 | 157.034 G | 1.00 | 1.206 G | 66.360 M | 140.424 k | 38.474 | 39.577 (38.626-40.205) | 1.00 | 190.1 |
| opcov (lines, outcomes, loops) | 247.019 G | 1.10 | 191.991 G | 1.22 | 1.461 G | 397.900 M | 145.856 k | 48.400 | 49.609 (47.808-54.280) | 1.25 | 212.3 |
| PCOV | 534.330 G | 2.37 | 510.516 G | 3.25 | 3.832 G | 2.238 G | 142.735 k | 134.807 | 136.992 (101.300-193.627) | 3.46 | 196.8 |
| Xdebug (lines) | 4971.782 G | 22.09 | 2695.262 G | 17.16 | 10.068 G | 4.404 G | 145.499 k | 671.132 | 674.561 (586.659-713.100) | 17.04 | 208.1 |
| Xdebug (branch) | > 15 min |  |  |  |  |  |  |  |  |  |  |
| turbocov | 230.546 G | 1.02 | 219.408 G | 1.40 | 1.483 G | 756.676 M | 141.369 k | 57.866 | 60.325 (55.647-67.367) | 1.52 | 193.8 |

| driver | allocation calls (Zend MM) | x none | bytes allocated (Zend MM) | allocation calls (USE_ZEND_ALLOC=0) | x none | bytes allocated (USE_ZEND_ALLOC=0) | PHP peak MiB | payload MiB | report MiB |
|---|---|---|---|---|---|---|---|---|---|
| no coverage | 355.965 k | 1.00 | 160.4 MiB | 175.993 M | 1.00 | 29564.0 MiB | 146.5 | 0.01 | n/a |
| opcov (lines, outcomes, loops) | 3.573 M | 10.04 | 620.3 MiB | 179.251 M | 1.02 | 32423.4 MiB | 146.5 | 130.95 | 28.91 |
| PCOV | 356.474 k | 1.00 | 160.6 MiB | 190.219 M | 1.08 | 36325.7 MiB | 154.5 | 243.22 | n/a |
| Xdebug (lines) | 456.970 M | 1283.75 | 21891.2 MiB | 2.882 G | 16.37 | 526650.3 MiB | 150.5 | 220.14 | n/a |
| Xdebug (branch) | > 15 min |  |  |  |  |  |  |  |  |
| turbocov | 473.246 k | 1.33 | 204.3 MiB | 190.214 M | 1.08 | 36121.1 MiB | 146.5 | 60.74 | n/a |

#### laravel-query-builder

Spatie/laravel-query-builder's Pest suite: Laravel feature tests through Orchestra Testbench on in-memory SQLite (`src` measured); 367 tests.

| driver | instructions | x none | cycles | x none | branch misses | cache misses | page faults | task-clock s | wall s (min-max) | x none | peak RSS MiB |
|---|---|---|---|---|---|---|---|---|---|---|---|
| no coverage | 20.826 G | 1.00 | 16.921 G | 1.00 | 153.426 M | 97.545 M | 19.789 k | 4.331 | 4.347 (4.345-4.362) | 1.00 | 107.1 |
| opcov (lines, outcomes, loops) | 20.975 G | 1.01 | 16.916 G | 1.00 | 155.873 M | 81.204 M | 20.299 k | 4.284 | 4.300 (4.291-4.379) | 0.99 | 110.5 |
| PCOV | 58.159 G | 2.79 | 35.635 G | 2.11 | 291.076 M | 152.343 M | 19.999 k | 8.929 | 8.947 (8.804-10.035) | 2.06 | 106.9 |
| Xdebug (lines) | 172.894 G | 8.30 | 99.515 G | 5.88 | 504.672 M | 350.259 M | 21.855 k | 24.833 | 24.861 (24.594-25.882) | 5.72 | 114.7 |
| Xdebug (branch) | > 15 min |  |  |  |  |  |  |  |  |  |  |
| turbocov | 21.100 G | 1.01 | 17.328 G | 1.02 | 155.061 M | 96.179 M | 19.849 k | 4.431 | 4.448 (4.427-4.682) | 1.02 | 107.4 |

| driver | allocation calls (Zend MM) | x none | bytes allocated (Zend MM) | allocation calls (USE_ZEND_ALLOC=0) | x none | bytes allocated (USE_ZEND_ALLOC=0) | PHP peak MiB | payload MiB | report MiB |
|---|---|---|---|---|---|---|---|---|---|
| no coverage | 583.043 k | 1.00 | 221.0 MiB | 18.444 M | 1.00 | 3213.4 MiB | 62.5 | 0.00 | n/a |
| opcov (lines, outcomes, loops) | 623.433 k | 1.07 | 228.5 MiB | 18.485 M | 1.00 | 3236.3 MiB | 62.5 | 1.43 | 0.24 |
| PCOV | 583.117 k | 1.00 | 221.0 MiB | 18.457 M | 1.00 | 3289.9 MiB | 62.5 | 1.05 | n/a |
| Xdebug (lines) | 52.795 M | 90.55 | 2336.8 MiB | 96.384 M | 5.23 | 19379.7 MiB | 66.5 | 15.90 | n/a |
| Xdebug (branch) | > 15 min |  |  |  |  |  |  |  |  |
| turbocov | 584.012 k | 1.00 | 221.5 MiB | 18.486 M | 1.00 | 3237.2 MiB | 62.5 | 0.62 | n/a |
<!-- bench:php85:end -->

### Reading the results

Instructions with coverage divided by instructions without, median of 3
runs (cycles in parentheses):

| workload | opcov | PCOV (lines) | turbocov (lines) | Xdebug lines | Xdebug branch/path |
|---|---|---|---|---|---|
| laravel-query-builder | **1.01** (1.06) | 2.79 (2.12) | 1.01 (1.00) | 8.30 (5.57) | over 15 min, timed out |
| carbon | **1.48** (1.42) | 2.38 (2.18) | 1.02 (1.00) | 22.09 (14.90) | over 15 min, timed out |
| branchy | **1.84** (1.69) | 3.60 (2.92) | 1.01 (0.99) | 17.25 (15.88) | over 15 min, timed out |
| tiny-tests | **3.68** (3.15) | 3.70 (3.18) | 1.57 (1.42) | 51.03 (53.18) | 135.50 (382.92) |

opcov collects lines, branch outcomes and loops with per-test attribution;
PCOV and turbocov collect lines only.

- **Framework workload.** On the Laravel feature tests opcov's full
  collection executes 1% more instructions than no coverage, which meets the
  epic's target of branch coverage within 1.2x of no coverage. PCOV executes
  2.79 times the instructions for lines only.
- **Large unit suite.** On Carbon opcov executes 108 G instructions more than
  no coverage over 6,349 tests (1.48x), PCOV 311 G (2.38x), turbocov 6 G
  (1.02x) for lines only. Most of opcov's extra work is in the probe callback
  chain of branch sources that a test never saturates, so they fire on every
  call.
- **Per-test cost.** On 20,000 tiny tests opcov executes 3.68 times the
  instructions of no coverage, about 41 k extra per test, level with PCOV
  (3.70x) while also returning outcomes and loops.
- **Xdebug branch/path.** The `xdebug-branch` driver passes
  `XDEBUG_CC_BRANCH_CHECK`, which makes Xdebug record branches and enumerate
  paths. Its first run exceeded the 15-minute limit on branchy, Carbon and
  the Laravel suite, so those rows show the timeout and it was not run again
  for that workload. Only tiny-tests finished, at 135.5x no coverage. On a
  real branch with PHPUnit, Xdebug path coverage took 314 times as long as
  opcov ([gate.md](gate.md#results)).
- **Allocations.** With Zend MM (the normal setup) opcov makes 1.05x the
  `malloc`-family calls of no coverage on Laravel, 1.02x on branchy, 2.01x on
  tiny-tests and 8.86x on Carbon (3.15 M calls against 0.36 M); no allocation
  happens per probe fire or per watch resolution, so what remains is mostly
  compiling and instrumenting files. With `USE_ZEND_ALLOC=0`, where PHP's own
  per-object allocations go through `malloc` too, opcov adds 1.00x to 1.03x
  on the real workloads.
- **Memory.** opcov's peak RSS is a few percent to about 40% above no
  coverage (110 against 107 MiB on Laravel, 271 against 191 MiB on Carbon),
  while PHP's own peak (`memory_get_peak_usage(true)`) is unchanged: opcov's
  state lives outside Zend MM.
- **Reports.** Every workload writes a report; Carbon's is 28.9 MiB, with one
  entry per distinct `eval()`'d source.

### History

The first counter run (6d4f418) measured tiny-tests at 6.61x, above PCOV.
Its profile put 26% of opcov's cycles in `stop()` building the returned
array (with `snprintf`-formatted keys), 4.9% in re-reading INI settings on
every `start()` and `stop()`, and one `Vec` allocation per resolved successor
watch (26.2 M calls on Carbon). Fixing those (#40) brought tiny-tests to
3.68x, branchy from 1.99x to 1.84x and Carbon from 1.56x to 1.48x.

## Regression check

`tools/measure/bench --driver none --driver opcov --check` fails (exit 1) when,
on any workload, opcov's instructions divided by the no-coverage instructions
of the same run, or the same ratio of cycles, exceed the ratio stored in
`bench/baseline.json` for that PHP version by more than 10%. Ratios, not
absolute counts, are compared, so the baseline holds across machines as long
as the relative cost of opcov's probes does not change; the instruction ratio
also holds under load and at any clock speed. The cycle ratio does not: right
after recording the baseline, `--check --workload tiny-tests --workload
branchy` on the same build passed on instructions and failed on cycles
(tiny-tests 5.52x against a baseline of 4.47x) because the desktop was busy.
Run the check on a quiet machine, or read a cycles-only failure as noise until
it repeats. Record a new baseline with `--update-baseline` after
an intended change and commit `bench/baseline.json`.

## CI

The regression check needs a quiet machine: on a shared CI runner the noise
between runs is larger than 10%. Run it nightly or on a dedicated runner:

```sh
OPCOV_MEASURE_PHP=php85 OPCOV_EXTENSION="$(nix build --print-out-paths .#opcov-php85)/lib/php/extensions/opcov.so" \
    tools/measure/bench --driver none --driver opcov --check
```

The full matrix (all drivers, `--write-docs`) took about 3 h with 5 rounds on
the machine above: Xdebug lines on Carbon (about 10 min per run) and the four
15-minute timeouts (Xdebug branch/path on three workloads, Xdebug lines on
Carbon with `USE_ZEND_ALLOC=0`) make up most of it. It is meant for
refreshing this page, not for every push.
