# opcov

Opcode-level line, branch-outcome and loop coverage for PHP, with per-test
attribution, as a PHP extension written in Rust.

This repository is the extension and the format of the report it writes.
[phpelt](https://github.com/stubbedev/phpelt) is the command that runs tests
with it and reads its reports: it merges and converts them, gates a change and
chooses the tests a change can reach.

[![CI](https://github.com/stubbedev/opcov/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/stubbedev/opcov/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/stubbedev/opcov)](https://github.com/stubbedev/opcov/releases)
[![Packagist](https://img.shields.io/packagist/v/opcov/opcov?label=opcov%2Fopcov)](https://packagist.org/packages/opcov/opcov)
[![License](https://img.shields.io/github/license/stubbedev/opcov)](LICENSE)

## What it measures

- **Lines**, following PCOV's executable-line rules.
- **Every branch outcome**, each with its kind: `if`/`elseif` true and false
  (including an implicit `else`), `&&`/`||`/`and`/`or`, both sides of `??`,
  `??=`, `?:` and `?->`, every `match` arm and "no arm", every `switch` case,
  each `catch`, and `finally` entered normally or by an exception.
- **Loops** that never ran zero times and loops that never ran two or more
  times in one activation.
- **Which tests** hit each line, outcome and loop finding.

opcov never rewrites source. It builds the engine's control-flow graph of
every selected function and puts fire-once probes on the opcodes that start a
line, decide a branch or run a loop; a probe records what happened and puts the
real handler back, so seen code runs at full speed. Unselected files run
exactly as without opcov. See [how-it-works.md](docs/how-it-works.md) and
[branch-semantics.md](docs/branch-semantics.md).

## Performance

Instructions executed relative to the same run without coverage, median of 3
runs, PHP 8.5.13. opcov collects lines, outcomes and loops; PCOV lines only.

| Workload | opcov | PCOV | Xdebug lines | Xdebug branch/path |
|---|---|---|---|---|
| Laravel package feature tests (367 tests) | **1.01x** | 2.79x | 8.30x | timed out (>15 min) |
| Carbon unit suite (6,349 tests) | **1.10x** | 2.37x | 22.09x | timed out (>15 min) |
| Branch-heavy loop, 400k calls | **1.05x** | 3.65x | 17.25x | timed out (>15 min) |
| 20,000 tiny tests | **3.17x** | 3.72x | 59.47x | 151.04x |

Gating a real branch (symfony/string, 2,932 tests), the coverage run takes 314
times as long under Xdebug path coverage as under opcov
([gate.md](docs/gate.md)). On a 5.15-million-line corpus (Symfony, Laravel,
Drupal, Doctrine, PHPUnit) 99.997% of source outcomes map to a source construct
with an exact span ([scale.md](docs/scale.md),
[branch-semantics.md](docs/branch-semantics.md)). Full tables, method and
profiles: [benchmarks.md](docs/benchmarks.md).

## Install

Every channel installs a prebuilt extension; none needs Rust. Pick the
artifact matching your PHP minor version and thread safety (`php -v`).

```sh
pie install opcov/opcov
```

```dockerfile
FROM php:8.5-cli
COPY --from=ghcr.io/stubbedev/opcov:0.8.4-php8.5 / /
```

```sh
nix shell github:stubbedev/opcov#php85-with-opcov
```

Supported: PHP 8.4, 8.5 and 8.6, NTS and ZTS; Linux glibc and musl on x86_64
and arm64; macOS arm64. Release archives with checksums and attestations, and
every other channel, are in [install.md](docs/install.md). Loading the
extension changes nothing until `opcov.enabled=1`.

## Run tests with it

`phpelt coverage run` starts the command after `--` with the extension switched
on for every PHP process of it, paratest workers included, and writes one
report. The project needs no package and no change to `phpunit.xml`:

```sh
go install github.com/stubbedev/phpelt@latest
phpelt coverage run -o build/opcov.json -- vendor/bin/phpunit
phpelt coverage run -o build/opcov.json -- vendor/bin/pest --parallel
phpelt coverage convert -f clover -o clover.xml build/opcov.json
git diff -U0 origin/main... | phpelt coverage gate --report build/opcov.json --diff -
```

`phpelt coverage check` checks the change since the last check in one command.
phpelt's [README](https://github.com/stubbedev/phpelt#readme) and
`phpelt coverage --help` describe every command.

Without phpelt, a script collects through the `\opcov\` functions and the
`opcov.*` INI settings ([configuration.md](docs/configuration.md)).

## Coming from the `opcov` command or `opcov/phpunit`

Both ended with version 0.8.4, whose
[documentation](https://github.com/stubbedev/opcov/tree/v0.8.4/docs) stays at
its tag. phpelt takes their place:

| Until 0.8.4 | Now |
|---|---|
| `opcov-phpunit <command>`, `OpCov\PHPUnit\Extension` in `phpunit.xml` | `phpelt coverage run -- <command>` |
| `opcov merge`, `convert`, `gate`, `impact`, `stitch`, `check`, `doctor` | `phpelt coverage merge`, `convert`, `gate`, `impact`, `stitch`, `check`, `doctor` |
| `opcov-cov` | `phpelt coverage convert -f php` or `-f php-12` |
| `opcov consumers` | `phpelt uses` |
| `opcov graph` | `phpelt graph` |
| `opcov serve` | no process to keep running: each command reads what the last one kept on disk; editors use `phpelt lsp` |
| `OpCov\PHPUnit\Driver` | nothing to name: `phpelt coverage run -- vendor/bin/phpunit --coverage-html build/html` writes the reports PHPUnit is asked for |

Options and the JSON of the commands differ; `--help` lists them. The report
is the same, `opcov-report/2`. `phpelt coverage run`
starts the PHP itself: for tests in a container, run phpelt in the container.

## Comparison

| | opcov | PCOV | Xdebug | [turbocov](https://github.com/shipmonk-rnd/turbocov) |
|---|---|---|---|---|
| Lines | yes | yes | yes | yes |
| Branch outcomes | every outcome, named by kind | no | branch/path coverage | no |
| Both sides of `??`, `?:`, `?->` | yes | no | no | no |
| Loops run zero / two or more times | yes | no | no | no |
| Own report with per-test attribution | yes | no (via php-code-coverage) | no (via php-code-coverage) | no |
| Carbon suite overhead (instructions) | 1.10x | 2.37x | 22.09x lines; branch timed out | 1.02x |

opcov builds on turbocov's probe mechanism. Every difference from Xdebug and
PCOV is listed in [branch-semantics.md](docs/branch-semantics.md).

## Documentation

[docs/README.md](docs/README.md) indexes every page. The most used:

- [install.md](docs/install.md): every install channel and platform requirement
- [configuration.md](docs/configuration.md): INI settings and the `\opcov\` API
- [report-schema.md](docs/report-schema.md): the report, its version policy and how reports merge
- [gate.md](docs/gate.md): gating a change, compared with an Xdebug-based gate
- [troubleshooting.md](docs/troubleshooting.md): every refusal message and its fix
- [support.md](docs/support.md): versioning and supported PHP versions
- [CHANGELOG.md](CHANGELOG.md): release notes

opcov is pre-1.0: before 1.0.0 a minor release may break compatibility.

## Development

```sh
nix develop
just check
```

`just check` runs formatting, lints, dependency checks, the Rust tests, the
build and the `.phpt` suite. Dev shells per PHP version, sanitizers, the
parity suite and commit conventions are in
[contributing.md](docs/contributing.md).

## License

MIT; see [LICENSE](LICENSE).
