use std::collections::BTreeMap;
use std::fmt::Display;
use std::io::{self, Write};

use super::entries::{Booting, EntryPoint, Handles, Load, Registered};
use super::review::{Link, NodeCoverage, Ratio};
use super::{Graph, Location, Node, NodeChange, NodeId};
use crate::laravel::Transport;
use crate::target::Resolution;

const SHOWN: usize = 50;

#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct Links {
    pub template: String,
    pub base: String,
    pub head: String,
}

fn encoded(path: &str) -> String {
    let mut encoded = String::with_capacity(path.len());
    for byte in path.bytes() {
        if byte.is_ascii_alphanumeric() || matches!(byte, b'-' | b'.' | b'_' | b'~' | b'/') {
            encoded.push(char::from(byte));
        } else {
            encoded.push('%');
            for digit in [byte >> 4, byte & 0x0f] {
                encoded.extend(
                    char::from_digit(u32::from(digit), 16)
                        .map(|hex| return hex.to_ascii_uppercase()),
                );
            }
        }
    }
    return encoded;
}

impl Links {
    #[expect(
        clippy::literal_string_with_formatting_args,
        reason = "the template's placeholders look like format arguments but are filled in by replace"
    )]
    fn url(&self, commit: &str, location: &Location) -> String {
        return self
            .template
            .replace("{commit}", commit)
            .replace("{path}", &encoded(&location.path))
            .replace("{first}", &location.first.to_string())
            .replace("{last}", &location.last.to_string());
    }

    fn of(&self, node: &Node) -> Option<String> {
        if let Some(head) = &node.head {
            return Some(self.url(&self.head, head));
        }
        return node
            .base
            .as_ref()
            .map(|base| return self.url(&self.base, base));
    }
}

fn code(text: impl Display) -> String {
    return format!("`{text}`");
}

fn cell(text: &str) -> String {
    return text.replace('|', "\\|");
}

const fn change_name(change: NodeChange) -> &'static str {
    return match change {
        NodeChange::Added => "added",
        NodeChange::Removed => "removed",
        NodeChange::SignatureChanged => "signature changed",
        NodeChange::BodyChanged => "body changed",
        NodeChange::FormattingChanged => "formatting only",
        NodeChange::Unchanged => "unchanged",
    };
}

fn ratio(ratio: Ratio) -> String {
    return format!("{}/{}", ratio.covered, ratio.total);
}

fn coverage(coverage: Option<&NodeCoverage>) -> (String, String) {
    return match coverage {
        None => ("-".to_owned(), "-".to_owned()),
        Some(NodeCoverage::Measured {
            lines,
            outcomes,
            tests,
        }) => (
            format!("lines {}, branches {}", ratio(*lines), ratio(*outcomes)),
            tests.len().to_string(),
        ),
        Some(NodeCoverage::NeverLoaded) => ("never loaded".to_owned(), "0".to_owned()),
        Some(NodeCoverage::Unmeasured { reason }) => (cell(reason), "-".to_owned()),
    };
}

fn possibly(resolution: Resolution, kind: &str) -> String {
    return match resolution {
        Resolution::Typed => kind.to_owned(),
        Resolution::Dispatched | Resolution::ByName | Resolution::Unresolved(_) => {
            format!("possible {kind}")
        }
    };
}

fn provider_entry(provider: &str, phase: Booting, registered: Registered, load: &Load) -> String {
    let method = match phase {
        Booting::Register => "register",
        Booting::Boot => "boot",
    };
    let when = match load {
        Load::Eager => "every request and command".to_owned(),
        Load::Deferred { services, events } => {
            let resolved = services.as_ref().map_or_else(
                || return "a service it defers".to_owned(),
                |services| return services.iter().map(code).collect::<Vec<_>>().join(", "),
            );
            let fired = if events.is_empty() {
                String::new()
            } else {
                format!(
                    " or {} fires",
                    events.iter().map(code).collect::<Vec<_>>().join(", ")
                )
            };
            format!("when {resolved} is resolved{fired}")
        }
    };
    let condition = match registered {
        Registered::Always => "",
        Registered::Conditionally => ", if its conditional registration runs",
    };
    return format!(
        "{when}, as service provider {}{condition}",
        code(format!("{provider}::{method}"))
    );
}

fn macro_entry(classes: &[String], name: Option<&str>, resolution: Resolution) -> String {
    let name = name.map_or_else(
        || return "a macro opcov cannot name".to_owned(),
        |name| return format!("macro {}", code(name)),
    );
    let on = if classes.is_empty() {
        "a macroable class opcov cannot resolve".to_owned()
    } else {
        classes.iter().map(code).collect::<Vec<_>>().join(", ")
    };
    return format!("{} on {on}", possibly(resolution, &name));
}

fn mcp_server(
    transport: Transport,
    handle: Option<&str>,
    server: Option<&str>,
    resolution: Resolution,
) -> String {
    let (kind, unread) = match transport {
        Transport::Web => ("MCP web server", "at a route opcov cannot read"),
        Transport::Local => ("MCP local server", "under a handle opcov cannot read"),
    };
    let handle = handle.map_or_else(|| return unread.to_owned(), code);
    let server = server.map_or_else(
        || return "a server class opcov cannot resolve".to_owned(),
        code,
    );
    return format!("{} {handle} ({server})", possibly(resolution, kind));
}

fn entry(entry: &EntryPoint) -> String {
    return match entry {
        EntryPoint::Route(entry) => format!(
            "route {} {} ({})",
            entry.route.methods.join(", "),
            code(&entry.route.uri),
            entry.runs
        ),
        EntryPoint::Command { name } => format!("command {}", code(name)),
        EntryPoint::Job => "queued job".to_owned(),
        EntryPoint::Listener { events, resolution } => {
            let mut named: Vec<String> = events.iter().map(code).collect();
            if named.is_empty() {
                named.push("events opcov cannot resolve".to_owned());
            }
            format!(
                "{} of {}",
                possibly(*resolution, "listener"),
                named.join(", ")
            )
        }
        EntryPoint::ModelHook {
            model, resolution, ..
        } => format!("{} of {}", possibly(*resolution, "model hook"), code(model)),
        EntryPoint::PhpunitTest { classes } => format!(
            "PHPUnit test in {}",
            classes.iter().map(code).collect::<Vec<_>>().join(", ")
        ),
        EntryPoint::PestTest => "Pest test file".to_owned(),
        EntryPoint::EveryRequest {
            middleware,
            resolution,
        } => format!(
            "every request, as {} {}",
            possibly(*resolution, "global middleware"),
            code(middleware)
        ),
        EntryPoint::Provider {
            provider,
            phase,
            registered,
            load,
        } => provider_entry(provider, *phase, *registered, load),
        EntryPoint::Macro {
            classes,
            name,
            resolution,
        } => macro_entry(classes, name.as_deref(), *resolution),
        EntryPoint::Driver {
            manager,
            driver,
            resolution,
        } => {
            let driver = driver.as_ref().map_or_else(
                || return "driver opcov cannot name".to_owned(),
                |driver| return format!("driver {}", code(driver)),
            );
            format!("{} of {}", possibly(*resolution, &driver), code(manager))
        }
        EntryPoint::Configured { key } => format!("callback configured at {}", code(key)),
        EntryPoint::McpServer {
            transport,
            handle,
            server,
            resolution,
        } => mcp_server(
            *transport,
            handle.as_deref(),
            server.as_deref(),
            *resolution,
        ),
        EntryPoint::ExceptionHandler {
            handles,
            exceptions,
            resolution,
        } => {
            let handles = match handles {
                Handles::Reported => "reported",
                Handles::Rendered => "rendered",
                Handles::ReportedAndRendered => "reported and rendered",
            };
            let exceptions = if exceptions.is_empty() {
                "any exception".to_owned()
            } else {
                exceptions.iter().map(code).collect::<Vec<_>>().join(", ")
            };
            format!(
                "{} when {exceptions} is {handles}",
                possibly(*resolution, "exception handler")
            )
        }
    };
}

fn namespace(id: &NodeId) -> String {
    return match id {
        NodeId::Member(target) => {
            let owner = target.class.as_deref().unwrap_or(&target.member);
            owner.rsplit_once('\\').map_or_else(
                || return "(global)".to_owned(),
                |(space, _)| return space.to_owned(),
            )
        }
        NodeId::Script(path) => path.rsplit_once('/').map_or_else(
            || return ".".to_owned(),
            |(directory, _)| return directory.to_owned(),
        ),
    };
}

fn list<T>(
    out: &mut dyn Write,
    level: &str,
    title: &str,
    explained: &str,
    items: &[T],
    line: impl Fn(&T) -> String,
) -> io::Result<()> {
    if items.is_empty() {
        return Ok(());
    }
    writeln!(out, "{level} {title} ({})\n\n{explained}\n", items.len())?;
    for item in items.iter().take(SHOWN) {
        writeln!(out, "- {}", line(item))?;
    }
    let more = items.len().saturating_sub(SHOWN);
    if more > 0 {
        writeln!(out, "- and {more} more")?;
    }
    return writeln!(out);
}

struct Renderer<'g> {
    links: Option<&'g Links>,
    nodes: BTreeMap<&'g NodeId, &'g Node>,
}

impl Renderer<'_> {
    fn member(&self, id: &NodeId) -> String {
        let shown = code(id);
        let url = self
            .links
            .zip(self.nodes.get(id))
            .and_then(|(links, node)| return links.of(node));
        return url.map_or_else(
            || return shown.clone(),
            |url| return format!("[{shown}]({url})"),
        );
    }

    fn link(&self, link: &Link) -> String {
        let via = link
            .via
            .as_ref()
            .map_or_else(String::new, |via| return format!(" via {}", code(via)));
        return format!(
            "{} → {}{via}",
            self.member(&link.from),
            self.member(&link.to)
        );
    }
}

impl Graph {
    fn changed(&self) -> Vec<&Node> {
        let mut changed: Vec<&Node> = self
            .nodes
            .iter()
            .filter(|node| return node.depth == 0)
            .collect();
        changed.sort_by_key(|node| {
            let impact = node.impact.map_or((0, 0, 0), |impact| {
                return (impact.entry_points, impact.proven_callers, impact.callers);
            });
            return (std::cmp::Reverse(impact), node.id.clone());
        });
        return changed;
    }

    fn headline(&self, out: &mut dyn Write) -> io::Result<()> {
        let mut counts: BTreeMap<&'static str, usize> = BTreeMap::new();
        for node in self.nodes.iter().filter(|node| return node.depth == 0) {
            let slot = counts.entry(change_name(node.change)).or_default();
            *slot = slot.saturating_add(1);
        }
        let counted: Vec<String> = counts
            .iter()
            .map(|(change, count)| return format!("{count} {change}"))
            .collect();
        writeln!(out, "## Change review\n")?;
        writeln!(
            out,
            "{} changed members ({}); {} unchanged members and scripts use them within depth {}.\n",
            counts.values().sum::<usize>(),
            counted.join(", "),
            self.nodes
                .iter()
                .filter(|node| return node.change == NodeChange::Unchanged)
                .count(),
            self.depth
        )?;
        return Ok(());
    }

    fn risk_count(&self) -> usize {
        let risks = &self.risks;
        return [
            risks.stops_resolving.len(),
            risks.starts_resolving.len(),
            risks.untouched_signature_callers.len(),
            risks.unproven_uses.len(),
            risks.untyped_uses.len(),
            risks.broken_routes.len(),
            risks.untested.as_ref().map_or(0, Vec::len),
        ]
        .into_iter()
        .sum();
    }

    fn risk_sections(&self, out: &mut dyn Write, renderer: &Renderer<'_>) -> io::Result<()> {
        let risks = &self.risks;
        writeln!(out, "### Risks\n")?;
        if self.risk_count() == 0 {
            return writeln!(out, "None found.\n");
        }
        list(
            out,
            "####",
            "Untouched code that stops reaching a member",
            "These callers are outside the diff, and their call resolved on the base but not on the head.",
            &risks.stops_resolving,
            |found| return renderer.link(found),
        )?;
        list(
            out,
            "####",
            "Untouched code that now reaches a member",
            "These callers are outside the diff, and their call resolves to this member only on the head.",
            &risks.starts_resolving,
            |found| return renderer.link(found),
        )?;
        list(
            out,
            "####",
            "Untouched callers of changed signatures",
            "These callers are outside the diff and call a member whose declaration changed.",
            &risks.untouched_signature_callers,
            |found| return renderer.link(found),
        )?;
        list(
            out,
            "####",
            "Uses matched by name only",
            "The source does not decide whether the framework makes these uses of changed members, so they are not proven.",
            &risks.unproven_uses,
            |found| return renderer.link(found),
        )?;
        list(
            out,
            "####",
            "Uses opcov could not type",
            "Their receiver's type or member's name is unknown, so these uses of a changed member's name are no consumers.",
            &risks.untyped_uses,
            |unresolved| {
                return format!(
                    "{} in {} uses {}: {}",
                    code(format!("{}:{}", unresolved.path, unresolved.line)),
                    unresolved
                        .member
                        .as_deref()
                        .map_or_else(|| return "code outside any function".to_owned(), code),
                    code(&unresolved.target),
                    unresolved.reason.describe()
                );
            },
        )?;
        list(
            out,
            "####",
            "Routes whose method is gone",
            "The route table lists these routes, but the head has no method for their action or middleware.",
            &risks.broken_routes,
            |broken| {
                return format!(
                    "{} {} → {} ({})",
                    broken.route.methods.join(", "),
                    code(&broken.route.uri),
                    code(&broken.method),
                    broken.runs
                );
            },
        )?;
        if let Some(untested) = &risks.untested {
            list(
                out,
                "####",
                "Members no baseline test reached",
                "The baseline report records no test that ran these members on the base.",
                untested,
                |id| return renderer.member(id),
            )?;
        }
        return Ok(());
    }

    fn changed_table(&self, out: &mut dyn Write, renderer: &Renderer<'_>) -> io::Result<()> {
        let changed = self.changed();
        let measured = self.risks.untested.is_some();
        writeln!(out, "### Changed members, by impact\n")?;
        if measured {
            writeln!(
                out,
                "| Member | Change | Callers (proven) | Entry points | Coverage at base | Tests |"
            )?;
            writeln!(out, "| --- | --- | --- | --- | --- | --- |")?;
        } else {
            writeln!(out, "| Member | Change | Callers (proven) | Entry points |")?;
            writeln!(out, "| --- | --- | --- | --- |")?;
        }
        for node in changed.iter().take(SHOWN) {
            let (callers, entry_points) = node.impact.map_or_else(
                || return ("-".to_owned(), "-".to_owned()),
                |impact| {
                    return (
                        format!("{} ({})", impact.callers, impact.proven_callers),
                        impact.entry_points.to_string(),
                    );
                },
            );
            let measurement = if measured {
                let (covered, tests) = coverage(node.coverage.as_ref());
                format!(" {covered} | {tests} |")
            } else {
                String::new()
            };
            writeln!(
                out,
                "| {} | {} | {callers} | {entry_points} |{measurement}",
                cell(&renderer.member(&node.id)),
                change_name(node.change),
            )?;
        }
        let more = changed.len().saturating_sub(SHOWN);
        if more > 0 {
            writeln!(out, "\nand {more} more changed members.")?;
        }
        return writeln!(out);
    }

    fn entry_sections(&self, out: &mut dyn Write, renderer: &Renderer<'_>) -> io::Result<()> {
        let entered: Vec<(&Node, &EntryPoint)> = self
            .nodes
            .iter()
            .flat_map(|node| return node.entries.iter().map(move |entry| return (node, entry)))
            .collect();
        list(
            out,
            "###",
            "Entry points the change reaches",
            "The framework or a test runner enters these members; depth 0 is changed code.",
            &entered,
            |(node, point)| {
                let proven = if node.resolution == Resolution::Typed {
                    ""
                } else {
                    ", by name"
                };
                return format!(
                    "{} at {} (depth {}{proven})",
                    entry(point),
                    renderer.member(&node.id),
                    node.depth
                );
            },
        )?;
        return Ok(());
    }

    fn namespace_section(&self, out: &mut dyn Write) -> io::Result<()> {
        let mut spaces: BTreeMap<String, (usize, usize)> = BTreeMap::new();
        for node in self
            .nodes
            .iter()
            .filter(|node| return node.change == NodeChange::Unchanged)
        {
            let (all, proven) = spaces.entry(namespace(&node.id)).or_default();
            *all = all.saturating_add(1);
            if node.resolution == Resolution::Typed {
                *proven = proven.saturating_add(1);
            }
        }
        let mut folded: Vec<(String, (usize, usize))> = spaces.into_iter().collect();
        folded.sort_by_key(|(space, (all, _))| return (std::cmp::Reverse(*all), space.clone()));
        return list(
            out,
            "###",
            "Unchanged callers by namespace",
            "The unchanged members and scripts that use the change, per namespace, with how many a chain of typed calls connects to it.",
            &folded,
            |(space, (all, proven))| return format!("{}: {all} ({proven} proven)", code(space)),
        );
    }

    pub fn render_markdown(&self, out: &mut dyn Write, links: Option<&Links>) -> io::Result<()> {
        let renderer = Renderer {
            links,
            nodes: self
                .nodes
                .iter()
                .map(|node| return (&node.id, node))
                .collect(),
        };
        self.headline(out)?;
        self.risk_sections(out, &renderer)?;
        self.changed_table(out, &renderer)?;
        self.entry_sections(out, &renderer)?;
        return self.namespace_section(out);
    }
}
