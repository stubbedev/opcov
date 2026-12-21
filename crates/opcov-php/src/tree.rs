use std::collections::btree_map::Entry;
use std::collections::{BTreeMap, BTreeSet};

use mago_allocator::LocalArena;
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::chains::{Call, Chains, Reached};
use crate::consumers::{Untyped, Use};
use crate::hierarchy::Hierarchy;
use crate::index::{Index, IndexStats};
use crate::matching::ChangedLines;
use crate::members::{Collector, Entries, Lines, Member, Members, innermost_callable};
use crate::target::{Request, Resolution, Target, Unknown};

const VIA: &str = " via ";

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Changed {
    Whole,
    Parts {
        ranges: Vec<(u32, u32)>,
        deletions: Vec<u32>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct FileChange {
    pub path: String,
    pub changed: Changed,
}

pub(crate) struct Touched {
    members: Vec<Member>,
    lines: ChangedLines,
    keys: BTreeMap<String, Keys>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Keys {
    Any,
    Literal(BTreeSet<String>),
}

impl Keys {
    pub(crate) fn admits(&self, key: Option<&str>) -> bool {
        return match (self, key) {
            (Self::Any, _) | (Self::Literal(_), None) => true,
            (Self::Literal(keys), Some(key)) => keys.contains(key),
        };
    }

    fn absorb(&mut self, other: Self) {
        return match (self, other) {
            (Self::Any, _) => {}
            (slot, Self::Any) => *slot = Self::Any,
            (Self::Literal(keys), Self::Literal(theirs)) => keys.extend(theirs),
        };
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize)]
pub(crate) struct Hunks {
    ranges: Vec<(u32, u32)>,
    removed_before: Vec<u32>,
}

impl Hunks {
    pub(crate) const fn is_empty(&self) -> bool {
        return self.ranges.is_empty() && self.removed_before.is_empty();
    }

    fn union(&mut self, other: Self) {
        self.ranges.extend(other.ranges);
        self.removed_before.extend(other.removed_before);
    }

    fn lines(&self) -> Vec<(u32, u32)> {
        return self
            .ranges
            .iter()
            .copied()
            .chain(self.removed_before.iter().map(|line| return (*line, *line)))
            .collect();
    }

    pub(crate) fn keys(&self, member: &Member, entries: &Entries) -> Keys {
        if !self.removed_before.is_empty() {
            return Keys::Any;
        }
        let mut changed: BTreeSet<String> = BTreeSet::new();
        for (first, last) in &self.ranges {
            let (first, last) = ((*first).max(member.first), (*last).min(member.last));
            if first == member.first
                || last == member.last
                || (first..=last).any(|line| return !entries.covers(line))
            {
                return Keys::Any;
            }
            changed.extend(entries.covering(first, last).into_iter().map(str::to_owned));
        }
        if changed.is_empty() {
            return Keys::Any;
        }
        return Keys::Literal(changed);
    }
}

impl FileChange {
    pub(crate) fn within(&self, member: &Member) -> Hunks {
        return match &self.changed {
            Changed::Whole => Hunks {
                ranges: vec![(member.first, member.last)],
                removed_before: Vec::new(),
            },
            Changed::Parts { ranges, deletions } => Hunks {
                ranges: ranges
                    .iter()
                    .filter(|(first, last)| return *first <= member.last && member.first <= *last)
                    .map(|(first, last)| {
                        return ((*first).max(member.first), (*last).min(member.last));
                    })
                    .collect(),
                removed_before: deletions
                    .iter()
                    .copied()
                    .filter(|before| return member.first < *before && *before <= member.last)
                    .collect(),
            },
        };
    }

    pub(crate) fn outside(&self, callables: &[&Member], lines: u32) -> Hunks {
        let inside = |line: u32| return callables.iter().any(|member| return member.contains(line));
        let (ranges, deletions): (Vec<(u32, u32)>, &[u32]) = match &self.changed {
            Changed::Whole => (vec![(1, lines)], &[]),
            Changed::Parts { ranges, deletions } => (ranges.clone(), deletions),
        };
        let mut outside = Vec::new();
        for (first, last) in ranges {
            let mut start = None;
            for line in first..=last {
                match (inside(line), start) {
                    (false, None) => start = Some(line),
                    (true, Some(open)) => {
                        outside.push((open, line.saturating_sub(1)));
                        start = None;
                    }
                    (true, None) | (false, Some(_)) => {}
                }
            }
            if let Some(open) = start {
                outside.push((open, last));
            }
        }
        return Hunks {
            ranges: outside,
            removed_before: deletions
                .iter()
                .copied()
                .filter(|before| {
                    return !callables
                        .iter()
                        .any(|member| return member.first < *before && *before <= member.last);
                })
                .collect(),
        };
    }

    pub(crate) fn touches(&self, member: &Member) -> bool {
        return match &self.changed {
            Changed::Whole => true,
            Changed::Parts { ranges, deletions } => {
                ranges
                    .iter()
                    .any(|(first, last)| return *first <= member.last && member.first <= *last)
                    || deletions
                        .iter()
                        .any(|before| return member.first < *before && *before <= member.last)
            }
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Consumer {
    pub depth: u32,
    pub path: String,
    pub first: u32,
    pub last: u32,
    pub member: Option<String>,
    pub uses: BTreeSet<String>,
    pub resolution: Resolution,
}

impl Consumer {
    #[must_use]
    pub const fn is_gated(&self) -> bool {
        return !self.resolution.is_by_name();
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub struct UnresolvedUse {
    pub path: String,
    pub line: u32,
    pub member: Option<String>,
    pub target: String,
    pub reason: Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Tree {
    pub changed: Vec<Member>,
    pub consumers: Vec<Consumer>,
    pub unresolved_uses: Vec<UnresolvedUse>,
    pub analysed: usize,
    pub untyped: Vec<Untyped>,
}

impl Tree {
    pub fn gated(&self) -> impl Iterator<Item = &Consumer> {
        return self
            .consumers
            .iter()
            .filter(|consumer| return consumer.is_gated());
    }

    #[must_use]
    pub fn by_name(&self) -> usize {
        return self
            .consumers
            .iter()
            .filter(|consumer| return !consumer.is_gated())
            .count();
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Query {
    pub changes: Vec<FileChange>,
    pub request: Request,
    pub depth: u32,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Answer {
    #[serde(flatten)]
    pub tree: Tree,
    pub index: IndexStats,
}

pub(crate) fn split_via(used: &str) -> (&str, Option<&str>) {
    return used
        .split_once(VIA)
        .map_or((used, None), |(target, class)| return (target, Some(class)));
}

pub(crate) fn attributed(member: &Member, via: Option<&str>) -> Member {
    let mut member = member.clone();
    if let Some(class) = via
        && member.target.class.is_some()
    {
        member.target.class = Some(class.to_owned());
    }
    return member;
}

impl Index {
    fn reached(
        &self,
        chains: &Chains<String>,
        searched: &BTreeMap<String, Target>,
    ) -> BTreeMap<String, Reached> {
        return chains.resolve(
            |held, classes, used| {
                return searched
                    .get(used)
                    .and_then(|target| return self.rematch(held, classes, target));
            },
            |used| {
                return searched
                    .get(used)
                    .and_then(|target| return target.class.clone());
            },
            Hierarchy(&self.metadata),
        );
    }
}

fn linked(chains: &mut Chains<String>, found: &Use, owner: Option<&Member>, key: &str, level: u32) {
    let (used, _) = split_via(&found.target);
    let call = Call::new(
        found.runtime.clone(),
        found.through_this,
        owner.map(|member| return &member.target),
    );
    let contexts = found
        .contexts
        .iter()
        .filter(|context| return context.resolution.unknown().is_none());
    for context in contexts {
        chains.link(
            key.to_owned(),
            used.to_owned(),
            found.target.clone(),
            level,
            context.clone(),
            call.clone(),
        );
    }
}

fn consumer_at(path: &str, line: u32, owner: Option<Member>) -> (Consumer, Option<Member>) {
    return (
        Consumer {
            depth: 0,
            path: path.to_owned(),
            first: owner.as_ref().map_or(line, |member| return member.first),
            last: owner.as_ref().map_or(line, |member| return member.last),
            member: owner
                .as_ref()
                .map(|member| return member.target.to_string()),
            uses: BTreeSet::new(),
            resolution: Resolution::ByName,
        },
        owner.filter(|member| return member.is_callable()),
    );
}

fn ranked(
    consumers: BTreeMap<(String, String), (Consumer, Option<Member>)>,
    reached: &BTreeMap<String, Reached>,
) -> Vec<Consumer> {
    let mut ranked: Vec<Consumer> = consumers
        .into_iter()
        .filter_map(|((_, key), (consumer, _))| {
            let reached = reached.get(&key)?;
            return Some(Consumer {
                depth: reached.level,
                uses: reached.uses.clone(),
                resolution: reached.resolution,
                ..consumer
            });
        })
        .collect();
    ranked.sort_by(|left, right| {
        return (left.depth, &left.path, left.first).cmp(&(right.depth, &right.path, right.first));
    });
    return ranked;
}

impl Index {
    #[must_use]
    pub fn answer(&self, query: &Query) -> Answer {
        return crate::parallel::analysed(|| return self.answer_query(query));
    }

    fn answer_query(&self, query: &Query) -> Answer {
        return Answer {
            tree: self.consumers(
                self.changed(&query.changes),
                &query.request.targets,
                &query.request.within,
                query.depth,
            ),
            index: self.stats(),
        };
    }

    pub(crate) fn line_count(&self, path: &str) -> Option<u32> {
        if let Some(lines) = self.views.lines(path) {
            return Some(lines);
        }
        let source = self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))?;
        let contents: &[u8] = source.file.contents.as_ref();
        let newlines = contents
            .iter()
            .filter(|byte| return **byte == b'\n')
            .count();
        let unterminated = usize::from(!contents.is_empty() && !contents.ends_with(b"\n"));
        return u32::try_from(newlines.saturating_add(unterminated)).ok();
    }

    pub(crate) fn members_of(&self, path: &str) -> Members {
        let view = self.views.member(path);
        let Some(file) = self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))
            .map(|source| return &source.file)
        else {
            return Members::default();
        };
        let arena = LocalArena::new();
        let program = parse_file(&arena, file);
        let names = NameResolver::new(&arena).resolve(program);
        let lines = Lines::of(file.contents.as_ref());
        let mut members = Members::default();
        Collector {
            file,
            names: &names,
            lines: &lines,
            path,
        }
        .walk_program(program, &mut members);
        let Some(view) = view else {
            return members;
        };
        let class_lines = self.views.class_lines(path).unwrap_or(0);
        members
            .found
            .retain(|member| return member.last <= class_lines);
        members.found.push(view);
        return members;
    }

    fn changed(&self, files: &[FileChange]) -> Touched {
        let mut members: Vec<Member> = Vec::new();
        let mut hunks: BTreeMap<String, Hunks> = BTreeMap::new();
        let mut keys: BTreeMap<String, Keys> = BTreeMap::new();
        for change in files {
            let declarations = self.members_of(&change.path);
            for member in declarations
                .found
                .iter()
                .filter(|member| return change.touches(member))
            {
                let target = member.target.to_string();
                let touched = change.within(member);
                if let Some(entries) = declarations.entries.get(&member.target) {
                    let judged = touched.keys(member, entries);
                    match keys.entry(target.clone()) {
                        Entry::Vacant(slot) => {
                            slot.insert(judged);
                        }
                        Entry::Occupied(mut slot) => slot.get_mut().absorb(judged),
                    }
                }
                members.push(member.clone());
                hunks.entry(target).or_default().union(touched);
            }
        }
        members.sort();
        members.dedup();
        let lines: ChangedLines = members
            .iter()
            .filter_map(|member| {
                let target = member.target.to_string();
                return hunks
                    .get(&target)
                    .map(|hunks| return (target, hunks.lines()));
            })
            .collect();
        return Touched {
            members,
            lines,
            keys,
        };
    }

    pub(crate) fn consumers(
        &self,
        changed: Touched,
        extra: &[Target],
        within: &[String],
        depth: u32,
    ) -> Tree {
        let targets: BTreeSet<String> = changed
            .members
            .iter()
            .map(|member| return member.target.to_string())
            .chain(extra.iter().map(ToString::to_string))
            .collect();
        let mut searched: BTreeMap<String, Target> = changed
            .members
            .iter()
            .map(|member| return &member.target)
            .chain(extra)
            .map(|target| return (target.to_string(), target.clone()))
            .collect();
        let mut frontier: Vec<Target> = searched.values().cloned().collect();
        let mut chains: Chains<String> = Chains::new(targets.clone());
        let mut members: BTreeMap<String, Members> = BTreeMap::new();
        let mut consumers: BTreeMap<(String, String), (Consumer, Option<Member>)> = BTreeMap::new();
        let mut untyped: BTreeSet<Untyped> = BTreeSet::new();
        let mut unresolved: BTreeSet<UnresolvedUse> = BTreeSet::new();
        let mut reached: BTreeMap<String, Reached> = BTreeMap::new();
        for level in 1..=depth {
            if frontier.is_empty() {
                break;
            }
            let search = self.changed_uses(
                &Request {
                    targets: std::mem::take(&mut frontier),
                    within: within.to_vec(),
                },
                &changed.lines,
            );
            untyped.extend(search.untyped);
            for found in search.uses {
                let admitted = changed
                    .keys
                    .get(split_via(&found.target).0)
                    .is_none_or(|keys| return keys.admits(found.key.as_deref()));
                if !admitted {
                    continue;
                }
                let in_file = members
                    .entry(found.path.clone())
                    .or_insert_with(|| return self.members_of(&found.path));
                let via = split_via(&found.target).1;
                let owner = innermost_callable(&in_file.found, found.line)
                    .map(|member| return attributed(member, via));
                let key = owner.as_ref().map_or_else(
                    || return format!("{}:{}", found.path, found.line),
                    |member| return member.target.to_string(),
                );
                if owner.as_ref().is_some_and(|member| {
                    return targets.contains(&member.target.to_string())
                        && !consumers.contains_key(&(found.path.clone(), key.clone()));
                }) {
                    continue;
                }
                if let Some(reason) = found.resolution.unknown() {
                    unresolved.insert(UnresolvedUse {
                        path: found.path,
                        line: found.line,
                        member: owner.map(|member| return member.target.to_string()),
                        target: found.target,
                        reason,
                    });
                    continue;
                }
                linked(&mut chains, &found, owner.as_ref(), &key, level);
                consumers
                    .entry((found.path.clone(), key))
                    .or_insert_with(|| return consumer_at(&found.path, found.line, owner));
            }
            reached = self.reached(&chains, &searched);
            frontier = consumers
                .iter()
                .filter(|((_, key), _)| {
                    return reached
                        .get(key)
                        .is_some_and(|reached| return !reached.resolution.is_by_name());
                })
                .filter_map(|(_, (_, callable))| return callable.as_ref())
                .map(|member| return &member.target)
                .filter(|target| {
                    return searched
                        .insert(target.to_string(), (*target).clone())
                        .is_none();
                })
                .cloned()
                .collect();
        }
        return Tree {
            changed: changed.members,
            consumers: ranked(consumers, &reached),
            unresolved_uses: unresolved.into_iter().collect(),
            analysed: self.analysed(),
            untyped: untyped.into_iter().collect(),
        };
    }
}
