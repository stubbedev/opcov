use std::collections::{BTreeMap, BTreeSet};

use super::model::{BlockFlag, BlockId, Edge, Function, OpIndex};
use super::opcode::Opcode;
use super::plan::{LoopTest, Origin, Plan};
use crate::kind::EdgeKind;
use crate::report::{NodeId, OutcomeId, PathGap, PathGraph, PathNode};

const MAX_NODES: usize = 4096;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StartKind {
    Function { heads_loop: bool },
    Catch,
    Finally { raised: OutcomeId },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PathStart {
    pub op: OpIndex,
    pub kind: StartKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Step {
    To(NodeId),
    Ignored,
    Lost,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PathPlan {
    graph: PathGraph,
    starts: Vec<PathStart>,
    exits: Vec<OpIndex>,
    repeated: Repeated,
    silent: Box<[OutcomeId]>,
    skips: BTreeMap<OutcomeId, OutcomeId>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
enum Return {
    To(BlockId),
    Rethrow,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
struct Position {
    block: BlockId,
    returns: Vec<Return>,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
enum Place {
    At {
        position: Position,
        iterated: BTreeSet<usize>,
    },
    Repeating {
        looped: usize,
        position: Position,
        iterated: BTreeSet<usize>,
    },
    Raised(BlockId),
}

type Places = BTreeSet<Place>;

struct Move {
    label: Option<OutcomeId>,
    to: Position,
}

struct Moves {
    ends: bool,
    steps: Vec<Move>,
}

#[derive(Debug, Clone, Copy)]
struct Iteration {
    start: BlockId,
    limit: usize,
}

struct Looped {
    members: BTreeSet<BlockId>,
    iteration: Iteration,
}

struct Labelled {
    label: Option<OutcomeId>,
    to: BlockId,
    kind: EdgeKind,
}

struct Walker<'f> {
    function: &'f Function,
    edges: BTreeMap<BlockId, Vec<Labelled>>,
    raised: BTreeMap<BlockId, OutcomeId>,
    loops: Vec<Looped>,
    skips: BTreeMap<OutcomeId, OutcomeId>,
    returns: BTreeMap<BlockId, Vec<BlockId>>,
}

#[derive(Default)]
struct Leaving {
    ends: bool,
    next: BTreeMap<OutcomeId, Places>,
    repeated: BTreeSet<OutcomeId>,
}

fn edges_by_block(function: &Function) -> BTreeMap<BlockId, Vec<&Edge>> {
    let mut grouped: BTreeMap<BlockId, Vec<&Edge>> = BTreeMap::new();
    for edge in function.edges() {
        grouped.entry(edge.from).or_default().push(edge);
    }
    return grouped;
}

const fn is_silent(kind: EdgeKind) -> bool {
    return matches!(kind, EdgeKind::Engine | EdgeKind::LoopEnter);
}

type Labels = BTreeMap<(BlockId, BlockId, EdgeKind), OutcomeId>;

fn skipped_loops(function: &Function, labels: &Labels) -> BTreeMap<OutcomeId, OutcomeId> {
    return function
        .edges()
        .iter()
        .filter(|edge| return edge.kind == EdgeKind::LoopSkip)
        .filter_map(|skip| {
            let fetch = function
                .edges()
                .iter()
                .find(|edge| return edge.from == skip.from && edge.kind == EdgeKind::LoopEnter)?
                .to;
            return Some((
                *labels.get(&(skip.from, skip.to, EdgeKind::LoopSkip))?,
                *labels.get(&(fetch, skip.to, EdgeKind::LoopExit))?,
            ));
        })
        .collect();
}

const fn precedes_the_body(opcode: Opcode) -> bool {
    return matches!(
        opcode,
        Opcode::Recv | Opcode::RecvInit | Opcode::RecvVariadic | Opcode::GeneratorCreate
    );
}

fn function_start(function: &Function) -> Result<PathStart, PathGap> {
    let body = function.blocks().iter().find_map(|block| {
        let skipped = block
            .ops()
            .iter()
            .position(|op| return !precedes_the_body(op.opcode))?;
        return Some((block, skipped));
    });
    let Some((block, skipped)) = body else {
        return Err(PathGap::EntryInLoop);
    };
    let mut returning = function.edges().iter().filter(|edge| {
        return skipped == 0 && edge.to == block.id() && edge.from >= edge.to;
    });
    let heads_loop = returning.clone().next().is_some();
    if returning.any(|edge| return edge.kind == EdgeKind::Flow) {
        return Err(PathGap::EntryInLoop);
    }
    let op = u32::try_from(skipped)
        .ok()
        .and_then(|skipped| return block.op_start().get().checked_add(skipped))
        .map(OpIndex::new)
        .ok_or(PathGap::GraphTooLarge)?;
    return Ok(PathStart {
        op,
        kind: StartKind::Function { heads_loop },
    });
}

fn reaches(from: BlockId, wanted: BlockId, next: impl Fn(BlockId) -> Vec<BlockId>) -> bool {
    let mut seen = BTreeSet::new();
    let mut work = next(from);
    while let Some(block) = work.pop() {
        if block == wanted {
            return true;
        }
        if seen.insert(block) {
            work.extend(next(block));
        }
    }
    return false;
}

fn iteration(
    plan: &Plan,
    edges: &BTreeMap<BlockId, Vec<Labelled>>,
    header: BlockId,
    members: &BTreeSet<BlockId>,
) -> Iteration {
    let every_pass = Iteration {
        start: header,
        limit: 1,
    };
    let test = plan
        .loops()
        .iter()
        .find(|planned| return planned.header == header);
    let Some(LoopTest::Foreach { back, .. } | LoopTest::PreTest { back, .. }) =
        test.map(|planned| return &planned.test)
    else {
        return every_pass;
    };
    let Some(Origin::Edge { to: start, .. }) =
        plan.outcome(*back).map(|outcome| return outcome.origin)
    else {
        return every_pass;
    };
    let avoiding_the_body = |block: BlockId| {
        return edges
            .get(&block)
            .into_iter()
            .flatten()
            .map(|edge| return edge.to)
            .filter(|to| return *to != start && members.contains(to))
            .collect();
    };
    if reaches(header, header, avoiding_the_body) {
        return every_pass;
    }
    return Iteration { start, limit: 2 };
}

const fn start_at(block: BlockId, returns: Vec<Return>) -> Place {
    return Place::At {
        position: Position { block, returns },
        iterated: BTreeSet::new(),
    };
}

impl<'f> Walker<'f> {
    fn new(function: &'f Function, plan: &Plan) -> Self {
        let mut labels = Labels::new();
        let mut raised = BTreeMap::new();
        for outcome in plan.outcomes().iter().chain(plan.twins()) {
            match outcome.origin {
                Origin::Edge { from, to, .. } if !is_silent(outcome.kind) => {
                    labels.insert((from, to, outcome.kind), outcome.id);
                }
                Origin::Edge { .. } => {}
                Origin::FinallyEntry { block } => {
                    raised.insert(block, outcome.id);
                }
            }
        }
        let skips = skipped_loops(function, &labels);
        let labelled = |edge: &Edge| {
            let label = labels.get(&(edge.from, edge.to, edge.kind))?;
            return Some(*skips.get(label).unwrap_or(label));
        };
        let edges: BTreeMap<BlockId, Vec<Labelled>> = edges_by_block(function)
            .into_iter()
            .map(|(from, edges)| {
                let edges = edges
                    .into_iter()
                    .map(|edge| {
                        return Labelled {
                            label: labelled(edge),
                            to: edge.to,
                            kind: edge.kind,
                        };
                    })
                    .collect();
                return (from, edges);
            })
            .collect();
        let loops = function
            .loops()
            .iter()
            .map(|looped| {
                let members: BTreeSet<BlockId> = looped.members().collect();
                let iteration = iteration(plan, &edges, looped.header(), &members);
                return Looped { members, iteration };
            })
            .collect();
        let mut walker = Self {
            function,
            edges,
            raised,
            loops,
            skips,
            returns: BTreeMap::new(),
        };
        walker.returns = walker.returns_of_finally_blocks();
        return walker;
    }

    fn terminator(&self, block: BlockId) -> Option<Opcode> {
        return self
            .function
            .block(block)
            .and_then(|found| return found.terminator());
    }

    fn from(&self, block: BlockId) -> &[Labelled] {
        return self.edges.get(&block).map_or(&[], Vec::as_slice);
    }

    fn call(&self, block: BlockId) -> Option<(&Labelled, BlockId)> {
        if self.terminator(block) != Some(Opcode::FastCall) {
            return None;
        }
        let edges = self.from(block);
        let entry = edges
            .iter()
            .find(|edge| return edge.kind == EdgeKind::Finally)?;
        let back = edges
            .iter()
            .find(|edge| return edge.kind == EdgeKind::Flow)?;
        return Some((entry, back.to));
    }

    fn returns_of_finally_blocks(&self) -> BTreeMap<BlockId, Vec<BlockId>> {
        let mut returns: BTreeMap<BlockId, Vec<BlockId>> = BTreeMap::new();
        for &caller in self.edges.keys() {
            let Some((entry, back)) = self.call(caller) else {
                continue;
            };
            let mut seen = BTreeSet::new();
            let mut work = vec![entry.to];
            while let Some(block) = work.pop() {
                if !seen.insert(block) {
                    continue;
                }
                if self.terminator(block) == Some(Opcode::FastRet) {
                    returns.entry(block).or_default().push(back);
                }
                match self.call(block) {
                    Some((_, after)) => work.push(after),
                    None => work.extend(self.from(block).iter().map(|edge| return edge.to)),
                }
            }
        }
        return returns;
    }

    fn within(&self, looped: usize, position: &Position) -> bool {
        return self.loops.get(looped).is_some_and(|found| {
            return found.members.contains(&position.block)
                || position.returns.iter().any(|back| {
                    return matches!(back, Return::To(block) if found.members.contains(block));
                });
        });
    }

    fn moves(&self, position: &Position) -> Moves {
        let Position { block, returns } = position;
        if self.terminator(*block) == Some(Opcode::FastRet) {
            return self.finally_done(*block, returns);
        }
        if let Some((entry, back)) = self.call(*block) {
            let mut inside = returns.clone();
            inside.push(Return::To(back));
            return Moves {
                ends: false,
                steps: vec![Move {
                    label: entry.label,
                    to: Position {
                        block: entry.to,
                        returns: inside,
                    },
                }],
            };
        }
        let steps: Vec<Move> = self
            .from(*block)
            .iter()
            .map(|edge| {
                return Move {
                    label: edge.label,
                    to: Position {
                        block: edge.to,
                        returns: returns.clone(),
                    },
                };
            })
            .collect();
        return Moves {
            ends: steps.is_empty(),
            steps,
        };
    }

    fn finally_done(&self, block: BlockId, returns: &[Return]) -> Moves {
        let silent = |to: BlockId, returns: &[Return]| {
            return Move {
                label: None,
                to: Position {
                    block: to,
                    returns: returns.to_vec(),
                },
            };
        };
        return match returns.split_last() {
            Some((Return::To(back), outer)) => Moves {
                ends: false,
                steps: vec![silent(*back, outer)],
            },
            Some((Return::Rethrow, _)) => Moves {
                ends: true,
                steps: Vec::new(),
            },
            None => Moves {
                ends: true,
                steps: self
                    .returns
                    .get(&block)
                    .into_iter()
                    .flatten()
                    .map(|&back| return silent(back, &[]))
                    .collect(),
            },
        };
    }

    fn innermost(&self, from: &Position, to: &Position) -> Option<usize> {
        return (0..self.loops.len())
            .filter(|&looped| return self.within(looped, from) && self.within(looped, to))
            .min_by_key(|&looped| {
                return self
                    .loops
                    .get(looped)
                    .map(|found| return found.members.len());
            });
    }

    fn enter(&self, from: &Position, to: Position, iterated: &BTreeSet<usize>) -> Place {
        let mut iterated: BTreeSet<usize> = iterated
            .iter()
            .copied()
            .filter(|&looped| return self.within(looped, &to))
            .collect();
        let iterating = self.innermost(from, &to).and_then(|looped| {
            let iteration = self.loops.get(looped)?.iteration;
            return (iteration.start == to.block).then_some((looped, iteration.limit));
        });
        if let Some((looped, limit)) = iterating
            && (limit == 1 || !iterated.insert(looped))
        {
            iterated.remove(&looped);
            return Place::Repeating {
                looped,
                position: to,
                iterated,
            };
        }
        return Place::At {
            position: to,
            iterated,
        };
    }

    fn repeat(
        &self,
        looped: usize,
        start: &Position,
        iterated: &BTreeSet<usize>,
        leaving: &mut Leaving,
        silent: &mut Vec<Place>,
    ) {
        let mut seen = BTreeSet::new();
        let mut work = vec![start.clone()];
        while let Some(position) = work.pop() {
            if !seen.insert(position.clone()) {
                continue;
            }
            let moves = self.moves(&position);
            leaving.ends |= moves.ends;
            for Move { label, to } in moves.steps {
                if self.within(looped, &to) {
                    leaving.repeated.extend(label);
                    work.push(to);
                    continue;
                }
                let place = self.enter(&position, to, iterated);
                match label {
                    Some(label) => {
                        leaving.next.entry(label).or_default().insert(place);
                    }
                    None => silent.push(place),
                }
            }
        }
    }

    fn leaving(&self, places: &Places) -> Leaving {
        let mut leaving = Leaving::default();
        for place in places {
            self.leave(place, &mut leaving, &mut Vec::new());
        }
        return leaving;
    }

    fn leave(&self, place: &Place, leaving: &mut Leaving, silent: &mut Vec<Place>) {
        match place {
            Place::At { position, iterated } => {
                let moves = self.moves(position);
                leaving.ends |= moves.ends;
                for Move { label, to } in moves.steps {
                    let place = self.enter(position, to, iterated);
                    match label {
                        Some(label) => {
                            leaving.next.entry(label).or_default().insert(place);
                        }
                        None => silent.push(place),
                    }
                }
            }
            Place::Repeating {
                looped,
                position,
                iterated,
            } => self.repeat(*looped, position, iterated, leaving, silent),
            Place::Raised(block) => {
                if let Some(&label) = self.raised.get(block) {
                    leaving
                        .next
                        .entry(label)
                        .or_default()
                        .insert(start_at(*block, vec![Return::Rethrow]));
                }
            }
        }
    }

    fn close(&self, places: Places) -> Places {
        let mut seen = Places::new();
        let mut kept = Places::new();
        let mut work: Vec<Place> = places.into_iter().collect();
        while let Some(place) = work.pop() {
            if !seen.insert(place.clone()) {
                continue;
            }
            let mut leaving = Leaving::default();
            self.leave(&place, &mut leaving, &mut work);
            if leaving.ends || !leaving.next.is_empty() || !leaving.repeated.is_empty() {
                kept.insert(place);
            }
        }
        return kept;
    }

    fn starts(&self) -> Result<Vec<(PathStart, Place)>, PathGap> {
        let mut starts = vec![(
            function_start(self.function)?,
            start_at(BlockId::new(0), Vec::new()),
        )];
        for block in self
            .function
            .blocks()
            .iter()
            .filter(|block| return block.is_reachable())
        {
            let id = block.id();
            if block.flags().contains(BlockFlag::Catch) {
                let start = PathStart {
                    op: block.op_start(),
                    kind: StartKind::Catch,
                };
                starts.push((start, start_at(id, Vec::new())));
            }
            if let Some(&raised) = self.raised.get(&id) {
                let start = PathStart {
                    op: block.op_start(),
                    kind: StartKind::Finally { raised },
                };
                starts.push((start, Place::Raised(id)));
            }
        }
        return Ok(starts);
    }
}

struct Drawn {
    ends: bool,
    next: BTreeMap<OutcomeId, usize>,
    repeated: Box<[OutcomeId]>,
}

fn topological(drawn: &[Drawn]) -> Result<Vec<usize>, PathGap> {
    let mut incoming = vec![0_usize; drawn.len()];
    for node in drawn {
        for &to in node.next.values() {
            if let Some(count) = incoming.get_mut(to) {
                *count = count.saturating_add(1);
            }
        }
    }
    let mut ready: BTreeSet<usize> = incoming
        .iter()
        .enumerate()
        .filter(|&(_, &count)| return count == 0)
        .map(|(node, _)| return node)
        .collect();
    let mut order = Vec::with_capacity(drawn.len());
    while let Some(node) = ready.pop_first() {
        order.push(node);
        for &to in drawn
            .get(node)
            .iter()
            .flat_map(|found| return found.next.values())
        {
            if let Some(count) = incoming.get_mut(to) {
                *count = count.saturating_sub(1);
                if *count == 0 {
                    ready.insert(to);
                }
            }
        }
    }
    if order.len() != drawn.len() {
        return Err(PathGap::IrreducibleLoop);
    }
    return Ok(order);
}

type Repeated = Vec<Box<[OutcomeId]>>;

fn number(mut drawn: Vec<Drawn>, entries: &[usize]) -> Result<(PathGraph, Repeated), PathGap> {
    let order = topological(&drawn)?;
    let mut numbers = vec![NodeId::new(0); order.len()];
    for (number, &node) in (0..).map(NodeId::new).zip(&order) {
        if let Some(slot) = numbers.get_mut(node) {
            *slot = number;
        }
    }
    let numbered = |node: usize| return numbers.get(node).copied().unwrap_or(NodeId::new(0));
    let mut nodes = Vec::with_capacity(order.len());
    let mut repeated = Vec::with_capacity(order.len());
    for &node in &order {
        let Some(found) = drawn.get_mut(node) else {
            continue;
        };
        nodes.push(PathNode {
            ends: found.ends,
            next: found
                .next
                .iter()
                .map(|(&label, &to)| return (label, numbered(to)))
                .collect(),
        });
        repeated.push(core::mem::take(&mut found.repeated));
    }
    let entries = entries
        .iter()
        .map(|&entry| return numbered(entry))
        .collect();
    let graph = PathGraph::new(nodes, entries).map_err(|_order| return PathGap::IrreducibleLoop)?;
    return Ok((graph, repeated));
}

impl PathPlan {
    #[expect(
        clippy::missing_errors_doc,
        reason = "the error is the gap the report states, and the source has no comments"
    )]
    pub fn of(function: &Function, plan: &Plan) -> Result<Self, PathGap> {
        let walker = Walker::new(function, plan);
        let mut ids: BTreeMap<Places, usize> = BTreeMap::new();
        let mut work: Vec<Places> = Vec::new();
        let mut visit = |places: Places, work: &mut Vec<Places>| {
            let places = walker.close(places);
            let next = ids.len();
            let id = *ids.entry(places.clone()).or_insert(next);
            if id == next {
                work.push(places);
            }
            return id;
        };
        let (starts, entries): (Vec<PathStart>, Vec<usize>) = walker
            .starts()?
            .into_iter()
            .map(|(start, place)| return (start, visit(Places::from([place]), &mut work)))
            .unzip();
        let mut drawn = Vec::new();
        let mut done = 0_usize;
        while let Some(places) = work.get(done).cloned() {
            done = done.saturating_add(1);
            if work.len() > MAX_NODES {
                return Err(PathGap::GraphTooLarge);
            }
            let Leaving {
                ends,
                next,
                repeated,
            } = walker.leaving(&places);
            if next.keys().any(|label| return repeated.contains(label)) {
                return Err(PathGap::AmbiguousOutcomes);
            }
            drawn.push(Drawn {
                ends,
                next: next
                    .into_iter()
                    .map(|(label, places)| return (label, visit(places, &mut work)))
                    .collect(),
                repeated: repeated.into_iter().collect(),
            });
        }
        let exits = function
            .blocks()
            .iter()
            .filter(|block| return block.is_reachable() && walker.from(block.id()).is_empty())
            .map(|block| return block.op_end())
            .collect();
        let (graph, repeated) = number(drawn, &entries)?;
        return Ok(Self {
            graph,
            starts,
            exits,
            repeated,
            silent: plan
                .outcomes()
                .iter()
                .filter(|outcome| return is_silent(outcome.kind))
                .map(|outcome| return outcome.id)
                .collect(),
            skips: walker.skips,
        });
    }

    #[must_use]
    pub const fn graph(&self) -> &PathGraph {
        return &self.graph;
    }

    #[must_use]
    pub fn starts(&self) -> &[PathStart] {
        return &self.starts;
    }

    #[must_use]
    pub fn reentered_at(&self) -> Option<OpIndex> {
        return self
            .starts
            .iter()
            .find(|start| return start.kind == StartKind::Function { heads_loop: true })
            .map(|start| return start.op);
    }

    #[must_use]
    pub fn exits(&self) -> &[OpIndex] {
        return &self.exits;
    }

    #[must_use]
    pub fn ends(&self, node: NodeId) -> bool {
        return self.graph.node(node).is_some_and(|found| return found.ends);
    }

    #[must_use]
    pub fn label(&self, outcome: OutcomeId) -> OutcomeId {
        return *self.skips.get(&outcome).unwrap_or(&outcome);
    }

    #[must_use]
    pub fn step(&self, node: NodeId, label: OutcomeId) -> Step {
        if let Some(&next) = self
            .graph
            .node(node)
            .and_then(|found| return found.next.get(&label))
        {
            return Step::To(next);
        }
        let ignored = self
            .repeated
            .get(node.index())
            .is_some_and(|inside| return inside.binary_search(&label).is_ok())
            || self.silent.binary_search(&label).is_ok();
        return if ignored { Step::Ignored } else { Step::Lost };
    }
}
