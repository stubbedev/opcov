use std::io::{self, Write};
use std::path::Path;

use std::collections::BTreeMap;

use opcov_php::{
    Answer, Changed, FileChange, Index, Project, Query, Request, Resolution, RouteEntry,
    RouteTable, Target, Tree, Untyped,
};
use serde::{Deserialize, Serialize};

use crate::changes::{Change, ChangeSet, FileChange as Lines};
use crate::failure::Failure;
use crate::{index, routes, serve};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Entered {
    member: String,
    routes: Vec<RouteEntry>,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct Answered {
    pub(crate) answer: Answer,
    pub(crate) routes: Vec<Entered>,
    pub(crate) unresolved: Vec<Untyped>,
}

#[derive(Debug, Serialize)]
pub(crate) struct Found {
    #[serde(flatten)]
    pub(crate) answer: Answer,
    pub(crate) routes: Vec<Entered>,
    pub(crate) unresolved: Vec<Untyped>,
    served: bool,
}

impl Found {
    fn of(answered: Answered, served: bool) -> Self {
        return Self {
            answer: answered.answer,
            routes: answered.routes,
            unresolved: answered.unresolved,
            served,
        };
    }
}

pub(crate) fn changes(set: &ChangeSet) -> Vec<FileChange> {
    return set
        .files()
        .map(|(path, lines)| {
            let changed = match lines {
                Lines::Whole => Changed::Whole,
                Lines::Parts(parts) => {
                    let mut ranges = Vec::new();
                    let mut deletions = Vec::new();
                    for part in parts {
                        match part {
                            Change::Lines(range) => {
                                ranges.push((range.first().get(), range.last().get()));
                            }
                            Change::Deletion { before, .. } => deletions.push(before.get()),
                        }
                    }
                    Changed::Parts { ranges, deletions }
                }
            };
            return FileChange {
                path: path.to_string_lossy().into_owned(),
                changed,
            };
        })
        .collect();
}

pub(crate) fn request(
    json: Option<&[u8]>,
    targets: &[String],
    within: &[String],
    has_diff: bool,
    source: &str,
) -> Result<Request, Failure> {
    let mut request = match json {
        Some(bytes) => serde_json::from_slice::<Request>(bytes)
            .map_err(|error| return Failure::failed(format!("{source}: {error}")))?,
        None => Request::default(),
    };
    for target in targets {
        request.targets.push(
            target
                .parse::<Target>()
                .map_err(|error| return Failure::failed(error.to_string()))?,
        );
    }
    request.within.extend(within.iter().cloned());
    if request.targets.is_empty() && !has_diff {
        return Err(Failure::failed(
            "no targets: pass --diff, --target or a --request with targets".to_owned(),
        ));
    }
    return Ok(request);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Via {
    Serve,
    Process,
}

fn entered(table: &RouteTable, tree: &Tree) -> Result<Vec<Entered>, Failure> {
    let consumers = tree
        .consumers
        .iter()
        .filter_map(|consumer| return consumer.member.as_deref())
        .map(|member| {
            return member
                .parse::<Target>()
                .map_err(|error| return Failure::failed(error.to_string()));
        })
        .collect::<Result<Vec<Target>, Failure>>()?;
    let entered: BTreeMap<String, Vec<RouteEntry>> = tree
        .changed
        .iter()
        .map(|member| return &member.target)
        .chain(&consumers)
        .map(|target| return (target.to_string(), table.entering(target).to_vec()))
        .filter(|(_, routes)| return !routes.is_empty())
        .collect();
    return Ok(entered
        .into_iter()
        .map(|(member, routes)| return Entered { member, routes })
        .collect());
}

pub(crate) fn answer(
    project: &Project,
    index: &Index,
    query: &Query,
    routes: Option<&Path>,
) -> Result<Answered, Failure> {
    let answer = index.answer(query);
    let table = routes::table(routes, project, index)?;
    let entered = entered(&table, &answer.tree)?;
    return Ok(Answered {
        answer,
        routes: entered,
        unresolved: index.unresolved(),
    });
}

pub(crate) fn find(
    root: &Path,
    query: &Query,
    routes: Option<&Path>,
    via: Via,
    sources: index::Sources,
) -> Result<Found, Failure> {
    if via == Via::Serve
        && let Some(answered) = serve::ask(root, query, routes, sources)?
    {
        return Ok(Found::of(answered, true));
    }
    let project = index::open(root, routes.map(Path::to_path_buf), sources)?;
    let index = sources.build(&project)?;
    return Ok(Found::of(answer(&project, &index, query, routes)?, false));
}

fn render_unresolved(out: &mut dyn Write, tree: &Tree) -> io::Result<()> {
    if tree.unresolved_uses.is_empty() {
        return Ok(());
    }
    writeln!(out, "uses opcov could not type, so they are no consumers:")?;
    for unresolved in &tree.unresolved_uses {
        writeln!(
            out,
            "  {}:{}\t{}\tuses {}: {}",
            unresolved.path,
            unresolved.line,
            unresolved
                .member
                .as_deref()
                .unwrap_or("(outside any function)"),
            unresolved.target,
            unresolved.reason.describe()
        )?;
    }
    return Ok(());
}

pub(crate) fn render_text(out: &mut dyn Write, found: &Found) -> io::Result<()> {
    if !found.answer.tree.changed.is_empty() {
        writeln!(out, "changed members:")?;
        for member in &found.answer.tree.changed {
            writeln!(
                out,
                "  {}:{}-{}\t{}",
                member.path, member.first, member.last, member.target
            )?;
        }
    }
    if !found.answer.tree.consumers.is_empty() {
        writeln!(out, "consumers:")?;
        for consumer in &found.answer.tree.consumers {
            let member = consumer
                .member
                .as_deref()
                .unwrap_or("(outside any function)");
            let uses: Vec<&str> = consumer.uses.iter().map(String::as_str).collect();
            let by_name = match consumer.resolution {
                Resolution::Typed => "",
                Resolution::Dispatched => ", possible",
                Resolution::ByName => ", by name",
                Resolution::Unresolved(_) => ", unresolved",
            };
            writeln!(
                out,
                "  {}:{}-{}\t{member}\t[depth {}{by_name}] uses {}",
                consumer.path,
                consumer.first,
                consumer.last,
                consumer.depth,
                uses.join(", ")
            )?;
        }
    }
    render_unresolved(out, &found.answer.tree)?;
    if !found.routes.is_empty() {
        writeln!(out, "entered by routes:")?;
        for entered in &found.routes {
            for entry in &entered.routes {
                writeln!(
                    out,
                    "  {}\t{} ({})",
                    entered.member, entry.route, entry.runs
                )?;
            }
        }
    }
    if !found.answer.tree.untyped.is_empty() {
        writeln!(
            out,
            "matched by name only, the analyzer could not type them:"
        )?;
        for untyped in &found.answer.tree.untyped {
            writeln!(out, "  {}\t{}", untyped.path, untyped.error)?;
        }
    }
    if !found.unresolved.is_empty() {
        writeln!(
            out,
            "loads opcov cannot follow, so the files they load are not searched:"
        )?;
        for unresolved in &found.unresolved {
            writeln!(out, "  {}\t{}", unresolved.path, unresolved.error)?;
        }
    }
    return writeln!(
        out,
        "consumers: {} changed member(s), {} consumer(s), {} by name, {} untyped use(s); analysed {} of {} project file(s); {} file(s) indexed, {} model(s), {} facade(s){}",
        found.answer.tree.changed.len(),
        found.answer.tree.consumers.len(),
        found.answer.tree.by_name(),
        found.answer.tree.unresolved_uses.len(),
        found.answer.tree.analysed,
        found.answer.index.sources,
        found.answer.index.scanned,
        found.answer.index.models,
        found.answer.index.facades,
        if found.served {
            "; answered by opcov serve"
        } else {
            ""
        }
    );
}

pub(crate) fn render_json(out: &mut dyn Write, found: &Found) -> io::Result<()> {
    serde_json::to_writer(&mut *out, found)?;
    return writeln!(out);
}

pub(crate) fn render_files(out: &mut dyn Write, found: &Found) -> io::Result<()> {
    for consumer in found.answer.tree.gated() {
        writeln!(
            out,
            "{}:{}-{}",
            consumer.path, consumer.first, consumer.last
        )?;
    }
    return render_excluded(&mut io::stderr().lock(), "consumers", &found.answer.tree);
}

pub(crate) fn render_excluded(out: &mut dyn Write, command: &str, tree: &Tree) -> io::Result<()> {
    let excluded = tree.by_name();
    if excluded > 0 {
        writeln!(
            out,
            "{command}: left out {excluded} consumer(s) matched by name only: no chain of typed uses connects them to a changed member, so they are not gated (`opcov consumers` lists them as `by name`)"
        )?;
    }
    let untyped = tree.unresolved_uses.len();
    if untyped > 0 {
        writeln!(
            out,
            "{command}: left out {untyped} use(s) opcov could not type: their receiver's type or member's name is unknown, so they are no consumers (`opcov consumers` lists them under `uses opcov could not type`)"
        )?;
    }
    return Ok(());
}
