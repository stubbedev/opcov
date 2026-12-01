#![forbid(unsafe_code)]
#![expect(
    clippy::redundant_pub_crate,
    reason = "rustc's unreachable_pub, which the workspace denies, requires pub(crate) in private modules"
)]

use std::collections::BTreeMap;
use std::env;
use std::fmt;
use std::fs::{self, File};
use std::io::{self, BufReader, Read, Write};
use std::path::{Path, PathBuf};
use std::process::ExitCode;

use clap::{Args, Parser, Subcommand, ValueEnum};
use opcov_core::report::merge_streams;
use opcov_php::Query;

mod changes;
mod check;
mod checkup;
mod consumers;
mod convert;
mod doctor;
mod failure;
mod gate;
mod graph;
mod impact;
mod index;
mod iterables;
mod local;
mod output;
mod routes;
mod serve;
mod snapshot;
mod source;
mod spool;
mod stitch;
mod stream;
mod view;
mod xml;

use changes::{ChangeSet, Patch, parse_diff, parse_list};
use convert::{Format, convert};
use failure::{Failure, Severity, Verdict};
use output::{write_atomically, write_stderr, write_stdout};

#[global_allocator]
static ALLOCATOR: mimalloc::MiMalloc = mimalloc::MiMalloc;

#[derive(Debug, Parser)]
#[command(name = "opcov", version, about)]
struct Cli {
    #[command(subcommand)]
    command: Command,
}

#[derive(Debug, Subcommand)]
enum Command {
    #[command(about = "Merge opcov reports of parallel runs into one report")]
    Merge(MergeArgs),
    #[command(about = "Convert an opcov report to Clover, Cobertura, lcov or HTML")]
    Convert(ConvertArgs),
    #[command(about = "Check the changed functions of a change set against a report")]
    Gate(GateArgs),
    #[command(
        about = "Choose the tests a change can affect from a baseline report, and show the baseline coverage of the changed functions"
    )]
    Impact(ImpactArgs),
    #[command(
        about = "Lay a run of the tests a change reaches over a baseline report, giving the report of a run of every test"
    )]
    Stitch(StitchArgs),
    #[command(
        about = "Find the code that uses changed PHP members: methods, functions, constants, properties and the code the framework calls"
    )]
    Consumers(ConsumersArgs),
    #[command(
        about = "Describe a PHP change as a graph of its changed members and their consumers on both sides of the diff, as JSON for review tools"
    )]
    Graph(GraphArgs),
    #[command(
        about = "Keep the PHP index of a project warm and up to date, so opcov consumers answers in milliseconds"
    )]
    Serve(ServeArgs),
    #[command(
        about = "Check a PHP change: run the tests that reach it, keep the report current, and gate the changed code and its consumers"
    )]
    Check(CheckArgs),
    #[command(
        about = "Check that PHP can collect coverage with opcov, or with --report diagnose a report"
    )]
    Doctor(DoctorArgs),
}

#[derive(Debug, Args)]
struct MergeArgs {
    #[arg(required = true, value_name = "INPUT", help = "Reports to merge")]
    inputs: Vec<PathBuf>,
    #[arg(
        short = 'o',
        long = "output",
        value_name = "OUT",
        help = "Merged report to write"
    )]
    output: PathBuf,
}

#[derive(Debug, Args)]
struct ConvertArgs {
    #[arg(value_name = "REPORT", help = "opcov report to convert")]
    report: PathBuf,
    #[arg(long, value_enum, help = "Format to write")]
    format: Format,
    #[arg(
        short = 'o',
        long = "output",
        value_name = "OUT",
        help = "File to write"
    )]
    output: PathBuf,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, ValueEnum)]
enum OutputFormat {
    Text,
    Json,
}

#[derive(Debug, Args)]
#[group(required = true, multiple = false)]
struct ChangesArgs {
    #[arg(
        long,
        value_name = "DIFF",
        help = "Unified diff of the change (`git diff -U0`), or `-` for standard input"
    )]
    diff: Option<PathBuf>,
    #[arg(
        long,
        value_name = "ENTRY",
        num_args = 1..,
        help = "Changed files as `path[:start-end,...]`, or `@listfile` with one entry per line (`@-` reads standard input)"
    )]
    files: Vec<String>,
}

#[derive(Debug, Args)]
struct Location {
    #[arg(
        long,
        value_name = "N",
        default_value_t = 1,
        help = "Leading path components to strip from diff paths (1 removes git's `a/` and `b/`)"
    )]
    strip: usize,
    #[arg(
        long,
        value_name = "DIR",
        help = "Directory that changed paths are relative to [default: the current directory]"
    )]
    base: Option<PathBuf>,
}

impl Location {
    fn base(&self) -> Result<PathBuf, Failure> {
        return self.base.as_ref().map_or_else(
            || {
                return env::current_dir().map_err(|error| {
                    return Failure::io("resolve", Path::new("the current directory"), &error);
                });
            },
            |base| return Ok(base.clone()),
        );
    }
}

#[derive(Debug, Args)]
struct GateArgs {
    #[arg(long, value_name = "REPORT", help = "opcov report to check")]
    report: PathBuf,
    #[command(flatten)]
    changes: ChangesArgs,
    #[command(flatten)]
    location: Location,
    #[arg(long, value_enum, default_value_t = OutputFormat::Text, help = "Output format")]
    format: OutputFormat,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, ValueEnum)]
enum ImpactFormat {
    Text,
    Json,
    Filter,
}

#[derive(Debug, Args)]
struct ImpactArgs {
    #[arg(
        long,
        value_name = "REPORT",
        help = "Baseline report: a run of the commit the diff starts from"
    )]
    report: PathBuf,
    #[arg(
        long,
        value_name = "DIFF",
        help = "Unified diff from the baseline's commit to the working tree (`git diff -U0 <commit>`), or `-` for standard input"
    )]
    diff: PathBuf,
    #[command(flatten)]
    location: Location,
    #[arg(
        long,
        value_name = "PATH",
        help = "File or directory, relative to the base, whose changes cannot affect a test (repeatable)"
    )]
    ignore: Vec<PathBuf>,
    #[arg(
        long,
        help = "Also select every test that ran a changed file, as `opcov stitch` needs"
    )]
    whole_files: bool,
    #[arg(long, value_enum, default_value_t = ImpactFormat::Text, help = "Output format: text, json, or a PHPUnit/Pest --filter expression")]
    format: ImpactFormat,
}

#[derive(Debug, Args)]
struct StitchArgs {
    #[arg(
        long,
        value_name = "REPORT",
        help = "Baseline report: a run of every test on the commit the diff starts from"
    )]
    baseline: PathBuf,
    #[arg(
        long,
        value_name = "REPORT",
        help = "Report of the working tree's run of the tests `opcov impact --whole-files` selects"
    )]
    partial: PathBuf,
    #[arg(
        long,
        value_name = "DIFF",
        help = "Unified diff from the baseline's commit to the working tree (`git diff -U0 <commit>`), or `-` for standard input"
    )]
    diff: PathBuf,
    #[command(flatten)]
    location: Location,
    #[arg(
        long,
        value_name = "PATH",
        help = "File or directory, relative to the base, whose changes cannot affect a test (repeatable)"
    )]
    ignore: Vec<PathBuf>,
    #[arg(
        short = 'o',
        long = "output",
        value_name = "OUT",
        help = "Stitched report to write"
    )]
    output: PathBuf,
}

#[derive(Debug, Args)]
struct ConsumersArgs {
    #[arg(
        long,
        value_name = "DIR",
        help = "Project root, the directory holding composer.json and vendor/ [default: the current directory]"
    )]
    root: Option<PathBuf>,
    #[arg(
        long,
        value_name = "TARGET",
        help = "A member to find the uses of: `method Class::name`, `constant Class::NAME`, `property Class::name`, `function name` or `global-constant NAME` (repeatable)"
    )]
    target: Vec<String>,
    #[arg(
        long,
        value_name = "FILE",
        help = "JSON request with targets and within, or `-` for standard input"
    )]
    request: Option<PathBuf>,
    #[arg(
        long,
        value_name = "PATH",
        help = "Search only this directory or file, relative to the root (repeatable) [default: every autoloaded project source]"
    )]
    path: Vec<String>,
    #[arg(
        long,
        value_name = "DIFF",
        help = "Unified diff of the change, relative to the root (`git diff -U0`), or `-` for standard input: its changed members are targets"
    )]
    diff: Option<PathBuf>,
    #[arg(
        long,
        value_name = "N",
        default_value_t = 1,
        help = "Leading path components to strip from diff paths (1 removes git's `a/` and `b/`)"
    )]
    strip: usize,
    #[arg(
        long,
        value_name = "N",
        default_value_t = 1,
        help = "Call-graph levels to follow: 1 finds the code that uses the targets, 2 also the code that uses the typed consumers"
    )]
    depth: u32,
    #[arg(
        long,
        value_name = "JSON",
        help = "Laravel's route table, as `php artisan route:list --json -vv` writes it: each changed member and consumer a route runs lists that route, as its action, its controller's constructor or its middleware"
    )]
    routes: Option<PathBuf>,
    #[arg(
        long,
        value_enum,
        default_value_t = ConsumersFormat::Text,
        help = "Output format: text, json, or files (one `path:first-last` per typed consumer, for `opcov gate --files @-`; consumers matched by name only are left out and counted on standard error)"
    )]
    format: ConsumersFormat,
    #[arg(
        long,
        help = "Also index and search the autoload-dev sources, so the tests that use the targets are consumers"
    )]
    tests: bool,
    #[arg(
        long,
        help = "Search in this process even when opcov serve runs for the project"
    )]
    no_serve: bool,
}

#[derive(Debug, Args)]
struct GraphArgs {
    #[arg(
        long,
        value_name = "DIR",
        help = "Project root, the directory holding composer.json and vendor/, checked out at the head of the change [default: the current directory]"
    )]
    root: Option<PathBuf>,
    #[arg(
        long,
        value_name = "DIFF",
        required_unless_present = "base",
        conflicts_with = "base",
        help = "Unified diff from the base to the working tree, relative to the root (`git diff $(git merge-base origin/main HEAD)`), or `-` for standard input"
    )]
    diff: Option<PathBuf>,
    #[arg(
        long,
        value_name = "REVISION",
        help = "Git revision the change merges into, instead of --diff: the change is git's diff from the merge base to --head"
    )]
    base: Option<String>,
    #[arg(
        long,
        value_name = "REVISION",
        requires = "base",
        help = "Git revision to describe instead of the working tree, read from git without a checkout [default: the working tree]"
    )]
    head: Option<String>,
    #[arg(
        long,
        value_name = "N",
        default_value_t = 1,
        help = "Leading path components to strip from diff paths (1 removes git's `a/` and `b/`)"
    )]
    strip: usize,
    #[arg(
        long,
        value_name = "PATH",
        help = "Search only this directory or file, relative to the root (repeatable) [default: every autoloaded project source]"
    )]
    path: Vec<String>,
    #[arg(
        long,
        value_name = "N",
        default_value_t = 2,
        help = "Call-graph levels of consumers to follow on each side (see opcov consumers --depth)"
    )]
    depth: u32,
    #[arg(
        long,
        value_name = "JSON",
        help = "Laravel's route table at the head, as `php artisan route:list --json -vv` writes it: each route is listed on the methods it runs (its action, its controller's constructor and its middleware), and a route whose method is gone is a risk"
    )]
    routes: Option<PathBuf>,
    #[arg(
        long,
        help = "Also index the autoload-dev sources, so the tests that use changed code are nodes, marked as PHPUnit or Pest tests"
    )]
    tests: bool,
    #[arg(
        long,
        value_name = "REPORT",
        help = "Baseline opcov report of the base: each member at the base gets its line and branch coverage and the tests that reached it, and untested ones are a risk"
    )]
    report: Option<PathBuf>,
    #[arg(
        long,
        value_enum,
        default_value_t = GraphFormat::Json,
        help = "Output format: json, the whole graph for review tools, or markdown, a summary of its risks, changed members, entry points and namespaces for a pull request comment"
    )]
    format: GraphFormat,
    #[arg(
        long,
        help = "Describe the change in this process even when opcov serve runs for the project"
    )]
    no_serve: bool,
    #[arg(
        long,
        value_name = "URL",
        requires = "base",
        help = "Link each member in the markdown to its lines: {commit}, {path}, {first} and {last} are filled in, e.g. https://github.com/OWNER/REPO/blob/{commit}/{path}#L{first}-L{last}"
    )]
    link_template: Option<String>,
}

#[derive(Debug, Args)]
struct CheckArgs {
    #[arg(
        long,
        value_name = "DIR",
        help = "Project root, the directory holding composer.json and vendor/ [default: the current directory]"
    )]
    root: Option<PathBuf>,
    #[arg(
        long,
        value_name = "REPORT",
        help = "The report the test command writes, kept as the baseline between checks"
    )]
    report: PathBuf,
    #[arg(
        long,
        value_name = "N",
        default_value_t = 2,
        help = "Call-graph levels of consumers to gate (see opcov consumers --depth)"
    )]
    depth: u32,
    #[arg(
        long,
        value_name = "PATH",
        help = "A file or directory, relative to the root, whose changes cannot affect a test (repeatable)"
    )]
    ignore: Vec<PathBuf>,
    #[arg(
        long,
        help = "Search for consumers in this process instead of starting or asking opcov serve"
    )]
    no_serve: bool,
    #[arg(
        last = true,
        required = true,
        value_name = "COMMAND",
        help = "The test command, run in the root; --filter <expression> is appended to run a selection"
    )]
    command: Vec<String>,
}

#[derive(Debug, Args)]
struct ServeArgs {
    #[arg(
        long,
        value_name = "DIR",
        help = "Project root, the directory holding composer.json and vendor/ [default: the current directory]"
    )]
    root: Option<PathBuf>,
    #[arg(long, help = "Stop the opcov serve running for the project")]
    stop: bool,
    #[arg(
        long,
        value_name = "SECONDS",
        conflicts_with = "stop",
        help = "Stop after this many seconds without a query [default: run until stopped]"
    )]
    idle_timeout: Option<u64>,
    #[arg(
        long,
        value_name = "JSON",
        conflicts_with = "stop",
        help = "Laravel's route table, as `php artisan route:list --json -vv` writes it: the served index reads routes from it instead of from the route scripts (a query that passes another one rebuilds the index with that one)"
    )]
    routes: Option<PathBuf>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, ValueEnum)]
enum GraphFormat {
    Json,
    Markdown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, ValueEnum)]
enum ConsumersFormat {
    Text,
    Json,
    Files,
}

#[derive(Debug, Args)]
struct DoctorArgs {
    #[arg(
        long,
        value_name = "REPORT",
        help = "opcov report to diagnose: list outcomes that match no source construct"
    )]
    report: Option<PathBuf>,
    #[arg(
        long,
        value_name = "BINARY",
        conflicts_with = "report",
        help = "PHP binary whose INI files and extensions to check [default: php]"
    )]
    php: Option<PathBuf>,
    #[arg(long, value_enum, default_value_t = OutputFormat::Text, help = "Output format")]
    format: OutputFormat,
}

fn merge(args: &MergeArgs) -> Result<Verdict, Failure> {
    let names: Vec<_> = args
        .inputs
        .iter()
        .map(|path| return path.display())
        .collect();
    write_atomically(&args.output, |out| {
        return merge_streams(
            &args.inputs,
            |path| return File::open(path).map(BufReader::new),
            out,
        )
        .map_err(|error| return Failure::merge(&error, &names));
    })?;
    return Ok(Verdict::Clean);
}

fn convert_report(args: &ConvertArgs) -> Result<Verdict, Failure> {
    let header = stream::header(&args.report)?;
    write_atomically(&args.output, |out| {
        return convert(&args.report, &header, args.format, out);
    })?;
    return Ok(Verdict::Clean);
}

fn read_input(path: &Path) -> Result<Vec<u8>, Failure> {
    if path == Path::new("-") {
        let mut buffer = Vec::new();
        io::stdin()
            .lock()
            .read_to_end(&mut buffer)
            .map_err(|error| return Failure::io("read", Path::new("standard input"), &error))?;
        return Ok(buffer);
    }
    return fs::read(path).map_err(|error| return Failure::io("read", path, &error));
}

fn describe(path: &Path) -> String {
    if path == Path::new("-") {
        return "standard input".to_owned();
    }
    return path.display().to_string();
}

fn invalid(error: &changes::ChangeError) -> Failure {
    return Failure::failed(error.to_string());
}

fn read_patch(diff: &Path, strip: usize) -> Result<Patch, Failure> {
    let input = read_input(diff)?;
    return parse_diff(&describe(diff), &input, strip).map_err(|error| return invalid(&error));
}

fn read_changes(args: &GateArgs) -> Result<ChangeSet, Failure> {
    if let Some(diff) = &args.changes.diff {
        return read_patch(diff, args.location.strip)
            .map(|patch| return ChangeSet::of_patch(&patch));
    }
    let mut set = ChangeSet::default();
    for entry in &args.changes.files {
        let parsed = match entry.strip_prefix('@') {
            Some(list) => {
                let path = Path::new(list);
                let bytes = read_input(path)?;
                let text = String::from_utf8(bytes).map_err(|error| {
                    return Failure::failed(format!(
                        "file list {} is not UTF-8: {error}",
                        describe(path)
                    ));
                })?;
                parse_list(&describe(path), &text)
            }
            None => parse_list("argument", entry),
        };
        set.merge(parsed.map_err(|error| return invalid(&error))?);
    }
    return Ok(set);
}

fn emit_result<T>(
    format: OutputFormat,
    result: &T,
    text: fn(&mut dyn Write, &T) -> io::Result<()>,
    json: fn(&mut dyn Write, &T) -> io::Result<()>,
) -> Result<(), Failure> {
    return write_stdout(|out| {
        return match format {
            OutputFormat::Text => text(out, result),
            OutputFormat::Json => json(out, result),
        };
    });
}

fn gate_report(args: &GateArgs) -> Result<Verdict, Failure> {
    let header = stream::header(&args.report)?;
    let changes = read_changes(args)?;
    let base = args.location.base()?;
    let result = gate::evaluate(&args.report, &header, &changes, &base)?;
    emit_result(args.format, &result, gate::render_text, gate::render_json)?;
    return Ok(result.verdict());
}

fn impact_report(args: &ImpactArgs) -> Result<Verdict, Failure> {
    let header = stream::header(&args.report)?;
    let patch = read_patch(&args.diff, args.location.strip)?;
    let base = args.location.base()?;
    let scope = if args.whole_files {
        impact::Scope::Files
    } else {
        impact::Scope::Functions
    };
    let result = impact::evaluate(&args.report, &header, &patch, &base, &args.ignore, scope)?;
    match args.format {
        ImpactFormat::Text => emit_result(
            OutputFormat::Text,
            &result,
            impact::render_text,
            impact::render_json,
        )?,
        ImpactFormat::Json => emit_result(
            OutputFormat::Json,
            &result,
            impact::render_text,
            impact::render_json,
        )?,
        ImpactFormat::Filter => return emit_filter(&result),
    }
    return Ok(result.verdict());
}

fn stitch_report(args: &StitchArgs) -> Result<Verdict, Failure> {
    let patch = read_patch(&args.diff, args.location.strip)?;
    let base = args.location.base()?;
    return stitch::run(
        &stitch::Inputs {
            baseline: &args.baseline,
            partial: &args.partial,
            output: &args.output,
            base: &base,
            ignore: &args.ignore,
        },
        &patch,
    );
}

fn project_root(root: Option<&Path>) -> Result<PathBuf, Failure> {
    return root.map_or_else(
        || {
            return env::current_dir().map_err(|error| {
                return Failure::io("resolve", Path::new("the current directory"), &error);
            });
        },
        |root| return Ok(root.to_path_buf()),
    );
}

fn check_command(args: &CheckArgs) -> Result<Verdict, Failure> {
    let root = project_root(args.root.as_deref())?;
    return check::run(&check::Inputs {
        root: &root,
        report: &args.report,
        depth: args.depth,
        ignore: &args.ignore,
        command: &args.command,
        via: if args.no_serve {
            consumers::Via::Process
        } else {
            consumers::Via::Serve
        },
    });
}

fn serve_command(args: &ServeArgs) -> Result<Verdict, Failure> {
    let root = project_root(args.root.as_deref())?;
    if args.stop {
        let stopped = serve::stop(&root)?;
        write_stdout(|out| {
            return writeln!(
                out,
                "{}",
                if stopped {
                    "opcov serve stopped"
                } else {
                    "opcov serve is not running"
                }
            );
        })?;
        return Ok(Verdict::Clean);
    }
    serve::serve(
        &root,
        args.idle_timeout.map(std::time::Duration::from_secs),
        absolute(args.routes.as_deref())?.as_deref(),
    )?;
    return Ok(Verdict::Clean);
}

fn consumers_report(args: &ConsumersArgs) -> Result<Verdict, Failure> {
    let root = project_root(args.root.as_deref())?;
    let json = args.request.as_deref().map(read_input).transpose()?;
    let source = args.request.as_deref().map_or_else(String::new, describe);
    let changes = args
        .diff
        .as_deref()
        .map(|diff| return read_patch(diff, args.strip))
        .transpose()?
        .map(|patch| return consumers::changes(&ChangeSet::of_patch(&patch)));
    let request = consumers::request(
        json.as_deref(),
        &args.target,
        &args.path,
        changes.is_some(),
        &source,
    )?;
    let query = Query {
        changes: changes.unwrap_or_default(),
        request,
        depth: args.depth,
    };
    let via = if args.no_serve {
        consumers::Via::Process
    } else {
        consumers::Via::Serve
    };
    let found = consumers::find(
        &root,
        &query,
        absolute(args.routes.as_deref())?.as_deref(),
        via,
        index::Sources::of(args.tests),
    )?;
    write_stdout(|out| {
        return match args.format {
            ConsumersFormat::Text => consumers::render_text(out, &found),
            ConsumersFormat::Json => consumers::render_json(out, &found),
            ConsumersFormat::Files => consumers::render_files(out, &found),
        };
    })?;
    return Ok(Verdict::Clean);
}

fn absolute(path: Option<&Path>) -> Result<Option<PathBuf>, Failure> {
    return path
        .map(|path| {
            return std::path::absolute(path)
                .map_err(|error| return Failure::io("resolve", path, &error));
        })
        .transpose();
}

fn graph_report(args: &GraphArgs) -> Result<Verdict, Failure> {
    let root = project_root(args.root.as_deref())?;
    let (source, diff, strip, head, links) = match (&args.diff, &args.base) {
        (Some(diff), _) => (
            describe(diff),
            read_input(diff)?,
            args.strip,
            BTreeMap::new(),
            None,
        ),
        (None, Some(base)) => {
            let revisions = graph::revisions(&root, base, args.head.as_deref())?;
            let links = args.link_template.clone().map(|template| {
                return opcov_php::Links {
                    template,
                    base: revisions.base_commit.clone(),
                    head: revisions.head_commit.clone(),
                };
            });
            (revisions.source, revisions.diff, 1, revisions.head, links)
        }
        (None, None) => {
            return Err(Failure::failed(
                "graph needs --diff or --base to know the change".to_owned(),
            ));
        }
    };
    let request = graph::Request {
        source,
        diff,
        strip,
        within: args.path.clone(),
        depth: args.depth,
        sources: index::Sources::of(args.tests),
        routes: absolute(args.routes.as_deref())?,
        report: absolute(args.report.as_deref())?,
        format: match args.format {
            GraphFormat::Json => graph::Format::Json,
            GraphFormat::Markdown => graph::Format::Markdown,
        },
        links,
    };
    let served = if args.no_serve || args.tests || args.head.is_some() {
        None
    } else {
        serve::graph(&root, &request)?
    };
    let rendered = match served {
        Some(rendered) => rendered,
        None => graph::build(&root, &request, &head)?,
    };
    write_stdout(|out| return out.write_all(rendered.as_bytes()))?;
    return Ok(Verdict::Clean);
}

fn emit_filter(result: &impact::ImpactResult<'_>) -> Result<Verdict, Failure> {
    if result.verdict() == Verdict::Findings {
        write_stderr(|out| return impact::render_text(out, result))?;
        return Ok(Verdict::Findings);
    }
    return match impact::filter(result) {
        impact::Filter::Expression(expression) => {
            write_stdout(|out| return writeln!(out, "{expression}"))?;
            Ok(Verdict::Clean)
        }
        impact::Filter::Empty => Ok(Verdict::Clean),
        impact::Filter::Unnamed(names) => {
            write_stderr(|out| {
                return writeln!(
                    out,
                    "impact: run every test, a --filter cannot select {} selected test(s) that are not Class::method, such as {}",
                    names.len(),
                    names.first().map_or("", String::as_str)
                );
            })?;
            Ok(Verdict::Findings)
        }
    };
}

fn doctor(args: &DoctorArgs) -> Result<Verdict, Failure> {
    let Some(report) = &args.report else {
        let php = args
            .php
            .clone()
            .unwrap_or_else(|| return PathBuf::from("php"));
        let found = checkup::run(&php)?;
        emit_result(
            args.format,
            &found,
            checkup::render_text,
            checkup::render_json,
        )?;
        return Ok(found.verdict());
    };
    return doctor_report(report, args.format);
}

fn doctor_report(path: &Path, format: OutputFormat) -> Result<Verdict, Failure> {
    let header = stream::header(path)?;
    let diagnosis = doctor::diagnose(path, &header)?;
    emit_result(format, &diagnosis, doctor::render_text, doctor::render_json)?;
    return Ok(diagnosis.verdict());
}

fn emit(handle: &mut impl Write, message: &dyn fmt::Display) -> io::Result<()> {
    return writeln!(handle, "{message}");
}

fn conclude(code: ExitCode, written: io::Result<()>) -> ExitCode {
    return written.map_or_else(
        |_unwritable| return Severity::Failed.exit_code(),
        |()| return code,
    );
}

fn main() -> ExitCode {
    let cli = match Cli::try_parse() {
        Ok(cli) => cli,
        Err(error) => {
            let rendered = error.render();
            if error.use_stderr() {
                let written = emit(&mut io::stderr().lock(), &rendered);
                return conclude(Severity::Failed.exit_code(), written);
            }
            return conclude(ExitCode::SUCCESS, emit(&mut io::stdout().lock(), &rendered));
        }
    };
    let result = match &cli.command {
        Command::Merge(args) => merge(args),
        Command::Convert(args) => convert_report(args),
        Command::Gate(args) => gate_report(args),
        Command::Impact(args) => impact_report(args),
        Command::Stitch(args) => stitch_report(args),
        Command::Consumers(args) => consumers_report(args),
        Command::Graph(args) => graph_report(args),
        Command::Serve(args) => serve_command(args),
        Command::Check(args) => check_command(args),
        Command::Doctor(args) => doctor(args),
    };
    return match result {
        Ok(verdict) => verdict.exit_code(),
        Err(failure) => {
            let written = emit(&mut io::stderr().lock(), &failure);
            conclude(failure.severity.exit_code(), written)
        }
    };
}
