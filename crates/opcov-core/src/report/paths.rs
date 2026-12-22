use std::collections::{BTreeMap, BTreeSet};
use std::error::Error;
use std::fmt;

use serde::{Deserialize, Serialize};

use super::error::{Collection, ModelError};
use super::model::{HitSet, OutcomeId, ascending_map, ensure_ascending};

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(transparent)]
pub struct NodeId(u32);

impl NodeId {
    #[must_use]
    pub const fn new(index: u32) -> Self {
        return Self(index);
    }

    #[must_use]
    pub const fn get(self) -> u32 {
        return self.0;
    }

    #[must_use]
    pub fn index(self) -> usize {
        return usize::try_from(self.0).unwrap_or(usize::MAX);
    }
}

impl fmt::Display for NodeId {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(formatter, "{}", self.0);
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PathError {
    WithoutEntry,
    Unexplained,
    NodeOrder { from: NodeId, to: NodeId },
    EntryMissing { node: NodeId },
    OutsideGraph { path: PathKey },
    WithoutHits { path: PathKey },
}

impl fmt::Display for PathError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::WithoutEntry => formatter.write_str("a path graph has no entry"),
            Self::Unexplained => {
                formatter.write_str("a function without a path graph names no gap that explains it")
            }
            Self::NodeOrder { from, to } => write!(
                formatter,
                "path node {from} leads to {to}, which is not a later node of its graph"
            ),
            Self::EntryMissing { node } => {
                write!(formatter, "path entry {node} is not a node of its graph")
            }
            Self::OutsideGraph { path } => {
                write!(
                    formatter,
                    "taken path {path} does not follow its path graph"
                )
            }
            Self::WithoutHits { path } => {
                write!(formatter, "taken path {path} names no test that took it")
            }
        };
    }
}

impl Error for PathError {}

impl From<PathError> for ModelError {
    fn from(error: PathError) -> Self {
        return Self::Paths(error);
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct PathNode {
    pub ends: bool,
    #[serde(deserialize_with = "ascending_map")]
    pub next: BTreeMap<OutcomeId, NodeId>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(try_from = "RawPathGraph")]
pub struct PathGraph {
    nodes: Vec<PathNode>,
    entries: Vec<NodeId>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct RawPathGraph {
    nodes: Vec<PathNode>,
    entries: Vec<NodeId>,
}

impl TryFrom<RawPathGraph> for PathGraph {
    type Error = PathError;

    fn try_from(raw: RawPathGraph) -> Result<Self, PathError> {
        return Self::new(raw.nodes, raw.entries);
    }
}

impl PathGraph {
    pub fn new(nodes: Vec<PathNode>, entries: Vec<NodeId>) -> Result<Self, PathError> {
        if entries.is_empty() {
            return Err(PathError::WithoutEntry);
        }
        let count = nodes.len();
        for (from, node) in (0..).map(NodeId).zip(&nodes) {
            let misplaced = |to: NodeId| return to <= from || to.index() >= count;
            if let Some(&to) = node.next.values().find(|&&to| return misplaced(to)) {
                return Err(PathError::NodeOrder { from, to });
            }
        }
        if let Some(&node) = entries
            .iter()
            .find(|node| return node.index() >= nodes.len())
        {
            return Err(PathError::EntryMissing { node });
        }
        return Ok(Self { nodes, entries });
    }

    #[must_use]
    pub fn nodes(&self) -> &[PathNode] {
        return &self.nodes;
    }

    #[must_use]
    pub fn entries(&self) -> &[NodeId] {
        return &self.entries;
    }

    #[must_use]
    pub fn node(&self, id: NodeId) -> Option<&PathNode> {
        return self.nodes.get(id.index());
    }

    fn holds(&self, path: &PathKey) -> bool {
        let entry = usize::try_from(path.entry)
            .ok()
            .and_then(|entry| return self.entries.get(entry));
        return entry
            .and_then(|&entry| {
                return path
                    .outcomes
                    .iter()
                    .try_fold(self.node(entry)?, |node, outcome| {
                        return self.node(*node.next.get(outcome)?);
                    });
            })
            .is_some_and(|last| return last.ends);
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct PathKey {
    pub entry: u32,
    pub outcomes: Vec<OutcomeId>,
}

impl fmt::Display for PathKey {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "{}:", self.entry)?;
        for (position, outcome) in self.outcomes.iter().enumerate() {
            if position > 0 {
                formatter.write_str(",")?;
            }
            write!(formatter, "{outcome}")?;
        }
        return Ok(());
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(from = "RawTakenPath", into = "RawTakenPath")]
pub struct TakenPath {
    pub key: PathKey,
    pub hits: HitSet,
}

#[derive(Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct RawTakenPath {
    entry: u32,
    outcomes: Vec<OutcomeId>,
    hits: HitSet,
}

impl From<RawTakenPath> for TakenPath {
    fn from(raw: RawTakenPath) -> Self {
        return Self {
            key: PathKey {
                entry: raw.entry,
                outcomes: raw.outcomes,
            },
            hits: raw.hits,
        };
    }
}

impl From<TakenPath> for RawTakenPath {
    fn from(path: TakenPath) -> Self {
        return Self {
            entry: path.key.entry,
            outcomes: path.key.outcomes,
            hits: path.hits,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum PathGap {
    AmbiguousOutcomes,
    EntryInLoop,
    GraphTooLarge,
    IrreducibleLoop,
    NotRecorded,
    TooManyActivations,
    TooManyPaths,
    UnresolvedOutcome,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(try_from = "RawPaths")]
pub struct Paths {
    pub(super) graph: Option<PathGraph>,
    pub(super) taken: Vec<TakenPath>,
    pub(super) gaps: BTreeSet<PathGap>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct RawPaths {
    #[serde(deserialize_with = "super::model::required")]
    graph: Option<PathGraph>,
    taken: Vec<TakenPath>,
    gaps: Vec<PathGap>,
}

impl TryFrom<RawPaths> for Paths {
    type Error = ModelError;

    fn try_from(raw: RawPaths) -> Result<Self, ModelError> {
        ensure_ascending(
            &raw.gaps,
            Collection::PathGaps,
            |previous, next| return previous < next,
            |gap| return format!("{gap:?}"),
        )?;
        return Self::new(raw.graph, raw.taken, raw.gaps.into_iter().collect());
    }
}

impl Paths {
    pub fn new(
        graph: Option<PathGraph>,
        taken: Vec<TakenPath>,
        gaps: BTreeSet<PathGap>,
    ) -> Result<Self, ModelError> {
        ensure_ascending(
            &taken,
            Collection::TakenPaths,
            |previous, next| return previous.key < next.key,
            |path| return path.key.to_string(),
        )?;
        if let Some(empty) = taken.iter().find(|path| return path.hits.is_empty()) {
            return Err(PathError::WithoutHits {
                path: empty.key.clone(),
            }
            .into());
        }
        if graph.is_none() && gaps.is_empty() {
            return Err(PathError::Unexplained.into());
        }
        if let Some(stray) = taken.iter().find(|path| {
            return !graph
                .as_ref()
                .is_some_and(|graph| return graph.holds(&path.key));
        }) {
            return Err(PathError::OutsideGraph {
                path: stray.key.clone(),
            }
            .into());
        }
        return Ok(Self { graph, taken, gaps });
    }

    #[must_use]
    pub const fn graph(&self) -> Option<&PathGraph> {
        return self.graph.as_ref();
    }

    #[must_use]
    pub fn taken(&self) -> &[TakenPath] {
        return &self.taken;
    }

    #[must_use]
    pub const fn gaps(&self) -> &BTreeSet<PathGap> {
        return &self.gaps;
    }

    #[must_use]
    pub(super) fn with_gap(mut self, gap: PathGap) -> Self {
        self.gaps.insert(gap);
        return self;
    }
}
