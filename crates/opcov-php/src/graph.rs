use std::collections::btree_map::Entry;
use std::collections::{BTreeMap, BTreeSet};
use std::fmt;

use serde::{Serialize, Serializer};

use crate::chains::{Call, Chains, Reached as Chained};
use crate::consumers::{Search, Untyped, Use};
use crate::hierarchy::Hierarchy;
use crate::index::{Index, IndexStats};
use crate::members::{Member, Members, innermost_callable};
use crate::routes::RouteTable;
use crate::target::{Kind, Request, Resolution, Target};
use crate::tree::{FileChange, Hunks, Keys, UnresolvedUse, attributed, split_via};
use crate::unaffected::MemberChange;

mod entries;
mod markdown;
mod middleware;
mod review;

use entries::EntryPoint;
pub use markdown::Links;
use middleware::GlobalMiddleware;
pub(crate) use middleware::{MiddlewareNames, middleware_names};
use review::{Impact, Risks};
pub use review::{NodeCoverage, Ratio};

const VERSION: u32 = 1;

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
enum NodeId {
    Member(Target),
    Script(String),
}

impl NodeId {
    const fn kind(&self) -> NodeKind {
        return match self {
            Self::Member(target) => match target.kind {
                Kind::Method => NodeKind::Method,
                Kind::Constant => NodeKind::Constant,
                Kind::Property => NodeKind::Property,
                Kind::Function => NodeKind::Function,
                Kind::GlobalConstant => NodeKind::GlobalConstant,
                Kind::View => NodeKind::View,
            },
            Self::Script(_) => NodeKind::Script,
        };
    }
}

impl fmt::Display for NodeId {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Member(target) => write!(formatter, "{target}"),
            Self::Script(path) => write!(formatter, "script {path}"),
        };
    }
}

impl Serialize for NodeId {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        return serializer.collect_str(self);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "kebab-case")]
enum NodeKind {
    Method,
    Constant,
    Property,
    Function,
    GlobalConstant,
    View,
    Script,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
struct Location {
    path: String,
    first: u32,
    last: u32,
}

impl From<&Member> for Location {
    fn from(member: &Member) -> Self {
        return Self {
            path: member.path.clone(),
            first: member.first,
            last: member.last,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
struct Site {
    path: String,
    line: u32,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
struct EdgeKey {
    from: NodeId,
    to: NodeId,
    via: Option<String>,
}

#[derive(Debug)]
struct Calls {
    sites: BTreeSet<Site>,
    in_changed_code: bool,
    resolution: Resolution,
}

#[derive(Debug)]
struct Reached {
    location: Location,
    depth: u32,
}

#[derive(Debug, Clone, Copy)]
pub struct Revision<'a> {
    pub index: &'a Index,
    pub changes: &'a [FileChange],
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct GraphError {
    pub used: String,
}

impl fmt::Display for GraphError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(
            formatter,
            "the use search returned a use of {:?}, which names no member it searched for",
            self.used
        );
    }
}

impl std::error::Error for GraphError {}

#[derive(Debug, Default)]
struct Frontier {
    searched: BTreeMap<String, NodeId>,
    pending: Vec<Target>,
}

impl Frontier {
    fn search(&mut self, target: &Target, id: &NodeId) {
        if let Entry::Vacant(slot) = self.searched.entry(target.to_string()) {
            slot.insert(id.clone());
            self.pending.push(target.clone());
        }
    }
}

struct Side {
    hunks: BTreeMap<NodeId, Hunks>,
    keys: BTreeMap<NodeId, Keys>,
    paths: BTreeSet<String>,
    files: BTreeMap<String, Members>,
    declared: BTreeMap<NodeId, Location>,
    reached: BTreeMap<NodeId, Reached>,
    touched: BTreeSet<NodeId>,
    edges: BTreeMap<EdgeKey, Calls>,
    untyped: BTreeSet<Untyped>,
    unresolved_uses: BTreeSet<UnresolvedUse>,
    chains: Chains<NodeId>,
    labels: BTreeMap<(NodeId, String), EdgeKey>,
    resolved: BTreeMap<NodeId, Chained>,
}

impl Default for Side {
    fn default() -> Self {
        return Self {
            hunks: BTreeMap::new(),
            keys: BTreeMap::new(),
            paths: BTreeSet::new(),
            files: BTreeMap::new(),
            declared: BTreeMap::new(),
            reached: BTreeMap::new(),
            touched: BTreeSet::new(),
            edges: BTreeMap::new(),
            untyped: BTreeSet::new(),
            unresolved_uses: BTreeSet::new(),
            chains: Chains::new(BTreeSet::new()),
            labels: BTreeMap::new(),
            resolved: BTreeMap::new(),
        };
    }
}

impl Side {
    fn seed(&mut self, index: &Index, change: &FileChange, frontier: &mut Frontier) {
        self.paths.insert(change.path.clone());
        let members = index.members_of(&change.path);
        for member in &members.found {
            let id = NodeId::Member(member.target.clone());
            self.declared.insert(id.clone(), Location::from(member));
            if !change.touches(member) {
                continue;
            }
            self.touched.insert(id.clone());
            let hunks = change.within(member);
            if let Some(entries) = members.entries.get(&member.target) {
                self.keys.insert(id.clone(), hunks.keys(member, entries));
            }
            self.hunks.insert(id.clone(), hunks);
            self.reached.entry(id.clone()).or_insert_with(|| {
                return Reached {
                    location: Location::from(member),
                    depth: 0,
                };
            });
            frontier.search(&member.target, &id);
        }
        if let Some(lines) = index.line_count(&change.path) {
            let callables: Vec<&Member> = members
                .found
                .iter()
                .filter(|member| return member.is_callable())
                .collect();
            let outside = change.outside(&callables, lines);
            if !outside.is_empty() {
                self.hunks
                    .insert(NodeId::Script(change.path.clone()), outside);
            }
        }
        self.files.insert(change.path.clone(), members);
    }

    fn reach(&mut self, from: &NodeId, owner: Option<&Member>, site: &Site, depth: u32) {
        match self.reached.entry(from.clone()) {
            Entry::Vacant(slot) => {
                let location = owner.map_or_else(
                    || {
                        return Location {
                            path: site.path.clone(),
                            first: site.line,
                            last: site.line,
                        };
                    },
                    Location::from,
                );
                slot.insert(Reached { location, depth });
            }
            Entry::Occupied(mut slot) if owner.is_none() => {
                let location = &mut slot.get_mut().location;
                location.first = location.first.min(site.line);
                location.last = location.last.max(site.line);
            }
            Entry::Occupied(_) => {}
        }
    }

    fn follow(
        &mut self,
        index: &Index,
        found: Use,
        depth: u32,
        frontier: &mut Frontier,
    ) -> Result<(), GraphError> {
        let (used, via) = split_via(&found.target);
        let to = frontier.searched.get(used).cloned().ok_or_else(|| {
            return GraphError {
                used: found.target.clone(),
            };
        })?;
        if !self
            .keys
            .get(&to)
            .is_none_or(|keys| return keys.admits(found.key.as_deref()))
        {
            return Ok(());
        }
        let in_file = self
            .files
            .entry(found.path.clone())
            .or_insert_with(|| return index.members_of(&found.path));
        let enclosing = innermost_callable(&in_file.found, found.line);
        let in_changed_code = enclosing.map_or_else(
            || return self.paths.contains(&found.path),
            |member| {
                return self
                    .touched
                    .contains(&NodeId::Member(member.target.clone()));
            },
        );
        let owner = enclosing.map(|member| return attributed(member, via));
        if let Some(reason) = found.resolution.unknown() {
            self.unresolved_uses.insert(UnresolvedUse {
                path: found.path,
                line: found.line,
                member: owner.map(|member| return member.target.to_string()),
                target: found.target,
                reason,
            });
            return Ok(());
        }
        let from = owner.as_ref().map_or_else(
            || return NodeId::Script(found.path.clone()),
            |member| return NodeId::Member(member.target.clone()),
        );
        let resolution = found.resolution;
        let call = Call::new(
            found.runtime.clone(),
            found.through_this,
            owner.as_ref().map(|member| return &member.target),
        );
        let key = EdgeKey {
            from: from.clone(),
            to: to.clone(),
            via: via.map(str::to_owned),
        };
        for context in found
            .contexts
            .into_iter()
            .filter(|context| return context.resolution.unknown().is_none())
        {
            self.chains.link(
                from.clone(),
                to.clone(),
                found.target.clone(),
                depth,
                context,
                call.clone(),
            );
        }
        self.labels
            .insert((from.clone(), found.target), key.clone());
        let site = Site {
            path: found.path,
            line: found.line,
        };
        self.reach(&from, owner.as_ref(), &site, depth);
        if let Some(member) = &owner {
            frontier.search(&member.target, &from);
        }
        let sites = self.edges.entry(key).or_insert_with(|| {
            return Calls {
                sites: BTreeSet::new(),
                in_changed_code,
                resolution,
            };
        });
        sites.sites.insert(site);
        sites.in_changed_code |= in_changed_code;
        sites.resolution = sites.resolution.min(resolution);
        return Ok(());
    }

    fn absorb(
        &mut self,
        index: &Index,
        search: Search,
        depth: u32,
        frontier: &mut Frontier,
    ) -> Result<(), GraphError> {
        self.untyped.extend(search.untyped);
        for found in search.uses {
            self.follow(index, found, depth, frontier)?;
        }
        return Ok(());
    }

    fn resolve(&mut self, index: &Index) {
        self.resolved = self.chains.resolve(
            |held, classes, used| {
                return match used {
                    NodeId::Member(target) => index.rematch(held, classes, target),
                    NodeId::Script(_) => None,
                };
            },
            |used| {
                return match used {
                    NodeId::Member(target) => target.class.clone(),
                    NodeId::Script(_) => None,
                };
            },
            Hierarchy(&index.metadata),
        );
    }

    fn admitted(&self) -> BTreeSet<EdgeKey> {
        return self
            .labels
            .iter()
            .filter(|((from, label), _)| {
                return self
                    .resolved
                    .get(from)
                    .is_some_and(|reached| return reached.uses.contains(label));
            })
            .map(|(_, key)| return key.clone())
            .collect();
    }

    fn unresolved_of(&self, frontier: &Frontier, ids: &BTreeSet<NodeId>) -> Vec<UnresolvedUse> {
        return self
            .unresolved_uses
            .iter()
            .filter(|unresolved| {
                let (used, _) = split_via(&unresolved.target);
                return frontier
                    .searched
                    .get(used)
                    .is_some_and(|id| return ids.contains(id));
            })
            .cloned()
            .collect();
    }

    fn location(&self, id: &NodeId) -> Option<Location> {
        return self.reached.get(id).map_or_else(
            || return self.declared.get(id).cloned(),
            |reached| return Some(reached.location.clone()),
        );
    }
}

#[derive(Debug, Serialize)]
struct Sides<T> {
    base: T,
    head: T,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
enum NodeChange {
    Added,
    Removed,
    SignatureChanged,
    BodyChanged,
    FormattingChanged,
    Unchanged,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
enum EdgeChange {
    Added,
    Removed,
    Kept,
    NowResolves,
    NoLongerResolves,
}

#[derive(Debug, Serialize)]
struct Node {
    id: NodeId,
    kind: NodeKind,
    change: NodeChange,
    resolution: Resolution,
    depth: u32,
    entries: Vec<EntryPoint>,
    impact: Option<Impact>,
    coverage: Option<NodeCoverage>,
    changed: Sides<Option<Hunks>>,
    base: Option<Location>,
    head: Option<Location>,
}

#[derive(Debug, Serialize)]
struct Edge {
    from: NodeId,
    to: NodeId,
    via: Option<String>,
    change: EdgeChange,
    resolution: Resolution,
    base: Vec<Site>,
    head: Vec<Site>,
}

#[derive(Debug, Serialize)]
pub struct Graph {
    version: u32,
    depth: u32,
    risks: Risks,
    nodes: Vec<Node>,
    edges: Vec<Edge>,
    untyped: Sides<Vec<Untyped>>,
    unresolved_uses: Sides<Vec<UnresolvedUse>>,
    unresolved: Sides<Vec<Untyped>>,
    index: Sides<IndexStats>,
}

fn listed(side: Option<Calls>) -> Vec<Site> {
    return side.map_or_else(Vec::new, |side| return side.sites.into_iter().collect());
}

struct Merge {
    base: Side,
    head: Side,
    modifications: BTreeMap<NodeId, MemberChange>,
}

struct Entering<'e> {
    index: &'e Index,
    global: GlobalMiddleware,
}

fn node_entries(
    id: &NodeId,
    base: &Entering<'_>,
    head: &Entering<'_>,
    routes: &RouteTable,
) -> Vec<EntryPoint> {
    return match id {
        NodeId::Member(target) => {
            let class = target.class.as_deref().unwrap_or_default();
            let side = if head
                .index
                .metadata
                .get_method(class.as_bytes(), target.member.as_bytes())
                .is_some()
            {
                head
            } else {
                base
            };
            entries::of_member(side.index, routes, &side.global, target)
        }
        NodeId::Script(path) => {
            let index = if head.index.positions.contains_key(path) {
                head.index
            } else {
                base.index
            };
            entries::of_script(index, path)
        }
    };
}

fn modifications(
    base_side: &Side,
    head_side: &Side,
    base: Revision<'_>,
    head: Revision<'_>,
) -> BTreeMap<NodeId, MemberChange> {
    let paths: BTreeSet<&str> = base
        .changes
        .iter()
        .chain(head.changes)
        .map(|change| return change.path.as_str())
        .collect();
    let paths: Vec<&str> = paths.into_iter().collect();
    let (before, after) = rayon::join(
        || return base.index.signatures(&paths),
        || return head.index.signatures(&paths),
    );
    return base_side
        .touched
        .union(&head_side.touched)
        .filter(|id| {
            return base_side.declared.contains_key(*id) && head_side.declared.contains_key(*id);
        })
        .filter_map(|id| {
            let NodeId::Member(target) = id else {
                return None;
            };
            return Some((id.clone(), before.change(&after, target)));
        })
        .collect();
}

impl Merge {
    fn in_diff(&self, path: &str) -> bool {
        return self.base.paths.contains(path) || self.head.paths.contains(path);
    }

    fn modified(&self, id: &NodeId) -> NodeChange {
        return match self.modifications.get(id) {
            Some(MemberChange::Signature) | None => NodeChange::SignatureChanged,
            Some(MemberChange::Body) => NodeChange::BodyChanged,
            Some(MemberChange::Formatting) => NodeChange::FormattingChanged,
        };
    }

    fn change(&self, id: &NodeId) -> NodeChange {
        let (base, head) = (&self.base, &self.head);
        if let NodeId::Script(path) = id {
            return match (base.paths.contains(path), head.paths.contains(path)) {
                (false, false) => NodeChange::Unchanged,
                (true, true) => NodeChange::BodyChanged,
                (false, true) => NodeChange::Added,
                (true, false) => NodeChange::Removed,
            };
        }
        return match (base.touched.contains(id), head.touched.contains(id)) {
            (false, false) => NodeChange::Unchanged,
            (true, true) => self.modified(id),
            (false, true) if base.declared.contains_key(id) => self.modified(id),
            (false, true) => NodeChange::Added,
            (true, false) if head.declared.contains_key(id) => self.modified(id),
            (true, false) => NodeChange::Removed,
        };
    }

    fn locations(&self, id: &NodeId) -> (Option<Location>, Option<Location>) {
        let (base, head) = (self.base.location(id), self.head.location(id));
        let same = |other: &Option<Location>| {
            return other
                .as_ref()
                .filter(|location| {
                    return matches!(id, NodeId::Member(_)) && !self.in_diff(&location.path);
                })
                .cloned();
        };
        return match (base, head) {
            (None, head) => (same(&head), head),
            (base, None) => (base.clone(), same(&base)),
            both => both,
        };
    }

    fn depth(&self, id: &NodeId) -> u32 {
        return [&self.base, &self.head]
            .into_iter()
            .filter_map(|side| return side.reached.get(id).map(|reached| return reached.depth))
            .min()
            .unwrap_or_default();
    }

    fn resolution(&self, id: &NodeId) -> Option<Resolution> {
        if self.depth(id) == 0 {
            return Some(Resolution::Typed);
        }
        return [&self.base, &self.head]
            .into_iter()
            .filter_map(|side| {
                return side
                    .resolved
                    .get(id)
                    .map(|reached| return reached.resolution);
            })
            .min();
    }

    fn node(&self, id: NodeId, resolution: Resolution) -> Node {
        let (base, head) = self.locations(&id);
        return Node {
            kind: id.kind(),
            change: self.change(&id),
            resolution,
            entries: Vec::new(),
            impact: None,
            coverage: None,
            changed: Sides {
                base: self.base.hunks.get(&id).cloned(),
                head: self.head.hunks.get(&id).cloned(),
            },
            depth: self.depth(&id),
            base,
            head,
            id,
        };
    }

    fn nodes(&self) -> Vec<Node> {
        let ids: BTreeSet<&NodeId> = self
            .base
            .reached
            .keys()
            .chain(self.head.reached.keys())
            .collect();
        let mut nodes: Vec<Node> = ids
            .iter()
            .filter_map(|id| {
                let resolution = self.resolution(id)?;
                return Some(self.node((*id).clone(), resolution));
            })
            .collect();
        nodes.sort_by(|left, right| return (left.depth, &left.id).cmp(&(right.depth, &right.id)));
        return nodes;
    }

    fn edges(&mut self) -> Vec<Edge> {
        let keys: BTreeSet<EdgeKey> = self
            .base
            .edges
            .keys()
            .chain(self.head.edges.keys())
            .cloned()
            .collect();
        let (base_admitted, head_admitted) = (self.base.admitted(), self.head.admitted());
        return keys
            .into_iter()
            .filter_map(|key| {
                let base = self
                    .base
                    .edges
                    .remove(&key)
                    .filter(|_| return base_admitted.contains(&key));
                let head = self
                    .head
                    .edges
                    .remove(&key)
                    .filter(|_| return head_admitted.contains(&key));
                if base.is_none() && head.is_none() {
                    return None;
                }
                let change = match (&base, &head) {
                    (Some(_), Some(_)) => EdgeChange::Kept,
                    (None, Some(head)) if !head.in_changed_code => EdgeChange::NowResolves,
                    (None, _) => EdgeChange::Added,
                    (Some(base), None) if !base.in_changed_code => EdgeChange::NoLongerResolves,
                    (Some(_), None) => EdgeChange::Removed,
                };
                let resolution = base
                    .iter()
                    .chain(&head)
                    .map(|sites| return sites.resolution)
                    .min()
                    .unwrap_or(Resolution::ByName);
                return Some(Edge {
                    from: key.from,
                    to: key.to,
                    via: key.via,
                    change,
                    resolution,
                    base: listed(base),
                    head: listed(head),
                });
            })
            .collect();
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CoverageTarget {
    pub node: usize,
    pub path: String,
    pub function: String,
}

impl Graph {
    #[must_use]
    pub fn coverage_targets(&self) -> Vec<CoverageTarget> {
        return self
            .nodes
            .iter()
            .enumerate()
            .filter_map(|(position, node)| {
                let NodeId::Member(target) = &node.id else {
                    return None;
                };
                if !target.kind.is_callable() {
                    return None;
                }
                let base = node.base.as_ref()?;
                let function = target.class.as_ref().map_or_else(
                    || return target.member.clone(),
                    |class| return format!("{class}::{}", target.member),
                );
                return Some(CoverageTarget {
                    node: position,
                    path: base.path.clone(),
                    function,
                });
            })
            .collect();
    }

    pub fn cover(&mut self, covered: impl IntoIterator<Item = (usize, NodeCoverage)>) {
        for (position, coverage) in covered {
            if let Some(node) = self.nodes.get_mut(position) {
                node.coverage = Some(coverage);
            }
        }
        let untested = self
            .nodes
            .iter()
            .filter(|node| {
                return node
                    .coverage
                    .as_ref()
                    .is_some_and(NodeCoverage::is_untested);
            })
            .map(|node| return node.id.clone())
            .collect();
        self.risks.untested = Some(untested);
    }

    pub fn walk(
        base: Revision<'_>,
        head: Revision<'_>,
        routes: &RouteTable,
        within: &[String],
        depth: u32,
    ) -> Result<Self, GraphError> {
        return crate::parallel::analysed(|| {
            return Self::walked(base, head, routes, within, depth);
        });
    }

    fn walked(
        base: Revision<'_>,
        head: Revision<'_>,
        routes: &RouteTable,
        within: &[String],
        depth: u32,
    ) -> Result<Self, GraphError> {
        let mut frontier = Frontier::default();
        let mut sides = [Side::default(), Side::default()];
        let revisions = [base, head];
        for (side, revision) in sides.iter_mut().zip(revisions) {
            for change in revision.changes {
                side.seed(revision.index, change, &mut frontier);
            }
        }
        let roots: BTreeSet<NodeId> = sides
            .iter()
            .flat_map(|side| return side.reached.iter())
            .filter(|(_, reached)| return reached.depth == 0)
            .map(|(id, _)| return id.clone())
            .collect();
        for side in &mut sides {
            for root in &roots {
                side.chains.root(root.clone());
            }
        }
        for level in 1..=depth {
            if frontier.pending.is_empty() {
                break;
            }
            let request = Request {
                targets: std::mem::take(&mut frontier.pending),
                within: within.to_vec(),
            };
            Index::analyse_wanted(&[head.index, base.index], &request);
            let found = head.index.uses(&request);
            let [base_side, head_side] = &mut sides;
            base_side.absorb(base.index, base.index.uses(&request), level, &mut frontier)?;
            head_side.absorb(head.index, found, level, &mut frontier)?;
        }
        for (side, revision) in sides.iter_mut().zip(revisions) {
            side.resolve(revision.index);
        }
        let [base_side, head_side] = sides;
        let modifications = modifications(&base_side, &head_side, base, head);
        let mut merge = Merge {
            base: base_side,
            head: head_side,
            modifications,
        };
        let edges = merge.edges();
        let mut nodes = merge.nodes();
        let (base_entering, head_entering) = (
            Entering {
                index: base.index,
                global: GlobalMiddleware::of(base.index),
            },
            Entering {
                index: head.index,
                global: GlobalMiddleware::of(head.index),
            },
        );
        for node in &mut nodes {
            node.entries = node_entries(&node.id, &base_entering, &head_entering, routes);
        }
        let impacts = review::impacts(&nodes, &edges);
        for (node, impact) in nodes.iter_mut().zip(impacts) {
            node.impact = impact;
        }
        let risks = Risks::of(
            &nodes,
            &edges,
            merge.head.unresolved_of(&frontier, &roots),
            routes.broken().to_vec(),
        );
        return Ok(Self {
            version: VERSION,
            depth,
            risks,
            nodes,
            edges,
            untyped: Sides {
                base: std::mem::take(&mut merge.base.untyped)
                    .into_iter()
                    .collect(),
                head: std::mem::take(&mut merge.head.untyped)
                    .into_iter()
                    .collect(),
            },
            unresolved_uses: Sides {
                base: std::mem::take(&mut merge.base.unresolved_uses)
                    .into_iter()
                    .collect(),
                head: std::mem::take(&mut merge.head.unresolved_uses)
                    .into_iter()
                    .collect(),
            },
            unresolved: Sides {
                base: base.index.unresolved(),
                head: head.index.unresolved(),
            },
            index: Sides {
                base: base.index.stats(),
                head: head.index.stats(),
            },
        });
    }
}
